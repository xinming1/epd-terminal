# OTA 固件升级流程说明（设备侧参照）

> 版本：v1.0 · 日期：2026-12-02
> 依据：SDS §2、T01 契约、T09 服务端实现
> 读者：固件开发者（T17 OTA 客户端实现参照）

## 1. 总体流程

```
[服务端] 上传固件 → 记录 version/size/sha256 → status=available
[设备]  每次心跳响应携带 firmware 信息：
        { available, version, size, sha256, forced }
        │
        ├─ forced=false（非强制）：设备在「电量充足 + 空闲」时升级
        └─ forced=true（强制）：设备尽快升级
              │
              ▼
[设备]  GET /api/v1/device/firmware/part?version=<v>&offset=<n>&len=4096
        逐片下载（单片 ≤4KB，缓解无 PSRAM 缓冲压力）
              │
              ▼
[设备]  全部下载完成 → 本地计算 SHA-256 比对 → 不一致则丢弃重下
              │
              ▼
[设备]  校验通过 → 写入 OTA 分区（屏幕保持旧画面）
              │
              ▼
[设备]  写入完成 → 重启切换启动分区
              │
              ├─ 新固件启动成功 → 上报 stage=success
              └─ 启动失败（看门狗/多次重启）→ 自动回滚旧分区 → 上报 stage=failed
```

## 2. 分区与回滚

- ESP32-C3 4MB Flash，双 OTA 分区（`partitions_ota_4mb_storage.csv`）：
  - `ota_0` / `ota_1` 各 1.5MB（app）
  - `spiffs` 896KB（字库/缓存，**中文字库放这里，勿塞进固件**）
- 回滚机制：OTA 双分区原生支持，写入另一分区、校验后切换启动分区，失败自动回滚。

## 3. 服务端接口

| Method | Path | 鉴权 | 说明 |
|---|---|---|---|
| POST | `/api/v1/admin/firmware` | Basic(写) | multipart 上传（version + file），算 size+sha256 |
| GET | `/api/v1/admin/firmware` | Basic(读) | 固件列表 |
| PUT | `/api/v1/admin/firmware/:version/status` | Basic(写) | 切换 available/disabled + forced |
| GET | `/api/v1/device/firmware/part` | Bearer | 分片下载 `?version=&offset=&len=`（默认 4096） |
| POST | `/api/v1/device/firmware/result` | Bearer | 上报升级结果 |

### 3.1 分片下载细节

- 请求：`GET /api/v1/device/firmware/part?version=1.2.0&offset=0&len=4096`
- 响应：raw 二进制（`Content-Type: application/octet-stream`），响应头携带：
  - `X-Firmware-Version`、`X-Firmware-Size`、`X-Firmware-SHA256`、`X-Offset`
- **幂等**：相同 `offset` 返回相同数据，支持断点续传。
- `offset` 越界（≥ size）返回 `40001`。

### 3.2 结果上报

`POST /api/v1/device/firmware/result` 请求体：

```json
{ "version": "1.2.0", "stage": "success", "error": "" }
```

`stage` 取值：`download`（下载中）/ `verify`（校验中）/ `write`（写入中）/ `reboot`（重启）/ `success`（成功）/ `failed`（失败）。
失败时 `error` 填原因（如 `verify sha256 mismatch`），服务端记录 ERROR 日志。

## 4. 关键决策

| 决策 | 结论 |
|---|---|
| 分片大小 | 4KB/片（无 PSRAM） |
| 校验 | SHA-256（服务端算好下发） |
| 升级时机 | 非强制=空闲+电量足；强制=立即 |
| 显示策略 | 升级全程屏幕静止旧画面 |
| 防变砖 | 双分区 + 启动计数回滚 |

## 5. 失败与兜底（验收重点）

1. **下载中断重试**：分片幂等，断点续传；下个心跳周期带退避重试。
2. **校验失败丢弃**：SHA-256 不一致 → 丢弃新固件，旧固件继续运行。
3. **双分区回滚**：启动失败自动回滚到上一个可启动分区。
4. **防变砖兜底**：OTA 分区校验 + 启动计数，连续多次启动失败强制回滚。

## 6. 固件侧实现要点（T17 参照）

- 心跳拿到 firmware 信息后，比对本地当前版本，决定是否升级。
- 逐片下载时用 4KB 缓冲，写入 OTA 分区。
- 下载完成后 SHA-256 校验，不一致丢弃重下。
- 校验通过后切换启动分区并重启。
- 新固件启动成功后上报 `success`；失败（看门狗）自动回滚并上报 `failed`。
