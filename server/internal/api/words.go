package api

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/words"
)

// maxWordsUploadBytes 自定义词表上传大小上限（10MB）。
const maxWordsUploadBytes = 10 << 20

// wordsStatsHandler 实现 GET /api/v1/admin/words：返回词库词数。
func (s *Server) wordsStatsHandler(c *gin.Context) {
	n, err := s.Store.CountWords()
	if err != nil {
		Err(c, CodeInternal, "count words failed")
		return
	}
	OK(c, gin.H{"count": n})
}

// wordsImportHandler 实现 POST /api/v1/admin/words/import。
//   - ?preset=cet4：导入内置四级词表（同词面已存在时仅补齐空字段，不覆盖已有数据）；
//   - 否则导入自定义词表（覆盖同词面）：multipart 表单字段 file（.json / .csv），
//     或请求体直接是 JSON 数组。
func (s *Server) wordsImportHandler(c *gin.Context) {
	var (
		entries   []words.Entry
		err       error
		overwrite bool
		source    string
	)

	if preset := c.Query("preset"); preset != "" {
		if preset != "cet4" {
			Err(c, CodeBadRequest, "unknown preset")
			return
		}
		entries, err = words.CET4()
		if err != nil {
			Err(c, CodeInternal, "内置词表损坏："+err.Error())
			return
		}
		if len(entries) == 0 {
			Err(c, CodeUnavailable, "内置四级词表为空（构建时未生成 cet4.json）")
			return
		}
		overwrite, source = false, "cet4"
	} else {
		overwrite, source = true, "import"
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxWordsUploadBytes)
		entries, err = s.parseWordsUpload(c)
		if err != nil {
			Err(c, CodeBadRequest, err.Error())
			return
		}
	}

	if len(entries) == 0 {
		Err(c, CodeBadRequest, "词表为空")
		return
	}

	n, err := s.Store.ImportWords(words.ToStore(entries, source), overwrite)
	if err != nil {
		Err(c, CodeInternal, "import words failed: "+err.Error())
		return
	}
	total, _ := s.Store.CountWords()
	OK(c, gin.H{"imported": n, "input": len(entries), "count": total})
}

// parseWordsUpload 解析自定义上传：multipart 的 file 字段（按扩展名判断 csv/json），
// 或直接的 JSON 数组请求体。
func (s *Server) parseWordsUpload(c *gin.Context) ([]words.Entry, error) {
	if strings.HasPrefix(c.GetHeader("Content-Type"), "multipart/form-data") {
		fh, err := c.FormFile("file")
		if err != nil {
			return nil, errMsg("请选择词表文件（字段 file）")
		}
		f, err := fh.Open()
		if err != nil {
			return nil, errMsg("读取上传文件失败")
		}
		defer f.Close()
		if strings.EqualFold(filepath.Ext(fh.Filename), ".csv") {
			return words.ParseCSV(f)
		}
		data, err := io.ReadAll(f)
		if err != nil {
			return nil, errMsg("读取上传文件失败")
		}
		return words.ParseJSON(data)
	}
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return nil, errMsg("读取请求体失败（可能超过 10MB）")
	}
	return words.ParseJSON(data)
}

type errMsg string

func (e errMsg) Error() string { return string(e) }
