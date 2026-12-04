package api

import (
	"archive/zip"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/store"
)

const (
	maxBundleUpload = 128 << 20
	maxBundleUnzip  = 256 << 20
	maxBundleFiles  = 2000
)

// bundleImportHandler 实现 POST /api/v1/admin/bundle。
// 上传一次 zip（epd.db，以及同级或 data/ 下的 images、firmware），覆盖当前库。
func (s *Server) bundleImportHandler(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBundleUpload)
	fh, err := c.FormFile("file")
	if err != nil {
		Err(c, CodeBadRequest, "请选择 zip 数据包")
		return
	}
	if !strings.EqualFold(filepath.Ext(fh.Filename), ".zip") {
		Err(c, CodeBadRequest, "只接受 .zip")
		return
	}

	tmp, err := os.MkdirTemp("", "epd-bundle-*")
	if err != nil {
		Err(c, CodeInternal, "创建临时目录失败")
		return
	}
	defer os.RemoveAll(tmp)

	zipPath := filepath.Join(tmp, "upload.zip")
	if err := c.SaveUploadedFile(fh, zipPath); err != nil {
		Err(c, CodeBadRequest, "保存上传文件失败")
		return
	}
	dbPath, err := extractDataZip(zipPath, filepath.Join(tmp, "unzip"))
	if err != nil {
		Err(c, CodeBadRequest, err.Error())
		return
	}
	if err := prepareBundleDB(dbPath); err != nil {
		Err(c, CodeBadRequest, err.Error())
		return
	}
	copied, missing, err := s.installBundleFiles(dbPath)
	if err != nil {
		Err(c, CodeInternal, err.Error())
		return
	}
	if err := s.Store.ReplaceTablesFrom(dbPath); err != nil {
		Err(c, CodeInternal, "导入数据库失败："+err.Error())
		return
	}

	words, _ := s.Store.CountWords()
	devices, _ := countRows(s.Store, `SELECT COUNT(*) FROM devices`)
	images, _ := countRows(s.Store, `SELECT COUNT(*) FROM images`)
	firmware, _ := countRows(s.Store, `SELECT COUNT(*) FROM firmware`)
	OK(c, gin.H{
		"words":    words,
		"devices":  devices,
		"images":   images,
		"firmware": firmware,
		"files":    copied,
		"missing":  missing,
	})
}

