package api

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/aggregator"
	"esp-epd-server/internal/layout"
	"esp-epd-server/internal/observability"
	"esp-epd-server/internal/store"
)

// ---------- Layout ----------

// layoutGetHandler 实现 GET /api/v1/admin/layout。
func (s *Server) layoutGetHandler(c *gin.Context) {
	deviceID := c.Query("device_id")
	orientation := c.DefaultQuery("orientation", "landscape")

	payload, err := s.Store.GetLayoutPayload(deviceID, orientation)
	if err != nil {
		// 无布局时返回默认模板
		OK(c, gin.H{"layout": gin.H{"orientation": orientation, "modules": nil}})
		return
	}
	var modules []layout.Module
	if err := json.Unmarshal([]byte(payload), &modules); err != nil {
		Err(c, CodeInternal, "parse layout failed")
		return
	}
	screen := layout.LandscapeScreen()
	if orientation == string(layout.OrientationPortrait) {
		screen = layout.PortraitScreen()
	}
	migrated := false
	if next, ok := layout.MigrateLegacyDaily(modules, screen); ok {
		modules = next
		migrated = true
	}
	custom := !migrated && !layout.SameDailyModules(modules, screen)
	OK(c, gin.H{"orientation": orientation, "modules": modules, "migrated": migrated, "custom_layout": custom})
}

// layoutPutHandler 实现 PUT /api/v1/admin/layout。
// 写布局 JSON，触发 bumpVersion（影响所有设备或指定设备）。
func (s *Server) layoutPutHandler(c *gin.Context) {
	var req struct {
		DeviceID    string          `json:"device_id"`
		Orientation string          `json:"orientation"`
		Modules     json.RawMessage `json:"modules"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Err(c, CodeBadRequest, "invalid body")
		return
	}
	if req.Orientation == "" {
		req.Orientation = "landscape"
	}

	layoutID := "default-" + req.Orientation
	if req.DeviceID != "" {
		layoutID = req.DeviceID + "-" + req.Orientation
	}

	payload := string(req.Modules)
	if payload == "" || payload == "null" {
		payload = "[]"
	}

	if err := s.Store.PutLayout(&store.Layout{
		ID:          layoutID,
		DeviceID:    req.DeviceID,
		Orientation: req.Orientation,
		Payload:     payload,
	}); err != nil {
		Err(c, CodeInternal, "save layout failed")
		return
	}

	// 触发 version+1（影响展示）
	s.bumpForLayout(req.DeviceID)

	OK(c, gin.H{"layout_id": layoutID})
}

// bumpForLayout 布局变更后 bump version：指定设备则只 bump 该设备，否则所有设备。
func (s *Server) bumpForLayout(deviceID string) {
	if deviceID != "" {
		_, _ = s.Store.BumpVersion(deviceID)
		return
	}
	// 全局布局变更 → 所有设备 version+1
	devices, _ := s.Store.ListDevices()
	for _, d := range devices {
		_, _ = s.Store.BumpVersion(d.ID)
	}
}

// ---------- Memo ----------

// memoListHandler 实现 GET /api/v1/admin/memo。
func (s *Server) memoListHandler(c *gin.Context) {
	deviceID := c.Query("device_id")
	list, err := s.Store.ListMemos(deviceID)
	if err != nil {
		Err(c, CodeInternal, "list memo failed")
		return
	}
	OK(c, gin.H{"memos": list})
}

// memoPostHandler 实现 POST /api/v1/admin/memo。
// 新增/更新备忘（UPSERT），触发 bumpVersion。
func (s *Server) memoPostHandler(c *gin.Context) {
	var req struct {
		ID       string `json:"id"`
		DeviceID string `json:"device_id"`
		Text     string `json:"text"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Err(c, CodeBadRequest, "invalid body")
		return
	}
	if req.Text == "" {
		Err(c, CodeBadRequest, "text required")
		return
	}
	if req.ID == "" {
		req.ID = newUUID()
	}

	if err := s.Store.PutMemo(&store.Memo{
		ID:       req.ID,
		DeviceID: req.DeviceID,
		Text:     req.Text,
	}); err != nil {
		Err(c, CodeInternal, "save memo failed")
		return
	}

	// 触发 version+1
	s.bumpForLayout(req.DeviceID)

	OK(c, gin.H{"id": req.ID})
}

