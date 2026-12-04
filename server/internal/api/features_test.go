package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/layout"
	"esp-epd-server/internal/store"
)

func adminAuth() string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte("admin:secret"))
}

// adminReq 发带 Basic 的请求（可带 body）。
func adminReq(t *testing.T, r http.Handler, method, path, contentType string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Authorization", adminAuth())
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

type wordsResp struct {
	Code int `json:"code"`
	Data struct {
		Imported int   `json:"imported"`
		Input    int   `json:"input"`
		Count    int64 `json:"count"`
	} `json:"data"`
}

// 内置四级词库导入：数量合理；重复导入不重复；已有词仅补空字段、不覆盖。
func TestWordsImportCET4(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, cfg := newTestServer(t)
	r := NewRouter(s, cfg)

	// 预置一个已有更丰富数据的词（含例句），导入内置词表不应覆盖
	if _, err := s.PutWord(&store.Word{Word: "abandon", MeaningZh: "自定义释义", ExampleEn: "Never abandon hope.", Source: "manual"}); err != nil {
		t.Fatal(err)
	}

	w := adminReq(t, r, "POST", "/api/v1/admin/words/import?preset=cet4", "", nil)
	if w.Code != 200 {
		t.Fatalf("导入四级失败 %d %s", w.Code, w.Body.String())
	}
	var resp wordsResp
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Data.Imported < 4000 {
		t.Errorf("四级词数过少：%d", resp.Data.Imported)
	}
	first := resp.Data.Count

	// 已有词：保留自定义释义与例句，补齐空的音标
	got, err := s.GetWord("abandon")
	if err != nil {
		t.Fatal(err)
	}
	if got.MeaningZh != "自定义释义" || got.ExampleEn != "Never abandon hope." {
		t.Errorf("已有数据被覆盖：%+v", got)
	}
	if got.Phonetic == "" {
		t.Errorf("空音标应被补齐")
	}

	// 重复导入：词数不变
	w = adminReq(t, r, "POST", "/api/v1/admin/words/import?preset=cet4", "", nil)
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Data.Count != first {
		t.Errorf("重复导入后词数变化：%d -> %d", first, resp.Data.Count)
	}

	// 统计接口
	w = adminReq(t, r, "GET", "/api/v1/admin/words", "", nil)
	var st struct {
		Data struct {
			Count int64 `json:"count"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &st)
	if st.Data.Count != first {
		t.Errorf("统计词数 %d, want %d", st.Data.Count, first)
	}

	// 未知 preset
	w = adminReq(t, r, "POST", "/api/v1/admin/words/import?preset=nope", "", nil)
	if w.Code != 400 {
		t.Errorf("未知 preset 应 400，got %d", w.Code)
	}
}

// 自定义上传：JSON 请求体与 CSV 文件，同词覆盖。
func TestWordsImportCustom(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, cfg := newTestServer(t)
	r := NewRouter(s, cfg)

	s.PutWord(&store.Word{Word: "foo", MeaningZh: "旧"})

	// JSON 体
	body := `[{"word":"foo","meaning_zh":"新释义","example_en":"foo bar"},{"word":"baz","meaning_zh":"巴"}]`
	w := adminReq(t, r, "POST", "/api/v1/admin/words/import", "application/json", []byte(body))
	if w.Code != 200 {
		t.Fatalf("JSON 导入失败 %d %s", w.Code, w.Body.String())
	}
	foo, _ := s.GetWord("foo")
	if foo.MeaningZh != "新释义" || foo.ExampleEn != "foo bar" {
		t.Errorf("同词应被覆盖：%+v", foo)
	}

	// CSV 文件（multipart），列顺序任意，带 BOM
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "words.csv")
	fw.Write([]byte("\ufeffmeaning_zh,word,phonetic\n你好,hello,/həˈləʊ/\n,,\n再见,bye,\n"))
	mw.Close()
	w = adminReq(t, r, "POST", "/api/v1/admin/words/import", mw.FormDataContentType(), buf.Bytes())
	if w.Code != 200 {
		t.Fatalf("CSV 导入失败 %d %s", w.Code, w.Body.String())
	}
	hello, err := s.GetWord("hello")
	if err != nil || hello.MeaningZh != "你好" || hello.Phonetic != "/həˈləʊ/" {
		t.Errorf("CSV 解析错误：%+v err=%v", hello, err)
	}

	// 非法 JSON / 缺 word 列
	w = adminReq(t, r, "POST", "/api/v1/admin/words/import", "application/json", []byte("not json"))
	if w.Code != 400 {
		t.Errorf("非法 JSON 应 400，got %d", w.Code)
	}
	var buf2 bytes.Buffer
	mw2 := multipart.NewWriter(&buf2)
	fw2, _ := mw2.CreateFormFile("file", "x.csv")
	fw2.Write([]byte("foo,bar\n1,2\n"))
	mw2.Close()
	w = adminReq(t, r, "POST", "/api/v1/admin/words/import", mw2.FormDataContentType(), buf2.Bytes())
	if w.Code != 400 {
		t.Errorf("缺 word 列应 400，got %d", w.Code)
	}
}

// 城市搜索（POST）：缺 Key/Host 时给出明确提示，而不是笼统的失败。
func TestWeatherCitySearchPostValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, cfg := newTestServer(t)
	r := NewRouter(s, cfg)

	w := adminReq(t, r, "POST", "/api/v1/admin/weather/city/search", "application/json", []byte(`{"q":"北京"}`))
	if w.Code != 400 {
		t.Fatalf("缺 Key/Host 应 400，got %d", w.Code)
	}
	var resp struct {
		Msg string `json:"msg"`
	}
	json.Unmarshal(w.Body.Bytes(), &resp)
	if !strings.Contains(resp.Msg, "Key") {
		t.Errorf("提示信息应说明需要 Key/Host：%q", resp.Msg)
	}

	w = adminReq(t, r, "POST", "/api/v1/admin/weather/city/search", "application/json", []byte(`{"q":""}`))
	if w.Code != 400 {
		t.Errorf("空关键字应 400，got %d", w.Code)
	}
	// 无鉴权不可访问
	req := httptest.NewRequest("POST", "/api/v1/admin/weather/city/search", strings.NewReader(`{"q":"x"}`))
	ww := httptest.NewRecorder()
	r.ServeHTTP(ww, req)
	if ww.Code != 401 {
		t.Errorf("无鉴权应 401，got %d", ww.Code)
	}
}

// StateBuilder 单例：多次获取同一实例；天气设置变更后重建。
func TestStateBuilderSingletonAndReset(t *testing.T) {
	s, cfg := newTestServer(t)
	srv := &Server{Store: s, Config: cfg}

	a := srv.stateBuilder()
	if b := srv.stateBuilder(); a != b {
		t.Fatal("stateBuilder 应返回同一实例")
	}

	c, _ := newGinContext("dev-1")
	c.Request = httptest.NewRequest("PUT", "/api/v1/admin/settings", strings.NewReader(`{"qweather_key":"k1"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	srv.settingsPutHandler(c)
	if b := srv.stateBuilder(); a == b {
		t.Error("天气设置变更后应重建 StateBuilder")
	}

	// 未变化的天气设置不应重建
	a2 := srv.stateBuilder()
	c2, _ := newGinContext("dev-1")
	c2.Request = httptest.NewRequest("PUT", "/api/v1/admin/settings", strings.NewReader(`{"qweather_key":"k1","tz_name":"Asia/Shanghai"}`))
	c2.Request.Header.Set("Content-Type", "application/json")
	srv.settingsPutHandler(c2)
	if b := srv.stateBuilder(); a2 != b {
		t.Error("天气设置未变化时不应重建 StateBuilder")
	}
}

type previewResp struct {
	Code int `json:"code"`
	Data struct {
		Screen struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"screen"`
		Modules []struct {
			ID      string `json:"id"`
			Type    string `json:"type"`
			Visible bool   `json:"visible"`
		} `json:"modules"`
	} `json:"data"`
}

// 预览：草稿布局 + 朝向覆盖；无草稿时用已保存/默认布局；device_id 可为空。
func TestPreview(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, cfg := newTestServer(t)
	s.PutWord(&store.Word{Word: "apple", MeaningZh: "苹果"})
	r := NewRouter(s, cfg)

	// 草稿：竖屏 + 仅一个单词模块
	body := `{"device_id":"dev-1","orientation":"portrait","modules":[{"id":"word","type":"word","x":0,"y":48,"w":480,"h":300,"visible":true,"refresh":{"mode":"full"}}]}`
	w := adminReq(t, r, "POST", "/api/v1/admin/preview", "application/json", []byte(body))
	if w.Code != 200 {
		t.Fatalf("预览失败 %d %s", w.Code, w.Body.String())
	}
	var resp previewResp
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Data.Screen.Width != 480 || resp.Data.Screen.Height != 800 {
		t.Errorf("朝向覆盖失败：%+v", resp.Data.Screen)
	}
	if len(resp.Data.Modules) != 1 || resp.Data.Modules[0].Type != "word" {
		t.Errorf("应使用草稿布局：%+v", resp.Data.Modules)
	}

	// 预览不应改动设备 version / 已保存布局
	dev, _ := s.GetDevice("dev-1")
	if dev.Version != 0 {
		t.Errorf("预览不应 bump version，got %d", dev.Version)
	}
	if p, err := s.GetLayoutPayload("dev-1", "portrait"); err == nil && p != "" {
		t.Errorf("预览不应保存布局：%s", p)
	}

	// 无草稿、无 device_id：默认模板（含时间栏）
	w = adminReq(t, r, "POST", "/api/v1/admin/preview", "application/json", []byte(`{}`))
	if w.Code != 200 {
		t.Fatalf("全局预览失败 %d %s", w.Code, w.Body.String())
	}
	resp = previewResp{}
	json.Unmarshal(w.Body.Bytes(), &resp)
	hasTime := false
	for _, m := range resp.Data.Modules {
		if m.Type == "time" {
			hasTime = true
		}
	}
	if resp.Data.Screen.Width != 800 || !hasTime {
		t.Errorf("默认预览应为横屏 + 时间栏：%+v", resp.Data)
	}

	// 非法朝向 / 未知设备
	w = adminReq(t, r, "POST", "/api/v1/admin/preview", "application/json", []byte(`{"orientation":"diagonal"}`))
	if w.Code != 400 {
		t.Errorf("非法朝向应 400，got %d", w.Code)
	}
	w = adminReq(t, r, "POST", "/api/v1/admin/preview", "application/json", []byte(`{"device_id":"nope"}`))
	if w.Code != 404 {
		t.Errorf("未知设备应 404，got %d", w.Code)
	}
}

// 拼合图 id 含斜杠（composed/<hash>）：设备下载路由与预览 PNG 路由都必须能匹配。
func TestComposedImageRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s, cfg := newTestServer(t)
	r := NewRouter(s, cfg)

	// 8x2 位图：每平面 1 字节/行 * 2 行 = 2 字节，共 4 字节
	data := []byte{0x80, 0x00, 0x00, 0x40} // 黑平面：(0,0) 黑；红平面：(1,1) 红
	composedCache.mu.Lock()
	composedCache.m["composed/testroute"] = data
	composedCache.mu.Unlock()
	t.Cleanup(func() {
		composedCache.mu.Lock()
		delete(composedCache.m, "composed/testroute")
		composedCache.mu.Unlock()
	})

	// 设备下载
	req := httptest.NewRequest("GET", "/api/v1/device/image/composed/testroute", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), data) {
		t.Errorf("设备下载拼合图失败：%d len=%d", w.Code, w.Body.Len())
	}

	// 预览 PNG
	w = adminReq(t, r, "GET", "/api/v1/admin/preview/image/composed/testroute?w=8&h=2", "", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("预览 PNG 失败：%d %s", w.Code, w.Header().Get("Content-Type"))
	}
	if !bytes.HasPrefix(w.Body.Bytes(), []byte("\x89PNG")) {
		t.Error("响应不是 PNG")
	}
	// 尺寸与数据不匹配 → 400
	w = adminReq(t, r, "GET", "/api/v1/admin/preview/image/composed/testroute?w=16&h=16", "", nil)
	if w.Code != 400 {
		t.Errorf("尺寸不匹配应 400，got %d", w.Code)
	}
}

// 图片端到端：上传 -> 读原图 -> 带 items 的草稿图片模块预览可见（拼合图 + PNG）-> 删除（清理原图文件）。
func TestImageUploadPreviewDelete(t *testing.T) {
	gin.SetMode(gin.TestMode)
	// 上传落盘到相对路径 data/images，切到临时目录避免污染仓库
	t.Chdir(t.TempDir())
	s, cfg := newTestServer(t)
	r := NewRouter(s, cfg)

	// 生成 16x16 红色 PNG 并 multipart 上传
	im := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			im.Set(x, y, color.RGBA{255, 0, 0, 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, im); err != nil {
		t.Fatal(err)
	}
	var form bytes.Buffer
	mw := multipart.NewWriter(&form)
	fw, _ := mw.CreateFormFile("file", "a.png")
	fw.Write(pngBuf.Bytes())
	mw.Close()
	w := adminReq(t, r, "POST", "/api/v1/admin/image", mw.FormDataContentType(), form.Bytes())
	if w.Code != 200 {
		t.Fatalf("上传失败 %d %s", w.Code, w.Body.String())
	}
	var up struct {
		Data struct {
			ImageID string `json:"image_id"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &up)
	id := up.Data.ImageID
	if id == "" {
		t.Fatalf("未返回 image_id：%s", w.Body.String())
	}
	origPath := filepath.Join("data", "images", id+".bin")
	if _, err := os.Stat(origPath); err != nil {
		t.Fatalf("原图应已落盘：%v", err)
	}

	// 读取原图
	w = adminReq(t, r, "GET", "/api/v1/admin/image/"+id+"/file", "", nil)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), pngBuf.Bytes()) {
		t.Fatalf("读取原图失败：%d len=%d", w.Code, w.Body.Len())
	}
	if ct := w.Header().Get("Content-Type"); ct != "image/png" {
		t.Errorf("Content-Type 应为 image/png，got %s", ct)
	}

	// 草稿：带 items 的图片模块应可见，并生成拼合图 id
	body := `{"modules":[{"id":"image","type":"image","x":0,"y":0,"w":16,"h":16,"visible":true,"refresh":{"mode":"full"},"preset":"single","items":[{"img":"` + id + `","rotate":0,"flip_h":false,"flip_v":false}]}]}`
	w = adminReq(t, r, "POST", "/api/v1/admin/preview", "application/json", []byte(body))
	if w.Code != 200 {
		t.Fatalf("预览失败 %d %s", w.Code, w.Body.String())
	}
	var pv struct {
		Data struct {
			Modules []struct {
				Visible bool                   `json:"visible"`
				Data    map[string]interface{} `json:"data"`
			} `json:"modules"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &pv)
	if len(pv.Data.Modules) != 1 || !pv.Data.Modules[0].Visible {
		t.Fatalf("带 items 的图片模块应可见：%s", w.Body.String())
	}
	composedID, _ := pv.Data.Modules[0].Data["image_id"].(string)
	if !strings.HasPrefix(composedID, "composed/") {
		t.Fatalf("应返回拼合图 id，got %q", composedID)
	}
	w = adminReq(t, r, "GET", "/api/v1/admin/preview/image/"+composedID+"?w=16&h=16", "", nil)
	if w.Code != 200 || !bytes.HasPrefix(w.Body.Bytes(), []byte("\x89PNG")) {
		t.Fatalf("预览 PNG 失败：%d", w.Code)
	}

	// 对照：items 为空的图片模块被隐藏（修复前的现象）
	empty := `{"modules":[{"id":"image","type":"image","x":0,"y":0,"w":16,"h":16,"visible":true,"refresh":{"mode":"full"},"preset":"single"}]}`
	w = adminReq(t, r, "POST", "/api/v1/admin/preview", "application/json", []byte(empty))
	pv.Data.Modules = nil
	json.Unmarshal(w.Body.Bytes(), &pv)
	if len(pv.Data.Modules) != 1 || pv.Data.Modules[0].Visible {
		t.Errorf("items 为空的图片模块应隐藏：%s", w.Body.String())
	}

	// 删除：记录与原图文件都应被清理
	w = adminReq(t, r, "DELETE", "/api/v1/admin/image/"+id, "", nil)
	if w.Code != 200 {
		t.Fatalf("删除失败 %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(origPath); !os.IsNotExist(err) {
		t.Errorf("删除后原图文件应不存在：%v", err)
	}
	w = adminReq(t, r, "GET", "/api/v1/admin/image/"+id+"/file", "", nil)
	if w.Code != 404 {
		t.Errorf("删除后读取原图应 404，got %d", w.Code)
	}
	w = adminReq(t, r, "DELETE", "/api/v1/admin/image/"+id, "", nil)
	if w.Code != 404 {
		t.Errorf("重复删除应 404，got %d", w.Code)
	}
}

// 固件按固定 id（time/word/memo/image）定位模块：后台生成的 "image-<ts>" 等 id 下发前应规整为类型名。
func TestNormalizeModuleIDs(t *testing.T) {
	mods := []layout.Module{
		{ID: "image-1796226192384", Type: "image"},
		{ID: "word-1", Type: "word"},
		{ID: "memo", Type: "memo"},
		{ID: "image-2", Type: "image"}, // 同类型第二个：保持原样
		{ID: "time", Type: "time"},
	}
	normalizeModuleIDs(mods)
	want := []string{"image", "word", "memo", "image-2", "time"}
	for i, m := range mods {
		if m.ID != want[i] {
			t.Errorf("mods[%d].ID = %q, want %q", i, m.ID, want[i])
		}
	}

	// 类型名已被其他模块占用：不改名，避免出现重复 id
	mods = []layout.Module{{ID: "image-9", Type: "image"}, {ID: "image", Type: "image"}}
	normalizeModuleIDs(mods)
	if mods[0].ID != "image-9" || mods[1].ID != "image" {
		t.Errorf("类型名被占用时不应改名：%+v", mods)
	}
}

func TestBuildStateMultipleMemos(t *testing.T) {
	s, cfg := newTestServer(t)
	srv := &Server{Store: s, Config: cfg}
	if err := s.PutMemo(&store.Memo{
		ID:        "m1",
		DeviceID:  "dev-1",
		Text:      "买牛奶",
		CreatedAt: "2026-12-03T01:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutMemo(&store.Memo{
		ID:        "m2",
		DeviceID:  "dev-1",
		Text:      "记得回电话",
		CreatedAt: "2026-12-03T02:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	st, err := srv.stateBuilder().BuildStatePreview("dev-1", PreviewOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	var got string
	for _, m := range st.Modules {
		if m.Type == "memo" {
			if !m.Visible {
				t.Fatalf("期望 memo 模块可见")
			}
			data, _ := m.Data.(map[string]interface{})
			got, _ = data["text"].(string)
		}
	}
	want := "1. 记得回电话\n2. 买牛奶"
	if got != want {
		t.Errorf("多条备忘拼接错误: got %q, want %q", got, want)
	}
}
