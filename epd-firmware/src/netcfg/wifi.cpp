// ============================================================
// wifi 实现
// ============================================================
#include "wifi.h"

namespace epd {

bool WifiManager::connect(const char* ssid, const char* pass, uint32_t timeout_ms) {
  state_ = WifiState::Connecting;
  WiFi.mode(WIFI_STA);
  WiFi.setAutoReconnect(true);
  WiFi.begin(ssid, pass);

  uint32_t start = millis();
  while (WiFi.status() != WL_CONNECTED) {
    if (millis() - start > timeout_ms) {
      state_ = WifiState::Disconnected;
      return false;
    }
    delay(100);
  }
  state_ = WifiState::Connected;
  Serial.printf("[wifi] 已连接 %s, IP=%s\n", ssid, WiFi.localIP().toString().c_str());
  return true;
}

bool WifiManager::connectFromConfig(const DeviceConfig& cfg, uint32_t timeout_ms) {
  if (cfg.wifi_ssid[0] == '\0') return false;
  return connect(cfg.wifi_ssid, cfg.wifi_pass, timeout_ms);
}

bool WifiManager::checkConnection() {
  bool ok = (WiFi.status() == WL_CONNECTED);
  if (!ok) {
    state_ = WifiState::Disconnected;
  } else {
    state_ = WifiState::Connected;
  }
  return ok;
}

void WifiManager::disconnect() {
  // 关掉自动重连，否则 connect() 里打开的 setAutoReconnect 会把射频拉起来。
  WiFi.setAutoReconnect(false);
  WiFi.disconnect(true);
  WiFi.mode(WIFI_OFF);
  state_ = WifiState::Disconnected;
}

} // namespace epd