// memoDeleteHandler 实现 DELETE /api/v1/admin/memo/:id。
func (s *Server) memoDeleteHandler(c *gin.Context) {
	id := c.Param("id")

	memo, err := s.Store.GetMemo(id)
	if err != nil {
		if err == store.ErrNotFound {
			Err(c, CodeNotFound, "memo not found")
			return
		}
		Err(c, CodeInternal, "internal error")
		return
	}

	if err := s.Store.DeleteMemo(id); err != nil {
		Err(c, CodeInternal, "delete memo failed")
		return
	}

	// 触发 version+1
	s.bumpForLayout(memo.DeviceID)

	OK(c, gin.H{"deleted": id})
}

// ---------- Settings ----------

// settingsGetHandler 实现 GET /api/v1/admin/settings。
func (s *Server) settingsGetHandler(c *gin.Context) {
	keys := []string{"qweather_key", "qweather_host", "qweather_city", "qweather_city_name", "tz_name", "tz_offset_min", "show_lunar", "holiday"}
	out := gin.H{}
	for _, k := range keys {
		if v, err := s.Store.GetSetting(k); err == nil {
			out[k] = v
		}
	}
	OK(c, out)
}

// weatherCitySearchHandler 实现 GET /api/v1/admin/weather/city?q=北京。
// 调和风城市搜索，返回匹配城市列表（含 LocationID），供前端「搜索城市」下拉选择。
func (s *Server) weatherCitySearchHandler(c *gin.Context) {
	q := c.Query("q")
	if q == "" {
		Err(c, CodeBadRequest, "missing q")
		return
	}
	wc := newWeatherClient(s.Store)
	cities, err := wc.SearchCity(q)
	if err != nil {
		Err(c, CodeUpstream, err.Error())
		return
	}
	OK(c, gin.H{"cities": cities})
}

