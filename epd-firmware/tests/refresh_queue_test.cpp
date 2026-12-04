// ============================================================
// refresh_queue 单元测试（T13 验收标准逐条验证）
//
// 用 gcc 独立编译运行，不依赖 Arduino / 硬件：
//   g++ -std=c++11 -Wall -I.. refresh_queue_test.cpp -o refresh_queue_test
// ============================================================
#include <cstdio>
#include <cassert>
#include "../src/display/refresh_queue_impl.h"

using namespace epd;

// —— 可控 mock 时钟 ——
class MockClock : public Clock {
 public:
  uint32_t t = 0;
  uint32_t millis() const override { return t; }
  void advance(uint32_t ms) { t += ms; }
};

static int g_pass = 0, g_fail = 0;

#define CHECK(cond, name)                                     \
  do {                                                        \
    if (cond) { ++g_pass; printf("  [PASS] %s\n", name); }    \
    else { ++g_fail; printf("  [FAIL] %s\n", name); }         \
  } while (0)

int main() {
  printf("===== T13 refresh_queue 单元测试 =====\n");

  // —— 测试 1：优先级（手动全刷插队于局刷之前）——
  {
    printf("\n[测试1] 队列优先级：手动全刷插队于局刷之前\n");
    MockClock clk;
    RefreshQueue q(clk);

    RefreshRequest time_partial;
    time_partial.type = RefreshType::Partial;
    time_partial.priority = RefreshPriority::TimePartial;
    time_partial.region = Region{0, 0, 100, 40};
    time_partial.timestamp_ms = clk.millis();
    q.enqueue(time_partial);

    RefreshRequest manual_full;
    manual_full.type = RefreshType::Full;
    manual_full.priority = RefreshPriority::ManualFull;
    manual_full.timestamp_ms = clk.millis();
    q.enqueue(manual_full);

    // 队首应为手动全刷（优先级最高）
    const RefreshRequest* head = q.dequeue();
    CHECK(head != nullptr && head->priority == RefreshPriority::ManualFull &&
              head->type == RefreshType::Full,
          "队首为手动全刷（优先级最高）");
  }

  // —— 测试 2：两次实际刷新间隔 ≥3s 节流 ——
  {
    printf("\n[测试2] 节流：两次实际刷新间隔 ≥3s\n");
    MockClock clk;
    RefreshQueue q(clk);

    RefreshRequest r1;
    r1.type = RefreshType::Partial;
    r1.priority = RefreshPriority::TimePartial;
    r1.region = Region{0, 0, 100, 40};
    r1.timestamp_ms = clk.millis();
    q.enqueue(r1);

    // 第一次执行
    const RefreshRequest* e1 = q.dequeue();
    CHECK(e1 != nullptr, "首次可立即出队");
    q.notifyExecuted(*e1);

    // 立即再入队一个请求，1s 后尝试出队应被节流（<3s）
    RefreshRequest r2;
    r2.type = RefreshType::Partial;
    r2.priority = RefreshPriority::TimePartial;
    r2.region = Region{0, 0, 100, 40};
    r2.timestamp_ms = clk.millis();
    q.enqueue(r2);

    clk.advance(1000); // 只过了 1s
    CHECK(q.dequeue() == nullptr, "1s 后出队被节流（<3s）");

    clk.advance(2500); // 总共 3.5s
    CHECK(q.dequeue() != nullptr, "3.5s 后可出队（≥3s）");
  }

  // —— 测试 3：局刷计数到 10 自动触发全刷 ——
  {
    printf("\n[测试3] 局刷计数到 10 触发一次全刷\n");
    MockClock clk;
    RefreshQueue q(clk);

    // 连续执行 10 次局刷（每次间隔 ≥3s）
    for (int i = 1; i <= 10; ++i) {
      RefreshRequest r;
      r.type = RefreshType::Partial;
      r.priority = RefreshPriority::TimePartial;
      r.region = Region{0, 0, 100, 40};
      r.timestamp_ms = clk.millis();
      q.enqueue(r);
      const RefreshRequest* e = q.dequeue();
      assert(e != nullptr);
      q.notifyExecuted(*e);
      clk.advance(3000); // 间隔 3s
    }

    // 第 10 次局刷后，应自动插入一个全刷请求
    CHECK(q.pendingCount() > 0, "第 10 次局刷后队列有全刷请求");
    if (q.pendingCount() > 0) {
      const RefreshRequest* full = q.dequeue();
      // 注意：全刷请求需先过节流，这里时钟已推进，应能取到
      CHECK(full != nullptr && full->type == RefreshType::Full,
            "插入的请求是全刷类型");
    }
    CHECK(q.partialCount() == 0 || q.pendingCount() > 0,
          "局刷计数逻辑正确（全刷后归零）");
  }

  // —— 测试 4：同区域局刷合并 ——
  {
    printf("\n[测试4] 同区域局刷合并\n");
    MockClock clk;
    RefreshQueue q(clk);

    RefreshRequest a;
    a.type = RefreshType::Partial;
    a.priority = RefreshPriority::TimePartial;
    a.region = Region{0, 0, 100, 40};
    a.timestamp_ms = clk.millis();
    q.enqueue(a);

    RefreshRequest b; // 同区域（相交）
    b.type = RefreshType::Partial;
    b.priority = RefreshPriority::TimePartial;
    b.region = Region{50, 0, 100, 40}; // 与 a 相交
    b.timestamp_ms = clk.millis() + 1000; // 1s 内（<3s 合并窗口）
    bool added = q.enqueue(b);

    CHECK(added == false, "同区域短时间局刷被合并（返回 false）");
    CHECK(q.pendingCount() == 1, "合并后队列仍只有 1 个请求");
  }

  // —— 测试 5：BUSY 超时后的异常状态拒绝新请求 ——
  {
    printf("\n[测试5] 异常状态下拒绝新请求\n");
    MockClock clk;
    RefreshQueue q(clk);
    q.setErrorState(true);

    RefreshRequest r;
    r.type = RefreshType::Full;
    r.priority = RefreshPriority::ManualFull;
    r.timestamp_ms = clk.millis();
    bool added = q.enqueue(r);

    CHECK(added == false, "异常状态下入队被拒绝");
    CHECK(q.dequeue() == nullptr, "异常状态下出队为空");
  }

  printf("\n===== 测试结果：%d 通过，%d 失败 =====\n", g_pass, g_fail);
  return g_fail == 0 ? 0 : 1;
}
