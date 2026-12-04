package api

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"esp-epd-server/internal/aggregator"
	"esp-epd-server/internal/store"
)

// wordModuleData 取出 state 中 word 模块的 data。
func wordModuleData(t *testing.T, st *State) map[string]interface{} {
	t.Helper()
	for _, m := range st.Modules {
		if m.Type == "word" {
			d, ok := m.Data.(map[string]interface{})
			if !ok {
				t.Fatalf("word 模块 data 类型异常: %T", m.Data)
			}
			return d
		}
	}
	t.Fatalf("state 中没有 word 模块")
	return nil
}

// TestShownWordBecomesLearned 验证：设备拉取 state 时，今日新词自动记为已学（进入复习计划）。
func TestShownWordBecomesLearned(t *testing.T) {
	s, _ := newDeviceTestServer(t)
	b := NewStateBuilder(s)
	// 10:00 UTC = 设备本地 18:00（东八区）→ pm 时段
	b.SetNow(func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) })

	if _, err := b.BuildState("dev-1"); err != nil {
		t.Fatalf("BuildState: %v", err)
	}
	id, err := s.GetDailyWord("2026-12-02", "pm")
	if err != nil {
		t.Fatalf("GetDailyWord: %v", err)
	}
	prog, err := s.GetReviewProgress(id)
	if err != nil {
		t.Fatalf("今日词应已记为已学，但 GetReviewProgress 报错: %v", err)
	}
	if prog.FirstLearned != "2026-12-02" || prog.NextReviewAt != "2026-12-03" || prog.ReviewCount != 0 {
		t.Errorf("复习进度 = %+v, want first_learned=12-02 next=12-03 count=0", prog)
	}
}

// TestPreviewDoesNotLearn 验证：后台预览（DryRun）不产生学习记录。
func TestPreviewDoesNotLearn(t *testing.T) {
	s, _ := newDeviceTestServer(t)
	b := NewStateBuilder(s)
	b.SetNow(func() time.Time { return time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC) })

	if _, err := b.BuildStatePreview("dev-1", PreviewOptions{DryRun: true}); err != nil {
		t.Fatalf("BuildStatePreview: %v", err)
	}
	id, err := s.GetDailyWord("2026-12-05", "pm")
	if err != nil {
		t.Fatalf("GetDailyWord: %v", err)
	}
	if _, err := s.GetReviewProgress(id); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("预览不应写入复习进度，实际 err=%v", err)
	}
}

// seedWords 往词库里补 n 个词，让按日期哈希选词不会总落在同一个词上。
func seedWords(t *testing.T, s *store.Store, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		_, err := s.PutWord(&store.Word{
			Word:      fmt.Sprintf("word%02d", i),
			MeaningZh: "释义",
			Pos:       "n",
			ExampleEn: "An example.",
			ExampleZh: "一个例句。",
		})
		if err != nil {
			t.Fatalf("PutWord: %v", err)
		}
	}
}

// wordItems 取出 word 模块 data.words 列表。
func wordItems(t *testing.T, st *State) []aggregator.WordItem {
	t.Helper()
	items, ok := wordModuleData(t, st)["words"].([]aggregator.WordItem)
	if !ok {
		t.Fatalf("data.words 类型异常: %T", wordModuleData(t, st)["words"])
	}
	return items
}

// reviewItems 取出 words 中 kind=review 的词条。
func reviewItems(items []aggregator.WordItem) []aggregator.WordItem {
	var out []aggregator.WordItem
	for _, it := range items {
		if it.Kind == aggregator.WordKindReview {
			out = append(out, it)
		}
	}
	return out
}

// progressByWord 按单词文本取复习进度。
func progressByWord(t *testing.T, s *store.Store, word string) *store.ReviewProgress {
	t.Helper()
	w, err := s.GetWord(word)
	if err != nil {
		t.Fatalf("GetWord(%q): %v", word, err)
	}
	prog, err := s.GetReviewProgress(w.ID)
	if err != nil {
		t.Fatalf("GetReviewProgress(%q): %v", word, err)
	}
	return prog
}

