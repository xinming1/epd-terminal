// Package render 实现图片三值化（黑白红）与预设拼合，输出双平面 raw 位图。
package render

import (
	"image"
	"math"
)

// 三值化像素值：黑/白/红。
const (
	PixelWhite = 0 // 白
	PixelBlack = 1 // 黑
	PixelRed   = 2 // 红
)

// DitherResult 三值化结果：W×H 的像素矩阵，值为 PixelWhite/Black/Red。
type DitherResult struct {
	Width  int
	Height int
	Pixels []uint8 // 行优先，长度 W*H
}

// palette 三色屏可显示的颜色（sRGB），下标即 PixelWhite/PixelBlack/PixelRed。
// 红色默认纯红 255,0,0；真实墨水屏的红偏暗，可按实际观感在此调整。
var palette = [3][3]float64{
	PixelWhite: {255, 255, 255},
	PixelBlack: {0, 0, 0},
	PixelRed:   {255, 0, 0},
}

// lab CIE L*a*b* 颜色（D65），用于按感知距离找最近色。
type lab struct{ L, a, b float64 }

var (
	srgbToLinear [256]float64 // sRGB 8 位值 → 线性光
	paletteLab   [3]lab
)

func init() {
	for i := range srgbToLinear {
		c := float64(i) / 255.0
		if c <= 0.04045 {
			srgbToLinear[i] = c / 12.92
		} else {
			srgbToLinear[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
	for i, c := range palette {
		paletteLab[i] = rgbToLab(c[0], c[1], c[2])
	}
}

func labF(t float64) float64 {
	if t > 0.008856 {
		return math.Cbrt(t)
	}
	return 7.787*t + 16.0/116.0
}

// clamp255 把通道夹到 [0,255]。
func clamp255(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

// rgbToLab 把 sRGB（0..255，会先四舍五入夹取）转为 Lab。
func rgbToLab(r, g, b float64) lab {
	rl := srgbToLinear[int(clamp255(r)+0.5)]
	gl := srgbToLinear[int(clamp255(g)+0.5)]
	bl := srgbToLinear[int(clamp255(b)+0.5)]
	x := 0.4124564*rl + 0.3575761*gl + 0.1804375*bl
	y := 0.2126729*rl + 0.7151522*gl + 0.0721750*bl
	z := 0.0193339*rl + 0.1191920*gl + 0.9503041*bl
	fx := labF(x / 0.95047)
	fy := labF(y)
	fz := labF(z / 1.08883)
	return lab{L: 116*fy - 16, a: 500 * (fx - fy), b: 200 * (fy - fz)}
}

// nearestColor 在调色板 {白, 黑, 红} 中取与 (r,g,b) 感知距离（Lab 欧氏距离）最近的颜色。
// 返回 PixelWhite/PixelBlack/PixelRed。
func nearestColor(r, g, b float64) uint8 {
	c := rgbToLab(r, g, b)
	best, bestD := uint8(PixelWhite), math.MaxFloat64
	for i := range paletteLab {
		p := paletteLab[i]
		dl, da, db := c.L-p.L, c.a-p.a, c.b-p.b
		if d := dl*dl + da*da + db*db; d < bestD {
			best, bestD = uint8(i), d
		}
	}
	return best
}

// Tritone 对图像做 Floyd-Steinberg 三值化（黑白红）。
//   - 颜色判定：在 {白, 黑, 红} 中取 Lab 距离最近者，而不是写死阈值，
//     肤色等暖色会落到白而不是被误判成红；
//   - 蛇形扫描（奇数行从右向左）减少方向性纹理；
//   - 累加误差后的像素通道夹到 [0,255]，避免蓝/绿等色域外颜色使误差失控。
//
// 返回 DitherResult，像素仅含黑/白/红三值，绝不产生「既黑又红」像素。
// 透明像素按白底处理。
func Tritone(img image.Image) *DitherResult {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return &DitherResult{Width: 0, Height: 0, Pixels: []uint8{}}
	}

	// 统一为不透明 RGBA，再展开成浮点通道缓冲（含误差扩散累加）
	src := asRGBA(img)
	rBuf := make([]float64, w*h)
	gBuf := make([]float64, w*h)
	bBuf := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			si := y*src.Stride + x*4
			i := y*w + x
			rBuf[i] = float64(src.Pix[si])
			gBuf[i] = float64(src.Pix[si+1])
			bBuf[i] = float64(src.Pix[si+2])
		}
	}

	out := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		// 蛇形：偶数行左→右，奇数行右→左（误差扩散方向随之镜像）
		dir := 1
		xStart, xEnd := 0, w
		if y%2 == 1 {
			dir = -1
			xStart, xEnd = w-1, -1
		}
		for x := xStart; x != xEnd; x += dir {
			i := y*w + x
			oldR, oldG, oldB := clamp255(rBuf[i]), clamp255(gBuf[i]), clamp255(bBuf[i])
			px := nearestColor(oldR, oldG, oldB)
			out[i] = px

			c := palette[px]
			errR, errG, errB := oldR-c[0], oldG-c[1], oldB-c[2]

			// Floyd-Steinberg 误差扩散（7/16, 3/16, 5/16, 1/16），水平方向按扫描方向镜像
			diffuse := func(nx, ny int, factor float64) {
				if nx < 0 || nx >= w || ny >= h {
					return
				}
				j := ny*w + nx
				rBuf[j] += errR * factor
				gBuf[j] += errG * factor
				bBuf[j] += errB * factor
			}
			diffuse(x+dir, y, 7.0/16.0)
			diffuse(x-dir, y+1, 3.0/16.0)
			diffuse(x, y+1, 5.0/16.0)
			diffuse(x+dir, y+1, 1.0/16.0)
		}
	}

	return &DitherResult{Width: w, Height: h, Pixels: out}
}
