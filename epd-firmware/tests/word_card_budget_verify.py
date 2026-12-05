#!/usr/bin/env python3
# ============================================================
# word_card_budget_verify.py
#
# 复刻 modules.cpp 里 budgetStackedCards 的整数规则（不含字号测量）：
#   - 两张卡先用大号高度；加起来放进词区就不缩小；
#   - 放不下时只把当前更高、且还是大号的那张降到小号，再量一次；
#   - 高度相同先降上面那张；
#   - 小号后仍超出则按比例分，两张高度之和始终等于词区高度。
# need[i] 是 (大号高度, 小号高度)。
# ============================================================
import sys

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


def budget(need, module_h):
    level = [0, 0]
    hs = [0, 0]
    for _ in range(3):
        for i in range(2):
            hs[i] = need[i][level[i]]
            if hs[i] < 0:
                hs[i] = 0
        if hs[0] + hs[1] <= module_h:
            break
        pick = None
        if level[0] < 1 and level[1] < 1:
            pick = 0 if hs[0] >= hs[1] else 1
        elif level[0] < 1:
            pick = 0
        elif level[1] < 1:
            pick = 1
        else:
            break
        level[pick] = 1
    total = hs[0] + hs[1]
    if total <= module_h:
        extra = module_h - total
        ch0 = hs[0] + extra // 2
        ch1 = module_h - ch0
    else:
        ch0 = (module_h * hs[0] // total) if total else module_h // 2
        if ch0 < 1:
            ch0 = 1
        if ch0 > module_h - 1:
            ch0 = module_h - 1
        ch1 = module_h - ch0
    return level, [ch0, ch1], hs


print("== 上下词卡分高度 ==")

# 上面例句长、下面很短：词区够用，两张都保持大号，多出来的空隙平分，上面更高。
level, hs, used = budget([(240, 200), (140, 100)], 416)
check("上面长下面短：都不缩小", level == [0, 0])
check("上面长下面短：用的是大号高度", used == [240, 140])
check("上面长下面短：上面分到的高度大于下面", hs[0] > hs[1])
check("上面长下面短：上面比内容更高（分到空隙）", hs[0] > 240)
check("上面长下面短：高度之和等于词区", hs[0] + hs[1] == 416)
check("上面长下面短：具体分配 258/158", hs == [258, 158])

# 两张都偏高，但只把更高的上面降一档就放得下。下面保持大号。
level, hs, used = budget([(240, 190), (180, 160)], 416)
check("只缩小更高的上面", level == [1, 0])
check("下面仍用大号", used[1] == 180)
check("缩小后高度之和等于词区", sum(hs) == 416)

# 下面更高时，只缩小下面。
level, hs, used = budget([(180, 150), (250, 200)], 416)
check("只缩小更高的下面", level == [0, 1])
check("上面仍用大号", used[0] == 180)
check("只缩下面后高度之和等于词区", sum(hs) == 416)

# 两张一样高：先降上面。降一档后放得下，下面不动。
level, hs, _ = budget([(220, 180), (220, 200)], 416)
check("一样高时先缩小上面", level == [1, 0])

# 先降更高的一张仍超出，再降另一张。
level, hs, used = budget([(250, 210), (240, 200)], 416)
check("两张都长：两张都降到小号", level == [1, 1])
check("两张都长：用的是小号高度", used == [210, 200])
check("两张都长：高度之和等于词区", sum(hs) == 416)

# 小号后仍然超出：按比例分，不把某一张分成 0。
level, hs, _ = budget([(300, 260), (290, 250)], 400)
check("小号仍超出：保持小号", level == [1, 1])
check("小号仍超出：按比例且上面更高", hs[0] > hs[1])
check("小号仍超出：高度之和等于词区", sum(hs) == 400)
check("小号仍超出：具体分配 203/197", hs == [203, 197])

print()
print(f"结果：{passed} 通过 / {failed} 失败")
if failed:
    print("存在失败断言！")
    sys.exit(1)
print("全部断言通过")
