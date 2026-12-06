package store

import (
	"path/filepath"
	"testing"
	"time"
)

// newTestStore 打开一个临时内存/文件数据库并执行迁移。
func newTestStore(t *testing.T) *Store {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// TestTablesExist 验证基础表和 device_ota 都存在，字段与 SDS §6.2 一致（含 memos 补充）。
func TestTablesExist(t *testing.T) {
	s := newTestStore(t)
	expected := []string{"devices", "words", "word_daily", "review_progress", "word_done",
		"layouts", "images", "settings", "heartbeats", "firmware", "memos", "device_ota", "device_logs", "quotes"}

	for _, tbl := range expected {
		var name string
		err := s.db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, tbl).Scan(&name)
		if err != nil {
			t.Errorf("表 %s 不存在: %v", tbl, err)
		}
	}

	// 校验关键表字段（PRAGMA table_info）
	checkColumns := func(tbl string, wantCols []string) {
		rows, err := s.db.Query(`PRAGMA table_info(` + tbl + `)`)
		if err != nil {
			t.Fatalf("PRAGMA table_info(%s): %v", tbl, err)
		}
		defer rows.Close()
		got := map[string]bool{}
		for rows.Next() {
			var cid int
			var name, ctype string
			var notnull, pk int
			var dflt interface{}
			if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
				t.Fatal(err)
			}
			got[name] = true
		}
		for _, c := range wantCols {
			if !got[c] {
				t.Errorf("表 %s 缺少字段 %s", tbl, c)
			}
		}
	}

	checkColumns("devices", []string{"id", "token", "name", "version", "orientation", "last_seen_at", "created_at"})
	checkColumns("words", []string{"id", "word", "phonetic", "pos", "meaning_zh", "meaning_en", "example_en", "example_zh", "source"})
	checkColumns("word_daily", []string{"date", "period", "word_id"})
	checkColumns("word_done", []string{"date", "word_id"})
	checkColumns("review_progress", []string{"word_id", "first_learned", "review_count", "next_review_at", "last_reviewed"})
	checkColumns("layouts", []string{"id", "device_id", "orientation", "payload", "updated_at"})
	checkColumns("images", []string{"id", "content_hash", "orig_path", "bitmap_path", "width", "height", "created_at"})
	checkColumns("settings", []string{"key", "value"})
	checkColumns("heartbeats", []string{"device_id", "ts", "rssi", "battery", "ip"})
	checkColumns("firmware", []string{"version", "path", "size", "sha256", "forced", "status", "created_at"})
	checkColumns("memos", []string{"id", "device_id", "text", "created_at", "updated_at"})
	checkColumns("quotes", []string{"id", "text", "source", "author", "fetched_on", "hidden", "created_at"})
	checkColumns("device_ota", []string{"device_id", "running_sha256", "target_version", "stage", "error", "updated_at"})
	checkColumns("device_logs", []string{"id", "device_id", "boot_nonce", "seq", "boot_id", "level", "tag", "message", "uptime_ms", "epoch", "received_at"})
}

// TestMigrationIdempotent 验证重复启动不报错、不丢数据。
func TestMigrationIdempotent(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "test.db")

	s1, err := Open(dsn)
	if err != nil {
		t.Fatalf("首次 Open: %v", err)
	}
	// 写入一条数据
	if err := s1.PutDevice(&Device{ID: "d1", Token: "tok1", Name: "设备1", Orientation: "landscape"}); err != nil {
		t.Fatalf("PutDevice: %v", err)
	}
	s1.Close()

	// 第二次打开（模拟重启），迁移应幂等，且数据不丢
	s2, err := Open(dsn)
	if err != nil {
		t.Fatalf("二次 Open（幂等）: %v", err)
	}
	defer s2.Close()

	d, err := s2.GetDevice("d1")
	if err != nil {
		t.Fatalf("重启后读回 device 失败: %v", err)
	}
	if d.Token != "tok1" {
		t.Errorf("重启后 token 丢失: got %q", d.Token)
	}
}

// TestWriteReadBack 验证 device/word/review 三条数据写读一致。
func TestWriteReadBack(t *testing.T) {
	s := newTestStore(t)

	// device
	if err := s.PutDevice(&Device{ID: "dev-1", Token: "tok-abc", Name: "客厅", Orientation: "landscape"}); err != nil {
		t.Fatal(err)
	}
	gotDev, err := s.GetDevice("dev-1")
	if err != nil {
		t.Fatal(err)
	}
	if gotDev.Token != "tok-abc" || gotDev.Name != "客厅" {
		t.Errorf("device 读回不一致: %+v", gotDev)
	}

	// word
	wid, err := s.PutWord(&Word{Word: "serendipity", Phonetic: "/ˌsɛrənˈdɪpɪti/", Pos: "noun",
		MeaningZh: "意外发现珍宝的运气", ExampleEn: "A stroke of serendipity.", ExampleZh: "机缘巧合。", Source: "词库"})
	if err != nil {
		t.Fatal(err)
	}
	gotWord, err := s.GetWord("serendipity")
	if err != nil {
		t.Fatal(err)
	}
	if gotWord.ID != wid || gotWord.MeaningZh != "意外发现珍宝的运气" {
		t.Errorf("word 读回不一致: %+v", gotWord)
	}

	// review
	today := FormatDate(time.Now())
	if err := s.PutReviewProgress(&ReviewProgress{WordID: wid, FirstLearned: today, ReviewCount: 0, NextReviewAt: today}); err != nil {
		t.Fatal(err)
	}
	gotRev, err := s.GetReviewProgress(wid)
	if err != nil {
		t.Fatal(err)
	}
	if gotRev.ReviewCount != 0 || gotRev.FirstLearned != today {
		t.Errorf("review 读回不一致: %+v", gotRev)
	}
}

// TestReviewDueQuery 验证按 next_review_at 抽选当日复习词。
func TestReviewDueQuery(t *testing.T) {
	s := newTestStore(t)

	// 写入三个词，next_review_at 分别为 昨天/今天/明天
	// 预期：只有「昨天/今天」到期，且按日期升序（昨天排前）
	insert := func(wordID int64, nextDate string) {
		if err := s.PutReviewProgress(&ReviewProgress{WordID: wordID, NextReviewAt: nextDate}); err != nil {
			t.Fatal(err)
		}
	}
	insert(1, "2026-12-01") // 昨天，最早到期
	insert(2, "2026-12-02") // 今天
	insert(3, "2026-12-03") // 明天，未到期

	due, err := s.GetDueReviews("2026-12-02", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 2 {
		t.Fatalf("到期词数量错误: got %d, want 2", len(due))
	}
	// 升序：word_id=1（12-01）应排第一
	if due[0].WordID != 1 {
		t.Errorf("排序错误，最早到期词应为 word_id=1, got %d", due[0].WordID)
	}
	if due[1].WordID != 2 {
		t.Errorf("第二个到期词应为 word_id=2, got %d", due[1].WordID)
	}

	// limit=1 时只抽 1 个（每日复习 1 词）
	one, err := s.GetDueReviews("2026-12-02", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(one) != 1 || one[0].WordID != 1 {
		t.Errorf("limit=1 应只返回最早的 1 个词, got %+v", one)
	}
}
