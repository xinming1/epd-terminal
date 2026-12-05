// ============================================================
// state_machine 实现（T15 主状态机，平台无关纯 C++）
// ============================================================
#include "state_machine.h"

namespace epd {

// 本地时区偏移（秒）。ESP32 无 RTC 电池，时间由服务端 time 字段校准后由
// 宿主维护「本地 epoch 秒」。这里为纯逻辑模块，时区偏移由宿主在注入 clock
// 前处理；本模块只消费「已修正到本地时区的 epoch 秒」。
// 为便于单测，此处直接按本地时间语义解析（clock.now() 即本地 epoch 秒）。

StateMachine::StateMachine(const AppClock& clock) : clock_(clock) {}

void StateMachine::boot(bool has_config) {
  state_ = has_config ? AppState::Connecting : AppState::Configuring;
  boot_at_ = clock_.now();
  // 首次启动即触发一次全刷（渲染初始画面）
  last_word_at_ = 0;
  last_calendar_at_ = 0;
  last_weather_at_ = 0;
  last_time_at_ = 0;
  first_ready_ = true;  // 重置首次 Ready 标志
}

uint8_t StateMachine::hourOf(uint32_t ts) const {
  // epoch 秒 → 本地小时（假设 clock 已含时区修正）
  return (ts / 3600) % 24;
}

uint32_t StateMachine::dayOf(uint32_t ts) const {
  // epoch 秒 → 本地「日」序号（自 epoch 起的天数）
  return ts / 86400;
}

bool StateMachine::isWordSwitchHour(uint32_t ts) const {
  uint8_t h = hourOf(ts);
  for (uint8_t i = 0; i < plan_.word_switch_count; ++i) {
    if (plan_.word_switch_hours[i] == h) return true;
  }
  // 若服务端未下发 word_switch_hours，回退默认 0/14
  if (plan_.word_switch_count == 0) {
    return (h == 0 || h == 14);
  }
  return false;
}

bool StateMachine::crossedHour(uint32_t prev, uint32_t cur, uint8_t hour) const {
  // 判定在 (prev, cur] 内是否跨过了「整点 hour」。
  // 稳健实现：用「绝对小时序号」（自 epoch 起的小时数）扫描 prev 之后
  // 到 cur 之间的每个整点，看是否存在 seq%24==hour。
  // 优点：prev 恰好是整点第一秒时不会误判（该整点已计入 prev，不在 (prev,cur] 内）。
  if (cur <= prev) return false;
  uint32_t ph_seq = prev / 3600; // prev 所在小时的绝对序号
  uint32_t ch_seq = cur / 3600;  // cur 所在小时的绝对序号
  // 保护：若跨度超过 24 个整点，必然覆盖全部 0~23 小时，直接判命中
  if (ch_seq - ph_seq >= 24) return true;
  for (uint32_t seq = ph_seq + 1; seq <= ch_seq; ++seq) {
    if (seq % 24 == hour) return true;
  }
  return false;
}

bool StateMachine::crossedDay(uint32_t prev, uint32_t cur) const {
  return dayOf(cur) != dayOf(prev);
}

RefreshTrigger StateMachine::tick(bool key_pressed, bool key_long_press) {
  uint32_t now = clock_.now();

  // ---- IO3 交互 ----
  // key_pressed：当前是否按下；key_long_press：本次是否判定为长按（由宿主边沿计时后传入）。
  // 简化：宿主负责区分短按/长按（边沿 + 计时），这里消费结果。
  if (key_long_press) {
    // 长按 → 进入设置模式（或退出设置）
    state_ = (state_ == AppState::Settings) ? AppState::Ready : AppState::Settings;
    return RefreshTrigger::Manual; // 进/出设置也触发一次刷新（显示设置页/恢复）
  }
  if (key_pressed && !key_was_pressed_) {
    // 短按（上升沿）→ 手动全刷。
    // 已有画面时宿主不传入这次短按，改为联网同步；长按、双击不经过这里。
    key_was_pressed_ = true;
    last_time_at_ = now;
    return RefreshTrigger::Manual;
  }
  key_was_pressed_ = key_pressed;

  // ---- 状态机主流程 ----
  if (state_ != AppState::Ready) {
    // 非 Ready 状态（Boot/Configuring/Connecting/Settings/Sleeping/Error）
    // 由宿主处理，不进入业务刷新调度，避免未就绪/错误时触发 first_ready_ 覆盖画面
    return RefreshTrigger::None;
  }

  // ---- 按 refresh_plan 判定触发 ----
  // 首次进入 Ready：只触发「一次」Boot 全刷，并一次性初始化所有 last_* 为
  // 当前时刻。用 first_ready_ 标志位判断，避免用 last_word_at_==0 判断——
  // 当系统时钟尚未校时（now==0）时，last_word_at_ 会被置回 0，导致「首次触发」
  // 分支在后续每个 tick 都命中，造成周期性连续全刷（刷成白屏）。
  if (first_ready_) {
    first_ready_ = false;
    last_word_at_ = now;
    last_calendar_at_ = now;
    last_weather_at_ = now;
    last_time_at_ = now;
    return RefreshTrigger::Boot; // Boot 首次全刷
  }

  // 1) 单词全刷：00:00 / 14:00（跨小时边界触发一次）
  for (uint8_t i = 0; i < plan_.word_switch_count; ++i) {
    if (crossedHour(last_word_at_, now, plan_.word_switch_hours[i])) {
      last_word_at_ = now;
      return RefreshTrigger::WordSchedule;
    }
  }
  // 默认 0/14（未下发时）
  if (plan_.word_switch_count == 0) {
    if (crossedHour(last_word_at_, now, 0) || crossedHour(last_word_at_, now, 14)) {
      last_word_at_ = now;
      return RefreshTrigger::WordSchedule;
    }
  }

  // 2) 日历每日一次独立全刷（跨日 + 命中 calendar_hour）
  if (crossedDay(last_calendar_at_, now) &&
      hourOf(now) >= plan_.calendar_hour &&
      crossedHour(last_calendar_at_, now, plan_.calendar_hour)) {
    last_calendar_at_ = now;
    return RefreshTrigger::CalendarSchedule;
  }

  // 3) 天气局刷：间隔达 weather_interval_s
  if (plan_.weather_interval_s > 0 &&
      now - last_weather_at_ >= plan_.weather_interval_s) {
    last_weather_at_ = now;
    return RefreshTrigger::WeatherSchedule;
  }

  // 4) 时间局刷：按 time_interval_s 的「整点边界」触发（间隔 60s 即每分钟 :00 刷新），
  //    保证屏幕上的 HH:MM 与实际时间一致，而不是「距上次刷新满 60s」导致最多滞后近 1 分钟。
  if (plan_.time_interval_s > 0 &&
      now / plan_.time_interval_s != last_time_at_ / plan_.time_interval_s) {
    last_time_at_ = now;
    return RefreshTrigger::TimeSchedule;
  }

  return RefreshTrigger::None;
}

void StateMachine::noteContentDrawn() {
  uint32_t now = clock_.now();
  first_ready_ = false;
  last_word_at_ = now;
  last_calendar_at_ = now;
  last_weather_at_ = now;
  last_time_at_ = now;
}

void StateMachine::onFetchDone(bool version_changed) {
  // version 变化 → 下次 tick 由宿主触发一次 VersionChanged 全刷
  // 这里仅记录；实际「拉取完整 state」动作由宿主依据 version 对比决定。
  // 为满足验收「version 未变时不拉取完整 state」，宿主在调用 onFetchDone 前
  // 已用 beat() 拿到远端 version 并与本地 version_ 对比。
  (void)version_changed;
}

} // namespace epd
