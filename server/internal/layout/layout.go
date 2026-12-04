// Package layout 实现布局数据结构、8 字节对齐、自动吸附与内容驱动自适应。
package layout

// Orientation 屏幕方向。
type Orientation string

const (
	OrientationLandscape Orientation = "landscape" // 800×480
	OrientationPortrait  Orientation = "portrait"  // 480×800
)

// Screen 屏幕信息（对应契约 screen 字段）。
type Screen struct {
	Width       int         `json:"width"`
	Height      int         `json:"height"`
	Colors      int         `json:"colors"`
	Orientation Orientation `json:"orientation"`
}

// Refresh 模块刷新方式（对应契约 refresh 对象）。
type Refresh struct {
	Mode        string `json:"mode"` // full | partial | none
	IntervalSec int    `json:"interval_sec"`
	Trigger     string `json:"trigger"` // schedule | event | none
}

// Snap 自动吸附配置（对应契约 snap 对象）。
type Snap struct {
	Enabled bool `json:"enabled"`
	Gap     int  `json:"gap"` // 强制 8 的倍数
}

// ImageItem 图片子图（对应契约 items[] 元素）。
// 注：scale 字段已砍掉（2026-12-02 确认），图片只支持 rotate/flip + 自动铺满格子。
type ImageItem struct {
	Img    string `json:"img"`
	Rotate int    `json:"rotate"`
	FlipH  bool   `json:"flip_h"`
	FlipV  bool   `json:"flip_v"`
}

// Module 布局模块（对应契约 Module）。
type Module struct {
	ID              string      `json:"id"`
	Type            string      `json:"type"` // time | word | memo | image
	X               int         `json:"x"`
	Y               int         `json:"y"`
	W               int         `json:"w"`
	H               int         `json:"h"`
	Visible         bool        `json:"visible"`
	Refresh         Refresh     `json:"refresh"`
	AutoHideIfEmpty bool        `json:"auto_hide_if_empty,omitempty"`
	Preset          string      `json:"preset,omitempty"`
	Snap            *Snap       `json:"snap,omitempty"`
	Items           []ImageItem `json:"items,omitempty"`
	Data            interface{} `json:"data,omitempty"`
}

// Layout 完整布局（对应契约顶层布局对象）。
type Layout struct {
	LayoutID string   `json:"layout_id"`
	Screen   Screen   `json:"screen"`
	Modules  []Module `json:"modules"`
}

// alignBytes 8 字节对齐常量。
const alignBytes = 8

// AlignTo8 将 x 向下取整到 8 的倍数、w 向上取整到 8 的倍数（向右扩，不裁切）。
// 仅对 partial 模块调用（SDS §8.1）。
func AlignTo8(x, w int) (int, int) {
	xAligned := (x / alignBytes) * alignBytes
	right := x + w
	// 向上取整右边界
	rightAligned := ((right + alignBytes - 1) / alignBytes) * alignBytes
	wAligned := rightAligned - xAligned
	return xAligned, wAligned
}

// AlignModule 对 partial 模块做 8 字节对齐（原地返回新坐标）。
// full/none 模块不受限，原样返回。
// 高月历（h≥200）的局刷区域只是时钟数字，由固件按 8 对齐，这里不能把 340 扩成 344。
func AlignModule(m Module) Module {
	if m.Refresh.Mode != "partial" {
		return m
	}
	if m.Type == "time" && m.H >= 200 {
		return m
	}
	m.X, m.W = AlignTo8(m.X, m.W)
	return m
}

// AlignModules 对布局中所有 partial 模块做对齐。
func AlignModules(modules []Module) []Module {
	out := make([]Module, len(modules))
	for i, m := range modules {
		out[i] = AlignModule(m)
	}
	return out
}

// NormalizeGap 将吸附间隙规整为 8 的倍数（SDS：gap 强制 8 的倍数）。
func NormalizeGap(gap int) int {
	if gap <= 0 {
		return 8
	}
	// 向上取整到 8 的倍数，最小 8
	return ((gap + alignBytes - 1) / alignBytes) * alignBytes
}
