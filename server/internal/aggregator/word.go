package aggregator

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"time"

	"esp-epd-server/internal/store"
	"esp-epd-server/internal/words"
)

// WordEntry 对应契约 word 模块 data.today / data.review 字段。
type WordEntry struct {
	Word      string `json:"word"`
	Phonetic  string `json:"phonetic"`
	Pos       string `json:"pos"`
	Meaning   string `json:"meaning"`    // 中文释义
	MeaningEn string `json:"meaning_en"` // 英文释义
	Example   WordEx `json:"example"`
	// MissingGlyphs 转简体后仍不在屏端 GB2312 字库里的字。固件忽略该字段。
	MissingGlyphs *GlyphGaps `json:"missing_glyphs,omitempty"`
}

// GlyphGaps 按字段列出屏上画不出的字。
// 键名避开 meaning / example，固件按这两个键取释义和例句，不能再出现同名键。
type GlyphGaps struct {
	Meaning string `json:"meaning_chars,omitempty"`
	Example string `json:"example_chars,omitempty"`
}

// 单词列表条目的类别（word 模块 data.words[].kind）。
const (
	WordKindNew    = "new"    // 新词
	WordKindReview = "review" // 复习词
	WordKindExtra  = "extra"  // 补位词：只占屏幕空位，不进入复习计划
)

// WordItem 单词列表条目：词条字段与 WordEntry 平铺，外加 kind。
type WordItem struct {
	WordEntry
	Kind string `json:"kind"`
}

// WordEx 例句（中英）。
type WordEx struct {
	En string `json:"en"`
	Zh string `json:"zh"`
}

// Period 时段：上午（00:00~14:00）/ 下午（14:00~24:00）。
type Period string

const (
	PeriodAM Period = "am"
	PeriodPM Period = "pm"
)

// PeriodOf 根据时刻判定时段。14:00（含）起为下午词。
// 判定在服务端完成（SDS §5），设备不依赖本地时钟。
func PeriodOf(hour int) Period {
	if hour >= 14 {
		return PeriodPM
	}
	return PeriodAM
}

// maxMeaningRunes 中文释义最大字符数（超长截断，SDS §9.2，按模块宽度像素测算）。
const maxMeaningRunes = 40

// maxExampleRunes 例句最大字符数（超长截断）。
const maxExampleRunes = 60

// WordProvider 每日单词取词器。
// 按「日期 + 时段」确定性取词：对 (date, period) 做哈希映射到词库下标，
// 保证同一日期+时段多次调用返回同一个词，多设备一致。
type WordProvider struct {
	store *store.Store

	client *http.Client
}

// NewWordProvider 构造取词器。
func NewWordProvider(s *store.Store) *WordProvider {
	return &WordProvider{
		store:  s,
		client: &http.Client{Timeout: 6 * time.Second},
	}
}

// DailyWord 返回指定日期+时段的今日词。
// 流程：word_daily 已落库且当天未被标记学完 → 直接返回；
// 否则按种子确定性选词（跳过当天已学完的词）→ 写 word_daily → 返回。
func (p *WordProvider) DailyWord(date string, period Period) (*WordEntry, error) {
	done, err := p.store.WordDoneIDs(date)
	if err != nil {
		return nil, err
	}
	if id, err := p.store.GetDailyWord(date, string(period)); err == nil && !done[id] {
		return p.wordByID(id)
	}

	id, err := p.pickWordID(date, string(period), done)
	if err != nil {
		return nil, err
	}
	if err := p.store.PutDailyWord(date, string(period), id); err != nil {
		return nil, err
	}
	return p.wordByID(id)
}

// pickWordID 按 (date, period) 确定性哈希选词。
// done 中的词会被跳过，从哈希下标起向后找第一个还没在当天学完的词。
func (p *WordProvider) pickWordID(date, period string, done map[int64]bool) (int64, error) {
	total, err := p.store.CountWords()
	if err != nil {
		return 0, err
	}
	if total == 0 {
		return 0, fmt.Errorf("aggregator: 词库为空")
	}
	seed := fmt.Sprintf("%s|%s", date, period)
	h := fnv.New64a()
	h.Write([]byte(seed))
	start := h.Sum64() % uint64(total)

	for step := uint64(0); step < uint64(total); step++ {
		id, err := p.store.WordIDAt(int64((start + step) % uint64(total)))
		if err != nil {
			return 0, err
		}
		if done[id] {
			continue
		}
		return id, nil
	}
	return 0, fmt.Errorf("aggregator: 今日可选词已用完")
}

