// ============================================================
// status_pages 实现
// ============================================================
#include "status_pages.h"

namespace epd {

// —— 内部：绘制居中的图标 + 文字 ——
// 简单静态绘制：图标（矢量，黑/红）+ 主文案（黑）+ 副文案（黑）。
// 无动画。

// 绘制电池图标（可指定颜色，低电量用红色）
void drawLowBatteryBadge(Adafruit_GFX& gfx, int16_t x, int16_t y, int16_t size) {
  // 电池外壳（黑）+ 电量条（红，低电量警示）
  int16_t w = size;
  int16_t h = size / 2;
  // 外壳
  gfx.drawRect(x, y, w, h, GxEPD_BLACK);
  // 正极触点
  gfx.fillRect(x + w, y + h / 4, size / 6, h / 2, GxEPD_BLACK);
  // 电量条（红色，低电量只有底部一小段）
  gfx.fillRect(x + 2, y + h - (h * 2 / 3), w - 4, h * 2 / 3, GxEPD_RED);
}

// WiFi 断开角标（WiFi 图标加 ×）
void drawWifiDisconnectedBadge(Adafruit_GFX& gfx, int16_t x, int16_t y, int16_t size) {
  // 简化 WiFi 图标（三层弧线）+ 红色 ×
  int16_t cx = x + size / 2;
  int16_t cy = y + size / 2;
  // 三层弧（用 fillCircle 挖空近似，这里简化用三条横弧）
  gfx.fillCircle(cx, cy, size / 2, GxEPD_BLACK);
  gfx.fillCircle(cx, cy, size / 2 - size / 8, GxEPD_WHITE);
  gfx.fillCircle(cx, cy, size / 4, GxEPD_BLACK);
  gfx.fillCircle(cx, cy, size / 4 - size / 12, GxEPD_WHITE);
  // 红 × 覆盖
  int16_t r = size / 2;
  gfx.drawLine(cx - r, cy - r, cx + r, cy + r, GxEPD_RED);
  gfx.drawLine(cx - r, cy + r, cx + r, cy - r, GxEPD_RED);
}

// 绘制状态页主入口
void drawStatusPage(Adafruit_GFX& gfx, StatusPage status, const char* detail) {
  int16_t cx = EPD_WIDTH / 2;
  int16_t cy = EPD_HEIGHT / 2;

  // 主文案（黑色，中文桥接）
  const char* title = "";
  const char* sub = detail ? detail : "";

  switch (status) {
    case StatusPage::FirstBoot:
      title = "请连接热点完成配网";
      break;
    case StatusPage::Configuring:
      title = "配网模式";
      if (sub[0] == '\0') sub = "请访问 192.168.4.1";
      break;
    case StatusPage::Loading:
      title = "加载中…";
      break;
    case StatusPage::WifiDisconnected:
      title = "WiFi 已断开";
      drawWifiDisconnectedBadge(gfx, cx - 20, cy - 80, 40);
      break;
    case StatusPage::ServerUnreachable:
      title = "无法连接服务端";
      if (sub[0] == '\0') sub = "正在重试…";
      break;
    case StatusPage::DataFetchFailed:
      title = "数据获取失败";
      if (sub[0] == '\0') sub = "天气暂不可用";
      break;
    case StatusPage::LowBattery:
      title = "电量不足";
      drawLowBatteryBadge(gfx, cx - 25, cy - 90, 50);
      break;
    case StatusPage::OtaUpdating:
      title = "固件升级中";
      if (sub[0] == '\0') sub = "请勿断电";
      break;
    case StatusPage::ScreenSleep:
      title = "屏幕休眠";
      break;
  }

  // 绘制主文案（居中，中文桥接，黑色）
  g_cn_font.setColor(GxEPD_BLACK);
  uint16_t tw = g_cn_font.textWidth(title);
  g_cn_font.drawText(cx - tw / 2, cy, title);

  // 绘制副文案（如有，黑色，较小位置）
  if (sub[0] != '\0') {
    g_cn_font.setColor(GxEPD_BLACK);
    uint16_t sw = g_cn_font.textWidth(sub);
    g_cn_font.drawText(cx - sw / 2, cy + 24, sub);
  }
}

} // namespace epd
