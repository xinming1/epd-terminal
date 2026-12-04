package render

import (
	"image"
	"image/color"
	"testing"
)

// solidImage 生成纯色图。
func solidImage(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// countPixels 统计三值化结果里各颜色数量。
func countPixels(d *DitherResult) (white, black, red int) {
	for _, p := range d.Pixels {
		switch p {
		case PixelWhite:
			white++
		case PixelBlack:
			black++
		case PixelRed:
			red++
		}
	}
	return
}

// meanColor 计算三值化结果的平均 RGB（白=255,255,255 黑=0,0,0 红=255,0,0）。
func meanColor(d *DitherResult) (r, g, b float64) {
	for _, p := range d.Pixels {
		switch p {
		case PixelWhite:
			r, g, b = r+255, g+255, b+255
		case PixelRed:
			r += 255
		}
	}
	n := float64(len(d.Pixels))
	return r / n, g / n, b / n
}

// 误差扩散应保留平均色：肤色大面积抖动后平均色接近原色，
// 红点只用于补足红色分量（占比有限），整体以白为主。
func TestTritoneSkinTonePreservesMean(t *testing.T) {
	src := color.RGBA{220, 170, 140, 255}
	d := Tritone(solidImage(64, 64, src))
	r, g, b := meanColor(d)
	// 色域限制：调色板里只有白同时贡献 G 和 B，所以输出的 G、B 平均值必然相等，
	// 只能保证 R、G 逼近原色。
	for name, diff := range map[string]float64{
		"R": r - float64(src.R), "G": g - float64(src.G),
	} {
		if diff < -12 || diff > 12 {
			t.Errorf("通道 %s 平均色偏差 %.1f，应在 ±12 内（r=%.0f g=%.0f b=%.0f）", name, diff, r, g, b)
		}
	}
	white, _, red := countPixels(d)
	total := len(d.Pixels)
	if red*100 > total*30 {
		t.Errorf("肤色红点占比过高：%d/%d", red, total)
	}
	if white*100 < total*60 {
		t.Errorf("肤色应以白为主：白 %d/%d", white, total)
	}
}

// 纯红保持为红；饱和橙（色域外）由红 + 白逼近，不应混入多余的黑点。
func TestTritoneRedAndOrange(t *testing.T) {
	d := Tritone(solidImage(16, 16, color.RGBA{255, 0, 0, 255}))
	if _, _, red := countPixels(d); red != len(d.Pixels) {
		t.Errorf("纯红应全为红，实际红 %d/%d", red, len(d.Pixels))
	}

	d = Tritone(solidImage(64, 64, color.RGBA{255, 128, 0, 255}))
	_, black, red := countPixels(d)
	total := len(d.Pixels)
	if black*100 > total*2 {
		t.Errorf("橙色不应混入多余黑点：黑 %d/%d", black, total)
	}
	if red*100 < total*40 {
		t.Errorf("橙色应以红为主要成分：红 %d/%d", red, total)
	}
}

// 50% 灰抖动成黑白混合，黑占比在合理区间，且不会出现红。
func TestTritoneMidGrayMixesBlackWhite(t *testing.T) {
	d := Tritone(solidImage(64, 64, color.RGBA{128, 128, 128, 255}))
	white, black, red := countPixels(d)
	if red != 0 {
		t.Errorf("灰色不应出现红色像素：%d", red)
	}
	total := len(d.Pixels)
	if black*100 < total*35 || black*100 > total*65 {
		t.Errorf("灰色黑占比应约 50%%，got 黑 %d 白 %d / %d", black, white, total)
	}
}

// 透明像素应按白底处理，而不是变成黑色。
func TestTritoneTransparentIsWhite(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 16, 16)) // 全透明（0,0,0,0）
	d := Tritone(img)
	white, _, _ := countPixels(d)
	if white != len(d.Pixels) {
		t.Errorf("透明图应全白，白 %d/%d", white, len(d.Pixels))
	}

	// 缩放链路同样：透明区不应变黑
	scaled := ScaleFit(img, 8, 8)
	r, g, b, _ := scaled.At(4, 4).RGBA()
	if r>>8 != 255 || g>>8 != 255 || b>>8 != 255 {
		t.Errorf("透明区缩放后应为白，got %d,%d,%d", r>>8, g>>8, b>>8)
	}
}

