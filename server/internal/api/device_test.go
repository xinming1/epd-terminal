package api

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/store"
)

// newDeviceTestServer 建立设备接口测试服务（内存库 + 注册设备 + 词库种子）。
// 复用 middleware_test.go 的 newTestServer（已注册 dev-1）。
func newDeviceTestServer(t *testing.T) (*store.Store, *Server) {
	t.Helper()
	s, cfg := newTestServer(t)

	// 补充 dev-2 与词库
	s.PutDevice(&store.Device{ID: "dev-2", Token: "tok-2", Name: "设备2", Version: 0, Orientation: "landscape"})
	s.PutWord(&store.Word{Word: "apple", MeaningZh: "苹果", MeaningEn: "a fruit", Pos: "n", Phonetic: "/ˈæpl/", ExampleEn: "An apple.", ExampleZh: "一个苹果。"})

	srv := &Server{Store: s, Config: cfg}
	return s, srv
}

// newGinContext 构造带鉴权注入的 gin context（直接测 handler，绕过 HTTP）。
func newGinContext(deviceID string) (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/", nil)
	c.Set("device_id", deviceID)
	return c, w
}

// TestStateBuildSchema 验证 GET /state 返回结构含六项字段（DoD 1）。
func TestStateBuildSchema(t *testing.T) {
	s, _ := newDeviceTestServer(t)
	builder := NewStateBuilder(s)
	builder.SetNow(func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) })

	state, err := builder.BuildState("dev-1")
	if err != nil {
		t.Fatalf("BuildState: %v", err)
	}

	b, _ := json.Marshal(state)
	var obj map[string]interface{}
	json.Unmarshal(b, &obj)

	// 契约字段（device_status 已移除，2026-12-02 确认由设备本地渲染）
	for _, k := range []string{"version", "time", "time_bar", "refresh_plan", "modules"} {
		if _, ok := obj[k]; !ok {
			t.Errorf("state 缺少字段 %q", k)
		}
	}
	// screen 也应在
	if _, ok := obj["screen"]; !ok {
		t.Errorf("state 缺少 screen 字段")
	}
	// device_status 不应再下发
	if _, ok := obj["device_status"]; ok {
		t.Errorf("state 不应再包含 device_status 字段（已改为设备本地渲染）")
	}
}

// TestStateETag304 验证 If-None-Match 匹配返回 304（DoD 2）。
func TestStateETag304(t *testing.T) {
	s, srv := newDeviceTestServer(t)
	builder := NewStateBuilder(s)
	builder.SetNow(func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) })

	state, _ := builder.BuildState("dev-1")
	etag := `"` + strconv.FormatInt(state.Version, 10) + `"`

	c, w := newGinContext("dev-1")
	c.Request = httptest.NewRequest("GET", "/api/v1/device/state", nil)
	c.Request.Header.Set("If-None-Match", etag)

	srv.stateHandler(c)

	if w.Code != 304 {
		t.Errorf("If-None-Match 匹配应返回 304，实际 %d", w.Code)
	}
	if w.Body.Len() != 0 {
		t.Errorf("304 响应应为空 body，实际 %d 字节", w.Body.Len())
	}
}

// TestStateETagPresent 验证 state 响应带 ETag 头。
func TestStateETagPresent(t *testing.T) {
	s, srv := newDeviceTestServer(t)
	builder := NewStateBuilder(s)
	builder.SetNow(func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) })

	state, _ := builder.BuildState("dev-1")
	etag := `"` + strconv.FormatInt(state.Version, 10) + `"`

	c, w := newGinContext("dev-1")
	c.Request = httptest.NewRequest("GET", "/api/v1/device/state", nil)

	srv.stateHandler(c)

	if got := w.Header().Get("ETag"); got != etag {
		t.Errorf("ETag = %q, want %q", got, etag)
	}
	if w.Code != 200 {
		t.Errorf("未匹配 If-None-Match 应返回 200，实际 %d", w.Code)
	}
}

