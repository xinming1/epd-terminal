// Package words 提供内置词库（四级）与词表解析（JSON / CSV）。
package words

import (
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"esp-epd-server/internal/store"
)

//go:embed cet4.json
var cet4JSON []byte

// Entry 词表条目（JSON 与 CSV 通用）。
type Entry struct {
	Word      string `json:"word"`
	Phonetic  string `json:"phonetic"`
	Pos       string `json:"pos"`
	MeaningZh string `json:"meaning_zh"`
	MeaningEn string `json:"meaning_en"`
	ExampleEn string `json:"example_en"`
	ExampleZh string `json:"example_zh"`
}

// CET4 返回内置四级词表。
func CET4() ([]Entry, error) {
	return ParseJSON(cet4JSON)
}

// ParseJSON 解析 JSON 词条数组。
func ParseJSON(data []byte) ([]Entry, error) {
	var es []Entry
	if err := json.Unmarshal(data, &es); err != nil {
		return nil, fmt.Errorf("JSON 解析失败：%w", err)
	}
	return es, nil
}

// ParseCSV 解析 CSV 词表。第一行必须是表头，列名与 JSON 字段一致
// （word, phonetic, pos, meaning_zh, meaning_en, example_en, example_zh），
// 只有 word 列必填，列顺序任意。
func ParseCSV(r io.Reader) ([]Entry, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	header, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("CSV 缺少表头：%w", err)
	}
	idx := map[string]int{}
	for i, h := range header {
		// 去掉 UTF-8 BOM 与空白
		h = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		idx[h] = i
	}
	wi, ok := idx["word"]
	if !ok {
		return nil, fmt.Errorf("CSV 表头必须包含 word 列")
	}
	get := func(rec []string, col string) string {
		i, ok := idx[col]
		if !ok || i >= len(rec) {
			return ""
		}
		return strings.TrimSpace(rec[i])
	}
	var es []Entry
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("CSV 解析失败：%w", err)
		}
		if wi >= len(rec) || strings.TrimSpace(rec[wi]) == "" {
			continue
		}
		es = append(es, Entry{
			Word:      strings.TrimSpace(rec[wi]),
			Phonetic:  get(rec, "phonetic"),
			Pos:       get(rec, "pos"),
			MeaningZh: get(rec, "meaning_zh"),
			MeaningEn: get(rec, "meaning_en"),
			ExampleEn: get(rec, "example_en"),
			ExampleZh: get(rec, "example_zh"),
		})
	}
	return es, nil
}

// ToStore 转换为 store.Word，Source 标记来源。
func ToStore(es []Entry, source string) []store.Word {
	out := make([]store.Word, 0, len(es))
	for _, e := range es {
		out = append(out, store.Word{
			Word:      strings.TrimSpace(e.Word),
			Phonetic:  e.Phonetic,
			Pos:       e.Pos,
			MeaningZh: e.MeaningZh,
			MeaningEn: e.MeaningEn,
			ExampleEn: e.ExampleEn,
			ExampleZh: e.ExampleZh,
			Source:    source,
		})
	}
	return out
}
