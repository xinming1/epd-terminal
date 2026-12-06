package api

import (
	"io/fs"
	"net/http"
	"os"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/aggregator"
	"esp-epd-server/internal/config"
	"esp-epd-server/internal/observability"
	"esp-epd-server/internal/store"
	"esp-epd-server/web"
)

// NewRouter 构建 gin 路由。
// 路由分组：
//   - /api/v1/device/* → DeviceAuth（Bearer token）
//   - /api/v1/admin/*  → BasicAuth（管理后台；读接口可配开放）
//
// 管理后台「读接口可开放、写必须鉴权」在 admin 分组内显式区分。
func NewRouter(s *store.Store, cfg *config.Config) *gin.Engine {
	srv := &Server{Store: s, Config: cfg}
	// 集成测试通过该环境变量关掉外网拉取。生产不设置。
	if os.Getenv("EPD_DISABLE_QUOTE_FETCH") != "1" {
		srv.Quotes = aggregator.NewQuoteClient(nil)
	}

	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(observability.RequestLogger())

	v1 := r.Group("/api/v1")

	// ---------- 设备注册（公开，无鉴权；设备首次激活用） ----------
	v1.POST("/device/register", srv.deviceRegisterHandler)

	// ---------- Device 接口（Bearer） ----------
	device := v1.Group("/device")
	device.Use(srv.DeviceAuth())
	{
		device.GET("/state", srv.stateHandler)          // T08
		device.GET("/version", srv.versionHandler)      // T08
		device.POST("/heartbeat", srv.heartbeatHandler) // T08
		device.POST("/logs", srv.deviceLogsHandler)     // 设备日志，与心跳分开上传
		// 通配 *id：拼合图 id 形如 composed/<hash>（含斜杠），:id 无法匹配
		device.GET("/image/*id", srv.imageDownloadHandler)         // T07/T08 三色位图下载
		device.GET("/firmware/part", srv.firmwarePartHandler)      // T09
		device.POST("/firmware/result", srv.firmwareResultHandler) // T09
	}

	// ---------- Admin 接口（Basic） ----------
	admin := v1.Group("/admin")

	// 写接口：强制 BasicAuth。
	adminWrite := admin.Group("")
	adminWrite.Use(srv.BasicAuth())
	{
		adminWrite.PUT("/layout", srv.layoutPutHandler)       // T10
		adminWrite.POST("/memo", srv.memoPostHandler)         // T10
		adminWrite.DELETE("/memo/:id", srv.memoDeleteHandler) // T10
		adminWrite.POST("/quote/:id/hidden", srv.quoteHiddenHandler)
		adminWrite.POST("/quote/:id/show", srv.quoteShowHandler)
		adminWrite.POST("/quote/:id/pin", srv.quotePinHandler)
		adminWrite.POST("/image", srv.imageUploadHandler)                         // T10
		adminWrite.DELETE("/image/:id", srv.imageDeleteHandler)                   // T10
		adminWrite.PUT("/settings", srv.settingsPutHandler)                       // T10
		adminWrite.POST("/weather/city/search", srv.weatherCitySearchPostHandler) // 城市搜索（带表单 key/host）
		adminWrite.POST("/words/import", srv.wordsImportHandler)                  // 词库导入
		adminWrite.POST("/words/today/learned", srv.wordsTodayLearnedHandler)     // 标记今日词已学并刷新设备
		adminWrite.POST("/bundle", srv.bundleImportHandler)                       // 一次性数据包导入
		adminWrite.POST("/preview", srv.previewHandler)                           // 画面预览（可带未保存草稿）
		adminWrite.PUT("/device/:id", srv.devicePutHandler)                       // T10
		adminWrite.DELETE("/device/:id", srv.deviceDeleteHandler)                 // T10
		adminWrite.PUT("/device/:id/refresh", srv.deviceRefreshHandler)           // T10
		adminWrite.POST("/firmware", srv.firmwareUploadHandler)                   // T09
		adminWrite.PUT("/firmware/:version/status", srv.firmwareStatusHandler)    // T09
		adminWrite.DELETE("/firmware/:version", srv.firmwareDeleteHandler)
	}

	// 读接口：默认需 Basic；ADMIN_READ_PUBLIC=true 时开放。
	adminRead := admin.Group("")
	if !cfg.AdminReadPublic {
		adminRead.Use(srv.BasicAuth())
	}
	{
		adminRead.GET("/layout", srv.layoutGetHandler) // T10
		adminRead.GET("/memo", srv.memoListHandler)    // T10
		adminRead.GET("/quote", srv.quoteListHandler)
		adminRead.GET("/image", srv.imageListHandler)                // T10
		adminRead.GET("/image/:id/file", srv.imageFileHandler)       // 原图读取（缩略图回填）
		adminRead.GET("/settings", srv.settingsGetHandler)           // T10
		adminRead.GET("/weather/city", srv.weatherCitySearchHandler) // 城市搜索
		adminRead.GET("/words", srv.wordsStatsHandler)               // 词库统计
		adminRead.GET("/words/today", srv.wordsTodayHandler)         // 今日单词预览
		adminRead.GET("/preview/image/*id", srv.previewImageHandler) // 预览用拼合图 PNG
		adminRead.GET("/device", srv.deviceListHandler)              // T10
		adminRead.GET("/firmware", srv.firmwareListHandler)          // T09
		adminRead.GET("/logs", srv.adminLogsHandler)                 // 设备日志
	}

	// ---------- 管理后台前端（T19，go:embed 内嵌） ----------
	registerWeb(r)

	return r
}

// registerWeb 注册管理后台前端页面与静态资源（T19）。
// GET / 与 GET /index.html 返回内嵌的 index.html（Vue 3 CDN 单页应用）。
func registerWeb(r *gin.Engine) {
	sub, err := fs.Sub(web.FS(), ".")
	if err != nil {
		// 内嵌失败不应阻断 API 服务，仅记录告警（此处无 logger 依赖，静默降级）。
		return
	}
	htmlBytes, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		return
	}

	handler := func(c *gin.Context) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", htmlBytes)
	}

	r.GET("/", handler)
	r.GET("/index.html", handler)
}
