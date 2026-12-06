# 墨水屏信息终端 · 接口与数据契约（API Contract）

> 版本：v1.0
> 日期：2026-12-02
> 状态：**唯一事实源（Single Source of Truth）**。所有服务端与固件的接口实现、字段命名、错误码、鉴权、幂等语义，一律以此文档与同目录 `openapi.yaml` 为准。两者字段必须完全一致；若有出入，以 `openapi.yaml`（机读）为准并向维护者同步修正本文档。
>
> 依据：设计文档 v0.5 §9、缺失项设计补全文档（SDS）v1.0 §3/§4/§5、缺失项需求规格（SRS）v1.0、UI 设计稿 v1.0、评审收口总结 v1.0。

---

## 1. 总则

### 1.1 传输协议与安全

- 传输：**HTTP + 设备 token**（仅内网）。本阶段**不启用 HTTPS / WiFiClientSecure**；HTTPS 作为可选增强项留待后续（经 NAS 反向代理 + Let's Encrypt）。
- 鉴权分层：
  | 层 | 方式 | 说明 |
  |---|---|---|
  | 管理后台**写**接口 | HTTP Basic Auth（单用户） | 用户名/密码经 env 注入，不落库明文 |
  | 管理后台**读**接口 | 同 Basic，或开放（由 `ADMIN_READ_PUBLIC` 配置切换） | 默认需 Basic |
  | 墨水屏设备接口 | 设备 token（`Authorization: Bearer <token>`） | token 为设备注册时生成的 UUID |
  | 图片/固件下载 | Bearer 校验 + 内容 hash 校验 | 下载要 token，内容靠 hash 防篡改 |

### 1.2 统一响应格式

所有 **JSON** 接口统一返回：

```json
{ "code": 0, "msg": "ok", "data": { } }
```

- `code`：业务错误码（见 §2）。
- `msg`：人类可读说明（错误时给出原因，成功为 `"ok"`）。
- `data`：业务数据；错误时可为 `null` 或省略。

**二进制接口例外**（图片下载、固件分片下载）：成功时返回 raw 二进制（`Content-Type: application/octet-stream`），不套 JSON；失败时返回上述统一 JSON 错误体（`Content-Type: application/json`）。

### 1.3 HTTP 状态码与业务码联动

| 业务 code | HTTP 状态码 |
|---|---|
| 0 | 200 |
| 40001 | 400 |
| 40100 | 401 |
| 40300 | 403 |
| 40400 | 404 |
| 40401 | 404 |
| 40900 | 409 |
| 50000 | 500 |
| 50001 | 502 |
| 50300 | 503 |

> 约定：固件只读响应体中的 `code` 字段判定业务结果，**不依赖 HTTP 状态码**（避免解析歧义）。

### 1.4 鉴权失败细分

- 缺 `Authorization` 头、或 token 无法解析 → `40100`（未授权）。
- token 格式合法但服务端 `devices` 表无此设备 → `40401`（设备未注册），设备据此进入「待重新注册」状态。
- Basic 用户名/密码错误 → `40100`。

---

## 2. 错误码表（与 SDS §4.2 完全一致，共 10 类）

| code | 含义 | 场景 |
|---|---|---|
| 0 | 成功 | — |
| 40001 | 参数错误 | 缺失/非法字段、offset/len 越界 |
| 40100 | 未授权 | 缺/错 token，或 Basic 失败 |
| 40300 | 禁止访问 | 无权限操作 |
| 40400 | 资源不存在 | 图片/固件/资源不存在 |
| 40401 | 设备未注册 | token 有效但设备已被删除/未注册 |
| 40900 | 冲突 | 版本冲突、重复状态（如重复固件版本号） |
| 50000 | 服务端内部错误 | 未捕获异常 |
| 50001 | 上游服务失败 | 和风天气/词典 API 失败 |
| 50300 | 服务不可用 | 降级/限流 |

---

## 3. 接口清单

> 鉴权标注：`Bearer` = 设备 token；`Basic` = 管理后台 Basic Auth；`公开` = 无需鉴权（本阶段默认无公开接口）。

### 3.1 Device 接口（4 个，Bearer）

