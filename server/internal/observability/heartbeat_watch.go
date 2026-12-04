package observability

import (
	"log/slog"
	"time"

	"esp-epd-server/internal/store"
)

// HeartbeatWatcher 心跳超时检测：扫描 last_seen_at 超阈值设备，记 WARN。
type HeartbeatWatcher struct {
	store *store.Store

	// now 注入时钟（单测）。
	now func() time.Time

	// Timeout 离线判定阈值（默认 24h）。
	Timeout time.Duration

	// Notify 预留告警钩子（webhook/邮件），空则仅记日志。
	Notify func(deviceID string, lastSeen time.Time)
}

// NewHeartbeatWatcher 构造心跳检测器。
func NewHeartbeatWatcher(s *store.Store) *HeartbeatWatcher {
	return &HeartbeatWatcher{
		store:   s,
		now:     time.Now,
		Timeout: 24 * time.Hour,
	}
}

// SetNow 注入时钟（单测）。
func (w *HeartbeatWatcher) SetNow(fn func() time.Time) { w.now = fn }

// Check 扫描一次，对超时设备记 WARN 并触发钩子。返回离线设备列表。
func (w *HeartbeatWatcher) Check() ([]string, error) {
	devices, err := w.store.ListDevices()
	if err != nil {
		return nil, err
	}

	now := w.now()
	var offline []string
	for _, d := range devices {
		if d.LastSeenAt == nil || *d.LastSeenAt == "" {
			// 从未心跳过的设备（可能是刚注册未上线），跳过
			continue
		}
		lastSeen, err := time.Parse(time.RFC3339, *d.LastSeenAt)
		if err != nil {
			continue
		}
		if now.Sub(lastSeen) > w.Timeout {
			slog.Warn("device_offline",
				"device_id", d.ID,
				"last_seen_at", *d.LastSeenAt,
				"offline_since", lastSeen.Format(time.RFC3339))
			offline = append(offline, d.ID)
			if w.Notify != nil {
				w.Notify(d.ID, lastSeen)
			}
		}
	}
	return offline, nil
}

// Run 后台循环扫描（供 main 启动，间隔 interval）。
func (w *HeartbeatWatcher) Run(interval time.Duration, stop <-chan struct{}) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if _, err := w.Check(); err != nil {
				slog.Error("heartbeat_watch_failed", "error", err.Error())
			}
		case <-stop:
			return
		}
	}
}
