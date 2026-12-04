// ============================================================
// ota 实现
// ============================================================
#include "ota.h"
#include <Update.h>
#include <SHA2Builder.h>
#include <WiFi.h>
#include <esp_ota_ops.h>
#include <esp_image_format.h>
#include <esp_partition.h>
#include <string.h>

namespace epd {

// stage → 字符串（上报用）
static const char* stageToString(OtaStage s) {
  switch (s) {
    case OtaStage::Download: return "download";
    case OtaStage::Verify:   return "verify";
    case OtaStage::Write:    return "write";
    case OtaStage::Reboot:   return "reboot";
    case OtaStage::Success:  return "success";
    case OtaStage::Failed:   return "failed";
  }
  return "failed";
}

// 上报结果（POST /device/firmware/result）
bool OtaClient::postResult(const DeviceConfig& cfg, const char* version,
                           const char* stage_str, const char* error) {
  if (!cfg.hasServerUrl()) return false;
  HTTPClient http;
  String url = String(cfg.server_url) + "/api/v1/device/firmware/result";
  http.begin(url);
  http.addHeader("Content-Type", "application/json");
  if (cfg.hasToken()) {
    http.addHeader("Authorization", String("Bearer ") + cfg.device_token);
  }
  http.setTimeout(5000);

  String body = "{\"version\":\"";
  body += version;
  body += "\",\"stage\":\"";
  body += stage_str;
  body += "\",\"error\":\"";
  body += error;
  body += "\"}";

  int code = http.POST(body);
  http.end();
  return code == 200;
}

bool OtaClient::reportResult(const DeviceConfig& cfg, const char* version,
                             OtaStage stage, const char* error) {
  return postResult(cfg, version, stageToString(stage), error);
}

// 拉取一片固件，失败时最多试 3 次。
static bool fetchChunk(const DeviceConfig& cfg, const FirmwareInfo& fw,
                       size_t offset, size_t len, uint8_t* buf, String* err) {
  for (int attempt = 1; attempt <= 3; ++attempt) {
    HTTPClient http;
    String url = String(cfg.server_url) + "/api/v1/device/firmware/part?version=";
    url += fw.version;
    url += "&offset=";
    url += offset;
    url += "&len=";
    url += len;
    http.begin(url);
    if (cfg.hasToken()) {
      http.addHeader("Authorization", String("Bearer ") + cfg.device_token);
    }
    http.setTimeout(10000);

    int code = http.GET();
    if (code != 200) {
      if (err) *err = "http " + String(code) + " at offset " + String(offset);
      http.end();
      delay(200 * attempt);
      continue;
    }
    NetworkClient* stream = http.getStreamPtr();
    size_t got = (stream != nullptr) ? stream->readBytes(buf, len) : 0;
    http.end();
    if (got != len) {
      if (err) *err = "short read at offset " + String(offset) + " got " + String(got);
      delay(200 * attempt);
      continue;
    }
    return true;
  }
  return false;
}

// 分片下载 + 边下边写 OTA + 边算 SHA256
bool OtaClient::downloadAndWrite(const DeviceConfig& cfg, const FirmwareInfo& fw,
                                 String* out_error) {
  // 1) 上报「下载中」
  postResult(cfg, fw.version, "download", "");

  // 2) 初始化 Update（写 OTA 分区）
  if (!Update.begin(fw.size)) {
    if (out_error) *out_error = "Update.begin failed";
    postResult(cfg, fw.version, "failed", "update begin failed");
    return false;
  }

  // 3) 逐片下载
  SHA256Builder sha;
  sha.begin();

  uint8_t buf[kChunkSize];
  size_t offset = 0;
  bool ok = true;
  String err;

  while (offset < fw.size) {
    size_t len = (fw.size - offset < kChunkSize) ? (fw.size - offset) : kChunkSize;

    if (!fetchChunk(cfg, fw, offset, len, buf, &err)) {
      ok = false;
      break;
    }

    // 写入 OTA 分区
    if (Update.write(buf, len) != len) {
      err = "update write failed at offset " + String(offset);
      ok = false;
      break;
    }

    sha.add(buf, len);
    offset += len;
    yield();
  }

  if (!ok) {
    Update.abort();
    if (out_error) *out_error = err;
    postResult(cfg, fw.version, "failed", err.c_str());
    return false;
  }

  // 4) 上报「校验中」+ 计算 SHA256
  postResult(cfg, fw.version, "verify", "");
  sha.calculate();
  char local_hex[65];
  sha.getChars(local_hex); // 64 位十六进制 + '\0'

  // 比对（大小写不敏感）
  bool match = true;
  for (int i = 0; i < 64; ++i) {
    char a = local_hex[i];
    char b = fw.sha256[i];
    if (a >= 'a' && a <= 'f') a -= 32;
    if (b >= 'a' && b <= 'f') b -= 32;
    if (a != b) { match = false; break; }
  }

  if (!match) {
    Update.abort();
    if (out_error) *out_error = "sha256 mismatch";
    postResult(cfg, fw.version, "failed", "verify sha256 mismatch");
    return false;
  }

  // 5) 上报「写入中」+ 完成写入
  postResult(cfg, fw.version, "write", "");
  if (!Update.end(true)) {
    if (out_error) *out_error = "Update.end failed";
    postResult(cfg, fw.version, "failed", "update end failed");
    return false;
  }

  // 6) 上报「重启」，由调用方执行重启
  postResult(cfg, fw.version, "reboot", "");
  return true;
}

bool OtaClient::performUpdate(const DeviceConfig& cfg, const FirmwareInfo& fw,
                              float voltage, String* out_error) {
  if (!fw.available) {
    if (out_error) *out_error = "no firmware available";
    return false;
  }

  // 2.5V 以下视为未接电池或空读，允许升级。2.5–3.3V 是真低电，拒绝。
  if (voltage >= 2.5f && voltage < 3.3f) {
    if (out_error) *out_error = "battery low";
    postResult(cfg, fw.version, "failed", "battery low");
    return false;
  }

  // 下载 + 校验 + 写入（屏幕保持旧画面，全程不刷新）
  bool ok = downloadAndWrite(cfg, fw, out_error);
  return ok;
}

bool runningImageSha256(char out_hex[65]) {
  if (out_hex == nullptr) return false;
  out_hex[0] = '\0';
  const esp_partition_t* part = esp_ota_get_running_partition();
  if (part == nullptr) return false;

  esp_partition_pos_t pos = {};
  pos.offset = part->address;
  pos.size = part->size;

  // 元数据较大，放静态区，避免挤占 setup 的栈。
  static esp_image_metadata_t meta;
  memset(&meta, 0, sizeof(meta));
  if (esp_image_get_metadata(&pos, &meta) != ESP_OK) return false;
  if (meta.image_len == 0 || meta.image_len > part->size) return false;

  SHA256Builder sha;
  sha.begin();
  uint8_t buf[1024];
  uint32_t off = 0;
  while (off < meta.image_len) {
    uint32_t n = meta.image_len - off;
    if (n > sizeof(buf)) n = sizeof(buf);
    if (esp_partition_read(part, off, buf, n) != ESP_OK) return false;
    sha.add(buf, n);
    off += n;
    yield();
  }
  sha.calculate();
  sha.getChars(out_hex);
  return out_hex[0] != '\0';
}

bool confirmPendingImage() {
  const esp_partition_t* running = esp_ota_get_running_partition();
  if (running == nullptr) return false;
  esp_ota_img_states_t state;
  if (esp_ota_get_state_partition(running, &state) != ESP_OK) return false;
  if (state != ESP_OTA_IMG_PENDING_VERIFY) return false;
  return esp_ota_mark_app_valid_cancel_rollback() == ESP_OK;
}

} // namespace epd
