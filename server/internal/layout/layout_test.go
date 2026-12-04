package layout

import (
	"encoding/json"
	"testing"
)

// TestAlignTo8 验证对齐算法（DoD 1）：任意 x/w 输入，输出 x、w 是 8 的倍数且不裁切内容。
func TestAlignTo8(t *testing.T) {
	cases := []struct {
		x, w       int
		wantX      int
		wantCovers bool // 对齐后 [x, x+w] 覆盖原 [x, x+w]
	}{
		{0, 46, 0, true},
		{3, 100, 0, true},   // x 向下取整 0
		{5, 10, 0, true},    // x=0, 原右缘 15 → 对齐右缘 16, w=16
		{100, 50, 96, true}, // x 96, 原右缘 150 → 152, w=56
		{400, 400, 400, true},
		{1, 1, 0, true}, // x=0, 右缘 2 → 8, w=8
	}

	for _, c := range cases {
		x, w := AlignTo8(c.x, c.w)
		if x%8 != 0 {
			t.Errorf("AlignTo8(%d,%d): x=%d 不是 8 的倍数", c.x, c.w, x)
		}
		if w%8 != 0 {
			t.Errorf("AlignTo8(%d,%d): w=%d 不是 8 的倍数", c.x, c.w, w)
		}
		// 不裁切内容：对齐后右边界 >= 原右边界，左边界 <= 原左边界
		if x > c.x {
			t.Errorf("AlignTo8(%d,%d): x=%d 向左缩（裁切左侧）", c.x, c.w, x)
		}
		if x+w < c.x+c.w {
			t.Errorf("AlignTo8(%d,%d): 右边界 %d < 原右边界 %d（裁切右侧）", c.x, c.w, x+w, c.x+c.w)
		}
	}
}

// TestAlignOnlyPartial 验证只有 partial 模块对齐（DoD 风险项）。
func TestAlignOnlyPartial(t *testing.T) {
	full := Module{Refresh: Refresh{Mode: "full"}, X: 3, W: 100}
	partial := Module{Refresh: Refresh{Mode: "partial"}, X: 3, W: 100}

	if got := AlignModule(full); got.X != 3 || got.W != 100 {
		t.Errorf("full 模块不应被对齐，实际 x=%d w=%d", got.X, got.W)
	}
	got := AlignModule(partial)
	if got.X%8 != 0 || got.W%8 != 0 {
		t.Errorf("partial 模块应对齐，实际 x=%d w=%d", got.X, got.W)
	}
}

// TestSnapExpandLeft 验证吸附（DoD 2）：图片右缘 x=500 时，左侧单词 w 扩展到 500-gap。
func TestSnapExpandLeft(t *testing.T) {
	// 图片左缘 = 500，gap = 8 → 单词右边界 = 492
	img := Module{X: 500, W: 300} // 图片右缘 800
	res := SnapToImage(img, 8)
	if res.LeftX != 500 {
		t.Errorf("图片左缘 = %d, want 500", res.LeftX)
	}
	newW := ExpandLeft(400, res.LeftX, res.Gap)
	// 单词原 w=400，右边界应扩展到 500-8=492
	if newW != 492 {
		t.Errorf("单词扩展后右边界 = %d, want 492（图片左缘 500 - gap 8）", newW)
	}
}

// TestNormalizeGap 验证 gap 规整为 8 的倍数。
func TestNormalizeGap(t *testing.T) {
	if NormalizeGap(8) != 8 {
		t.Errorf("NormalizeGap(8) = %d, want 8", NormalizeGap(8))
	}
	if NormalizeGap(9) != 16 {
		t.Errorf("NormalizeGap(9) = %d, want 16（向上取整）", NormalizeGap(9))
	}
	if NormalizeGap(0) != 8 {
		t.Errorf("NormalizeGap(0) = %d, want 8（最小 8）", NormalizeGap(0))
	}
}

// TestDailyLayout 验证每日单词三块矩形，且默认不含图片。
func TestDailyLayout(t *testing.T) {
	mods := ApplyAdaptive(LandscapeScreen(), ContentFlags{HasImage: true, HasMemo: false})
	if hasType(mods, "image") {
		t.Errorf("默认布局不应含 image")
	}
	timeMod := findType(mods, "time")
	word := findType(mods, "word")
	memo := findType(mods, "memo")
	if timeMod == nil || word == nil || memo == nil {
		t.Fatalf("默认布局应含 time/word/memo")
	}
	if timeMod.X != 0 || timeMod.Y != 0 || timeMod.W != 340 || timeMod.H != 416 {
		t.Errorf("月历 = %d,%d %dx%d, want 0,0 340x416", timeMod.X, timeMod.Y, timeMod.W, timeMod.H)
	}
	if word.X != 340 || word.W != 460 || word.H != 416 {
		t.Errorf("单词 = %d,%d %dx%d, want 340,0 460x416", word.X, word.Y, word.W, word.H)
	}
	if memo.Y != 416 || memo.H != 64 || memo.W != 800 {
		t.Errorf("底栏 = %d,%d %dx%d, want 0,416 800x64", memo.X, memo.Y, memo.W, memo.H)
	}
}

