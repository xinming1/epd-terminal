package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/store"
)

// newFirmwareTestServer 建立固件接口测试服务。
func newFirmwareTestServer(t *testing.T) (*store.Store, *Server) {
	t.Helper()
	s, cfg := newTestServer(t)
	cfg.FirmwareDir = filepath.Join(t.TempDir(), "firmware")
	srv := &Server{Store: s, Config: cfg}
	return s, srv
}

// uploadFirmware 通过 multipart 上传固件并返回响应。
func uploadFirmware(t *testing.T, srv *Server, version string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("version", version)
	fw, _ := w.CreateFormFile("file", version+".bin")
	fw.Write(content)
	w.Close()

	c, rec := newGinContext("dev-1")
	c.Request = httptest.NewRequest("POST", "/api/v1/admin/firmware", &buf)
	c.Request.Header.Set("Content-Type", w.FormDataContentType())

	srv.firmwareUploadHandler(c)
	return rec
}

// TestFirmwareUpload 验证上传后能查询到 version/size/sha256，status 可切换（DoD 1）。
func TestFirmwareUpload(t *testing.T) {
	s, srv := newFirmwareTestServer(t)

	content := []byte("fake-firmware-binary-content-12345")
	content[0] = 0xE9
	sum := sha256.Sum256(content)
	wantSHA := hex.EncodeToString(sum[:])

	rec := uploadFirmware(t, srv, "1.0.0", content)
	if rec.Code != 200 {
		t.Fatalf("上传应返回 200，实际 %d", rec.Code)
	}

	// 查询
	fw, err := s.GetFirmware("1.0.0")
	if err != nil {
		t.Fatalf("查询固件失败: %v", err)
	}
	if fw.Size != int64(len(content)) {
		t.Errorf("size = %d, want %d", fw.Size, len(content))
	}
	if fw.SHA256 != wantSHA {
		t.Errorf("sha256 = %s, want %s", fw.SHA256, wantSHA)
	}
	if fw.Status != "available" {
		t.Errorf("status = %s, want available", fw.Status)
	}

	// 切换 status
	if err := s.UpdateFirmwareStatus("1.0.0", "disabled", 0); err != nil {
		t.Fatalf("切换 status 失败: %v", err)
	}
	fw2, _ := s.GetFirmware("1.0.0")
	if fw2.Status != "disabled" {
		t.Errorf("切换后 status = %s, want disabled", fw2.Status)
	}
}

// TestFirmwarePartDownload 验证分片下载（DoD 2）：offset=0&len=4096 返回前 4KB，拼接后 sha256 一致。
func TestFirmwarePartDownload(t *testing.T) {
	_, srv := newFirmwareTestServer(t)

	// 生成 10KB 固件（> 4KB，测试分片）
	content := make([]byte, 10000)
	for i := range content {
		content[i] = byte(i % 256)
	}
	content[0] = 0xE9
	sum := sha256.Sum256(content)
	wantSHA := hex.EncodeToString(sum[:])

	uploadFirmware(t, srv, "2.0.0", content)

	// 下载第一片 4KB
	c, rec := newGinContext("dev-1")
	c.Request = httptest.NewRequest("GET", "/api/v1/device/firmware/part?version=2.0.0&offset=0&len=4096", nil)
	srv.firmwarePartHandler(c)

	if rec.Code != 200 {
		t.Fatalf("分片下载应返回 200，实际 %d", rec.Code)
	}
	firstChunk := rec.Body.Bytes()
	if len(firstChunk) != 4096 {
		t.Errorf("第一片大小 = %d, want 4096", len(firstChunk))
	}
	if !bytes.Equal(firstChunk, content[:4096]) {
		t.Errorf("第一片内容与原文件前 4KB 不一致")
	}

	// 下载剩余分片并拼接
	var assembled []byte
	offset := 0
	for offset < len(content) {
		c, rec := newGinContext("dev-1")
		url := "/api/v1/device/firmware/part?version=2.0.0&offset=" + strconv.Itoa(offset) + "&len=4096"
		c.Request = httptest.NewRequest("GET", url, nil)
		srv.firmwarePartHandler(c)
		if rec.Code != 200 {
			t.Fatalf("offset=%d 分片下载失败 code=%d", offset, rec.Code)
		}
		chunk := rec.Body.Bytes()
		assembled = append(assembled, chunk...)
		offset += len(chunk)
	}

	// 拼接后 sha256 一致
	assembledSum := sha256.Sum256(assembled)
	if hex.EncodeToString(assembledSum[:]) != wantSHA {
		t.Errorf("拼接后 sha256 不一致")
	}
	if len(assembled) != len(content) {
		t.Errorf("拼接后大小 = %d, want %d", len(assembled), len(content))
	}
}

// TestFirmwarePartIdempotent 验证分片幂等（DoD 风险项）：相同 offset 返回相同数据。
func TestFirmwarePartIdempotent(t *testing.T) {
	_, srv := newFirmwareTestServer(t)
	content := make([]byte, 5000)
	for i := range content {
		content[i] = byte(i % 256)
	}
	content[0] = 0xE9
	uploadFirmware(t, srv, "3.0.0", content)

	// 相同 offset 两次请求
	download := func() []byte {
		c, rec := newGinContext("dev-1")
		c.Request = httptest.NewRequest("GET", "/api/v1/device/firmware/part?version=3.0.0&offset=100&len=1000", nil)
		srv.firmwarePartHandler(c)
		return rec.Body.Bytes()
	}
	a := download()
	b := download()
	if !bytes.Equal(a, b) {
		t.Errorf("相同 offset 两次下载数据不一致（非幂等）")
	}
}