// 1 像素棋盘格缩小：高质量重采样应得到中间灰，最近邻会是纯黑/纯白。
func TestScaleFitAntiAlias(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			v := uint8(0)
			if (x+y)%2 == 0 {
				v = 255
			}
			src.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	dst := ScaleFit(src, 16, 16)
	for y := 2; y < 14; y++ {
		for x := 2; x < 14; x++ {
			r, _, _, _ := dst.At(x, y).RGBA()
			if v := r >> 8; v < 90 || v > 165 {
				t.Fatalf("(%d,%d) 亮度 %d，应接近中间灰（抗锯齿）", x, y, v)
			}
		}
	}
}

// cover 模式：长条图缩到方形目标时居中裁切，不拉伸。
func TestScaleFitCoverCrop(t *testing.T) {
	// 100x50：左半红、右半蓝；缩放到 40x40 cover → 取中间 50x50，左红右蓝各半
	src := image.NewRGBA(image.Rect(0, 0, 100, 50))
	for y := 0; y < 50; y++ {
		for x := 0; x < 100; x++ {
			if x < 50 {
				src.SetRGBA(x, y, color.RGBA{255, 0, 0, 255})
			} else {
				src.SetRGBA(x, y, color.RGBA{0, 0, 255, 255})
			}
		}
	}
	dst := ScaleFit(src, 40, 40)
	r1, _, b1, _ := dst.At(5, 20).RGBA()
	r2, _, b2, _ := dst.At(34, 20).RGBA()
	if r1>>8 < 200 || b1>>8 > 50 {
		t.Errorf("左侧应为红，got r=%d b=%d", r1>>8, b1>>8)
	}
	if b2>>8 < 200 || r2>>8 > 50 {
		t.Errorf("右侧应为蓝，got r=%d b=%d", r2>>8, b2>>8)
	}
}

// boundSize：超长边等比降采样；不超则原样返回。
func TestBoundSize(t *testing.T) {
	big := solidImage(1000, 500, color.RGBA{10, 20, 30, 255})
	out := boundSize(big, 200)
	if out.Bounds().Dx() != 200 || out.Bounds().Dy() != 100 {
		t.Errorf("降采样后尺寸 %dx%d, want 200x100", out.Bounds().Dx(), out.Bounds().Dy())
	}
	small := solidImage(100, 50, color.RGBA{1, 2, 3, 255})
	if boundSize(small, 200) != image.Image(small) {
		t.Errorf("未超过上限应原样返回")
	}
}

// coordImage 生成 w×h 图，像素 (x,y) 的颜色编码了坐标（R=x*40, G=y*40, B=200）。
func coordImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x * 40), uint8(y * 40), 200, 255})
		}
	}
	return img
}

// mustHave 断言 dst 在 (dx,dy) 处的像素等于源图 (sx,sy) 处的像素。
func mustHave(t *testing.T, name string, src *image.RGBA, sx, sy int, dst image.Image, dx, dy int) {
	t.Helper()
	want := src.RGBAAt(sx, sy)
	r, g, b, _ := dst.At(dx, dy).RGBA()
	if uint8(r>>8) != want.R || uint8(g>>8) != want.G || uint8(b>>8) != want.B {
		t.Fatalf("%s: 源(%d,%d) 应在目标(%d,%d)，实际颜色 %d,%d,%d，期望 %d,%d,%d",
			name, sx, sy, dx, dy, r>>8, g>>8, b>>8, want.R, want.G, want.B)
	}
}

// Rotate90 / Flip 的像素位置正确（RGBA 快路径）。
func TestRotateFlipPixelMapping(t *testing.T) {
	const w, h = 3, 2
	src := coordImage(w, h)

	rot := Rotate90(src)
	if rot.Bounds().Dx() != h || rot.Bounds().Dy() != w {
		t.Fatalf("Rotate90 尺寸 %v", rot.Bounds())
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			mustHave(t, "rotate90", src, x, y, rot, h-1-y, x)
		}
	}

	fh := Flip(src, true, false)
	fv := Flip(src, false, true)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			mustHave(t, "flipH", src, x, y, fh, w-1-x, y)
			mustHave(t, "flipV", src, x, y, fv, x, h-1-y)
		}
	}
}

