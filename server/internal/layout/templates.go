package layout

// 横屏模板：800×480。每日单词布局为左栏月历 + 右栏词卡 + 底栏。
const (
	landscapeW        = 800
	landscapeH        = 480
	calendarW         = 340 // 横屏左栏月历宽
	footerH           = 64  // 底栏固定高度
	portraitCalendarH = 348 // 竖屏月历高
)

// 竖屏模板：480×800。
const (
	portraitW = 480
	portraitH = 800
)

// LandscapeScreen 横屏屏幕信息。
func LandscapeScreen() Screen {
	return Screen{Width: landscapeW, Height: landscapeH, Colors: 3, Orientation: OrientationLandscape}
}

// PortraitScreen 竖屏屏幕信息。
func PortraitScreen() Screen {
	return Screen{Width: portraitW, Height: portraitH, Colors: 3, Orientation: OrientationPortrait}
}

// timeModule 月历栏。刷新模式仍标 partial：固件只局刷时钟数字，不刷整块月历。
// 宽 340 不是 8 的倍数，AlignModule 对高月历跳过对齐，避免扩成 344 压住词卡。
func timeModule(x, y, w, h int) Module {
	return Module{
		ID:      "time",
		Type:    "time",
		X:       x,
		Y:       y,
		W:       w,
		H:       h,
		Visible: true,
		Refresh: Refresh{Mode: "partial", IntervalSec: 60, Trigger: "schedule"},
	}
}

// wordModule 单词模块（今日词 + 复习词）。
func wordModule(id string, x, y, w, h int) Module {
	return Module{
		ID:      id,
		Type:    "word",
		X:       x,
		Y:       y,
		W:       w,
		H:       h,
		Visible: true,
		Refresh: Refresh{Mode: "full", IntervalSec: 0, Trigger: "schedule"},
	}
}

// memoModule 底栏模块。空句子时固件仍保留这块矩形，只是左侧留白。
func memoModule(id string, x, y, w, h int) Module {
	return Module{
		ID:              id,
		Type:            "memo",
		X:               x,
		Y:               y,
		W:               w,
		H:               h,
		Visible:         true,
		AutoHideIfEmpty: true,
		Refresh:         Refresh{Mode: "partial", IntervalSec: 0, Trigger: "event"},
	}
}

// ContentFlags 保留给旧调用方。图片模块由后台手工添加，不再由这里生成。
type ContentFlags struct {
	HasMemo  bool // 备忘是否有内容
	HasImage bool // 图片是否有内容
}

// ApplyAdaptive 返回每日单词固定三块：月历、词卡、底栏。
// flags 保留是为了不改调用方；图片不再进入默认布局，海报由后台手工添加 image 模块。
func ApplyAdaptive(screen Screen, flags ContentFlags) []Module {
	_ = flags
	return DailyModules(screen)
}

// DailyModules 每日单词布局。底栏始终占 64px，空内容也留白，避免词卡上下跳动。
func DailyModules(screen Screen) []Module {
	if screen.Orientation == OrientationPortrait {
		wordH := screen.Height - portraitCalendarH - footerH
		return []Module{
			timeModule(0, 0, screen.Width, portraitCalendarH),
			wordModule("word", 0, portraitCalendarH, screen.Width, wordH),
			memoModule("memo", 0, screen.Height-footerH, screen.Width, footerH),
		}
	}
	bodyH := screen.Height - footerH
	return []Module{
		timeModule(0, 0, calendarW, bodyH),
		wordModule("word", calendarW, 0, screen.Width-calendarW, bodyH),
		memoModule("memo", 0, screen.Height-footerH, screen.Width, footerH),
	}
}

// IsLegacyDailyLayout 判断已存布局是否仍是旧的「顶栏 + 左半屏单词」默认值。
// 用户改过的坐标（单词不贴左，或宽超过 408）返回 false，不做覆盖。
func IsLegacyDailyLayout(mods []Module, screen Screen) bool {
	if len(mods) == 0 || len(mods) > 4 {
		return false
	}
	var timeMod, wordMod *Module
	for i := range mods {
		switch mods[i].Type {
		case "time":
			if timeMod != nil {
				return false
			}
			timeMod = &mods[i]
		case "word":
			if wordMod != nil {
				return false
			}
			wordMod = &mods[i]
		case "memo", "image":
		default:
			return false
		}
	}
	if timeMod == nil || wordMod == nil {
		return false
	}
	if timeMod.X != 0 || timeMod.H > 48 || timeMod.W != screen.Width {
		return false
	}
	if wordMod.X != 0 || wordMod.W > 408 {
		return false
	}
	return true
}

// SameDailyModules 判断模块矩形是否已经是每日单词三块默认值。
func SameDailyModules(mods []Module, screen Screen) bool {
	want := DailyModules(screen)
	if len(mods) != len(want) {
		return false
	}
	for _, w := range want {
		found := false
		for _, m := range mods {
			if m.Type == w.Type && m.X == w.X && m.Y == w.Y && m.W == w.W && m.H == w.H {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// MigrateLegacyDaily 把旧默认布局换成 DailyModules。不符合旧默认时原样返回。
func MigrateLegacyDaily(mods []Module, screen Screen) ([]Module, bool) {
	if !IsLegacyDailyLayout(mods, screen) {
		return mods, false
	}
	return DailyModules(screen), true
}

// LandscapeDefault 横屏默认模板（左月历 + 右词卡 + 底栏）。
func LandscapeDefault() []Module {
	return ApplyAdaptive(LandscapeScreen(), ContentFlags{HasImage: true, HasMemo: true})
}

// PortraitDefault 竖屏默认模板。
func PortraitDefault() []Module {
	return ApplyAdaptive(PortraitScreen(), ContentFlags{HasImage: true, HasMemo: true})
}