func prepareBundleDB(dbPath string) error {
	src, err := store.Open(dbPath)
	if err != nil {
		return fmt.Errorf("数据包里的数据库无法打开")
	}
	defer src.Close()
	if _, err := src.DB().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return err
	}
	var n int
	if err := src.DB().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'words'`).Scan(&n); err != nil || n == 0 {
		return fmt.Errorf("这不是墨水屏服务的数据库")
	}
	return nil
}

func (s *Server) installBundleFiles(srcDB string) (copied, missing int, err error) {
	imagesDir, fwDir := s.bundleDirs()
	cwd, err := os.Getwd()
	if err != nil {
		return 0, 0, err
	}
	root := filepath.Dir(srcDB)
	db, err := sql.Open("sqlite", srcDB)
	if err != nil {
		return 0, 0, err
	}
	defer db.Close()
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		return 0, 0, err
	}
	jobs := []struct {
		table, key, col, src string
		dst                   string
	}{
		{"images", "id", "orig_path", filepath.Join(root, "images"), imagesDir},
		{"images", "id", "bitmap_path", filepath.Join(root, "images"), imagesDir},
		{"firmware", "version", "path", filepath.Join(root, "firmware"), fwDir},
	}
	for _, job := range jobs {
		c, m, err := relocateFiles(db, cwd, job.table, job.key, job.col, job.src, job.dst)
		if err != nil {
			return copied, missing, err
		}
		copied += c
		missing += m
	}
	if _, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return copied, missing, err
	}
	return copied, missing, nil
}

func (s *Server) bundleDirs() (imagesDir, fwDir string) {
	root := filepath.Dir(s.Store.Path())
	imagesDir = filepath.Join(root, "images")
	fwDir = s.Config.FirmwareDir
	if fwDir == "" {
		fwDir = filepath.Join(root, "firmware")
	}
	return imagesDir, fwDir
}

func relocateFiles(db *sql.DB, cwd, table, keyCol, pathCol, srcDir, dstDir string) (copied, missing int, err error) {
	qTable, err := store.QuoteIdent(table)
	if err != nil {
		return 0, 0, err
	}
	qKey, err := store.QuoteIdent(keyCol)
	if err != nil {
		return 0, 0, err
	}
	qPath, err := store.QuoteIdent(pathCol)
	if err != nil {
		return 0, 0, err
	}
	rows, err := db.Query(`SELECT ` + qKey + `, ` + qPath + ` FROM ` + qTable)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	type item struct{ key, next string }
	var updates []item
	for rows.Next() {
		var key string
		var stored sql.NullString
		if err := rows.Scan(&key, &stored); err != nil {
			return 0, 0, err
		}
		if !stored.Valid || strings.TrimSpace(stored.String) == "" {
			continue
		}
		base := path.Base(strings.ReplaceAll(stored.String, `\`, `/`))
		dst := filepath.Join(dstDir, base)
		src := filepath.Join(srcDir, base)
		if st, statErr := os.Stat(src); statErr != nil || st.IsDir() {
			missing++
		} else if err := copyFile(src, dst); err != nil {
			return copied, missing, fmt.Errorf("复制 %s: %w", base, err)
		} else {
			copied++
		}
		updates = append(updates, item{key, pathForProcess(cwd, dst)})
	}
	if err := rows.Err(); err != nil {
		return copied, missing, err
	}
	stmt := `UPDATE ` + qTable + ` SET ` + qPath + ` = ? WHERE ` + qKey + ` = ?`
	for _, it := range updates {
		if _, err := db.Exec(stmt, it.next, it.key); err != nil {
			return copied, missing, err
		}
	}
	return copied, missing, nil
}

func pathForProcess(cwd, full string) string {
	rel, err := filepath.Rel(cwd, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return filepath.ToSlash(full)
	}
	return filepath.ToSlash(rel)
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

func countRows(s *store.Store, query string) (int, error) {
	var n int
	err := s.DB().QueryRow(query).Scan(&n)
	return n, err
}

// extractDataZip 解出 epd.db 以及 images/、firmware/ 下的文件，返回 epd.db 路径。
func extractDataZip(zipPath, dest string) (string, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("无法读取 zip")
	}
	defer r.Close()

	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	var written int64
	nfiles := 0
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := strings.ReplaceAll(f.Name, `\`, `/`)
		base := path.Base(name)
		if base == "epd-server.tar" || strings.HasSuffix(strings.ToLower(base), ".tar") {
			continue
		}
		if !bundleEntryWanted(name) {
			continue
		}
		nfiles++
		if nfiles > maxBundleFiles {
			return "", fmt.Errorf("压缩包文件过多")
		}
		if f.UncompressedSize64 > maxBundleUnzip {
			return "", fmt.Errorf("单个文件过大")
		}
		target, err := safeZipPath(dest, name)
		if err != nil {
			return "", err
		}
		written += int64(f.UncompressedSize64)
		if written > maxBundleUnzip {
			return "", fmt.Errorf("压缩包解压后过大")
		}
		if err := extractZipFile(f, target); err != nil {
			return "", err
		}
	}

	dbPath, err := findBundleDB(dest)
	if err != nil {
		return "", err
	}
	return dbPath, nil
}

func bundleEntryWanted(name string) bool {
	if strings.EqualFold(path.Base(name), "epd.db") {
		return true
	}
	for _, part := range strings.Split(name, "/") {
		if part == "images" || part == "firmware" {
			return true
		}
	}
	return false
}

func safeZipPath(root, name string) (string, error) {
	name = strings.ReplaceAll(name, `\`, `/`)
	if path.IsAbs(name) || strings.Contains(name, ":") {
		return "", fmt.Errorf("压缩包路径不合法")
	}
	clean := path.Clean(name)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("压缩包路径不合法")
	}
	full := filepath.Join(root, filepath.FromSlash(clean))
	rel, err := filepath.Rel(root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("压缩包路径不合法")
	}
	return full, nil
}

func extractZipFile(f *zip.File, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, rc); err != nil {
		return err
	}
	return out.Close()
}

func findBundleDB(root string) (string, error) {
	var found []string
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if strings.EqualFold(info.Name(), "epd.db") {
			found = append(found, p)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(found) == 0 {
		return "", fmt.Errorf("压缩包里没有 epd.db")
	}
	best := found[0]
	for _, p := range found[1:] {
		if bundleRank(p) > bundleRank(best) {
			best = p
		}
	}
	return best, nil
}

func bundleRank(dbPath string) int {
	dir := filepath.Dir(dbPath)
	score := 0
	if st, err := os.Stat(filepath.Join(dir, "images")); err == nil && st.IsDir() {
		score += 2
	}
	if st, err := os.Stat(filepath.Join(dir, "firmware")); err == nil && st.IsDir() {
		score += 2
	}
	return score
}
