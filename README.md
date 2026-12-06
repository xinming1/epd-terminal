# epd-terminal

![实机照片](docs/images/device.jpg)

基于 ESP32-C3 的 7.5 寸三色墨水屏信息终端。屏幕展示每日单词、天气、日历、备忘和自定义图片；Go 服务端负责数据聚合、布局配置、图片三色化与固件 OTA，用 Docker 部署在家庭 NAS 上。

硬件：ESP32-C3 + GD7965 驱动的 800×480 黑白红墨水屏（GxEPD2 `GxEPD2_750c_Z08`）。全刷出完整画面，局刷只更新黑白区域（时钟等）。设备与服务端通过内网 HTTP 和设备 token 通信。

## 项目状态

本项目为**纯 AI 开发**，方案、接口契约、固件与服务端代码均由 AI 生成。**很多功能仍待完善**，当前版本不保证完整可用，请以实机表现为准。

设计与接口细节见 `docs/` 目录。

## 每日一句

底栏左侧的每日一句来自 [一言](https://hitokoto.cn)。服务端每天向一言拉取一句文学、影视或诗词，保存在本地。可以在管理后台隐藏不合适的句子、改选历史句子，或把某一句设为默认。设为默认后，屏幕每天都显示这一句，之后拉到的新句子仍会留下，只是不默认展示。

一言语句接口说明：[developer.hitokoto.cn/sentence](https://developer.hitokoto.cn/sentence/)。一言是公益项目，使用时请保留出处。

## 目录

| 路径 | 内容 |
| --- | --- |
| `epd-firmware/` | ESP32 固件（Arduino）：配网、拉状态、渲染、局刷队列、OTA |
| `server/` | Go 服务端、管理后台、SQLite、Docker 部署 |
| `docs/` | 方案、接口契约、UI 稿与评审记录 |
| `墨水屏测试程序/` | 早期硬件点亮与核对脚本 |

## 文档

| 文档 | 说明 |
| --- | --- |
| [设计文档](docs/墨水屏信息终端-设计文档.md) | 需求、架构与硬件结论（v0.5） |
| [缺失项需求规格](docs/墨水屏信息终端-缺失项需求规格文档.md) | SRS |
| [缺失项设计补全](docs/墨水屏信息终端-缺失项设计补全文档.md) | SDS |
| [评审收口总结](docs/墨水屏信息终端-评审收口总结.md) | 评审结论与已对齐项 |
| [子任务拆分](docs/墨水屏信息终端-子任务拆分文档.md) | 开发任务拆分 |
| [接口契约](docs/api-contract.md) | 人读契约；机读以 [openapi.yaml](docs/openapi.yaml) 为准 |
| [OTA 流程](docs/ota-flow.md) | 固件分片升级 |
| [UI 设计稿](docs/墨水屏信息终端-UI设计稿.html) | 屏幕与后台界面稿 |
| [UI 改造方案](docs/UI改造设计方案.md) | 单词优先的版式改造 |
| [UI 改造设计稿](docs/UI改造设计稿.html) | 改造后的界面稿 |

## 运行服务端

在 `server/` 中复制 `.env.example` 为 `.env`，填入管理后台密码与和风天气密钥，然后：

```bash
docker compose build
docker compose up -d
```

管理后台默认在 `http://<主机>:18080`。把本机数据迁到 NAS 时，用 `server/scripts/export-for-nas.ps1` 导出数据包，在后台「设置 → 导入本机数据包」上传。

固件用 Arduino IDE 打开 `epd-firmware/epd-firmware.ino` 编译烧录。首次上电进入 AP 配网，写入服务端地址。
