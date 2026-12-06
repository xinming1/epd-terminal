package api

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/store"
)

// macPattern 校验 MAC 地址格式（AA:BB:CC:DD:EE:FF，冒号分隔 6 组十六进制）。
var macPattern = regexp.MustCompile(`^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$`)

// stateHandler 实现 GET /api/v1/device/state。
// 返回完整 state，带 ETag: "<version>"，支持 If-None-Match 304。
func (s *Server) stateHandler(c *gin.Context) {
	deviceID := DeviceID(c)
	builder := s.stateBuilder()

	state, err := builder.BuildState(deviceID)
	if err != nil {
		if err == store.ErrNotFound {
			Err(c, CodeDeviceUnknown, "device not registered")
			return
		}
		Err(c, CodeInternal, "internal error")
		return
	}

	etag := strconv.FormatInt(state.Version, 10)
	c.Header("ETag", `"`+etag+`"`)

	// 条件请求：If-None-Match 匹配且未变 → 304
	if inm := c.GetHeader("If-None-Match"); inm == `"`+etag+`"` {
		c.AbortWithStatus(http.StatusNotModified)
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "msg": "ok", "data": state})
}

// versionHandler 实现 GET /api/v1/device/version。
// 仅返回 {version}，轻量。
func (s *Server) versionHandler(c *gin.Context) {
	deviceID := DeviceID(c)
	builder := s.stateBuilder()
	builder.ensureDailyQuote()

	version, err := builder.BuildVersion(deviceID)
	if err != nil {
		if err == store.ErrNotFound {
			Err(c, CodeDeviceUnknown, "device not registered")
			return
		}
		Err(c, CodeInternal, "internal error")
		return
	}
	OK(c, gin.H{"version": version})
}

// heartbeatHandler 实现 POST /api/v1/device/heartbeat。
// 记录 rssi/battery/ip，响应携带 version + firmware 信息。
func (s *Server) heartbeatHandler(c *gin.Context) {
	deviceID := DeviceID(c)

	// 解析请求体（可选字段）。旧固件不带 running_sha256。
	var req struct {
		RSSI       *int64  `json:"rssi"`
		Battery    *int64  `json:"battery"`
		IP         string  `json:"ip"`
		RunningSHA *string `json:"running_sha256"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		// 心跳体可选，绑定失败不阻断（空体也接受）
		req.RSSI = nil
		req.Battery = nil
		req.IP = ""
		req.RunningSHA = nil
	}

	// 记录心跳
	if err := s.Store.PutHeartbeat(&store.Heartbeat{
		DeviceID: deviceID,
		TS:       store.NowUTC(),
		RSSI:     req.RSSI,
		Battery:  req.Battery,
		IP:       req.IP,
	}); err != nil {
		Err(c, CodeInternal, "internal error")
		return
	}
	// 更新 last_seen_at
	_ = s.Store.TouchLastSeen(deviceID, time.Now())
	if req.RunningSHA != nil && *req.RunningSHA != "" {
		if err := s.Store.UpsertDeviceOTARunning(deviceID, *req.RunningSHA); err != nil {
			Err(c, CodeInternal, "internal error")
			return
		}
	}

	// 先确保今日一句，再读 version。固件靠这次心跳里的版本号决定要不要拉完整画面。
	s.stateBuilder().ensureDailyQuote()

	// 读设备 version
	dev, err := s.Store.GetDevice(deviceID)
	if err != nil {
		Err(c, CodeDeviceUnknown, "device not registered")
		return
	}

	// 固件信息。未上报运行哈希时仍下发（过渡期旧固件靠版本号升级）。
	// 上报的哈希与当前发布一致则不再下发。
	firmware := gin.H{"available": false}
	if fw, err := s.Store.GetLatestAvailableFirmware(); err == nil {
		same := req.RunningSHA != nil && strings.EqualFold(*req.RunningSHA, fw.SHA256)
		if !same {
			firmware = gin.H{
				"available": true,
				"version":   fw.Version,
				"size":      fw.Size,
				"sha256":    fw.SHA256,
				"forced":    false,
			}
		}
	} else if err != store.ErrNotFound {
		Err(c, CodeInternal, "internal error")
		return
	}

	OK(c, gin.H{
		"version":  dev.Version,
		"firmware": firmware,
	})
}

// stateBuilder 返回 Server 持有的单例 StateBuilder（懒初始化）。
// 单例使天气客户端的内存缓存跨请求生效，避免每次拉 state 都打上游。
func (s *Server) stateBuilder() *StateBuilder {
	s.builderMu.Lock()
	defer s.builderMu.Unlock()
	if s.builder == nil {
		b := NewStateBuilder(s.Store)
		b.Quotes = s.Quotes
		s.builder = b
	}
	return s.builder
}

// resetStateBuilder 丢弃单例，下次请求按最新 settings 重建（天气 Key/Host/城市变更时调用）。
func (s *Server) resetStateBuilder() {
	s.builderMu.Lock()
	s.builder = nil
	s.builderMu.Unlock()
}

// deviceRegisterHandler 实现 POST /api/v1/device/register（公开，无鉴权）。
// 设备首次启动用 MAC 注册：MAC 作为 device_id（幂等——重复注册复用已有 token），
// 首次注册生成 token 返回。设计依据：契约 §1.4「token 为设备注册时生成的 UUID」，
// 本阶段用 MAC 作唯一标识保证幂等（内网单用户场景，无额外激活码）。
func (s *Server) deviceRegisterHandler(c *gin.Context) {
	var req struct {
		MAC string `json:"mac"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.MAC == "" {
		Err(c, CodeBadRequest, "missing mac")
		return
	}

	// MAC 格式校验（防垃圾 device_id 写入 devices 表）
	if !macPattern.MatchString(req.MAC) {
		Err(c, CodeBadRequest, "invalid mac format")
		return
	}

	dev, err := s.Store.GetDevice(req.MAC)
	if err == store.ErrNotFound {
		// 新设备：生成 token 并落库
		token := newUUID()
		if token == "" {
			Err(c, CodeInternal, "generate token failed")
			return
		}
		now := store.NowUTC()
		dev = &store.Device{
			ID:          req.MAC,
			Token:       token,
			Name:        req.MAC,
			Version:     0,
			Orientation: "landscape",
			CreatedAt:   &now,
		}
		if err := s.Store.PutDevice(dev); err != nil {
			Err(c, CodeInternal, "create device failed")
			return
		}
	} else if err != nil {
		Err(c, CodeInternal, "internal error")
		return
	}

	OK(c, gin.H{"device_id": dev.ID, "token": dev.Token})
}
