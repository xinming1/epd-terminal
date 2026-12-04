package main

// 给内置四级词表补音标规范化、英文释义和例句。
//
// 语料只在构建时下载到 cache/，不提交进仓库：
//   - Tatoeba 英中句对，许可 CC BY 2.0 FR（https://tatoeba.org）
//   - ECDICT 英文释义，许可 MIT（https://github.com/skywind3000/ECDICT）
//
// 例句只保留「英文含该词原形、中文含汉字、中英都不超过 60 个字符」的最短句。
// 对不上的词例句留空。不改中文释义，不用 ECDICT 的音标替换现有音标。
//
//	go run ./scripts/enrich_cet4 -proxy http://127.0.0.1:7890

import (
	"archive/zip"
	"bufio"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"esp-epd-server/internal/words"
)

const (
	defaultTatoebaURL = "https://object.pouta.csc.fi/OPUS-Tatoeba/v2026-07-08/moses/cmn-en.txt.zip"
	defaultEcdictURL  = "https://raw.githubusercontent.com/skywind3000/ECDICT/master/ecdict.csv"
	maxDefinition     = 120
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

func main() {
	in := flag.String("in", "internal/words/cet4.json", "输入词表")
	out := flag.String("out", "internal/words/cet4.json", "输出词表")
	cache := flag.String("cache", "scripts/enrich_cet4/cache", "语料缓存目录")
	proxy := flag.String("proxy", "http://127.0.0.1:7890", "HTTP 代理，空字符串表示直连")
	tatoebaURL := flag.String("tatoeba", defaultTatoebaURL, "Tatoeba 英中对齐 zip")
	ecdictURL := flag.String("ecdict", defaultEcdictURL, "ECDICT csv")
	flag.Parse()

	raw, err := os.ReadFile(*in)
	if err != nil {
		log.Fatal(err)
	}
	var list []entry
	if err := json.Unmarshal(raw, &list); err != nil {
		log.Fatal(err)
	}
	need := map[string]struct{}{}
	for i := range list {
		list[i].Phonetic = words.NormalizePhonetic(list[i].Phonetic)
		need[strings.ToLower(list[i].Word)] = struct{}{}
	}

	client := httpClient(*proxy)
	if err := os.MkdirAll(*cache, 0o755); err != nil {
		log.Fatal(err)
	}

	zipPath := filepath.Join(*cache, "tatoeba-en-zh.zip")
	if err := download(client, *tatoebaURL, zipPath); err != nil {
		log.Fatalf("下载 Tatoeba 失败: %v", err)
	}
	examples, scanned, err := pickFromTatoeba(zipPath, need)
	if err != nil {
		log.Fatal(err)
	}

	csvPath := filepath.Join(*cache, "ecdict.csv")
	if err := download(client, *ecdictURL, csvPath); err != nil {
		log.Fatalf("下载 ECDICT 失败: %v", err)
	}
	defs, err := loadDefinitions(csvPath, need)
	if err != nil {
		log.Fatal(err)
	}

	gotEx, gotDef := 0, 0
	for i := range list {
		key := strings.ToLower(list[i].Word)
		if p, ok := examples[key]; ok {
			list[i].ExampleEn = p.en
			list[i].ExampleZh = p.zh
			gotEx++
		}
		if d, ok := defs[key]; ok && d != "" {
			list[i].MeaningEn = d
			gotDef++
		}
	}

	data, err := json.Marshal(list)
	if err != nil {
		log.Fatal(err)
	}
	tmp := *out + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		log.Fatal(err)
	}
	if err := os.Rename(tmp, *out); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("词条 %d，Tatoeba 扫描句对 %d，例句命中 %d（%.1f%%），英文释义 %d（%.1f%%）-> %s\n",
		len(list), scanned, gotEx, pct(gotEx, len(list)), gotDef, pct(gotDef, len(list)), *out)
}

func pct(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(n) * 100 / float64(total)
}

type pair struct{ en, zh string }

func better(en, zh string, cur pair) bool {
	if cur.en == "" {
		return true
	}
	ne, nc := len([]rune(en)), len([]rune(cur.en))
	if ne != nc {
		return ne < nc
	}
	return len([]rune(zh)) < len([]rune(cur.zh))
}

