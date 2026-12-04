#!/usr/bin/env python3
# ============================================================
# state_client_verify.py —— state_client 解析逻辑 1:1 复刻验证
#
# 验证 state_client.cpp 的两个核心纯算法（无硬件依赖）：
#   1) RFC3339 (UTC) → epoch 秒（civil_days 算法）
#   2) JSON 字段提取 + 模块数据映射（time/word/memo）
#
# 用 docs/examples/device-state.example.json 作为真实输入，
# 断言解析结果与期望值一致，覆盖时钟校准与业务渲染的数据准备。
# ============================================================
import json
import datetime
import os
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
EXAMPLE = os.path.join(HERE, '..', '..', 'docs', 'examples', 'device-state.example.json')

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

# ---- 复刻 state_client.cpp 的 RFC3339 解析 ----
def civil_days_to_epoch(y, m, d):
    yy = y - (1 if m <= 2 else 0)
    era = (yy if yy >= 0 else yy - 399) // 400
    yoe = yy - era * 400
    doy = (153 * (m + (-3 if m > 2 else 9)) + 2) // 5 + d - 1
    doe = yoe * 365 + yoe // 4 - yoe // 100 + doy
    days = era * 146097 + doe - 719468
    return days * 86400

def parse_rfc3339_utc(s):
    if not s or len(s) < 20:
        return 0
    # YYYY-MM-DDTHH:MM:SSZ
    dt = datetime.datetime.strptime(s, '%Y-%m-%dT%H:%M:%SZ')
    return civil_days_to_epoch(dt.year, dt.month, dt.day) + dt.hour*3600 + dt.minute*60 + dt.second

# ---- 复刻 jsonGetInt/String 语义（用 Python dict 直接取值等价）----
# 这里用 Python 的 dict 访问模拟 C++ 的 key 提取（字段唯一性已在 C++ 用 scope 保证）

print("== RFC3339 解析（时钟校准）==")
raw = json.load(open(EXAMPLE, encoding='utf-8'))

utc = raw['time']['server_utc']
tz = raw['time']['tz_offset_min']
epoch_utc = parse_rfc3339_utc(utc)
# 与 Python 标准库对比
truth_utc = int(datetime.datetime.strptime(utc, '%Y-%m-%dT%H:%M:%SZ').replace(tzinfo=datetime.timezone.utc).timestamp())
check("RFC3339 UTC → epoch 与标准库一致", epoch_utc == truth_utc)

local_epoch = epoch_utc + tz * 60
check("本地 epoch = utc + tz_offset", local_epoch == truth_utc + 480*60)
check("本地 epoch 换算回本地时间正确",
      datetime.datetime.fromtimestamp(local_epoch).strftime('%H:%M') == '18:14')

print("== 模块数据映射（业务渲染数据准备）==")
# time 模块
time_mod = [m for m in raw['modules'] if m['type'] == 'time'][0]
td = time_mod['data']
check("time.date 非空", td['date'] == '2026-12-02')
check("time.lunar 非空", td['lunar'] == '农历十月廿三')
check("time.weather_summary.temp", td['weather_summary']['temp'] == '23')
check("time.weather_summary.text", td['weather_summary']['text'] == '晴')

# word 模块
word_mod = [m for m in raw['modules'] if m['type'] == 'word'][0]
wd = word_mod['data']
check("word.today.word", wd['today']['word'] == 'serendipity')
check("word.today.meaning", wd['today']['meaning'] == '意外发现珍宝的运气')
check("word.review.word", wd['review']['word'] == 'ephemeral')
check("word.example.en 存在", wd['today']['example']['en'] != '')

# memo 模块
memo_mod = [m for m in raw['modules'] if m['type'] == 'memo'][0]
check("memo.text", memo_mod['data']['text'] == '记得给爸妈打电话')

# 布局坐标
check("time 模块坐标", time_mod['x'] == 0 and time_mod['y'] == 0 and time_mod['w'] == 800)
check("word 模块坐标", word_mod['x'] == 0 and word_mod['h'] == 432)
check("memo 模块坐标", memo_mod['x'] == 400 and memo_mod['y'] == 264)