| # | Method | Path | 鉴权 | 说明 | 主要错误码 |
|---|---|---|---|---|---|
| D1 | GET | `/api/v1/device/state` | Bearer | 完整 state（含 ETag / 304） | 40100/40401/50001 |
| D2 | GET | `/api/v1/device/version` | Bearer | 仅 `{version}` 轻量检查 | 40100/40401 |
| D3 | POST | `/api/v1/device/heartbeat` | Bearer | 上报 rssi/battery/ip，响应含 version+firmware | 40100/40401 |
| D4 | GET | `/api/v1/device/image/:id` | Bearer | 三色位图二进制（ETag+Content-Length） | 40100/40401/40400 |

### 3.2 Admin 接口（14 个，Basic；读接口可配开放）

| # | Method | Path | 鉴权 | 说明 | 主要错误码 |
|---|---|---|---|---|---|
| A1 | GET | `/api/v1/admin/layout` | Basic(读) | 读当前布局 JSON | 40100 |
| A2 | PUT | `/api/v1/admin/layout` | Basic(写) | 写布局（触发 bumpVersion） | 40100/40001 |
| A3 | GET | `/api/v1/admin/memo` | Basic(读) | 备忘列表 | 40100 |
| A4 | POST | `/api/v1/admin/memo` | Basic(写) | 新增/更新备忘 | 40100/40001 |
| A5 | DELETE | `/api/v1/admin/memo/:id` | Basic(写) | 删除备忘 | 40100/40400 |
| A6 | POST | `/api/v1/admin/image` | Basic(写) | 上传图片（幂等，MD5 去重；仅支持 JPEG/PNG/GIF/WebP/BMP，见 §7） | 40100/40001 |
| A7 | GET | `/api/v1/admin/image` | Basic(读) | 图片列表 | 40100 |
| A8 | DELETE | `/api/v1/admin/image/:id` | Basic(写) | 删除图片（同时删除磁盘上的原图文件） | 40100/40400 |
| A8a | GET | `/api/v1/admin/image/:id/file` | Basic(读) | 读取上传的原图（图片编辑台缩略图回填） | 40100/40400 |
| A9 | GET | `/api/v1/admin/settings` | Basic(读) | 读系统设置 | 40100 |
| A10 | PUT | `/api/v1/admin/settings` | Basic(写) | 写设置（天气Key/城市/时区/农历开关） | 40100/40001 |
| A11 | GET | `/api/v1/admin/device` | Basic(读) | 设备列表 | 40100 |
| A12 | PUT | `/api/v1/admin/device/:id` | Basic(写) | 设备别名/朝向 | 40100/40400 |
| A13 | DELETE | `/api/v1/admin/device/:id` | Basic(写) | 删除设备 = 吊销 token | 40100/40400 |
| A14 | PUT | `/api/v1/admin/device/:id/refresh` | Basic(写) | 手动触发刷新（bumpVersion） | 40100/40400 |
| A15 | GET | `/api/v1/admin/quote` | Basic(读) | 每日一句列表。先确保今天已向一言拉过一句，再返回历史、`pin_id`、`show_id`、`display_id` | 40100 |
| A16 | POST | `/api/v1/admin/quote/:id/hidden` | Basic(写) | 隐藏或恢复一句。body `{ "hidden": true/false }`。隐藏当前屏幕句时改显示上一条未隐藏的，并 bumpVersion | 40100/40400 |
| A17 | POST | `/api/v1/admin/quote/:id/show` | Basic(写) | 临时展示一句，直到下一次成功拉到新的一天。已有默认句时不改屏幕 | 40100/40001/40400 |
| A18 | POST | `/api/v1/admin/quote/:id/pin` | Basic(写) | 设为或取消默认。body `{ "pinned": true/false }`。默认句每天都上屏，新句子仍入库 | 40100/40001/40400 |

### 3.3 Firmware 接口（5 个：3 admin + 2 device）

