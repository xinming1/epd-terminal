// ============================================================
// nvs_store 实现
// ============================================================
#include "nvs_store.h"
#include <strings.h>

namespace epd {

// key 名
static const char* KEY_SERVER_URL = "server_url";
static const char* KEY_WIFI_SSID = "wifi_ssid";
static const char* KEY_WIFI_PASS = "wifi_pass";
static const char* KEY_DEVICE_ID = "device_id";
static const char* KEY_DEVICE_TOKEN = "device_token";
static const char* KEY_FW_VERSION = "fw_version";

bool NvsStore::load(DeviceConfig& out) {
  Preferences prefs;
  if (!prefs.begin(kNamespace, true)) return false; // 只读打开
  bool ok = prefs.isKey(KEY_SERVER_URL);
  prefs.getString(KEY_SERVER_URL, out.server_url, sizeof(out.server_url));
  prefs.getString(KEY_WIFI_SSID, out.wifi_ssid, sizeof(out.wifi_ssid));
  prefs.getString(KEY_WIFI_PASS, out.wifi_pass, sizeof(out.wifi_pass));
  prefs.getString(KEY_DEVICE_ID, out.device_id, sizeof(out.device_id));
  prefs.getString(KEY_DEVICE_TOKEN, out.device_token, sizeof(out.device_token));
  prefs.getString(KEY_FW_VERSION, out.fw_version, sizeof(out.fw_version));
  prefs.end();
  return ok;
}

bool NvsStore::save(const DeviceConfig& cfg) {
  Preferences prefs;
  if (!prefs.begin(kNamespace, false)) return false; // 读写打开
  prefs.putString(KEY_SERVER_URL, cfg.server_url);
  prefs.putString(KEY_WIFI_SSID, cfg.wifi_ssid);
  prefs.putString(KEY_WIFI_PASS, cfg.wifi_pass);
  prefs.putString(KEY_DEVICE_ID, cfg.device_id);
  prefs.putString(KEY_DEVICE_TOKEN, cfg.device_token);
  prefs.putString(KEY_FW_VERSION, cfg.fw_version);
  prefs.end();
  return true;
}

bool NvsStore::clear() {
  Preferences prefs;
  if (!prefs.begin(kNamespace, false)) return false;
  prefs.clear();
  prefs.end();
  return true;
}

bool NvsStore::saveServerUrl(const char* url) {
  Preferences prefs;
  if (!prefs.begin(kNamespace, false)) return false;
  prefs.putString(KEY_SERVER_URL, url);
  prefs.end();
  return true;
}

bool NvsStore::saveWifi(const char* ssid, const char* pass) {
  Preferences prefs;
  if (!prefs.begin(kNamespace, false)) return false;
  prefs.putString(KEY_WIFI_SSID, ssid);
  prefs.putString(KEY_WIFI_PASS, pass);
  prefs.end();
  return true;
}

bool NvsStore::saveToken(const char* device_id, const char* token) {
  Preferences prefs;
  if (!prefs.begin(kNamespace, false)) return false;
  prefs.putString(KEY_DEVICE_ID, device_id);
  prefs.putString(KEY_DEVICE_TOKEN, token);
  prefs.end();
  return true;
}

bool NvsStore::saveFwVersion(const char* version) {
  Preferences prefs;
  if (!prefs.begin(kNamespace, false)) return false;
  prefs.putString(KEY_FW_VERSION, version);
  prefs.end();
  return true;
}

void NvsStore::noteOtaAttempt(const char* sha, const char* version) {
  if (sha == nullptr || sha[0] == '\0') return;
  Preferences prefs;
  if (!prefs.begin(kNamespace, false)) return;
  char prev[65] = {0};
  prefs.getString("ota_sha", prev, sizeof(prev));
  uint32_t n = prefs.getUInt("ota_try", 0);
  if (strcasecmp(prev, sha) != 0) n = 0;
  if (n < 255) n++;
  prefs.putString("ota_sha", sha);
  prefs.putString("ota_ver", version ? version : "");
  prefs.putUInt("ota_try", n);
  prefs.end();
}

bool NvsStore::otaPaused(const char* sha) {
  if (sha == nullptr || sha[0] == '\0') return false;
  Preferences prefs;
  if (!prefs.begin(kNamespace, true)) return false;
  char prev[65] = {0};
  prefs.getString("ota_sha", prev, sizeof(prev));
  uint32_t n = prefs.getUInt("ota_try", 0);
  prefs.end();
  return strcasecmp(prev, sha) == 0 && n >= 3;
}

void NvsStore::clearOtaAttempts() {
  Preferences prefs;
  if (!prefs.begin(kNamespace, false)) return;
  prefs.putUInt("ota_try", 0);
  prefs.end();
}

bool NvsStore::loadOtaVersion(char* out, size_t cap) {
  if (out == nullptr || cap == 0) return false;
  out[0] = '\0';
  Preferences prefs;
  if (!prefs.begin(kNamespace, true)) return false;
  prefs.getString("ota_ver", out, cap);
  prefs.end();
  return out[0] != '\0';
}

} // namespace epd