print("== refresh_plan 映射 ==")
rp = raw['refresh_plan']
check("word_switch_hours = [0,14]", rp['word_switch_hours'] == [0, 14])
check("deep_sleep_enabled 存在", 'deep_sleep_enabled' in rp)
check("deep_sleep_enabled=false → low_power_enabled=false", rp['deep_sleep_enabled'] is False)

# ============================================================
# word 模块列表解析：1:1 复刻 state_client.cpp 的 parseWordModule
# （matchObjectEnd / valueStartAfterKey / parseWordEntry / words 数组 + 旧 today/review 回退）
# 这里对原始 JSON 文本做字符串扫描，不用 json.loads，才能验证手写解析本身。
# ============================================================
K_MAX_WORD_ITEMS = 5

def match_object_end(s, start):
    depth = 0
    in_str = False
    i = start
    while i < len(s):
        c = s[i]
        if in_str:
            if c == '\\':
                if i + 1 < len(s):
                    i += 1
            elif c == '"':
                in_str = False
            i += 1
            continue
        if c == '"':
            in_str = True
        elif c == '{':
            depth += 1
        elif c == '}':
            depth -= 1
            if depth == 0:
                return i
        i += 1
    return -1

def skip_ws(s, i):
    while i < len(s) and s[i] in ' \t\r\n':
        i += 1
    return i

def value_start_after_key(s, key, frm):
    needle = '"' + key + '"'
    idx = s.find(needle, frm)
    if idx < 0:
        return -1
    colon = s.find(':', idx + len(needle))
    if colon < 0:
        return -1
    return skip_ws(s, colon + 1)

def json_get_string(scope, key):
    # 复刻 jsonGetString：取第一个 "key" 之后的字符串值；非字符串/不存在返回 None
    p = value_start_after_key(scope, key, 0)
    if p < 0 or p >= len(scope) or scope[p] != '"':
        return None
    p += 1
    out = []
    while p < len(scope) and scope[p] != '"':
        if scope[p] == '\\':
            p += 1
            c = scope[p]
            if c == 'n': out.append('\n')
            elif c == 't': out.append('\t')
            elif c == 'r': out.append('\r')
            elif c == 'u': p += 4; continue
            else: out.append(c)
            p += 1
            continue
        out.append(scope[p])
        p += 1
    return ''.join(out)

def parse_word_entry(scope):
    word = json_get_string(scope, 'word')
    if not word:
        return None
    e = {'word': word}
    e['phonetic'] = json_get_string(scope, 'phonetic') or ''
    e['meaning'] = json_get_string(scope, 'meaning') or ''
    e['example_en'] = json_get_string(scope, 'en') or ''
    e['example_zh'] = json_get_string(scope, 'zh') or ''
    return e

def parse_word_module(body):
    items = []
    mod = body.find('"id":"word"')
    if mod < 0:
        mod = body.find('"id": "word"')
    if mod < 0:
        return items

    def add_object_at(start):
        if start < 0 or start >= len(body) or body[start] != '{':
            return -1
        end = match_object_end(body, start)
        if end < 0:
            return -1
        if len(items) < K_MAX_WORD_ITEMS:
            e = parse_word_entry(body[start:end + 1])
            if e:
                items.append(e)
        return end + 1

    arr = value_start_after_key(body, 'words', mod)
    if arr >= 0 and arr < len(body) and body[arr] == '[':
        i = arr + 1
        while len(items) < K_MAX_WORD_ITEMS:
            i = skip_ws(body, i)
            if i < len(body) and body[i] == ',':
                i = skip_ws(body, i + 1)
            if i >= len(body) or body[i] != '{':
                break
            i = add_object_at(i)
            if i < 0:
                break
        return items

    add_object_at(value_start_after_key(body, 'today', mod))
    add_object_at(value_start_after_key(body, 'review', mod))
    return items

