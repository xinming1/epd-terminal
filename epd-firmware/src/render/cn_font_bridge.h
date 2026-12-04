// ============================================================
// cn_font_bridge —— U8g2 中文字体 → Adafruit GFX 桥接（T16）
//
// 职责：把 U8g2 格式的中文字库（u8g2_font_wqy16_t_gb2312）桥接到
//       Adafruit GFX（GxEPD2 的底层），实现中文绘制与红色高亮。
//
// 原理：U8g2 的 u8g2_DrawUTF8 / u8g2_DrawGlyph 内部通过 ll_hvline 回调
//       逐像素画线；本模块提供自定义 ll_hvline 回调，把像素线直接画到
//       Adafruit GFX 上，颜色由 u8g2->draw_color 映射到 BLACK/RED。
//
// 设计依据：T12 字库决策（字库编译进固件 .rodata）、UI 稿（红色高亮）。
// ============================================================
#ifndef CN_FONT_BRIDGE_H
#define CN_FONT_BRIDGE_H

#include <Arduino.h>
#include <Adafruit_GFX.h>
#include <GxEPD2_3C.h>
#include <U8g2lib.h>

namespace epd {

// 中文字体桥接器
class CnFontBridge {
 public:
  CnFontBridge();

  // 初始化：绑定 GFX 显示对象，设置中文字体
  void begin(Adafruit_GFX* gfx);

  // 设置当前前景色（0=黑，1=红），影响后续 drawText 的颜色
  void setColor(uint16_t color) { fg_color_ = color; }

  // 在 (x, y) 处绘制一行 UTF-8 文本（y 为基线）。
  // 返回文本像素宽度。
  // 说明：逐字调用 u8g2_DrawGlyph，颜色由 fg_color_ 决定。
  uint16_t drawText(int16_t x, int16_t y, const char* utf8);

  // 把当前字体按 num/den 放大后绘制（y 仍是基线）。16px 字用 5/4 约为 20px。
  // 先收进位图再放大贴上，笔画保持实心。num == den 时等同 drawText。
  uint16_t drawTextScaled(int16_t x, int16_t y, const char* utf8, uint8_t num, uint8_t den);

  // 多字体混排（音标里的 θ）先 beginCapture，逐字 drawText，再 blitCaptureScaled。
  // 原点是位图左上角。失败时返回 false，调用方改走原尺寸。
  bool beginCapture(int16_t origin_x, int16_t origin_y, int16_t w, int16_t h);
  void blitCaptureScaled(int16_t dest_x, int16_t dest_y, int16_t src_w, int16_t src_h,
                         uint8_t num, uint8_t den);

  // 测量 UTF-8 文本的像素宽度（不绘制）
  uint16_t textWidth(const char* utf8);

  // 获取当前字体的单字符高度（像素）
  uint16_t fontHeight() const { return 16; } // wqy16 为 16 点阵

  // 设置字体（默认 wqy16_t_gb2312）
  void setFont(const uint8_t* font);

 private:
  Adafruit_GFX* gfx_;
  u8g2_t u8g2_;
  uint16_t fg_color_;     // 前景色（GxEPD_BLACK 或 GxEPD_RED）
  const uint8_t* font_;   // 当前字体

  // 放大绘制时，ll_hvline 先写入这块位图，而不是直接上屏。
  bool cap_on_;
  int16_t cap_ox_, cap_oy_, cap_w_, cap_h_, cap_stride_;

  // ll_hvline 回调：把 (x,y) 起 len 长的水平/垂直线画到 GFX
  // dir: 0=水平，1=垂直
  static void llHvline(u8g2_t* u8g2, u8g2_uint_t x, u8g2_uint_t y,
                       u8g2_uint_t len, uint8_t dir);
  void captureSpan(int16_t x, int16_t y, int16_t len, uint8_t dir);
};

// 全局中文桥接实例
extern CnFontBridge g_cn_font;

} // namespace epd

#endif // CN_FONT_BRIDGE_H
