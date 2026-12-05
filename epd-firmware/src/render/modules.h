// ============================================================
// modules —— 模块绘制（T16）
//
// 职责：绘制 time/word/memo 三大业务模块（调用折行 + 天气图标 + 中文桥接），
//       含空状态占位、红色高亮、超长词缩小字号适配。
//
// 设计依据：UI 稿第三/四部分（模块版式与字号）、SDS §9.2（空状态/截断）。
//
// 颜色约定（三色墨水屏）：
//   - 正文：GxEPD_BLACK
//   - 农历/天气温度/例句高亮词与翻译：GxEPD_RED
//   - 背景：GxEPD_WHITE
//
// 产品决策（2026-12-02 用户确认）：
//   超长单词不允许劈开。单个单词超宽 → fitToWidth 缩小字号整体展示；
//   句子行尾单词放不下 → 整体换行（由 text_wrap 折行引擎保证）。
// ============================================================
#ifndef MODULES_H
#define MODULES_H

#include <Arduino.h>
#include <GxEPD2_3C.h>
#include "../pins.h"
#include "text_wrap.h"
#include "weather_icon.h"
#include "cn_font_bridge.h"

namespace epd {

// —— 模块数据（内存态，从 state JSON 解析后填充；对应 T01 契约 modules[]）——

// 月历格子。label 是格子里的一行小字（农历、月初或假日）。
struct CalCell {
  uint8_t day;
  uint8_t flags;        // bit0 周末 bit1 今天 bit2 初一 bit3 节气/节日
  char label[22];
};

// 时间栏数据
struct TimeModuleData {
  char date[64];        // 公历日期，如 "2026-12-02 周三"
  char lunar[64];       // 农历，如 "农历十月廿二"
  char place[40];       // 城市，如 "南京 江苏省"；绘制成「江苏 南京」
  char weather_text[64];// 温度和现象，如 "23° 晴"
  int weather_code;     // 和风天气 code
  char clock[16];       // 时钟，如 "20:52"
  bool has_lunar;       // 是否显示农历（设置开关）
  bool has_weather;     // 是否显示天气
  bool disconnected;    // 网络/服务端已断开（顶部栏右侧显示断连提示）
  CalCell cells[31];
  uint8_t cell_count;
  uint8_t first_weekday; // 0=周日
  bool has_cells;
  char countdown_name[16];
  int16_t countdown_days;
  bool has_countdown;
};

// 单词模块最多保存的词条数（与服务端 maxWordItems 对应）
constexpr uint8_t kMaxWordItems = 5;

// 单个词条（新词或复习词，渲染时不区分）
struct WordEntry {
  char word[64];        // 单词
  char phonetic[64];    // 音标
  char meaning[128];    // 释义（中文）
  char example_en[256]; // 例句原文
  char example_zh[256]; // 例句翻译
  bool has_phonetic;
  bool has_meaning;
  bool has_example;
};

// 单词模块数据：一个有序词条列表（新词在前、复习词在后），从上到下依次排布。
// 放不下的词条整条不画（见 drawWordModule）。
struct WordModuleData {
  WordEntry items[kMaxWordItems];
  uint8_t count;        // 有效词条数
};

// 备忘模块数据
struct MemoModuleData {
  char title[32];       // 标题（默认"备忘"）
  char text[512];       // 备忘内容
  bool has_content;
};

// 图片模块数据（下载路径 + 是否有图）
struct ImageModuleData {
  char image_url[128];  // 下载路径（/api/v1/device/image/composed/xxx）
  bool has_image;       // 是否有图片
};

// —— 模块绘制接口 ——

// 绘制时间栏（顶部横条，y 为顶部坐标，height 为栏高）
void drawTimeModule(Adafruit_GFX& gfx, const TimeModuleData& data,
                    int16_t x, int16_t y, int16_t w, int16_t h);

// —— 时钟（锚点矩形右上角的 "HH:MM"，纯黑色，3 号字）——
// 全刷与黑白快速局刷共用同一套绘制代码，保证两者像素一致。
// 有单词模块时锚在词区；没有时退回时间栏。

// 时钟左边界 x（右对齐，右侧留 8px）
int16_t clockX(int16_t box_x, int16_t box_w);

// 在 (cx, cy)（文字左上角）用 3 号字绘制时钟
void drawClockText(Adafruit_GFX& gfx, uint16_t color, int16_t cx, int16_t cy,
                   const char* clock);

// 时钟左侧的电量符号：外壳 28×14，右缘距时钟左缘 12px，落在局刷矩形之外。
// percent 0–100。75/50/25/10 四档；低于 10 为空框且外框为红色。负值且未充电不画。
// charging 为真时画黑框加框内红色闪电，不填电量格（此时电压是插口电压）。
void drawBatteryBesideClock(Adafruit_GFX& gfx, int16_t clock_x, int16_t clock_y,
                            int percent, bool charging);

// 计算时钟局刷区域（x/w 已对齐到 8 的倍数，区域内只含黑色时钟文字）
void clockRegion(int16_t box_x, int16_t box_y, int16_t box_w, int16_t box_h,
                 int16_t* rx, int16_t* ry, int16_t* rw, int16_t* rh);

// 把时钟画到局刷画布：画布原点对应屏幕 (reg_x, reg_y)，颜色 1 = 黑
void drawClockInRegion(Adafruit_GFX& canvas, int16_t reg_x, int16_t reg_y,
                       int16_t box_x, int16_t box_y, int16_t box_w, int16_t box_h,
                       const char* clock);

// 绘制单词模块。默认画两张词卡（items[0]、items[1]）。
// side_by_side 为真时左右各半、中间竖短线（竖屏）。
// 为假时上下叠放（横屏）：按内容分高度，放得下就不缩小例句；
// 放不下时只把更高的那张例句降一档。分隔线画在两张卡的交界。
// 只有一张卡时用整块词区。缺省或解析失败按横屏。
// kUseWordCards 为 false 时回退到旧的列表绘制，忽略该参数。
void drawWordModule(Adafruit_GFX& gfx, const WordModuleData& data,
                    int16_t x, int16_t y, int16_t w, int16_t h,
                    bool side_by_side = false);

// 绘制底栏：左侧一句话（不写「备忘」），右侧 items[2]、items[3] 带短释义。全部黑色。
void drawMemoModule(Adafruit_GFX& gfx, const MemoModuleData& data,
                    const WordModuleData* words,
                    int16_t x, int16_t y, int16_t w, int16_t h);

// 绘制图片模块（双平面 raw 位图：黑/白平面 + 红/白平面，MSB 优先）。
// black/red 为位图字节；img_w/img_h 为位图像素尺寸；x/y/w/h 为模块目标区域。
void drawImageModule(Adafruit_GFX& gfx, const uint8_t* black, const uint8_t* red,
                     int16_t img_w, int16_t img_h,
                     int16_t x, int16_t y, int16_t w, int16_t h);

// —— fitToWidth：超长单词缩小字号整体展示 ——
// 从 max_size 逐级缩小字号（step 递减），直到单词宽度 <= max_width。
// 返回最终选用的字号（也即 Adafruit_GFX 的 textSize 整数倍，实际用 setTextSize）。
// 说明：单词（英文）用 Adafruit_GFX 默认字体（非中文），中文桥接用于中文文本。
uint8_t fitWordToWidth(Adafruit_GFX& gfx, const char* word,
                       uint16_t max_width, uint8_t max_size, uint8_t min_size);

} // namespace epd

#endif // MODULES_H
