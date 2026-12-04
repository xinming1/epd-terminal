// ============================================================
// cn_font_bridge 实现
// ============================================================
#include "cn_font_bridge.h"
// 中文字库 u8g2_font_wqy16_t_gb2312 由 U8g2 库自带（clib/u8g2_fonts.c），
// 声明在 clib/u8g2.h（经 U8g2lib.h 引入），无需单独下载。

namespace epd {

// 全局当前桥接实例指针（供 ll_hvline 静态回调取 this）
// 说明：不用 u8g2 的 user_ptr 机制（U8X8_WITH_USER_PTR 宏在部分 include
//       顺序下未生效），改用进程内单一实例的静态指针。
static CnFontBridge* g_active_bridge = nullptr;

// 一行放大文本的暂存位图。宽 800、高 32 时正好 3200 字节。
static uint8_t s_cap_buf[3200];

// ll_hvline 回调：把像素线画到 Adafruit GFX。
// 颜色：u8g2->draw_color == 1 表示前景（画 fg_color_），
//        0 表示背景/透明（透明模式不画，避免覆盖底图）。
// 本桥接强制透明背景（font_decode.is_transparent = 1），
// 因此这里只画前景像素（draw_color == 1 时）。
void CnFontBridge::captureSpan(int16_t x, int16_t y, int16_t len, uint8_t dir) {
  if (!cap_on_ || cap_stride_ <= 0 || len <= 0) return;
  if (len > 800) len = 800;
  if (dir == 0) {
    const int16_t sy = y - cap_oy_;
    if (sy < 0 || sy >= cap_h_) return;
    uint8_t* row = s_cap_buf + sy * cap_stride_;
    for (int16_t i = 0; i < len; ++i) {
      const int16_t sx = x - cap_ox_ + i;
      if (sx < 0 || sx >= cap_w_) continue;
      row[sx >> 3] |= (uint8_t)(0x80 >> (sx & 7));
    }
  } else {
    for (int16_t i = 0; i < len; ++i) {
      const int16_t sy = y - cap_oy_ + i;
      const int16_t sx = x - cap_ox_;
      if (sy < 0 || sy >= cap_h_ || sx < 0 || sx >= cap_w_) continue;
      s_cap_buf[sy * cap_stride_ + (sx >> 3)] |= (uint8_t)(0x80 >> (sx & 7));
    }
  }
}

void CnFontBridge::llHvline(u8g2_t* u8g2, u8g2_uint_t x, u8g2_uint_t y,
                            u8g2_uint_t len, uint8_t dir) {
  CnFontBridge* self = g_active_bridge;
  if (self == nullptr) return;
  if (u8g2->draw_color == 0) return; // 背景像素：透明，不画
  if (self->cap_on_) {
    self->captureSpan((int16_t)x, (int16_t)y, (int16_t)len, dir);
    return;
  }
  if (self->gfx_ == nullptr) return;

  if (dir == 0) {
    // 水平线
    self->gfx_->drawFastHLine((int16_t)x, (int16_t)y, (int16_t)len, self->fg_color_);
  } else {
    // 垂直线
    self->gfx_->drawFastVLine((int16_t)x, (int16_t)y, (int16_t)len, self->fg_color_);
  }
}

CnFontBridge::CnFontBridge()
    : gfx_(nullptr),
      fg_color_(GxEPD_BLACK),
      font_(u8g2_font_wqy16_t_gb2312),
      cap_on_(false),
      cap_ox_(0),
      cap_oy_(0),
      cap_w_(0),
      cap_h_(0),
      cap_stride_(0) {
  memset(&u8g2_, 0, sizeof(u8g2_));
}

void CnFontBridge::begin(Adafruit_GFX* gfx) {
  gfx_ = gfx;

  // 1) 设置 u8x8 的 display_info（800×480），供 update_dimension 读取。
  //    必须在 u8g2_SetupBuffer 之前设置，否则 update_dimension 读野指针。
  u8x8_t* u8x8 = u8g2_GetU8x8(&u8g2_);
  static u8x8_display_info_t info;
  memset(&info, 0, sizeof(info));
  info.tile_width = 100;     // 800/8
  info.tile_height = 60;     // 480/8
  info.pixel_width = 800;
  info.pixel_height = 480;
  info.default_x_offset = 0;
  u8x8->display_info = &info;

  // 2) 用 u8g2_SetupBuffer 走标准初始化流程：
  //    设置 cb、ll_hvline、font_decode、tile buffer 等全部必要字段，
  //    并调用 cb->update_dimension / update_page_win 正确推导 width/height/user_x0..y1。
  //
  //    说明：本桥接的 ll_hvline 回调直接画到 Adafruit GFX，不经过 u8g2 的
  //    tile buffer（u8g2_cb_r0.draw_l90 = u8g2_draw_l90_r0 直接调用 ll_hvline），
  //    因此 tile buffer 不会被实际读写，只需一个占位指针。
  //
  //    关键：tile_buf_height 必须等于整屏的 tile 行数（480/8=60）！
  //    u8g2 会按「当前页窗口」(buf_y0..buf_y1 = tile_buf_height*8 行) 裁剪所有
  //    ll_hvline 调用；若设为 1，则只有屏幕最上面 8 行 (y<8) 的像素会被画出，
  //    其余中文（日期/农历/天气/释义/备忘）全部被裁掉，只剩几个像素点。
  static uint8_t dummy_buf[8]; // 占位 tile buffer（不会被实际写入）

  u8g2_SetupBuffer(&u8g2_, dummy_buf, 60, llHvline, U8G2_R0);

  // 3) 透明背景（不覆盖底图），关闭自动清页
  u8g2_.font_decode.is_transparent = 1;
  u8g2_.bitmap_transparency = 0;
  u8g2_.is_auto_page_clear = 0;

  // 4) 关键：通过 u8g2_SetFont 读取字体头信息（glyph 高度/宽度/编码等），
  //    否则 font_info 全 0，绘制循环会立即退出（一个字都不画）。
  u8g2_SetFont(&u8g2_, font_);
  u8g2_SetFontPosBaseline(&u8g2_);

  // 5) 设置全局实例指针（供 llHvline 静态回调取 this）
  g_active_bridge = this;
}

void CnFontBridge::setFont(const uint8_t* font) {
  font_ = font;
  if (gfx_ != nullptr) {
    u8g2_SetFont(&u8g2_, font_); // 重新读取字体头信息
  }
}

uint16_t CnFontBridge::textWidth(const char* utf8) {
  if (gfx_ == nullptr || utf8 == nullptr) return 0;
  u8g2_uint_t w = u8g2_GetUTF8Width(&u8g2_, utf8);
  return (uint16_t)w;
}

uint16_t CnFontBridge::drawText(int16_t x, int16_t y, const char* utf8) {
  if (gfx_ == nullptr || utf8 == nullptr) return 0;
  u8g2_.draw_color = 1;
  // 用 u8g2_DrawUTF8 绘制（内部逐字 u8g2_DrawGlyph，走 ll_hvline 回调）
  u8g2_uint_t w = u8g2_DrawUTF8(&u8g2_, (u8g2_uint_t)x, (u8g2_uint_t)y, utf8);
  return (uint16_t)w;
}

bool CnFontBridge::beginCapture(int16_t origin_x, int16_t origin_y, int16_t w, int16_t h) {
  cap_on_ = false;
  if (w <= 0 || h <= 0 || w > 800 || h > 32) return false;
  const int16_t stride = (w + 7) >> 3;
  if ((int32_t)stride * h > (int32_t)sizeof(s_cap_buf)) return false;
  memset(s_cap_buf, 0, (size_t)stride * (size_t)h);
  cap_ox_ = origin_x;
  cap_oy_ = origin_y;
  cap_w_ = w;
  cap_h_ = h;
  cap_stride_ = stride;
  cap_on_ = true;
  return true;
}

void CnFontBridge::blitCaptureScaled(int16_t dest_x, int16_t dest_y, int16_t src_w,
                                    int16_t src_h, uint8_t num, uint8_t den) {
  cap_on_ = false;
  if (gfx_ == nullptr || num == 0 || den == 0 || cap_stride_ <= 0) return;
  if (src_w > cap_w_) src_w = cap_w_;
  if (src_h > cap_h_) src_h = cap_h_;
  if (src_w <= 0 || src_h <= 0) return;
  const int16_t dest_w = (int16_t)((int32_t)src_w * num / den);
  const int16_t dest_h = (int16_t)((int32_t)src_h * num / den);
  for (int16_t dy = 0; dy < dest_h; ++dy) {
    int16_t sy = (int16_t)((int32_t)dy * den / num);
    if (sy >= src_h) sy = src_h - 1;
    const uint8_t* row = s_cap_buf + sy * cap_stride_;
    for (int16_t dx = 0; dx < dest_w; ++dx) {
      int16_t sx = (int16_t)((int32_t)dx * den / num);
      if (sx < 0 || sx >= src_w) continue;
      if (row[sx >> 3] & (uint8_t)(0x80 >> (sx & 7))) {
        gfx_->drawPixel(dest_x + dx, dest_y + dy, fg_color_);
      }
    }
  }
}

uint16_t CnFontBridge::drawTextScaled(int16_t x, int16_t y, const char* utf8,
                                     uint8_t num, uint8_t den) {
  if (gfx_ == nullptr || utf8 == nullptr || utf8[0] == '\0') return 0;
  if (num == 0 || den == 0 || num == den) return drawText(x, y, utf8);
  const uint16_t src_w = textWidth(utf8);
  if (src_w == 0) return 0;
  // 文泉驿 / Unifont 字面在基线之上约 16px，下面留 6px 给个别降部。
  const int16_t ascent = 16;
  const int16_t src_h = 22;
  if (!beginCapture(x, y - ascent, (int16_t)src_w, src_h)) return drawText(x, y, utf8);
  drawText(x, y, utf8);
  const int16_t dest_y = y - (int16_t)((int32_t)ascent * num / den);
  blitCaptureScaled(x, dest_y, (int16_t)src_w, src_h, num, den);
  return (uint16_t)((uint32_t)src_w * num / den);
}

// 全局实例
CnFontBridge g_cn_font;

} // namespace epd
