package render

import (
	"image"
	"image/color"
	"image/draw"

	xdraw "golang.org/x/image/draw"
)

// asRGBA 把任意图像规整为原点在 (0,0) 的不透明 *image.RGBA。
// 透明像素合成到白底（否则透明 PNG 的透明区会被当成黑色）。
// 已经满足条件的 *image.RGBA 直接复用，不拷贝。
func asRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok && rgba.Rect.Min == (image.Point{}) && rgba.Opaque() {
		return rgba
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Over)
	return dst
}

// ScaleFit 等比例缩放图像到目标宽高（cover 模式：填满目标区域，超出部分居中裁切）。
// 保持宽高比，不拉伸变形。使用 CatmullRom 高质量重采样，一步完成「裁切 + 缩放」，
// 缩小照片时不会产生最近邻的锯齿。
func ScaleFit(img image.Image, targetW, targetH int) image.Image {
	src := asRGBA(img)
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	if sw == 0 || sh == 0 || targetW <= 0 || targetH <= 0 {
		return img
	}

	// cover：在源图上取与目标同宽高比的最大居中矩形
	cw, ch := sw, sh
	if sw*targetH > sh*targetW {
		// 源图更宽：裁左右
		cw = int(float64(sh)*float64(targetW)/float64(targetH) + 0.5)
	} else {
		// 源图更高（或同比）：裁上下
		ch = int(float64(sw)*float64(targetH)/float64(targetW) + 0.5)
	}
	if cw < 1 {
		cw = 1
	}
	if ch < 1 {
		ch = 1
	}
	if cw > sw {
		cw = sw
	}
	if ch > sh {
		ch = sh
	}
	x0, y0 := (sw-cw)/2, (sh-ch)/2

	dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, image.Rect(x0, y0, x0+cw, y0+ch), xdraw.Src, nil)
	return dst
}

// boundSize 当图像最长边超过 maxSide 时等比降采样到 maxSide，否则原样返回。
// 用于在旋转/翻转之前先缩小大图（手机照片动辄上千万像素），质量不受影响、速度大幅提升。
func boundSize(img image.Image, maxSide int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	longest := w
	if h > longest {
		longest = h
	}
	if maxSide <= 0 || longest <= maxSide {
		return img
	}
	nw := int(float64(w)*float64(maxSide)/float64(longest) + 0.5)
	nh := int(float64(h)*float64(maxSide)/float64(longest) + 0.5)
	if nw < 1 {
		nw = 1
	}
	if nh < 1 {
		nh = 1
	}
	src := asRGBA(img)
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Src, nil)
	return dst
}

// Rotate90 顺时针旋转 90°。
func Rotate90(img image.Image) image.Image {
	src := asRGBA(img)
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, h, w))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			si := y*src.Stride + x*4
			di := x*dst.Stride + (h-1-y)*4 // (x,y) -> (h-1-y, x)
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}

// Rotate 按 rotate 值旋转（0/90/180/270）。
func Rotate(img image.Image, rotate int) image.Image {
	switch ((rotate % 360) + 360) % 360 {
	case 90:
		return Rotate90(img)
	case 180:
		return Rotate90(Rotate90(img))
	case 270:
		return Rotate90(Rotate90(Rotate90(img)))
	default:
		return img
	}
}

// Flip 水平/垂直翻转。
func Flip(img image.Image, flipH, flipV bool) image.Image {
	if !flipH && !flipV {
		return img
	}
	src := asRGBA(img)
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		sy := y
		if flipV {
			sy = h - 1 - y
		}
		for x := 0; x < w; x++ {
			sx := x
			if flipH {
				sx = w - 1 - x
			}
			si := sy*src.Stride + sx*4
			di := y*dst.Stride + x*4
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}

// Bitmap 双平面 raw 位图（T01 契约 §6）。
type Bitmap struct {
	Width  int
	Height int
	// Black 黑/白平面：每像素 1 bit，bit=1 表示黑。行优先，MSB 优先。
	Black []byte
	// Red 红/白平面：每像素 1 bit，bit=1 表示红。行优先，MSB 优先。
	Red []byte
}

// EncodeDualPlane 将三值化结果编码为双平面 raw（黑/白平面 + 红/白平面，MSB 优先）。
// 行内不足 8 像素按整字节右侧补零。与 GxEPD2 一致。
func EncodeDualPlane(d *DitherResult) *Bitmap {
	w, h := d.Width, d.Height
	rowBytes := (w + 7) / 8
	black := make([]byte, rowBytes*h)
	red := make([]byte, rowBytes*h)

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			px := d.Pixels[y*w+x]
			byteIdx := y*rowBytes + x/8
			bit := uint(7 - (x % 8)) // MSB 优先：bit7 = 最左像素
			switch px {
			case PixelBlack:
				black[byteIdx] |= 1 << bit
			case PixelRed:
				red[byteIdx] |= 1 << bit
				// 白：两平面 bit 均为 0
			}
		}
	}
	return &Bitmap{Width: w, Height: h, Black: black, Red: red}
}

// TotalBytes 双平面总字节数。
func (b *Bitmap) TotalBytes() int {
	return len(b.Black) + len(b.Red)
}
