// ============================================================
// modules 实现（模块绘制）
// ============================================================
#include "modules.h"
#include <ctype.h>   // isalnum
#include <stdio.h>   // sscanf/snprintf
#include <string.h>  // memcpy/strlen

namespace epd {

// —— 内部工具：绘制文本（英文用 GFX 默认字体，中文用桥接） ——
// 简化策略：本版本统一用 GFX 默认字体绘制英文/ASCII，用中文桥接绘制中文。
// 由于时间/天气/备忘里中英混排，采用「逐段」绘制：
//   英文字段用 gfx.print，中文字段用 g_cn_font.drawText。

// fitToWidth：超长单词缩小字号整体展示
uint8_t fitWordToWidth(Adafruit_GFX& gfx, const char* word,
                       uint16_t max_width, uint8_t max_size, uint8_t min_size) {
  if (word == nullptr || word[0] == '\0') return min_size;
  for (uint8_t s = max_size; s >= min_size; --s) {
    gfx.setTextSize(s);
    int16_t x1, y1;
    uint16_t w, h;
    gfx.getTextBounds(word, 0, 0, &x1, &y1, &w, &h);
    if (w <= max_width) return s;
    if (s == min_size) break;
  }
  // 最小字号仍超宽：返回 min_size（极端情况，由上层决定是否加省略号）
  return min_size;
}

// 地点写成「省 市」。place 形如 "南京 江苏省" → "江苏 南京"。
// 直辖市（"北京 北京市"）去掉后缀后省和市相同，只留城市名。
static bool endsWithLiteral(const char* s, const char* suffix) {
  size_t n = strlen(s);
  size_t m = strlen(suffix);
  return n >= m && memcmp(s + (n - m), suffix, m) == 0;
}

static void stripAdminSuffix(char* s) {
  const char* suffixes[] = {"特别行政区", "自治区", "省", "市"};
  for (size_t i = 0; i < sizeof(suffixes) / sizeof(suffixes[0]); ++i) {
    if (endsWithLiteral(s, suffixes[i])) {
      s[strlen(s) - strlen(suffixes[i])] = '\0';
      return;
    }
  }
}

static void cityWithProvince(const char* place, char* out, size_t out_n) {
  if (!out || out_n == 0) return;
  out[0] = '\0';
  if (!place || !place[0] || strcmp(place, "--") == 0) return;

  char city[40];
  char province[40];
  city[0] = '\0';
  province[0] = '\0';
  size_t i = 0;
  while (place[i] && place[i] != ' ' && i + 1 < sizeof(city)) {
    city[i] = place[i];
    ++i;
  }
  city[i] = '\0';
  if (place[i] == ' ') {
    ++i;
    size_t j = 0;
    while (place[i] && j + 1 < sizeof(province)) {
      province[j++] = place[i++];
    }
    province[j] = '\0';
    stripAdminSuffix(province);
  }
  if (province[0] && strcmp(province, city) != 0) {
    snprintf(out, out_n, "%s %s", province, city);
  } else {
    snprintf(out, out_n, "%s", city);
  }
}

// 旧的矮时间栏。月历矩形（h≥200）不走这里。
static void drawTimeModuleLegacy(Adafruit_GFX& gfx, const TimeModuleData& data,
                                 int16_t x, int16_t y, int16_t w, int16_t h) {
  int16_t cx = x + 14;      // 左侧留白
  int16_t cy = y + 4;

  // 左列：日期+星期（黑，中文字体）上，农历（红）下，纵向分层不重叠。
  // 模块高度 46：日期基线 y+18（占约 y+5..y+18），农历基线 y+38（占约 y+25..y+38）。
  const char* date_str = data.date[0] ? data.date : "--";
  g_cn_font.setColor(GxEPD_BLACK);
  g_cn_font.drawText(cx, y + 18, date_str);
  int16_t left_w = (int16_t)g_cn_font.textWidth(date_str);

  if (data.has_lunar && data.lunar[0]) {
    g_cn_font.setColor(GxEPD_RED);
    g_cn_font.drawText(cx, y + 38, data.lunar);
    int16_t lw = (int16_t)g_cn_font.textWidth(data.lunar);
    if (lw > left_w) left_w = lw;
  }

  // 时钟（右对齐）位置，先算出左边界与时钟局刷区左边界（避免断连标记侵入局刷区）
  int16_t clk_x = clockX(x, w);
  int16_t clk_reg_x = ((clk_x - 4) / 8) * 8;
  if (clk_reg_x < x) clk_reg_x = x;

  // 天气摘要：起点 = 左列最宽文本之后 + 24px 间距；放不下时钟则不画。
  // 矮栏只有一行，城市和温度写在一起，地点为「省 市」。
  int16_t content_right = cx + left_w;
  if (data.has_weather) {
    char city[40];
    char line[80];
    cityWithProvince(data.place, city, sizeof(city));
    if (city[0]) {
      snprintf(line, sizeof(line), "%s %s", city, data.weather_text);
    } else {
      snprintf(line, sizeof(line), "%s", data.weather_text);
    }
    int16_t wx = cx + left_w + 24;
    int16_t text_w = (int16_t)g_cn_font.textWidth(line);
    if (wx + 24 + text_w + 12 <= clk_x) {
      drawWeatherIcon(gfx, weatherCodeToType(data.weather_code), wx, y + 12, 20);
      g_cn_font.setColor(GxEPD_BLACK);
      g_cn_font.drawText(wx + 24, y + 28, line);
      content_right = wx + 24 + text_w;
    }
  }

  // 断连提示：置于时钟局刷区左侧，红色图标 + 小字，保持最后画面不被覆盖
  if (data.disconnected) {
    const int16_t icon_sz = 14;
    const int16_t gap = 4;
    const int16_t right_limit = clk_reg_x - 8;
    const int16_t left_limit = content_right + 12;

    const char* label = "已断开连接";
    int16_t label_w = (int16_t)g_cn_font.textWidth(label);
    if (right_limit - (icon_sz + gap + label_w) < left_limit) {
      label = "已断开";
      label_w = (int16_t)g_cn_font.textWidth(label);
    }
    if (right_limit - (icon_sz + gap + label_w) < left_limit) {
      label = nullptr;
      label_w = 0;
    }

    int16_t total_w = label ? (icon_sz + gap + label_w) : icon_sz;
    int16_t bx = right_limit - total_w;
    if (bx >= left_limit) {
      // 小型断连图标：红色圆环 + 斜杠（14x14，在 y+15..y+29 居中对齐文字）
      int16_t icx = bx + icon_sz / 2;
      int16_t icy = y + 22;
      int16_t r = icon_sz / 2 - 1;
      gfx.drawCircle(icx, icy, r, GxEPD_RED);
      gfx.drawLine(icx - r + 2, icy - r + 2, icx + r - 2, icy + r - 2, GxEPD_RED);
      gfx.drawLine(icx - r + 2, icy + r - 2, icx + r - 2, icy - r + 2, GxEPD_RED);
      if (label) {
        g_cn_font.setColor(GxEPD_RED);
        g_cn_font.drawText(bx + icon_sz + gap, y + 28, label);
      }
    }
  }

  // 时钟改由 onRender 画在词区（或本栏）右上角，这里不再画，避免和局刷叠两遍。
  (void)cy;
}

// —— 时钟（供全刷与黑白快速局刷共用，保证两者像素完全一致）——
// 锚在给定矩形右上角：距右、距上各 8px，3 号字（每字符 18×24）。
static const int16_t kClockChars = 5;          // "HH:MM"
static const int16_t kClockSize = 3;
static const int16_t kClockCharW = 6 * kClockSize;
static const int16_t kClockMargin = 8;
static const int16_t kClockTop = kClockMargin;
static const int16_t kClockDrop = 28;          // 有时钟的词卡整体下移，把右上角让出来

int16_t clockX(int16_t box_x, int16_t box_w) {
  return box_x + box_w - kClockChars * kClockCharW - kClockMargin;
}

void drawClockText(Adafruit_GFX& gfx, uint16_t color, int16_t cx, int16_t cy,
                   const char* clock) {
  gfx.setTextColor(color);
  gfx.setTextSize(kClockSize);
  gfx.setCursor(cx, cy);
  gfx.print(clock && clock[0] ? clock : "--:--");
  gfx.setTextSize(1);
}

// 框内红色闪电：右上折到左下，两像素宽，不碰到外壳。
static void drawChargeBolt(Adafruit_GFX& gfx, int16_t bx, int16_t by,
                           int16_t body_w, int16_t body_h) {
  const int16_t x0 = bx + body_w * 5 / 8;
  const int16_t y0 = by + 2;
  const int16_t x1 = bx + body_w * 3 / 8;
  const int16_t y1 = by + body_h / 2;
  const int16_t x2 = bx + body_w * 5 / 8;
  const int16_t y2 = y1;
  const int16_t x3 = bx + body_w * 3 / 8;
  const int16_t y3 = by + body_h - 3;
  gfx.drawLine(x0, y0, x1, y1, GxEPD_RED);
  gfx.drawLine(x0 + 1, y0, x1 + 1, y1, GxEPD_RED);
  gfx.drawLine(x1, y1, x2, y2, GxEPD_RED);
  gfx.drawLine(x1, y1 + 1, x2, y2 + 1, GxEPD_RED);
  gfx.drawLine(x2, y2, x3, y3, GxEPD_RED);
  gfx.drawLine(x2 + 1, y2, x3 + 1, y3, GxEPD_RED);
}

void drawBatteryBesideClock(Adafruit_GFX& gfx, int16_t clock_x, int16_t clock_y,
                            int percent, bool charging) {
  if (!charging && percent < 0) return;
  if (percent > 100) percent = 100;

  // 右缘（含正极）距时钟 12px，避开局刷区向左最多扩出的约 11px。
  const int16_t body_w = 28;
  const int16_t body_h = 14;
  const int16_t nub_w = 3;
  const int16_t bx = clock_x - 12 - nub_w - body_w;
  const int16_t by = clock_y + (8 * kClockSize - body_h) / 2;
  const uint16_t frame = (!charging && percent >= 0 && percent < 10) ? GxEPD_RED : GxEPD_BLACK;

  gfx.drawRect(bx, by, body_w, body_h, frame);
  gfx.fillRect(bx + body_w, by + 4, nub_w, body_h - 8, frame);

  if (charging) {
    drawChargeBolt(gfx, bx, by, body_w, body_h);
    return;
  }

  int cells = 0;
  if (percent >= 75) cells = 4;
  else if (percent >= 50) cells = 3;
  else if (percent >= 25) cells = 2;
  else if (percent >= 10) cells = 1;
  // 内宽 24：四格各 5px，格间 1px。从负极（左侧）填起。
  for (int i = 0; i < cells; ++i) {
    gfx.fillRect(bx + 2 + i * 6, by + 2, 5, body_h - 4, GxEPD_BLACK);
  }
}

void clockRegion(int16_t box_x, int16_t box_y, int16_t box_w, int16_t box_h,
                 int16_t* rx, int16_t* ry, int16_t* rw, int16_t* rh) {
  (void)box_h;
  int16_t cx = clockX(box_x, box_w);
  int16_t x0 = cx - 4;
  if (x0 < 0) x0 = 0;
  x0 = (x0 / 8) * 8;
  int16_t x1 = cx + kClockChars * kClockCharW + 4;
  x1 = ((x1 + 7) / 8) * 8;
  if (x1 > EPD_WIDTH) x1 = EPD_WIDTH;
  *rx = x0;
  *rw = x1 - x0;
  *ry = box_y + kClockTop - 4;
  if (*ry < 0) *ry = 0;
  *rh = 8 * kClockSize + 8; // 盖住 24px 字高，上下各留边
}

void drawClockInRegion(Adafruit_GFX& canvas, int16_t reg_x, int16_t reg_y,
                       int16_t box_x, int16_t box_y, int16_t box_w, int16_t box_h,
                       const char* clock) {
  (void)box_h;
  const int16_t cx = clockX(box_x, box_w);
  const int16_t top = box_y + kClockTop;
  drawClockText(canvas, 1 /* 画布 1=黑 */, cx - reg_x, top - reg_y, clock);
}

static int16_t drawBigDate(Adafruit_GFX& gfx, int16_t x, int16_t baseline,
                           int month, int day) {
  g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
  g_cn_font.setColor(GxEPD_RED);
  gfx.setTextColor(GxEPD_RED);
  gfx.setTextSize(3);
  char num[8];
  snprintf(num, sizeof(num), "%d", month);
  gfx.setCursor(x, baseline - 24);
  gfx.print(num);
  int16_t x1, y1;
  uint16_t tw, th;
  gfx.getTextBounds(num, 0, 0, &x1, &y1, &tw, &th);
  x += (int16_t)tw + 2;
  g_cn_font.drawText(x, baseline - 4, "月");
  x += 18;
  snprintf(num, sizeof(num), "%d", day);
  gfx.setCursor(x, baseline - 24);
  gfx.print(num);
  gfx.getTextBounds(num, 0, 0, &x1, &y1, &tw, &th);
  x += (int16_t)tw + 2;
  g_cn_font.drawText(x, baseline - 4, "日");
  x += 16;
  gfx.setTextSize(1);
  return x;
}

// 「周五」→「星期五」。已经是「星期…」则原样返回。
static void expandWeekday(const char* src, char* out, size_t out_n) {
  if (!out || out_n == 0) return;
  out[0] = '\0';
  if (!src || !src[0]) return;
  if (strncmp(src, "星期", 6) == 0) {
    snprintf(out, out_n, "%s", src);
    return;
  }
  if (strncmp(src, "周", 3) == 0 && src[3]) {
    const unsigned char c0 = (unsigned char)src[3];
    int clen = 1;
    if ((c0 & 0xE0) == 0xC0) clen = 2;
    else if ((c0 & 0xF0) == 0xE0) clen = 3;
    else if ((c0 & 0xF8) == 0xF0) clen = 4;
    char day[8];
    if (clen >= (int)sizeof(day)) clen = (int)sizeof(day) - 1;
    memcpy(day, src + 3, (size_t)clen);
    day[clen] = '\0';
    snprintf(out, out_n, "星期%s", day);
    return;
  }
  snprintf(out, out_n, "%s", src);
}

static void drawDisconnectMark(Adafruit_GFX& gfx, int16_t x, int16_t cy) {
  const int16_t r = 7;
  gfx.drawCircle(x + r, cy, r, GxEPD_RED);
  gfx.drawLine(x + 3, cy - r + 3, x + 2 * r - 3, cy + r - 3, GxEPD_RED);
  gfx.drawLine(x + 3, cy + r - 3, x + 2 * r - 3, cy - r + 3, GxEPD_RED);
  g_cn_font.setColor(GxEPD_RED);
  g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
  g_cn_font.drawText(x + 2 * r + 4, cy + 6, "已断开");
  g_cn_font.setColor(GxEPD_BLACK);
}

static void drawCalendarRail(Adafruit_GFX& gfx, const TimeModuleData& data,
                             int16_t x, int16_t y, int16_t w, int16_t h) {
  int year = 0, month = 0, day = 0;
  const bool parsed = data.date[0] &&
                      sscanf(data.date, "%d-%d-%d", &year, &month, &day) == 3;
  const int16_t date_base = y + 30;
  int16_t date_end = x + 8;
  if (parsed) {
    date_end = drawBigDate(gfx, x + 8, date_base, month, day);
    const char* weekday = strchr(data.date, ' ');
    if (weekday && weekday[1]) {
      char full[16];
      expandWeekday(weekday + 1, full, sizeof(full));
      if (full[0]) {
        g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
        g_cn_font.setColor(GxEPD_RED);
        // 与「日」空开一个放大后的汉字（20px），字号与城市名同为 5/4。
        date_end += 20;
        date_end += (int16_t)g_cn_font.drawTextScaled(date_end, date_base - 4, full, 5, 4);
      }
    }
  } else {
    g_cn_font.setColor(GxEPD_RED);
    g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
    const char* label = data.date[0] ? data.date : "--";
    g_cn_font.drawText(x + 8, date_base, label);
    date_end = x + 8 + (int16_t)g_cn_font.textWidth(label);
  }

  // 断连红标留在日期和星期右侧，不进时钟局刷区（时钟在词区右上角）。
  if (data.disconnected) {
    drawDisconnectMark(gfx, date_end + 8, y + 18);
  }

  if (data.lunar[0]) {
    g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
    g_cn_font.setColor(GxEPD_BLACK);
    g_cn_font.drawText(x + 8, y + 52, data.lunar);
  }

  if (data.has_weather) {
    const int16_t right = x + w - 8;
    const int16_t icon = 24;
    const int16_t icon_x = right - icon;
    char city[40];
    cityWithProvince(data.place, city, sizeof(city));
    g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
    g_cn_font.setColor(GxEPD_BLACK);
    // 天气两行按 5/4 放到约 20px。基线下移，避免字顶出屏幕，也不压到倒计时。
    if (city[0]) {
      int16_t cw = (int16_t)g_cn_font.textWidth(city) * 5 / 4;
      g_cn_font.drawTextScaled(right - cw, y + 22, city, 5, 4);
    }
    drawWeatherStroke(gfx, weatherCodeToType(data.weather_code), icon_x, y + 26, icon);
    int16_t tw = (int16_t)g_cn_font.textWidth(data.weather_text) * 5 / 4;
    g_cn_font.drawTextScaled(icon_x - 4 - tw, y + 48, data.weather_text, 5, 4);
  }

  if (data.has_countdown && data.countdown_name[0]) {
    char prefix[24];
    snprintf(prefix, sizeof(prefix), "距%s还有 ", data.countdown_name);
    g_cn_font.setColor(GxEPD_BLACK);
    g_cn_font.drawText(x + 8, y + 74, prefix);
    int16_t px = x + 8 + (int16_t)g_cn_font.textWidth(prefix);
    char num[8];
    snprintf(num, sizeof(num), "%d", data.countdown_days);
    g_cn_font.setColor(GxEPD_RED);
    g_cn_font.drawText(px, y + 74, num);
    px += (int16_t)g_cn_font.textWidth(num);
    g_cn_font.setColor(GxEPD_BLACK);
    g_cn_font.drawText(px, y + 74, " 天");
  }

  if (!data.has_cells || data.cell_count == 0) {
    g_cn_font.setColor(GxEPD_BLACK);
    g_cn_font.drawText(x + 8, y + 110, "日历数据缺失");
    g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
    return;
  }

  const char* heads[7] = {"日", "一", "二", "三", "四", "五", "六"};
  const int16_t grid_top = y + 84;
  const int16_t col_w = w / 7;
  const int16_t head_h = 22;
  const int16_t rows = 6;
  int16_t cell_h = (y + h - 4 - grid_top - head_h) / rows;
  if (cell_h < 16) cell_h = 16;

  for (int i = 0; i < 7; ++i) {
    const bool wk = (i == 0 || i == 6);
    const int16_t hx = x + i * col_w;
    gfx.fillRect(hx, grid_top, col_w, head_h, wk ? GxEPD_RED : GxEPD_BLACK);
    g_cn_font.setColor(GxEPD_WHITE);
    int16_t lw = (int16_t)g_cn_font.textWidth(heads[i]);
    g_cn_font.drawText(hx + (col_w - lw) / 2, grid_top + 16, heads[i]);
  }
  g_cn_font.setColor(GxEPD_BLACK);

  const int lead = data.first_weekday % 7;
  for (uint8_t i = 0; i < data.cell_count && i < 31; ++i) {
    const CalCell& cell = data.cells[i];
    if (cell.day == 0) continue;
    const int slot = lead + (int)cell.day - 1;
    const int col = slot % 7;
    const int row = slot / 7;
    if (row >= rows) continue;
    const int16_t cx = x + col * col_w;
    const int16_t cy = grid_top + head_h + row * cell_h;
    if ((cell.flags & 2) != 0) {
      gfx.drawRect(cx + 1, cy + 1, col_w - 2, cell_h - 2, GxEPD_RED);
      gfx.drawRect(cx + 2, cy + 2, col_w - 4, cell_h - 4, GxEPD_RED);
    }
    char daytxt[4];
    snprintf(daytxt, sizeof(daytxt), "%u", cell.day);
    gfx.setTextSize(2);
    gfx.setTextColor((cell.flags & 1) ? GxEPD_RED : GxEPD_BLACK);
    int16_t x1, y1;
    uint16_t tw, th;
    gfx.getTextBounds(daytxt, 0, 0, &x1, &y1, &tw, &th);
    gfx.setCursor(cx + (col_w - (int16_t)tw) / 2, cy + 2);
    gfx.print(daytxt);
    gfx.setTextSize(1);
    gfx.setTextColor(GxEPD_BLACK);
    if (cell.label[0]) {
      const bool red = (cell.flags & (4 | 8)) != 0;
      g_cn_font.setColor(red ? GxEPD_RED : GxEPD_BLACK);
      int16_t lw = (int16_t)g_cn_font.textWidth(cell.label);
      if (lw > col_w - 2) lw = col_w - 2;
      // 公历数字在 cy+2，字高 16。农历贴在数字下面（基线 cy+37），不沉到格子底。
      // 格子更矮时不超过格子底，避免画进下一行。
      int16_t label_base = cy + 37;
      const int16_t max_base = cy + cell_h - 2;
      if (label_base > max_base) label_base = max_base;
      g_cn_font.drawText(cx + (col_w - lw) / 2, label_base, cell.label);
    }
  }
  g_cn_font.setColor(GxEPD_BLACK);
  g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
}

void drawTimeModule(Adafruit_GFX& gfx, const TimeModuleData& data,
                    int16_t x, int16_t y, int16_t w, int16_t h) {
  if (h >= 200) {
    drawCalendarRail(gfx, data, x, y, w, h);
    return;
  }
  drawTimeModuleLegacy(gfx, data, x, y, w, h);
}

// 绘制英文例句：按单词边界折行，目标词红色高亮。返回多行总高度。
// draw 为 false 时只做折行并返回高度，不输出像素（用于测量词条高度）。
static int16_t drawExampleEnWrapped(Adafruit_GFX& gfx, const char* text,
                                    const char* target, int16_t x, int16_t y,
                                    int16_t max_width, uint16_t hl_color,
                                    int16_t bottom, bool draw = true);
static int16_t drawExampleZhWrapped(Adafruit_GFX& gfx, const char* text,
                                    int16_t x, int16_t y, int16_t max_width,
                                    int16_t bottom, bool draw = true);
// 判断 token（去尾部标点）是否等于 target（大小写不敏感）
static bool isWordEqual(const char* tok, const char* target);

// 画一行音标。扩展 Unifont 覆盖 ə、ʃ 等字母；θ 改用希腊文切片。
// 重音和长音已由服务端换成 ASCII。画完后恢复中文字库。返回占用高度。
static int16_t drawPhoneticLine(int16_t x, int16_t baseline, int16_t max_width,
                                const char* utf8, bool draw = true,
                                int16_t* used_w = nullptr, bool enlarge = false) {
  if (!utf8 || !utf8[0]) return 0;
  const uint8_t* ext = u8g2_font_unifont_t_extended;
  const uint8_t* greek = u8g2_font_unifont_t_greek;
  const uint8_t* cur = ext;
  g_cn_font.setColor(GxEPD_BLACK);
  g_cn_font.setFont(cur);

  // 词卡音标按 5/4 放大到约 20px。max_width 仍是放大前的宽度。
  const int16_t cap_w = max_width > 0 ? max_width : 1;
  const bool captured = draw && enlarge &&
                        g_cn_font.beginCapture(x, baseline - 16, cap_w, 22);

  int16_t cx = x;
  const char* p = utf8;
  while (*p) {
    const unsigned char c0 = (unsigned char)*p;
    int clen = 1;
    uint32_t cp = c0;
    if ((c0 & 0xE0) == 0xC0 && p[1]) {
      clen = 2;
      cp = ((c0 & 0x1Fu) << 6) | ((unsigned char)p[1] & 0x3Fu);
    } else if ((c0 & 0xF0) == 0xE0 && p[1] && p[2]) {
      clen = 3;
      cp = ((c0 & 0x0Fu) << 12) | (((unsigned char)p[1] & 0x3Fu) << 6) |
           ((unsigned char)p[2] & 0x3Fu);
    } else if ((c0 & 0xF8) == 0xF0 && p[1] && p[2] && p[3]) {
      clen = 4;
      cp = ((c0 & 0x07u) << 18) | (((unsigned char)p[1] & 0x3Fu) << 12) |
           (((unsigned char)p[2] & 0x3Fu) << 6) | ((unsigned char)p[3] & 0x3Fu);
    }
    char ch[8];
    if (clen >= (int)sizeof(ch)) clen = (int)sizeof(ch) - 1;
    memcpy(ch, p, clen);
    ch[clen] = '\0';

    const uint8_t* want = (cp == 0x03B8) ? greek : ext; // θ
    if (want != cur) {
      cur = want;
      g_cn_font.setFont(cur);
    }
    uint16_t cw = g_cn_font.textWidth(ch);
    if (cw == 0) cw = 8;
    if (cx + (int16_t)cw > x + max_width) break;
    if (draw) g_cn_font.drawText(cx, baseline, ch);
    cx += (int16_t)cw;
    p += clen;
  }
  if (captured) {
    int16_t src_w = cx - x;
    if (src_w < 1) src_w = 1;
    g_cn_font.blitCaptureScaled(x, baseline - 20, src_w, 22, 5, 4);
  }
  g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
  if (used_w) {
    int16_t w = cx - x;
    if (enlarge) w = (int16_t)((int32_t)w * 5 / 4);
    *used_w = w;
  }
  return enlarge ? 24 : 16;
}

// 绘制单个词条（单词 + 音标 + 释义 + 例句）
// bottom 是模块底边，超出后不再往下画。返回绘制后的 y 坐标。
// with_example 为 false 时不画例句（空间不够时的降级）。
// draw 为 false 时只测量：走同一套排版与折行，不输出像素，返回值 - y 即词条高度。
//   测量时 bottom 传 INT16_MAX，避免被模块底边截断。
static int16_t drawWordEntry(Adafruit_GFX& gfx, const WordEntry& e,
                             int16_t x, int16_t y, int16_t w, int16_t bottom,
                             bool with_example = true, bool draw = true) {
  int16_t cy = y;
  if (cy >= bottom) return cy;

  // 单词（英文，fitToWidth 缩小字号整体展示）
  uint8_t ws = fitWordToWidth(gfx, e.word, w, 3, 1); // 最大 3 号（24px），最小 1 号（8px）
  if (draw) {
    gfx.setTextColor(GxEPD_BLACK);
    gfx.setTextSize(ws);
    gfx.setCursor(x, cy);
    gfx.print(e.word);
  }
  cy += ws * 8 + 6; // 单词行高（字高再多留 4px，和下面的音标分开）

  // 音标和释义缩进一个汉字，避免小字和单词贴着同一左缘。例句仍顶格。
  const int16_t meta_x = w > 16 ? x + 16 : x;
  const int16_t meta_w = w > 16 ? w - 16 : w;

  // 音标：Unifont 扩展字库。θ 在绘制函数里切到希腊文切片。
  if (e.has_phonetic && cy + 16 <= bottom) {
    if (draw) {
      cy += drawPhoneticLine(meta_x, cy + 14, meta_w, e.phonetic);
    } else {
      cy += 16; // drawPhoneticLine 对非空音标固定占 16px
    }
  }

  // 释义（中文，用桥接绘制并按宽度折行，避免超出模块边界）
  if (e.has_meaning && cy < bottom) {
    cy += drawExampleZhWrapped(gfx, e.meaning, meta_x, cy + 14, meta_w, bottom, draw);
  }

  // 例句（原文 + 翻译，目标词红色高亮，按单词边界折行防止溢出）
  if (with_example && e.has_example && cy < bottom) {
    cy += 4;
    int16_t ex_w = w; // 例句可用宽度 = 模块宽
    // 英文例句按左上角定位，直接从 cy 开始；中文译文按基线定位，基线在行顶下 14px。
    if (e.example_en[0] != '\0' && cy < bottom) {
      cy += drawExampleEnWrapped(gfx, e.example_en, e.word, x, cy, ex_w, GxEPD_RED, bottom, draw);
      cy += 2;
    }
    // 翻译（中文）：整句黑色（红色高亮需服务端下发标记，本版本未实现）
    if (e.example_zh[0] != '\0' && cy < bottom) {
      cy += drawExampleZhWrapped(gfx, e.example_zh, x, cy + 14, ex_w, bottom, draw);
    }
  }

  return cy;
}

// 判断 token（去尾部标点）是否等于 target（大小写不敏感）。
static bool isWordEqual(const char* tok, const char* target) {
  if (!tok || !target || !target[0]) return false;
  size_t kl = strlen(tok);
  while (kl > 0 && !isalnum((unsigned char)tok[kl - 1])) kl--;
  size_t tl = strlen(target);
  if (kl != tl) return false;
  for (size_t i = 0; i < tl; ++i) {
    char a = tok[i], b = target[i];
    if (a >= 'A' && a <= 'Z') a += 32;
    if (b >= 'A' && b <= 'Z') b += 32;
    if (a != b) return false;
  }
  return true;
}

// 绘制英文例句：按单词边界贪心折行，目标词红色高亮。返回多行总高度。
static int16_t drawExampleEnWrapped(Adafruit_GFX& gfx, const char* text,
                                    const char* target, int16_t x, int16_t y,
                                    int16_t max_width, uint16_t hl_color,
                                    int16_t bottom, bool draw) {
  if (!text || !text[0] || y >= bottom) return 0;
  const uint8_t kExSize = 2;    // 例句字号：6x8 字体放大为 12x16，与中文译文视觉接近
  gfx.setTextSize(kExSize);
  const uint16_t kLineH = 18;   // 例句行高（字高 16 + 间距 2）
  const uint16_t kSpaceW = 6 * kExSize; // 空格宽度

  int16_t cur_x = x;
  int16_t cur_y = y;
  int16_t last = y - kLineH;
  const char* p = text;
  while (*p) {
    while (*p == ' ') p++;
    if (!*p) break;

    const char* ts = p;
    while (*p && *p != ' ') p++;
    size_t tl = (size_t)(p - ts);
    char tok[64];
    if (tl >= sizeof(tok)) tl = sizeof(tok) - 1;
    memcpy(tok, ts, tl);
    tok[tl] = '\0';

    int16_t x1, y1; uint16_t tw, th;
    gfx.getTextBounds(tok, 0, 0, &x1, &y1, &tw, &th);
    if (tw == 0) tw = (uint16_t)(tl * 6 * kExSize); // 空 token 兜底

    // 超宽换行（非行首）
    if (cur_x + (int16_t)tw > x + max_width && cur_x > x) {
      cur_x = x;
      cur_y += kLineH;
    }
    if (cur_y + 8 * kExSize > bottom) break; // 字体高 8*字号，行底超出模块就不画

    if (draw) {
      gfx.setCursor(cur_x, cur_y);
      if (isWordEqual(tok, target)) {
        gfx.setTextColor(hl_color);
        gfx.print(tok);
        gfx.setTextColor(GxEPD_BLACK);
      } else {
        gfx.setTextColor(GxEPD_BLACK);
        gfx.print(tok);
      }
    }
    last = cur_y;
    cur_x += (int16_t)tw + kSpaceW;
  }
  if (last < y) return 0;
  return last + kLineH - y;
}

// 绘制中文翻译：按 UTF-8 字符折行（中文每字 16px），整句黑色。返回多行总高度。
static int16_t drawExampleZhWrapped(Adafruit_GFX& gfx, const char* text,
                                    int16_t x, int16_t y, int16_t max_width,
                                    int16_t bottom, bool draw) {
  if (!text || !text[0] || y >= bottom) return 0;
  const uint16_t kLineH = 16; // 中文行高
  g_cn_font.setColor(GxEPD_BLACK);

  int16_t cur_x = x;
  int16_t cur_y = y;
  int16_t last = y - kLineH;
  const char* p = text;
  while (*p) {
    if (*p == '\r') { p++; continue; }
    if (*p == '\n') {
      cur_x = x;
      cur_y += kLineH;
      p++;
      continue;
    }
    // 读取一个 UTF-8 字符（中文 3 字节，ASCII 1 字节）
    unsigned char c0 = (unsigned char)*p;
    int clen = 1;
    if ((c0 & 0xE0) == 0xC0) clen = 2;
    else if ((c0 & 0xF0) == 0xE0) clen = 3;
    else if ((c0 & 0xF8) == 0xF0) clen = 4;
    char ch[8];
    memcpy(ch, p, clen);
    ch[clen] = '\0';

    uint16_t cw = g_cn_font.textWidth(ch);
    if (cw == 0) cw = 16;

    if (cur_x + (int16_t)cw > x + max_width && cur_x > x) {
      cur_x = x;
      cur_y += kLineH;
    }
    if (cur_y >= bottom) break;
    if (draw) g_cn_font.drawText(cur_x, cur_y, ch);
    last = cur_y;
    cur_x += (int16_t)cw;
    p += clen;
  }
  if (last < y) return 0;
  return last + kLineH - y;
}

// 旧列表绘制。kUseWordCards 为 false 时由 drawWordModule 调用。
static void drawWordModuleLegacy(Adafruit_GFX& gfx, const WordModuleData& data,
                                 int16_t x, int16_t y, int16_t w, int16_t h) {
  const int16_t bottom = y + h;
  const int16_t kItemGap = 14;  // 词条之间的统一间距
  const int16_t px = x + 14;
  const int16_t item_w = w - 28;
  int16_t py = y + 8;
  if (py >= bottom) return;

  if (data.count == 0) {
    // 空状态占位
    g_cn_font.setColor(GxEPD_BLACK);
    g_cn_font.drawText(px, py + 14, "今日暂无单词");
    return;
  }

  for (uint8_t i = 0; i < data.count && i < kMaxWordItems; ++i) {
    const WordEntry& e = data.items[i];
    // 测量完整词条高度（不输出像素，bottom 不截断）
    const int16_t full_h =
        drawWordEntry(gfx, e, px, py, item_w, INT16_MAX, true, false) - py;
    if (py + full_h <= bottom) {
      py = drawWordEntry(gfx, e, px, py, item_w, bottom, true, true) + kItemGap;
      continue;
    }
    if (i == 0) {
      // 第一条保底：去掉例句再画（仍放不下时由 bottom 裁剪）
      drawWordEntry(gfx, e, px, py, item_w, bottom, false, true);
    }
    break;
  }
}

// true：两张词卡。false：回退 drawWordModuleLegacy。
static const bool kUseWordCards = true;

struct PickedWordFont {
  const uint8_t* font;
  int16_t ascent;
};

static PickedWordFont pickWordFont(const char* word, int16_t max_w) {
  const PickedWordFont fonts[] = {
      {u8g2_font_logisoso38_tf, 38},
      {u8g2_font_logisoso30_tf, 30},
      {u8g2_font_logisoso22_tf, 22},
  };
  for (const PickedWordFont& f : fonts) {
    g_cn_font.setFont(f.font);
    if (word && word[0] && (int16_t)g_cn_font.textWidth(word) <= max_w) return f;
  }
  return fonts[2];
}

// 居中画最多 max_lines 行中文。enlarge 时按 5/4 放到约 20px，行距 24，否则行距 22。
// 基线超过 bottom 的行不画。遇到换行另起一行，换行符不送进 u8g2。超出截断。
// draw 为 false 时只折行、不画像素。返回值是已排进行数乘行距。
static int16_t drawZhCentered(int16_t box_x, int16_t baseline, int16_t box_w,
                              const char* text, int max_lines, bool center = true,
                              int16_t bottom = 32767, bool enlarge = false,
                              bool draw = true) {
  if (!text || !text[0] || max_lines <= 0 || box_w <= 0) return 0;
  g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
  g_cn_font.setColor(GxEPD_BLACK);
  const char* p = text;
  int16_t used_h = 0;
  const int16_t step = enlarge ? 24 : 22;
  for (int line = 0; line < max_lines && *p; ++line) {
    if (baseline > bottom) break;
    int16_t used = 0;
    const char* cut = p;
    const char* visible_end = p;
    const char* q = p;
    while (*q) {
      if (*q == '\n' || *q == '\r') {
        visible_end = q;
        if (*q == '\r' && q[1] == '\n') ++q;
        ++q;
        cut = q;
        break;
      }
      unsigned char c0 = (unsigned char)*q;
      int clen = 1;
      if ((c0 & 0xE0) == 0xC0 && q[1]) clen = 2;
      else if ((c0 & 0xF0) == 0xE0 && q[1] && q[2]) clen = 3;
      else if ((c0 & 0xF8) == 0xF0 && q[1] && q[2] && q[3]) clen = 4;
      char ch[8];
      if (clen >= (int)sizeof(ch)) clen = (int)sizeof(ch) - 1;
      memcpy(ch, q, clen);
      ch[clen] = '\0';
      uint16_t cw = g_cn_font.textWidth(ch);
      if (cw == 0) cw = 16;
      if (enlarge) cw = (uint16_t)((uint32_t)cw * 5 / 4);
      if (used + (int16_t)cw > box_w && cut > p) break;
      used += (int16_t)cw;
      q += clen;
      cut = q;
      visible_end = cut;
      if (used > box_w) break;
    }
    if (draw && visible_end > p) {
      char buf[160];
      size_t n = (size_t)(visible_end - p);
      if (n >= sizeof(buf)) n = sizeof(buf) - 1;
      memcpy(buf, p, n);
      buf[n] = '\0';
      int16_t tw = (int16_t)g_cn_font.textWidth(buf);
      if (enlarge) tw = (int16_t)((int32_t)tw * 5 / 4);
      int16_t tx = center ? box_x + (box_w - tw) / 2 : box_x;
      if (enlarge) g_cn_font.drawTextScaled(tx, baseline, buf, 5, 4);
      else g_cn_font.drawText(tx, baseline, buf);
    }
    baseline += step;
    used_h += step;
    if (cut == p) break;
    p = cut;
  }
  return used_h;
}

// 英文例句居中，最多 2 行，目标词红色。
// 大号 textSize 3、行高 26；小号 textSize 2、行高 18。
// 一行的字底超过 bottom 就不画。draw 为 false 时只折行。返回占用高度。
static int16_t drawEnCard(Adafruit_GFX& gfx, const char* text, const char* target,
                          int16_t box_x, int16_t y, int16_t box_w, int16_t bottom,
                          uint8_t text_size, int16_t line_h, int16_t glyph_h,
                          bool draw) {
  if (!text || !text[0] || box_w <= 0) return 0;
  const int16_t kSpaceW = 6 * (int16_t)text_size;
  gfx.setTextSize(text_size);
  struct Tok {
    const char* s;
    int16_t w;
  };
  Tok line[24];
  int n = 0;
  int16_t line_w = 0;
  int lines = 0;
  const char* p = text;
  auto flush = [&](int16_t row_y) {
    if (n <= 0) return;
    if (draw) {
      int16_t total = line_w - kSpaceW;
      if (total < 0) total = 0;
      int16_t cx = box_x + (box_w - total) / 2;
      for (int i = 0; i < n; ++i) {
        char tok[64];
        size_t tl = 0;
        const char* s = line[i].s;
        while (s[tl] && s[tl] != ' ' && tl + 1 < sizeof(tok)) {
          tok[tl] = s[tl];
          ++tl;
        }
        tok[tl] = '\0';
        gfx.setCursor(cx, row_y);
        if (isWordEqual(tok, target)) gfx.setTextColor(GxEPD_RED);
        else gfx.setTextColor(GxEPD_BLACK);
        gfx.print(tok);
        cx += line[i].w + kSpaceW;
      }
    }
    n = 0;
    line_w = 0;
  };

  int16_t row_y = y;
  if (row_y + glyph_h > bottom) {
    gfx.setTextColor(GxEPD_BLACK);
    gfx.setTextSize(1);
    return 0;
  }
  while (*p && lines < 2) {
    while (*p == ' ') p++;
    if (!*p) break;
    const char* ts = p;
    while (*p && *p != ' ') p++;
    size_t tl = (size_t)(p - ts);
    char tok[64];
    if (tl >= sizeof(tok)) tl = sizeof(tok) - 1;
    memcpy(tok, ts, tl);
    tok[tl] = '\0';
    int16_t x1, y1;
    uint16_t tw, th;
    gfx.getTextBounds(tok, 0, 0, &x1, &y1, &tw, &th);
    if (tw == 0) tw = (uint16_t)(tl * 6 * text_size);
    if (n > 0 && line_w + (int16_t)tw > box_w) {
      flush(row_y);
      lines++;
      row_y += line_h;
      if (lines >= 2 || row_y + glyph_h > bottom) break;
    }
    if (row_y + glyph_h > bottom) break;
    if (n < 24) {
      line[n].s = ts;
      line[n].w = (int16_t)tw;
      n++;
      line_w += (int16_t)tw + kSpaceW;
    }
  }
  if (n > 0 && lines < 2 && row_y + glyph_h <= bottom) {
    flush(row_y);
    lines++;
  }
  gfx.setTextColor(GxEPD_BLACK);
  gfx.setTextSize(1);
  return lines * line_h;
}

// 例句两档。0 是现在的大号；1 把英文例句和中文译文缩小，单词、音标、词义不动。
struct ExampleStyle {
  uint8_t en_size;
  int16_t en_line;
  int16_t en_glyph;
  bool zh_enlarge;
  int16_t zh_step;
  int16_t zh_base;
};

static ExampleStyle exampleStyle(uint8_t level) {
  if (level == 0) return {3, 26, 24, true, 24, 20};
  return {2, 18, 16, false, 22, 16};
}

// 最后一行基线之下留 8px，盖住文泉驿放大后约 7px 的降部，避免贴住分隔线。
static const int16_t kCardContentPad = 8;

// 排一张词卡。draw 为 false 时不画像素。
// 测量自然高度时 bottom 传 32767，返回值减去 y 就是所需高度。
static int16_t layoutWordCard(Adafruit_GFX& gfx, const WordEntry& e,
                              int16_t x, int16_t y, int16_t w,
                              bool avoid_clock, int16_t bottom,
                              uint8_t example_level, bool draw) {
  const int16_t max_w = w - 32;
  if (max_w < 16) return y;
  const ExampleStyle st = exampleStyle(example_level);
  // 时钟在右上角。整张卡下移，单词、红线和下面的内容都按整卡宽度居中。
  const int16_t top = y + 10 + (avoid_clock ? kClockDrop : 0);
  PickedWordFont pf = pickWordFont(e.word, max_w);
  const int16_t baseline = top + pf.ascent;
  if (draw) {
    g_cn_font.setFont(pf.font);
    g_cn_font.setColor(GxEPD_BLACK);
    const int16_t tw = (int16_t)g_cn_font.textWidth(e.word);
    const int16_t tx = x + (w - tw) / 2;
    g_cn_font.drawText(tx, baseline, e.word);
    if (tw > 0) gfx.fillRect(tx, baseline + 6, tw, 2, GxEPD_RED);
  }
  g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);

