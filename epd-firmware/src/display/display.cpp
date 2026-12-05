// ============================================================
// display 模块实现（T13 驱动抽象层 + 刷新队列 + BUSY 恢复）
// ============================================================
#include "display.h"
#include "refresh_queue_impl.h"
#include "../diag/diag_log.h"

#include <SPI.h>
#include "driver/gpio.h"

// 深睡期间锁住的电平。DC 是 GPIO2，唤醒时被采样，必须为高才能正常启动。
static void driveSleepPins() {
  pinMode(EPD_CS, OUTPUT);
  digitalWrite(EPD_CS, HIGH);
  pinMode(EPD_DC, OUTPUT);
  digitalWrite(EPD_DC, HIGH);
  pinMode(EPD_CLK, OUTPUT);
  digitalWrite(EPD_CLK, LOW);
  pinMode(EPD_MOSI, OUTPUT);
  digitalWrite(EPD_MOSI, LOW);
  // RST 保持高，让 0x07 深度睡眠继续有效。拉低等于硬件复位，会把放电状态打断。
  pinMode(EPD_RST, OUTPUT);
  digitalWrite(EPD_RST, HIGH);
}

static const gpio_num_t kSleepHoldPins[] = {
  (gpio_num_t)EPD_CS,
  (gpio_num_t)EPD_DC,
  (gpio_num_t)EPD_CLK,
  (gpio_num_t)EPD_MOSI,
  (gpio_num_t)EPD_RST,
};

// 说明：BUSY 超时由 GxEPD2 库内部处理（GxEPD2_750c_Z08 构造函数硬编码
// busy_timeout=20s，_waitWhileBusy 超时后置内部标志）。本模块的职责是：
// 当 GxEPD2 刷新因 BUSY 超时失败时，执行「复位面板 → 重试一次 → 二次失败进
// 显示异常状态」的封装逻辑（SDS §8.4）。

static epd::RefreshQueue::Config makeQueueConfig() {
  epd::RefreshQueue::Config cfg;
  // 关闭局刷累计 N 次自动插入全刷，避免无版本变更时定期全刷
  cfg.partial_before_full = 0;
  return cfg;
}

Display::Display()
    : display_(GxEPD2_750c_Z08_KW(EPD_CS, EPD_DC, EPD_RST, EPD_BUSY)),
      queue_(sys_clock_, makeQueueConfig()),
      state_(DisplayState::Ok) {}

Display epd_display;

bool Display::init(bool clear_screen) {
  // 最简 init 形式：默认 SPI + 默认参数（设计文档 §10.3-E）
  // clear_screen=false → GxEPD2 initial=false，不把面板刷白。
  display_.init(115200, clear_screen, 10, false);
  display_.setFullWindow();
  display_.setRotation(0);
  // 注册 BUSY 等待回调，用于自检超时（SDS §8.4）
  display_.epd2.setBusyCallback(busyCallbackStatic, this);
  return true;
}

bool Display::doFullRefresh() {
  busy_timeout_ = false;
  busy_start_us_ = micros();
  display_.setFullWindow();
  display_.firstPage();
  do {
    // 清屏后调用渲染回调绘制内容（渲染层注册）。
    // 若未注册回调（骨架期），保持清屏兜底，避免显示垃圾数据。
    display_.fillScreen(GxEPD_WHITE);
    if (render_cb_) {
      render_cb_(display_, true);
    }
  } while (display_.nextPage());
  display_.powerOff();
  return !busy_timeout_;
}

// 黑白快速局刷：宿主把「旧画面 / 新画面」分别画到小画布上，
// 差分写入 OLD/NEW，只驱动窗口内发生变化的像素（约 1.5s，不闪全屏）。
bool Display::doPartialRefresh(int16_t x, int16_t y, int16_t w, int16_t h) {
  busy_timeout_ = false;
  busy_start_us_ = micros();

  // x/w 向外对齐到 8 的倍数
  int16_t xa = (x / 8) * 8;
  int16_t wa = ((x + w + 7) / 8) * 8 - xa;
  if (xa + wa > EPD_WIDTH) wa = EPD_WIDTH - xa;
  if (y < 0 || h <= 0 || wa <= 0 || y + h > EPD_HEIGHT) return true; // 区域非法，忽略

  GFXcanvas1 old_canvas(wa, h);
  GFXcanvas1 new_canvas(wa, h);
  uint8_t* ob = old_canvas.getBuffer();
  uint8_t* nb = new_canvas.getBuffer();
  if (ob == nullptr || nb == nullptr) {
    Serial.println("[display] 局刷画布分配失败");
    epd::diagNote(epd::LogLevel::Error, "display", "partial canvas alloc failed");
    return false;
  }
  old_canvas.fillScreen(0);
  new_canvas.fillScreen(0);
  partial_render_cb_(old_canvas, xa, y, wa, h, true);
  partial_render_cb_(new_canvas, xa, y, wa, h, false);

  // 画布：1=黑；线上数据：1=白、0=黑 → 按位取反
  const size_t n = (size_t)(wa / 8) * (size_t)h;
  for (size_t i = 0; i < n; i++) {
    ob[i] = (uint8_t)~ob[i];
    nb[i] = (uint8_t)~nb[i];
  }

  bool ok = display_.epd2.kwPartialUpdate(xa, y, wa, h, ob, nb);
  if (!ok) {
    // 局刷耗时异常（波形不对）：已对面板施加了错误驱动，必须停用局刷并全刷修复
    kw_partial_failed_ = true;
    Serial.println("[display] 局刷耗时异常，停用局刷并全刷修复");
    epd::diagNote(epd::LogLevel::Warn, "display", "partial disabled");
    return fullRefresh();
  }
  if (busy_timeout_) return false;
  if (partial_done_cb_) partial_done_cb_();
  return true;
}
// BUSY 等待期间回调（由 GxEPD2 在 _waitWhileBusy 轮询中调用），检测是否超时。
void Display::busyCallbackStatic(const void* param) {
  if (param) {
    Display* self = (Display*)param;
    self->busyCallback();
  }
}