// TestMigrateLegacyDaily 只改写旧默认坐标，用户改过的单词矩形保持不动。
func TestMigrateLegacyDaily(t *testing.T) {
	screen := LandscapeScreen()
	legacy := []Module{
		{ID: "time", Type: "time", X: 0, Y: 0, W: 800, H: 46},
		{ID: "word", Type: "word", X: 0, Y: 48, W: 400, H: 432},
		{ID: "memo", Type: "memo", X: 400, Y: 264, W: 400, H: 216},
		{ID: "image", Type: "image", X: 400, Y: 48, W: 400, H: 200},
	}
	next, ok := MigrateLegacyDaily(legacy, screen)
	if !ok || hasType(next, "image") {
		t.Fatalf("旧默认应迁移并去掉 image, ok=%v", ok)
	}
	if findType(next, "word").W != 460 {
		t.Errorf("迁移后单词宽 = %d, want 460", findType(next, "word").W)
	}
	custom := []Module{
		{ID: "time", Type: "time", X: 0, Y: 0, W: 800, H: 46},
		{ID: "word", Type: "word", X: 100, Y: 48, W: 200, H: 200},
	}
	kept, migrated := MigrateLegacyDaily(custom, screen)
	if migrated || kept[1].X != 100 || kept[1].W != 200 {
		t.Errorf("用户改过的坐标不应覆盖")
	}
}

// TestOrientationSeparation 验证横竖屏模板互不混用坐标（DoD 4）。
func TestOrientationSeparation(t *testing.T) {
	land := LandscapeDefault()
	port := PortraitDefault()

	ls := LandscapeScreen()
	ps := PortraitScreen()

	// 横屏模块坐标应在 800×480 内
	for _, m := range land {
		if m.X+m.W > ls.Width || m.Y+m.H > ls.Height {
			t.Errorf("横屏模块 %s 超出边界 (%d,%d,%d,%d)", m.ID, m.X, m.Y, m.W, m.H)
		}
	}
	// 竖屏模块坐标应在 480×800 内
	for _, m := range port {
		if m.X+m.W > ps.Width || m.Y+m.H > ps.Height {
			t.Errorf("竖屏模块 %s 超出边界 (%d,%d,%d,%d)", m.ID, m.X, m.Y, m.W, m.H)
		}
	}
	// 竖屏仍是单块单词，月历在上、底栏在下。
	portWords := findAllType(port, "word")
	if len(portWords) != 1 {
		t.Errorf("竖屏应单块单词，实际 %d 个", len(portWords))
	}
	if portWords[0].Y != 348 || portWords[0].H != 388 {
		t.Errorf("竖屏单词 = y%d h%d, want y348 h388", portWords[0].Y, portWords[0].H)
	}
}

// TestOutputSchemaCompatible 验证输出 JSON 含契约必需字段（DoD 5）。
func TestOutputSchemaCompatible(t *testing.T) {
	mods := LandscapeDefault()
	for _, m := range mods {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("序列化失败: %v", err)
		}
		var obj map[string]interface{}
		if err := json.Unmarshal(b, &obj); err != nil {
			t.Fatalf("反序列化失败: %v", err)
		}
		// 契约 Module required: id,type,x,y,w,h,visible,refresh
		for _, req := range []string{"id", "type", "x", "y", "w", "h", "visible", "refresh"} {
			if _, ok := obj[req]; !ok {
				t.Errorf("模块 %s 缺少契约必需字段 %q", m.ID, req)
			}
		}
		// type 必须在四类内
		switch m.Type {
		case "time", "word", "memo", "image":
		default:
			t.Errorf("模块类型 %q 非法", m.Type)
		}
	}
}

// 辅助函数

func hasType(mods []Module, typ string) bool {
	return findType(mods, typ) != nil
}

func findType(mods []Module, typ string) *Module {
	for i := range mods {
		if mods[i].Type == typ {
			return &mods[i]
		}
	}
	return nil
}

func findAllType(mods []Module, typ string) []Module {
	var out []Module
	for _, m := range mods {
		if m.Type == typ {
			out = append(out, m)
		}
	}
	return out
}
