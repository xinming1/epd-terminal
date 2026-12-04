// ============================================================
// status_pages —— UI 状态页渲染（T18）
//
// 职责：9 种状态页（首次开机引导/配网中/加载中/WiFi 断开/服务端不可达/
//       数据获取失败/低电量/OTA 升级中/屏幕休眠）的静态图标+文字绘制，
//       以及空/超长数据的显示规则落地。
//
// 设计依据：SDS §9.1（状态页表）、§9.2（空/截断规则）。
//
// 约束：状态页无动画（纯静态绘制）；复用 T16 的 cn_font_bridge 中文桥接。
// ============================================================
#ifndef STATUS_PAGES_H
#define STATUS_PAGES_H

#include <Arduino.h>
#include <GxEPD2_3C.h>
#include "../pins.h"
#include "cn_font_bridge.h"

namespace epd {

// 状态页枚举（对应 SDS §9.1 表）
enum class StatusPage : uint8_t {
  FirstBoot = 0,      // 首次开机引导
  Configuring = 1,    // 配网中
  Loading = 2,        // 加载中
  WifiDisconnected = 3, // WiFi 断开
  ServerUnreachable = 4, // 服务端不可达
  DataFetchFailed = 5,   // 数据获取失败
  LowBattery = 6,        // 低电量
  OtaUpdating = 7,       // OTA 升级中
  ScreenSleep = 8,       // 屏幕休眠
};

// 状态判定优先级（SDS §9.2 风险提示，明确优先级）：
//   OTA 升级中 > 低电量 > 首次开机引导 > 配网中 > WiFi 断开 >
//   服务端不可达 > 数据获取失败 > 加载中 > 屏幕休眠

// 绘制状态页（静态图标 + 文字）。
// detail：附加说明文字（如热点名、重试提示），可为空。
void drawStatusPage(Adafruit_GFX& gfx, StatusPage status, const char* detail = nullptr);

// 低电量红色电池角标（像素可断言：红色）
void drawLowBatteryBadge(Adafruit_GFX& gfx, int16_t x, int16_t y, int16_t size);

// WiFi 断开角标（时间栏加 ×）
void drawWifiDisconnectedBadge(Adafruit_GFX& gfx, int16_t x, int16_t y, int16_t size);

} // namespace epd

#endif // STATUS_PAGES_H