// WordByID 按词库 id 读取词条并组装为 WordEntry（含截断、音标规整、释义兜底）。
func (p *WordProvider) WordByID(id int64) (*WordEntry, error) {
	return p.wordByID(id)
}

// wordByID 读取词条并组装为 WordEntry；缺失释义走 dictionaryapi.dev 兜底。
func (p *WordProvider) wordByID(id int64) (*WordEntry, error) {
	w, err := p.store.GetWordByID(id)
	if err != nil {
		return nil, err
	}
	meaningZh := w.MeaningZh
	exampleZh := w.ExampleZh
	exampleEn := w.ExampleEn
	entry := &WordEntry{
		Word:      w.Word,
		Phonetic:  w.Phonetic,
		Pos:       w.Pos,
		MeaningEn: w.MeaningEn,
	}

	// 释义缺失时调用 dictionaryapi.dev 兜底并落库。写回的中文先转简体。
	if w.MeaningZh == "" && w.MeaningEn == "" {
		if filled, ok := p.enrichFromDictionary(w.Word); ok {
			entry.Phonetic = firstNonEmpty(filled.Phonetic, entry.Phonetic)
			entry.Pos = firstNonEmpty(filled.Pos, entry.Pos)
			entry.MeaningEn = filled.MeaningEn
			meaningZh = words.ToSimplified(filled.MeaningZh)
			if filled.ExampleEn != "" {
				exampleEn = filled.ExampleEn
			}
			if filled.ExampleZh != "" {
				exampleZh = words.ToSimplified(filled.ExampleZh)
			}
			_, _ = p.store.PutWord(&store.Word{
				Word:      w.Word,
				Phonetic:  entry.Phonetic,
				Pos:       entry.Pos,
				MeaningZh: meaningZh,
				MeaningEn: filled.MeaningEn,
				ExampleEn: exampleEn,
				ExampleZh: exampleZh,
				Source:    "dictionaryapi.dev",
			})
		}
	}

	// 下发前转简体再截断。词库里的繁体原文不回写。
	entry.Meaning = truncateMeaning(words.ToSimplified(meaningZh), maxMeaningRunes)
	entry.Example = WordEx{
		En: truncateMeaning(exampleEn, maxExampleRunes),
		Zh: truncateMeaning(words.ToSimplified(exampleZh), maxExampleRunes),
	}
	attachGlyphGaps(entry)
	// 旧词库里的重音号、积分号在下发前换成屏端字库能画的形式，不回写覆盖用户改过的音标。
	entry.Phonetic = words.NormalizePhonetic(entry.Phonetic)
	return entry, nil
}

// attachGlyphGaps 记下转简体后仍画不出的字。没有缺字时字段保持空，不下发。
func attachGlyphGaps(entry *WordEntry) {
	meaning := words.MissingRunes(entry.Meaning)
	example := words.MissingRunes(entry.Example.Zh)
	if meaning == "" && example == "" {
		return
	}
	entry.MissingGlyphs = &GlyphGaps{Meaning: meaning, Example: example}
}

// enrichFromDictionary 调 dictionaryapi.dev 兜底拉释义；失败返回 ok=false。
func (p *WordProvider) enrichFromDictionary(word string) (*store.Word, bool) {
	u := "https://api.dictionaryapi.dev/api/v2/entries/en/" + url.PathEscape(word)
	resp, err := p.client.Get(u)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, false
	}
	var entries []struct {
		Phonetic string `json:"phonetic"`
		Meanings []struct {
			PartOfSpeech string `json:"partOfSpeech"`
			Definitions  []struct {
				Definition string `json:"definition"`
				Example    string `json:"example"`
			} `json:"definitions"`
		} `json:"meanings"`
	}
	if err := json.Unmarshal(body, &entries); err != nil || len(entries) == 0 {
		return nil, false
	}
	e := entries[0]
	w := &store.Word{Word: word, Phonetic: e.Phonetic}
	for _, m := range e.Meanings {
		if w.Pos == "" {
			w.Pos = m.PartOfSpeech
		}
		for _, d := range m.Definitions {
			if w.MeaningEn == "" {
				w.MeaningEn = d.Definition
			}
			if w.ExampleEn == "" && d.Example != "" {
				w.ExampleEn = d.Example
			}
			if w.MeaningEn != "" && w.ExampleEn != "" {
				break
			}
		}
		if w.MeaningEn != "" && w.ExampleEn != "" {
			break
		}
	}
	return w, w.MeaningEn != ""
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
