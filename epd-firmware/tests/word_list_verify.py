#!/usr/bin/env python3
# ============================================================
# word_list_verify.py —— 单词列表放置算法 1:1 复刻验证
#
# 复刻 modules.cpp 中 drawWordModule 的放置规则（无硬件依赖）：
#   - 每条词条先测量完整高度，剩余空间放得下才画；
#   - 放不下就停止，后面的词条也不再画（整条不画，不跳过去画后面更短的）；
#   - 第一条保底：完整版放不下时先去掉例句再画，仍放不下则按模块底边裁剪；
#   - 词条之间只靠统一间距分隔。
#
# 另外按固件的排版常量估算单条高度，核对服务端 wordCapacity 的粗估（约 110px/条）。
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

TOP = 8       # 模块顶部内边距（py = y + 8）
GAP = 14      # 词条间距（kItemGap）

def place(full_heights, no_example_heights, module_h):
    """返回每条的绘制方式列表，元素为 (index, mode)，mode ∈ full / no_example / clipped。"""
    drawn = []
    py = TOP
    for i, full_h in enumerate(full_heights):
        if py + full_h <= module_h:
            drawn.append((i, 'full'))
            py += full_h + GAP
            continue
        if i == 0:
            mode = 'no_example' if py + no_example_heights[0] <= module_h else 'clipped'
            drawn.append((i, mode))
        break
    return drawn

# ---- 按固件常量估算单条高度（modules.cpp drawWordEntry）----
def entry_height(word_size=3, phonetic=True, meaning_lines=1, en_lines=1, zh_lines=1, with_example=True):
    h = word_size * 8 + 6          # 单词行高（字高再多留 4px）
    if phonetic:
        h += 16                    # 音标
    h += meaning_lines * 16        # 释义（中文行高 16）
    if with_example:
        h += 4                     # 例句前间距
        h += en_lines * 18         # 英文例句行高 18
        h += 2
        h += zh_lines * 16         # 中文译文行高 16
    return h

print("== 放置规则 ==")
check("全部放得下：全部整条绘制", place([100, 100, 100], [80, 80, 80], 432) == [(0, 'full'), (1, 'full'), (2, 'full')])

# 8 + 100 + 14 + 100 + 14 = 236；第 3 条 100 → 336 ≤ 432 放得下；第 4 条 100 → 450 > 432 放不下
r = place([100, 100, 100, 100], [80] * 4, 432)
check("第 4 条放不下：只画前 3 条", [i for i, _ in r] == [0, 1, 2])

# 第 2 条太高放不下，第 3 条很矮能放下：仍然停止，不能跳过去画第 3 条
r = place([100, 400, 30], [80, 80, 30], 432)
check("放不下即停止，不跳过去画后面更短的词条", [i for i, _ in r] == [0])

check("第一条完整放不下：去掉例句再画", place([500, 100], [300, 80], 432) == [(0, 'no_example')])
check("第一条去掉例句仍放不下：按底边裁剪", place([900, 100], [600, 80], 432) == [(0, 'clipped')])
check("第一条降级后不再画后面的词条", [i for i, _ in place([500, 20], [300, 20], 432)] == [0])
check("空列表：什么都不画", place([], [], 432) == [])
check("只有后续词条放不下时不降级（降级只针对第一条）", place([100, 500], [100, 100], 432) == [(0, 'full')])

print("== 单条高度与服务端容量估算 ==")
short = entry_height()
check("短词（各 1 行）单条约 102px", short == 102)
long_ = entry_height(meaning_lines=2, en_lines=2, zh_lines=2)
check("长释义 + 长例句单条约 152px", long_ == 152)
check("去掉例句后更矮", entry_height(with_example=False) < short)

MODULE_H = 432
fit_short = len(place([short] * 6, [entry_height(with_example=False)] * 6, MODULE_H))
fit_long = len(place([long_] * 6, [entry_height(with_example=False)] * 6, MODULE_H))
check("432px 模块放得下 3 条短词（与服务端 K=3 一致）", fit_short == 3)
check("432px 模块放得下 2 条长词", fit_long == 2)

print()
print(f"结果：{passed} 通过 / {failed} 失败")
if failed:
    print("存在失败断言！")
    sys.exit(1)
print("全部断言通过")