// TestVersionIsolation 验证 version 单调递增且多设备隔离（DoD 3）。
func TestVersionIsolation(t *testing.T) {
	s, _ := newDeviceTestServer(t)

	// dev-1 与 dev-2 初始 version 均为 0
	v1, _ := s.BumpVersion("dev-1") // → 1
	v2, _ := s.BumpVersion("dev-1") // → 2

	if v1 != 1 || v2 != 2 {
		t.Errorf("version 递增错误：%d, %d（应 1, 2）", v1, v2)
	}
	// dev-2 不受影响
	dev2, _ := s.GetDevice("dev-2")
	if dev2.Version != 0 {
		t.Errorf("dev-2 version 被 dev-1 影响：%d，want 0", dev2.Version)
	}
}

// TestHeartbeat 验证心跳写入 + 响应含 version + firmware（DoD 4）。
func TestHeartbeat(t *testing.T) {
	s, srv := newDeviceTestServer(t)

	// 注册一个可用固件
	s.PutFirmware(&store.Firmware{Version: "1.0.0", Path: "/tmp/fw.bin", Size: 100, SHA256: "abc", Forced: 0, Status: "available"})

	c, w := newGinContext("dev-1")
	c.Request = httptest.NewRequest("POST", "/api/v1/device/heartbeat", nil)
	c.Request.Header.Set("Content-Type", "application/json")

	srv.heartbeatHandler(c)

	if w.Code != 200 {
		t.Fatalf("心跳应返回 200，实际 %d", w.Code)
	}
	var resp struct {
		Code int `json:"code"`
		Data struct {
			Version  int64 `json:"version"`
			Firmware struct {
				Available bool   `json:"available"`
				Version   string `json:"version"`
				SHA256    string `json:"sha256"`
				Forced    bool   `json:"forced"`
			} `json:"firmware"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code != 0 {
		t.Errorf("心跳 code = %d, want 0", resp.Code)
	}
	// 验证 version 字段存在（用 map 检查字段，version 可为 0）
	var raw map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &raw)
	data, _ := raw["data"].(map[string]interface{})
	if _, ok := data["version"]; !ok {
		t.Errorf("心跳响应缺少 version 字段")
	}
	if !resp.Data.Firmware.Available || resp.Data.Firmware.Version != "1.0.0" {
		t.Errorf("心跳响应固件信息错误：%+v", resp.Data.Firmware)
	}
}

// TestHeartbeatRunningSHA 验证上报的运行哈希与发布版本相同时不再下发固件。
func TestHeartbeatRunningSHA(t *testing.T) {
	s, srv := newDeviceTestServer(t)
	s.PutFirmware(&store.Firmware{Version: "1.0.0", Path: "/tmp/fw.bin", Size: 100, SHA256: "abc", Forced: 0, Status: "available"})

	post := func(body string) bool {
		t.Helper()
		c, w := newGinContext("dev-1")
		c.Request = httptest.NewRequest("POST", "/api/v1/device/heartbeat", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		srv.heartbeatHandler(c)
		if w.Code != 200 {
			t.Fatalf("心跳应返回 200，实际 %d %s", w.Code, w.Body.String())
		}
		var resp struct {
			Data struct {
				Firmware struct {
					Available bool `json:"available"`
				} `json:"firmware"`
			} `json:"data"`
		}
		json.Unmarshal(w.Body.Bytes(), &resp)
		return resp.Data.Firmware.Available
	}

	if !post(`{"running_sha256":"other"}`) {
		t.Error("哈希不同时应下发固件")
	}
	if post(`{"running_sha256":"abc"}`) {
		t.Error("哈希相同时不应下发固件")
	}
	ota, err := s.GetDeviceOTA("dev-1")
	if err != nil {
		t.Fatal(err)
	}
	if ota.RunningSHA256 != "abc" {
		t.Errorf("running_sha256 = %s", ota.RunningSHA256)
	}
}

// TestHeartbeatUnknownDevice 验证未知设备心跳返回 40401（DoD 5）。
func TestHeartbeatUnknownDevice(t *testing.T) {
	s, srv := newDeviceTestServer(t)

	// 直接测 handler 层：device_id 不存在的场景由中间件处理。
	// 这里验证 handler 在设备被删后返回 40401。
	s.DeleteDevice("dev-1")

	c, w := newGinContext("dev-1")
	c.Request = httptest.NewRequest("POST", "/api/v1/device/heartbeat", nil)

	srv.heartbeatHandler(c)

	var resp struct {
		Code int `json:"code"`
	}
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code != 40401 {
		t.Errorf("未知设备心跳 code = %d, want 40401", resp.Code)
	}
}
