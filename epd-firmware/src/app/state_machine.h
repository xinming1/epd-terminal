// ============================================================
// state_machine —— 主状态机（T15）
//
// 职责：上电 → 读 NVS → 配网/拉取 → 渲染 → 按 refresh_plan 执行主循环。
//   包含 IO3 交互（短按全刷/长按进设置）与低功耗（deep sleep + RTC 唤醒）。
//
// 设计依据：设计文档 §4.2（状态机）、§4.3（IO3）、§4.4（低功耗）、§6.3（刷新策略）；
//   T01 契约（refresh_plan、trigger、word_switch_hours）。
//
// 关键约束（来自设计文档）：
//   - 切词判定在服务端（SDS §5.1），固件不做时段判断，只在 0/14 点触发拉取。
//   - 日历模块每日一次独立全刷，触发时机与单词 00:00/14:00 解耦（子任务文档 §3 已定项 #7）。
//
// 本文件为「平台无关纯 C++」，不依赖 Arduino / WiFi / HTTPClient，
// 便于用 riscv32-esp-elf-g++ / gcc 独立编译做单元测试。
// ============================================================
#ifndef STATE_MACHINE_H
#define STATE_MACHINE_H

#include <stdint.h>
#include <stddef.h>

namespace epd {

// 抽象时钟接口（可注入 mock 时钟做单测）
// 注意：与 display/refresh_queue 的 Clock 命名区分，这里用 AppClock。
// 单位：epoch 秒（本地时区），用于判定 0/14 点、跨日等。
class AppClock {
 public:
  virtual ~AppClock() = default;
  // 当前 Unix 时间戳（秒，本地时区已修正）
  virtual uint32_t now() const = 0;
};

// 应用状态机状态
enum class AppState : uint8_t {
  Boot = 0,          // 上电启动
  Configuring = 1,   // AP 配网中
  Connecting = 2,    // 正在连接 WiFi / 拉取数据
  Ready = 3,         // 已就绪（正常渲染/主循环）
  Settings = 4,      // 设置模式（长按 IO3 进入）
  Sleeping = 5,      // 低功耗休眠（deep sleep）
  Error = 6,         // 错误状态（WiFi 断开 / 服务端不可达 / 显示异常）
};

// 触发一次刷新的原因（用于诊断与单测断言）
enum class RefreshTrigger : uint8_t {
  None = 0,           // 无
  Boot = 1,           // 上电首次渲染
  Manual = 2,         // IO3 短按手动全刷
  WordSchedule = 3,   // 00:00/14:00 单词全刷
  CalendarSchedule = 4, // 日历每日一次独立全刷
  WeatherSchedule = 5,  // 天气局刷
  TimeSchedule = 6,     // 时间局刷
  VersionChanged = 7,   // version 变化后拉取全刷
};

// refresh_plan 的解析结果（从服务端 state 下发，固件内存态）
// 对应 T01 契约 refresh_plan 字段。字段语义见 api-contract.md。
struct RefreshPlan {
  // 时间栏局刷间隔（秒）；0 表示关闭秒级刷新
  uint32_t time_interval_s;
  // 天气局刷间隔（秒）；0 表示关闭
  uint32_t weather_interval_s;
  // 心跳间隔（秒）；默认 300（契约 refresh_plan.heartbeat_interval_sec）
  uint32_t heartbeat_interval_s;
  // 单词切换小时点（数组，含 0 与 14）；固定取 00:00 / 14:00
  uint8_t word_switch_hours[4];
  uint8_t word_switch_count;
  // 日历刷新每日触发小时（独立于单词）；例如每日 03:00
  uint8_t calendar_hour;
  // 是否启用低功耗（deep sleep）
  bool low_power_enabled;