// weatherCitySearchPostHandler 实现 POST /api/v1/admin/weather/city/search。
// 请求体 {q, key, host}：优先用请求体里的 key/host（用户尚未保存设置也能搜索），
// 缺省回落到已保存设置。上游失败时把真实原因（Key 无效/Host 不通/额度等）返回给前端。
func (s *Server) weatherCitySearchPostHandler(c *gin.Context) {
	var req struct {
		Q    string `json:"q"`
		Key  string `json:"key"`
		Host string `json:"host"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.Q) == "" {
		Err(c, CodeBadRequest, "missing q")
		return
	}
	key := strings.TrimSpace(req.Key)
	host := strings.TrimSpace(req.Host)
	if key == "" {
		key, _ = s.Store.GetSetting("qweather_key")
	}
	if host == "" {
		host, _ = s.Store.GetSetting("qweather_host")
	}
	if key == "" || host == "" {
		Err(c, CodeBadRequest, "请先填写和风天气 Key 和 API Host")
		return
	}
	wc := aggregator.NewWeatherClient(key, host, "")
	cities, err := wc.SearchCity(strings.TrimSpace(req.Q))
	if err != nil {
		Err(c, CodeUpstream, err.Error())
		return
	}
	OK(c, gin.H{"cities": cities})
}

// settingsPutHandler 实现 PUT /api/v1/admin/settings。
// 写设置；时区变更触发所有设备 version+1（SDS §5.4）。
func (s *Server) settingsPutHandler(c *gin.Context) {
	var req map[string]string
	if err := c.ShouldBindJSON(&req); err != nil {
		Err(c, CodeBadRequest, "invalid body")
		return
	}

	tzChanged := false
	weatherChanged := false
	for k, v := range req {
		// 检测天气配置变更（Key/Host/城市）→ 需重建单例 StateBuilder 使缓存重置
		if k == "qweather_key" || k == "qweather_host" || k == "qweather_city" {
			if old, err := s.Store.GetSetting(k); err != nil || old != v {
				weatherChanged = true
			}
		}
		// 检测时区变更
		if k == "tz_name" || k == "tz_offset_min" {
			if old, err := s.Store.GetSetting(k); err == nil && old != v {
				tzChanged = true
			}
		}
		if err := s.Store.PutSetting(k, v); err != nil {
			Err(c, CodeInternal, "save setting failed")
			return
		}
	}

	if weatherChanged {
		// 仅重建天气客户端（缓存重置）。不 bump version：天气由设备按
		// weather_interval 周期局刷时拉取，保持「非时区设置不 bump version」的既有约定。
		s.resetStateBuilder()
	}

	// 时区变更 → 所有设备 version+1（SDS §5.4）
	if tzChanged {
		devices, _ := s.Store.ListDevices()
		for _, d := range devices {
			_, _ = s.Store.BumpVersion(d.ID)
		}
	}

	OK(c, gin.H{"saved": len(req)})
}

// ---------- Device ----------

// deviceListHandler 实现 GET /api/v1/admin/device。
func (s *Server) deviceListHandler(c *gin.Context) {
	list, err := s.Store.ListDevices()
	if err != nil {
		Err(c, CodeInternal, "list device failed")
		return
	}
	OK(c, gin.H{"devices": list})
}

// devicePutHandler 实现 PUT /api/v1/admin/device/:id（别名/朝向）。
func (s *Server) devicePutHandler(c *gin.Context) {
	id := c.Param("id")

	dev, err := s.Store.GetDevice(id)
	if err != nil {
		if err == store.ErrNotFound {
			Err(c, CodeNotFound, "device not found")
			return
		}
		Err(c, CodeInternal, "internal error")
		return
	}

	var req struct {
		Name        string `json:"name"`
		Orientation string `json:"orientation"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Err(c, CodeBadRequest, "invalid body")
		return
	}
	if req.Orientation != "" && req.Orientation != "landscape" && req.Orientation != "portrait" {
		Err(c, CodeBadRequest, "orientation must be landscape or portrait")
		return
	}

	orientationChanged := req.Orientation != "" && req.Orientation != dev.Orientation

	if req.Name != "" {
		dev.Name = req.Name
	}
	if req.Orientation != "" {
		dev.Orientation = req.Orientation
	}
	if err := s.Store.PutDevice(dev); err != nil {
		Err(c, CodeInternal, "save device failed")
		return
	}

	// 朝向变更影响布局展示，触发 version+1（契约 §8）
	if orientationChanged {
		_, _ = s.Store.BumpVersion(id)
	}

	OK(c, gin.H{"id": id})
}

// deviceDeleteHandler 实现 DELETE /api/v1/admin/device/:id（删除=吊销 token）。
func (s *Server) deviceDeleteHandler(c *gin.Context) {
	id := c.Param("id")

	if _, err := s.Store.GetDevice(id); err != nil {
		if err == store.ErrNotFound {
			Err(c, CodeNotFound, "device not found")
			return
		}
		Err(c, CodeInternal, "internal error")
		return
	}

	if err := s.Store.DeleteDevice(id); err != nil {
		Err(c, CodeInternal, "delete device failed")
		return
	}

	OK(c, gin.H{"deleted": id})
}

// deviceRefreshHandler 实现 PUT /api/v1/admin/device/:id/refresh（手动刷新，bumpVersion）。
func (s *Server) deviceRefreshHandler(c *gin.Context) {
	id := c.Param("id")

	if _, err := s.Store.GetDevice(id); err != nil {
		if err == store.ErrNotFound {
			Err(c, CodeNotFound, "device not found")
			return
		}
		Err(c, CodeInternal, "internal error")
		return
	}

	newVersion, err := s.Store.BumpVersion(id)
	if err != nil {
		Err(c, CodeInternal, "bump version failed")
		return
	}

	OK(c, gin.H{"version": newVersion})
}

// ---------- Image ----------

