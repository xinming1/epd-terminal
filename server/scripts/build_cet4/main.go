// 四级词表构建脚本：把「大学英语四级大纲单词表」纯文本转换成内置词表 JSON
// （internal/words/cet4.json）。
//
// 输入格式（每词一行）：
//
//	abandon [əˈbændən] vt.丢弃；放弃，抛弃
//	a art.一(个)；每一(个)            <- 音标可缺省
//
// 用法：
//
//	go run ./scripts/build_cet4 -i CET4_edited.txt -o internal/words/cet4.json
//
// 数据来源：https://github.com/mahavivo/english-wordlists（CET4_edited.txt，4615 词）。
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"

	"esp-epd-server/internal/words"
)

type entry struct {
	Word      string `json:"word"`
	Phonetic  string `json:"phonetic"`
	Pos       string `json:"pos"`
	MeaningZh string `json:"meaning_zh"`
	MeaningEn string `json:"meaning_en"`
	ExampleEn string `json:"example_en"`
	ExampleZh string `json:"example_zh"`
}

var (
	lineRe = regexp.MustCompile(`^([A-Za-z][A-Za-z'ˈ.-]*(?:\([A-Za-z]+\))?)\s*(?:\[([^\]]*)\]\s*)?(.+)$`)
	posRe  = regexp.MustCompile(`^([a-zA-Z]+)\.`)
	hanRe  = regexp.MustCompile(`\p{Han}`)
)

const maxMeaningRunes = 38 // 服务端展示截断 40，这里留余量

func main() {
	in := flag.String("i", "", "四级大纲单词表文本路径")
	out := flag.String("o", "internal/words/cet4.json", "输出 JSON 路径")
	flag.Parse()
	if *in == "" {
		log.Fatal("必须指定 -i")
	}

	f, err := os.Open(*in)
	if err != nil {
		log.Fatalf("打开输入失败: %v", err)
	}
	defer f.Close()

	var list []entry
	seen := map[string]bool{}
	skipped := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if first {
			line = strings.TrimPrefix(line, "\ufeff")
			first = false
		}
		m := lineRe.FindStringSubmatch(line)
		if m == nil {
			continue // 标题/章节字母/空行
		}
		word := normalizeWord(m[1])
		rest := strings.TrimSpace(m[3])
		if len(word) < 1 || !hanRe.MatchString(rest) || seen[strings.ToLower(word)] {
			skipped++
			continue
		}
		meaning, pos := cleanMeaning(rest)
		if meaning == "" {
			skipped++
			continue
		}
		seen[strings.ToLower(word)] = true
		ph := strings.TrimSpace(m[2])
		if ph != "" {
			ph = "[" + ph + "]"
		}
		ph = words.NormalizePhonetic(ph)
		list = append(list, entry{Word: word, Phonetic: ph, Pos: pos, MeaningZh: meaning})
	}
	if err := sc.Err(); err != nil {
		log.Fatalf("读取失败: %v", err)
	}

	data, err := json.Marshal(list)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("已输出 %d 个四级词条（跳过 %d 行）-> %s（%d 字节）\n", len(list), skipped, *out, len(data))
}

// cleanMeaning 把「n.记述；解释；帐目」这类释义整理成一行短释义，同时返回首个词性。
// 按「；」切成义项，累计不超过 maxMeaningRunes（在义项边界截断）；
// 第一个义项就超长时硬截断。
func cleanMeaning(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	pos := ""
	if m := posRe.FindStringSubmatch(raw); m != nil {
		pos = strings.ToLower(m[1])
	}
	senses := strings.FieldsFunc(raw, func(r rune) bool { return r == '；' || r == ';' })
	var parts []string
	total := 0
	for _, s := range senses {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		n := len([]rune(s))
		if len(parts) > 0 {
			n++ // 分隔符「；」
		}
		if total+n > maxMeaningRunes {
			if len(parts) == 0 {
				parts = append(parts, string([]rune(s)[:maxMeaningRunes]))
			}
			break
		}
		parts = append(parts, s)
		total += n
	}
	return strings.Join(parts, "；"), pos
}

// normalizeWord 规整词面：去掉「toward(s)」「systematic(al)」这类括号变体后缀，
// 把音标重音符 ˈ 还原成撇号（oˈclock -> o'clock），去掉末尾的点。
func normalizeWord(w string) string {
	if i := strings.Index(w, "("); i > 0 {
		w = w[:i]
	}
	w = strings.ReplaceAll(w, "ˈ", "'")
	return strings.TrimSuffix(w, ".")
}