  int16_t cy = baseline + 16;
  const int16_t inner_x = x + 8;
  const int16_t inner_w = w - 16;
  if (e.has_phonetic && e.phonetic[0]) {
    if (draw && cy + 20 <= bottom) {
      // max_width 是放大前的宽度，放大后不超过卡片内宽。
      int16_t max_src = inner_w * 4 / 5;
      if (max_src < 8) max_src = 8;
      int16_t pw = 0;
      drawPhoneticLine(0, 0, max_src, e.phonetic, false, &pw, true);
      if (pw > inner_w) pw = inner_w;
      const int16_t px = x + (w - pw) / 2;
      drawPhoneticLine(px, cy + 20, max_src, e.phonetic, true, nullptr, true);
    }
    cy += 24;
  }
  if (e.has_meaning && e.meaning[0]) {
    if (draw) {
      drawZhCentered(inner_x, cy + 20, inner_w, e.meaning, 1, true, bottom, true, true);
    }
    cy += 24;
  }
  int16_t tail = cy;
  if (e.has_example) {
    if (e.example_en[0]) {
      if (!avoid_clock) cy += 4;
      cy += drawEnCard(gfx, e.example_en, e.word, inner_x, cy, inner_w, bottom,
                       st.en_size, st.en_line, st.en_glyph, draw);
      tail = cy;
    }
    if (e.example_zh[0]) {
      const int16_t base = cy + st.zh_base;
      const int16_t zh_h = drawZhCentered(inner_x, base, inner_w, e.example_zh, 2,
                                          true, bottom, st.zh_enlarge, draw);
      const int zh_lines = st.zh_step > 0 ? (int)(zh_h / st.zh_step) : 0;
      if (zh_lines > 0) tail = base + (zh_lines - 1) * st.zh_step;
    }
  }
  g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
  g_cn_font.setColor(GxEPD_BLACK);
  return tail + kCardContentPad;
}

