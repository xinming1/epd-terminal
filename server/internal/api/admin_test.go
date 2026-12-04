package api

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/store"
)

// newAdminTestServer 建立 admin 接口测试服务。
func newAdminTestServer(t *testing.T) (*store.Store, *Server) {
	t.Helper()
	s, cfg := newTestServer(t)
	srv := &Server{Store: s, Config: cfg}
	return s, srv
}

// TestAdminWriteRequiresBasic 验证无 Basic 凭据访问写接口返回 40100（DoD 1）。
func TestAdminWriteRequiresBasic(t *testing.T) {
	_, srv := newAdminTestServer(t)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("PUT", "/api/v1/admin/settings", bytes.NewBufferString(`{}`))
	c.Request.Header.Set("Content-Type", "application/json")

	// 无 Basic 凭据，直接调 BasicAuth 中间件
	auth := srv.BasicAuth()
	auth(c)

	var resp struct {
		Code int `json:"code"`
	}
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code != 40100 {
		t.Errorf("无 Basic 凭据应返回 40100，实际 %d", resp.Code)
	}
}

// TestMemoCRUDAndBumpVersion 验证备忘增删改查 + 删除后 version+1（DoD 2）。
func TestMemoCRUDAndBumpVersion(t *testing.T) {
	s, srv := newAdminTestServer(t)

	// 记录 dev-1 初始 version
	dev1, _ := s.GetDevice("dev-1")
	initVersion := dev1.Version

	// 新增备忘
	c, w := newGinContext("dev-1")
	body := `{"device_id":"dev-1","text":"记得给爸妈打电话"}`
	c.Request = httptest.NewRequest("POST", "/api/v1/admin/memo", bytes.NewBufferString(body))
	c.Request.Header.Set("Content-Type", "application/json")
	srv.memoPostHandler(c)
	if w.Code != 200 {
		t.Fatalf("新增备忘失败 code=%d", w.Code)
	}
	var createResp struct {
		Code int `json:"code"`
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &createResp)
	memoID := createResp.Data.ID
	if memoID == "" {
		t.Fatalf("新增备忘未返回 id")
	}

	// 查询列表
	list, _ := s.ListMemos("dev-1")
	if len(list) != 1 || list[0].Text != "记得给爸妈打电话" {
		t.Errorf("备忘列表错误：%+v", list)
	}

	// 新增后 version 应 +1
	dev1After, _ := s.GetDevice("dev-1")
	if dev1After.Version != initVersion+1 {
		t.Errorf("新增备忘后 version = %d, want %d", dev1After.Version, initVersion+1)
	}

	// 删除备忘
	c2, w2 := newGinContext("dev-1")
	c2.Request = httptest.NewRequest("DELETE", "/api/v1/admin/memo/"+memoID, nil)
	c2.Params = gin.Params{{Key: "id", Value: memoID}}
	srv.memoDeleteHandler(c2)
	if w2.Code != 200 {
		t.Fatalf("删除备忘失败 code=%d", w2.Code)
	}

	// 删除后 version 应再 +1
	dev1AfterDel, _ := s.GetDevice("dev-1")
	if dev1AfterDel.Version != initVersion+2 {
		t.Errorf("删除备忘后 version = %d, want %d", dev1AfterDel.Version, initVersion+2)
	}

	// 列表应为空
	list2, _ := s.ListMemos("dev-1")
	if len(list2) != 0 {
		t.Errorf("删除后备忘列表应为空，实际 %d 条", len(list2))
	}
}

// TestSettingsTimezoneBumpVersion 验证设置改时区后 version+1（DoD 3）。
func TestSettingsTimezoneBumpVersion(t *testing.T) {
	s, srv := newAdminTestServer(t)

	// 初始时区
	s.PutSetting("tz_name", "Asia/Shanghai")

	dev1, _ := s.GetDevice("dev-1")
	initVersion := dev1.Version

	// 改时区
	c, w := newGinContext("dev-1")
	body := `{"tz_name":"America/New_York"}`
	c.Request = httptest.NewRequest("PUT", "/api/v1/admin/settings", bytes.NewBufferString(body))
	c.Request.Header.Set("Content-Type", "application/json")
	srv.settingsPutHandler(c)
	if w.Code != 200 {
		t.Fatalf("改设置失败 code=%d", w.Code)
	}

	// 时区变更后 version 应 +1
	dev1After, _ := s.GetDevice("dev-1")
	if dev1After.Version != initVersion+1 {
		t.Errorf("改时区后 version = %d, want %d", dev1After.Version, initVersion+1)
	}

	// 非时区设置（如天气城市）不应 bump version
	dev1After2, _ := s.GetDevice("dev-1")
	initV2 := dev1After2.Version
	c2, _ := newGinContext("dev-1")
	body2 := `{"qweather_city":"101020100"}`
	c2.Request = httptest.NewRequest("PUT", "/api/v1/admin/settings", bytes.NewBufferString(body2))
	c2.Request.Header.Set("Content-Type", "application/json")
	srv.settingsPutHandler(c2)
	dev1After3, _ := s.GetDevice("dev-1")
	if dev1After3.Version != initV2 {
		t.Errorf("改非时区设置不应 bump version，实际 %d -> %d", initV2, dev1After3.Version)
	}
}

// TestManualRefreshBumpVersion 验证手动刷新接口后 version 变化（DoD 4）。
func TestManualRefreshBumpVersion(t *testing.T) {
	s, srv := newAdminTestServer(t)

	dev1, _ := s.GetDevice("dev-1")
	initVersion := dev1.Version

	c, w := newGinContext("dev-1")
	c.Request = httptest.NewRequest("PUT", "/api/v1/admin/device/dev-1/refresh", nil)
	c.Params = gin.Params{{Key: "id", Value: "dev-1"}}
	srv.deviceRefreshHandler(c)

	if w.Code != 200 {
		t.Fatalf("手动刷新失败 code=%d", w.Code)
	}

	var resp struct {
		Data struct {
			Version int64 `json:"version"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &resp)

	if resp.Data.Version != initVersion+1 {
		t.Errorf("手动刷新后 version = %d, want %d", resp.Data.Version, initVersion+1)
	}

	// 设备下次拉取能感知 version 变化
	dev1After, _ := s.GetDevice("dev-1")
	if dev1After.Version != initVersion+1 {
		t.Errorf("设备 version 未更新：%d, want %d", dev1After.Version, initVersion+1)
	}
}

// TestDeleteDeviceRevokesToken 验证删除设备 = 吊销 token（DoD 风险项）。
func TestDeleteDeviceRevokesToken(t *testing.T) {
	s, srv := newAdminTestServer(t)

	// 删除前 token 有效
	if _, err := s.GetDeviceByToken("valid-token"); err != nil {
		t.Fatalf("删除前 token 应有效: %v", err)
	}

	// 删除设备
	c, w := newGinContext("dev-1")
	c.Request = httptest.NewRequest("DELETE", "/api/v1/admin/device/dev-1", nil)
	c.Params = gin.Params{{Key: "id", Value: "dev-1"}}
	srv.deviceDeleteHandler(c)
	if w.Code != 200 {
		t.Fatalf("删除设备失败 code=%d", w.Code)
	}

	// 删除后 token 失效（GetDeviceByToken 返回 ErrNotFound）
	if _, err := s.GetDeviceByToken("valid-token"); err == nil {
		t.Errorf("删除设备后 token 应失效")
	}
}
