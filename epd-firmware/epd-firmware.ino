// ============================================================
// 墨水屏信息终端 · 固件（T15 状态机 + T20 联调版）
//
// 本版本在 T15 基础上，接入 T20 联调能力：
//   1) 时钟校准：拉取 state 后解析 time.server_utc + tz → 校准本地时钟
//   2) 业务渲染：onRender 真正渲染 time/word/memo 模块（非固定加载页）
//   3) 双击 IO3 重新配网：清空 NVS 配置并进入 AP 配网模式
//
// 引脚映射（已实机确认）：CLK=IO4 MOSI=IO6 CS=IO7 DC=IO2 RST=IO8 BUSY=IO10
// 交互按键：IO3=GPIO3（INPUT_PULLUP，按下读 LOW）
// 电量检测：ADC 分压接 GPIO0
// 关键坑：默认 SPI + page_height=16 + init(115200) 最简形式
// ============================================================
#include <Arduino.h>
#include <esp_sleep.h>
#include <strings.h>
#include "src/display/display.h"
#include "src/display/refresh_queue_impl.h"
#include "src/netcfg/nvs_store.h"
#include "src/netcfg/wifi.h"
#include "src/netcfg/ap_config.h"
#include "src/netcfg/heartbeat.h"
#include "src/netcfg/state_client.h"
#include "src/ota/ota.h"
#include "src/app/state_machine.h"
#include "src/render/modules.h"
#include "src/render/status_pages.h"

// 全局网络/配置模块实例（T14 交付）
epd::NvsStore g_nvs;
using epd::g_cn_font; // 中文字体桥接全局实例（epd 命名空间）
epd::WifiManager g_wifi;
epd::ApConfig g_apconfig;
epd::HeartbeatClient g_heartbeat;
epd::StateClient g_state_client;
epd::OtaClient g_ota;
epd::DeviceConfig g_config;

// 当前运行槽镜像的 SHA-256（小写十六进制）。开机算一次。
char g_running_sha[65] = {0};
// 新槽已确认有效、尚未向服务端上报 success。
bool g_ota_report_pending = false;
char g_ota_report_version[32] = {0};

// 推迟核心库在 initArduino() 里对 OTA 新槽的自动确认。
// 确认改到显示初始化成功之后（见 setup）。
extern "C" bool verifyRollbackLater() { return true; }