static int16_t measureWordCard(Adafruit_GFX& gfx, const WordEntry& e,
                               int16_t w, bool avoid_clock, uint8_t level) {
  return layoutWordCard(gfx, e, 0, 0, w, avoid_clock, 32767, level, false);
}

// 两张上下词卡分高度。need[i][0] 是大号高度，need[i][1] 是小号高度。
// 先按大号塞进词区；塞不下就只把当前更高、且还是大号的那张降到小号。
// 规则与 tests/word_card_budget_verify.py 一致。
static void budgetStackedCards(int16_t module_h, const int16_t need[2][2],
                               int16_t out_h[2], uint8_t out_level[2]) {
  uint8_t level[2] = {0, 0};
  int16_t hs[2] = {0, 0};
  for (int step = 0; step < 3; ++step) {
    hs[0] = need[0][level[0]];
    hs[1] = need[1][level[1]];
    if (hs[0] < 0) hs[0] = 0;
    if (hs[1] < 0) hs[1] = 0;
    if ((int32_t)hs[0] + hs[1] <= module_h) break;
    int pick = -1;
    if (level[0] < 1 && level[1] < 1) pick = (hs[0] >= hs[1]) ? 0 : 1;
    else if (level[0] < 1) pick = 0;
    else if (level[1] < 1) pick = 1;
    else break;
    level[pick] = 1;
  }
  out_level[0] = level[0];
  out_level[1] = level[1];
  const int32_t total = (int32_t)hs[0] + hs[1];
  if (total <= module_h) {
    const int16_t extra = (int16_t)(module_h - total);
    out_h[0] = (int16_t)(hs[0] + extra / 2);
    out_h[1] = (int16_t)(module_h - out_h[0]);
  } else {
    int16_t ch0 = (total > 0) ? (int16_t)((int32_t)module_h * hs[0] / total)
                              : (int16_t)(module_h / 2);
    if (ch0 < 1) ch0 = 1;
    if (ch0 > module_h - 1) ch0 = (int16_t)(module_h - 1);
    out_h[0] = ch0;
    out_h[1] = (int16_t)(module_h - ch0);
  }
}

