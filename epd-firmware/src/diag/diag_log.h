// ============================================================
// 设备日志：RTC 环形缓冲，深睡和大多数复位后还在。
// 联网后由日志自己 POST /api/v1/device/logs，不塞进心跳报文。
// 只记重要事件（复位原因、显示/网络/升级失败、电量采样）。
// ============================================================
#ifndef DIAG_LOG_H
#define DIAG_LOG_H

#include <Arduino.h>

namespace epd {

enum class LogLevel : uint8_t {
  Info = 0,
  Warn = 1,
  Error = 2,
};

// 开机调用一次。RTC 无效时清空；非深睡唤醒会记一条复位原因。
void diagBegin();

// 时钟校准后调用。日志里的 epoch 用它，未校准则为 0。
void diagSetClock(uint32_t (*now_epoch)());

void diagNote(LogLevel level, const char* tag, const char* msg);
void diagNotef(LogLevel level, const char* tag, const char* fmt, ...);

// 把未上传的记录发给服务端。地址或 token 为空、或没有待传时直接返回。
// HTTP 200 的记录标记为已上传（重复上传由服务端忽略）。
bool diagUpload(const char* server_url, const char* device_token);

} // namespace epd

#endif
