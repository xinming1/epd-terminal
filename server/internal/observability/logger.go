// Package observability 提供结构化日志、请求埋点与心跳离线检测。
package observability

import (
	"log/slog"
	"os"
	"time"

	"github.com/gin-gonic/gin"
)

// Init 初始化全局 slog JSON handler（输出 stdout，Docker 采集）。
func Init(level slog.Level) {
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: level,
		// 不打印 source，避免噪声
	})
	slog.SetDefault(slog.New(h))
}

// Logger 返回默认 logger。
func Logger() *slog.Logger {
	return slog.Default()
}

// RequestLogger gin 中间件：记录每个请求 method/path/status/耗时/device_id。
// 注意：不打印 token、密码等敏感信息。
func RequestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		status := c.Writer.Status()
		duration := time.Since(start)
		deviceID := c.GetString("device_id")

		attrs := []any{
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", status,
			"duration_ms", float64(duration.Microseconds()) / 1000.0,
		}
		if deviceID != "" {
			attrs = append(attrs, "device_id", deviceID)
		}

		if status >= 500 {
			slog.Error("http_request", attrs...)
		} else if status >= 400 {
			slog.Warn("http_request", attrs...)
		} else {
			slog.Info("http_request", attrs...)
		}
	}
}

// LogAggregate 聚合任务日志埋点（成功/失败/耗时）。
func LogAggregate(task string, err error, start time.Time) {
	duration := time.Since(start)
	if err != nil {
		slog.Error("aggregate_failed",
			"task", task,
			"duration_ms", float64(duration.Microseconds())/1000.0,
			"error", err.Error())
		return
	}
	slog.Info("aggregate_ok",
		"task", task,
		"duration_ms", float64(duration.Microseconds())/1000.0)
}

// LogImageProcess 图片处理耗时埋点（超阈值 WARN）。
func LogImageProcess(w, h int, start time.Time, threshold time.Duration) {
	duration := time.Since(start)
	attrs := []any{
		"width", w,
		"height", h,
		"duration_ms", float64(duration.Microseconds()) / 1000.0,
	}
	if duration > threshold {
		slog.Warn("image_process_slow", attrs...)
	} else {
		slog.Debug("image_process", attrs...)
	}
}
