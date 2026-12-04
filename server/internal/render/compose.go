package render

import (
	"image"
)

// 六种预设布局。
const (
	PresetSingle        = "single"
	PresetLeftRight2    = "left-right-2"
	PresetTopBottom2    = "top-bottom-2"
	PresetGrid2x2       = "grid2x2"
	PresetLeftBigRight2 = "left-big-right-2"
	PresetTopBigBottom3 = "top-big-bottom-3"
)

// cell 子图在模块内的目标矩形（像素坐标，相对模块左上角）。
type cell struct {
	x, y, w, h int
}

// presetCells 根据 preset 计算各子图的格子矩形。
// 子图数量由 preset 决定（T01 契约 §5.5.1）。
func presetCells(preset string, W, H int) []cell {
	switch preset {
	case PresetSingle:
		return []cell{{0, 0, W, H}}
	case PresetLeftRight2:
		half := W / 2
		return []cell{{0, 0, half, H}, {half, 0, W - half, H}}
	case PresetTopBottom2:
		half := H / 2
		return []cell{{0, 0, W, half}, {0, half, W, H - half}}
	case PresetGrid2x2:
		halfW, halfH := W/2, H/2
		return []cell{
			{0, 0, halfW, halfH},
			{halfW, 0, W - halfW, halfH},
			{0, halfH, halfW, H - halfH},
			{halfW, halfH, W - halfW, H - halfH},
		}
	case PresetLeftBigRight2:
		// 左大右二：左边大图占 2/3 宽，右边上下两张各占 1/3 宽、1/2 高
		leftW := W * 2 / 3
		rightW := W - leftW
		halfH := H / 2
		return []cell{
			{0, 0, leftW, H},                  // 左大图
			{leftW, 0, rightW, halfH},         // 右上
			{leftW, halfH, rightW, H - halfH}, // 右下
		}
	case PresetTopBigBottom3:
		// 上大下三：上边大图占 2/3 高，下面三张各占 1/3 宽、1/3 高
		topH := H * 2 / 3
		bottomH := H - topH
		thirdW := W / 3
		return []cell{
			{0, 0, W, topH},                     // 上大图
			{0, topH, thirdW, bottomH},          // 下左
			{thirdW, topH, thirdW, bottomH},     // 下中
			{W - thirdW, topH, thirdW, bottomH}, // 下右
		}
	default:
		return []cell{{0, 0, W, H}}
	}
}

// SubImage 描述一个待拼合的子图及其编辑操作。
// 注：scale 已砍掉（2026-12-02 确认），子图恒等比例铺满（cover）格子。
type SubImage struct {
	Img    image.Image
	Rotate int // 0/90/180/270
	FlipH  bool
	FlipV  bool
}

// ComposeInput 拼合输入。
type ComposeInput struct {
	Preset  string
	Width   int // 目标模块宽
	Height  int // 目标模块高
	SubImgs []SubImage
}

// Compose 按预设布局把多个子图拼合为一张三值化位图。
// 返回双平面 raw（黑/白 + 红/白，MSB 优先）。
func Compose(in ComposeInput) *Bitmap {
	cells := presetCells(in.Preset, in.Width, in.Height)

	// 构建整体三值化画布（逐像素，先全白）
	full := &DitherResult{
		Width:  in.Width,
		Height: in.Height,
		Pixels: make([]uint8, in.Width*in.Height), // 默认 PixelWhite=0
	}

	n := len(cells)
	for i := 0; i < n && i < len(in.SubImgs); i++ {
		sub := in.SubImgs[i]
		c := cells[i]
		if c.w <= 0 || c.h <= 0 {
			continue
		}

		// 1) 先把过大的原图降采样（保留 2 倍余量保证最终缩放质量），再旋转 + 翻转，
		//    避免对上千万像素的原图整张旋转/翻转。
		maxSide := 2 * c.w
		if c.h > c.w {
			maxSide = 2 * c.h
		}
		img := boundSize(sub.Img, maxSide)
		img = Rotate(img, sub.Rotate)
		img = Flip(img, sub.FlipH, sub.FlipV)

		// 2) 等比例缩放（cover 到格子）
		scaled := ScaleFit(img, c.w, c.h)

		// 3) 三值化
		d := Tritone(scaled)

		// 4) 写入整体画布对应区域
		for y := 0; y < d.Height; y++ {
			for x := 0; x < d.Width; x++ {
				tx := c.x + x
				ty := c.y + y
				if tx >= in.Width || ty >= in.Height {
					continue
				}
				full.Pixels[ty*in.Width+tx] = d.Pixels[y*d.Width+x]
			}
		}
	}

	return EncodeDualPlane(full)
}
