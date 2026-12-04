// ============================================================
// refresh_queue —— 刷新调度队列（T13）
//
// 设计依据：SDS §8.2（刷新调度队列与节流）
//   - 优先级：手动全刷 > 单词/日历全刷 > 天气局刷 > 时间局刷
//   - 同区域短时间内的多次局刷合并为一次
//   - 两次实际刷新间隔 ≥ 3s（节流）
//   - 局刷计数器达阈值（默认 10）插入一次全刷清残影
//   - 翻转面积占比 > 阈值（默认 50%）提前触发全刷
//
// 本文件为「平台无关纯 C++」，不依赖 Arduino / GxEPD2，
// 便于用 gcc 独立编译做单元测试（验收标准全部可单测）。
// ============================================================
#ifndef REFRESH_QUEUE_H
#define REFRESH_QUEUE_H

#include <stdint.h>
#include <stddef.h>

namespace epd {

// 刷新类型
enum class RefreshType : uint8_t {
  Full = 0,    // 全屏刷新
  Partial = 1, // 局部刷新
};

// 刷新优先级（数值越小优先级越高）
enum class RefreshPriority : uint8_t {
  ManualFull = 0,      // 手动全刷（IO3 短按）——最高
  WordCalendarFull = 1,// 单词/日历全刷
  WeatherPartial = 2,  // 天气局刷
  TimePartial = 3,     // 时间局刷——最低
};

// 局刷区域（x/y/w/h，均为像素坐标；服务端已保证 x/w 为 8 的倍数）
struct Region {
  int16_t x;
  int16_t y;
  int16_t w;
  int16_t h;

  Region() : x(0), y(0), w(0), h(0) {}
  Region(int16_t x_, int16_t y_, int16_t w_, int16_t h_)
      : x(x_), y(y_), w(w_), h(h_) {}

  // 判断两个区域是否相交（用于同区合并）
  bool overlaps(const Region& o) const {
    return !(x + w <= o.x || o.x + o.w <= x || y + h <= o.y || o.y + o.h <= y);
  }
};

// 一次刷新请求
struct RefreshRequest {
  RefreshType type;
  RefreshPriority priority;
  Region region;          // 局刷区域（全刷时忽略）
  uint32_t timestamp_ms;  // 入队时间（由时钟注入）
  // 翻转面积占比（0~100，用于「大面积翻转提前全刷」判断；局刷时有效）
  uint8_t flipped_ratio;

  RefreshRequest()
      : type(RefreshType::Full),
        priority(RefreshPriority::TimePartial),
        region(),
        timestamp_ms(0),
        flipped_ratio(0) {}
};

// 抽象时钟接口（可注入 mock 时钟做单测）
class Clock {
 public:
  virtual ~Clock() = default;
  virtual uint32_t millis() const = 0;
};

// 刷新队列（模板化核心逻辑，纯算法，无硬件依赖）
class RefreshQueue {
 public:
  // 配置参数（与 SDS §8.2 对齐）
  struct Config {
    uint32_t min_interval_ms;       // 两次实际刷新最小间隔 3s
    uint8_t partial_before_full;    // 局刷计数阈值，达此值触发全刷
    uint8_t flip_ratio_threshold;   // 翻转面积占比阈值（%），超此值提前全刷
    uint32_t merge_window_ms;       // 同区局刷合并时间窗口

    Config()
        : min_interval_ms(3000),
          partial_before_full(10),
          flip_ratio_threshold(50),
          merge_window_ms(3000) {}
  };

  explicit RefreshQueue(const Clock& clock, const Config& cfg = Config())
      : clock_(clock), cfg_(cfg) {}

  // 入队一次刷新请求。返回被合并/丢弃还是入队。
  // 返回 true 表示需要「立即调度」（队首有新请求）；false 表示已合并无需新增。
  bool enqueue(const RefreshRequest& req);

  // 取出当前应执行的刷新请求（队首最高优先级）。
  // 节流：距离上次实际刷新不足 min_interval_ms 时返回 nullptr（延迟执行）。
  // 出队后返回该请求指针（队列内部保留），供执行层读取。
  const RefreshRequest* dequeue();

  // 执行层在完成一次实际刷新后调用，记录时间并更新局刷计数器。
  void notifyExecuted(const RefreshRequest& req);

  // 当前待执行请求数（诊断用）
  size_t pendingCount() const { return size_; }

  // 局刷计数器当前值（诊断/单测用）
  uint8_t partialCount() const { return partial_count_; }

  // 是否处于「显示异常」状态（BUSY 超时二次失败后由上层置位）
  bool inErrorState() const { return error_state_; }
  void setErrorState(bool e) { error_state_ = e; }

 private:
  // 查找同区域可合并的局刷请求
  int findMergeable(const RefreshRequest& req) const;
  // 是否需要触发全刷清残影（partial_before_full == 0 表示关闭自动清残影全刷）
  bool needFullRefresh() const {
    return cfg_.partial_before_full > 0 && partial_count_ >= cfg_.partial_before_full;
  }

  const Clock& clock_;
  Config cfg_;

  static const size_t kMaxQueue = 16; // 队列上限（墨水屏刷新请求极少，16 足够）
  RefreshRequest queue_[kMaxQueue];
  size_t size_ = 0;

  uint32_t last_executed_ms_ = 0; // 上次实际刷新时间
  bool has_executed_ = false;
  uint8_t partial_count_ = 0;     // 局刷计数器
  bool error_state_ = false;
};

} // namespace epd

#endif // REFRESH_QUEUE_H
