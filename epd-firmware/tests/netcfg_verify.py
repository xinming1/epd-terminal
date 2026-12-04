#!/usr/bin/env python3
# ============================================================
# T14 网络层算法等价验证（Python 复刻）
# 覆盖：HTTP 状态码归类（401/404 → 待重新注册）、NVS 配置往返一致
# ============================================================

class HeartbeatResult:
    Ok = 0; Unauthorized = 1; ServerUnreachable = 2; Error = 3

def classify_response(code):
    if code == 200: return HeartbeatResult.Ok
    if code in (401, 404): return HeartbeatResult.Unauthorized
    if code < 0: return HeartbeatResult.ServerUnreachable
    return HeartbeatResult.Error

class DeviceConfig:
    def __init__(self):
        self.server_url = ""; self.wifi_ssid = ""; self.wifi_pass = ""
        self.device_id = ""; self.device_token = ""
    def has_server_url(self): return self.server_url != ""
    def has_token(self): return self.device_token != ""

# NVS 存储模拟（内存 map，验证往返一致）
class FakeNvs:
    def __init__(self): self.data = {}
    def put(self, k, v): self.data[k] = v
    def get(self, k, default=""): return self.data.get(k, default)

def nvs_save(store, cfg):
    store.put("server_url", cfg.server_url)
    store.put("wifi_ssid", cfg.wifi_ssid)
    store.put("wifi_pass", cfg.wifi_pass)
    store.put("device_id", cfg.device_id)
    store.put("device_token", cfg.device_token)

def nvs_load(store):
    c = DeviceConfig()
    c.server_url = store.get("server_url")
    c.wifi_ssid = store.get("wifi_ssid")
    c.wifi_pass = store.get("wifi_pass")
    c.device_id = store.get("device_id")
    c.device_token = store.get("device_token")
    return c

pass_count = 0; fail_count = 0
def check(cond, name):
    global pass_count, fail_count
    if cond: pass_count += 1; print(f"  [PASS] {name}")
    else: fail_count += 1; print(f"  [FAIL] {name}")

print("===== T14 网络层算法验证（Python 复刻）=====")

print("\n[测试1] HTTP 状态码归类")
check(classify_response(200) == HeartbeatResult.Ok, "200 → Ok")
check(classify_response(401) == HeartbeatResult.Unauthorized, "401 → 待重新注册")
check(classify_response(404) == HeartbeatResult.Unauthorized, "404 → 设备未注册（40401）")
check(classify_response(-1) == HeartbeatResult.ServerUnreachable, "负值 → 不可达")
check(classify_response(500) == HeartbeatResult.Error, "500 → Error")

print("\n[测试2] 配置判定")
empty = DeviceConfig()
check(empty.has_server_url() == False, "空配置 has_server_url=False")
check(empty.has_token() == False, "空配置 has_token=False")
full = DeviceConfig(); full.server_url = "http://x:8080"; full.device_token = "tok"
check(full.has_server_url() == True, "有地址 has_server_url=True")
check(full.has_token() == True, "有 token has_token=True")

print("\n[测试3] NVS 读写往返一致")
store = FakeNvs()
cfg = DeviceConfig()
cfg.server_url = "http://192.168.1.100:8080"
cfg.wifi_ssid = "MyWiFi"; cfg.wifi_pass = "pass123"
cfg.device_id = "dev-001"; cfg.device_token = "tok-abc"
nvs_save(store, cfg)
loaded = nvs_load(store)
check(loaded.server_url == cfg.server_url, "server_url 往返一致")
check(loaded.wifi_ssid == cfg.wifi_ssid, "wifi_ssid 往返一致")
check(loaded.wifi_pass == cfg.wifi_pass, "wifi_pass 往返一致")
check(loaded.device_id == cfg.device_id, "device_id 往返一致")
check(loaded.device_token == cfg.device_token, "device_token 往返一致")

print(f"\n===== 结果：{pass_count} 通过，{fail_count} 失败 =====")
exit(0 if fail_count == 0 else 1)