| # | Method | Path | 鉴权 | 说明 | 主要错误码 |
|---|---|---|---|---|---|
| F1 | POST | `/api/v1/admin/firmware` | Basic(写) | multipart 上传固件（算 size+sha256） | 40100/40001/40900 |
| F2 | GET | `/api/v1/admin/firmware` | Basic(读) | 固件列表 | 40100 |
| F3 | PUT | `/api/v1/admin/firmware/:version/status` | Basic(写) | 启用/停用/强制（available/disabled/forced） | 40100/40400 |
| F4 | GET | `/api/v1/device/firmware/part` | Bearer | 分片下载（`?version=&offset=&len=`，默认 4096） | 40100/40401/40400/40001 |
| F5 | POST | `/api/v1/device/firmware/result` | Bearer | 上报 download/verify/write/reboot/success/failed | 40100/40401/40001 |

---

## 4. `GET /api/v1/device/state` 响应结构（核心）

顶层字段：

| 字段 | 类型 | 可空 | 说明 |
|---|---|---|---|
| version | integer | 否 | 该设备刷新版本号，`device_id` 维度，单调递增 |
| screen | object | 否 | 屏幕信息 |
| time | object | 否 | 时间同步信息（server_utc + 时区） |
| time_bar | object | 否 | 顶部时间栏开关 |
| refresh_plan | object | 否 | 刷新计划 |
| modules | array | 否 | 模块列表（见 §5） |

> 注：`device_status`（电量/信号/最近错误）**已从契约移除**（2026-12-02 确认）。这些是设备本地物理状态，由固件自行检测（ADC 电量、WiFi RSSI）并在本地渲染状态角标，服务端不感知、不下发。

### 4.1 完整示例

详见 `docs/examples/device-state.example.json`。

### 4.2 各字段定义

```jsonc
{
  "version": 42,                                   // integer，device_id 维度，单调递增
  "screen": {
    "width": 800,                                  // integer，屏幕宽（px）
    "height": 480,                                 // integer，屏幕高（px）
    "colors": 3,                                   // integer，固定 3（黑白红）
    "orientation": "landscape"                     // string，landscape | portrait
  },
  "time": {
    "server_utc": "2026-12-02T02:14:17Z",          // string(RFC3339)，服务器 UTC 时间
    "tz_offset_min": 480,                          // integer，时区偏移（分钟，东八区=480）
    "tz_name": "Asia/Shanghai"                     // string，IANA 时区名
  },
  "time_bar": {
    "visible": true,                               // bool，时间栏是否显示（可完全隐藏）
    "show_weather": true,                          // bool，是否显示天气摘要
    "show_lunar": true,                            // bool，是否显示农历
    "holiday_enabled": true                        // bool，是否显示节假日标识
  },
  "refresh_plan": {
    "full_refresh_minutes": 1440,                  // integer，全刷间隔（分钟）
    "partial_before_full": 10,                     // integer，局刷计数阈值（满则全刷清残影）
    "word_switch_hours": [0, 14],                  // array<int>，单词切换时刻（0点上午词/14点下午词）
    "heartbeat_interval_sec": 300,                 // integer，仍下发。设备不按此周期心跳，见 §10
    "deep_sleep_enabled": false                    // bool，是否启用深睡低功耗
  },
  "modules": [ /* 见 §5 */ ]
}
```

> 注：`battery_level` 代表整机电压换算的百分比。硬件分压比已确认为 2（见 §11）。固件仍在用临时系数 k≈4.69，与实测电阻不符，契约不写死公式。

---

## 5. 模块（modules[]）结构

每个模块通用字段：

| 字段 | 类型 | 可空 | 说明 |
|---|---|---|---|
| id | string | 否 | 模块唯一标识（time/word/memo/image 等） |
| type | string | 否 | 模块类型：`time` \| `word` \| `memo` \| `image`（**四类全覆盖**） |
| x | integer | 否 | 左上角 X 坐标（px，绝对） |
| y | integer | 否 | 左上角 Y 坐标（px，绝对） |
| w | integer | 否 | 宽度（px） |
| h | integer | 否 | 高度（px） |
| visible | boolean | 否 | 是否显示（删除仅置 false，可恢复） |
| refresh | object | 否 | 刷新方式（见 §5.1） |

### 5.1 refresh 对象

```jsonc
{ "mode": "partial", "interval_sec": 60, "trigger": "schedule" }
```

