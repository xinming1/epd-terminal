package aggregator

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"esp-epd-server/internal/store"
)

func TestEnsureTodayOnceAndNextDay(t *testing.T) {
	s := openQuoteStore(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		id := "day1"
		text := "第一天的句子"
		if n > 1 {
			id = "day2"
			text = "第二天的句子"
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"uuid":"` + id + `","hitokoto":"` + text + `","from":"小说","from_who":"作者"}`))
	}))
	defer srv.Close()

	c := NewQuoteClient(srv.Client())
	c.Endpoint = srv.URL

	changed, err := c.EnsureToday(s, "2026-12-05")
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("第一句应改变屏幕")
	}
	changed, err = c.EnsureToday(s, "2026-12-05")
	if err != nil {
		t.Fatal(err)
	}
	if changed || hits.Load() != 1 {
		t.Fatalf("同一天不应再请求上游 hits=%d changed=%v", hits.Load(), changed)
	}

	if err := s.PutSetting(store.SettingQuoteShowID, "day1"); err != nil {
		t.Fatal(err)
	}
	changed, err = c.EnsureToday(s, "2026-12-06")
	if err != nil {
		t.Fatal(err)
	}
	if !changed || hits.Load() != 2 {
		t.Fatalf("新的一天应再请求并换句 hits=%d changed=%v", hits.Load(), changed)
	}
	show, _ := s.GetSetting(store.SettingQuoteShowID)
	if show != "" {
		t.Fatalf("新的一天应清掉临时选择, got %q", show)
	}
	got, err := s.DisplayQuote()
	if err != nil || got.ID != "day2" {
		t.Fatalf("应显示新句子, got %+v err %v", got, err)
	}
}

func TestEnsureTodayKeepsPin(t *testing.T) {
	s := openQuoteStore(t)
	pinned := &store.Quote{ID: "pin", Text: "就看这句", FetchedOn: "2026-12-01", CreatedAt: "2026-12-01T00:00:00Z"}
	if err := s.UpsertQuoteFetch(pinned); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSetting(store.SettingQuotePinID, "pin"); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"uuid":"fresh","hitokoto":"新拉到的","from":"电影","from_who":null}`))
	}))
	defer srv.Close()
	c := NewQuoteClient(srv.Client())
	c.Endpoint = srv.URL

	changed, err := c.EnsureToday(s, "2026-12-05")
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("有默认句时不应改变屏幕")
	}
	got, err := s.DisplayQuote()
	if err != nil || got.ID != "pin" {
		t.Fatalf("屏幕应仍是默认句, got %+v err %v", got, err)
	}
	fresh, err := s.GetQuote("fresh")
	if err != nil || fresh.FetchedOn != "2026-12-05" || fresh.Author != "" {
		t.Fatalf("新句子应入库, got %+v err %v", fresh, err)
	}
}

func TestEnsureTodayHiddenDuplicateKeepsShow(t *testing.T) {
	s := openQuoteStore(t)
	kept := &store.Quote{ID: "keep", Text: "先看这句", FetchedOn: "2026-12-04", CreatedAt: "2026-12-04T00:00:00Z"}
	hidden := &store.Quote{ID: "hide", Text: "不想看", FetchedOn: "2026-12-03", CreatedAt: "2026-12-03T00:00:00Z"}
	if err := s.UpsertQuoteFetch(kept); err != nil || s.UpsertQuoteFetch(hidden) != nil {
		t.Fatal(err)
	}
	if err := s.SetQuoteHidden("hide", true); err != nil {
		t.Fatal(err)
	}
	if err := s.PutSetting(store.SettingQuoteShowID, "keep"); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"uuid":"hide","hitokoto":"不想看","from":"网络","from_who":""}`))
	}))
	defer srv.Close()
	c := NewQuoteClient(srv.Client())
	c.Endpoint = srv.URL

	changed, err := c.EnsureToday(s, "2026-12-05")
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("拉到已隐藏句子时屏幕不应变")
	}
	show, _ := s.GetSetting(store.SettingQuoteShowID)
	if show != "keep" {
		t.Fatalf("临时选择应保留, got %q", show)
	}
	again, err := s.GetQuote("hide")
	if err != nil || !again.Hidden || again.FetchedOn != "2026-12-05" {
		t.Fatalf("隐藏句应更新日期且保持隐藏, got %+v err %v", again, err)
	}
}

func openQuoteStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(t.TempDir() + "/q.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
