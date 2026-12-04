package aggregator

import (
	"strings"
	"testing"
	"unicode/utf8"

	"time"

	"esp-epd-server/internal/store"
)

// newTestStore 建立内存测试库并写入词库种子。
func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// seedWords 写入一批词条（含释义缺失的词，用于测试 dictionaryapi 兜底路径）。
func seedWords(t *testing.T, s *store.Store, words []*store.Word) {
	t.Helper()
	for _, w := range words {
		if _, err := s.PutWord(w); err != nil {
			t.Fatalf("seed word %s: %v", w.Word, err)
		}
	}
}

// TestPeriodOf 验证 14:00 切换点（DoD 4）。
func TestPeriodOf(t *testing.T) {
	cases := []struct {
		hour int
		want Period
	}{
		{0, PeriodAM},
		{8, PeriodAM},
		{13, PeriodAM}, // 13:59 仍是上午词
		{14, PeriodPM}, // 14:00 起下午词
		{15, PeriodPM},
		{23, PeriodPM},
	}
	for _, c := range cases {
		if got := PeriodOf(c.hour); got != c.want {
			t.Errorf("PeriodOf(%d) = %s, want %s", c.hour, got, c.want)
		}
	}
}

// TestDailyWordPhoneticNormalized 下发音标时把旧词库里的重音号和积分号换成可绘制形式。
func TestDailyWordPhoneticNormalized(t *testing.T) {
	s := newTestStore(t)
	seedWords(t, s, []*store.Word{
		{Word: "action", Phonetic: "[\u02C8\u00E6k\u222B\u0259n]", MeaningZh: "行动"},
	})
	p := NewWordProvider(s)
	w, err := p.DailyWord("2026-12-03", PeriodAM)
	if err != nil {
		t.Fatal(err)
	}
	if w.Phonetic != "['\u00E6k\u0283\u0259n]" {
		t.Fatalf("音标未规范化：%q", w.Phonetic)
	}
}

// TestDailyWordDeterministic 验证同一日期+时段确定性取词（DoD 2）。
func TestDailyWordDeterministic(t *testing.T) {
	s := newTestStore(t)
	seedWords(t, s, []*store.Word{
		{Word: "apple", MeaningZh: "苹果", MeaningEn: "a fruit", Pos: "n"},
		{Word: "banana", MeaningZh: "香蕉", MeaningEn: "a fruit", Pos: "n"},
		{Word: "cherry", MeaningZh: "樱桃", MeaningEn: "a fruit", Pos: "n"},
	})

	p := NewWordProvider(s)
	date := "2026-12-02"

	w1, err := p.DailyWord(date, PeriodAM)
	if err != nil {
		t.Fatalf("DailyWord: %v", err)
	}
	w2, err := p.DailyWord(date, PeriodAM)
	if err != nil {
		t.Fatalf("DailyWord: %v", err)
	}
	if w1.Word != w2.Word {
		t.Errorf("确定性取词失败：同一日期+时段两次取词结果不同 %q vs %q", w1.Word, w2.Word)
	}
	if w1.Word == "" {
		t.Errorf("取词结果为空")
	}
	// 上午词与下午词应不同（不同种子，词库>1 时大概率不同）
	wPM, err := p.DailyWord(date, PeriodPM)
	if err != nil {
		t.Fatalf("DailyWord pm: %v", err)
	}
	if wPM.Word == "" {
		t.Errorf("下午词为空")
	}
}

