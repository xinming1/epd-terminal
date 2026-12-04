package api

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/store"
)

// 固件分片默认大小（SDS §2.3：单片 ≤4KB，无 PSRAM）。
const firmwareChunkSize = 4096

// 应用程序槽上限（partitions.csv 的 app0/app1 = 0x1C0000）。
const firmwareSlotMax = 0x1C0000

// 整片 4MB Flash 镜像，不能当作 OTA 应用程序。
const firmwareMergedSize = 4 * 1024 * 1024

// firmwareVersionOK 限制版本号字符，避免被拼进文件路径。
func firmwareVersionOK(v string) bool {
	if v == "" || len(v) > 64 {
		return false
	}
	for _, r := range v {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' || r == '-' || r == '_' {
			continue
		}
		return false
	}
	return true
}

// firmwareUploadHandler 实现 POST /api/v1/admin/firmware。
// multipart 上传应用程序镜像。校验通过后立即成为唯一发布版本。
func (s *Server) firmwareUploadHandler(c *gin.Context) {
	version := strings.TrimSpace(c.PostForm("version"))
	if version == "" {
		version = "dev-" + time.Now().UTC().Format("20060102-150405")
	}
	if !firmwareVersionOK(version) {
		Err(c, CodeBadRequest, "invalid version")
		return
	}

	// 版本冲突：已存在同版本 → 40900（契约 §3.3 F1）
	if _, err := s.Store.GetFirmware(version); err == nil {
		Err(c, CodeConflict, "firmware version already exists")
		return
	} else if err != store.ErrNotFound {
		Err(c, CodeInternal, "internal error")
		return
	}

	// 文件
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

	// 读全部内容，算 size + sha256
	data, err := io.ReadAll(src)
	if err != nil {
		Err(c, CodeInternal, "read upload failed")
		return
	}
	sum := sha256.Sum256(data)
	sha256Hex := hex.EncodeToString(sum[:])
	size := int64(len(data))

	switch {
	case size == firmwareMergedSize:
		Err(c, CodeBadRequest, "整片 Flash 镜像")
		return
	case size < 1 || size > firmwareSlotMax:
		Err(c, CodeBadRequest, "超过 OTA 槽")
		return
	case data[0] != 0xE9:
		Err(c, CodeBadRequest, "不是 ESP32 应用程序")
		return
	}

	if cur, err := s.Store.GetLatestAvailableFirmware(); err == nil && strings.EqualFold(cur.SHA256, sha256Hex) {
		Err(c, CodeConflict, "已是当前发布版本")
		return
	} else if err != nil && err != store.ErrNotFound {
		Err(c, CodeInternal, "internal error")
		return
	}

	// 存文件到固件目录
	fwDir := s.Config.FirmwareDir
	if fwDir == "" {
		fwDir = "./data/firmware"
	}
	if err := os.MkdirAll(fwDir, 0o755); err != nil {
		Err(c, CodeInternal, "create firmware dir failed")
		return
	}
	path := filepath.Join(fwDir, version+".bin")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		Err(c, CodeInternal, "write firmware failed")
		return
	}

	// 写 firmware 表
	if err := s.Store.PutFirmware(&store.Firmware{
		Version: version,
		Path:    path,
		Size:    size,
		SHA256:  sha256Hex,
		Forced:  0,
		Status:  "available",
	}); err != nil {
		Err(c, CodeInternal, "save firmware meta failed")
		return
	}
	if err := s.Store.DisableOtherFirmware(version); err != nil {
		Err(c, CodeInternal, "publish firmware failed")
		return
	}

	OK(c, gin.H{
		"version": version,
		"size":    size,
		"sha256":  sha256Hex,
	})
}

// firmwareListHandler 实现 GET /api/v1/admin/firmware。
// 返回固件列表，以及每台设备的运行哈希和升级阶段。
func (s *Server) firmwareListHandler(c *gin.Context) {
	list, err := s.Store.ListFirmware()
	if err != nil {
		Err(c, CodeInternal, "list firmware failed")
		return
	}
	views := make([]gin.H, 0, len(list))
	bySHA := map[string]string{}
	for _, f := range list {
		views = append(views, gin.H{
			"version":    f.Version,
			"size":       f.Size,
			"sha256":     f.SHA256,
			"status":     f.Status,
			"created_at": f.CreatedAt,
		})
		if f.SHA256 != "" {
			bySHA[strings.ToLower(f.SHA256)] = f.Version
		}
	}

	devices, err := s.Store.ListDevices()
	if err != nil {
		Err(c, CodeInternal, "list device failed")
		return
	}
	devViews := make([]gin.H, 0, len(devices))
	for _, d := range devices {
		item := gin.H{
			"id":             d.ID,
			"name":           d.Name,
			"running_sha256": "",
			"running_label":  "",
			"target_version": "",
			"stage":          "",
			"error":          "",
			"battery":        nil,
			"updated_at":     "",
		}
		if ota, err := s.Store.GetDeviceOTA(d.ID); err == nil {
			item["running_sha256"] = ota.RunningSHA256
			item["target_version"] = ota.TargetVersion
			item["stage"] = ota.Stage
			item["error"] = ota.Error
			item["updated_at"] = ota.UpdatedAt
			if ota.RunningSHA256 != "" {
				if ver, ok := bySHA[strings.ToLower(ota.RunningSHA256)]; ok {
					item["running_label"] = ver
				} else {
					item["running_label"] = "未登记"
				}
			}
		} else if err != store.ErrNotFound {
			Err(c, CodeInternal, "list device ota failed")
			return
		}
		if bat, err := s.Store.LatestBattery(d.ID); err != nil {
			Err(c, CodeInternal, "list battery failed")
			return
		} else if bat != nil {
			item["battery"] = *bat
		}
		devViews = append(devViews, item)
	}
	OK(c, gin.H{"firmwares": views, "devices": devViews})
}

