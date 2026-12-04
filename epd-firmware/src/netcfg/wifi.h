// ============================================================
// wifi —— WiFi 连接与重连（T14）
//
// 职责：连接 WiFi、失败重连、断连检测。
// 说明：配网用 ESP32 临时 AP 热点网页（见 ap_config）。
// ============================================================
#ifndef WIFI_H
#define WIFI_H

#include <Arduino.h>
#include <WiFi.h>
#include "nvs_store.h"

namespace epd {

// WiFi 连接状态
enum class WifiState : uint8_t {
  Disconnected = 0, // 未连接
  Connecting = 1,   // 连接中
  Connected = 2,    // 已连接
};

class WifiManager {
 public:
  // 连接指定 WiFi（阻塞直到成功或超时）
  // 返回 true 连接成功 / false 失败
  bool connect(const char* ssid, const char* pass, uint32_t timeout_ms = 15000);

  // 非阻塞：尝试用已存凭据连接（供主循环调用）
  bool connectFromConfig(const DeviceConfig& cfg, uint32_t timeout_ms = 15000);

  // 当前连接状态
  WifiState state() const { return state_; }

  // 是否已连接
  bool isConnected() const { return WiFi.status() == WL_CONNECTED; }

  // 断连检测（供主循环周期调用）
  bool checkConnection();

  // 断开并关闭射频（含自动重连）。不表示链路故障。
  void disconnect();

 private:
  WifiState state_ = WifiState::Disconnected;
};

} // namespace epd

#endif // WIFI_H
