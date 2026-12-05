package api

import (
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/store"
)

// deviceLogsHandler 实现 POST /api/v1/device/logs。
// 设备在联网窗口自行上传未送达的日志，与心跳报文分开。
func (s *Server) deviceLogsHandler(c *gin.Context) {
	deviceID := DeviceID(c)

	var req struct {
		BootNonce uint32 `json:"boot_nonce"`
		Entries   []struct {
			Seq      uint32 `json:"seq"`
			BootID   uint32 `json:"boot_id"`
			Level    string `json:"level"`
			Tag      string `json:"tag"`
			Msg      string `json:"msg"`
			UptimeMs uint32 `json:"uptime_ms"`
			Epoch    uint32 `json:"epoch"`
		} `json:"entries"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Err(c, CodeBadRequest, "invalid body")
		return
	}
	if req.BootNonce == 0 || len(req.Entries) == 0 || len(req.Entries) > 16 {
		Err(c, CodeBadRequest, "invalid log batch")
		return
	}

	entries := make([]store.DeviceLogEntry, 0, len(req.Entries))
	for _, e := range req.Entries {
		level := strings.ToLower(strings.TrimSpace(e.Level))
		if level != "info" && level != "warn" && level != "error" {
			Err(c, CodeBadRequest, "invalid log level")
			return
		}
		tag := strings.TrimSpace(e.Tag)
		msg := strings.TrimSpace(e.Msg)
		if e.Seq == 0 || tag == "" || msg == "" || utf8.RuneCountInString(tag) > 16 || utf8.RuneCountInString(msg) > 120 {
			Err(c, CodeBadRequest, "invalid log entry")
			return
		}
		entries = append(entries, store.DeviceLogEntry{
			Seq:      e.Seq,
			BootID:   e.BootID,
			Level:    level,
			Tag:      tag,
			Message:  msg,
			UptimeMs: e.UptimeMs,
			Epoch:    e.Epoch,
		})
	}

	accepted, err := s.Store.PutDeviceLogs(deviceID, req.BootNonce, entries)
	if err != nil {
		Err(c, CodeInternal, "internal error")
		return
	}
	OK(c, gin.H{"accepted": accepted})
}

// adminLogsHandler 实现 GET /api/v1/admin/logs。
func (s *Server) adminLogsHandler(c *gin.Context) {
	logs, err := s.Store.ListDeviceLogs(80)
	if err != nil {
		Err(c, CodeInternal, "list logs failed")
		return
	}
	OK(c, gin.H{"logs": logs})
}
