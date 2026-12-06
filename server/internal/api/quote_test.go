package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/aggregator"
	"esp-epd-server/internal/store"
)

func TestMain(m *testing.M) {
	os.Setenv("EPD_DISABLE_QUOTE_FETCH", "1")
	os.Exit(m.Run())
}

func TestFooterPrefersQuote(t *testing.T) {
	s, cfg := newTestServer(t)
	srv := &Server{Store: s, Config: cfg}
	if err := s.PutMemo(&store.Memo{ID: "m1", DeviceID: "dev-1", Text: "买牛奶", CreatedAt: "2026-12-03T01:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertQuoteFetch(&store.Quote{
		ID: "q1", Text: "屏幕上的一句", FetchedOn: "2026-12-05", CreatedAt: "2026-12-05T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	st, err := srv.stateBuilder().BuildStatePreview("dev-1", PreviewOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := memoText(t, st); got != "屏幕上的一句" {
		t.Fatalf("底栏应只显示句子, got %q", got)
	}
}

func TestHeartbeatBumpOnlyWhenQuoteChanges(t *testing.T) {
	s, cfg := newTestServer(t)
	if err := s.PutDevice(&store.Device{ID: "dev-2", Token: "tok-2", Name: "设备2", Orientation: "landscape"}); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		id := "q1"
		text := "第一句"
		if n > 1 {
			id = "q2"
			text = "第二句"
		}
		_, _ = w.Write([]byte(`{"uuid":"` + id + `","hitokoto":"` + text + `","from":"书","from_who":"某人"}`))
	}))
	defer upstream.Close()

	srv := &Server{Store: s, Config: cfg, Quotes: aggregator.NewQuoteClient(upstream.Client())}
	srv.Quotes.Endpoint = upstream.URL
	b := NewStateBuilder(s)
	b.Quotes = srv.Quotes
	day := time.Date(2026, 12, 5, 2, 0, 0, 0, time.UTC)
	b.SetNow(func() time.Time { return day })
	srv.builder = b

	postHeartbeat(t, srv)
	assertVersion(t, s, "dev-1", 1)
	assertVersion(t, s, "dev-2", 1)
	postHeartbeat(t, srv)
	assertVersion(t, s, "dev-1", 1)
	if hits.Load() != 1 {
		t.Fatalf("同一天应只请求一次, hits=%d", hits.Load())
	}

	if err := s.PutSetting(store.SettingQuotePinID, "q1"); err != nil {
		t.Fatal(err)
	}
	day = time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	postHeartbeat(t, srv)
	assertVersion(t, s, "dev-1", 1)
	got, err := s.DisplayQuote()
	if err != nil || got.ID != "q1" {
		t.Fatalf("默认句应留在屏幕上, got %+v err %v", got, err)
	}
	if _, err := s.GetQuote("q2"); err != nil {
		t.Fatalf("新句子应入库: %v", err)
	}
}

func TestHidePinnedQuoteFallsBack(t *testing.T) {
	s, srv := newAdminTestServer(t)
	if err := s.UpsertQuoteFetch(&store.Quote{ID: "old", Text: "旧句", FetchedOn: "2026-12-04", CreatedAt: "2026-12-04T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertQuoteFetch(&store.Quote{ID: "new", Text: "新句", FetchedOn: "2026-12-05", CreatedAt: "2026-12-05T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSetting(store.SettingQuotePinID, "old"); err != nil {
		t.Fatal(err)
	}

	w := callQuote(t, srv.quoteHiddenHandler, "POST", "/api/v1/admin/quote/old/hidden", `{"hidden":true}`, "old")
	if w.Code != 200 {
		t.Fatalf("隐藏失败 %d %s", w.Code, w.Body.String())
	}
	assertVersion(t, s, "dev-1", 1)
	got, err := s.DisplayQuote()
	if err != nil || got.ID != "new" {
		t.Fatalf("隐藏默认句后应显示上一条未隐藏的, got %+v err %v", got, err)
	}
	pin, _ := s.GetSetting(store.SettingQuotePinID)
	if pin != "" {
		t.Fatalf("默认指针应清掉, got %q", pin)
	}

	// 已有默认时，「展示」不改屏幕。
	if err := s.UpsertQuoteFetch(&store.Quote{ID: "mid", Text: "中间一句", FetchedOn: "2026-12-03", CreatedAt: "2026-12-03T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSetting(store.SettingQuotePinID, "new"); err != nil {
		t.Fatal(err)
	}
	w = callQuote(t, srv.quoteShowHandler, "POST", "/api/v1/admin/quote/mid/show", `{}`, "mid")
	if w.Code != 200 {
		t.Fatalf("展示失败 %d %s", w.Code, w.Body.String())
	}
	var resp struct {
		Data struct {
			Applied bool `json:"applied"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Data.Applied {
		t.Fatal("已有默认句时展示不应生效")
	}
	assertVersion(t, s, "dev-1", 1)
}

func postHeartbeat(t *testing.T, srv *Server) {
	t.Helper()
	c, w := newGinContext("dev-1")
	c.Request = httptest.NewRequest("POST", "/api/v1/device/heartbeat", strings.NewReader(`{}`))
	c.Request.Header.Set("Content-Type", "application/json")
	srv.heartbeatHandler(c)
	if w.Code != 200 {
		t.Fatalf("heartbeat %d %s", w.Code, w.Body.String())
	}
}

func callQuote(t *testing.T, h func(*gin.Context), method, path, body, id string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: id}}
	h(c)
	return w
}

func assertVersion(t *testing.T, s *store.Store, id string, want int64) {
	t.Helper()
	dev, err := s.GetDevice(id)
	if err != nil {
		t.Fatal(err)
	}
	if dev.Version != want {
		t.Fatalf("%s version = %d, want %d", id, dev.Version, want)
	}
}

func memoText(t *testing.T, st *State) string {
	t.Helper()
	for _, m := range st.Modules {
		if m.Type != "memo" {
			continue
		}
		data, _ := m.Data.(map[string]interface{})
		text, _ := data["text"].(string)
		return text
	}
	t.Fatal("没有 memo 模块")
	return ""
}
