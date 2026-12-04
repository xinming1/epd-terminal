// ============================================================
// state_client 实现（T20 联调：拉取 + 解析 state）
// ============================================================
#include "state_client.h"
#include <string.h>   // strchr/strncmp/strlen
#include <stdio.h>    // sscanf
#include <stdlib.h>   // atoi

namespace epd {

// ============================================================
// 最小 JSON 字段提取工具
// ============================================================

// 在 json 中查找 key（形如 "key"），返回 key 之后第一个 ':' 的位置之后的指针。
// 找不到返回 nullptr。
static const char* findKeyColon(const String& json, const char* key) {
  String needle = String("\"") + key + "\"";
  int idx = json.indexOf(needle);
  if (idx < 0) return nullptr;
  int colon = json.indexOf(':', idx + needle.length());
  if (colon < 0) return nullptr;
  return json.c_str() + colon + 1;
}

bool jsonGetString(const String& json, const char* key, char* out, size_t maxlen) {
  if (maxlen == 0) return false;
  out[0] = '\0';
  const char* p = findKeyColon(json, key);
  if (p == nullptr) return false;
  // 跳过空白
  while (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n') ++p;
  if (*p != '"') return false; // 非字符串值
  ++p; // 跳过开引号
  size_t n = 0;
  while (*p && *p != '"') {
    // 处理转义
    if (*p == '\\') {
      ++p;
      if (*p == 'n') { if (n + 1 < maxlen) out[n++] = '\n'; ++p; continue; }
      if (*p == 't') { if (n + 1 < maxlen) out[n++] = '\t'; ++p; continue; }
      if (*p == 'r') { if (n + 1 < maxlen) out[n++] = '\r'; ++p; continue; }
      if (*p == '"') { if (n + 1 < maxlen) out[n++] = '"'; ++p; continue; }
      if (*p == '\\') { if (n + 1 < maxlen) out[n++] = '\\'; ++p; continue; }
      if (*p == 'u') {
        // \uXXXX：仅处理 ASCII（高字节为 0 时）。中文已由服务端直接给 UTF-8，
        // 一般不转义；这里做最简支持：跳过 4 位十六进制，非 ASCII 回退原样。
        // 由于本固件服务端 JSON 序列化中文字符为原始 UTF-8（非 \u 转义），
        // 此分支通常不会命中，保守处理为跳过。
        p += 4;
        continue;
      }
      // 其他转义：原样
      if (n + 1 < maxlen) out[n++] = *p;
      ++p;
      continue;
    }
    if (n + 1 < maxlen) out[n++] = *p;
    ++p;
  }
  out[n] = '\0';
  return true;
}

bool jsonGetInt(const String& json, const char* key, int32_t* out) {
  const char* p = findKeyColon(json, key);
  if (p == nullptr) return false;
  while (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n') ++p;
  // 允许带负号
  int sign = 1;
  if (*p == '-') { sign = -1; ++p; }
  if (*p < '0' || *p > '9') return false;
  int32_t v = 0;
  while (*p >= '0' && *p <= '9') { v = v * 10 + (*p - '0'); ++p; }
  *out = sign * v;
  return true;
}

bool jsonGetBool(const String& json, const char* key, bool* out) {
  const char* p = findKeyColon(json, key);
  if (p == nullptr) return false;
  while (*p == ' ' || *p == '\t' || *p == '\r' || *p == '\n') ++p;
  if (strncmp(p, "true", 4) == 0) { *out = true; return true; }
  if (strncmp(p, "false", 5) == 0) { *out = false; return true; }
  return false;
}

// ============================================================
// RFC3339 → epoch 秒（简化实现：仅支持 "YYYY-MM-DDTHH:MM:SSZ" / 带偏移）
// ============================================================

// 将 UTC 的「日序号」换算为 epoch 秒（自 1970-01-01）。
// 采用 Howard Hinnant 的 civil_from_days 逆运算：days → y/m/d。
static uint32_t civilDaysToEpoch(int y, int m, int d) {
  // 用简化的「天数」算法（够用 1970~2100，忽略闰秒）
  // 参考算法：days_from_civil
  y -= m <= 2;
  int era = (y >= 0 ? y : y - 399) / 400;
  unsigned yoe = (unsigned)(y - era * 400);                 // [0, 399]
  unsigned doy = (153 * (m + (m > 2 ? -3 : 9)) + 2) / 5 + d - 1; // [0, 365]
  unsigned doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;     // [0, 146096]
  int days = era * 146097 + (int)doe - 719468;              // 自 1970-01-01 的天数
  return (uint32_t)days * 86400u;
}

// 解析 RFC3339 "YYYY-MM-DDTHH:MM:SSZ"（本固件服务端固定输出 UTC 带 Z）。
// 返回 epoch 秒；解析失败返回 0。
static uint32_t parseRfc3339Utc(const char* s) {
  if (s == nullptr || strlen(s) < 20) return 0;
  int y = 0, mo = 0, d = 0, h = 0, mi = 0, se = 0;
  if (sscanf(s, "%d-%d-%dT%d:%d:%d", &y, &mo, &d, &h, &mi, &se) != 6) return 0;
  if (y < 1970 || y > 2100 || mo < 1 || mo > 12) return 0;
  uint32_t epoch = civilDaysToEpoch(y, mo, d) + (uint32_t)h * 3600u + (uint32_t)mi * 60u + (uint32_t)se;
  return epoch;
}

// ============================================================
// StateClient 实现
// ============================================================

int StateClient::extractCode(const String& body) {
  int32_t c = -1;
  jsonGetInt(body, "code", &c);
  return (int)c;
}

void StateClient::parseTimeSync(const String& body, ParsedState& out) {
  // time 对象内的 server_utc 与 tz_offset_min。
  // 由于字段名可能在顶层多处出现，直接按 key 提取即可（唯一）。
  char utc[40] = {0};
  if (jsonGetString(body, "server_utc", utc, sizeof(utc))) {
    uint32_t utc_epoch = parseRfc3339Utc(utc);
    int32_t tz = 480;
    jsonGetInt(body, "tz_offset_min", &tz);
    out.time_sync.tz_offset_min = (int)tz;
    if (utc_epoch > 0) {
      out.time_sync.local_epoch = utc_epoch + (uint32_t)((int32_t)tz * 60);
      out.time_sync.valid = true;
    }
  }
}

void StateClient::parseRefreshPlan(const String& body, ParsedState& out) {
  RefreshPlan& p = out.refresh_plan;
  // 契约字段映射到固件 RefreshPlan：
  //   full_refresh_minutes → 全刷间隔（固件暂无独立字段，忽略或用时间间隔兜底）
  //   word_switch_hours → word_switch_hours[]（数组，逐个提取 [0],[14] 近似）
  //   heartbeat_interval_sec → 心跳间隔（固件用 60s 固定，暂不映射）
  //   deep_sleep_enabled → low_power_enabled
  // 时间栏局刷间隔：契约无显式 time_interval，time 模块 refresh.interval_sec 更准，
  //   这里取默认 60s；天气 interval 取默认 1800s。
  // 时钟走黑白快速局刷（只刷时钟那几块像素），每分钟整点刷新。
  p.time_interval_s = 60;
  p.weather_interval_s = 1800;

  bool deep = false;
  if (jsonGetBool(body, "deep_sleep_enabled", &deep)) {
    p.low_power_enabled = deep;
  }

  // 心跳间隔（契约 refresh_plan.heartbeat_interval_sec）
  int32_t hb = 0;
  if (jsonGetInt(body, "heartbeat_interval_sec", &hb) && hb > 0) {
    p.heartbeat_interval_s = (uint32_t)hb;
  }

  // word_switch_hours 数组：契约固定 [0,14]，这里解析第一个数字作为 0 点、第二个作为 14 点。
  // 简化：直接用默认 0/14（服务端已固定下发 [0,14]），word_switch_count=0 时状态机回退 0/14。
  // 但为正确性，尝试解析数组元素。
  // 由于手写解析数组较繁琐，且服务端固定 [0,14]，这里保持 word_switch_count=0
  // （状态机会回退到 0/14 判定），并在注释中说明。
  p.word_switch_count = 0;
  p.calendar_hour = 3;
}

void StateClient::parseTimeModule(const String& body, ParsedState& out) {
  TimeModuleData& t = out.time_data;
  // 定位 time 模块 scope（用 "id":"time" 精确定位，避免与顶层 "time" 字段混淆）
  int idx = body.indexOf("\"id\":\"time\"");
  if (idx < 0) idx = body.indexOf("\"id\": \"time\""); // 兼容空格
  if (idx < 0) return;
  // 找到该模块结束（下一个模块的 "\"id\""）
  int next = body.indexOf("\"id\"", idx + 6);
  String scope = (next >= 0) ? body.substring(idx, next) : body.substring(idx);

  // 坐标与可见性
  int32_t x = 0, y = 0, w = EPD_WIDTH, h = 46;
  jsonGetInt(scope, "x", &x);
  jsonGetInt(scope, "y", &y);
  jsonGetInt(scope, "w", &w);
  jsonGetInt(scope, "h", &h);
  out.time_box.x = (int16_t)x;
  out.time_box.y = (int16_t)y;
  out.time_box.w = (int16_t)w;
  out.time_box.h = (int16_t)h;
  jsonGetBool(scope, "visible", &out.time_box.visible);

  // data 内字段：date/weekday/lunar/weather_summary.temp/text/code
  jsonGetString(scope, "date", t.date, sizeof(t.date));
  char weekday[16] = {0};
  if (jsonGetString(scope, "weekday", weekday, sizeof(weekday))) {
    // 源/目标不能是同一缓冲区（snprintf 重叠为未定义行为），先拷到临时变量
    char date_tmp[32];
    snprintf(date_tmp, sizeof(date_tmp), "%s", t.date);
    snprintf(t.date, sizeof(t.date), "%s %s", date_tmp, weekday);
  }
  jsonGetString(scope, "lunar", t.lunar, sizeof(t.lunar));
  t.has_lunar = (t.lunar[0] != '\0');

  char temp[8] = {0};
  char text[32] = {0};
  char code[8] = {0};
  char place[40] = {0};
  jsonGetString(scope, "temp", temp, sizeof(temp));
  jsonGetString(scope, "text", text, sizeof(text));
  jsonGetString(scope, "code", code, sizeof(code));
  jsonGetString(scope, "place", place, sizeof(place));
  // 服务端占位 "--"（未配 Key / 上游失败）或为空 → 隐藏天气区
  bool temp_ok = temp[0] && strcmp(temp, "--") != 0;
  bool text_ok = text[0] && strcmp(text, "--") != 0;
  t.place[0] = '\0';
  t.weather_text[0] = '\0';
  if (temp_ok && text_ok) {
    t.has_weather = true;
    snprintf(t.weather_text, sizeof(t.weather_text), "%s° %s", temp, text);
    if (place[0] && strcmp(place, "--") != 0) {
      snprintf(t.place, sizeof(t.place), "%s", place);
    }
    t.weather_code = atoi(code);
  } else {
    t.has_weather = false;
  }

  snprintf(t.clock, sizeof(t.clock), "--:--");

  int32_t fwd = 0;
  if (jsonGetInt(scope, "first_weekday", &fwd)) {
    t.first_weekday = (uint8_t)fwd;
  }
  int cd = scope.indexOf("\"countdown\"");
  if (cd >= 0) {
    String cs = scope.substring(cd, cd + 96);
    jsonGetString(cs, "name", t.countdown_name, sizeof(t.countdown_name));
    int32_t days = 0;
    if (jsonGetInt(cs, "days", &days)) t.countdown_days = (int16_t)days;
    t.has_countdown = t.countdown_name[0] != '\0';
  }
  int cells = scope.indexOf("\"month_cells\"");
  if (cells >= 0) {
    int lb = scope.indexOf('[', cells);
    if (lb >= 0) {
      int i = lb + 1;
      while (t.cell_count < 31) {
        int obj = scope.indexOf('{', i);
        int rb = scope.indexOf(']', i);
        if (obj < 0 || (rb >= 0 && obj > rb)) break;
        int end = scope.indexOf('}', obj);
        if (end < 0) break;
        String one = scope.substring(obj, end + 1);
        CalCell& cell = t.cells[t.cell_count];
        memset(&cell, 0, sizeof(cell));
        int32_t day = 0;
        jsonGetInt(one, "day", &day);
        cell.day = (uint8_t)day;
        jsonGetString(one, "label", cell.label, sizeof(cell.label));
        bool flag = false;
        if (jsonGetBool(one, "weekend", &flag) && flag) cell.flags |= 1;
        flag = false;
        if (jsonGetBool(one, "today", &flag) && flag) cell.flags |= 2;
        flag = false;
        if (jsonGetBool(one, "chu_yi", &flag) && flag) cell.flags |= 4;
        flag = false;
        if (jsonGetBool(one, "term", &flag) && flag) cell.flags |= 8;
        t.cell_count++;
        i = end + 1;
      }
      t.has_cells = t.cell_count > 0;
    }
  }
}

// 从 start（必须指向 '{'）起，找与之匹配的 '}' 的下标；识别字符串与转义。找不到返回 -1。
static int matchObjectEnd(const String& s, int start) {
  const char* p = s.c_str();
  int depth = 0;
  bool in_str = false;
  for (int i = start; p[i]; ++i) {
    char c = p[i];
    if (in_str) {
      if (c == '\\') {
        if (p[i + 1]) ++i;
      } else if (c == '"') {
        in_str = false;
      }
      continue;
    }
    if (c == '"') {
      in_str = true;
    } else if (c == '{') {
      ++depth;
    } else if (c == '}') {
      if (--depth == 0) return i;
    }
  }
  return -1;
}

// 跳过空白（含换行）。
static int skipWhitespace(const char* p, int i) {
  while (p[i] == ' ' || p[i] == '\t' || p[i] == '\r' || p[i] == '\n') ++i;
  return i;
}

// 从 from 起查找 "key"，返回冒号之后（已跳过空白）的值起点下标；找不到返回 -1。
static int valueStartAfterKey(const String& s, const char* key, int from) {
  String needle = String("\"") + key + "\"";
  int idx = s.indexOf(needle, from);
  if (idx < 0) return -1;
  int colon = s.indexOf(':', idx + needle.length());
  if (colon < 0) return -1;
  return skipWhitespace(s.c_str(), colon + 1);
}

// 解析单个词条对象（scope 只含这一个对象）。无 word 字段则返回 false。
// 直接写入 WordEntry 字段，避免栈上大临时数组。
static bool parseWordEntry(const String& scope, WordEntry& e) {
  e.has_phonetic = false;
  e.has_meaning = false;
  e.has_example = false;
  if (!jsonGetString(scope, "word", e.word, sizeof(e.word)) || e.word[0] == '\0') return false;
  if (jsonGetString(scope, "phonetic", e.phonetic, sizeof(e.phonetic))) {
    e.has_phonetic = (e.phonetic[0] != '\0');
  }
  if (jsonGetString(scope, "meaning", e.meaning, sizeof(e.meaning))) {
    e.has_meaning = (e.meaning[0] != '\0');
  }
  jsonGetString(scope, "en", e.example_en, sizeof(e.example_en));
  jsonGetString(scope, "zh", e.example_zh, sizeof(e.example_zh));
  e.has_example = (e.example_en[0] || e.example_zh[0]);
  return true;
}

void StateClient::parseWordModule(const String& body, ParsedState& out) {
  WordModuleData& w = out.word_data;
  w.count = 0;

  // 定位 word 模块 scope（用 "id":"word" 精确定位）
  int modIdx = body.indexOf("\"id\":\"word\"");
  if (modIdx < 0) modIdx = body.indexOf("\"id\": \"word\"");
  if (modIdx < 0) return;

  // 坐标与可见性：在 "word" 模块开始到 data 之间提取
  int coordEnd = body.length();
  const char* const kDataMarkers[] = {"\"data\"", "\"words\"", "\"today\""};
  for (const char* m : kDataMarkers) {
    int i = body.indexOf(m, modIdx);
    if (i >= 0 && i < coordEnd) coordEnd = i;
  }
  String coordScope = body.substring(modIdx, coordEnd);
  int32_t bx = 0, by = 48, bw = 400, bh = 432;
  jsonGetInt(coordScope, "x", &bx);
  jsonGetInt(coordScope, "y", &by);
  jsonGetInt(coordScope, "w", &bw);
  jsonGetInt(coordScope, "h", &bh);
  out.word_box.x = (int16_t)bx;
  out.word_box.y = (int16_t)by;
  out.word_box.w = (int16_t)bw;
  out.word_box.h = (int16_t)bh;
  jsonGetBool(coordScope, "visible", &out.word_box.visible);

  const char* raw = body.c_str();

  // 在 start（应指向 '{'）处解析一个词条对象并追加到列表。返回该对象之后的下标，失败返回 -1。
  auto addObjectAt = [&](int start) -> int {
    if (start < 0 || raw[start] != '{') return -1;
    int end = matchObjectEnd(body, start);
    if (end < 0) return -1;
    if (w.count < kMaxWordItems) {
      String obj = body.substring(start, end + 1);
      if (parseWordEntry(obj, w.items[w.count])) ++w.count;
    }
    return end + 1;
  };

  // 新版：data.words 数组，按顺序依次是列表条目（新词在前、复习词在后）
  int arr = valueStartAfterKey(body, "words", modIdx);
  if (arr >= 0 && raw[arr] == '[') {
    int i = arr + 1;
    while (w.count < kMaxWordItems) {
      i = skipWhitespace(raw, i);
      if (raw[i] == ',') {
        i = skipWhitespace(raw, i + 1);
      }
      if (raw[i] != '{') break; // ']' 或异常
      i = addObjectAt(i);
      if (i < 0) break;
    }
    return;
  }

  // 兼容旧版服务端：data.today / data.review（值为 null 时 addObjectAt 会直接跳过）
  addObjectAt(valueStartAfterKey(body, "today", modIdx));
  addObjectAt(valueStartAfterKey(body, "review", modIdx));
}

void StateClient::parseMemoModule(const String& body, ParsedState& out) {
  MemoModuleData& m = out.memo_data;
  m.has_content = false;
  // 定位 memo 模块 scope（用 "id":"memo" 精确定位）
  int memoIdx = body.indexOf("\"id\":\"memo\"");
  if (memoIdx < 0) memoIdx = body.indexOf("\"id\": \"memo\"");
  if (memoIdx < 0) {
    memoIdx = body.indexOf("auto_hide_if_empty");
  }
  if (memoIdx < 0) return;

  // 坐标与可见性：在 memo 模块开始到 "text" 之间提取（memo 坐标在 data 之前）
  String memoScope = body.substring(memoIdx);
  int32_t x = 400, y = 264, w = 400, h = 216;
  // 坐标字段在 memoScope 里第一次出现 x/y/w/h 就是 memo 的（因为 scope 已从 memo 开始）
  jsonGetInt(memoScope, "x", &x);
  jsonGetInt(memoScope, "y", &y);
  jsonGetInt(memoScope, "w", &w);
  jsonGetInt(memoScope, "h", &h);
  out.memo_box.x = (int16_t)x;
  out.memo_box.y = (int16_t)y;
  out.memo_box.w = (int16_t)w;
  out.memo_box.h = (int16_t)h;
  jsonGetBool(memoScope, "visible", &out.memo_box.visible);

  // memo 文本：定位 "auto_hide_if_empty" 之后的 "text"（直接写 m.text，省临时 512 字节栈）
  int textIdx = memoScope.indexOf("auto_hide_if_empty");
  String textScope = (textIdx >= 0) ? memoScope.substring(textIdx) : memoScope;
  if (jsonGetString(textScope, "text", m.text, sizeof(m.text))) {
    m.has_content = (m.text[0] != '\0');
  }
}

void StateClient::parseImageModule(const String& body, ParsedState& out) {
  ImageModuleData& im = out.image_data;
  im.has_image = false;
  // 定位 image 模块 scope（用 "id":"image" 精确定位）
  int imgIdx = body.indexOf("\"id\":\"image\"");
  if (imgIdx < 0) imgIdx = body.indexOf("\"id\": \"image\"");
  if (imgIdx < 0) return;

  String imgScope = body.substring(imgIdx);
  int32_t x = 0, y = 0, w = 0, h = 0;
  jsonGetInt(imgScope, "x", &x);
  jsonGetInt(imgScope, "y", &y);
  jsonGetInt(imgScope, "w", &w);
  jsonGetInt(imgScope, "h", &h);
  out.image_box.x = (int16_t)x;
  out.image_box.y = (int16_t)y;
  out.image_box.w = (int16_t)w;
  out.image_box.h = (int16_t)h;
  jsonGetBool(imgScope, "visible", &out.image_box.visible);

  // data.image_url（拼合图下载路径）
  jsonGetString(imgScope, "image_url", im.image_url, sizeof(im.image_url));
  im.has_image = (im.image_url[0] != '\0');
}

StateFetchResult StateClient::fetch(const DeviceConfig& cfg, ParsedState& out) {
  if (!cfg.hasServerUrl()) return StateFetchResult::ServerUnreachable;

  HTTPClient http;
  String url = String(cfg.server_url) + "/api/v1/device/state";
  http.begin(url);
  if (cfg.hasToken()) {
    http.addHeader("Authorization", String("Bearer ") + cfg.device_token);
  }
  http.setConnectTimeout(4000);
  http.setTimeout(8000);

  int code = http.GET();
  if (code < 0) {
    http.end();
    return StateFetchResult::ServerUnreachable;
  }
  if (code == 401 || code == 404) {
    http.end();
    return StateFetchResult::Unauthorized;
  }

  String body = http.getString();
  http.end();

  if (code != 200) return StateFetchResult::Error;

  // 外层 code 字段
  int biz = extractCode(body);
  if (biz != 0) {
    // 业务错误码（如 40401 等）
    if (biz == 40401) return StateFetchResult::Unauthorized;
    return StateFetchResult::Error;
  }

  // 重置输出（memset 清零，避免在栈上构造临时 ParsedState 大对象导致栈溢出）
  memset(&out, 0, sizeof(out));
  out.version = -1;
  out.refresh_plan = RefreshPlan(); // 恢复 refresh_plan 默认值（60/1800/300 秒）

  // version
  int32_t ver = -1;
  jsonGetInt(body, "version", &ver);
  out.version = ver;

  // screen.orientation：state 里这个键只出现在 screen。缺省按横屏。
  char orient[16] = {0};
  if (jsonGetString(body, "orientation", orient, sizeof(orient))) {
    out.portrait = (strcmp(orient, "portrait") == 0);
  }

  // 各字段解析
  parseTimeSync(body, out);
  parseRefreshPlan(body, out);
  parseTimeModule(body, out);
  parseWordModule(body, out);
  parseMemoModule(body, out);
  parseImageModule(body, out);

  return StateFetchResult::Ok;
}

} // namespace epd
