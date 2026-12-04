// ============================================================
// ap_config 实现
// ============================================================
#include "ap_config.h"

namespace epd {

const char* ApConfig::start() {
  // 热点名：EPD-XXXX（取芯片 MAC 后 4 位保证唯一）
  uint64_t mac = ESP.getEfuseMac();
  snprintf(ap_ssid_, sizeof(ap_ssid_), "EPD-%04X", (unsigned)(mac & 0xFFFF));

  // AP+STA 双模式：既能开热点配网，又能 scanNetworks 扫描附近 WiFi
  // （纯 AP 模式下 scanNetworks 可能不稳定/返回空）
  WiFi.mode(WIFI_AP_STA);
  WiFi.softAP(ap_ssid_);

  server_.on("/", [this]() { handleRoot(); });
  server_.on("/save", HTTP_POST, [this]() { handleSave(); });
  server_.on("/scan", [this]() { handleScan(); });
  server_.begin();

  Serial.printf("[ap_config] AP 热点已开: %s，请在浏览器访问 192.168.4.1 配网\n", ap_ssid_);
  return ap_ssid_;
}

void ApConfig::handleClient() {
  server_.handleClient();
}

void ApConfig::handleRoot() {
  String html = R"rawliteral(
<!DOCTYPE html><html><head><meta charset="utf-8"><title>墨水屏配网</title>
<meta name="viewport" content="width=device-width,initial-scale=1">
<style>
body{font-family:sans-serif;padding:20px;max-width:520px;margin:0 auto}
h2{margin-bottom:4px}
label{display:block;margin:14px 0 4px;font-weight:600}
input,select{width:100%;padding:10px;font-size:15px;box-sizing:border-box;border:1px solid #ccc;border-radius:6px}
.err{color:#d32f2f;font-size:13px;margin-top:4px;display:none}
.hint{color:#888;font-size:12px;margin-top:4px}
.row{display:flex;gap:8px}
.row input{flex:1}
.row button{white-space:nowrap;padding:10px 16px;border:1px solid #ccc;border-radius:6px;background:#f5f5f5}
button[type=submit]{width:100%;padding:12px;margin-top:20px;background:#2c7be5;color:#fff;border:none;border-radius:6px;font-size:16px}
#scanStatus{font-size:12px;color:#888;margin-top:6px}
</style>
</head><body>
<h2>墨水屏信息终端 · 配网</h2>

<form method="POST" action="/save" id="cfgForm">
  <label>服务端地址（含端口）:</label>
  <input type="text" name="server_url" id="server_url"
         placeholder="http://192.168.1.100:18080" value="http://">
  <div class="err" id="urlErr">地址格式不正确，应为 http://IP:端口 或 https://域名:端口</div>
  <div class="hint">格式：http:// 或 https:// 开头，且必须包含端口号（如 :18080）</div>

  <label>WiFi 名称:</label>
  <div class="row">
    <select name="wifi_ssid" id="wifi_ssid">
      <option value="">— 选择或手动输入 —</option>
    </select>
    <button type="button" onclick="scanWifi()">扫描</button>
  </div>
  <input type="text" id="wifi_ssid_manual" placeholder="未列出的 WiFi 可手动输入名称"
         style="margin-top:6px">
  <div id="scanStatus"></div>

  <label>WiFi 密码:</label>
  <input type="password" name="wifi_pass" style="width:100%;padding:10px;font-size:15px;box-sizing:border-box;border:1px solid #ccc;border-radius:6px">

  <button type="submit">保存并连接</button>
</form>

<script>
// 服务端地址格式校验：http(s):// 开头 + 含端口
function validateUrl(u){
  var m = u.match(/^https?:\/\/[A-Za-z0-9.\-]+(:\d{1,5})?/);
  if(!m) return false;
  if(m[0] !== u) return false; // 不允许多余字符
  // 必须含端口（:数字）
  if(!/:\d{1,5}$/.test(u) && !/:\d{1,5}\//.test(u)) return false;
  return true;
}
document.getElementById('cfgForm').addEventListener('submit', function(e){
  var url = document.getElementById('server_url').value.trim();
  if(!validateUrl(url)){
    e.preventDefault();
    document.getElementById('urlErr').style.display='block';
    return;
  }
  document.getElementById('urlErr').style.display='none';
  // 若手动输入了 WiFi 名，覆盖下拉框值
  var manual = document.getElementById('wifi_ssid_manual').value.trim();
  if(manual) document.getElementById('wifi_ssid').value = manual;
  var ssid = document.getElementById('wifi_ssid').value;
  if(!ssid){ e.preventDefault(); alert('请选择或输入 WiFi 名称'); }
});
// 下拉框变化时同步手动输入框
document.getElementById('wifi_ssid').addEventListener('change', function(){
  document.getElementById('wifi_ssid_manual').value = this.value;
});

function scanWifi(){
  var st = document.getElementById('scanStatus');
  st.textContent = '扫描中…';
  fetch('/scan').then(r=>r.json()).then(list=>{
    var sel = document.getElementById('wifi_ssid');
    sel.innerHTML = '<option value="">— 选择 WiFi —</option>';
    list.forEach(function(n){
      var o = document.createElement('option');
      o.value = n; o.textContent = n;
      sel.appendChild(o);
    });
    st.textContent = '扫描完成，共 ' + list.length + ' 个网络';
  }).catch(function(){
    st.textContent = '扫描失败';
  });
}
</script>
</body></html>
)rawliteral";
  server_.send(200, "text/html; charset=utf-8", html);
}

// GET /scan：返回附近 WiFi 名称列表（JSON 字符串数组）
void ApConfig::handleScan() {
  int n = WiFi.scanNetworks();
  String json = "[";
  for (int i = 0; i < n; ++i) {
    if (i > 0) json += ",";
    json += "\"" + WiFi.SSID(i) + "\"";
  }
  json += "]";
  server_.send(200, "application/json", json);
}

void ApConfig::handleSave() {
  String url = server_.arg("server_url");
  String ssid = server_.arg("wifi_ssid");
  String pass = server_.arg("wifi_pass");

  url.trim();
  ssid.trim();

  // 校验 1：必须 http:// 或 https:// 开头
  if (!url.startsWith("http://") && !url.startsWith("https://")) {
    server_.send(400, "text/plain; charset=utf-8",
                 "服务端地址必须以 http:// 或 https:// 开头");
    return;
  }
  // 校验 2：必须含端口（:数字），且格式基本合法
  // 提取 host:port 部分（去掉协议后的第一段）
  String rest = url.substring(url.indexOf("://") + 3);
  bool has_port = false;
  for (size_t i = 0; i < rest.length(); ++i) {
    if (rest[i] == ':') { has_port = true; break; }
    if (rest[i] == '/') break; // 到路径了还没端口
  }
  if (!has_port) {
    server_.send(400, "text/plain; charset=utf-8",
                 "服务端地址缺少端口号，请填写如 http://192.168.1.100:18080");
    return;
  }
  // 校验 3：WiFi 名不能为空
  if (ssid.length() == 0) {
    server_.send(400, "text/plain; charset=utf-8",
                 "请选择或输入 WiFi 名称");
    return;
  }

  NvsStore store;
  DeviceConfig cfg;
  store.load(cfg);
  snprintf(cfg.server_url, sizeof(cfg.server_url), "%s", url.c_str());
  snprintf(cfg.wifi_ssid, sizeof(cfg.wifi_ssid), "%s", ssid.c_str());
  snprintf(cfg.wifi_pass, sizeof(cfg.wifi_pass), "%s", pass.c_str());
  store.save(cfg);

  configured_ = true;
  server_.send(200, "text/plain; charset=utf-8", "配置已保存，设备将重启并连接。");
  Serial.println("[ap_config] 配网完成，配置已存 NVS");
}

void ApConfig::stop() {
  server_.stop();
  WiFi.softAPdisconnect(true);
}

} // namespace epd
