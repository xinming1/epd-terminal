// ============================================================
// state_client —— 拉取并解析设备完整 state（T20 联调）
//
// 职责：
//   1) GET /api/v1/device/state（Bearer token），拿回 {code,msg,data}
//   2) 从 data 解析出时钟校准信息（server_utc + tz）、refresh_plan、
//      以及 time/word/memo 模块的展示数据
//
// 说明：ESP32 上未引入 ArduinoJson（避免额外依赖与编译时间），
//   本模块用「最小字段提取器」——按 JSON 键名定位字符串/数字/布尔值，
//   只提取固件真正需要的字段，容错（字段缺失时保留默认值）。
// ============================================================
#ifndef STATE_CLIENT_H
#define STATE_CLIENT_H

#include <Arduino.h>
#include <HTTPClient.h>
#include "nvs_store.h"
#include "../app/state_machine.h"
#include "../render/modules.h"

namespace epd {

// 拉取 state 的结果
enum class StateFetchResult : uint8_t {
  Ok = 0,               // 成功解析
  Unauthorized = 1,     // 401/40401 → 待重新注册
  ServerUnreachable = 2,// 网络/服务端不可达
  ParseError = 3,       // JSON 解析失败
  Error = 4,            // 其他错误
};

// 时钟校准信息（从 state.time 解析）
struct TimeSync {
  uint32_t local_epoch = 0; // 本地 epoch 秒（server_utc + tz_offset）
  int tz_offset_min = 480;  // 时区偏移（分钟）
  bool valid = false;       // 是否解析成功
};

// 完整 state 解析结果（内存态，供渲染 + 时钟 + 刷新计划使用）
struct ParsedState {
  int32_t version = -1;
  TimeSync time_sync;
  RefreshPlan refresh_plan;

  // 模块数据（time/word/memo/image）
  TimeModuleData time_data;
  WordModuleData word_data;
  MemoModuleData memo_data;
  ImageModuleData image_data;

  // 模块布局坐标（x/y/w/h，供渲染定位）
  struct ModBox {
    int16_t x = 0, y = 0, w = 0, h = 0;
    bool visible = true;
  };
  ModBox time_box;
  ModBox word_box;
  ModBox memo_box;
  ModBox image_box;

  // 屏幕朝向。true = 竖屏，两张词卡左右并排；false = 横屏，上下叠放。
  // 解析失败或字段缺失时保持 false。
  bool portrait = false;
};

// state 拉取客户端
class StateClient {
 public:
  // 拉取并解析设备完整 state。
  // 成功返回 Ok；out 填充解析结果。
  StateFetchResult fetch(const DeviceConfig& cfg, ParsedState& out);

 private:
  // 从 HTTP 响应 body 提取 code 字段（外层 {code,msg,data}）
  int extractCode(const String& body);
  // 解析 time 字段（server_utc RFC3339 + tz_offset_min）→ 本地 epoch 秒
  void parseTimeSync(const String& body, ParsedState& out);
  // 解析 refresh_plan（映射到固件 RefreshPlan）
  void parseRefreshPlan(const String& body, ParsedState& out);
  // 解析 time 模块 data
  void parseTimeModule(const String& body, ParsedState& out);
  // 解析 word 模块 data（words 数组；缺失时回退旧版 today + review）
  void parseWordModule(const String& body, ParsedState& out);
  // 解析 memo 模块 data
  void parseMemoModule(const String& body, ParsedState& out);
  // 解析 image 模块 data（image_url + 坐标）
  void parseImageModule(const String& body, ParsedState& out);
};

// —— 最小 JSON 字段提取工具（供 state_client 使用，亦可单测）——
// 在 json 中查找 `"key"` 之后的字符串值（处理转义），写入 out（maxlen 限制）。
bool jsonGetString(const String& json, const char* key, char* out, size_t maxlen);
// 查找 `"key"` 之后的整数值。
bool jsonGetInt(const String& json, const char* key, int32_t* out);
// 查找 `"key"` 之后的布尔值。
bool jsonGetBool(const String& json, const char* key, bool* out);

} // namespace epd

#endif // STATE_CLIENT_H
