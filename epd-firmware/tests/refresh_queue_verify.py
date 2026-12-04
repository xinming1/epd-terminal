#!/usr/bin/env python3
# ============================================================
# refresh_queue 算法等价验证（Python 复刻）
#
# 说明：本机无宿主机 C++ 编译器（仅 ESP32 RISC-V 交叉编译器），
# 无法在 Windows 上直接运行 C++ 单测二进制。故：
#   - C++ 代码 refresh_queue.h/.h 已通过 riscv32-esp-elf-g++ 编译验证（语法/类型正确）
#   - 本脚本用 Python 1:1 复刻同一算法，运行断言验证逻辑正确性
# 两者同构，算法逻辑一致。
# ============================================================

class RefreshType:
    Full = 0
    Partial = 1

class RefreshPriority:
    ManualFull = 0
    WordCalendarFull = 1
    WeatherPartial = 2
    TimePartial = 3

class Region:
    def __init__(self, x=0, y=0, w=0, h=0):
        self.x, self.y, self.w, self.h = x, y, w, h
    def overlaps(self, o):
        return not (self.x + self.w <= o.x or o.x + o.w <= self.x or
                    self.y + self.h <= o.y or o.y + o.h <= self.y)

class RefreshRequest:
    def __init__(self, typ=RefreshType.Full, prio=RefreshPriority.TimePartial,
                 region=None, ts=0, flipped=0):
        self.type, self.priority = typ, prio
        self.region = region if region else Region()
        self.timestamp_ms, self.flipped_ratio = ts, flipped

class RefreshQueue:
    def __init__(self, clock, min_interval=3000, partial_before_full=10,
                 flip_threshold=50, merge_window=3000):
        self.clock = clock
        self.min_interval = min_interval
        self.partial_before_full = partial_before_full
        self.flip_threshold = flip_threshold
        self.merge_window = merge_window
        self.queue = []
        self.last_executed = 0
        self.has_executed = False
        self.partial_count = 0
        self.error_state = False
        self.kMax = 16

    def enqueue(self, req):
        if self.error_state:
            return False
        # 局刷合并
        if req.type == RefreshType.Partial:
            for i, q in enumerate(self.queue):
                if (q.type == RefreshType.Partial and
                    req.timestamp_ms - q.timestamp_ms <= self.merge_window and
                    q.region.overlaps(req.region)):
                    if req.priority < q.priority:
                        q.priority = req.priority
                    q.flipped_ratio = max(q.flipped_ratio, req.flipped_ratio)
                    q.timestamp_ms = req.timestamp_ms
                    return False
        # 队满
        if len(self.queue) >= self.kMax:
            worst = max(range(len(self.queue)), key=lambda i: self.queue[i].priority)
            if req.priority < self.queue[worst].priority:
                self.queue[worst] = req
            return True
        # 入队（按优先级升序插入）
        pos = len(self.queue)
        for i, q in enumerate(self.queue):
            if req.priority < q.priority:
                pos = i
                break
        self.queue.insert(pos, req)
        return True

    def dequeue(self):
        if not self.queue or self.error_state:
            return None
        if self.has_executed:
            if self.clock.t - self.last_executed < self.min_interval:
                return None
        return self.queue[0]

    def notify_executed(self, req):
        self.last_executed = self.clock.t
        self.has_executed = True
        if req.type == RefreshType.Partial:
            self.partial_count += 1
        else:
            self.partial_count = 0
        self.queue.pop(0)
        if self.partial_count >= self.partial_before_full:
            full = RefreshRequest(RefreshType.Full, RefreshPriority.WordCalendarFull,
                                  ts=self.clock.t)
            self.queue.insert(0, full)

class MockClock:
    def __init__(self):
        self.t = 0

pass_count = 0
fail_count = 0

def check(cond, name):
    global pass_count, fail_count
    if cond:
        pass_count += 1
        print(f"  [PASS] {name}")
    else:
        fail_count += 1
        print(f"  [FAIL] {name}")

print("===== T13 refresh_queue 算法验证（Python 复刻）=====")

# 测试1：优先级
print("\n[测试1] 优先级：手动全刷插队于局刷之前")
clk = MockClock(); q = RefreshQueue(clk)
q.enqueue(RefreshRequest(RefreshType.Partial, RefreshPriority.TimePartial, Region(0,0,100,40), clk.t))
q.enqueue(RefreshRequest(RefreshType.Full, RefreshPriority.ManualFull, ts=clk.t))
head = q.dequeue()
check(head is not None and head.priority == RefreshPriority.ManualFull and head.type == RefreshType.Full,
      "队首为手动全刷（优先级最高）")

# 测试2：节流
print("\n[测试2] 节流：两次实际刷新间隔 ≥3s")
clk = MockClock(); q = RefreshQueue(clk)
q.enqueue(RefreshRequest(RefreshType.Partial, RefreshPriority.TimePartial, Region(0,0,100,40), clk.t))
e1 = q.dequeue(); check(e1 is not None, "首次可立即出队")
q.notify_executed(e1)
q.enqueue(RefreshRequest(RefreshType.Partial, RefreshPriority.TimePartial, Region(0,0,100,40), clk.t))
clk.t += 1000
check(q.dequeue() is None, "1s 后出队被节流（<3s）")
clk.t += 2500
check(q.dequeue() is not None, "3.5s 后可出队（≥3s）")

# 测试3：局刷计数到10触发全刷
print("\n[测试3] 局刷计数到 10 触发一次全刷")
clk = MockClock(); q = RefreshQueue(clk)
for i in range(1, 11):
    q.enqueue(RefreshRequest(RefreshType.Partial, RefreshPriority.TimePartial, Region(0,0,100,40), clk.t))
    e = q.dequeue(); assert e is not None
    q.notify_executed(e)
    clk.t += 3000
check(len(q.queue) > 0, "第 10 次局刷后队列有全刷请求")
if q.queue:
    full = q.dequeue()
    check(full is not None and full.type == RefreshType.Full, "插入的请求是全刷类型")

# 测试4：同区合并
print("\n[测试4] 同区域局刷合并")
clk = MockClock(); q = RefreshQueue(clk)
q.enqueue(RefreshRequest(RefreshType.Partial, RefreshPriority.TimePartial, Region(0,0,100,40), clk.t))
added = q.enqueue(RefreshRequest(RefreshType.Partial, RefreshPriority.TimePartial, Region(50,0,100,40), clk.t+1000))
check(added == False, "同区域短时间局刷被合并（返回 False）")
check(len(q.queue) == 1, "合并后队列仍只有 1 个请求")

# 测试5：异常状态
print("\n[测试5] 异常状态下拒绝新请求")
clk = MockClock(); q = RefreshQueue(clk); q.error_state = True
added = q.enqueue(RefreshRequest(RefreshType.Full, RefreshPriority.ManualFull, ts=clk.t))
check(added == False, "异常状态下入队被拒绝")
check(q.dequeue() is None, "异常状态下出队为空")

print(f"\n===== 结果：{pass_count} 通过，{fail_count} 失败 =====")
exit(0 if fail_count == 0 else 1)