// ApplyOrientation 对 EXIF 方向 1..8 的像素映射正确。
func TestApplyOrientationMapping(t *testing.T) {
	const w, h = 3, 2
	src := coordImage(w, h)
	cases := []struct {
		o    int
		dw   int
		dh   int
		move func(x, y int) (int, int)
	}{
		{1, w, h, func(x, y int) (int, int) { return x, y }},
		{2, w, h, func(x, y int) (int, int) { return w - 1 - x, y }},
		{3, w, h, func(x, y int) (int, int) { return w - 1 - x, h - 1 - y }},
		{4, w, h, func(x, y int) (int, int) { return x, h - 1 - y }},
		{5, h, w, func(x, y int) (int, int) { return y, x }},
		{6, h, w, func(x, y int) (int, int) { return h - 1 - y, x }},
		{7, h, w, func(x, y int) (int, int) { return h - 1 - y, w - 1 - x }},
		{8, h, w, func(x, y int) (int, int) { return y, w - 1 - x }},
	}
	for _, c := range cases {
		out := ApplyOrientation(src, c.o)
		if out.Bounds().Dx() != c.dw || out.Bounds().Dy() != c.dh {
			t.Fatalf("方向 %d：尺寸 %dx%d, want %dx%d", c.o, out.Bounds().Dx(), out.Bounds().Dy(), c.dw, c.dh)
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dx, dy := c.move(x, y)
				mustHave(t, "orientation", src, x, y, out, dx, dy)
			}
		}
	}
}

// makeExifJPEG 构造只含 SOI + APP1(Exif Orientation) 的最小 JPEG 头（后接 SOS，足够解析）。
func makeExifJPEG(bigEndian bool, orientation uint16) []byte {
	put16 := func(v uint16) []byte {
		if bigEndian {
			return []byte{byte(v >> 8), byte(v)}
		}
		return []byte{byte(v), byte(v >> 8)}
	}
	put32 := func(v uint32) []byte {
		if bigEndian {
			return []byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
		}
		return []byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)}
	}
	var tiff []byte
	if bigEndian {
		tiff = append(tiff, 'M', 'M')
	} else {
		tiff = append(tiff, 'I', 'I')
	}
	tiff = append(tiff, put16(42)...)
	tiff = append(tiff, put32(8)...) // IFD0 偏移
	tiff = append(tiff, put16(1)...) // 1 个条目
	tiff = append(tiff, put16(0x0112)...)
	tiff = append(tiff, put16(3)...) // SHORT
	tiff = append(tiff, put32(1)...) // count
	tiff = append(tiff, put16(orientation)...)
	tiff = append(tiff, 0, 0)        // value 字段补齐 4 字节
	tiff = append(tiff, put32(0)...) // 下一个 IFD

	seg := append([]byte("Exif\x00\x00"), tiff...)
	segLen := len(seg) + 2
	out := []byte{0xFF, 0xD8, 0xFF, 0xE1, byte(segLen >> 8), byte(segLen)}
	out = append(out, seg...)
	out = append(out, 0xFF, 0xDA, 0x00, 0x02) // SOS（之后不再解析）
	return out
}

func TestExifOrientationParse(t *testing.T) {
	for _, be := range []bool{true, false} {
		for o := uint16(1); o <= 8; o++ {
			if got := ExifOrientation(makeExifJPEG(be, o)); got != int(o) {
				t.Errorf("bigEndian=%v 方向 %d 解析得 %d", be, o, got)
			}
		}
	}
	// 非法取值 → 1
	if got := ExifOrientation(makeExifJPEG(true, 9)); got != 1 {
		t.Errorf("非法方向 9 应回退 1，got %d", got)
	}
	// 非 JPEG、无 Exif、截断 → 1
	if got := ExifOrientation([]byte("\x89PNG\r\n\x1a\n")); got != 1 {
		t.Errorf("PNG 应返回 1，got %d", got)
	}
	if got := ExifOrientation([]byte{0xFF, 0xD8, 0xFF, 0xDA, 0x00, 0x02}); got != 1 {
		t.Errorf("无 Exif 应返回 1，got %d", got)
	}
	trunc := makeExifJPEG(true, 6)
	if got := ExifOrientation(trunc[:20]); got != 1 {
		t.Errorf("截断数据应返回 1，got %d", got)
	}
	if got := ExifOrientation(nil); got != 1 {
		t.Errorf("空数据应返回 1，got %d", got)
	}
}
