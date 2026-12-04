package api

import (
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/layout"
)

// previewHandler 实现 POST /api/v1/admin/preview。
// 请求体 {device_id?, orientation?, modules?}：
//   - modules 非空：用未保存的草稿布局预览；为空：用已保存布局（与设备实际 state 一致）；
//   - device_id 为空：不查设备（全局预览）。
//
// 返回与设备 GET /device/state 同结构的 state，供后台 canvas 按固件规则绘制。
func (s *Server) previewHandler(c *gin.Context) {
	var req struct {
		DeviceID    string          `json:"device_id"`
		Orientation string          `json:"orientation"`
		Modules     []layout.Module `json:"modules"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Err(c, CodeBadRequest, "invalid body")
		return
	}
	if req.Orientation != "" && req.Orientation != string(layout.OrientationLandscape) &&
		req.Orientation != string(layout.OrientationPortrait) {
		Err(c, CodeBadRequest, "invalid orientation")
		return
	}

	state, err := s.stateBuilder().BuildStatePreview(req.DeviceID, PreviewOptions{
		Orientation: req.Orientation,
		Modules:     req.Modules,
		DryRun:      true, // 预览不写学习记录
	})
	if err != nil {
		Err(c, CodeNotFound, "device not found")
		return
	}
	OK(c, state)
}

// previewImageHandler 实现 GET /api/v1/admin/preview/image/*id?w=&h=。
// 把拼合后的双平面 raw 位图渲染成 PNG（黑/红/白三色），供预览页显示图片模块。
// w/h 为图片模块的像素宽高（用于还原行字节数）。
func (s *Server) previewImageHandler(c *gin.Context) {
	id := strings.TrimPrefix(c.Param("id"), "/")
	w, _ := strconv.Atoi(c.Query("w"))
	h, _ := strconv.Atoi(c.Query("h"))
	if w <= 0 || h <= 0 || w > 2000 || h > 2000 {
		Err(c, CodeBadRequest, "invalid w/h")
		return
	}

	composedCache.mu.Lock()
	data, ok := composedCache.m[id]
	composedCache.mu.Unlock()
	if !ok {
		Err(c, CodeNotFound, "image not found")
		return
	}
	rowBytes := (w + 7) / 8
	half := rowBytes * h
	if len(data) != half*2 {
		Err(c, CodeBadRequest, "w/h does not match image")
		return
	}
	black, red := data[:half], data[half:]

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	white := color.NRGBA{255, 255, 255, 255}
	blk := color.NRGBA{0, 0, 0, 255}
	rd := color.NRGBA{200, 0, 0, 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			idx := y*rowBytes + x/8
			mask := byte(1) << (7 - uint(x%8))
			switch {
			case black[idx]&mask != 0:
				img.SetNRGBA(x, y, blk)
			case red[idx]&mask != 0:
				img.SetNRGBA(x, y, rd)
			default:
				img.SetNRGBA(x, y, white)
			}
		}
	}
	c.Header("Content-Type", "image/png")
	c.Status(http.StatusOK)
	_ = png.Encode(c.Writer, img)
}