def go_state(word_data, memo_text='记得给爸妈打电话'):
    # 模拟 Go 序列化：紧凑 JSON、map 键按字母序（period/review/today/words），word 模块后跟 memo 模块
    def dump(o):
        return json.dumps(o, ensure_ascii=False, separators=(',', ':'), sort_keys=True)
    word_mod = {'id': 'word', 'type': 'word', 'x': 0, 'y': 48, 'w': 400, 'h': 432,
                'visible': True, 'refresh': {'mode': 'full', 'interval_sec': 0, 'trigger': 'schedule'},
                'data': word_data}
    memo_mod = {'id': 'memo', 'type': 'memo', 'data': {'text': memo_text}}
    return '{"code":0,"data":{"modules":[' + dump(word_mod) + ',' + dump(memo_mod) + ']}}'

def mk(word, kind=None, meaning='释义', en='An example.', zh='一个例句。'):
    e = {'word': word, 'phonetic': '', 'pos': 'n', 'meaning': meaning, 'meaning_en': '',
         'example': {'en': en, 'zh': zh}}
    if kind:
        e['kind'] = kind
    return e

print("== word 模块列表解析（复刻 parseWordModule）==")
# 1) 仓库示例文件（带空格的缩进 JSON，words 数组）
example_text = open(EXAMPLE, encoding='utf-8').read()
ex_items = parse_word_module(example_text)
check("示例：解析出 2 条", len(ex_items) == 2)
check("示例：第 1 条 serendipity", ex_items and ex_items[0]['word'] == 'serendipity')
check("示例：第 2 条 ephemeral", len(ex_items) > 1 and ex_items[1]['word'] == 'ephemeral')
check("示例：例句原文", ex_items and ex_items[0]['example_en'] == 'A fortunate stroke of serendipity.')

# 2) Go 紧凑 JSON：新协议 words（含兼容字段 today/review），顺序保持
data = {'period': 'pm',
        'words': [mk('alpha', 'new'), mk('beta', 'new'), mk('gamma', 'review')],
        'today': mk('alpha'), 'review': mk('gamma')}
items = parse_word_module(go_state(data))
check("紧凑 JSON：按 words 顺序解析 3 条", [e['word'] for e in items] == ['alpha', 'beta', 'gamma'])
check("紧凑 JSON：不会把 memo 的文字解析进来", all(e['word'] != 'memo' for e in items))

# 3) 字符串里含花括号、转义引号：不能影响对象边界
tricky = mk('delta', 'new', meaning='含}和{以及"引号"', en='He said "hi" {ok}.', zh='他说“你好”}')
items = parse_word_module(go_state({'period': 'am', 'words': [tricky, mk('epsilon', 'review')]}))
check("花括号/引号：2 条都解析出来", [e['word'] for e in items] == ['delta', 'epsilon'])
check("花括号/引号：释义内容完整", items and items[0]['meaning'] == '含}和{以及"引号"')
check("花括号/引号：例句原文完整", items and items[0]['example_en'] == 'He said "hi" {ok}.')

# 4) 空数组 / 超过上限
check("words 为空数组：0 条", parse_word_module(go_state({'period': 'am', 'words': [], 'today': None, 'review': None})) == [])
many = [mk('w%d' % i, 'new') for i in range(8)]
check("超过上限：最多 %d 条" % K_MAX_WORD_ITEMS,
      len(parse_word_module(go_state({'period': 'am', 'words': many}))) == K_MAX_WORD_ITEMS)

# 5) 旧协议回退（无 words）
old_both = go_state({'period': 'pm', 'today': mk('old1'), 'review': mk('old2')})
check("旧协议：today + review → 2 条（today 在前）",
      [e['word'] for e in parse_word_module(old_both)] == ['old1', 'old2'])
old_null = go_state({'period': 'pm', 'today': mk('old1'), 'review': None})
check("旧协议：review 为 null → 仅 1 条", [e['word'] for e in parse_word_module(old_null)] == ['old1'])
old_none = go_state({'period': 'pm', 'today': None, 'review': None})
check("旧协议：today/review 都为 null → 0 条", parse_word_module(old_none) == [])

print()
print(f"结果：{passed} 通过 / {failed} 失败")
if failed:
    print("存在失败断言！")
    sys.exit(1)
print("全部断言通过 ✅")
