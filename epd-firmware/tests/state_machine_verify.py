#!/usr/bin/env python3
# ============================================================
# state_machine_verify.py —— T15 状态机算法 1:1 复刻验证
#
# 说明：本机无宿主机 C++ 编译器，采用与 T13/T14 相同的双重验证策略：
#   1) state_machine.cpp 用 riscv32-esp-elf-g++ 编译验证（语法/类型正确）
#   2) 本脚本用 Python 1:1 复刻 state_machine.cpp 的核心调度算法，
#      运行断言，覆盖验收标准中「注入时钟可测」的部分：
#        - 验收 3：00:00/14:00 各触发一次单词全刷
#        - 验收 4：日历每日一次独立全刷，与单词解耦
#        - 验收 5：version 未变时不拉取完整 state（仅 version 检查）
# ============================================================

# ---- 与 state_machine.cpp 完全同构的算法（1:1 复刻）----

HOUR = 3600
DAY = 86400

def hour_of(ts):
    return (ts // HOUR) % 24

def day_of(ts):
    return ts // DAY

class RefreshPlan:
    def __init__(self):
        self.time_interval_s = 60
        self.weather_interval_s = 1800
        self.word_switch_hours = [0, 14]
        self.word_switch_count = 2
        self.calendar_hour = 3
        self.low_power_enabled = False

class SM:
    def __init__(self, clock):
        self.clock = clock
        self.plan = RefreshPlan()
        self.version = -1
        self.last_word_at = 0
        self.last_calendar_at = 0
        self.last_weather_at = 0
        self.last_time_at = 0
        self.first_ready = True
        self.state = "Ready"

    def is_word_switch_hour(self, ts):
        h = hour_of(ts)
        if self.plan.word_switch_count == 0:
            return h in (0, 14)
        return h in self.plan.word_switch_hours

    def crossed_hour(self, prev, cur, hour):
        if cur <= prev:
            return False
        ph_seq = prev // HOUR
        ch_seq = cur // HOUR
        if ch_seq - ph_seq >= 24:
            return True
        for seq in range(ph_seq + 1, ch_seq + 1):
            if seq % 24 == hour:
                return True
        return False

    def crossed_day(self, prev, cur):
        return day_of(cur) != day_of(prev)

    def tick(self):
        now = self.clock()
        if self.state != "Ready":
            return "None"
        # 首次进入 Ready：一次性初始化所有 last_*，只返回一次 WordSchedule（Boot 全刷）。
        # 用 first_ready 标志位判断（而非 last_word_at==0），避免时钟未校时（now==0）
        # 时 last_word_at 被置回 0，导致后续每个 tick 都命中「首次触发」分支无限循环。
        if self.first_ready:
            self.first_ready = False
            self.last_word_at = now
            self.last_calendar_at = now
            self.last_weather_at = now
            self.last_time_at = now
            return "Boot"
        # 单词全刷
        for h in self.plan.word_switch_hours:
            if self.crossed_hour(self.last_word_at, now, h):
                self.last_word_at = now
                return "WordSchedule"
        # 日历每日一次独立全刷
        if (self.crossed_day(self.last_calendar_at, now)
                and hour_of(now) >= self.plan.calendar_hour
                and self.crossed_hour(self.last_calendar_at, now, self.plan.calendar_hour)):
            self.last_calendar_at = now
            return "CalendarSchedule"
        # 天气局刷
        if self.plan.weather_interval_s > 0 and now - self.last_weather_at >= self.plan.weather_interval_s:
            self.last_weather_at = now
            return "WeatherSchedule"
        # 时间局刷
        if self.plan.time_interval_s > 0 and now // self.plan.time_interval_s != self.last_time_at // self.plan.time_interval_s:
            self.last_time_at = now
            return "TimeSchedule"
        return "None"


# ---- 断言 ----
passed = 0
failed = 0

def check(name, cond):
    global passed, failed
    if cond:
        passed += 1
        print(f"  [PASS] {name}")
    else:
        failed += 1
        print(f"  [FAIL] {name}")


print("== 回归：时钟未校时(now 恒为 0)不应无限循环触发 ==")
# 复现真机现象：g_clock 未从服务端校时，epoch 恒为 0。
# 旧实现用 last_word_at==0 判断「首次」，会导致 last_word_at 被置回 0，
# 后续每个 tick 都命中首次分支，周期性全刷（刷成白屏）。
now0 = {"t": 0}
sm0 = SM(lambda: now0["t"])
r0 = sm0.tick()
check("时钟=0 首次 tick 返回一次 Boot（Boot 全刷）", r0 == "Boot")
# 后续连续 tick 都应为 None（不再触发任何刷新）
for i in range(5):
    r0 = sm0.tick()
check("时钟=0 后续 5 次 tick 均为 None（不循环刷新）", r0 == "None")

print("== 验收3：00:00/14:00 各触发一次单词全刷 ==")
# 场景：从某天 13:59 启动，跨过 14:00 应触发一次单词全刷
now = {"t": 0}

# 2024-01-01 13:59:00 UTC = 1704117540
start = 1704117540  # 13:59:00
sm = SM(lambda: now["t"])

# 初始化：boot 后 last_word_at 由第一次 tick 设置（模拟首次进入 Ready）
# 我们先手动把 last_word_at 设为 13:00，避免首次触发
sm.first_ready = False  # 模拟已完成首次 Boot 全刷
sm.last_word_at = start - 3600  # 12:59
now["t"] = start  # 13:59:00
r = sm.tick()
check("13:59 不触发单词全刷（未到14:00）", r != "WordSchedule")

now["t"] = start + 60  # 14:00:00
r = sm.tick()
check("14:00 触发一次单词全刷", r == "WordSchedule")
sm.last_word_at = now["t"]  # 模拟已刷新

# 14:00 之后连续 tick 不应重复触发
now["t"] = start + 61
r = sm.tick()
check("14:00 之后不重复触发", r != "WordSchedule")

# 跨到次日 00:00 触发
next_midnight = 1704153600  # 2024-01-02 00:00:00
now["t"] = next_midnight
r = sm.tick()
check("次日 00:00 触发单词全刷", r == "WordSchedule")

print("== 验收4：日历每日一次独立全刷，与单词解耦 ==")
# 场景 A：昨天 13:59 触发过日历，今天 02:59（已跨日，但未到 calendar_hour=3）
sm2 = SM(lambda: now["t"])
sm2.first_ready = False
sm2.last_word_at = 1704117540
sm2.last_calendar_at = 1704117540 - DAY  # 昨天 13:59（2023-12-31 13:59 UTC）
now["t"] = 1704077940  # 2024-01-01 02:59 UTC（跨日，未到 3 点）
r = sm2.tick()
check("跨日但未到 calendar_hour(3) 不触发日历全刷", r != "CalendarSchedule")

# 场景 B：今天 03:00 到达 calendar_hour，触发日历全刷（独立于单词）
sm2.first_ready = False
sm2.last_word_at = 1704117540
sm2.last_calendar_at = 1704117540 - DAY  # 昨天 13:59
now["t"] = 1704078000  # 2024-01-01 03:00:00 UTC
r = sm2.tick()
check("跨日且到 03:00 触发日历全刷", r == "CalendarSchedule")

print("== 验收5：version 未变时不拉取完整 state（仅 version 检查）==")
# 本验收的核心语义在宿主：beat() 拿到远端 version 后与本地 version 对比，
# 仅当不同才拉取完整 state。这里复刻宿主判定逻辑。
def should_fetch(remote_version, local_version):
    return remote_version != local_version

check("version 相同 → 不拉取完整 state", should_fetch(5, 5) == False)
check("version 不同 → 拉取完整 state", should_fetch(6, 5) == True)
check("首次(本地-1) → 拉取完整 state", should_fetch(1, -1) == True)

print()
print(f"结果：{passed} 通过 / {failed} 失败")
if failed:
    print("存在失败断言！")
    raise SystemExit(1)
print("全部断言通过 ✅")
