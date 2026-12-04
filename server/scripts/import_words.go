// 词库导入脚本：把 JSON 词表导入 words 表。
//
// 用法：
//
//	go run ./scripts/import_words.go -db ./data/epd.db -f ./scripts/words.json
//
// JSON 格式为词条数组：
//
//	[{"word":"apple","phonetic":"/ˈæpl/","pos":"n","meaning_zh":"苹果","meaning_en":"a fruit","example_en":"An apple a day.","example_zh":"一天一苹果。"}]
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"

	"esp-epd-server/internal/store"
)

type wordJSON struct {
	Word      string `json:"word"`
	Phonetic  string `json:"phonetic"`
	Pos       string `json:"pos"`
	MeaningZh string `json:"meaning_zh"`
	MeaningEn string `json:"meaning_en"`
	ExampleEn string `json:"example_en"`
	ExampleZh string `json:"example_zh"`
}

func main() {
	dbPath := flag.String("db", "./data/epd.db", "SQLite 数据库路径")
	file := flag.String("f", "", "词表 JSON 文件路径")
	flag.Parse()

	if *file == "" {
		log.Fatal("必须指定 -f 词表文件")
	}

	data, err := os.ReadFile(*file)
	if err != nil {
		log.Fatalf("读取词表失败: %v", err)
	}
	var words []wordJSON
	if err := json.Unmarshal(data, &words); err != nil {
		log.Fatalf("解析词表失败: %v", err)
	}

	s, err := store.Open(*dbPath)
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer s.Close()

	imported := 0
	for _, w := range words {
		_, err := s.PutWord(&store.Word{
			Word:      w.Word,
			Phonetic:  w.Phonetic,
			Pos:       w.Pos,
			MeaningZh: w.MeaningZh,
			MeaningEn: w.MeaningEn,
			ExampleEn: w.ExampleEn,
			ExampleZh: w.ExampleZh,
			Source:    "import",
		})
		if err != nil {
			log.Printf("导入词 %s 失败: %v", w.Word, err)
			continue
		}
		imported++
	}
	fmt.Printf("成功导入 %d 个词条（共 %d 条输入）\n", imported, len(words))
}
