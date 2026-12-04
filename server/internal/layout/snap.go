package layout

// SnapResult 吸附结果。
type SnapResult struct {
	// LeftX 图片左缘 X；RightX 图片右缘 X。
	// 供其余模块（单词/备忘）吸附到图片边缘。
	LeftX   int
	RightX  int
	TopY    int
	BottomY int
	// Gap 规整后的吸附间隙（8 的倍数）。
	Gap int
}

// SnapToImage 计算其余模块吸附到图片边缘的边界。
// 图片模块已定矩形（x/y/w/h），gap 规整为 8 的倍数。
// 返回图片占位矩形（含 gap 后的外边界），其余模块据此调整。
func SnapToImage(img Module, gap int) SnapResult {
	g := NormalizeGap(gap)
	return SnapResult{
		LeftX:   img.X,
		RightX:  img.X + img.W,
		TopY:    img.Y,
		BottomY: img.Y + img.H,
		Gap:     g,
	}
}

// ExpandLeft 将左侧模块右边界吸附到图片左缘（横屏：左侧单词扩到图片左缘）。
// word 为左侧模块，imgRight 为图片左缘 X，gap 为间隙。
// 返回扩展后的宽度（右边界 = 图片左缘 - gap）。
func ExpandLeft(wordW int, imgLeftX, gap int) int {
	g := NormalizeGap(gap)
	newRight := imgLeftX - g
	if newRight < 0 {
		newRight = 0
	}
	return newRight
}
