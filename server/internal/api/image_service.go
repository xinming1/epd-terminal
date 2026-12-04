// 图片端到端服务：拼合缓存 + 下载（T07 渲染接线）。
// 上传的原始图按 layout 的 image 模块（preset + items）拼合为三色位图，
// 以 composed/<hash> 为 id 缓存，设备通过 GET /device/image/:id 下载双平面 raw。
package api

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"  // 注册 GIF 解码
	_ "image/jpeg" // 注册 JPEG 解码
	_ "image/png"  // 注册 PNG 解码
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	_ "golang.org/x/image/bmp"  // 注册 BMP 解码
	_ "golang.org/x/image/webp" // 注册 WebP 解码

	"esp-epd-server/internal/layout"
	"esp-epd-server/internal/observability"
	"esp-epd-server/internal/render"
)

// 上传图片的像素数上限（宽×高），避免解码超大图占用过多内存。
const maxImagePixels = 64 * 1000 * 1000

// slowComposeThreshold 拼合耗时超过该值时记 WARN 日志。
const slowComposeThreshold = time.Second

// composedCache 拼合图缓存（内存）。key = composed/<hash>，value = 双平面 raw 字节。
// 内网单用户场景，图片量小，内存缓存足够；重启后由 state 重新拼合填充。
var composedCache = struct {
	mu sync.Mutex
	m  map[string][]byte
}{m: make(map[string][]byte)}

// loadOrigImage 读原始图并解码；JPEG 按 EXIF 方向校正为正常朝向（手机竖拍照片）。
func (b *StateBuilder) loadOrigImage(imageID string) (image.Image, error) {
	im, err := b.Store.GetImage(imageID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(im.OrigPath)
	if err != nil {
		return nil, err
	}
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if format == "jpeg" {
		img = render.ApplyOrientation(img, render.ExifOrientation(data))
	}
	return img, nil
}

// composeImage 按 image 模块的 preset + items 拼合为三色位图，缓存并返回 composed id。
// composed id = "composed/" + md5(preset|w x h|各子图引用)，内容变化即 id 变化（天然缓存失效）。
func (b *StateBuilder) composeImage(m *layout.Module) (string, error) {
	start := time.Now() // 含原图读取/解码耗时（大图解码是主要开销）
	keyParts := []string{m.Preset, fmt.Sprintf("%dx%d", m.W, m.H)}
	subs := make([]render.SubImage, 0, len(m.Items))
	for _, item := range m.Items {
		img, err := b.loadOrigImage(item.Img)
		if err != nil {
			return "", fmt.Errorf("load image %s: %w", item.Img, err)
		}
		subs = append(subs, render.SubImage{Img: img, Rotate: item.Rotate, FlipH: item.FlipH, FlipV: item.FlipV})
		keyParts = append(keyParts, fmt.Sprintf("%s:%d:%t:%t", item.Img, item.Rotate, item.FlipH, item.FlipV))
	}
	composedID := "composed/" + render.MD5Hex([]byte(strings.Join(keyParts, "|")))[:16]

	// 命中缓存直接返回
	composedCache.mu.Lock()
	if _, ok := composedCache.m[composedID]; ok {
		composedCache.mu.Unlock()
		return composedID, nil
	}
	composedCache.mu.Unlock()

	// 拼合 + 缓存（耗时埋点：超过阈值记 WARN）
	defer func() { observability.LogImageProcess(m.W, m.H, start, slowComposeThreshold) }()
	bmp := render.Compose(render.ComposeInput{Preset: m.Preset, Width: m.W, Height: m.H, SubImgs: subs})
	data := bmp.BitmapBytes()
	composedCache.mu.Lock()
	composedCache.m[composedID] = data
	composedCache.mu.Unlock()
	return composedID, nil
}

// imageDownloadHandler 实现 GET /api/v1/device/image/:id。
// 返回双平面 raw 位图（黑/白平面 + 红/白平面），附 ETag（内容 MD5）+ Content-Length。
func (s *Server) imageDownloadHandler(c *gin.Context) {
	id := strings.TrimPrefix(c.Param("id"), "/") // 通配路由参数带前导 /
	composedCache.mu.Lock()
	data, ok := composedCache.m[id]
	composedCache.mu.Unlock()
	if !ok {
		Err(c, CodeNotFound, "image not found")
		return
	}
	c.Header("Content-Type", "application/octet-stream")
	c.Header("Content-Length", strconv.Itoa(len(data)))
	c.Header("ETag", `"`+render.MD5Hex(data)+`"`)
	c.Data(http.StatusOK, "application/octet-stream", data)
}