// 系统时钟实现（本地 epoch 秒；由 state.time 校准）
namespace {
class LocalClock : public epd::AppClock {
 public:
  uint32_t now() const override { return epoch_; }
  void setEpoch(uint32_t e) { epoch_ = e; }
  // 每 tick 由宿主推进（毫秒累计，避免 deep sleep 后时间停止）
  void advance(uint32_t delta_sec) { epoch_ += delta_sec; }
 private:
  uint32_t epoch_ = 0;
};
LocalClock g_clock;
epd::StateMachine g_sm(g_clock);

// 完整 state 解析结果（全局，供渲染回调读取）
epd::ParsedState g_state;

// refresh_plan 默认值（未拉到 state 前使用）
epd::RefreshPlan g_plan;

// 图片位图缓存（双平面 raw：黑平面 + 红平面）
uint8_t* g_img_black = nullptr;
uint8_t* g_img_red = nullptr;
int16_t g_img_w = 0, g_img_h = 0;

// 中文字体桥接是否已初始化
bool g_cn_font_ready = false;

// IO3 按键计时
bool g_key_pressed = false;       // 当前是否按下
uint32_t g_key_down_ms = 0;       // 按下起始毫秒
const uint32_t kLongPressMs = 3000; // 长按阈值 3s

// 双击检测
uint32_t g_last_key_up_ms = 0;    // 上次松键时刻
const uint32_t kDoubleClickWindowMs = 500; // 双击间隔窗口

// 时钟推进：记录上次 tick 的 millis
uint32_t g_last_tick_ms = 0;

// 网络/服务端连接状态与自动重连
bool g_disconnected = false;             // 是否已确认断连（控制顶部栏“已断开连接”提示）
bool g_force_net_retry = false;          // 开机、0:00/14:00 或单击时立刻同步一次
bool g_click_sync = false;               // 本次同步来自单击：版本未变时补一次本地全刷
int g_battery_pct = -1;                  // 最近一次采样，供全刷时画时钟左侧的电量格
bool g_battery_charging = false;         // 电压达到充电阈值：画充电闪电，不填电量格
uint8_t g_net_fail_count = 0;            // 连续网络失败次数（防抖）
uint32_t g_last_net_attempt_ms = 0;      // 上次心跳或重连尝试时刻
const uint32_t kReconnectIntervalMs = 15000; // 断连/未就绪时的重连间隔（15s）
const uint8_t kDisconnectThreshold = 2;      // 运行中连续失败 2 次才刷屏显示断连

// 前向声明（函数定义在后，避免调用顺序依赖）
void doFullRefresh(const char* msg);
void ensureCnFont();
bool fetchAndApplyState();
void enqueueFullRefresh();
void markNetDisconnected(const char* reason);
int readBatteryPercent();

// ============================================================
// 时钟校准
// ============================================================
void syncTimeFromState(const epd::TimeSync& ts) {
  if (ts.valid) {
    g_clock.setEpoch(ts.local_epoch);
    Serial.printf("[main] 时钟已校准：本地 epoch=%u (tz=%dmin)\n",
                  ts.local_epoch, ts.tz_offset_min);
  }
}

// 从 state 解析结果注入状态机（version + refresh_plan）
void applyParsedState(const epd::ParsedState& st) {
  g_sm.setVersion(st.version);
  g_sm.setRefreshPlan(st.refresh_plan);
  g_plan = st.refresh_plan;
}

// ============================================================
// 设备注册（首次激活 / token 失效时重新注册）
// ============================================================
// 用 MAC 作为 device_id 注册，拿到 token 存 NVS。返回是否成功。
bool registerIfNeeded() {
  char mac[32] = {0};
  snprintf(mac, sizeof(mac), "%s", WiFi.macAddress().c_str());
  char dev_id[64] = {0}, token[64] = {0};
  epd::HeartbeatResult rr = g_heartbeat.registerDevice(
      g_config, mac, dev_id, sizeof(dev_id), token, sizeof(token));
  if (rr == epd::HeartbeatResult::Ok) {
    g_nvs.saveToken(dev_id, token);
    snprintf(g_config.device_id, sizeof(g_config.device_id), "%s", dev_id);
    snprintf(g_config.device_token, sizeof(g_config.device_token), "%s", token);
    Serial.printf("   设备注册成功: id=%s\n", dev_id);
    return true;
  }
  Serial.println("   设备注册失败");
  return false;
}

// ============================================================
// 双击重新配网：清空 NVS 配置并重启进 AP 配网
// ============================================================
void reconfigByDoubleClick() {
  Serial.println("[main] 双击检测到，清除配置并进入配网模式...");
  g_nvs.clear();
  g_wifi.disconnect();
  memset(&g_config, 0, sizeof(g_config));
  g_sm.setState(epd::AppState::Configuring);
  doFullRefresh("已清除配置\n正在进入配网模式...");
  delay(800);
  ESP.restart();
}

// ============================================================
// 时钟：全刷 / 黑白快速局刷共用
// ============================================================
// 屏幕上「当前正在显示」的时钟字符串（局刷时作为 OLD 画面）
char g_clock_drawn[8] = "--:--";
// 局刷时的目标时钟字符串（NEW 画面）
char g_clock_pending[8] = "--:--";

// 由本地时钟格式化 "HH:MM"
void formatClock(char* out, size_t n) {
  uint32_t now = g_clock.now();
  uint32_t sec_of_day = now % 86400;
  uint8_t hh = sec_of_day / 3600;
  uint8_t mm = (sec_of_day % 3600) / 60;
  snprintf(out, n, "%02d:%02d", hh, mm);
}

// 时钟锚点：有单词模块就钉在词区右上角，否则退回时间栏右上角。
static bool clockAnchor(int16_t* x, int16_t* y, int16_t* w, int16_t* h) {
  if (g_state.word_box.visible && g_state.word_box.w >= 32) {
    *x = g_state.word_box.x;
    *y = g_state.word_box.y;
    *w = g_state.word_box.w;
    *h = g_state.word_box.h;
    return true;
  }
  if (g_state.time_box.visible && g_state.time_box.w >= 32) {
    *x = g_state.time_box.x;
    *y = g_state.time_box.y;
    *w = g_state.time_box.w;
    *h = g_state.time_box.h;
    return true;
  }
  return false;
}

// 局刷渲染回调：把时钟（只有黑色）画到小画布
//   is_old=true  → 画屏幕当前显示的时钟；is_old=false → 画新时钟
void onPartialRender(Adafruit_GFX& canvas, int16_t x, int16_t y,
                     int16_t w, int16_t h, bool is_old) {
  (void)w; (void)h;
  if (!is_old) {
    formatClock(g_clock_pending, sizeof(g_clock_pending));
  }
  int16_t ax, ay, aw, ah;
  if (!clockAnchor(&ax, &ay, &aw, &ah)) return;
  epd::drawClockInRegion(canvas, x, y, ax, ay, aw, ah,
                         is_old ? g_clock_drawn : g_clock_pending);
}

// 局刷成功：新时钟成为「当前显示」
void onPartialDone() {
  memcpy(g_clock_drawn, g_clock_pending, sizeof(g_clock_drawn));
}

// ============================================================
// 渲染回调：真正绘制业务数据（time/word/memo 模块）
// ============================================================
void onRender(Adafruit_GFX& gfx, bool is_full) {
  (void)is_full;

  // 未拉取到 state（冷启动尚无缓存数据）→ 显示对应状态页
  if (g_state.version < 0) {
    if (g_disconnected) {
      epd::drawStatusPage(gfx, epd::StatusPage::ServerUnreachable, "等待自动重连...");
    } else {
      epd::drawStatusPage(gfx, epd::StatusPage::Loading, "等待服务端数据...");
    }
    return;
  }

  // 已有数据时断连：保持最后展示画面，仅在顶部时间栏显示断连提示
  g_state.time_data.disconnected = g_disconnected;

  // 填充时间模块的时钟（由本地时钟计算），并记为「屏幕当前显示」
  formatClock(g_state.time_data.clock, sizeof(g_state.time_data.clock));
  memcpy(g_clock_drawn, g_state.time_data.clock, sizeof(g_clock_drawn));

  // 绘制各模块（按布局坐标）
  if (g_state.time_box.visible) {
    epd::drawTimeModule(gfx, g_state.time_data,
                        g_state.time_box.x, g_state.time_box.y,
                        g_state.time_box.w, g_state.time_box.h);
  }
  if (g_state.word_box.visible) {
    epd::drawWordModule(gfx, g_state.word_data,
                        g_state.word_box.x, g_state.word_box.y,
                        g_state.word_box.w, g_state.word_box.h,
                        g_state.portrait);
  }
  if (g_state.memo_box.visible) {
    epd::drawMemoModule(gfx, g_state.memo_data, &g_state.word_data,
                        g_state.memo_box.x, g_state.memo_box.y,
                        g_state.memo_box.w, g_state.memo_box.h);
  }
  if (g_state.image_box.visible && g_img_black && g_img_red) {
    epd::drawImageModule(gfx, g_img_black, g_img_red, g_img_w, g_img_h,
                         g_state.image_box.x, g_state.image_box.y,
                         g_state.image_box.w, g_state.image_box.h);
  }
  // 时钟画在词卡之后，避免被单词盖住。局刷用同一锚点。
  int16_t ax, ay, aw, ah;
  if (clockAnchor(&ax, &ay, &aw, &ah)) {
    const int16_t cx = epd::clockX(ax, aw);
    const int16_t cy = ay + 8;
    if (g_battery_pct < 0) readBatteryPercent();
    epd::drawBatteryBesideClock(gfx, cx, cy, g_battery_pct, g_battery_charging);
    epd::drawClockText(gfx, GxEPD_BLACK, cx, cy, g_state.time_data.clock);
  }
}

// ============================================================
// 执行一次全屏刷新（状态页/提示文字）
// ============================================================
void doFullRefresh(const char* msg) {
  Serial.printf("[main] 全屏刷新：%s\n", msg);
  if (!epd_display.init()) return;
  ensureCnFont();

  epd_display.gfx().setFullWindow();
  epd_display.gfx().firstPage();
  do {
    epd_display.gfx().fillScreen(GxEPD_WHITE);
    g_cn_font.setColor(GxEPD_BLACK);
    int16_t y = 40;
    const char* p = msg;
    while (*p != '\0') {
      const char* nl = strchr(p, '\n');
      char line[128];
      size_t len = nl ? (size_t)(nl - p) : strlen(p);
      if (len >= sizeof(line)) len = sizeof(line) - 1;
      memcpy(line, p, len);
      line[len] = '\0';
      g_cn_font.drawText(20, y, line);
      y += 24;
      if (nl == nullptr) break;
      p = nl + 1;
    }
  } while (epd_display.gfx().nextPage());
  epd_display.gfx().hibernate();
}

// ============================================================
// 下载并缓存图片模块位图（双平面 raw）
// ============================================================
bool downloadImage(const char* url) {
  if (!url || !url[0]) return false;
  HTTPClient http;
  String full = String(g_config.server_url) + url;
  http.begin(full);
  if (g_config.hasToken()) {
    http.addHeader("Authorization", String("Bearer ") + g_config.device_token);
  }
  http.setConnectTimeout(4000);
  http.setTimeout(10000);
  int code = http.GET();
  if (code != 200) { http.end(); return false; }
  int len = http.getSize(); // Content-Length
  if (len <= 0 || len % 2 != 0) { http.end(); return false; }
  int half = len / 2; // 黑平面 + 红平面各半

  // 释放旧缓存
  if (g_img_black) { free(g_img_black); g_img_black = nullptr; }
  if (g_img_red) { free(g_img_red); g_img_red = nullptr; }

  uint8_t* black = (uint8_t*)malloc(half);
  uint8_t* red = (uint8_t*)malloc(half);
  if (!black || !red) {
    if (black) free(black);
    if (red) free(red);
    http.end();
    return false;
  }

  NetworkClient* stream = http.getStreamPtr();
  if (!stream) { free(black); free(red); http.end(); return false; }
  if (stream->readBytes(black, half) != (size_t)half ||
      stream->readBytes(red, half) != (size_t)half) {
    free(black); free(red); http.end(); return false;
  }
  http.end();

  g_img_black = black;
  g_img_red = red;
  g_img_w = g_state.image_box.w;
  g_img_h = g_state.image_box.h;
  return true;
}

// ============================================================
// 拉取完整 state 并校准时钟/注入状态机
// ============================================================
bool fetchAndApplyState() {
  // 直接写入全局 g_state，避免在栈上构造 ParsedState 大对象（~2.5KB）导致
  // loopTask 栈（8KB）溢出。fetch 失败时 g_state 可能被部分覆盖，但失败路径
  // 均进入 Error/重试分支，不会渲染到屏。
  epd::StateFetchResult r = g_state_client.fetch(g_config, g_state);
  if (r == epd::StateFetchResult::Ok) {
    applyParsedState(g_state);
    syncTimeFromState(g_state.time_sync);
    // 图片模块：下载位图缓存（若布局含图片）
    if (g_state.image_data.has_image) {
      downloadImage(g_state.image_data.image_url);
    }
    return true;
  }
  if (r == epd::StateFetchResult::Unauthorized) {
    // token 失效 / 设备被删除 → 尝试重新注册，成功则重试一次
    Serial.println("[main] state 拉取 401 → 尝试重新注册");
    if (registerIfNeeded()) {
      if (g_state_client.fetch(g_config, g_state) == epd::StateFetchResult::Ok) {
        applyParsedState(g_state);
        syncTimeFromState(g_state.time_sync);
        if (g_state.image_data.has_image) {
          downloadImage(g_state.image_data.image_url);
        }
        return true;
      }
    }
    return false;
  } else if (r == epd::StateFetchResult::ServerUnreachable) {
    Serial.println("[main] 服务端不可达");
  } else {
    Serial.printf("[main] state 拉取失败 (result=%u)\n", (uint8_t)r);
  }
  return false;
}

// 入队一次全刷（用于数据变更或断连/恢复状态切换）
void enqueueFullRefresh() {
  epd::RefreshRequest req;
  req.type = epd::RefreshType::Full;
  req.priority = epd::RefreshPriority::WordCalendarFull;
  epd_display.queue().enqueue(req);
}

// 记录一次网络/服务端通信失败：
//   - 若已有最后展示画面（g_state.version >= 0），连续失败达阈值后仅在顶部栏显示“已断开连接”，
//     不覆盖原有展示内容，也不把状态机锁死在 Error。
//   - 若尚无数据（冷启动失败），保持断连状态并等待自动重连。
void markNetDisconnected(const char* reason) {
  if (g_net_fail_count < 255) {
    g_net_fail_count++;
  }
  if (g_state.version >= 0 && g_net_fail_count >= kDisconnectThreshold) {
    Serial.printf("[main] 通信失败（%s，连续第 %u 次），停止周期重连\n",
                  reason, (unsigned)g_net_fail_count);
  } else {
    Serial.printf("[main] 通信失败（%s，连续第 %u 次），%us 后重试\n",
                  reason, (unsigned)g_net_fail_count,
                  (unsigned)(kReconnectIntervalMs / 1000));
  }
  if (g_state.version >= 0) {
    if (!g_disconnected && g_net_fail_count >= kDisconnectThreshold) {
      g_disconnected = true;
      Serial.println("[main] 已确认断开连接，保留当前画面并在顶部栏提示");
      enqueueFullRefresh();
    }
  } else {
    g_disconnected = true;
  }
}

// 确保中文字体桥接器已初始化
void ensureCnFont() {
  if (!g_cn_font_ready) {
    g_cn_font.begin(&epd_display.gfx());
    g_cn_font_ready = true;
    Serial.println("-> 中文字体桥接已初始化");
  }
}

// ============================================================
// 电量检测（GPIO0 ADC，内部 1.1V 参考；契约 §11）
// ============================================================
// 换算：Vbat = 1.1 × k × raw / 4095，k≈4.69（3.7V 标称单点反推，NVS 可配）。
const float kBatteryK = 4.69f;    // 分压系数
const float kLowBatVoltage = 3.3f; // 低电警告阈值
const float kBatMinV = 3.0f;       // 关断电压（0%）
const float kBatMaxV = 4.2f;       // 满电电压（100%）
const float kChargeVoltage = 4.50f; // 公共正极高于满电，视为 Type-C 插着电

float readBatteryVoltage() {
  long sum = 0;
  for (int i = 0; i < 8; ++i) sum += analogRead(BAT_ADC_PIN);
  return 1.1f * kBatteryK * ((float)sum / 8.0f) / 4095.0f;
}

int readBatteryPercent() {
  float v = readBatteryVoltage();
  g_battery_charging = v >= kChargeVoltage;
  int pct = (int)((v - kBatMinV) / (kBatMaxV - kBatMinV) * 100.0f);
  if (pct < 0) pct = 0;
  if (pct > 100) pct = 100;
  g_battery_pct = pct;
  return pct;
}

bool isLowBattery() {
  return readBatteryVoltage() < kLowBatVoltage;
}

// 判断是否应进入低功耗
bool shouldSleep() {
  return g_plan.low_power_enabled && epd_display.queue().pendingCount() == 0;
}

// 进入低功耗 deep sleep。GPIO3 低电平也能唤醒，醒来后 setup 会再走一次心跳。
void enterDeepSleep(uint32_t sleep_seconds) {
  Serial.printf("[main] 进入 deep sleep %u 秒（RTC 或 IO3 唤醒）\n", sleep_seconds);
  epd_display.gfx().hibernate();
  esp_sleep_enable_timer_wakeup((uint64_t)sleep_seconds * 1000000ULL);
  pinMode(KEY_IO3, INPUT_PULLUP);
  esp_sleep_enable_gpio_wakeup_on_hp_periph_powerdown(1ULL << KEY_IO3, ESP_GPIO_WAKEUP_GPIO_LOW);
  esp_deep_sleep_start();
}

} // namespace