// imageUploadHandler 实现 POST /api/v1/admin/image（调 T07 三值化）。
// 幂等：MD5 去重，重复上传返回同一 image_id。
func (s *Server) imageUploadHandler(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		Err(c, CodeBadRequest, "missing file")
		return
	}

	src, err := file.Open()
	if err != nil {
		Err(c, CodeInternal, "open upload failed")
		return
	}
	defer src.Close()

	data, err := io.ReadAll(src)
	if err != nil {
		Err(c, CodeInternal, "read upload failed")
		return
	}

	// 校验：必须是可解码的图片（JPEG/PNG/GIF/WebP/BMP），且像素数不超上限。
	// 否则会出现「上传成功、预览/下发时静默隐藏」的现象。
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		Err(c, CodeBadRequest, "unsupported image format")
		return
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		Err(c, CodeBadRequest, "image too large")
		return
	}

	// MD5 幂等去重
	sum := md5.Sum(data)
	hash := hex.EncodeToString(sum[:])
	if existing, err := s.Store.GetImageByHash(hash); err == nil {
		// 已存在，返回同一 image_id
		OK(c, gin.H{"image_id": existing.ID, "dedup": true})
		return
	}

	// 存原始图 + 生成 image_id
	imageID := newUUID()
	origDir := filepath.Join("data", "images")
	if err := os.MkdirAll(origDir, 0o755); err != nil {
		Err(c, CodeInternal, "create image dir failed")
		return
	}
	origPath := filepath.Join(origDir, imageID+".bin")
	if err := os.WriteFile(origPath, data, 0o644); err != nil {
		Err(c, CodeInternal, "write image failed")
		return
	}

	// 写 images 表（位图处理在 T07，此处存原始图元数据）
	if err := s.Store.PutImage(&store.Image{
		ID:          imageID,
		ContentHash: hash,
		OrigPath:    origPath,
		BitmapPath:  origPath, // 暂存原始；三值化在下载时或后续处理
		Width:       int64(cfg.Width),
		Height:      int64(cfg.Height),
	}); err != nil {
		Err(c, CodeInternal, "save image meta failed")
		return
	}

	OK(c, gin.H{"image_id": imageID, "dedup": false})
}

// imageListHandler 实现 GET /api/v1/admin/image。
func (s *Server) imageListHandler(c *gin.Context) {
	list, err := s.Store.ListImages()
	if err != nil {
		Err(c, CodeInternal, "list image failed")
		return
	}
	OK(c, gin.H{"images": list})
}

// imageDeleteHandler 实现 DELETE /api/v1/admin/image/:id。
func (s *Server) imageDeleteHandler(c *gin.Context) {
	id := c.Param("id")

	im, err := s.Store.GetImage(id)
	if err != nil {
		if err == store.ErrNotFound {
			Err(c, CodeNotFound, "image not found")
			return
		}
		Err(c, CodeInternal, "internal error")
		return
	}

	if err := s.Store.DeleteImage(id); err != nil {
		Err(c, CodeInternal, "delete image failed")
		return
	}

	// 记录删除成功后，同时清理磁盘上的原图文件（BitmapPath 目前与 OrigPath 相同，去重后各删一次）。
	// 文件清理失败只记日志，不影响接口结果。
	seen := map[string]bool{}
	for _, p := range []string{im.OrigPath, im.BitmapPath} {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			observability.Logger().Warn("remove image file failed", "id", id, "path", p, "err", err)
		}
	}
	OK(c, gin.H{"deleted": id})
}

// imageFileHandler 实现 GET /api/v1/admin/image/:id/file，返回上传的原图（图片编辑台缩略图回填用）。
func (s *Server) imageFileHandler(c *gin.Context) {
	im, err := s.Store.GetImage(c.Param("id"))
	if err != nil {
		if err == store.ErrNotFound {
			Err(c, CodeNotFound, "image not found")
			return
		}
		Err(c, CodeInternal, "internal error")
		return
	}
	data, err := os.ReadFile(im.OrigPath)
	if err != nil {
		if os.IsNotExist(err) {
			Err(c, CodeNotFound, "image file not found")
			return
		}
		Err(c, CodeInternal, "read image failed")
		return
	}
	c.Data(http.StatusOK, http.DetectContentType(data), data)
}

// newUUID 生成 UUID（16 字节随机数 hex）。
func newUUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}