static void drawCardSeam(Adafruit_GFX& gfx, int16_t x, int16_t y, int16_t w, int16_t h,
                          bool side, int16_t split_y) {
  if (side) {
    const int16_t sx = x + w / 2;
    const int16_t sy = y + h / 2 - 60;
    gfx.drawFastVLine(sx, sy, 120, GxEPD_BLACK);
  } else if (split_y > y && split_y < y + h) {
    const int16_t sx = x + (w - 200) / 2;
    gfx.fillRect(sx, split_y, 200, 1, GxEPD_BLACK);
  }
}

void drawWordModule(Adafruit_GFX& gfx, const WordModuleData& data,
                    int16_t x, int16_t y, int16_t w, int16_t h,
                    bool side_by_side) {
  if (!kUseWordCards) {
    drawWordModuleLegacy(gfx, data, x, y, w, h);
    return;
  }
  if (w < 32 || h < 32) return;
  g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
  g_cn_font.setColor(GxEPD_BLACK);
  if (data.count == 0) {
    const char* empty = "今日暂无单词";
    int16_t tw = (int16_t)g_cn_font.textWidth(empty);
    g_cn_font.drawText(x + (w - tw) / 2, y + h / 2, empty);
    return;
  }
  const bool side = side_by_side;
  const int slots = (data.count >= 2) ? 2 : 1;
  // 横屏两张卡上下叠放：按内容分高度，放不下才缩小例句。
  if (!side && slots == 2) {
    int16_t need[2][2];
    for (int i = 0; i < 2; ++i) {
      const bool avoid = (i == 0);
      for (uint8_t lv = 0; lv < 2; ++lv) {
        need[i][lv] = measureWordCard(gfx, data.items[i], w, avoid, lv);
      }
    }
    int16_t hs[2];
    uint8_t lvs[2];
    budgetStackedCards(h, need, hs, lvs);
    int16_t cy = y;
    for (int i = 0; i < 2; ++i) {
      layoutWordCard(gfx, data.items[i], x, cy, w, i == 0, cy + hs[i], lvs[i], true);
      cy += hs[i];
    }
    drawCardSeam(gfx, x, y, w, h, false, y + hs[0]);
  } else {
    // 竖屏左右并排，或只有一张卡：各用自己的整段高度，超出才缩小这一张的例句。
    for (int i = 0; i < slots && i < data.count && i < kMaxWordItems; ++i) {
      int16_t cx = x, cy = y, cw = w, ch = h;
      bool avoid = true;
      if (side && slots == 2) {
        cw = w / 2;
        cx = x + i * cw;
        avoid = (i == slots - 1);
      }
      const int16_t large_h = measureWordCard(gfx, data.items[i], cw, avoid, 0);
      const uint8_t lv = (large_h > ch) ? 1 : 0;
      layoutWordCard(gfx, data.items[i], cx, cy, cw, avoid, cy + ch, lv, true);
    }
    if (side && slots == 2) drawCardSeam(gfx, x, y, w, h, true, 0);
  }
  g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
  g_cn_font.setColor(GxEPD_BLACK);
  gfx.setTextSize(1);
}

