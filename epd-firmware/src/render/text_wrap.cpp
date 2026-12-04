// ============================================================
// text_wrap 实现（平台无关纯 C++）
//
// 算法：按软断点贪心折行。
//   - 记录软断点（空格/标点/CJK 字后），超宽时回退到最近软断点换行；
//   - 无软断点（极端：单个超长词）时，防御性处理——不丢弃内容。
//
// 职责边界（重要）：
//   本引擎只负责「多词文本按单词边界折行」（如例句、释义）。
//   「单词字段」（主词/复习词）是独立整体，若超宽应缩小字号，
//   该逻辑在 modules 层实现（fitToWidth），不经过本引擎。
// ============================================================
#include "text_wrap.h"

namespace epd {

size_t wrapText(const WrapChar* chars, size_t char_count,
                const WrapConfig& cfg, WrapLine* lines, size_t lines_cap) {
  if (char_count == 0 || lines == nullptr || lines_cap == 0) return 0;

  size_t line_count = 0;
  size_t i = 0;              // 当前扫描到的字符下标
  size_t line_start = 0;     // 当前行起始下标

  while (i < char_count && line_count < cfg.max_lines) {
    // 从 line_start 开始，贪心填满一行
    uint16_t width = 0;
    size_t last_break = 0;       // 本行最后一个软断点后的下标（0=无）
    uint16_t width_at_break = 0; // 断点处的宽度
    size_t j = line_start;       // 本行扫描游标

    while (j < char_count) {
      const WrapChar& c = chars[j];
      if (width + c.width > cfg.max_width) {
        break; // 超宽
      }
      width += c.width;
      if (c.break_after) {
        last_break = j + 1;
        width_at_break = width;
      }
      ++j;
    }

    if (j >= char_count) {
      // 所有字符都放进了这一行
      lines[line_count].start = line_start;
      lines[line_count].end = char_count;
      lines[line_count].width = width;
      lines[line_count].overflow = false;
      ++line_count;
      i = char_count;
      break;
    }

    if (last_break > line_start) {
      // 有软断点：断点换行
      lines[line_count].start = line_start;
      lines[line_count].end = last_break;
      lines[line_count].width = width_at_break;
      lines[line_count].overflow = false;
      ++line_count;
      i = last_break;
      line_start = last_break;
    } else {
      // 无软断点：line_start..j 是一个超长词（内部无断点）。
      // 防御性处理：若本行已放下部分字符（j > line_start），
      // 说明超长词前半段已在本行，后半段续行（极端情况，正常由 modules 层避免）；
      // 若本行为空（j == line_start），单字符即超宽，至少放一个字符。
      if (j == line_start) {
        lines[line_count].start = line_start;
        lines[line_count].end = line_start + 1;
        lines[line_count].width = chars[line_start].width;
        lines[line_count].overflow = true;
        ++line_count;
        i = line_start + 1;
        line_start = i;
      } else {
        lines[line_count].start = line_start;
        lines[line_count].end = j;
        lines[line_count].width = width;
        lines[line_count].overflow = false;
        ++line_count;
        i = j;
        line_start = j;
      }
    }
  }

  return line_count;
}

} // namespace epd