void setup() {
  Serial.begin(115200);
  delay(1000);

  Serial.println();
  Serial.println("========== 墨水屏信息终端 · T20 联调 ==========");

  pinMode(KEY_IO3, INPUT_PULLUP);
  g_nvs.load(g_config);

  Serial.println("-> 初始化显示...");
  bool display_ok = epd_display.init();
  if (display_ok && epd::confirmPendingImage()) {
    g_ota_report_pending = true;
    g_nvs.loadOtaVersion(g_ota_report_version, sizeof(g_ota_report_version));
    g_nvs.clearOtaAttempts();
    Serial.printf("[main] 新固件已确认有效：%s\n",
                  g_ota_report_version[0] ? g_ota_report_version : "(无版本标签)");
  }
  if (!epd::runningImageSha256(g_running_sha)) {
    g_running_sha[0] = '\0';
    Serial.println("[main] 运行槽 SHA-256 计算失败");
  } else {
    Serial.printf("[main] 运行槽 SHA-256 %s\n", g_running_sha);
  }
  epd_display.setRenderCallback(onRender);
  epd_display.setPartialCallbacks(onPartialRender, onPartialDone);
  ensureCnFont();

  bool has_config = g_config.hasServerUrl() && g_config.wifi_ssid[0] != '\0';
  g_sm.boot(has_config);
  g_last_tick_ms = millis();

  if (!has_config) {
    Serial.println("-> 无配网配置，进入 AP 配网模式");
    g_apconfig.start();
    doFullRefresh("AP 配网模式\n请连接热点 EPD-XXXX\n浏览器访问 192.168.4.1");
  } else {
    Serial.printf("-> 连接 WiFi: %s ...\n", g_config.wifi_ssid);
    bool ok = g_wifi.connectFromConfig(g_config);
    if (ok) {
      Serial.println("   WiFi 连接成功");

      // 首次激活：无 token 则先注册设备（MAC 作 device_id，幂等）
      if (!g_config.hasToken()) {
        registerIfNeeded();
      }

      if (fetchAndApplyState()) {
        Serial.println("   state 拉取成功，时钟已校准");
        g_disconnected = false;
        g_net_fail_count = 0;
        // 进入 Ready：心跳/version 变化/OTA 才会运行。
        // 不再单独刷「就绪」页，由主循环首次 tick 的 Boot 全刷直接渲染真实内容。
        g_sm.setState(epd::AppState::Ready);
      } else {
        g_disconnected = true;
        g_net_fail_count = kDisconnectThreshold;
        g_sm.setState(epd::AppState::Error);
        doFullRefresh("无法连接服务端\n等待自动重连...");
      }
    } else {
      Serial.println("   WiFi 连接失败");
      g_disconnected = true;
      g_net_fail_count = kDisconnectThreshold;
      g_sm.setState(epd::AppState::Error);
      doFullRefresh("WiFi 连接失败\n等待重连 / 双击按键配网");
    }
    g_last_net_attempt_ms = millis();
    // 第一轮循环在深睡之前做一次心跳，哈希不同则当次升级。
    g_force_net_retry = true;
  }

  Serial.println("========== 进入主循环 ==========");
}

