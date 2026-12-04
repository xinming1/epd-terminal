package words

import (
	"strings"
	"unicode"
)

// MaxExampleRunes 例句原文和译文的长度上限。超过的句子整句丢弃，不在中间截断。
const MaxExampleRunes = 60

// Sentence 一对对齐的中英句子。
type Sentence struct {
	En string
	Zh string
}

// Tokens 把英文切成词元：字母、数字以及词内部的连字符、撇号算同一个词。
// 词首词尾的连字符和撇号去掉，并转成小写。
func Tokens(s string) []string {
	var out []string
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		tok := strings.Trim(b.String(), "-'\u2019")
		b.Reset()
		if tok == "" {
			return
		}
		out = append(out, strings.ToLower(tok))
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '\'' || r == '\u2019' {
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		flush()
	}
	flush()
	return out
}

// Cites 判断英文句子里是否有与 word 大小写无关的原形整词。
// cancelled 不会命中 cancel。
func Cites(sentence, word string) bool {
	word = strings.ToLower(strings.TrimSpace(word))
	if word == "" {
		return false
	}
	for _, tok := range Tokens(sentence) {
		if tok == word {
			return true
		}
	}
	return false
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func runeLen(s string) int {
	return len([]rune(s))
}

// ExampleAcceptable 例句是否适合墨水屏：中英都有、都不超过 max 个字符、译文含汉字。
func ExampleAcceptable(en, zh string, max int) bool {
	en = strings.TrimSpace(en)
	zh = strings.TrimSpace(zh)
	if en == "" || zh == "" || max <= 0 {
		return false
	}
	if runeLen(en) > max || runeLen(zh) > max {
		return false
	}
	return hasHan(zh)
}

// PickExample 在候选句对里选最短的英文句。长度相同则选更短的译文。
// 没有合格句子时返回空字符串。
func PickExample(word string, pairs []Sentence) (string, string) {
	bestEn, bestZh := "", ""
	bestN := 0
	for _, p := range pairs {
		en := strings.TrimSpace(p.En)
		zh := strings.TrimSpace(p.Zh)
		if !ExampleAcceptable(en, zh, MaxExampleRunes) || !Cites(en, word) {
			continue
		}
		n := runeLen(en)
		if bestEn == "" || n < bestN || (n == bestN && runeLen(zh) < runeLen(bestZh)) {
			bestEn, bestZh, bestN = en, zh, n
		}
	}
	return bestEn, bestZh
}

// FirstDefinition 取英文释义的第一行，并截到 max 个字符。max <= 0 时不截断。
func FirstDefinition(def string, max int) string {
	def = strings.TrimSpace(def)
	if def == "" {
		return ""
	}
	// ECDICT 在字段里用字面量 \n 分隔义项。
	def = strings.ReplaceAll(def, `\n`, "\n")
	def = strings.ReplaceAll(def, `\r`, "\n")
	if i := strings.IndexAny(def, "\r\n"); i >= 0 {
		def = strings.TrimSpace(def[:i])
	}
	if max <= 0 {
		return def
	}
	r := []rune(def)
	if len(r) <= max {
		return def
	}
	return string(r[:max])
}
