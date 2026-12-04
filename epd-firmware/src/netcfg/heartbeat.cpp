// ============================================================
// heartbeat 实现
// ============================================================
#include "heartbeat.h"
#include <stdio.h> // snprintf

namespace epd {

// 前向声明：解析心跳响应（定义在文件下方，report 之前调用）
static void parseHeartbeatResponse(const String& resp, HeartbeatResponse& out);

// 统一的 HTTP GET/POST 封装：附加 Bearer token，按 HTTP 状态码归类结果
static HeartbeatResult classifyResponse(int httpCode) {
  if (httpCode == 200) return HeartbeatResult::Ok;
  if (httpCode == 401 || httpCode == 404) return HeartbeatResult::Unauthorized;
  if (httpCode < 0) return HeartbeatResult::ServerUnreachable;
  return HeartbeatResult::Error;
}

HeartbeatResult HeartbeatClient::beat(const DeviceConfig& cfg, int32_t* out_version) {
  if (!cfg.hasServerUrl()) return HeartbeatResult::ServerUnreachable;

  HTTPClient http;
  String url = String(cfg.server_url) + "/api/v1/device/version";
  http.begin(url);
  if (cfg.hasToken()) {
    http.addHeader("Authorization", String("Bearer ") + cfg.device_token);
  }
  http.setConnectTimeout(4000);
  http.setTimeout(5000);

  int code = http.GET();
  HeartbeatResult r = classifyResponse(code);

  if (r == HeartbeatResult::Ok && out_version != nullptr) {
    // 解析 { "code":0, "data": { "version": N } }
    String body = http.getString();
    int vi = body.indexOf("\"version\"");
    if (vi >= 0) {
      int colon = body.indexOf(':', vi);
      if (colon >= 0) {
        *out_version = body.substring(colon + 1).toInt();
      }
    }
  }
  http.end();
  return r;
}

HeartbeatResult HeartbeatClient::report(const DeviceConfig& cfg, int rssi, int battery,
                                        const char* running_sha256, HeartbeatResponse* out) {
  if (!cfg.hasServerUrl()) return HeartbeatResult::ServerUnreachable;

  HTTPClient http;
  String url = String(cfg.server_url) + "/api/v1/device/heartbeat";
  http.begin(url);
  http.addHeader("Content-Type", "application/json");
  if (cfg.hasToken()) {
    http.addHeader("Authorization", String("Bearer ") + cfg.device_token);
  }
  http.setConnectTimeout(4000);
  http.setTimeout(5000);

  String body = "{\"rssi\":" + String(rssi) + ",\"battery\":" + String(battery);
  if (running_sha256 != nullptr && running_sha256[0] != '\0') {
    body += ",\"running_sha256\":\"";
    body += running_sha256;
    body += "\"";
  }
  body += "}";
  int code = http.POST(body);
  HeartbeatResult r = classifyResponse(code);

  if (r == HeartbeatResult::Ok && out != nullptr) {
    String resp = http.getString();
    parseHeartbeatResponse(resp, *out);
  }
  http.end();
  return r;
}

// 从 JSON 字符串中提取 "key" 后的字符串值（无转义处理，token/device_id 均为 hex/明文）。
static bool extractStr(const String& json, const char* key, char* out, size_t cap) {
  if (out == nullptr || cap == 0) return false;
  out[0] = '\0';
  String needle = String("\"") + key + "\"";
  int idx = json.indexOf(needle);
  if (idx < 0) return false;
  int colon = json.indexOf(':', idx + needle.length());
  if (colon < 0) return false;
  int q1 = json.indexOf('"', colon + 1);
  if (q1 < 0) return false;
  int q2 = json.indexOf('"', q1 + 1);
  if (q2 < 0) return false;
  String val = json.substring(q1 + 1, q2);
  snprintf(out, cap, "%s", val.c_str());
  return true;
}

// 从心跳响应 JSON 解析 version 与 firmware 摘要。
// 服务端响应结构（gin.H 按字典序）：{"code":0,"data":{"firmware":{...},"version":N},"msg":"ok"}
//   - data.version 是「最后一个 "version"」（firmware.version 在其前）
//   - firmware 字段在 "firmware" 之后的 scope 内（字段名唯一）
static void parseHeartbeatResponse(const String& resp, HeartbeatResponse& out) {
  // data.version：最后一个 "version"（firmware.version 在前）
  int vi = resp.lastIndexOf("\"version\"");
  if (vi >= 0) {
    int colon = resp.indexOf(':', vi);
    if (colon >= 0) {
      out.version = resp.substring(colon + 1).toInt();
    }
  }

  // firmware 摘要：在 "firmware" 之后的 scope 内提取
  int fi = resp.indexOf("\"firmware\"");
  if (fi < 0) return;
  String fwScope = resp.substring(fi);

  int ai = fwScope.indexOf("\"available\"");
  if (ai >= 0) {
    int colon = fwScope.indexOf(':', ai);
    if (colon >= 0) {
      out.has_firmware = fwScope.substring(colon + 1).indexOf("true") == 0;
    }
  }
  extractStr(fwScope, "version", out.fw_version, sizeof(out.fw_version));
  int si = fwScope.indexOf("\"size\"");
  if (si >= 0) {
    int colon = fwScope.indexOf(':', si);
    if (colon >= 0) out.fw_size = fwScope.substring(colon + 1).toInt();
  }
  extractStr(fwScope, "sha256", out.fw_sha256, sizeof(out.fw_sha256));
  int fo = fwScope.indexOf("\"forced\"");
  if (fo >= 0) {
    int colon = fwScope.indexOf(':', fo);
    if (colon >= 0) out.fw_forced = fwScope.substring(colon + 1).indexOf("true") == 0;
  }
}

HeartbeatResult HeartbeatClient::registerDevice(const DeviceConfig& cfg, const char* mac,
                                                char* out_device_id, size_t id_cap,
                                                char* out_token, size_t token_cap) {
  if (!cfg.hasServerUrl()) return HeartbeatResult::ServerUnreachable;
  if (mac == nullptr || mac[0] == '\0') return HeartbeatResult::Error;

  HTTPClient http;
  String url = String(cfg.server_url) + "/api/v1/device/register";
  http.begin(url);
  http.addHeader("Content-Type", "application/json");
  http.setConnectTimeout(4000);
  http.setTimeout(5000);

  String body = "{\"mac\":\"" + String(mac) + "\"}";
  int code = http.POST(body);
  if (code < 0) {
    http.end();
    return HeartbeatResult::ServerUnreachable;
  }

  String resp = http.getString();
  http.end();

  if (code != 200) return HeartbeatResult::Error;

  // 校验业务 code == 0
  int ci = resp.indexOf("\"code\"");
  if (ci >= 0) {
    int colon = resp.indexOf(':', ci);
    if (colon >= 0) {
      long biz = resp.substring(colon + 1).toInt();
      if (biz != 0) return HeartbeatResult::Error;
    }
  }

  // 提取 device_id + token
  bool ok_id = extractStr(resp, "device_id", out_device_id, id_cap);
  bool ok_token = extractStr(resp, "token", out_token, token_cap);
  return (ok_id && ok_token) ? HeartbeatResult::Ok : HeartbeatResult::Error;
}

} // namespace epd