// TestDailyWordCache 验证 word_daily 落库后，重复取词命中缓存（不重复选词）。
func TestDailyWordCache(t *testing.T) {
	s := newTestStore(t)
	seedWords(t, s, []*store.Word{
		{Word: "delta", MeaningZh: "三角洲", MeaningEn: "Δ"},
		{Word: "echo", MeaningZh: "回声", MeaningEn: "sound"},
	})
	p := NewWordProvider(s)
	date := "2026-12-02"

	w1, _ := p.DailyWord(date, PeriodAM)
	// 已落库，再次取词应命中 word_daily，结果一致
	id1, err := s.GetDailyWord(date, "am")
	if err != nil {
		t.Fatalf("word_daily 未落库: %v", err)
	}
	_ = id1
	w2, _ := p.DailyWord(date, PeriodAM)
	if w1.Word != w2.Word {
		t.Errorf("缓存命中失败：%q vs %q", w1.Word, w2.Word)
	}
}

// TestTruncateHoliday 验证节假日名超长截断（DoD 5）。
func TestTruncateHoliday(t *testing.T) {
	long := "中华人民共和国国庆节放假安排"
	got := truncateHoliday(long)
	if len([]rune(got)) > maxHolidayRunes+1 { // +1 为省略号
		t.Errorf("截断后仍超长：%q（%d 字符）", got, len([]rune(got)))
	}
	if string([]rune(got)[len([]rune(got))-1]) != "…" {
		t.Errorf("截断后无省略号：%q", got)
	}
	short := "春节"
	if truncateHoliday(short) != short {
		t.Errorf("短名称不应被截断：%q", truncateHoliday(short))
	}
}

// TestTruncateMeaning 验证释义超长截断。
func TestTruncateMeaning(t *testing.T) {
	long := "这是一个非常非常长的中文释义内容，用来测试超长截断规则是否按照模块宽度像素级测算的结果正确截断并且加上省略号"
	got := truncateMeaning(long, 20)
	if len([]rune(got)) != 21 { // 20 + 省略号
		t.Errorf("截断长度错误：%d，want 21", len([]rune(got)))
	}
}

// TestLunarCalendarResolve 验证农历/节假日正确（DoD 3，抽查春节/国庆）。
func TestLunarCalendarResolve(t *testing.T) {
	c := NewLunarCalendar()

	// 2026-02-17 春节（正月初一）
	springFestival := time.Date(2026, 2, 17, 12, 0, 0, 0, time.UTC)
	r1 := c.Resolve(springFestival)
	t.Logf("春节日: lunar=%q holiday=%q", r1.Lunar, r1.Holiday)
	if r1.Lunar == "" {
		t.Errorf("农历为空")
	}

	// 2026-10-01 国庆节
	nationalDay := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	r2 := c.Resolve(nationalDay)
	t.Logf("国庆日: lunar=%q holiday=%q", r2.Lunar, r2.Holiday)
	if r2.Holiday == "" {
		t.Errorf("国庆节未识别出节假日")
	}

	// 普通日期（无节假日）
	normal := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	r3 := c.Resolve(normal)
	t.Logf("普通日: lunar=%q holiday=%q weekday=%q", r3.Lunar, r3.Holiday, r3.Weekday)
	view := c.Month(normal)
	if len(view.Cells) != 31 {
		t.Fatalf("2026-12 格子数 = %d, want 31", len(view.Cells))
	}
	if !view.Cells[1].Today {
		t.Errorf("12月2日应标为今天")
	}
	var snow bool
	for _, cell := range view.Cells {
		if cell.Label == "大雪" && cell.Term {
			snow = true
		}
	}
	if !snow {
		t.Errorf("12月应含节气「大雪」")
	}
	if !view.HasCountdown || view.CountdownName == "" || view.CountdownDays < 0 {
		t.Errorf("距下一节气无效：%q %d", view.CountdownName, view.CountdownDays)
	}
	if r3.Lunar == "" {
		t.Errorf("普通日期农历为空")
	}
	if r3.Weekday == "" {
		t.Errorf("星期为空")
	}
}

