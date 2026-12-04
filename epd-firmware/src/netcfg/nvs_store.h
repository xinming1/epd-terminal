// ============================================================
// nvs_store —— NVS 配置持久化（T14）
//
// 持久化项（SDS §3.3）：
//   - server_url：服务端地址（http://ip:port）
//   - wifi_ssid / wifi_pass：WiFi 凭据
//   - device_id：设备 UUID
//   - device_token：设备 token（鉴权，Bearer）
// ============================================================
#ifndef NVS_STORE_H
#define NVS_STORE_H

#include <Arduino.h>
#include <Preferences.h>

namespace epd {

// 设备配置结构（内存态）
struct DeviceConfig {
  char server_url[128] = {0};
  char wifi_ssid[64] = {0};
  char wifi_pass[64] = {0};
  char device_id[64] = {0};
  char device_token[64] = {0};
  char fw_version[32] = {0};  // 当前固件版本（OTA 比对用）

  // 是否已完成配网（有 server_url 且非空）
  bool hasServerUrl() const { return server_url[0] != '\0'; }
  // 是否有设备 token（已注册）
  bool hasToken() const { return device_token[0] != '\0'; }
};

// NVS 存取封装
class NvsStore {
 public:
  // 命名空间
  static constexpr const char* kNamespace = "epd-config";

  // 读取全部配置到 out，返回是否成功
  bool load(DeviceConfig& out);

  // 保存全部配置
  bool save(const DeviceConfig& cfg);

  // 清空配置（恢复出厂）
  bool clear();

  // 便捷：仅保存服务端地址
  bool saveServerUrl(const char* url);
  // 便捷：仅保存 WiFi 凭据
  bool saveWifi(const char* ssid, const char* pass);
  // 便捷：仅保存 device_id + token（注册结果）
  bool saveToken(const char* device_id, const char* token);

  // 便捷：仅保存固件版本（OTA 完成后记录）
  bool saveFwVersion(const char* version);

  // 记录一次针对该哈希的升级尝试（下载失败或即将重启都计一次）。
  // 哈希变化时重新从 1 计数。
  void noteOtaAttempt(const char* sha, const char* version);
  // 同一哈希已失败或未确认满 3 次则暂停，直到发布哈希变化。
  bool otaPaused(const char* sha);
  // 新固件确认有效后清零尝试次数。
  void clearOtaAttempts();
  // 读取最近一次尝试的版本标签（成功上报用）。
  bool loadOtaVersion(char* out, size_t cap);
};

} // namespace epd

#endif // NVS_STORE_H
