# 三色墨水屏 UI 改造设计方案

审阅范围：`epd-firmware/src/render/modules.cpp`、`epd-firmware/src/display/display.h`、`epd-firmware/src/pins.h`、`epd-firmware/epd-firmware.ino` 的 `onRender`、`server/web/index.html`。

屏幕以代码为准：**7.5 寸三色 800×480**（`EPD_WIDTH` / `EPD_HEIGHT`，驱动 `GxEPD2_750c_Z08`）。约 124 ppi。下文所有字号按这块屏，不按 4.2 寸 400×300。

局刷约束以 `display.h` 为准：三色屏局刷只有黑白（约 1.5 秒），**红色进不了局刷**。全刷约 17 秒。时钟走局刷，单词一天两次全刷（00:00 / 14:00）。

---

## 现状诊断

主界面现在是一块「信息仪表盘」，每日单词是左半边列表里的第一行小字。

默认布局在 `server/web/index.html` 的 `defaultModules()`：

| 模块 | 横屏 800×480 | 单词被挤成什么样 |
|---|---|---|
| time | `0,0 800×46` | 日期、农历、20px 实心天气图标、温度、时钟塞进 46px |
| word | `0,48 400×432` | 只占左半屏 |
| memo | `400,264 400×216` | 右下角再切一刀 |
| image | 可再盖上来 | 自定义图可以吃掉任意一块 |

`drawWordEntry()` 里单词用 Adafruit GFX 默认 6×8 点阵，`setTextSize` 最大 3，字高 24px。在 124 ppi 上大约 14pt，和下面的音标（Unifont 16px）、释义（文泉驿 16px）几乎同级。最多 5 条词从上往下堆，条间距 14px，左缘只留 14px。一条放不下就整条丢掉，第一条不够就砍例句。结果是：单词既不大，也不在画面中心，还要和复习词抢同一栏。

具体问题，每条都对应到物理限制或「单词必须优先」：

1. **层级是平的。** 24px 英文和 16px 中文并排，视线没有落点。7.5 寸书桌距离上，14pt 不是标题。
2. **单词被半屏和列表淹没。** 左 400px 里堆音标、释义、例句、最多 5 条。右半屏是备忘或图片。每日单词没有自己的舞台。
3. **边距 14px，在 800px 宽的纸上像贴边打印。** 流式 `cy +=` 排版：词一长、释义一折行，下面所有行跟着挪。全刷时像素大面积位移，残影比固定槽位重。黑变白的残影本来就比白变黑重。
4. **英文字体不适合这块屏。** `setTextSize(3)` 是把 6×8 点阵整数放大，边缘是台阶，没有字重。文泉驿 16 点阵本身清楚，问题是它被拿来和「标题」抢同一视觉重量。中文不要再放大：124 ppi 上再细的衬线会断笔，全量宋体也放不进已经占了约 301KB 的 `wqy16` 旁边。
5. **红色被当成第二种正文色。** `drawTimeModule` 整行农历 `GxEPD_RED`；`drawWeatherIcon` 晴天 `fillCircle` 实心红太阳；`drawMemoModule` 标题「备忘」整词红色；`drawExampleEnWrapped` 里目标词每次出现都涂红（例句字号还是 `textSize` 2）。红色不是强调，是第二套正文。实心红块在三色屏上发糊，也加重残影。
6. **红色和局刷冲突。** 备忘模块默认 `refresh.mode = 'partial'`，而标题是红的。局刷画布是 1bit，颜色 1 只代表黑（`display.h`）。这条红标题在局刷时要么丢，要么留下旧残影。
7. **天气图标是噪音。** `drawCloud` 用 `fillCircle` + `fillRect` 铺实心黑，尺寸 20px。小面积实心块在低 ppi 上变成墨团，没有图标该有的笔画。
8. **没有必要的结构线，装饰却很多。** 模块之间不画线（单词区注释写了「不画线」），层次靠挤。图标、断连双斜线圆、红标题在补层次，结果是噪点。

