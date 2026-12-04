package observability

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/store"
)

// newTestStore 建立内存测试库。
func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// TestRequestLoggerJSON 验证请求日志为合法 JSON 且含 status/耗时（DoD 1 + 4）。
func TestRequestLoggerJSON(t *testing.T) {
	// 捕获 slog 输出到 buffer
	var buf bytes.Buffer
	h := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})
	slog.SetDefault(slog.New(h))

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestLogger())
	r.GET("/test", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/test", nil)
	r.ServeHTTP(w, req)

	// 解析日志
	line := buf.String()
	if line == "" {
		t.Fatalf("未输出日志")
	}
	// 可能有多行，取第一行
	var logEntry map[string]interface{}
	for _, l := range splitLines(line) {
		if err := json.Unmarshal([]byte(l), &logEntry); err == nil {
			break
		}
	}
	if logEntry == nil {
		t.Fatalf("日志不是合法 JSON: %q", line)
	}

	// 含 status 与耗时
	if _, ok := logEntry["status"]; !ok {
		t.Errorf("日志缺少 status 字段")
	}
	if _, ok := logEntry["duration_ms"]; !ok {
		t.Errorf("日志缺少 duration_ms 字段")
	}
	if logEntry["method"] != "GET" || logEntry["path"] != "/test" {
		t.Errorf("日志 method/path 错误: %v %v", logEntry["method"], logEntry["path"])
	}
}

// TestHeartbeatWatcherOffline 验证 last_seen_at 超 24h 后出现 WARN（DoD 2）。
func TestHeartbeatWatcherOffline(t *testing.T) {
	s := newTestStore(t)

	// 注册两个设备：dev-1 30h 前心跳，dev-2 1h 前心跳
	oldTime := time.Now().Add(-30 * time.Hour).UTC().Format(time.RFC3339)
	recentTime := time.Now().Add(-1 * time.Hour).UTC().Format(time.RFC3339)

	s.PutDevice(&store.Device{ID: "dev-1", Token: "t1", LastSeenAt: &oldTime})
	s.PutDevice(&store.Device{ID: "dev-2", Token: "t2", LastSeenAt: &recentTime})

	// 捕获日志
	var buf bytes.Buffer
	h := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})
	slog.SetDefault(slog.New(h))

	w := NewHeartbeatWatcher(s)
	w.SetNow(func() time.Time { return time.Now() })

	offline, err := w.Check()
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	// 只有 dev-1 离线
	if len(offline) != 1 || offline[0] != "dev-1" {
		t.Errorf("离线设备列表错误：%v，want [dev-1]", offline)
	}

	// 日志含 WARN device_offline
	logStr := buf.String()
	if logStr == "" {
		t.Errorf("未输出 WARN 日志")
	}
	var entry map[string]interface{}
	json.Unmarshal([]byte(splitLines(logStr)[0]), &entry)
	if entry["level"] != "WARN" {
		t.Errorf("日志级别 = %v, want WARN", entry["level"])
	}
	if entry["msg"] != "device_offline" {
		t.Errorf("日志 msg = %v, want device_offline", entry["msg"])
	}
}

// TestHeartbeatWatcherFresh 验证未超时设备不触发告警。
func TestHeartbeatWatcherFresh(t *testing.T) {
	s := newTestStore(t)

	recentTime := time.Now().Add(-1 * time.Hour).UTC().Format(time.RFC3339)
	s.PutDevice(&store.Device{ID: "dev-1", Token: "t1", LastSeenAt: &recentTime})

	w := NewHeartbeatWatcher(s)
	w.SetNow(func() time.Time { return time.Now() })

	offline, err := w.Check()
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if len(offline) != 0 {
		t.Errorf("未超时设备不应离线，实际 %v", offline)
	}
}

// TestLogAggregateError 验证聚合失败输出 ERROR（DoD 3）。
func TestLogAggregateError(t *testing.T) {
	var buf bytes.Buffer
	h := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelError})
	slog.SetDefault(slog.New(h))

	LogAggregate("weather", errTest, time.Now())

	logStr := buf.String()
	var entry map[string]interface{}
	json.Unmarshal([]byte(splitLines(logStr)[0]), &entry)
	if entry["level"] != "ERROR" {
		t.Errorf("聚合失败日志级别 = %v, want ERROR", entry["level"])
	}
	if entry["task"] != "weather" {
		t.Errorf("聚合失败日志 task = %v, want weather", entry["task"])
	}
}

var errTest = &testError{}

type testError struct{}

func (e *testError) Error() string { return "upstream timeout" }

// splitLines 按换行拆分日志（处理可能的多行输出）。
func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			if i > start {
				out = append(out, s[start:i])
			}
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}
