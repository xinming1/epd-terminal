// ============================================================
// text_wrap —— 文字折行引擎（T16）
//
// 职责：中英混排按「单词边界」折行 + 超长词「强制断词」（break-word），
//       返回若干行，供模块绘制层逐行渲染。
//
// 设计依据：UI 稿第三部分（单词模块版式）、SDS §9.2（超长英文词强制断词）。
//
// 折行语义（按单词边界折行，超长词不劈开）：
//   - 英文按空格/标点分词，行尾放不下整个词则整词移到下一行；
//   - 单个词本身超过整行宽度时，**不劈开**，而是整体作为独立一行
//     （该行标记 overflow，由上层渲染层缩小字号适配，见下方说明）；
//   - 中文字符（CJK）每个字符视为独立可断点（中文无需空格分词）；
//   - 中英之间可断。
//
// 重要（产品决策，2026-12-02 用户确认）：
//   超长单词不允许「劈成两半」展示（perseveran/ce 不可接受）。
//   正确行为：单个单词超宽 → 缩小字号整体展示；句子行尾单词放不下 → 整体换行。
//   因此本引擎对超长词「不劈开」，只标记 overflow，缩小字号由 modules 层负责。
//
// 输入模型：本引擎接收「字符流」，每个字符携带：
//   - width：像素宽度
//   - break_after：该字符之后是否可断行（软断点）
//
// 上层（modules）负责把 UTF-8 文本切成字符流并填充上述字段；
// 本引擎纯做「按单词边界贪心折行」，平台无关可单测。
// ============================================================
#ifndef TEXT_WRAP_H
#define TEXT_WRAP_H

#include <stdint.h>
#include <stddef.h>

namespace epd {

// 单个字符的度量信息
struct WrapChar {
  uint16_t width;        // 像素宽度
  bool break_after;      // 该字符之后是「软断点」（空格/标点/CJK 字/中英交界）
};

// 折行结果：一行对应的字符区间 [start, end)（end 独占）
struct WrapLine {
  size_t start;
  size_t end;
  uint16_t width;        // 该行像素宽度
  bool overflow;         // 该行是否因超长词而溢出（宽度 > max_width，需上层缩小）
};

// 折行配置
struct WrapConfig {
  uint16_t max_width;    // 行最大宽度（像素）
  size_t max_lines;      // 最大行数
  WrapConfig() : max_width(200), max_lines(16) {}
};

// 折行：把字符流 chars[0..char_count) 折成多行。
// 返回实际行数（写入 lines[0..lines_cap)）。
// 约定：若某行超出 max_lines 被截断，剩余字符丢弃（上层可据此加省略号）。
size_t wrapText(const WrapChar* chars, size_t char_count,
                const WrapConfig& cfg, WrapLine* lines, size_t lines_cap);

} // namespace epd

#endif // TEXT_WRAP_H
