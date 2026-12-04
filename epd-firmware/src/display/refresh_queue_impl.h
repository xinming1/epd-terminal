// ============================================================
// refresh_queue 实现（header-only，纯算法，便于 gcc 单测）
// ============================================================
#ifndef REFRESH_QUEUE_IMPL_H
#define REFRESH_QUEUE_IMPL_H

#include "refresh_queue.h"

namespace epd {

// 查找同区域（相交）且同为局刷的可合并请求；返回索引，-1 表示无
inline int RefreshQueue::findMergeable(const RefreshRequest& req) const {
  if (req.type != RefreshType::Partial) return -1;
  for (size_t i = 0; i < size_; ++i) {
    const RefreshRequest& q = queue_[i];
    if (q.type != RefreshType::Partial) continue;
    // 时间窗口内 + 区域相交 → 可合并
    if (req.timestamp_ms - q.timestamp_ms <= cfg_.merge_window_ms &&
        q.region.overlaps(req.region)) {
      return static_cast<int>(i);
    }
  }
  return -1;
}

inline bool RefreshQueue::enqueue(const RefreshRequest& req) {
  if (error_state_) return false; // 异常状态下拒绝新请求

  // 1. 局刷合并：同区域短时间内的局刷合并为一次（保留更高优先级）
  int m = findMergeable(req);
  if (m >= 0) {
    // 合并：取优先级更高者、区域取并集（简化：保留已存在请求的优先级与区域，
    // 仅更新时间戳与翻转比，避免重复刷新同区域）
    RefreshRequest& q = queue_[m];
    if (req.priority < q.priority) q.priority = req.priority;
    q.flipped_ratio = (q.flipped_ratio > req.flipped_ratio) ? q.flipped_ratio : req.flipped_ratio;
    q.timestamp_ms = req.timestamp_ms;
    return false; // 已合并，无需新增
  }

  // 2. 队满：丢弃最低优先级请求
  if (size_ >= kMaxQueue) {
    // 找到最低优先级（数值最大）的下标
    size_t worst = 0;
    for (size_t i = 1; i < size_; ++i) {
      if (queue_[i].priority > queue_[worst].priority) worst = i;
    }
    // 新请求优先级更高才替换，否则丢弃
    if (req.priority < queue_[worst].priority) {
      queue_[worst] = req;
    }
    return true;
  }

  // 3. 入队（插入排序：按优先级升序）
  size_t pos = size_;
  for (size_t i = 0; i < size_; ++i) {
    if (req.priority < queue_[i].priority) { pos = i; break; }
  }
  for (size_t i = size_; i > pos; --i) queue_[i] = queue_[i - 1];
  queue_[pos] = req;
  ++size_;
  return true;
}

inline const RefreshRequest* RefreshQueue::dequeue() {
  if (size_ == 0) return nullptr;
  if (error_state_) return nullptr;

  // 节流：距离上次实际刷新不足 min_interval_ms，延迟（返回 nullptr）
  if (has_executed_) {
    uint32_t elapsed = clock_.millis() - last_executed_ms_;
    if (elapsed < cfg_.min_interval_ms) return nullptr;
  }
  return &queue_[0];
}

inline void RefreshQueue::notifyExecuted(const RefreshRequest& req) {
  last_executed_ms_ = clock_.millis();
  has_executed_ = true;

  // 更新局刷计数器
  if (req.type == RefreshType::Partial) {
    ++partial_count_;
  } else {
    partial_count_ = 0; // 全刷清残影，计数器归零
  }

  // 出队（队首）
  for (size_t i = 0; i + 1 < size_; ++i) queue_[i] = queue_[i + 1];
  --size_;

  // 残影管理：局刷计数达阈值 → 无条件插入一次全刷清残影（即使队列已空）
  // （翻转面积占比超阈值在 enqueue 时由调用方改发全刷，此处仅处理计数阈值）
  if (needFullRefresh()) {
    RefreshRequest full;
    full.type = RefreshType::Full;
    full.priority = RefreshPriority::WordCalendarFull;
    full.timestamp_ms = clock_.millis();
    if (size_ < kMaxQueue) {
      for (size_t i = size_; i > 0; --i) queue_[i] = queue_[i - 1];
      queue_[0] = full;
      ++size_;
    }
  }
}

} // namespace epd

#endif // REFRESH_QUEUE_IMPL_H
