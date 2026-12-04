#!/usr/bin/env python3
# ============================================================
# text_wrap_verify.py —— T16 文字折行算法 1:1 复刻验证
#
# 覆盖验收标准：
#   验收 2：中英混排行末不溢出（按单词边界折行，行尾单词整体换行）
#
# 产品决策（2026-12-02 用户确认）：
#   超长单词不允许劈成两半展示。
#   - 单个单词超宽 → 缩小字号整体展示（fitToWidth，见 modules 层）
#   - 句子行尾单词放不下 → 整体换行
# ============================================================

class WrapChar:
    def __init__(self, width, break_after=False):
        self.width = width
        self.break_after = break_after

class WrapLine:
    def __init__(self, start, end, width, overflow=False):
        self.start = start
        self.end = end
        self.width = width
        self.overflow = overflow

def wrap_text(chars, max_width, max_lines=16):
    if not chars:
        return []
    lines = []
    line_count = 0
    i = 0
    line_start = 0
    n = len(chars)

    while i < n and line_count < max_lines:
        width = 0
        last_break = 0
        width_at_break = 0
        j = line_start

        while j < n:
            c = chars[j]
            if width + c.width > max_width:
                break
            width += c.width
            if c.break_after:
                last_break = j + 1
                width_at_break = width
            j += 1

        if j >= n:
            lines.append(WrapLine(line_start, n, width, False))
            line_count += 1
            i = n
            break

        if last_break > line_start:
            lines.append(WrapLine(line_start, last_break, width_at_break, False))
            line_count += 1
            i = last_break
            line_start = last_break
        else:
            if j == line_start:
                lines.append(WrapLine(line_start, line_start + 1, chars[line_start].width, True))
                line_count += 1
                i = line_start + 1
                line_start = i
            else:
                lines.append(WrapLine(line_start, j, width, False))
                line_count += 1
                i = j
                line_start = j

    return lines


# ============================================================
# fitToWidth：单个单词超宽时缩小字号整体展示（modules 层能力）
# 模拟：给定单词在多个字号下的宽度表，找到能放下的最大字号；
# 若最小字号仍超宽，则用最小字号（极端情况，可加省略号）。
# ============================================================
def fit_to_width(word_widths, max_width):
    """word_widths: [(font_size, pixel_width), ...] 按字号从大到小排序
    返回能放下的最大字号；若都放不下返回最小字号。"""
    for font_size, w in word_widths:
        if w <= max_width:
            return font_size
    # 都放不下：返回最小字号（最小字号对应的宽度）
    return word_widths[-1][0]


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


print("== 验收2：中英混排按单词边界折行，行尾单词整体换行 ==")
# "a stroke of luck" 每个单词总宽 ≤ 行宽，空格是软断点
text = "a stroke of luck"
chars = []
for ch in text:
    if ch == ' ':
        chars.append(WrapChar(10, True))
    else:
        chars.append(WrapChar(10, False))
lines = wrap_text(chars, 70)
print(f"  实际行数: {len(lines)}")
for ln in lines:
    seg = text[ln.start:ln.end]
    print(f"    line [{ln.start},{ln.end}) width={ln.width} -> '{seg}'")
check("每行宽度 ≤ 70", all(ln.width <= 70 for ln in lines))
ok = True
for ln in lines:
    if ln.end < len(text) and text[ln.end-1] != ' ':
        ok = False
check("英文单词按空格断行（行尾单词不劈开）", ok)
check("字符不丢失", sum(ln.end - ln.start for ln in lines) == len(chars))

print("== 中文：每个字可断 ==")
zh = "今天天气很好"
chars = [WrapChar(16, True) for _ in zh]
lines = wrap_text(chars, 48)
print(f"  行宽 48，每字 16px → 每行 3 字，共 {len(lines)} 行")
check("中文每行 ≤ 48px", all(ln.width <= 48 for ln in lines))
check("中文 6 字分成 2 行", len(lines) == 2)
check("中文无丢失", sum(ln.end - ln.start for ln in lines) == 6)

print("== fitToWidth：单个超长单词缩小字号整体展示 ==")
# "perseverance" 在 24px 字号下宽 160px，20px 下 130px，16px 下 100px，13px 下 84px
# 模块宽 120px
word_widths = [(24, 160), (20, 130), (16, 100), (13, 84)]
check("120px 模块 → 选 16px 字号（100px ≤ 120）", fit_to_width(word_widths, 120) == 16)
check("150px 模块 → 选 20px 字号（130px ≤ 150）", fit_to_width(word_widths, 150) == 20)
check("200px 模块 → 选 24px 字号（最大）", fit_to_width(word_widths, 200) == 24)
check("80px 模块 → 选 13px 最小字号", fit_to_width(word_widths, 80) == 13)

print()
print(f"结果：{passed} 通过 / {failed} 失败")
if failed:
    print("存在失败断言！")
    raise SystemExit(1)
print("全部断言通过 ✅")
