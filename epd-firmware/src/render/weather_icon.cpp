// ============================================================
// weather_icon 实现（矢量图标绘制）
// ============================================================
#include "weather_icon.h"

namespace epd {

WeatherIconType weatherCodeToType(int code) {
  // 晴
  if (code == 100) return WeatherIconType::Sunny;
  // 多云/少云/晴间多云
  if (code >= 101 && code <= 103) return WeatherIconType::Cloudy;
  // 阴
  if (code == 104) return WeatherIconType::Overcast;
  // 雷阵雨/强雷阵雨/雷阵雨伴有冰雹
  if (code == 302 || code == 303 || code == 304) return WeatherIconType::Thunderstorm;
  // 大雨/暴雨/极端降雨/大到暴雨
  if (code == 307 || code == 308 || code == 310 || code == 311 || code == 312 ||
      code == 316 || code == 317 || code == 318) return WeatherIconType::HeavyRain;
  // 其余降水（小雨/中雨/阵雨/毛毛雨/冻雨/雨）
  if (code >= 300 && code <= 318) return WeatherIconType::LightRain;
  if (code == 350 || code == 351 || code == 399) return WeatherIconType::LightRain;
  // 雪（含雨夹雪/阵雪）
  if (code >= 400 && code <= 407) return WeatherIconType::Snow;
  // 雾/霾/沙尘
  if (code >= 501 && code <= 509) return WeatherIconType::Fog;
  return WeatherIconType::Unknown;
}

// 绘制实心圆（用 fillCircle）
static void drawSun(Adafruit_GFX& gfx, int16_t cx, int16_t cy, int16_t r, uint16_t color) {
  gfx.fillCircle(cx, cy, r, color);
  // 光线：8 条短线
  int16_t r1 = r + 2;
  int16_t r2 = r + 5;
  for (int i = 0; i < 8; ++i) {
    float ang = i * (PI / 4.0);
    int16_t x1 = cx + (int16_t)(r1 * cos(ang));
    int16_t y1 = cy + (int16_t)(r1 * sin(ang));
    int16_t x2 = cx + (int16_t)(r2 * cos(ang));
    int16_t y2 = cy + (int16_t)(r2 * sin(ang));
    gfx.drawLine(x1, y1, x2, y2, color);
  }
}

// 绘制云朵（多个实心圆叠加）
static void drawCloud(Adafruit_GFX& gfx, int16_t cx, int16_t cy, int16_t s, uint16_t color) {
  int16_t r1 = s * 0.30;
  int16_t r2 = s * 0.38;
  int16_t r3 = s * 0.42;
  gfx.fillCircle(cx - s * 0.25, cy + s * 0.05, r1, color);
  gfx.fillCircle(cx + s * 0.05, cy - s * 0.10, r2, color);
  gfx.fillCircle(cx + s * 0.28, cy + s * 0.08, r1, color);
  // 底部填平
  gfx.fillRect(cx - s * 0.35, cy, s * 0.70, s * 0.30, color);
}

// 绘制雨滴（竖线）
static void drawRainDrops(Adafruit_GFX& gfx, int16_t cx, int16_t cy, int16_t s, uint16_t color) {
  int16_t l = s * 0.22;
  gfx.drawLine(cx - s * 0.20, cy + s * 0.10, cx - s * 0.20 - s * 0.10, cy + s * 0.10 + l, color);
  gfx.drawLine(cx + s * 0.00, cy + s * 0.15, cx + s * 0.00 - s * 0.10, cy + s * 0.15 + l, color);
  gfx.drawLine(cx + s * 0.20, cy + s * 0.10, cx + s * 0.20 - s * 0.10, cy + s * 0.10 + l, color);
}

// 绘制闪电
static void drawLightning(Adafruit_GFX& gfx, int16_t cx, int16_t cy, int16_t s, uint16_t color) {
  // 简单折线闪电
  gfx.fillTriangle(cx - s * 0.05, cy - s * 0.20,
                   cx - s * 0.20, cy + s * 0.15,
                   cx + s * 0.02, cy + s * 0.15, color);
  gfx.fillTriangle(cx + s * 0.05, cy - s * 0.20,
                   cx - s * 0.02, cy - s * 0.05,
                   cx + s * 0.20, cy + s * 0.15, color);
}

// 绘制雪（星号点）
static void drawSnow(Adafruit_GFX& gfx, int16_t cx, int16_t cy, int16_t s, uint16_t color) {
  int16_t r = s * 0.08;
  gfx.fillCircle(cx - s * 0.20, cy + s * 0.15, r, color);
  gfx.fillCircle(cx + s * 0.00, cy + s * 0.22, r, color);
  gfx.fillCircle(cx + s * 0.20, cy + s * 0.15, r, color);
}

// 绘制雾（横线）
static void drawFog(Adafruit_GFX& gfx, int16_t cx, int16_t cy, int16_t s, uint16_t color) {
  gfx.drawLine(cx - s * 0.30, cy + s * 0.05, cx + s * 0.30, cy + s * 0.05, color);
  gfx.drawLine(cx - s * 0.30, cy + s * 0.20, cx + s * 0.30, cy + s * 0.20, color);
  gfx.drawLine(cx - s * 0.20, cy + s * 0.35, cx + s * 0.20, cy + s * 0.35, color);
}

void drawWeatherIcon(Adafruit_GFX& gfx, WeatherIconType type,
                     int16_t x, int16_t y, int16_t size) {
  int16_t cx = x + size / 2;
  int16_t cy = y + size / 2;

  switch (type) {
    case WeatherIconType::Sunny:
      drawSun(gfx, cx, cy, size * 0.22, GxEPD_RED);
      break;
    case WeatherIconType::Cloudy:
      // 多云：小太阳 + 云
      gfx.fillCircle(cx - size * 0.15, cy - size * 0.10, size * 0.16, GxEPD_RED);
      drawCloud(gfx, cx + size * 0.10, cy + size * 0.05, size, GxEPD_BLACK);
      break;
    case WeatherIconType::Overcast:
      // 阴：两朵云
      drawCloud(gfx, cx - size * 0.12, cy, size * 0.7, GxEPD_BLACK);
      drawCloud(gfx, cx + size * 0.15, cy + size * 0.08, size * 0.6, GxEPD_BLACK);
      break;
    case WeatherIconType::LightRain:
      drawCloud(gfx, cx, cy - size * 0.10, size, GxEPD_BLACK);
      drawRainDrops(gfx, cx, cy, size, GxEPD_BLACK);
      break;
    case WeatherIconType::HeavyRain:
      drawCloud(gfx, cx, cy - size * 0.12, size, GxEPD_BLACK);
      // 更密的雨
      gfx.drawLine(cx - size * 0.25, cy, cx - size * 0.35, cy + size * 0.20, GxEPD_BLACK);
      gfx.drawLine(cx - size * 0.05, cy + size * 0.05, cx - size * 0.15, cy + size * 0.25, GxEPD_BLACK);
      gfx.drawLine(cx + size * 0.15, cy, cx + size * 0.05, cy + size * 0.20, GxEPD_BLACK);
      gfx.drawLine(cx + size * 0.30, cy + size * 0.05, cx + size * 0.20, cy + size * 0.25, GxEPD_BLACK);
      break;
    case WeatherIconType::Thunderstorm:
      drawCloud(gfx, cx, cy - size * 0.15, size, GxEPD_BLACK);
      drawLightning(gfx, cx, cy + size * 0.05, size, GxEPD_RED);
      break;
    case WeatherIconType::Snow:
      drawCloud(gfx, cx, cy - size * 0.10, size, GxEPD_BLACK);
      drawSnow(gfx, cx, cy, size, GxEPD_BLACK);
      break;
    case WeatherIconType::Fog:
      drawCloud(gfx, cx, cy - size * 0.15, size * 0.8, GxEPD_BLACK);
      drawFog(gfx, cx, cy + size * 0.05, size, GxEPD_BLACK);
      break;
    case WeatherIconType::Unknown:
    default:
      // 未知：回退云朵
      drawCloud(gfx, cx, cy, size, GxEPD_BLACK);
      break;
  }
}

static void strokeCloud(Adafruit_GFX& gfx, int16_t cx, int16_t cy, int16_t s) {
  gfx.drawCircle(cx - s / 5, cy, s / 5, GxEPD_BLACK);
  gfx.drawCircle(cx, cy - s / 10, s / 4, GxEPD_BLACK);
  gfx.drawCircle(cx + s / 5, cy, s / 5, GxEPD_BLACK);
  gfx.drawFastHLine(cx - s / 3, cy + s / 6, (s * 2) / 3, GxEPD_BLACK);
}

void drawWeatherStroke(Adafruit_GFX& gfx, WeatherIconType type,
                       int16_t x, int16_t y, int16_t size) {
  int16_t cx = x + size / 2;
  int16_t cy = y + size / 2;
  const int16_t s = size;
  switch (type) {
    case WeatherIconType::Sunny: {
      gfx.drawCircle(cx, cy, s / 6, GxEPD_BLACK);
      const int8_t dir[8][2] = {
          {1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}, {-1, -1}, {0, -1}, {1, -1},
      };
      for (int i = 0; i < 8; ++i) {
        int16_t inner = s / 6 + 2;
        int16_t outer = s / 3;
        gfx.drawLine(cx + dir[i][0] * inner, cy + dir[i][1] * inner,
                     cx + dir[i][0] * outer, cy + dir[i][1] * outer, GxEPD_BLACK);
      }
      break;
    }
    case WeatherIconType::Cloudy:
      gfx.drawCircle(cx - s / 5, cy - s / 5, s / 8, GxEPD_BLACK);
      strokeCloud(gfx, cx + s / 10, cy + s / 10, s);
      break;
    case WeatherIconType::Overcast:
      strokeCloud(gfx, cx - s / 8, cy - s / 10, (s * 2) / 3);
      strokeCloud(gfx, cx + s / 6, cy + s / 8, (s * 2) / 3);
      break;
    case WeatherIconType::LightRain:
    case WeatherIconType::HeavyRain:
      strokeCloud(gfx, cx, cy - s / 8, s);
      gfx.drawLine(cx - s / 4, cy + s / 8, cx - s / 3, cy + s / 3, GxEPD_BLACK);
      gfx.drawLine(cx, cy + s / 10, cx - s / 10, cy + s / 3, GxEPD_BLACK);
      gfx.drawLine(cx + s / 4, cy + s / 8, cx + s / 6, cy + s / 3, GxEPD_BLACK);
      break;
    case WeatherIconType::Thunderstorm:
      strokeCloud(gfx, cx, cy - s / 6, s);
      gfx.drawLine(cx + 1, cy, cx - s / 8, cy + s / 5, GxEPD_BLACK);
      gfx.drawLine(cx - s / 8, cy + s / 5, cx + s / 10, cy + s / 5, GxEPD_BLACK);
      gfx.drawLine(cx + s / 10, cy + s / 5, cx - 1, cy + s / 3, GxEPD_BLACK);
      break;
    case WeatherIconType::Snow:
      strokeCloud(gfx, cx, cy - s / 8, s);
      gfx.drawLine(cx, cy + 2, cx, cy + s / 4, GxEPD_BLACK);
      gfx.drawLine(cx - s / 10, cy + s / 8, cx + s / 10, cy + s / 5, GxEPD_BLACK);
      break;
    case WeatherIconType::Fog:
    case WeatherIconType::Unknown:
    default:
      gfx.drawFastHLine(cx - s / 3, cy - s / 8, (s * 2) / 3, GxEPD_BLACK);
      gfx.drawFastHLine(cx - s / 3, cy, (s * 2) / 3, GxEPD_BLACK);
      gfx.drawFastHLine(cx - s / 4, cy + s / 8, s / 2, GxEPD_BLACK);
      break;
  }
}

} // namespace epd