// 按键边沿。单击/长按只置位，由 loop 开头消费，这样等待期间也能采样。
bool g_key_single = false;
bool g_key_long = false;

void pollKey() {
  static bool key_was_pressed = false;
  static bool pending_click = false;
  bool key_pressed_now = (digitalRead(KEY_IO3) == LOW);

  if (key_pressed_now && !key_was_pressed) {
    uint32_t now = millis();
    if (g_last_key_up_ms != 0 && now - g_last_key_up_ms <= kDoubleClickWindowMs) {
      g_last_key_up_ms = 0;
      pending_click = false;
      key_was_pressed = false;
      reconfigByDoubleClick();
      return;
    }
    g_key_down_ms = now;
  }

  if (!key_pressed_now && key_was_pressed) {
    g_last_key_up_ms = millis();
  }
  key_was_pressed = key_pressed_now;

  if (key_pressed_now && (millis() - g_key_down_ms) >= kLongPressMs) {
    g_key_long = true;
    g_key_down_ms = millis();
  }

  if (!key_pressed_now && g_last_key_up_ms != 0 &&
      millis() - g_last_key_up_ms > kDoubleClickWindowMs) {
    pending_click = true;
  }
  if (pending_click && !key_pressed_now) {
    g_key_single = true;
    pending_click = false;
    g_last_key_up_ms = 0;
  }
  if (key_pressed_now) pending_click = false;
}

