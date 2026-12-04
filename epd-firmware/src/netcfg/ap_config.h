// ============================================================
// ap_config —— AP 热点网页配网（T14）
//
// 职责：开启 AP 热点 `EPD-XXXX`，提供简易网页表单输入服务端地址 + WiFi 凭据，
//       提交后存 NVS（设计文档 §4.3：地址输入走 AP 网页配网）。
// ============================================================
#ifndef AP_CONFIG_H
#define AP_CONFIG_H

#include <Arduino.h>
#include <WiFi.h>
#include <WebServer.h>
#include "nvs_store.h"

namespace epd {

class ApConfig {
 public:
  // 启动 AP 热点 + Web 服务器
  // 返回热点名（EPD-XXXX）
  const char* start();

  // 处理一次 HTTP 请求（供主循环调用）
  void handleClient();

  // 是否收到配网提交（配网完成标记）
  bool isConfigured() const { return configured_; }

  // 停止 AP
  void stop();

 private:
  void handleRoot();
  void handleSave();
  void handleScan();  // GET /scan：返回附近 WiFi 列表（JSON）

  WebServer server_{80};
  bool configured_ = false;
  char ap_ssid_[32] = {0};
};

} // namespace epd

#endif // AP_CONFIG_H
