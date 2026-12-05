package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeviceLogsUploadAndList(t *testing.T) {
	_, srv := newDeviceTestServer(t)

	post := func(body string) (int, int) {
		t.Helper()
		c, w := newGinContext("dev-1")
		c.Request = httptest.NewRequest("POST", "/api/v1/device/logs", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		srv.deviceLogsHandler(c)
		var resp struct {
			Code int `json:"code"`
			Data struct {
				Accepted int `json:"accepted"`
			} `json:"data"`
		}
		json.Unmarshal(w.Body.Bytes(), &resp)
		return resp.Code, resp.Data.Accepted
	}

	body := `{"boot_nonce":42,"entries":[
		{"seq":1,"boot_id":2,"level":"error","tag":"reset","msg":"reset=panic boot=2","uptime_ms":12,"epoch":0},
		{"seq":2,"boot_id":2,"level":"info","tag":"battery","msg":"raw=2686/2600-2750 mv=1640 fw=3.38 pct=32 chg=0","uptime_ms":900,"epoch":1730000000}
	]}`
	code, accepted := post(body)
	if code != 0 || accepted != 2 {
		t.Fatalf("首次上传 code=%d accepted=%d", code, accepted)
	}

	code, accepted = post(body)
	if code != 0 || accepted != 0 {
		t.Fatalf("重复上传应忽略 code=%d accepted=%d", code, accepted)
	}

	c, w := newGinContext("dev-1")
	c.Request = httptest.NewRequest("GET", "/api/v1/admin/logs", nil)
	srv.adminLogsHandler(c)
	var listed struct {
		Code int `json:"code"`
		Data struct {
			Logs []struct {
				Level   string `json:"level"`
				Tag     string `json:"tag"`
				Message string `json:"message"`
				Seq     int64  `json:"seq"`
			} `json:"logs"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &listed)
	if listed.Code != 0 || len(listed.Data.Logs) != 2 {
		t.Fatalf("日志列表 code=%d len=%d body=%s", listed.Code, len(listed.Data.Logs), w.Body.String())
	}
	if listed.Data.Logs[0].Seq != 2 || listed.Data.Logs[0].Tag != "battery" {
		t.Fatalf("最新一条应是电量采样，实际 %+v", listed.Data.Logs[0])
	}
	if listed.Data.Logs[1].Level != "error" || listed.Data.Logs[1].Tag != "reset" {
		t.Fatalf("第二条应是复位错误，实际 %+v", listed.Data.Logs[1])
	}

	code, _ = post(`{"boot_nonce":42,"entries":[{"seq":3,"boot_id":2,"level":"fatal","tag":"x","msg":"no"}]}`)
	if code != 40001 {
		t.Fatalf("非法级别 code=%d, want 40001", code)
	}
}
