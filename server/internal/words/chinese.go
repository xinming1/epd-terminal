package words

import (
	"strings"
	"sync"

	"github.com/longbridgeapp/opencc"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

var (
	t2sOnce sync.Once
	t2s     *opencc.OpenCC
	t2sErr  error
)

// ToSimplified 把中文转成简体。屏端字库是 GB2312，繁体字画不出来。
// 转换失败时返回原文。空串原样返回。已经是简体的文本保持不变。
func ToSimplified(s string) string {
	if s == "" {
		return ""
	}
	t2sOnce.Do(func() {
		t2s, t2sErr = opencc.New("t2s")
	})
	if t2sErr != nil || t2s == nil {
		return s
	}
	out, err := t2s.Convert(s)
	if err != nil {
		return s
	}
	return out
}

// MissingRunes 返回 s 里不在 GB2312（含 ASCII）中的字符。
// 按出现顺序去重后拼成字符串。换行是排版标记，不算缺字。
func MissingRunes(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	seen := make(map[rune]struct{})
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		if _, ok := seen[r]; ok || inGB2312(r) {
			continue
		}
		seen[r] = struct{}{}
		b.WriteRune(r)
	}
	return b.String()
}

// inGB2312 判断字符能否被文泉驿 GB2312 字库画出。
// ASCII 直接算能画。其余先按 GBK 编码，再看双字节是否落在 GB2312 区：
// 符号区 A1–A9、一级汉字 B0A1–D7F9、二级汉字 D8A1–F7FE。
func inGB2312(r rune) bool {
	if r < 0x80 {
		return true
	}
	buf, _, err := transform.Bytes(simplifiedchinese.GBK.NewEncoder(), []byte(string(r)))
	if err != nil || len(buf) != 2 {
		return false
	}
	hi, lo := buf[0], buf[1]
	if lo < 0xA1 || lo > 0xFE {
		return false
	}
	if hi >= 0xA1 && hi <= 0xA9 {
		return true
	}
	if hi >= 0xB0 && hi <= 0xD6 {
		return true
	}
	if hi == 0xD7 && lo <= 0xF9 {
		return true
	}
	if hi >= 0xD8 && hi <= 0xF7 {
		return true
	}
	return false
}