// 绘制备忘模块
static void truncateUtf8Chars(const char* src, int max_chars, char* out, size_t out_n) {
  if (!out || out_n == 0) return;
  out[0] = '\0';
  if (!src || max_chars <= 0) return;
  size_t n = 0;
  int count = 0;
  const char* p = src;
  while (*p && count < max_chars && n + 4 < out_n) {
    unsigned char c0 = (unsigned char)*p;
    int clen = 1;
    if ((c0 & 0xE0) == 0xC0 && p[1]) clen = 2;
    else if ((c0 & 0xF0) == 0xE0 && p[1] && p[2]) clen = 3;
    else if ((c0 & 0xF8) == 0xF0 && p[1] && p[2] && p[3]) clen = 4;
    if (n + (size_t)clen >= out_n) break;
    memcpy(out + n, p, clen);
    n += (size_t)clen;
    p += clen;
    count++;
  }
  out[n] = '\0';
}

static void dropLastUtf8(char* s) {
  if (!s || !s[0]) return;
  size_t n = strlen(s);
  size_t i = 0;
  size_t last = 0;
  while (i < n) {
    last = i;
    unsigned char c0 = (unsigned char)s[i];
    int clen = 1;
    if ((c0 & 0xE0) == 0xC0) clen = 2;
    else if ((c0 & 0xF0) == 0xE0) clen = 3;
    else if ((c0 & 0xF8) == 0xF0) clen = 4;
    if (i + (size_t)clen > n) break;
    i += (size_t)clen;
  }
  s[last] = '\0';
}