// 空闲时每 20ms 读一次按键。原先 delay(1000) 期间点按整段被漏掉。
void waitWithKey(uint32_t ms) {
  uint32_t start = millis();
  while (millis() - start < ms) {
    pollKey();
    if (g_key_single || g_key_long) return;
    delay(20);
  }
}

void loop() {
  // 1) AP 配网模式
  if (g_sm.state() == epd::AppState::Configuring) {
    g_apconfig.handleClient();
    if (g_apconfig.isConfigured()) {
      Serial.println("-> 配网完成，重启设备...");
      g_apconfig.stop();
      delay(500);
      ESP.restart();
    }
    delay(10);
    return;
  }

  // 2) 消费上一轮采到的 IO3。单击：已有画面则联网同步；否则重连。
  //    长按仍交给状态机。双击在 pollKey 里直接重新配网。
  pollKey();
  bool single_click = g_key_single;
  bool long_press = g_key_long;
  g_key_single = false;
  g_key_long = false;

  if (single_click && g_sm.state() == epd::AppState::Ready && g_state.version >= 0) {
    Serial.println("[main] 单击 IO3，开始同步");
    g_net_fail_count = 0;
    g_click_sync = true;
    g_force_net_retry = true;
    single_click = false;
  } else if (single_click &&
             (g_disconnected || g_net_fail_count > 0 || g_state.version < 0 ||
              g_sm.state() != epd::AppState::Ready)) {
    Serial.println("[main] 单击 IO3，尝试重连");
    g_force_net_retry = true;
  }

  // 3) 时钟推进
  uint32_t tick_now_ms = millis();
  uint32_t elapsed_ms = tick_now_ms - g_last_tick_ms;
  g_last_tick_ms = tick_now_ms;
  // 累计毫秒余数，避免每圈 elapsed/1000 截断造成时钟越走越慢
  static uint32_t ms_remainder = 0;
  ms_remainder += elapsed_ms;
  g_clock.advance(ms_remainder / 1000);
  ms_remainder %= 1000;

  // 4) 状态机 tick：单击→手动全刷，长按→进设置
  epd::RefreshTrigger trigger = g_sm.tick(single_click, long_press);

  // 5) 执行刷新
  switch (trigger) {
    case epd::RefreshTrigger::Boot: {
      // 上电首次拿到数据后的初始全刷
      enqueueFullRefresh();
      break;
    }
    case epd::RefreshTrigger::Manual: {
      epd::RefreshRequest req;
      req.type = epd::RefreshType::Full;
      req.priority = epd::RefreshPriority::ManualFull;
      epd_display.queue().enqueue(req);
      break;
    }
    case epd::RefreshTrigger::WordSchedule: {
      // 0:00 / 14:00：连一次网，拉单词、天气、农历并检查固件。
      // 版本没变就不刷屏。失败计数清掉，避免上午失败把下午这次挡掉。
      g_net_fail_count = 0;
      g_force_net_retry = true;
      break;
    }
    case epd::RefreshTrigger::CalendarSchedule:
    case epd::RefreshTrigger::WeatherSchedule:
      // 日历和天气跟着 0:00 / 14:00 的同步走，不再单独打开 WiFi。
      break;
    case epd::RefreshTrigger::TimeSchedule: {
      // 时钟：黑白快速局刷，只刷时钟那一小块像素。
      // 仅在已有完整画面（state 已拉取、时间栏可见）后才局刷。
      int16_t ax, ay, aw, ah;
      if (g_state.version >= 0 && clockAnchor(&ax, &ay, &aw, &ah)) {
        epd::RefreshRequest req;
        req.type = epd::RefreshType::Partial;
        req.priority = epd::RefreshPriority::TimePartial;
        int16_t rx, ry, rw, rh;
        epd::clockRegion(ax, ay, aw, ah, &rx, &ry, &rw, &rh);
        req.region = epd::Region(rx, ry, rw, rh);
        epd_display.queue().enqueue(req);
      }
      break;
    }
    case epd::RefreshTrigger::VersionChanged:
    case epd::RefreshTrigger::None:
    default:
      break;
  }

  // 6) 处理刷新队列
  epd_display.pollQueue();

  // 7) 同步：开机后第一次、每天 0:00/14:00、单击 IO3，以及心跳间隔到期。
  //    心跳到期只上报并检查固件；内容版本没变不刷屏。
  //    还没有画面，或已有画面但失败次数未用尽时，另按 15s 再试。
  bool have_picture = g_state.version >= 0;
  bool retry_budget = have_picture && g_net_fail_count > 0 &&
                      g_net_fail_count < kDisconnectThreshold;
  const uint32_t hb_ms = g_plan.heartbeat_interval_s * 1000UL;
  bool heartbeat_due = hb_ms > 0 &&
                       (millis() - g_last_net_attempt_ms >= hb_ms);
  if (heartbeat_due && !g_force_net_retry) {
    Serial.println("[main] 心跳到期，上报并检查固件");
  }
  bool due = g_force_net_retry || heartbeat_due ||
             ((!have_picture || retry_budget) &&
              (millis() - g_last_net_attempt_ms >= kReconnectIntervalMs));

  if (g_sm.state() != epd::AppState::Configuring &&
      g_sm.state() != epd::AppState::Sleeping && due) {
    bool click_sync = g_click_sync;
    bool sync_ok = false;
    bool refreshed = false;
    g_click_sync = false;
    g_force_net_retry = false;
    g_last_net_attempt_ms = millis();

    // 7.1) 检查 WiFi 连接；断开则自动重连
    bool wifi_ok = g_wifi.checkConnection();
    if (!wifi_ok) {
      Serial.println("[main] WiFi 已断开，尝试重连...");
      wifi_ok = g_wifi.connectFromConfig(g_config, 8000);
    }

    if (!wifi_ok) {
      markNetDisconnected("WiFi 未连接");
    } else if (!g_config.hasToken() && !registerIfNeeded()) {
      markNetDisconnected("设备注册失败");
    } else if (g_state.version < 0) {
      // 7.2) 冷启动尚无任何展示数据 → 直接拉取完整 state
      Serial.println("[main] 尝试重连拉取初始 state...");
      if (fetchAndApplyState()) {
        Serial.println("[main] 初始 state 拉取成功，恢复正常显示");
        g_net_fail_count = 0;
        g_disconnected = false;
        g_sm.setState(epd::AppState::Ready);
        // 下一轮再心跳一次，检查固件；成功后才会关射频。
        g_force_net_retry = true;
      } else {
        markNetDisconnected("初始 state 拉取失败");
      }
    } else {
      // 7.3) 已有展示数据 → 发心跳（POST /heartbeat）检测服务端可达性与 version/OTA
      epd::HeartbeatResponse resp;
      int rssi = WiFi.RSSI();
      int battery = readBatteryPercent();
      epd::HeartbeatResult r = g_heartbeat.report(g_config, rssi, battery, g_running_sha, &resp);
      if (r == epd::HeartbeatResult::Ok) {
        bool was_disconnected = g_disconnected;
        sync_ok = true;
        g_net_fail_count = 0;
        g_disconnected = false;
        if (g_sm.state() != epd::AppState::Ready) {
          g_sm.setState(epd::AppState::Ready);
        }

        bool version_changed = (resp.version >= 0 && resp.version != g_sm.version());
        if (was_disconnected || version_changed) {
          if (was_disconnected) {
            Serial.println("[main] 服务端连接已恢复，重新拉取 state 并消除断连提示");
          } else {
            Serial.printf("[main] version 变化 %d -> %d，拉取完整 state\n",
                          g_sm.version(), resp.version);
          }
          if (fetchAndApplyState()) {
            enqueueFullRefresh();
            refreshed = true;
          } else {
            // 心跳刚通但拉取 state 失败：保持旧画面。已有画面时失败次数用尽后关射频。
            sync_ok = false;
            if (was_disconnected) {
              g_disconnected = true;
            }
            markNetDisconnected("拉取 state 失败");
          }
        }

        if (g_ota_report_pending) {
          const char* ver = g_ota_report_version[0] ? g_ota_report_version : "unknown";
          if (g_ota.reportResult(g_config, ver, epd::OtaStage::Success, "")) {
            g_ota_report_pending = false;
            Serial.printf("[main] 已上报固件升级成功 %s\n", ver);
          }
        }

        // OTA：服务端发布哈希与运行槽不同才升级。屏幕保持旧画面。
        if (resp.has_firmware && resp.fw_sha256[0] != '\0' && g_running_sha[0] != '\0' &&
            strcasecmp(resp.fw_sha256, g_running_sha) != 0) {
          if (g_nvs.otaPaused(resp.fw_sha256)) {
            Serial.printf("[main] 固件 %s 已连续失败 3 次，暂停升级\n", resp.fw_version);
          } else {
            Serial.printf("[main] 发现新固件 %s，开始升级...\n", resp.fw_version);
            epd::FirmwareInfo fw;
            fw.available = true;
            snprintf(fw.version, sizeof(fw.version), "%s", resp.fw_version);
            fw.size = (size_t)resp.fw_size;
            snprintf(fw.sha256, sizeof(fw.sha256), "%s", resp.fw_sha256);
            fw.forced = resp.fw_forced;
            String err;
            float volts = readBatteryVoltage();
            if (g_ota.performUpdate(g_config, fw, volts, &err)) {
              g_nvs.noteOtaAttempt(resp.fw_sha256, resp.fw_version);
              Serial.println("[main] OTA 完成，重启切换分区...");
              delay(500);
              ESP.restart();
            } else {
              Serial.printf("[main] OTA 失败：%s\n", err.c_str());
              if (err != "battery low") {
                g_nvs.noteOtaAttempt(resp.fw_sha256, resp.fw_version);
              }
            }
          }
        }
      } else if (r == epd::HeartbeatResult::Unauthorized) {
        Serial.println("[main] 心跳 401 → 尝试重新注册");
        if (registerIfNeeded()) {
          // 重新注册成功，立刻安排下一次快速重连校验
          g_net_fail_count = 1;
          g_force_net_retry = true;
        } else {
          markNetDisconnected("心跳 401 重注册失败");
        }
      } else {
        markNetDisconnected("服务端不可达");
      }
    }

    if (sync_ok) {
      // 单击且这次没有刷过新内容：补一次本地全刷。升级成功会在上面重启，走不到这里。
      if (click_sync && !refreshed) {
        enqueueFullRefresh();
      }
      // 主动关闭不是断线，不改 g_disconnected。
      g_wifi.disconnect();
      Serial.println("[main] 同步完成，关闭 WiFi");
    } else if (g_state.version >= 0 && g_net_fail_count >= kDisconnectThreshold) {
      g_wifi.disconnect();
      Serial.println("[main] 同步失败次数已满，关闭 WiFi，等待 0:00/14:00 或单击");
    }
  }

  // 7.5) 低电量检测：低于阈值打印警告（OTA 已在 performUpdate 内拦截低电量）
  static bool low_bat_warned = false;
  if (isLowBattery()) {
    if (!low_bat_warned) {
      Serial.println("[main] 低电量警告！请尽快充电");
      low_bat_warned = true;
    }
  } else {
    low_bat_warned = false;
  }

  // 8) 低功耗判定
  if (shouldSleep()) {
    enterDeepSleep(g_plan.time_interval_s > 0 ? g_plan.time_interval_s : 60);
  }

  waitWithKey(1000);
}
