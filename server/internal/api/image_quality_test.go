package api

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"golang.org/x/image/bmp"
)

// uploadImageBytes 以 multipart 上传 data，返回响应与解析出的 image_id（失败时为空）。
func uploadImageBytes(t *testing.T, r http.Handler, filename string, data []byte) (*httptest.ResponseRecorder, string) {
	t.Helper()
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(data)
	mw.Close()
	w := adminReq(t, r, "POST", "/api/v1/admin/image", mw.FormDataContentType(), form.Bytes())
	var resp struct {
		Data struct {
			ImageID string `json:"image_id"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &resp)
	return w, resp.Data.ImageID
}

// exifOrientationJPEG 把 EXIF 方向 APP1 段插到 JPEG 的 SOI 之后（大端 TIFF）。
func exifOrientationJPEG(t *testing.T, jpg []byte, orientation uint16) []byte {
	t.Helper()
	var tiff bytes.Buffer
	tiff.WriteString("MM")
	binary.Write(&tiff, binary.BigEndian, uint16(42))
	binary.Write(&tiff, binary.BigEndian, uint32(8)) // IFD0 偏移
	binary.Write(&tiff, binary.BigEndian, uint16(1)) // 1 个条目
	binary.Write(&tiff, binary.BigEndian, uint16(0x0112))
	binary.Write(&tiff, binary.BigEndian, uint16(3)) // SHORT
	binary.Write(&tiff, binary.BigEndian, uint32(1)) // count
	binary.Write(&tiff, binary.BigEndian, orientation)
	tiff.Write([]byte{0, 0})                         // value 字段补齐
	binary.Write(&tiff, binary.BigEndian, uint32(0)) // 下一个 IFD

	seg := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	app1 := []byte{0xFF, 0xE1, byte((len(seg) + 2) >> 8), byte(len(seg) + 2)}
	app1 = append(app1, seg...)

	out := append([]byte{}, jpg[:2]...) // SOI
	out = append(out, app1...)
	return append(out, jpg[2:]...)
}

// hugePNGHeader 构造只有签名 + IHDR 的 PNG 头，声明 w×h 灰度图（DecodeConfig 足以读出尺寸）。
func hugePNGHeader(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte("\x89PNG\r\n\x1a\n"))
	ihdr := new(bytes.Buffer)
	binary.Write(ihdr, binary.BigEndian, w)
	binary.Write(ihdr, binary.BigEndian, h)
	ihdr.Write([]byte{8, 0, 0, 0, 0}) // 8 位、灰度、默认压缩/滤波/无隔行
	binary.Write(&buf, binary.BigEndian, uint32(ihdr.Len()))
	buf.WriteString("IHDR")
	buf.Write(ihdr.Bytes())
	crc := crc32.NewIEEE()
	crc.Write([]byte("IHDR"))
	crc.Write(ihdr.Bytes())
	binary.Write(&buf, binary.BigEndian, crc.Sum32())
	return buf.Bytes()
}

// 上传校验：非图片 400；超大图 400；BMP 可上传并记录宽高。
func TestImageUploadValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Chdir(t.TempDir())
	s, cfg := newTestServer(t)
	r := NewRouter(s, cfg)

	// 非图片（如 HEIC/文本）：400，且不落库
	w, id := uploadImageBytes(t, r, "x.heic", []byte("this is not an image"))
	if w.Code != 400 || id != "" {
		t.Errorf("非图片应 400，got %d %s", w.Code, w.Body.String())
	}

	// 超过像素上限：400
	w, id = uploadImageBytes(t, r, "huge.png", hugePNGHeader(10000, 10000))
	if w.Code != 400 || id != "" {
		t.Errorf("超大图应 400，got %d %s", w.Code, w.Body.String())
	}
	if list, _ := s.ListImages(); len(list) != 0 {
		t.Errorf("校验失败的图片不应入库，got %d 条", len(list))
	}

	// BMP：支持，并记录宽高
	src := image.NewRGBA(image.Rect(0, 0, 30, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 30; x++ {
			src.Set(x, y, color.RGBA{200, 30, 30, 255})
		}
	}
	var bmpBuf bytes.Buffer
	if err := bmp.Encode(&bmpBuf, src); err != nil {
		t.Fatal(err)
	}
	w, id = uploadImageBytes(t, r, "a.bmp", bmpBuf.Bytes())
	if w.Code != 200 || id == "" {
		t.Fatalf("BMP 应可上传，got %d %s", w.Code, w.Body.String())
	}
	im, err := s.GetImage(id)
	if err != nil {
		t.Fatal(err)
	}
	if im.Width != 30 || im.Height != 20 {
		t.Errorf("应记录图片宽高 30x20，got %dx%d", im.Width, im.Height)
	}

	// 读取时能正常解码
	srv := &Server{Store: s, Config: cfg}
	got, err := srv.stateBuilder().loadOrigImage(id)
	if err != nil {
		t.Fatalf("BMP 解码失败：%v", err)
	}
	if got.Bounds().Dx() != 30 || got.Bounds().Dy() != 20 {
		t.Errorf("BMP 解码尺寸 %v", got.Bounds())
	}
}

// JPEG 的 EXIF 方向应在读取时自动校正（方向 6：顺时针 90°，40x20 → 20x40）。
func TestLoadOrigImageAppliesExifOrientation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Chdir(t.TempDir())
	s, cfg := newTestServer(t)
	r := NewRouter(s, cfg)
	srv := &Server{Store: s, Config: cfg}

	src := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if x < 20 {
				c = color.RGBA{0, 0, 0, 255} // 左半黑、右半白
			}
			src.Set(x, y, c)
		}
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, src, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}

	// 无 EXIF：保持 40x20
	_, plainID := uploadImageBytes(t, r, "plain.jpg", jpg.Bytes())
	img, err := srv.stateBuilder().loadOrigImage(plainID)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 40 || img.Bounds().Dy() != 20 {
		t.Errorf("无 EXIF 应保持 40x20，got %v", img.Bounds())
	}

	// 方向 6：顺时针旋转 90° → 20x40；原来的左半（黑）应变成上半
	w, id := uploadImageBytes(t, r, "rot.jpg", exifOrientationJPEG(t, jpg.Bytes(), 6))
	if w.Code != 200 || id == "" {
		t.Fatalf("带 EXIF 的 JPEG 上传失败 %d %s", w.Code, w.Body.String())
	}
	img, err = srv.stateBuilder().loadOrigImage(id)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 20 || img.Bounds().Dy() != 40 {
		t.Fatalf("方向 6 应得到 20x40，got %v", img.Bounds())
	}
	topR, _, _, _ := img.At(10, 5).RGBA()
	botR, _, _, _ := img.At(10, 35).RGBA()
	if topR>>8 > 60 || botR>>8 < 195 {
		t.Errorf("旋转后上半应为黑、下半应为白，got top=%d bottom=%d", topR>>8, botR>>8)
	}
}