static void drawReviewLine(Adafruit_GFX& gfx, const WordEntry& e,
                           int16_t right, int16_t baseline, int16_t max_w) {
  if (!e.word[0] || max_w <= 0) return;
  char mean[32];
  truncateUtf8Chars(e.has_meaning ? e.meaning : "", 6, mean, sizeof(mean));
  g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
  g_cn_font.setColor(GxEPD_BLACK);
  gfx.setTextSize(2);
  gfx.setTextColor(GxEPD_BLACK);
  int16_t x1, y1;
  uint16_t ww = 0, wh = 0;
  gfx.getTextBounds(e.word, 0, 0, &x1, &y1, &ww, &wh);
  const int16_t gap = 6;
  int16_t mw = mean[0] ? (int16_t)g_cn_font.textWidth(mean) : 0;
  while (mean[0] && (int16_t)ww + gap + mw > max_w) {
    dropLastUtf8(mean);
    mw = mean[0] ? (int16_t)g_cn_font.textWidth(mean) : 0;
  }
  int16_t total = (int16_t)ww + (mean[0] ? gap + mw : 0);
  int16_t x = right - total;
  gfx.setCursor(x, baseline - 16);
  gfx.print(e.word);
  if (mean[0]) g_cn_font.drawText(x + (int16_t)ww + gap, baseline, mean);
  gfx.setTextSize(1);
}

