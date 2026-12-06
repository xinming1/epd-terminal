package api

import (
	"strings"
	"sync"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/aggregator"
	"esp-epd-server/internal/config"
	"esp-epd-server/internal/store"
)

// Server 聚合 API 依赖（配置、store），供中间件与 handler 使用。
type Server struct {
	Store  *store.Store
	Config *config.Config
	// Quotes 每日一句。测试里留空，避免访问一言。
	Quotes *aggregator.QuoteClient

	// 单例 StateBuilder（懒初始化）：保证天气内存缓存跨请求生效。
	// 天气相关设置变更时调用 resetStateBuilder 重建。
	builderMu sync.Mutex
	builder   *StateBuilder
}

// BasicAuth 管理后台 Basic 鉴权中间件。
// 校验 Authorization: Basic base64(user:pass)，失败返回 40100。
func (s *Server) BasicAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		user, pass, ok := c.Request.BasicAuth()
		if !ok || user == "" {
			Err(c, CodeUnauthorized, "unauthorized")
			c.Abort()
			return
		}
		cu, cp := s.Config.AdminUser, s.Config.AdminPass
		if user != cu || pass != cp {
			Err(c, CodeUnauthorized, "unauthorized")
			c.Abort()
			return
		}
		c.Next()
	}
}

// DeviceAuth 设备 Bearer token 鉴权中间件。
// 解析 Authorization: Bearer <token>，查 devices 表识别 device_id。
//   - 缺头/解析失败 → 40100
//   - token 合法但设备不存在 → 40401（待重新注册）
//   - 成功 → 注入 device_id 到 context
func (s *Server) DeviceAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := parseBearer(c)
		if !ok {
			Err(c, CodeUnauthorized, "unauthorized")
			c.Abort()
			return
		}
		dev, err := s.Store.GetDeviceByToken(token)
		if err != nil {
			if err == store.ErrNotFound {
				Err(c, CodeDeviceUnknown, "device not registered")
				c.Abort()
				return
			}
			Err(c, CodeInternal, "internal error")
			c.Abort()
			return
		}
		c.Set("device_id", dev.ID)
		c.Next()
	}
}

// parseBearer 从 Authorization 头解析 Bearer token。
func parseBearer(c *gin.Context) (string, bool) {
	h := c.GetHeader("Authorization")
	if h == "" {
		return "", false
	}
	parts := strings.SplitN(h, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(parts[1])
	if token == "" {
		return "", false
	}
	return token, true
}

// DeviceID 从 context 取出注入的 device_id。
func DeviceID(c *gin.Context) string {
	v, _ := c.Get("device_id")
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// noopHandler 用于尚未实现业务逻辑的占位 handler（T04~T10 填充）。
func noopHandler(c *gin.Context) {
	OK(c, gin.H{})
}