// TestLearnedWordShowsAsReviewNextDay 端到端：第 1 天下发的新词，第 2 天作为复习词出现。
func TestLearnedWordShowsAsReviewNextDay(t *testing.T) {
	s, _ := newDeviceTestServer(t)
	seedWords(t, s, 30)
	b := NewStateBuilder(s)

	// 第 1 天：下发今日新词，自动记为已学
	b.SetNow(func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) })
	st1, err := b.BuildState("dev-1")
	if err != nil {
		t.Fatalf("BuildState day1: %v", err)
	}
	day1 := wordItems(t, st1)
	if len(day1) == 0 || day1[0].Kind != aggregator.WordKindNew {
		t.Fatalf("第 1 天列表应以新词开头，实际 %+v", day1)
	}
	if len(reviewItems(day1)) != 0 {
		t.Fatalf("第 1 天没有到期词，不应有复习词，实际 %+v", reviewItems(day1))
	}
	day1Words := map[string]bool{}
	for _, it := range day1 {
		day1Words[it.Word] = true
	}

	// 第 2 天：刚学的词到期，应作为复习词下发
	// （若第 2 天的新词按日期哈希恰好与第 1 天的词相同，该词会作为新词出现并按词去重，所以只要求至少一个词是复习词）
	b.SetNow(func() time.Time { return time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC) })
	st2, err := b.BuildState("dev-1")
	if err != nil {
		t.Fatalf("BuildState day2: %v", err)
	}
	found := false
	for _, it := range reviewItems(wordItems(t, st2)) {
		if !day1Words[it.Word] {
			t.Errorf("复习词 %q 不是第 1 天学过的词", it.Word)
		}
		found = true
	}
	if !found {
		t.Errorf("第 2 天应至少有一个第 1 天学的复习词，实际 %+v", wordItems(t, st2))
	}

	// 兼容字段：旧固件读 today / review
	d2 := wordModuleData(t, st2)
	if d2["today"] == nil {
		t.Errorf("兼容字段 today 不应为空")
	}
	if d2["review"] == nil {
		t.Errorf("兼容字段 review 应为列表中第一个复习词")
	}
}

// TestWordsListOrderAndDedupe 验证列表顺序（新词在前、复习词在后）以及按词去重。
func TestWordsListOrderAndDedupe(t *testing.T) {
	s, _ := newDeviceTestServer(t)
	seedWords(t, s, 30)
	b := NewStateBuilder(s)

	b.SetNow(func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) })
	if _, err := b.BuildState("dev-1"); err != nil {
		t.Fatalf("BuildState day1: %v", err)
	}
	b.SetNow(func() time.Time { return time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC) })
	st, err := b.BuildState("dev-1")
	if err != nil {
		t.Fatalf("BuildState day2: %v", err)
	}
	items := wordItems(t, st)
	if len(items) > maxWordItems {
		t.Errorf("列表长度 %d 超过上限 %d", len(items), maxWordItems)
	}
	phase := ""
	seen := map[string]bool{}
	for _, it := range items {
		if seen[it.Word] {
			t.Errorf("词 %q 重复出现", it.Word)
		}
		seen[it.Word] = true
		switch it.Kind {
		case aggregator.WordKindNew:
			if phase != "" {
				t.Errorf("新词 %q 出现在 %s 之后", it.Word, phase)
			}
		case aggregator.WordKindReview:
			if phase == aggregator.WordKindExtra {
				t.Errorf("复习词 %q 出现在补位词之后", it.Word)
			}
			phase = aggregator.WordKindReview
		case aggregator.WordKindExtra:
			phase = aggregator.WordKindExtra
		default:
			t.Errorf("未知 kind %q", it.Kind)
		}
	}
}

// TestReviewAdvancesOnDeliveryOnce 验证：复习词下发即推进，同一天重复拉取只推进一次、列表保持稳定；
// 且只推进排在前 K 位的复习词。
func TestReviewAdvancesOnDeliveryOnce(t *testing.T) {
	s, _ := newDeviceTestServer(t)
	seedWords(t, s, 30)
	b := NewStateBuilder(s)

	b.SetNow(func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) })
	if _, err := b.BuildState("dev-1"); err != nil {
		t.Fatalf("BuildState day1: %v", err)
	}

	b.SetNow(func() time.Time { return time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC) })
	st1, err := b.BuildState("dev-1")
	if err != nil {
		t.Fatalf("BuildState day2 #1: %v", err)
	}
	first := wordItems(t, st1)
	reviews := reviewItems(first)
	if len(reviews) == 0 {
		t.Fatalf("第 2 天应有复习词，实际 %+v", first)
	}
	// 下发后第一个复习词应已推进（review_count=1，last_reviewed=今天）
	prog := progressByWord(t, s, reviews[0].Word)
	if prog.ReviewCount != 1 || prog.LastReviewed != "2026-12-03" {
		t.Errorf("复习词下发后进度 = %+v, want review_count=1 last_reviewed=2026-12-03", prog)
	}

	// 同一天再次拉取：不重复推进，列表内容与顺序不变
	st2, err := b.BuildState("dev-1")
	if err != nil {
		t.Fatalf("BuildState day2 #2: %v", err)
	}
	second := wordItems(t, st2)
	if len(first) != len(second) {
		t.Fatalf("同一天两次列表长度不同: %d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i].Word != second[i].Word || first[i].Kind != second[i].Kind {
			t.Errorf("第 %d 项变化: %s/%s → %s/%s", i, first[i].Kind, first[i].Word, second[i].Kind, second[i].Word)
		}
	}
	if again := progressByWord(t, s, reviews[0].Word); again.ReviewCount != 1 {
		t.Errorf("同一天重复拉取后 review_count = %d, want 1（幂等）", again.ReviewCount)
	}
}