// firmwareStatusHandler 实现 PUT /api/v1/admin/firmware/:version/status。
// 切换状态 available/disabled，forced 标记。
func (s *Server) firmwareStatusHandler(c *gin.Context) {
	version := c.Param("version")

	var req struct {
		Status string `json:"status"` // available | disabled
		Forced bool   `json:"forced"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Err(c, CodeBadRequest, "invalid body")
		return
	}
	if req.Status != "available" && req.Status != "disabled" {
		Err(c, CodeBadRequest, "status must be available or disabled")
		return
	}

	var forced int64
	if req.Forced {
		forced = 1
	}

	if err := s.Store.UpdateFirmwareStatus(version, req.Status, forced); err != nil {
		Err(c, CodeInternal, "update firmware status failed")
		return
	}
	if req.Status == "available" {
		if err := s.Store.DisableOtherFirmware(version); err != nil {
			Err(c, CodeInternal, "publish firmware failed")
			return
		}
	}
	OK(c, gin.H{"version": version, "status": req.Status, "forced": req.Forced})
}

// firmwareDeleteHandler 实现 DELETE /api/v1/admin/firmware/:version。
// 正在发布的版本必须先停止发布。
func (s *Server) firmwareDeleteHandler(c *gin.Context) {
	version := c.Param("version")
	fw, err := s.Store.GetFirmware(version)
	if err != nil {
		if err == store.ErrNotFound {
			Err(c, CodeNotFound, "firmware not found")
			return
		}
		Err(c, CodeInternal, "internal error")
		return
	}
	if fw.Status == "available" {
		Err(c, CodeBadRequest, "请先停止发布")
		return
	}
	if fw.Path != "" {
		if err := os.Remove(fw.Path); err != nil && !os.IsNotExist(err) {
			Err(c, CodeInternal, "delete firmware file failed")
			return
		}
	}
	if err := s.Store.DeleteFirmware(version); err != nil {
		Err(c, CodeInternal, "delete firmware failed")
		return
	}
	OK(c, gin.H{"version": version})
}

// firmwarePartHandler 实现 GET /api/v1/device/firmware/part?version=&offset=&len=。
// 分片下载，幂等（相同 offset 返回相同数据），支持断点续传。
func (s *Server) firmwarePartHandler(c *gin.Context) {
	version := c.Query("version")
	if version == "" {
		Err(c, CodeBadRequest, "missing version")
		return
	}
	offset, err := strconv.ParseInt(c.DefaultQuery("offset", "0"), 10, 64)
	if err != nil || offset < 0 {
		Err(c, CodeBadRequest, "invalid offset")
		return
	}
	length, err := strconv.ParseInt(c.DefaultQuery("len", strconv.Itoa(firmwareChunkSize)), 10, 64)
	if err != nil || length <= 0 {
		Err(c, CodeBadRequest, "invalid len")
		return
	}
	// 单片上限 4KB
	if length > firmwareChunkSize {
		length = firmwareChunkSize
	}

	fw, err := s.Store.GetFirmware(version)
	if err != nil {
		if err == store.ErrNotFound {
			Err(c, CodeNotFound, "firmware not found")
			return
		}
		Err(c, CodeInternal, "internal error")
		return
	}

	// 打开固件文件
	f, err := os.Open(fw.Path)
	if err != nil {
		Err(c, CodeInternal, "open firmware file failed")
		return
	}
	defer f.Close()

	// offset 越界 → 40001
	if offset >= fw.Size {
		Err(c, CodeBadRequest, "offset out of range")
		return
	}

	// 读分片
	buf := make([]byte, length)
	n, err := f.ReadAt(buf, offset)
	if err != nil && err != io.EOF {
		Err(c, CodeInternal, "read firmware chunk failed")
		return
	}

	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Length", strconv.Itoa(n))
	c.Header("X-Firmware-Version", version)
	c.Header("X-Firmware-Size", strconv.FormatInt(fw.Size, 10))
	c.Header("X-Firmware-SHA256", fw.SHA256)
	c.Header("X-Offset", strconv.FormatInt(offset, 10))
	c.Data(http.StatusOK, "application/octet-stream", buf[:n])
}

// firmwareResultHandler 实现 POST /api/v1/device/firmware/result。
// 记录设备上报的升级结果（download/verify/write/reboot/success/failed）。
func (s *Server) firmwareResultHandler(c *gin.Context) {
	deviceID := DeviceID(c)

	var req struct {
		Version string `json:"version"`
		Stage   string `json:"stage"` // download | verify | write | reboot | success | failed
		Error   string `json:"error"` // 失败原因（可选）
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Err(c, CodeBadRequest, "invalid body")
		return
	}
	if req.Version == "" || req.Stage == "" {
		Err(c, CodeBadRequest, "missing version or stage")
		return
	}

	// 失败上报 → ERROR 日志（DoD 3）
	if req.Stage == "failed" || req.Error != "" {
		slog.Error("firmware upgrade failed",
			"device", deviceID,
			"version", req.Version,
			"stage", req.Stage,
			"error", req.Error)
	} else {
		slog.Info("firmware upgrade progress",
			"device", deviceID,
			"version", req.Version,
			"stage", req.Stage)
	}

	if err := s.Store.UpsertDeviceOTAResult(deviceID, req.Version, req.Stage, req.Error); err != nil {
		Err(c, CodeInternal, "save firmware result failed")
		return
	}

	OK(c, gin.H{"received": true})
}