func pickFromTatoeba(zipPath string, need map[string]struct{}) (map[string]pair, int, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, 0, err
	}
	defer zr.Close()
	var enFile, zhFile *zip.File
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
		base := strings.ToLower(filepath.Base(f.Name))
		switch {
		case strings.HasSuffix(base, ".en"):
			if enFile == nil || f.UncompressedSize64 > enFile.UncompressedSize64 {
				enFile = f
			}
		case strings.HasSuffix(base, ".zh"), strings.HasSuffix(base, ".cmn"):
			if zhFile == nil || f.UncompressedSize64 > zhFile.UncompressedSize64 {
				zhFile = f
			}
		}
	}
	if enFile == nil || zhFile == nil {
		return nil, 0, fmt.Errorf("zip 中没有成对的英文/中文文件，包含：%s", strings.Join(names, ", "))
	}
	enRC, err := enFile.Open()
	if err != nil {
		return nil, 0, err
	}
	defer enRC.Close()
	zhRC, err := zhFile.Open()
	if err != nil {
		return nil, 0, err
	}
	defer zhRC.Close()

	enSc := bufio.NewScanner(enRC)
	zhSc := bufio.NewScanner(zhRC)
	buf := make([]byte, 1<<20)
	enSc.Buffer(buf, 1<<20)
	zhSc.Buffer(make([]byte, 1<<20), 1<<20)

	best := map[string]pair{}
	n := 0
	for enSc.Scan() {
		if !zhSc.Scan() {
			break
		}
		n++
		en := strings.TrimSpace(enSc.Text())
		zh := strings.TrimSpace(zhSc.Text())
		if !words.ExampleAcceptable(en, zh, words.MaxExampleRunes) {
			continue
		}
		seen := map[string]struct{}{}
		for _, tok := range words.Tokens(en) {
			if _, ok := need[tok]; !ok {
				continue
			}
			if _, dup := seen[tok]; dup {
				continue
			}
			seen[tok] = struct{}{}
			if better(en, zh, best[tok]) {
				best[tok] = pair{en, zh}
			}
		}
	}
	if err := enSc.Err(); err != nil {
		return nil, n, err
	}
	if err := zhSc.Err(); err != nil {
		return nil, n, err
	}
	return best, n, nil
}

func loadDefinitions(path string, need map[string]struct{}) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cr := csv.NewReader(f)
	cr.LazyQuotes = true
	cr.FieldsPerRecord = -1
	cr.ReuseRecord = true
	header, err := cr.Read()
	if err != nil {
		return nil, err
	}
	col := map[string]int{}
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	wi, okW := col["word"]
	di, okD := col["definition"]
	if !okW || !okD {
		return nil, fmt.Errorf("ECDICT 缺少 word/definition 列")
	}
	out := map[string]string{}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if wi >= len(rec) {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(rec[wi]))
		if _, ok := need[key]; !ok {
			continue
		}
		if _, exists := out[key]; exists {
			continue
		}
		def := ""
		if di < len(rec) {
			def = words.FirstDefinition(rec[di], maxDefinition)
		}
		if def != "" {
			out[key] = def
		}
	}
	return out, nil
}

func httpClient(proxy string) *http.Client {
	tr := &http.Transport{}
	if proxy != "" {
		u, err := url.Parse(proxy)
		if err != nil {
			log.Fatalf("代理地址无效: %v", err)
		}
		tr.Proxy = http.ProxyURL(u)
	}
	return &http.Client{Transport: tr}
}

func download(client *http.Client, rawURL, dest string) error {
	if st, err := os.Stat(dest); err == nil && st.Size() > 0 {
		fmt.Printf("使用缓存 %s（%d 字节）\n", dest, st.Size())
		return nil
	}
	fmt.Printf("下载 %s\n", rawURL)
	resp, err := client.Get(rawURL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, resp.Body)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if n == 0 {
		os.Remove(tmp)
		return fmt.Errorf("下载结果为空")
	}
	return os.Rename(tmp, dest)
}
