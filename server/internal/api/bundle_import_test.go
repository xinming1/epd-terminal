package api

import (
	"archive/zip"
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/store"
)

func TestBundleImportReplacesData(t *testing.T) {
	live, cfg := newTestServer(t)
	if _, err := live.PutWord(&store.Word{Word: "gone", MeaningZh: "应被覆盖"}); err != nil {
		t.Fatal(err)
	}
	srv := &Server{Store: live, Config: cfg}

	srcDir := t.TempDir()
	dbFile := filepath.Join(srcDir, "data", "epd.db")
	if err := os.MkdirAll(filepath.Join(srcDir, "data", "images"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(srcDir, "data", "firmware"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "data", "images", "a.bin"), []byte("picture"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "data", "firmware", "1.0.bin"), []byte("fw"), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := store.Open(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := src.PutWord(&store.Word{Word: "kept", MeaningZh: "保留"}); err != nil {
		t.Fatal(err)
	}
	if err := src.PutDevice(&store.Device{ID: "desk", Token: "tok-desk", Name: "书桌", Orientation: "landscape"}); err != nil {
		t.Fatal(err)
	}
	if err := src.PutSetting("qweather_key", "test-key"); err != nil {
		t.Fatal(err)
	}
	if err := src.PutImage(&store.Image{ID: "img1", OrigPath: `data\images\a.bin`, BitmapPath: `data\images\a.bin`}); err != nil {
		t.Fatal(err)
	}
	if err := src.PutFirmware(&store.Firmware{Version: "1.0", Path: `data\firmware\1.0.bin`, Size: 2, Status: "available"}); err != nil {
		t.Fatal(err)
	}
	if _, err := src.DB().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	src.Close()

	zipBytes := zipTree(t, filepath.Join(srcDir, "data"), "data")
	body := &bytes.Buffer{}
	mw := multipart.NewWriter(body)
	part, err := mw.CreateFormFile("file", "epd-data.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(zipBytes); err != nil {
		t.Fatal(err)
	}
	mw.Close()

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/bundle", body)
	c.Request.Header.Set("Content-Type", mw.FormDataContentType())
	srv.bundleImportHandler(c)
	if w.Code != 200 {
		t.Fatalf("导入失败 %d %s", w.Code, w.Body.String())
	}

	if _, err := live.GetWord("gone"); err != store.ErrNotFound {
		t.Fatalf("旧单词应被覆盖，err=%v", err)
	}
	kept, err := live.GetWord("kept")
	if err != nil || kept.MeaningZh != "保留" {
		t.Fatalf("新单词未导入：%v %+v", err, kept)
	}
	if _, err := live.GetDevice("dev-1"); err != store.ErrNotFound {
		t.Fatalf("旧设备应被覆盖，err=%v", err)
	}
	dev, err := live.GetDevice("desk")
	if err != nil || dev.Token != "tok-desk" {
		t.Fatalf("设备未导入：%v %+v", err, dev)
	}
	key, err := live.GetSetting("qweather_key")
	if err != nil || key != "test-key" {
		t.Fatalf("设置未导入：%v %q", err, key)
	}

	var imgPath string
	if err := live.DB().QueryRow(`SELECT orig_path FROM images WHERE id = ?`, "img1").Scan(&imgPath); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(imgPath, `\`) || !strings.HasSuffix(imgPath, "a.bin") {
		t.Fatalf("图片路径未改写：%s", imgPath)
	}
	got, err := os.ReadFile(filepath.Join(filepath.Dir(live.Path()), "images", "a.bin"))
	if err != nil || string(got) != "picture" {
		t.Fatalf("图片文件未就位：%v %q", err, got)
	}
	fw, err := live.GetFirmware("1.0")
	if err != nil || strings.Contains(fw.Path, `\`) || !strings.HasSuffix(fw.Path, "1.0.bin") {
		t.Fatalf("固件路径未改写：%v %+v", err, fw)
	}
	fwBytes, err := os.ReadFile(filepath.Join(filepath.Dir(live.Path()), "firmware", "1.0.bin"))
	if err != nil || string(fwBytes) != "fw" {
		t.Fatalf("固件文件未就位：%v %q", err, fwBytes)
	}
}

func TestExtractDataZipRejectsSlip(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	wr, err := zw.Create("../epd.db")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wr.Write([]byte("nope")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "bad.zip")
	if err := os.WriteFile(zipPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractDataZip(zipPath, t.TempDir()); err == nil {
		t.Fatal("应拒绝跳出目录的路径")
	}
}

func zipTree(t *testing.T, root, prefix string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		name := prefix + "/" + filepath.ToSlash(rel)
		wr, err := zw.Create(name)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		_, err = wr.Write(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