  RefreshPlan()
      : time_interval_s(60),
        weather_interval_s(1800),
        heartbeat_interval_s(300),
        word_switch_count(0),
        calendar_hour(3),
        low_power_enabled(false) {}
};

// 心跳/拉取结果（用于状态机判定下一步）
enum class FetchResult : uint8_t {
  Ok = 0,               // 成功
  Unauthorized = 1,     // 401/40401 → 待重新注册
  ServerUnreachable = 2,// 网络/服务端不可达
  Error = 3,            // 其他错误
};

// 主状态机。核心为平台无关的调度逻辑：
//   - 依据当前时间 + refresh_plan + 上次触发时刻，判定「是否该触发某类刷新」
//   - 依据 version 是否变化，判定「是否拉取完整 state」
// 真正执行 WiFi/HTTP/渲染的动作由宿主（.ino 或测试桩）通过回调完成。
class StateMachine {
 public:
  StateMachine(const AppClock& clock);

  // 初始化状态机（BOOT 阶段调用），传入是否已有配网配置
  void boot(bool has_config);

  // 主循环一次 tick（由宿主周期调用，间隔由宿主决定，例如 1s）。
  // 内部完成：
  //   1) IO3 按键状态迁移（短按/长按）
  //   2) 依据 refresh_plan 判定是否触发刷新（注入时钟）
  //   3) 依据 version 是否变化判定是否拉取完整 state
  // 返回：本次 tick 需要宿主执行的动作（用 out_trigger 表达）。
  RefreshTrigger tick(bool key_pressed, bool key_long_press);

  // 宿主回调结果注入：
  //   - 完成一次拉取后，告知 version 是否变化（用于下次判断）
  void onFetchDone(bool version_changed);
  //   - 内容已画上屏幕：清掉首次 Boot 全刷，并把各类调度锚在当前时刻，
  //     避免刚同步完又立刻再刷一次。
  void noteContentDrawn();
  //   - 设置当前服务端 version（本地已缓存）
  void setVersion(int32_t v) { version_ = v; }
  int32_t version() const { return version_; }

  // 状态访问器
  AppState state() const { return state_; }
  void setState(AppState s) { state_ = s; }

  // refresh_plan 设置（拉取 state 后由宿主解析并注入）
  void setRefreshPlan(const RefreshPlan& plan) { plan_ = plan; }
  const RefreshPlan& plan() const { return plan_; }

  // 上次各类触发的时间戳（用于节流与单测断言）
  uint32_t lastWordAt() const { return last_word_at_; }
  uint32_t lastCalendarAt() const { return last_calendar_at_; }
  uint32_t lastWeatherAt() const { return last_weather_at_; }
  uint32_t lastTimeAt() const { return last_time_at_; }

 private:
  // 判定当前是否到达某个「整点切换」时刻（跨小时边界）
  bool crossedHour(uint32_t prev, uint32_t cur, uint8_t hour) const;
  // 是否已跨日（用于日历每日一次）
  bool crossedDay(uint32_t prev, uint32_t cur) const;
  // 是否命中单词切换小时（00:00/14:00）
  bool isWordSwitchHour(uint32_t ts) const;
  // 当前小时
  uint8_t hourOf(uint32_t ts) const;
  // 当前日期（本地时区的「日」序号，用于跨日判定）
  uint32_t dayOf(uint32_t ts) const;

  const AppClock& clock_;

  AppState state_ = AppState::Boot;
  RefreshPlan plan_;
  int32_t version_ = -1;         // 本地已缓存版本（-1 表示尚未拉取过）

  // 上次各类触发时刻（epoch 秒）
  uint32_t last_word_at_ = 0;
  uint32_t last_calendar_at_ = 0;
  uint32_t last_weather_at_ = 0;
  uint32_t last_time_at_ = 0;
  uint32_t boot_at_ = 0;
  bool first_ready_ = true;  // 是否首次进入 Ready（用于只触发一次 Boot 全刷）

  // IO3 按键去抖与长按计时
  bool key_was_pressed_ = false;
  uint32_t key_press_start_ms_ = 0; // 按下起始（用 clock 秒近似，配合宿主毫秒更佳，这里用秒）
};

} // namespace epd

#endif // STATE_MACHINE_H