// TestFirmwareResultReport 验证 result 上报被记录（DoD 3）。
func TestFirmwareResultReport(t *testing.T) {
	s, srv := newFirmwareTestServer(t)

	body := `{"version":"1.0.0","stage":"success"}`
	c, rec := newGinContext("dev-1")
	c.Request = httptest.NewRequest("POST", "/api/v1/device/firmware/result", bytes.NewBufferString(body))
	c.Request.Header.Set("Content-Type", "application/json")

	srv.firmwareResultHandler(c)

	if rec.Code != 200 {
		t.Fatalf("result 上报应返回 200，实际 %d", rec.Code)
	}
	var resp struct {
		Code int `json:"code"`
		Data struct {
			Received bool `json:"received"`
		} `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Code != 0 || !resp.Data.Received {
		t.Errorf("result 上报响应错误：%+v", resp)
	}
	ota, err := s.GetDeviceOTA("dev-1")
	if err != nil {
		t.Fatalf("读取升级状态失败: %v", err)
	}
	if ota.Stage != "success" || ota.TargetVersion != "1.0.0" {
		t.Errorf("升级状态 = %+v", ota)
	}
}

// TestFirmwareResultFailedLogs 验证失败上报（DoD 3：触发 ERROR 日志，此处验证 handler 正常处理）。
func TestFirmwareResultFailedLogs(t *testing.T) {
	_, srv := newFirmwareTestServer(t)

	body := `{"version":"1.0.0","stage":"failed","error":"verify sha256 mismatch"}`
	c, rec := newGinContext("dev-1")
	c.Request = httptest.NewRequest("POST", "/api/v1/device/firmware/result", bytes.NewBufferString(body))
	c.Request.Header.Set("Content-Type", "application/json")

	srv.firmwareResultHandler(c)

	if rec.Code != 200 {
		t.Fatalf("失败上报应返回 200（记录后响应），实际 %d", rec.Code)
	}
}

// TestFirmwareDownloadNoToken 验证无 token 下载返回 40100（DoD 4）。
// 通过中间件测试：不带 Authorization 头访问分片接口。
func TestFirmwareDownloadNoToken(t *testing.T) {
	_, srv := newFirmwareTestServer(t)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/api/v1/device/firmware/part?version=1.0.0&offset=0", nil)

	// 直接调用鉴权中间件
	auth := srv.DeviceAuth()
	auth(c)

	var resp struct {
		Code int `json:"code"`
	}
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code != 40100 {
		t.Errorf("无 token 应返回 40100，实际 %d", resp.Code)
	}
}

func decodeMsg(t *testing.T, rec *httptest.ResponseRecorder) (int, string) {
	t.Helper()
	var resp struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应非 JSON: %v body=%s", err, rec.Body.String())
	}
	return resp.Code, resp.Msg
}

func TestFirmwarePublishDisablesPrevious(t *testing.T) {
	s, srv := newFirmwareTestServer(t)
	first := []byte{0xE9, 0x01, 0x02}
	second := []byte{0xE9, 0x03, 0x04}
	if rec := uploadFirmware(t, srv, "1.0.0", first); rec.Code != 200 {
		t.Fatalf("第一份上传失败 %d %s", rec.Code, rec.Body.String())
	}
	if rec := uploadFirmware(t, srv, "1.1.0", second); rec.Code != 200 {
		t.Fatalf("第二份上传失败 %d %s", rec.Code, rec.Body.String())
	}
	old, err := s.GetFirmware("1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if old.Status != "disabled" {
		t.Errorf("旧版本 status = %s, want disabled", old.Status)
	}
	cur, err := s.GetLatestAvailableFirmware()
	if err != nil {
		t.Fatal(err)
	}
	if cur.Version != "1.1.0" {
		t.Errorf("当前发布 = %s, want 1.1.0", cur.Version)
	}
}

func TestFirmwareRejectsBadImage(t *testing.T) {
	_, srv := newFirmwareTestServer(t)

	rec := uploadFirmware(t, srv, "bad-magic", []byte{0x00, 0x01, 0x02})
	code, msg := decodeMsg(t, rec)
	if code != CodeBadRequest || msg != "不是 ESP32 应用程序" {
		t.Errorf("魔数 code=%d msg=%s", code, msg)
	}

	rec = uploadFirmware(t, srv, "too-big", append([]byte{0xE9}, make([]byte, firmwareSlotMax)...))
	code, msg = decodeMsg(t, rec)
	if code != CodeBadRequest || msg != "超过 OTA 槽" {
		t.Errorf("超限 code=%d msg=%s", code, msg)
	}

	merged := make([]byte, firmwareMergedSize)
	merged[0] = 0xE9
	rec = uploadFirmware(t, srv, "merged", merged)
	code, msg = decodeMsg(t, rec)
	if code != CodeBadRequest || msg != "整片 Flash 镜像" {
		t.Errorf("整片镜像 code=%d msg=%s", code, msg)
	}
}

func TestFirmwareRejectsSameSHA(t *testing.T) {
	_, srv := newFirmwareTestServer(t)
	body := []byte{0xE9, 0x11, 0x22, 0x33}
	if rec := uploadFirmware(t, srv, "1.0.0", body); rec.Code != 200 {
		t.Fatalf("首次上传失败 %d", rec.Code)
	}
	rec := uploadFirmware(t, srv, "1.0.1", body)
	code, msg := decodeMsg(t, rec)
	if code != CodeConflict || msg != "已是当前发布版本" {
		t.Errorf("相同哈希 code=%d msg=%s", code, msg)
	}
}