管理后台（同一份 `index.html`）最丑的三处：

1. **顶栏是一整条 `#111827`。** 激活 tab `#2f6fed`，保存按钮 `#16a34a`。配置一张纸的工具，自己先铺了一块黑底。
2. **画布模块四种糖果色。** `.m-time` 琥珀、`.m-word` 蓝、`.m-memo` 翠绿、`.m-image` 紫，再加半透明填色。这是后台框图，不是墨水屏的纸。画布底色 `#f0f0f0`，预览却用 `#f3efe4`，两套纸。
3. **阴影和圆角在模仿网页卡片。** `.panel` 的 `--shadow`、弹窗 `box-shadow: 0 20px 50px`、圆角 10–12px、8px 灰网格。墨水屏上没有阴影；后台若要和设备同源，这些都是噪音。

---

## 参考项目里能用的原则

对照过这些公开实现（没有找到同名仓库 `cet6-vocabulary-eink`，单词卡的做法取自下面两个词卡项目）：

- [IcingTomato/eInkCalendar](https://github.com/IcingTomato/eInkCalendar)、[13Bytes/eInkCalendar](https://github.com/13Bytes/eInkCalendar)：7.5 寸 800×480 上，日期是主角，其余是能放下的事件列表，一天刷一次。
- [oomhj/eink-vocabulary-card](https://github.com/oomhj/eink-vocabulary-card)：一屏一词。单词 + 音标一行，释义在下，电量和进度缩到角上。词库生成支持 `cet6`。中文用文泉驿小点阵，不放大。
- [harry10086/InkWord_ESP32](https://github.com/harry10086/InkWord_ESP32)：4.2 寸三色，明确写了全刷约 15 秒。它把屏切成日历 | 单词两栏。两栏在 400×300 上是妥协；我们这块 800×480 不必把单词赶到右半边。
- [E-Ink UI Kit](https://eink-ui.com/)：层级靠线，不靠灰、不靠阴影、不靠过渡。颜色可以关掉，信息还在。
- 墨水屏刷新特性：局部刷新快但积残影，全刷干净但慢；白底细黑线时，黑→白的残影最轻（[e-ink display driving](https://parc.yolo.scapegoat.dev/note/research/kb/on-ramp/e-ink-display-driving)）。改画面要花钱：电、时间和残影（[E-Ink Design Principles](https://iviv.hu/posts/638a8d10e041013afba8448a5b29e257)）。

落到本项目的五条：

1. **主屏两张完整词卡，槽位固定。** 右栏 460px 上下各放一条：单词、音标、释义、一句中英例句。`items[2..]` 收到底栏右侧，每条带一条短释义。月历放在左侧，日期和时钟落在屏幕左上角。
2. **白底、细黑笔画，实心块只留给文字。** 删掉实心云、实心太阳。天气改成「18° 晴」四个字。
3. **红色只有一处，并且躲开局刷区。** 主屏红色 = 单词下方 2px 横线。断连提示保留红色，放在时钟局刷矩形左边（现有 `clockRegion` 已经躲开它）。农历、备忘标题、例句目标词改回黑色。备忘若走局刷，标题不能是红的。
4. **英文标题换大点阵，中文维持 16px。** `U8G2_USE_LARGE_FONTS` 已经打开，`u8g2_font_logisoso42_tf` 只是拉丁字，体积远小于文泉驿。中文继续 `u8g2_font_wqy16_t_gb2312`。124 ppi 上 16px 点阵笔画是整像素，比放大后的细宋体清楚。
5. **槽位固定，换词不挪坐标。** 单词一天全刷两次。基线写死，长词缩小字号，释义和例句超出就截断。残影落在同一块矩形里。

---

## 设计方案

### 3.1 设备端主界面

横屏 800×480。没有单独顶栏。底栏 48px。左栏月历，右栏两张词卡。日期和时钟写在月历左上角，也就是屏幕左上角。竖屏仍是上历下词，月历高度收到 348px，两张词卡改为左右并排。词卡之间不再画通栏线，只在接缝中间留 1px、长约 36–48px 的短线。

```
y=0
┌────────────────────┬────────────────────────────────────┐
│ 12月3日  20:39     │ abandon                            │
│ 周四·农历十月廿五  │ ▔▔▔▔▔                              │
│ 多云 18°           │ /əˈbændən/                         │
│ 距冬至还有 19 天   │ v. 放弃；遗弃；中止                 │
│ 日 一 二 三 四 五 六│ She had to abandon her plan...     │
│ 格子：农历或红字假日├────────────────────────────────────┤
│                    │ concise                            │
│                    │ ▔▔▔                                │
│                    │ /kənˈsaɪs/                         │
│                    │ adj. 简明的；简洁的                 │
├────────────────────┴────────────────────────────────────┤
│ 周五前把快递取了          ephemeral 短暂的 / lucid 清晰的 │
└─────────────────────────────────────────────────────────┘
左栏 x=0、宽 340。右栏 x=340、宽 460，两张词卡用 1px 横线分开。
单词 36px，仍大于日期 24px。超宽按 36 → 28 → 22 缩小，槽位不挪。
例句中的当日单词用红色，不再用黑下划线。
```

单词区几何（相对右栏，两张卡各占一半高度）：

| 元素 | 位置 | 字号 | 颜色 |
|---|---|---|---|
| 单词 | 每张卡顶部居中，两张卡同一字号 | 36px，固件用 `u8g2_font_logisoso38_tf`，超宽再降到 30 / 22 | 黑 |
| 红线 | 单词正下方，高 2，宽 = 该词宽度 | — | 红 |
| 音标、释义 | 红线之下，各一行，居中 | 14–16px | 黑 |
| 中英例句 | 每句最多 2 行，超出截断 | 14px；当日单词红色加粗 | 其余黑 |
| 底栏 | y=416–479，高 64 | 左句 16；右侧词 14 加释义 | 全黑 |

**功能取舍**

| 功能 | 主界面 | 理由 |
|---|---|---|
| 每日单词 `items[0]`、`items[1]` | 右栏两张完整词卡，上下各一，1px 横线分开 | 至少两词。再往下加第三条完整卡，字号会被打回列表 |
| 其余词 `items[2..]` | 底栏右侧，每条一行：单词加一条短释义，最多两条 | 只写裸词看不出要复习什么 |
| 日历 | 左栏 340px。版式仍是 jcalendar，内容跟 `calendar.go`：标题写「农历十月廿五」；每个格子下面默认是农历。`Holiday` 非空时用红字替换农历，优先级为传统节日、节气、公历节日。12 月示意：7 日大雪、22 日冬至、24 日平安夜、25 日圣诞节。名字最长 8 字。初一只标月份起点。周末红字、今天红框不变 | 放在左侧后，日期落在屏幕左上角。格子只留一行小字 |
| 天气 | 日期行右侧：线稿图标 +「多云 18°」。不再铺四行预报 | 天气仍是角标，不占日期和时钟的位置 |
| 时钟 | 紧挨「12月3日」右侧，黑色，继续局刷 | 和日期一起位于屏幕左上角。局刷矩形只包住时钟数字 |
| 底栏一句话 | 左侧一句自定义文字，不写「备忘」。空则这一侧留白，右侧复习照常 | 标题本身没有信息。64px 里放一句，超长截成两行 |
| 自定义图片 | 从默认布局删除，不与单词同屏。后台「图片编辑台」保留，作为单独的海报布局，不进每日单词这套坐标 | 大图是最大的实心色块，也是残影来源 |
| 断连 | 保留。红色圆圈斜杠 +「已断开」，放在时钟右侧 | 图标比纯文字更快被扫到，且不能进局刷区 |

**字体**

- 英文单词：36px，固件用 `u8g2_font_logisoso38_tf`。两张卡同时在场，36px 仍大于月历日期。超宽按 38 → 30 → 22 换字体，不使用 `setTextSize` 去放大 6×8。
- 音标：继续 Unifont，θ 切希腊文切片的逻辑不动。
- 释义、例句中文、顶栏、底栏：`u8g2_font_wqy16_t_gb2312`。行距 22px（字高 16 + 空隙 6），避免笔画粘连。
- 英文例句：维持 GFX `textSize` 2。它是辅助句，不值得再链一套字体。
- 不引入思源宋体。全量 CJK 放不进 ESP32-C3 上已经 301KB 的文泉驿旁边；124 ppi 的细衬线中文会断笔。纸感靠留白、居中和一条红线，不靠换宋体。

**红色**

- 单词下划线仍是 2px 红线。月历另用一套红色，和 jcalendar 相同：周末日期、节气、初一、今天的框、倒数日数字，以及日/六两个表头小块。工作日表头是一条黑底，高度约 22px，只占一周标题，不铺大面积黑块。格子本身不填色。
- 断连是故障态红色：16px 圆圈加斜杠，旁边红字「已断开」。放在时钟右侧，不进入局刷矩形。时钟本身保持黑色。
- 例句里的当日单词用红色加粗。只涂这一处词，整句其余仍是黑色。

### 3.2 管理后台

设计语言和设备对齐：纸色底、黑字、一条红、没有阴影。信息密度可以高，颜色不可以花。

**改这三处**

1. 顶栏。`background: #111827` 改成纸色，底边 1px `#111`。Logo 用衬线或直接用系统宋体。当前 tab 用黑字 + 底部 2px 红线，不用蓝底白字。保存按钮黑底白字，这是后台里唯一的小块反白，面积限制在按钮本身。
2. 布局画布。底色改成与预览相同的 `#f3efe4`。模块框 1px `#111`，填色透明。只有 `word` 模块的标签用 `#C00`。删掉琥珀 / 蓝 / 绿 / 紫四套色。8px 网格改成 32px 浅线，或者默认关掉。删除按钮不要红底圆点，改成框角上的黑色「×」。
3. 去掉阴影。`.panel`、`.modal-box`、`.toast`、`.city-results` 的 `box-shadow` 全部删除。圆角收到 0（纸没有 12px 圆角）。面板靠 1px 线分开。预览弹窗里那句「灰线是模块边框」可以留，灰线改成 1px `#111`，和真机将要画的顶栏线一致。

后台可以保留蓝色用于「链接和可点击」吗？不保留。可点击用下划线或字重。危险操作用 `#C00` 文字，不加浅红底。

### 3.3 优先级

按「改动成本低、上屏立刻能看出来」排序：

1. **月历放左栏 340px，两张 36px 词卡放右栏 460px。** 日期和时钟在屏幕左上角。只动绘制和默认坐标，不动协议。
2. **红色收回来。** 农历、备忘标题、天气太阳、例句目标词改黑；加 2px 红下划线；主界面不再画天气图标。同时修掉「局刷模块里画红色」的错误。
3. **后台顶栏、画布色、阴影。** 不影响设备，但每天配置时会看见。和设备用同一套纸色和红，预览才不像另一款产品。

**若只有 2 小时：** 只做第 1 项，外加预览器里对应的 `drawWord`。改 `drawWordModule` / `drawWordEntry` 和 `defaultModules()`。单词从「左半屏 24px 列表」变成「居中大字」，丑的感觉会去掉大约八成。红色和后台留到下一轮，它们是收干净，不是翻盘。

已有设备如果存过旧布局，`defaultModules()` 不会覆盖服务端已保存的模块坐标。2 小时内同时在设置页或启动时，把已保存布局的 word 模块改成 `x:0, y:41, w:屏宽, h:屏高-41-48`，否则固件画得再好，框还是 400×432。

---

## 可执行修改

当前界面以设计稿为准：左栏 340px 月历，右栏 460px 两张词卡，例句中的当日单词为红色。下面的坐标摘自更早的「一词居中」稿，落地时按这一节上面的分栏改。

### 设备端：`epd-firmware/src/render/modules.cpp`

`drawWordModule` 改为只完整绘制 `items[0]`，其余词交给底栏函数。基线是屏幕坐标，调用方仍传入模块矩形；下面按「单词模块已经是中间整块」来写。若模块原点不是 `(0, 41)`，把常量改成 `y + 偏移`。

```cpp
// 单词：U8g2 大拉丁字，按宽度降级。画完必须把字体设回文泉驿。
static const uint8_t* pickWordFont(const char* word, int16_t max_w) {
  const uint8_t* fonts[] = {
    u8g2_font_logisoso42_tf,
    u8g2_font_logisoso32_tf,
    u8g2_font_logisoso24_tf,
  };
  for (const uint8_t* f : fonts) {
    g_cn_font.setFont(f);
    if ((int16_t)g_cn_font.textWidth(word) <= max_w) return f;
  }
  return u8g2_font_logisoso24_tf;
}

static void drawHeroWord(const WordEntry& e, int16_t x, int16_t w) {
  const int16_t max_w = w - 64;                 // 左右各 32
  const uint8_t* font = pickWordFont(e.word, max_w);
  g_cn_font.setFont(font);
  g_cn_font.setColor(GxEPD_BLACK);
  const int16_t tw = (int16_t)g_cn_font.textWidth(e.word);
  const int16_t tx = x + (w - tw) / 2;
  const int16_t baseline = 168;                 // 固定槽位，不随词长下移
  g_cn_font.drawText(tx, baseline, e.word);
  g_cn_font.setFont(u8g2_font_wqy16_t_gb2312);

  // 唯一常态红色：2px 下划线，宽等于单词
  // gfx.fillRect(tx, baseline + 8, tw, 2, GxEPD_RED);
}
```

`drawWordModule` 的循环删掉。`count == 0` 时仍在基线 y=168 居中画「今日暂无单词」（文泉驿 16，黑色）。音标、释义、例句用上表里的固定 y，超出槽位的行不画。例句目标词不再 `setTextColor(GxEPD_RED)`。

`drawTimeModule`：

- 农历改为 `GxEPD_BLACK`。默认布局下建议不再画农历，顶栏保持单行，高度 40 就够。
- 删除 `drawWeatherIcon(...)` 调用，天气文字直接跟在日期后面，间距 24px，颜色黑。
- 时钟继续 `drawClockText(..., GxEPD_BLACK, ...)`，`textSize` 2 不动，局刷区域算法不动。

`drawMemoModule`：

- 标题改 `GxEPD_BLACK`。
- 底栏高 48 时只画一行：`备忘` 与正文同一基线，正文超宽截断。不要再 `py+12` 红标题加 `py+28` 正文。

`drawWeatherIcon` 可以留在文件里给海报模式，主界面不要调用。晴天那条 `fillCircle(..., GxEPD_RED)` 是实心红块，回到主界面就会把红色预算打穿。

`epd-firmware.ino` 的 `onRender` 调用顺序不用改。图片模块保持「有数据才画」，默认布局里不再给它坐标。

### 后台默认布局：`server/web/index.html` 的 `defaultModules()`

```javascript
function defaultModules() {
  const w = screenW.value;
  const h = screenH.value;
  return [
    { id:'time', type:'time', x:0, y:0, w, h:40, visible:true,
      refresh:{ mode:'partial', interval_sec:60, trigger:'schedule' } },
    { id:'word', type:'word', x:0, y:41, w, h: h - 41 - 48, visible:true,
      refresh:{ mode:'full', interval_sec:0, trigger:'schedule' } },
    { id:'memo', type:'memo', x:0, y: h - 48, w, h:48, visible:true,
      refresh:{ mode:'partial', interval_sec:0, trigger:'event' },
      auto_hide_if_empty:true },
  ];
}
```

`addModule('image')` 可以留着，但不要把它加进默认数组。图片和单词同屏时，单词槽位会被挤回去。

同一文件里的 `EpdPreview.drawWord` 要按同一套基线重写，否则「预览画面」仍是左对齐 24px 列表，和真机不一致。`drawTime` 里农历颜色改为 `BLACK`，去掉 `weatherIcon(...)`。`drawMemo` 的 `'备忘'` 改为 `BLACK`。

### 后台样式

放在 `index.html` 的 `:root`，并删掉旧的 `--accent: #2f6fed` 用法。

```css
:root {
  --ink-black: #111111;
  --ink-red: #C00000;
  --ink-paper: #f3efe4;
  --ink-line: #111111;
  --ink-muted: #4b4b4b;
  --bg: var(--ink-paper);
  --panel: #fffdf8;
  --text: var(--ink-black);
  --muted: var(--ink-muted);
  --danger: var(--ink-red);
}
body {
  font-family: "Iowan Old Style", "Palatino Linotype", "Songti SC", "Noto Serif SC", serif;
  background: var(--ink-paper);
  color: var(--ink-black);
}
.topbar {
  background: var(--ink-paper);
  color: var(--ink-black);
  border-bottom: 1px solid var(--ink-line);
  height: 48px;
}
.topbar .tab.on {
  background: transparent;
  color: var(--ink-black);
  box-shadow: inset 0 -2px 0 var(--ink-red);
  border-radius: 0;
}
.topbar .save-btn {
  background: var(--ink-black);
  color: var(--ink-paper);
  border-radius: 0;
}
.panel {
  background: var(--panel);
  border: 1px solid var(--ink-line);
  border-radius: 0;
  box-shadow: none;
}
.canvas { background: var(--ink-paper); border-radius: 0; box-shadow: none; }
.module-box,
.module-box.m-time,
.module-box.m-word,
.module-box.m-memo,
.module-box.m-image {
  border: 1px solid var(--ink-line);
  background: transparent;
  border-radius: 0;
}
.module-box.m-word .label { color: var(--ink-red); }
.modal-box, .toast, .city-results { box-shadow: none; border-radius: 0; }
```

`.topbar .tab.on` 用了 `inset box-shadow` 模拟 2px 红下划线，这是网页上的线，不是投影。若连这个也不想要，改成 `border-bottom: 2px solid var(--ink-red)`。

---

## 立即执行的 3 个动作

1. **`epd-firmware/src/render/modules.cpp` 的 `drawWordEntry` / `drawWordModule`**  
   只画 `items[0]`。单词改 `g_cn_font.setFont(u8g2_font_logisoso42_tf)`，水平居中，基线固定在 y=168。画完 `setFont(u8g2_font_wqy16_t_gb2312)`。`fillRect` 一条 `GxEPD_RED`、高 2px 的下划线。例句目标词停止使用 `GxEPD_RED`。

2. **`server/web/index.html` 的 `defaultModules()`，以及已保存布局里的 word 矩形**  
   word 改为 `x:0, y:41, w:屏宽, h:屏高-89`。time 高 40。memo 贴底，高 48。默认数组里不要 image。预览函数 `EpdPreview.drawWord` 用同一套基线，否则后台预览还是旧的半屏列表。

3. **同一份 `modules.cpp` 里把红色从装饰改回记号**  
   `drawTimeModule` 农历改黑，去掉 `drawWeatherIcon` 调用。`drawMemoModule` 标题改黑，并改成底栏单行。这三处不改的话，第 1 步的红下划线会和红农历、红太阳、红「备忘」抢注意力，单词仍然不像主角。
