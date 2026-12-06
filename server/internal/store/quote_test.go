package store

import "testing"

func TestDisplayQuoteResolution(t *testing.T) {
	s := newTestStore(t)
	older := &Quote{ID: "old", Text: "旧的一句", Source: "书", FetchedOn: "2026-12-04", CreatedAt: "2026-12-04T00:00:00Z"}
	newer := &Quote{ID: "new", Text: "新的一句", Source: "电影", FetchedOn: "2026-12-05", CreatedAt: "2026-12-05T00:00:00Z"}
	if err := s.UpsertQuoteFetch(older); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertQuoteFetch(newer); err != nil {
		t.Fatal(err)
	}

	got, err := s.DisplayQuote()
	if err != nil || got.ID != "new" {
		t.Fatalf("无选择时应显示最近一句, got %+v err %v", got, err)
	}

	if err := s.PutSetting(SettingQuotePinID, "old"); err != nil {
		t.Fatal(err)
	}
	got, err = s.DisplayQuote()
	if err != nil || got.ID != "old" {
		t.Fatalf("默认句应优先, got %+v err %v", got, err)
	}

	if err := s.SetQuoteHidden("old", true); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearSettingIf(SettingQuotePinID, "old"); err != nil {
		t.Fatal(err)
	}
	got, err = s.DisplayQuote()
	if err != nil || got.ID != "new" {
		t.Fatalf("隐藏默认句后应回到最近未隐藏的, got %+v err %v", got, err)
	}

	// 同一 uuid 再次拉取只改日期，不把已隐藏的打开。
	older.FetchedOn = "2026-12-06"
	if err := s.UpsertQuoteFetch(older); err != nil {
		t.Fatal(err)
	}
	again, err := s.GetQuote("old")
	if err != nil {
		t.Fatal(err)
	}
	if !again.Hidden || again.FetchedOn != "2026-12-06" {
		t.Fatalf("重复拉取应保留隐藏并更新日期, got %+v", again)
	}
}
