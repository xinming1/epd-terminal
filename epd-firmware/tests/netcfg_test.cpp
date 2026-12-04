// ============================================================
// T14 网络层纯逻辑单测（heartbeat 状态判定 + 配置往返）
//
// 用 riscv32-esp-elf-g++ 编译验证（C++ 语法/类型）；用 Python 复刻运行断言。
// 说明：NVS/HTTP 依赖 Arduino 框架无法宿主机运行，此处测纯逻辑部分：
//   - HTTP 状态码 → 心跳结果归类（401/404 → Unauthorized）
//   - 配置结构 hasServerUrl/hasToken 判定
// ============================================================
#include <cstdio>
#include <cstring>
#include <stdint.h>

// —— 复刻 heartbeat.h 的核心类型（避免引入 Arduino 依赖）——
enum class HeartbeatResult : uint8_t {
  Ok = 0,
  Unauthorized = 1,
  ServerUnreachable = 2,
  Error = 3,
};

// classifyResponse 纯逻辑（与 heartbeat.cpp 一致）
HeartbeatResult classifyResponse(int httpCode) {
  if (httpCode == 200) return HeartbeatResult::Ok;
  if (httpCode == 401 || httpCode == 404) return HeartbeatResult::Unauthorized;
  if (httpCode < 0) return HeartbeatResult::ServerUnreachable;
  return HeartbeatResult::Error;
}

// DeviceConfig 核心判定
struct DeviceConfig {
  char server_url[128] = {0};
  char wifi_ssid[64] = {0};
  char wifi_pass[64] = {0};
  char device_id[64] = {0};
  char device_token[64] = {0};
  bool hasServerUrl() const { return server_url[0] != '\0'; }
  bool hasToken() const { return device_token[0] != '\0'; }
};

static int g_pass = 0, g_fail = 0;
#define CHECK(c, n) do { if (c) { ++g_pass; printf("  [PASS] %s\n", n); } \
                         else { ++g_fail; printf("  [FAIL] %s\n", n); } } while(0)

int main() {
  printf("===== T14 网络层纯逻辑单测 =====\n");

  printf("\n[测试1] HTTP 状态码 → 心跳结果归类\n");
  CHECK(classifyResponse(200) == HeartbeatResult::Ok, "200 → Ok");
  CHECK(classifyResponse(401) == HeartbeatResult::Unauthorized, "401 → Unauthorized（待重新注册）");
  CHECK(classifyResponse(404) == HeartbeatResult::Unauthorized, "404 → Unauthorized（设备未注册 40401）");
  CHECK(classifyResponse(-1) == HeartbeatResult::ServerUnreachable, "负值 → ServerUnreachable");
  CHECK(classifyResponse(500) == HeartbeatResult::Error, "500 → Error");

  printf("\n[测试2] 配置结构判定\n");
  DeviceConfig empty;
  CHECK(empty.hasServerUrl() == false, "空配置 hasServerUrl=false");
  CHECK(empty.hasToken() == false, "空配置 hasToken=false");

  DeviceConfig full;
  strcpy(full.server_url, "http://192.168.1.100:8080");
  strcpy(full.device_token, "abc123token");
  CHECK(full.hasServerUrl() == true, "有地址 hasServerUrl=true");
  CHECK(full.hasToken() == true, "有 token hasToken=true");

  printf("\n===== 结果：%d 通过，%d 失败 =====\n", g_pass, g_fail);
  return g_fail == 0 ? 0 : 1;
}
