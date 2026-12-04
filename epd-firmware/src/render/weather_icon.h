// ============================================================
// weather_icon —— 矢量天气图标（T16）
//
// 职责：按和风天气 code 绘制 8~10 种矢量图标（实心填充），
//       未知 code 回退「云朵」。
//
// 设计依据：UI 稿（太阳=红、云朵=黑、雨线=黑）、SDS §6.2a（天气图标表）。
//
// 颜色约定（三色墨水屏）：
//   - 太阳：GxEPD_RED（红）
//   - 云朵/雨/雪/雾：GxEPD_BLACK（黑）
//   - 背景：GxEPD_WHITE（不绘制）
//
// 和风天气 code 映射（详见 api-contract.md weather.code）：
//   100 晴、101~103 多云、104 阴、300~311 阵雨/小雨、302~304 大雨、
//   400~407 雪、501~509 雾/霾、310 雷阵雨。
// ============================================================
#ifndef WEATHER_ICON_H
#define WEATHER_ICON_H

#include <Arduino.h>
#include <GxEPD2_3C.h>

namespace epd {

// 天气图标枚举（内部规范化，与和风 code 解耦）
enum class WeatherIconType : uint8_t {
  Sunny = 0,        // 晴
  Cloudy = 1,       // 多云
  Overcast = 2,     // 阴
  LightRain = 3,    // 小雨/阵雨
  HeavyRain = 4,    // 大雨
  Thunderstorm = 5, // 雷阵雨
  Snow = 6,         // 雪
  Fog = 7,          // 雾/霾
  Unknown = 8,      // 未知（回退云朵）
};

// 和风天气 code → 内部图标类型（未知返回 Unknown）
WeatherIconType weatherCodeToType(int code);

// 绘制天气图标到 GFX（在 (x,y) 处绘制 size×size 的图标）
// gfx：Adafruit GFX 显示对象（GxEPD2 底层）
// x/y：图标左上角坐标；size：图标边长（像素，建议 ≥ 20）
void drawWeatherIcon(Adafruit_GFX& gfx, WeatherIconType type,
                     int16_t x, int16_t y, int16_t size);

// 主界面用的线稿图标：只描边，不填充，不用红色。
void drawWeatherStroke(Adafruit_GFX& gfx, WeatherIconType type,
                       int16_t x, int16_t y, int16_t size);

} // namespace epd

#endif // WEATHER_ICON_H
