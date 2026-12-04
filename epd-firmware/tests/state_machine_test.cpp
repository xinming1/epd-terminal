// ============================================================
// state_machine 单元测试（编译验证用）
//
// 本文件不定义 main，仅包含 state_machine 的头/实现，验证其在
// ESP32 工具链（riscv32-esp-elf-g++）下能正确编译（语法/类型）。
// 运行时断言由 state_machine_verify.py 用 Python 1:1 复刻算法完成。
// ============================================================
#include "src/app/state_machine.h"

// 一个最小的 fake clock，避免链接时缺符号（仅编译验证，不运行）
namespace {
class FakeClock : public epd::AppClock {
 public:
  uint32_t now() const override { return t_; }
  uint32_t t_ = 0;
};
} // namespace

// 仅实例化，验证符号可编译
epd::StateMachine* make_sm() {
  static FakeClock c;
  static epd::StateMachine sm(c);
  return &sm;
}