| 字段 | 类型 | 取值 | 说明 |
|---|---|---|---|
| mode | string | `full` \| `partial` \| `none` | 全刷/局刷/不刷 |
| interval_sec | integer | ≥0 | 定时轮询间隔（秒）；`0` 表示不靠定时 |
| trigger | string | `schedule` \| `event` \| `none` | `schedule`=按 interval_sec 定时；`event`=仅 version 变更/手动刷新触发；`none`=从不自动刷 |

### 5.2 time 模块

```jsonc
{
  "id": "time", "type": "time",
  "x": 0, "y": 0, "w": 800, "h": 46,
  "visible": true,
  "refresh": { "mode": "partial", "interval_sec": 60, "trigger": "schedule" },
  "data": {
    "date": "2026-12-02",                 // string，YYYY-MM-DD
    "weekday": "周三",                     // string
    "lunar": "农历十月廿三",               // string，可空
    "holiday": "工作日",                   // string，可空（工作日/春节等）
    "weather_summary": {
      "temp": "23",                       // string，温度（℃）
      "text": "晴",                        // string，天气现象文字
      "code": "100"                       // string，和风天气现象码（图标用）
    }
  }
}
```

### 5.3 word 模块（词条列表）

`data.words` 是有序词条列表（最多 5 条，从上到下依次排布）：当前时段新词在前；下午时段再带上当天上午的新词；其后是到期复习词。每项带 `kind`（`new` | `review`），仅用于排序与扩展，**设备渲染时不区分样式、不分段**。设备按实际折行高度逐条放置，放不下的整条不画（第一条放不下时先去掉例句）。

`today` / `review` 是为旧固件保留的**兼容字段**（`today` = 当前时段新词，`review` = 列表中第一个复习词），新固件只读 `words`。

服务端语义：新词与复习词均**下发即推进**（新词记为已学；到期复习词记为已复习，同一天幂等；后台预览不推进）。只有排在列表前 K 位（按模块高度粗估容量）的复习词会被推进。

```jsonc
{
  "id": "word", "type": "word",
  "x": 0, "y": 48, "w": 400, "h": 432,
  "visible": true,
  "refresh": { "mode": "full", "interval_sec": 0, "trigger": "schedule" },
  "data": {
    "period": "pm",                       // string，am | pm
    "words": [                            // array<object>，词条列表（≤5），字段同 today，另带 kind
      {
        "kind": "new",                    // new | review
        "word": "serendipity",
        "phonetic": "/ˌsɛrənˈdɪpɪti/",
        "pos": "noun",
        "meaning": "意外发现珍宝的运气",
        "meaning_en": "the occurrence and development of events by chance in a happy way",
        "example": { "en": "A fortunate stroke of serendipity.", "zh": "机缘巧合带来的好运。" }
      },
      {
        "kind": "review",
        "word": "ephemeral",
        "phonetic": "/ɪˈfemərəl/",
        "pos": "adj",
        "meaning": "短暂的；转瞬即逝的",
        "meaning_en": "lasting for a very short time",
        "example": { "en": "Fame is ephemeral.", "zh": "名声是短暂的。" }
      }
    ],
    "today": {                            // object，【兼容字段】今日新词
      "word": "serendipity",
      "phonetic": "/ˌsɛrənˈdɪpɪti/",
      "pos": "noun",
      "meaning": "意外发现珍宝的运气",       // 中英双语释义（中文）
      "meaning_en": "the occurrence and development of events by chance in a happy way",
      "example": {
        "en": "A fortunate stroke of serendipity.",
        "zh": "机缘巧合带来的好运。"
      }
    },
    "review": {                           // object|null，【兼容字段】第一个复习词（无则 null）
      "word": "ephemeral",
      "phonetic": "/ɪˈfemərəl/",
      "pos": "adj",
      "meaning": "短暂的；转瞬即逝的",
      "meaning_en": "lasting for a very short time",
      "example": { "en": "Fame is ephemeral.", "zh": "名声是短暂的。" }
    }
  }
}
```

> 列表按词 id 去重：同一个词在 `words` 中只出现一次（此前「复习词与新词可能为同一词、不去重」的约定仅适用于旧版 today/review 两个槽位，列表化后改为去重）。