// TestLunarLeapMonth 验证闰月兜底（SDS §9.2 闰月）。
func TestLunarLeapMonth(t *testing.T) {
	c := NewLunarCalendar()
	// 2025-07-25 为农历闰六月初一（2025 年闰六月）
	leap := time.Date(2025, 7, 25, 12, 0, 0, 0, time.UTC)
	r := c.Resolve(leap)
	t.Logf("闰月日: lunar=%q", r.Lunar)
	if r.Lunar == "" {
		t.Errorf("闰月日期农历为空")
	}
}

// TestWeatherPlaceholder 验证天气占位（DoD 1：上游失败返回占位而非 panic）。
func TestWeatherPlaceholder(t *testing.T) {
	p := PlaceholderWeather()
	if p.Temp != "--" || p.Text != "--" || p.Code != "--" {
		t.Errorf("占位天气错误：%+v", p)
	}

	// 无 Key 时 Get 应返回占位而非 panic
	wc := NewWeatherClient("", "", "101010100")
	got := wc.Get(time.Now())
	if got.Temp != "--" || got.Text != "--" {
		t.Errorf("无 Key 应返回占位，实际 %+v", got)
	}
}

// TestWordByIDSimplifiesChinese 下发前把繁体转成简体，超长例句先转再截断，词库原文不改。
func TestWordByIDSimplifiesChinese(t *testing.T) {
	s := newTestStore(t)
	longZh := strings.Repeat("結束這場爭執", 12) // 72 个字，超过例句上限
	seedWords(t, s, []*store.Word{
		{
			Word:      "quarrel",
			MeaningZh: "n.爭吵，吵架，口角",
			ExampleEn: "I want to put an end to the quarrel.",
			ExampleZh: "我想結束這場爭執。",
		},
		{
			Word:      "long",
			MeaningZh: "释义",
			ExampleZh: longZh,
		},
		{
			Word:      "rare",
			MeaningZh: "含生僻字𠮷",
			ExampleZh: "简体。",
		},
	})
	p := NewWordProvider(s)

	q, err := s.GetWord("quarrel")
	if err != nil {
		t.Fatal(err)
	}
	entry, err := p.WordByID(q.ID)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Meaning != "n.争吵，吵架，口角" {
		t.Fatalf("释义 = %q", entry.Meaning)
	}
	if entry.Example.Zh != "我想结束这场争执。" {
		t.Fatalf("例句 = %q", entry.Example.Zh)
	}
	if entry.MissingGlyphs != nil {
		t.Fatalf("转简体后不应再缺字：%+v", entry.MissingGlyphs)
	}
	stored, err := s.GetWord("quarrel")
	if err != nil {
		t.Fatal(err)
	}
	if stored.ExampleZh != "我想結束這場爭執。" || stored.MeaningZh != "n.爭吵，吵架，口角" {
		t.Fatalf("词库原文被回写：meaning=%q example=%q", stored.MeaningZh, stored.ExampleZh)
	}

	lw, err := s.GetWord("long")
	if err != nil {
		t.Fatal(err)
	}
	longEntry, err := p.WordByID(lw.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(longEntry.Example.Zh, "結") || strings.Contains(longEntry.Example.Zh, "這") {
		t.Fatalf("截断后仍是繁体：%q", longEntry.Example.Zh)
	}
	if n := utf8.RuneCountInString(longEntry.Example.Zh); n != maxExampleRunes+1 {
		t.Fatalf("例句长度 = %d，want %d（%d 字加省略号）", n, maxExampleRunes+1, maxExampleRunes)
	}
	if !strings.HasPrefix(longEntry.Example.Zh, "结束这场争执") || !strings.HasSuffix(longEntry.Example.Zh, "…") {
		t.Fatalf("截断结果 = %q", longEntry.Example.Zh)
	}

	rw, err := s.GetWord("rare")
	if err != nil {
		t.Fatal(err)
	}
	rare, err := p.WordByID(rw.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rare.MissingGlyphs == nil || rare.MissingGlyphs.Meaning != "𠮷" {
		t.Fatalf("缺字 = %+v", rare.MissingGlyphs)
	}
}
