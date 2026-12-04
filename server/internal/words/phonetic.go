package words

import "strings"

// NormalizePhonetic 把四级词库里的音标收成现有 U8g2 Unifont 能画的形式。
//
// 扩展字库 u8g2_font_unifont_t_extended 含 ə、ʃ 等音标字母，但没有重音
// ˈˌ 和长音 ː；希腊文切片才有 θ。这里把缺的三个符号换成 ASCII，并把
// Kingsoft 字体残留的积分号、私用区字符改回正确字母。θ 保留，由固件
// 切到希腊文字库绘制。
func NormalizePhonetic(s string) string {
	if s == "" {
		return ""
	}
	return strings.NewReplacer(
		"\u222B", "\u0283", // ∫（误写的 ʃ）→ ʃ
		"\uF067", "g", // playground 私用区残留
		"\uF063", "k", // synthetic 私用区残留
		"\u02C8", "'", // ˈ 主重音
		"\u02CC", ",", // ˌ 次重音
		"\u02D0", ":", // ː 长音
	).Replace(s)
}