void Display::busyCallback() {
  if (busy_timeout_) return;
  if (micros() - busy_start_us_ > kBusyTimeoutUs) {
    busy_timeout_ = true;
  }
}

// 全刷：带 BUSY 超时恢复（复位+重试，二次失败进 Error 状态）
bool Display::fullRefresh() {
  if (state_ == DisplayState::Error) return false;

  // 第一次尝试
  bool ok = doFullRefresh();
  if (ok) return true;

  // BUSY 超时 → 复位面板 → 重试一次
  Serial.println("[display] 全刷失败，复位面板重试...");
  display_.init(115200); // 重新初始化（内部会复位面板）
  ok = doFullRefresh();
  if (ok) return true;

  // 二次失败 → 进入「显示异常」状态
  state_ = DisplayState::Error;
  queue_.setErrorState(true);
  Serial.println("[display] 全刷二次失败，进入显示异常状态");
  epd::diagNote(epd::LogLevel::Error, "display", "full refresh failed");
  return false;
}

bool Display::partialRefresh(int16_t x, int16_t y, int16_t w, int16_t h) {
  if (state_ == DisplayState::Error) return false;

  // 未注册局刷回调：无法做黑白局刷，降级为整屏重绘 + 全刷
  if (partial_render_cb_ == nullptr) {
    return fullRefresh();
  }
  // 局刷已被判定不可用：跳过（时钟随下一次全刷更新），避免反复错误驱动面板
  if (kw_partial_failed_) {
    return true;
  }

  bool ok = doPartialRefresh(x, y, w, h);
  if (ok) return true;

  // 复位重试一次
  Serial.println("[display] 局刷失败，复位面板重试...");
  display_.init(115200);
  ok = doPartialRefresh(x, y, w, h);
  if (ok) return true;

  // 局刷仍失败：退回整屏全刷（全刷自带重试与异常状态处理）
  Serial.println("[display] 局刷二次失败，退回全刷");
  return fullRefresh();
}
// 处理刷新队列：执行队首请求（含节流），返回是否执行了刷新
bool Display::pollQueue() {
  if (state_ == DisplayState::Error) return false;

  const epd::RefreshRequest* req = queue_.dequeue();
  if (req == nullptr) return false; // 队空或节流中

  bool ok = false;
  if (req->type == epd::RefreshType::Full) {
    ok = fullRefresh();
  } else {
    ok = partialRefresh(req->region.x, req->region.y, req->region.w, req->region.h);
  }

  if (ok) {
    queue_.notifyExecuted(*req);
  } else if (state_ == DisplayState::Error) {
    // 显示异常：请求保留在队列中（未出队），等待恢复后重试
  }
  return ok;
}

void Display::prepareForDeepSleep() {
  // 回到全刷模式后断电、0x07 深度睡眠。RST 保持高，不在睡眠期间按住复位。
  display_.epd2.shutdownForSleep();
  delay(20);
  SPI.end();
  driveSleepPins();
  for (gpio_num_t pin : kSleepHoldPins) {
    const esp_err_t err = gpio_hold_en(pin);
    if (err != ESP_OK) {
      Serial.printf("[epd] gpio_hold_en(%d) 失败 %d\n", (int)pin, (int)err);
      epd::diagNotef(epd::LogLevel::Error, "epd", "hold gpio %d err %d", (int)pin, (int)err);
    }
  }
  // ESP32-C3 必须两者都开，睡眠期间数字脚才会保持。
  gpio_deep_sleep_hold_en();
  Serial.println("[epd] 引脚已锁定：CS=1 DC=1 RST=1 CLK=0 MOSI=0（RST 高=保持深睡）");
  Serial.flush();
}

void Display::releaseAfterSleep() {
  // 锁定还在时，先把输出寄存器写成睡眠电平，再解锁，管脚不会先掉成默认输入。
  driveSleepPins();
  for (gpio_num_t pin : kSleepHoldPins) {
    gpio_hold_dis(pin);
  }
  gpio_deep_sleep_hold_dis();
}