void drawMemoModule(Adafruit_GFX& gfx, const MemoModuleData& data,
                    const WordModuleData* words,
                    int16_t x, int16_t y, int16_t w, int16_t h) {
  (void)h;
  g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
  g_cn_font.setColor(GxEPD_BLACK);
  gfx.drawFastHLine(x, y, w, GxEPD_BLACK);

  const int16_t left_w = w * 44 / 100;
  if (data.has_content && data.text[0]) {
    drawZhCentered(x + 16, y + 22, left_w - 24, data.text, 2, false);
  }

  if (words == nullptr) return;
  const int16_t right = x + w - 16;
  const int16_t max_w = w - left_w - 16;
  int row = 0;
  for (uint8_t i = 2; i < words->count && i < kMaxWordItems && row < 2; ++i) {
    const int16_t baseline = y + 22 + row * 22;
    drawReviewLine(gfx, words->items[i], right, baseline, max_w);
    row++;
  }
  g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);
  g_cn_font.setColor(GxEPD_BLACK);
}

// 绘制图片模块（双平面 raw 位图，MSB 优先）。
// 契约 §6：黑平面 bit=1 为黑、红平面 bit=1 为红、两平面均 0 为白（不画）。
void drawImageModule(Adafruit_GFX& gfx, const uint8_t* black, const uint8_t* red,
                     int16_t img_w, int16_t img_h,
                     int16_t x, int16_t y, int16_t w, int16_t h) {
  if (black == nullptr || red == nullptr || img_w <= 0 || img_h <= 0) return;
  int16_t rowBytes = (img_w + 7) / 8;
  int16_t dw = (w < img_w) ? w : img_w;
  int16_t dh = (h < img_h) ? h : img_h;
  for (int16_t py = 0; py < dh; py++) {
    for (int16_t px = 0; px < dw; px++) {
      int byteIdx = py * rowBytes + px / 8;
      int bit = 7 - (px % 8);
      uint8_t mask = (uint8_t)(1 << bit);
      bool isBlack = (black[byteIdx] & mask) != 0;
      bool isRed = (red[byteIdx] & mask) != 0;
      if (isBlack) {
        gfx.drawPixel(x + px, y + py, GxEPD_BLACK);
      } else if (isRed) {
        gfx.drawPixel(x + px, y + py, GxEPD_RED);
      }
      // 白色：不画（底为白）
    }
  }
}

} // namespace epd
