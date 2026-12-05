// ============================================================
// display 模块 —— 驱动抽象层（T13）
//
// 职责：
//   - 封装 GxEPD2_750c_Z08，提供全刷/局刷接口
//   - BUSY 超时检测 + 复位面板 + 重试（失败进「显示异常」状态）
//   - 集成刷新调度队列（优先级/合并/节流/残影）
//
// 局刷说明：三色屏只能对「黑白」内容做快速局刷（约 1.5s，不支持红色），
//   见 epd_kw_partial.h。局刷内容由宿主通过 PartialRenderCallback 绘制到
//   一块小的 1bit 画布上（分别绘制 OLD=屏幕当前内容、NEW=目标内容）。
//
// 设计依据：SDS §8.2（队列/节流/阈值）、§8.4（BUSY 超时/复位）
// ============================================================
#ifndef DISPLAY_H
#define DISPLAY_H

#include <Arduino.h>
#include <GxEPD2_3C.h>
#include "../pins.h"
#include "epd_kw_partial.h"
#include "refresh_queue.h"

// 分页模板：page_height = EPD_PAGE_HEIGHT(16)，避免全屏缓冲 OOM
typedef GxEPD2_3C<GxEPD2_750c_Z08_KW, EPD_PAGE_HEIGHT> EpdDisplay;

// 渲染回调：由渲染层（.ino）注册，在每次刷新分页循环内调用，
// 负责把当前页的内容画到 gfx。is_full 表示全刷 / 局刷。
// 回调内部可调用 g_cn_font.drawText 等绘制中文。
typedef void (*RenderCallback)(Adafruit_GFX& gfx, bool is_full);

// 局刷渲染回调：把局刷区域 (x,y,w,h) 的内容画到 canvas。
//   canvas 的原点 (0,0) 对应屏幕坐标 (x,y)；回调需自行做坐标平移。
//   canvas 为 1bit：颜色 1 = 黑，0 = 白（先清成白，只需画黑色）。
//   is_old=true  画「屏幕当前正在显示」的内容（上一次画面）
//   is_old=false 画「目标」内容（新画面）
typedef void (*PartialRenderCallback)(Adafruit_GFX& canvas, int16_t x, int16_t y,
                                      int16_t w, int16_t h, bool is_old);
// 局刷成功后调用（宿主据此把「目标内容」记为「当前显示内容」）
typedef void (*PartialDoneCallback)();

// 显示状态
enum class DisplayState : uint8_t {
  Ok = 0,        // 正常
  Error = 1,     // 显示异常（BUSY 超时二次失败）
};

// display 模块（封装 GxEPD2 + 刷新队列 + BUSY 恢复）
class Display {
 public:
  Display();

  // 初始化（默认 SPI + 最简 init）。
  // clear_screen 为 false 时不整屏刷新，供深睡醒来后只局刷时钟。
  bool init(bool clear_screen = true);

  // 全屏刷新：绘制整屏（黑白红三色位图由调用方用 GFX 绘制，这里仅执行刷新）
  // 返回 true 成功 / false 失败（BUSY 超时二次失败）
  bool fullRefresh();

  // 局部刷新：只刷新指定区域（x/y/w/h，x/w 会向外对齐到 8 的倍数）。
  // 区域内只能是黑白内容。未注册局刷回调时降级为全刷。
  bool partialRefresh(int16_t x, int16_t y, int16_t w, int16_t h);

  // 获取底层 GFX 显示对象（供渲染层绘制）
  EpdDisplay& gfx() { return display_; }

  // 注册渲染回调（渲染层在 setup 时调用一次）。
  // 之后每次 fullRefresh 都会在分页循环内调用该回调绘制内容。
  void setRenderCallback(RenderCallback cb) { render_cb_ = cb; }

  // 注册局刷回调（渲染层在 setup 时调用一次）
  void setPartialCallbacks(PartialRenderCallback render, PartialDoneCallback done) {
    partial_render_cb_ = render;
    partial_done_cb_ = done;
  }

  // 显示状态
  DisplayState state() const { return state_; }

  // 刷新队列（供调度层入队）
  epd::RefreshQueue& queue() { return queue_; }

  // 处理队列：执行队首请求（含节流），返回是否执行了刷新
  bool pollQueue();

  // 深睡前关断面板并锁住控制线。调用后不要再操作屏幕或这些 GPIO。
  // RST 高、CS 高、DC 高（GPIO2 唤醒时必须为高）、CLK/MOSI 低。
  void prepareForDeepSleep();

  // 深睡唤醒后、init 之前调用。冷启动调用也安全。
  // 先把引脚设回睡眠电平，再解除锁定，避免 CS 在解锁瞬间掉成低脉冲。
  void releaseAfterSleep();

 private:
  // BUSY 超时恢复：复位面板 + 重试一次，二次失败置 Error 状态
  bool doFullRefresh();
  bool doPartialRefresh(int16_t x, int16_t y, int16_t w, int16_t h);

  // BUSY 超时检测（SDS §8.4）：GxEPD2 超时仅打印不报错，通过 busy 回调自检。
  static void busyCallbackStatic(const void* param);
  void busyCallback();

  EpdDisplay display_;
  epd::RefreshQueue queue_;
  DisplayState state_;
  RenderCallback render_cb_ = nullptr; // 渲染回调（渲染层注册）
  PartialRenderCallback partial_render_cb_ = nullptr; // 局刷渲染回调
  PartialDoneCallback partial_done_cb_ = nullptr;     // 局刷完成回调

  bool kw_partial_failed_ = false;                 // 黑白局刷耗时异常 → 停用局刷
  bool busy_timeout_ = false;                      // 本次刷新是否 BUSY 超时
  uint32_t busy_start_us_ = 0;                     // 本次刷新 BUSY 等待起始
  static const uint32_t kBusyTimeoutUs = 30000000; // 30s（三色屏全刷约 17s，留足余量）

  // 系统时钟（毫秒），供刷新队列使用
  class SysClock : public epd::Clock {
   public:
    uint32_t millis() const override { return ::millis(); }
  };
  SysClock sys_clock_;
};

// 全局显示实例
extern Display epd_display;

#endif // DISPLAY_H
