package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/config"
	"esp-epd-server/internal/store"
)

func newTestServer(t *testing.T) (*store.Store, *config.Config) {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	// 注册一个测试设备
	if err := s.PutDevice(&store.Device{ID: "dev-1", Token: "valid-token", Name: "测试设备", Orientation: "landscape"}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Port:      "8080",
		DBPath:    "",
		AdminUser: "admin",
		AdminPass: "secret",
	}
	return s, cfg
}

func doReq(t *testing.T, r http.Handler, method, path, authHeader string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func decodeCode(t *testing.T, w *httptest.ResponseRecorder) int {
	t.Helper()
	var body struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应非 JSON: %v, body=%s", err, w.Body.String())
	}
	return body.Code
}

func TestDeviceAuthNoToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, cfg := newTestServer(t)
	r := NewRouter(s, cfg)

	// 无 token → 40100
	w := doReq(t, r, "GET", "/api/v1/device/state", "")
	if w.Code != http.StatusUnauthorized {
		t.Errorf("HTTP 状态码应为 401, got %d", w.Code)
	}
	if c := decodeCode(t, w); c != CodeUnauthorized {
		t.Errorf("业务码应为 40100, got %d", c)
	}
}

func TestDeviceAuthWrongToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, cfg := newTestServer(t)
	r := NewRouter(s, cfg)

	// 错误 token（格式合法但设备不存在）→ 40401
	w := doReq(t, r, "GET", "/api/v1/device/state", "Bearer wrong-token")
	if c := decodeCode(t, w); c != CodeDeviceUnknown {
		t.Errorf("错误 token 应返回 40401, got %d", c)
	}
}

func TestDeviceAuthValidToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, cfg := newTestServer(t)
	r := NewRouter(s, cfg)

	// 正确 token → 放行（200，占位 handler 返回 code 0）
	w := doReq(t, r, "GET", "/api/v1/device/state", "Bearer valid-token")
	if c := decodeCode(t, w); c != CodeOK {
		t.Errorf("正确 token 应返回 0, got %d", c)
	}
}

func TestAdminAuthNoBasic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, cfg := newTestServer(t)
	r := NewRouter(s, cfg)

	// 写接口无 Basic → 40100
	w := doReq(t, r, "PUT", "/api/v1/admin/layout", "")
	if c := decodeCode(t, w); c != CodeUnauthorized {
		t.Errorf("admin 写无凭据应返回 40100, got %d", c)
	}
}

func TestAdminAuthValidBasic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, cfg := newTestServer(t)
	r := NewRouter(s, cfg)

	// 正确 Basic → 放行（用合法 body 的 settings 接口验证）
	cred := base64.StdEncoding.EncodeToString([]byte("admin:secret"))
	body := strings.NewReader(`{"qweather_city":"101010100"}`)
	req := httptest.NewRequest("PUT", "/api/v1/admin/settings", body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Basic "+cred)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if c := decodeCode(t, w); c != CodeOK {
		t.Errorf("正确 Basic 应返回 0, got %d", c)
	}
}

func TestAdminAuthWrongBasic(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, cfg := newTestServer(t)
	r := NewRouter(s, cfg)

	cred := base64.StdEncoding.EncodeToString([]byte("admin:wrong"))
	w := doReq(t, r, "PUT", "/api/v1/admin/layout", "Basic "+cred)
	if c := decodeCode(t, w); c != CodeUnauthorized {
		t.Errorf("错误 Basic 应返回 40100, got %d", c)
	}
}
