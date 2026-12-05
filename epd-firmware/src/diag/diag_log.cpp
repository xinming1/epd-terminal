#include "diag_log.h"

#include <HTTPClient.h>
#include <esp_attr.h>
#include <esp_random.h>
#include <esp_system.h>
#include <stdarg.h>
#include <stdio.h>
#include <string.h>

namespace epd {

static constexpr uint32_t kMagic = 0xE0D10601u;
static constexpr int kCap = 20;
static constexpr int kTagLen = 12;
static constexpr int kMsgLen = 80;
static constexpr int kBatch = 8;

struct Entry {
  uint32_t seq;
  uint32_t boot_id;
  uint32_t uptime_ms;
  uint32_t epoch;
  uint8_t level;
  uint8_t sent;
  char tag[kTagLen];
  char msg[kMsgLen];
};

struct Store {
  uint32_t magic;
  uint32_t boot_nonce;
  uint32_t boot_id;
  uint32_t next_seq;
  uint16_t head;
  uint16_t count;
  Entry entries[kCap];
};

RTC_NOINIT_ATTR static Store g_log;
static uint32_t (*g_clock_now)() = nullptr;

static bool sane() {
  return g_log.magic == kMagic && g_log.boot_nonce != 0 && g_log.next_seq != 0 &&
         g_log.count <= kCap && g_log.head < kCap;
}

static void copyField(char* dst, size_t cap, const char* src) {
  if (cap == 0) return;
  if (src == nullptr) src = "";
  snprintf(dst, cap, "%s", src);
}

static const char* resetName(esp_reset_reason_t reason) {
  switch (reason) {
    case ESP_RST_POWERON: return "poweron";
    case ESP_RST_EXT: return "ext";
    case ESP_RST_SW: return "sw";
    case ESP_RST_PANIC: return "panic";
    case ESP_RST_INT_WDT: return "int_wdt";
    case ESP_RST_TASK_WDT: return "task_wdt";
    case ESP_RST_WDT: return "wdt";
    case ESP_RST_DEEPSLEEP: return "deepsleep";
    case ESP_RST_BROWNOUT: return "brownout";
    case ESP_RST_SDIO: return "sdio";
    default: return "unknown";
  }
}

static LogLevel resetLevel(esp_reset_reason_t reason) {
  switch (reason) {
    case ESP_RST_PANIC:
    case ESP_RST_INT_WDT:
    case ESP_RST_TASK_WDT:
    case ESP_RST_WDT:
    case ESP_RST_BROWNOUT:
      return LogLevel::Error;
    case ESP_RST_UNKNOWN:
    case ESP_RST_EXT:
    case ESP_RST_SDIO:
      return LogLevel::Warn;
    default:
      return LogLevel::Info;
  }
}

static int oldestIndex() {
  return (g_log.head + kCap - g_log.count) % kCap;
}

static void writeEntry(LogLevel level, const char* tag, const char* msg) {
  if (!sane()) return;
  // 缓冲满时，未上传的警告/错误不被后来的 info（例如电量采样）挤掉。
  if (g_log.count == kCap) {
    const Entry& oldest = g_log.entries[oldestIndex()];
    if (!oldest.sent && oldest.level >= static_cast<uint8_t>(LogLevel::Warn) &&
        level == LogLevel::Info) {
      return;
    }
  }
  Entry& e = g_log.entries[g_log.head];
  memset(&e, 0, sizeof(e));
  e.seq = g_log.next_seq++;
  e.boot_id = g_log.boot_id;
  e.uptime_ms = millis();
  e.epoch = g_clock_now ? g_clock_now() : 0;
  e.level = static_cast<uint8_t>(level);
  e.sent = 0;
  copyField(e.tag, sizeof(e.tag), tag);
  copyField(e.msg, sizeof(e.msg), msg);
  g_log.head = (g_log.head + 1) % kCap;
  if (g_log.count < kCap) g_log.count++;
}

void diagSetClock(uint32_t (*now_epoch)()) { g_clock_now = now_epoch; }

void diagNote(LogLevel level, const char* tag, const char* msg) {
  writeEntry(level, tag, msg);
  const char* lv = "I";
  if (level == LogLevel::Warn) lv = "W";
  if (level == LogLevel::Error) lv = "E";
  Serial.printf("[diag/%s] %s %s\n", lv, tag ? tag : "-", msg ? msg : "");
}

void diagNotef(LogLevel level, const char* tag, const char* fmt, ...) {
  char buf[kMsgLen];
  va_list ap;
  va_start(ap, fmt);
  vsnprintf(buf, sizeof(buf), fmt ? fmt : "", ap);
  va_end(ap);
  diagNote(level, tag, buf);
}

void diagBegin() {
  const esp_reset_reason_t reason = esp_reset_reason();
  if (!sane()) {
    memset(&g_log, 0, sizeof(g_log));
    g_log.magic = kMagic;
    g_log.boot_nonce = esp_random();
    if (g_log.boot_nonce == 0) g_log.boot_nonce = 1;
    g_log.boot_id = 1;
    g_log.next_seq = 1;
  } else {
    g_log.boot_id++;
  }
  // 每分钟深睡唤醒不记，否则环形缓冲会被唤醒记录填满。
  if (reason == ESP_RST_DEEPSLEEP) return;
  char msg[kMsgLen];
  snprintf(msg, sizeof(msg), "reset=%s boot=%u", resetName(reason), g_log.boot_id);
  writeEntry(resetLevel(reason), "reset", msg);
  Serial.printf("[diag] %s\n", msg);
}

static bool hasUnsent() {
  if (!sane() || g_log.count == 0) return false;
  const int start = oldestIndex();
  for (int i = 0; i < g_log.count; ++i) {
    if (!g_log.entries[(start + i) % kCap].sent) return true;
  }
  return false;
}

static int appendRaw(char* dst, int cap, int used, const char* s) {
  if (s == nullptr) return used;
  while (*s && used < cap - 1) dst[used++] = *s++;
  dst[used] = '\0';
  return used;
}

static int appendEscaped(char* dst, int cap, int used, const char* s) {
  if (s == nullptr) return used;
  for (; *s && used < cap - 1; ++s) {
    const char c = *s;
    if (c == '"' || c == '\\') {
      if (used + 2 >= cap) break;
      dst[used++] = '\\';
      dst[used++] = c;
    } else if (static_cast<uint8_t>(c) < 0x20) {
      continue;
    } else {
      dst[used++] = c;
    }
  }
  dst[used] = '\0';
  return used;
}

static int appendUint(char* dst, int cap, int used, uint32_t v) {
  char tmp[16];
  snprintf(tmp, sizeof(tmp), "%u", v);
  return appendRaw(dst, cap, used, tmp);
}

// 组一批最旧的未上传记录。返回写入的条数，seq_out 记下它们的 seq。
static int buildBatch(char* body, int cap, uint32_t* seq_out, int seq_cap) {
  int used = 0;
  used = appendRaw(body, cap, used, "{\"boot_nonce\":");
  used = appendUint(body, cap, used, g_log.boot_nonce);
  used = appendRaw(body, cap, used, ",\"entries\":[");
  int n = 0;
  const int start = oldestIndex();
  bool first = true;
  for (int i = 0; i < g_log.count && n < seq_cap && n < kBatch; ++i) {
    const Entry& e = g_log.entries[(start + i) % kCap];
    if (e.sent) continue;
    char piece[220];
    int p = 0;
    p = appendRaw(piece, sizeof(piece), p, first ? "{" : ",{");
    p = appendRaw(piece, sizeof(piece), p, "\"seq\":");
    p = appendUint(piece, sizeof(piece), p, e.seq);
    p = appendRaw(piece, sizeof(piece), p, ",\"boot_id\":");
    p = appendUint(piece, sizeof(piece), p, e.boot_id);
    p = appendRaw(piece, sizeof(piece), p, ",\"level\":\"");
    const char* lv = "info";
    if (e.level == static_cast<uint8_t>(LogLevel::Warn)) lv = "warn";
    if (e.level == static_cast<uint8_t>(LogLevel::Error)) lv = "error";
    p = appendRaw(piece, sizeof(piece), p, lv);
    p = appendRaw(piece, sizeof(piece), p, "\",\"tag\":\"");
    p = appendEscaped(piece, sizeof(piece), p, e.tag);
    p = appendRaw(piece, sizeof(piece), p, "\",\"msg\":\"");
    p = appendEscaped(piece, sizeof(piece), p, e.msg);
    p = appendRaw(piece, sizeof(piece), p, "\",\"uptime_ms\":");
    p = appendUint(piece, sizeof(piece), p, e.uptime_ms);
    p = appendRaw(piece, sizeof(piece), p, ",\"epoch\":");
    p = appendUint(piece, sizeof(piece), p, e.epoch);
    p = appendRaw(piece, sizeof(piece), p, "}");
    if (used + p + 3 >= cap) break;
    used = appendRaw(body, cap, used, piece);
    seq_out[n++] = e.seq;
    first = false;
  }
  used = appendRaw(body, cap, used, "]}");
  return n;
}

static void markSent(const uint32_t* seqs, int n) {
  if (n <= 0 || !sane()) return;
  const int start = oldestIndex();
  for (int i = 0; i < g_log.count; ++i) {
    Entry& e = g_log.entries[(start + i) % kCap];
    for (int j = 0; j < n; ++j) {
      if (e.seq == seqs[j]) e.sent = 1;
    }
  }
}

bool diagUpload(const char* server_url, const char* device_token) {
  if (server_url == nullptr || server_url[0] == '\0' || device_token == nullptr || device_token[0] == '\0') {
    return false;
  }
  if (!hasUnsent()) return true;

  bool all_ok = true;
  for (int batch = 0; batch < 3 && hasUnsent(); ++batch) {
    char body[1500];
    uint32_t seqs[kBatch];
    const int n = buildBatch(body, sizeof(body), seqs, kBatch);
    if (n <= 0) return false;

    HTTPClient http;
    String url = String(server_url) + "/api/v1/device/logs";
    http.begin(url);
    http.addHeader("Content-Type", "application/json");
    http.addHeader("Authorization", String("Bearer ") + device_token);
    http.setConnectTimeout(4000);
    http.setTimeout(5000);
    const int code = http.POST(body);
    http.end();
    Serial.printf("[diag] 上传日志 %d 条，HTTP %d\n", n, code);
    if (code != 200) {
      all_ok = false;
      break;
    }
    markSent(seqs, n);
  }
  return all_ok && !hasUnsent();
}

} // namespace epd
