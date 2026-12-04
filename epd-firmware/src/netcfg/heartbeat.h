// ============================================================
// heartbeat —— 心跳请求（T14）
//
// 职责：向服务端发心跳（POST /heartbeat 或 GET /version），
//       附 `Authorization: Bearer <token>`；处理 401/40401 → 待重新注册。
// ============================================================
#ifndef HEARTBEAT_H
#define HEARTBEAT_H

#include <Arduino.h>
#include <HTTPClient.h>
#include "nvs_store.h"

namespace epd {

// 心跳结果状态
enum class HeartbeatResult : uint8_t {
  Ok = 0,              // 成功
  Unauthorized = 1,    // 401 / 40401 → 待重新注册
  ServerUnreachable = 2, // 网络/服务端不可达
  Error = 3,           // 其他错误
};

// 心跳响应摘要（version + firmware），供主循环判断是否拉取/升级。
// firmware 字段独立声明，避免依赖 ota.h（解耦）。
struct HeartbeatResponse {
  int32_t version = -1;         // data.version（该设备刷新版本号）
  bool has_firmware = false;    // 是否有可用固件
  char fw_version[32] = {0};    // 固件版本号，如 "1.2.0"
  long fw_size = 0;             // 固件大小（字节）
  char fw_sha256[65] = {0};     // SHA-256（64 位十六进制 + '\0'）
  bool fw_forced = false;       // 是否强制升级
};

class HeartbeatClient {
 public:
  HeartbeatClient() = default;

  // 执行一次心跳（GET /version，附 token）
  // 返回结果状态；成功时 version 填入 out_version
  HeartbeatResult beat(const DeviceConfig& cfg, int32_t* out_version);

  // 上报状态心跳（POST /heartbeat，携带 rssi/battery/running_sha256），并解析响应中的
  // version 与 firmware 摘要。out 非空时填充。running_sha256 可为空。
  HeartbeatResult report(const DeviceConfig& cfg, int rssi, int battery,
                         const char* running_sha256, HeartbeatResponse* out = nullptr);

  // 设备注册（首次激活）：POST /device/register，用 MAC 注册拿 device_id + token。
  // 公开接口（无 Bearer），幂等（重复注册返回已有 token）。
  // 返回结果状态；成功时 device_id/token 填入 out 参数。
  HeartbeatResult registerDevice(const DeviceConfig& cfg, const char* mac,
                                 char* out_device_id, size_t id_cap,
                                 char* out_token, size_t token_cap);
};

} // namespace epd

#endif // HEARTBEAT_H