### 5.4 memo 模块

```jsonc
{
  "id": "memo", "type": "memo",
  "x": 400, "y": 264, "w": 400, "h": 216,
  "visible": true,
  "auto_hide_if_empty": true,             // bool，无内容时服务端自动隐藏
  "refresh": { "mode": "partial", "interval_sec": 0, "trigger": "event" },
  "data": { "text": "记得给爸妈打电话" }    // string，底栏左侧文本
}
```

> 有可展示的每日一句时，`data.text` 只放这一句（来自 [一言](https://hitokoto.cn)，见仓库 README「每日一句」）。没有可展示句子时，才把备忘按序号拼进 `data.text`。

### 5.5 image 模块

```jsonc
{
  "id": "image", "type": "image",
  "x": 400, "y": 48, "w": 400, "h": 216,
  "visible": true,
  "preset": "grid2x2",                    // string，六种预设之一（§5.5.1）
  "snap": { "enabled": true, "gap": 8 },  // object，自动吸附（gap 强制 8 的倍数）
  "items": [                              // array，子图（数量由 preset 决定）
    { "img": "img1", "rotate": 0, "flip_h": false, "flip_v": false },
    { "img": "img2", "rotate": 0, "flip_h": false, "flip_v": false }
  ],
  "refresh": { "mode": "full", "interval_sec": 0, "trigger": "event" },
  "data": {
    "image_id": "composed/1",             // string，服务端拼合图 id
    "image_url": "/api/v1/device/image/composed/1"  // string，下载路径
  }
}
```

**items 子图字段**：

| 字段 | 类型 | 说明 |
|---|---|---|
| img | string | 图片引用（image_id） |
| rotate | integer | 旋转角度，仅支持 0/90/180/270 |
| flip_h | boolean | 水平翻转 |
| flip_v | boolean | 垂直翻转 |

> 注：`scale` 字段已移除（2026-12-02 确认）。子图恒等比例铺满（cover）格子，不支持手动缩放。

#### 5.5.1 六种 preset 枚举（固定预设布局）

| preset | 名称 | 子图数量 |
|---|---|---|
| `single` | 单图 | 1 |
| `left-right-2` | 左右 2 图 | 2 |
| `top-bottom-2` | 上下 2 图 | 2 |
| `grid2x2` | 田字 4 图 | 4 |
| `left-big-right-2` | 左大右二 | 3 |
| `top-big-bottom-3` | 上大下三 | 4 |

---

## 6. 图片三值位图编码契约（T07 服务端渲染 ⇄ T13/T16 固件渲染的最大耦合点）

| 项 | 约定 |
|---|---|
| 格式 | 1bpp **双平面**：`黑/白平面` + `红/白平面`，各 `(w×h)/8` 字节；全屏 800×480 时各 48000 字节、共 96000 字节 |
| 字节序 | 每字节 8 像素，**MSB 优先**（bit7 = 最左像素），与 GxEPD2 一致 |
| 行序 | 从上到下；行内不足 8 像素按整字节右侧补零 |
| 黑色 | 黑平面 bit=1，红平面 bit=0 |
| 红色 | 红平面 bit=1，黑平面 bit=0 |
| 白色 | 两平面 bit 均为 0 |
| 三值化取舍 | 逐像素判定，**不产生「既黑又红」像素**（黑平面与红平面同一像素不同时为 1） |
| 传输 | `GET /api/v1/device/image/:id` 返回 raw 二进制，`Content-Type: application/octet-stream`，附 `ETag`（内容 MD5）+ `Content-Length` |
| 三值化规则 | 亮度低于黑阈值 → 黑；偏红（R 明显高于 G/B 且饱和度够）→ 红；其余 → 白 |

> 字节顺序（MSB 优先）是固件 T13/T16 直接刷屏的关键，服务端 T07 必须严格按此输出，否则固件白屏。

---

## 7. 幂等与条件请求

- **图片上传幂等**：对图片内容算 MD5，服务端按 hash 去重；重复上传返回同一 `image_id`。
- **图片上传校验**：仅支持 JPEG / PNG / GIF / WebP / BMP（HEIC 等不支持）。无法解码返回 `40001`（`unsupported image format`）；像素数（宽×高）超过 6400 万返回 `40001`（`image too large`）。
- **图片处理规则**：JPEG 按 EXIF 方向自动校正；透明像素按白底处理；缩放使用高质量重采样（cover 裁切），三值化按「黑/白/红最近色 + 蛇形 Floyd-Steinberg」。
- **图片下载校验**：响应头带 `ETag`（内容 MD5）+ `Content-Length`；设备下载后校验，失败重试。
- **`GET /state` 条件请求**：响应带 `ETag: "<version>"`；设备带 `If-None-Match` 请求，未变更返回 `304`（空 body）。
- **OTA 分片幂等**：相同 `offset` 返回相同数据，支持断点续传。

---

## 8. version 语义（SDS §4.4）

- **作用域：`device_id` 维度**（非全局）。存 `devices.version` 字段。
- 任何影响该设备展示的变更（布局/备忘/图片/单词/设置/时区）触发该设备 `version + 1`，统一经 `bumpVersion(deviceID)` 入口。
- 多设备互不干扰：A 设备改布局不影响 B 设备的 version。
- 心跳响应携带**该设备自己的 version**，设备只比对自身 version。

## 9. time 字段语义（SDS §5）

- `server_utc`：服务器真实 UTC 时间（`time.Now().UTC()` 生成，RFC3339，勿硬编码）。
- 设备显示时间 = `server_utc + tz_offset_min`。
- 设备每次心跳/拉取 state 用 `server_utc` 校准本地 RTC；本地 RTC 仅作离线兜底。
- 时区切换 → `tz_offset_min`/`tz_name` 变化 → version+1 → 设备全屏重刷。

## 10. refresh.trigger 语义

| trigger | 含义 |
|---|---|
| `schedule` | 按 `interval_sec` 定时轮询刷新 |
| `event` | 仅服务端 version 变更 / 手动刷新触发（`interval_sec=0`） |
| `none` | 从不自动刷 |

- 单词模块：`trigger=schedule`，`word_switch_hours=[0,14]`（0 点切上午词、14 点切下午词），**切词判定在服务端**，设备不做时段判断。
- 设备不按 `heartbeat_interval_sec` 周期心跳。实际连网时刻是每天 0:00、14:00，以及单击 IO3。这三次会上报电量、拉取排版/单词/天气/农历，并检查固件。其余时间 WiFi 关闭，时钟仍本地每分钟局刷。该字段仍随 state 下发。
- 日历模块：`trigger=schedule`，**独立刷新**（每日一次，不与单词 00:00/14:00 绑定）。设备侧日历内容随 0:00 那次同步更新，不再单独连网。
- 备忘/图片模块：`trigger=event`（默认不自动刷，靠 version 变更/手动刷新）。

---

## 11. 电量检测说明（设备本地渲染）

- 电量/信号等设备本地物理状态**由固件自行检测并在本地渲染**（`analogRead(GPIO0)` 测电压 → 换算百分比 → 低电量角标），不再通过 `device_status` 下发（该字段已从契约移除，见 §4）。
- 硬件拓扑（2026-12-04 核对，详见设计文档 10.3-F）：两节标称 3.7 V 锂电池**并联**，电压不叠加。正极接到主板丝印 +5V，两节正极与该 +5V 汇在 Type-C 的同一只引脚；负极接 GND。未插线时 GPIO0 测的是电池电压；插线后同一节点带上插口电压。该脚是否为 VBUS、中间有无二极管，尚未确认。
- 分压为 `Vbat → R1 → GPIO0 → R2 → GND`。R1、R2 均为五环绿棕黑橙棕，**510 kΩ ±1%**，分压比 `(R1+R2)/R2 = 2`。
- 早前的 k≈4.69、分压比 ≈4.27（按 300 kΩ/100 kΩ 估算）以及 raw≈3228→3.73 V，是阻值未知时的反推，不是万用表读数。固件尚未按分压比 2 修改系数，也未设置 ADC 衰减（core 默认 11 dB）。

---

*（契约完。机读规范见同目录 `openapi.yaml`，样例见 `docs/examples/device-state.example.json`。）*