// TestPreviewDoesNotAdvanceReview 验证：后台预览（DryRun）不推进复习进度。
func TestPreviewDoesNotAdvanceReview(t *testing.T) {
	s, _ := newDeviceTestServer(t)
	seedWords(t, s, 30)
	b := NewStateBuilder(s)

	b.SetNow(func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) })
	if _, err := b.BuildState("dev-1"); err != nil {
		t.Fatalf("BuildState day1: %v", err)
	}

	b.SetNow(func() time.Time { return time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC) })
	st, err := b.BuildStatePreview("dev-1", PreviewOptions{DryRun: true})
	if err != nil {
		t.Fatalf("BuildStatePreview: %v", err)
	}
	reviews := reviewItems(wordItems(t, st))
	if len(reviews) == 0 {
		t.Fatalf("预览也应展示到期复习词")
	}
	for _, r := range reviews {
		if prog := progressByWord(t, s, r.Word); prog.ReviewCount != 0 {
			t.Errorf("预览不应推进复习进度，%q review_count = %d", r.Word, prog.ReviewCount)
		}
	}
}

// TestExtraWordsDoNotEnterReview 上午新词填不满屏幕时用未学词补位，补位词不写复习进度。
// 同一天两次拉取补位词不变；换一天会换。
func TestExtraWordsDoNotEnterReview(t *testing.T) {
	s, _ := newDeviceTestServer(t)
	seedWords(t, s, 30)
	b := NewStateBuilder(s)
	// 02:00 UTC = 东八区 10:00，上午只有 1 个新词。
	morning := func(day int) func() time.Time {
		return func() time.Time { return time.Date(2026, 12, day, 2, 0, 0, 0, time.UTC) }
	}
	b.SetNow(morning(2))
	st, err := b.BuildState("dev-1")
	if err != nil {
		t.Fatal(err)
	}
	var h int
	for _, m := range st.Modules {
		if m.Type == "word" {
			h = m.H
		}
	}
	items := wordItems(t, st)
	if len(items) != wordCapacity(h) {
		t.Fatalf("列表长度 %d，want 容量 %d（模块高 %d）", len(items), wordCapacity(h), h)
	}
	if items[0].Kind != aggregator.WordKindNew {
		t.Fatalf("第一条应是新词，实际 %s %s", items[0].Kind, items[0].Word)
	}
	extras := map[string]bool{}
	for _, it := range items[1:] {
		if it.Kind != aggregator.WordKindExtra {
			t.Fatalf("上午没有到期复习，其余应是补位词，实际 %s %s", it.Kind, it.Word)
		}
		extras[it.Word] = true
		w, err := s.GetWord(it.Word)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.GetReviewProgress(w.ID); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("补位词 %q 不应有复习进度，err=%v", it.Word, err)
		}
	}
	if len(extras) == 0 {
		t.Fatal("应至少有一个补位词")
	}

	again, err := b.BuildState("dev-1")
	if err != nil {
		t.Fatal(err)
	}
	second := wordItems(t, again)
	if len(second) != len(items) {
		t.Fatalf("同一天长度变化 %d → %d", len(items), len(second))
	}
	for i := range items {
		if items[i].Word != second[i].Word || items[i].Kind != second[i].Kind {
			t.Errorf("第 %d 项变化: %s/%s → %s/%s", i, items[i].Kind, items[i].Word, second[i].Kind, second[i].Word)
		}
	}

	changed := false
	for day := 3; day <= 8 && !changed; day++ {
		b.SetNow(morning(day))
		next, err := b.BuildState("dev-1")
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range wordItems(t, next) {
			if it.Kind == aggregator.WordKindExtra && !extras[it.Word] {
				changed = true
			}
		}
	}
	if !changed {
		t.Fatal("连续几天的补位词都没有变化")
	}
	for word := range extras {
		w, err := s.GetWord(word)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.GetReviewProgress(w.ID); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("隔天补位词 %q 仍不应进入复习计划，err=%v", word, err)
		}
	}
}

// TestWordCapacity 验证按模块高度粗估的容量。
func TestWordCapacity(t *testing.T) {
	cases := []struct{ h, want int }{
		{0, 1}, {50, 1}, {110, 1}, {220, 2}, {424, 3}, {432, 3}, {480, 4}, {2000, maxWordCapacity},
	}
	for _, c := range cases {
		if got := wordCapacity(c.h); got != c.want {
			t.Errorf("wordCapacity(%d) = %d, want %d", c.h, got, c.want)
		}
	}
}

// wordOf 兼容 WordEntry 值与指针两种形式，取出单词文本。
func wordOf(t *testing.T, v interface{}) string {
	t.Helper()
	switch e := v.(type) {
	case *aggregator.WordEntry:
		return e.Word
	case aggregator.WordEntry:
		return e.Word
	}
	t.Fatalf("单词数据类型异常: %T", v)
	return ""
}
