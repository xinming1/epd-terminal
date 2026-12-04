// ============================================================
// ota —— 固件 OTA 客户端（T17）
//
// 职责：从心跳响应发现新固件 → 分片下载（4KB）→ SHA256 校验 →
//       写入 OTA 分区 → 重启切换 → 失败回滚 → 结果上报。
//
// 设计依据：SDS §2、docs/ota-flow.md、T09 服务端契约。
//
// 契约要点（与 ota-flow.md 一致）：
//   - 分片：GET /api/v1/device/firmware/part?version=&offset=&len=4096
//   - 校验：SHA-256（服务端下发 sha256，本地计算比对）
//   - 写入：Arduino Update 库（写 OTA 分区）
//   - 上报：POST /api/v1/device/firmware/result
//           stage ∈ {download, verify, write, reboot, success, failed}
//
// 关键约束：
//   - 无 PSRAM，分片缓冲 4KB，勿一次性读整固件
//   - 低电量禁止 OTA（防变砖）
// ============================================================
#ifndef OTA_H
#define OTA_H

#include <Arduino.h>
#include <HTTPClient.h>
#include "src/netcfg/nvs_store.h"

namespace epd {

// 固件信息（心跳响应 firmware 字段，内存态）
struct FirmwareInfo {
  bool available;         // 是否有可用固件
  char version[32];       // 版本号，如 "1.2.0"
  size_t size;            // 固件大小（字节）
  char sha256[65];        // SHA-256（64 位十六进制 + '\0'）
  bool forced;            // 是否强制升级
};

// OTA 升级阶段（对应上报 stage）
enum class OtaStage : uint8_t {
  Download = 0,  // 下载中
  Verify = 1,    // 校验中
  Write = 2,     // 写入中
  Reboot = 3,    // 重启
  Success = 4,   // 成功
  Failed = 5,    // 失败
};

// OTA 客户端
class OtaClient {
 public:
  OtaClient() = default;

  // 执行一次完整 OTA 流程（阻塞，屏幕保持旧画面）。
  // voltage 为 readBatteryVoltage() 的结果：低于 2.5V 视为未接电池并允许，
  // 2.5–3.3V 拒绝，不低于 3.3V 允许。
  // 返回 true 表示成功（已写入并准备重启），false 表示失败。
  // 失败原因写入 out_error（可选）。
  bool performUpdate(const DeviceConfig& cfg, const FirmwareInfo& fw,
                     float voltage, String* out_error = nullptr);

  // 上报升级结果（stage + 可选错误）
  // 返回 true 表示上报成功（HTTP 200）
  bool reportResult(const DeviceConfig& cfg, const char* version,
                    OtaStage stage, const char* error = "");

 private:
  // 分片下载 + 边下边写 OTA + 边算 SHA256
  // 返回 true 成功（已写入完整固件），false 失败
  bool downloadAndWrite(const DeviceConfig& cfg, const FirmwareInfo& fw,
                        String* out_error);

  // 上报（内部复用）
  bool postResult(const DeviceConfig& cfg, const char* version,
                  const char* stage_str, const char* error);

  static const size_t kChunkSize = 4096; // 分片大小 4KB
};

// 对当前运行槽镜像（image_len 字节，含尾部哈希）计算 SHA-256，
// 与服务端对整个 .bin 文件的哈希一致。成功时 out_hex 为 64 位小写十六进制。
bool runningImageSha256(char out_hex[65]);

// 若当前槽处于待确认状态，则标为有效并取消回滚。
// 调用方需已推迟 verifyRollbackLater()，并在显示初始化成功之后调用。
bool confirmPendingImage();

} // namespace epd

#endif // OTA_H
