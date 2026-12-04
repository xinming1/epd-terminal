// Package aggregator 实现数据聚合：天气、每日单词、农历/节假日。
package aggregator

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// WeatherSummary 对应契约 time 模块 data.weather_summary 字段。
type WeatherSummary struct {
	Temp string `json:"temp"` // 温度（℃）
	Text string `json:"text"` // 天气现象文字
	Code string `json:"code"` // 和风天气现象码
}

// Placeholder 返回天气占位（"--"），用于上游失败兜底（SDS §9.2 天气为空规则）。
func PlaceholderWeather() WeatherSummary {
	return WeatherSummary{Temp: "--", Text: "--", Code: "--"}
}

// WeatherClient 封装和风天气 API 调用与缓存。
// 缓存：内存 + 落库（settings 表，key 前缀 weather_cache），TTL 10~30 分钟。
// 免费额度 1000 次/日，务必缓存，勿每次请求都打上游。
type WeatherClient struct {
	APIKey   string // 和风天气 Key
	Host     string // 和风天气 API Host（个人专属域名，如 abc123.qweatherapi.com）
	Location string // 城市 LocationID 或经纬度 "lon,lat"

	mu       sync.Mutex
	cached   *WeatherSummary
	cachedAt time.Time
	ttl      time.Duration

	// getSetting/putSetting 用于落库缓存，允许为 nil（仅内存缓存）。
	getSetting func(key string) (string, error)
	putSetting func(key, value string) error

	client *http.Client
}

// NewWeatherClient 构造天气客户端。落库缓存回调通过 SetCache 注入（可选）。
func NewWeatherClient(apiKey, host, location string) *WeatherClient {
	return &WeatherClient{
		APIKey:   apiKey,
		Host:     host,
		Location: location,
		ttl:      15 * time.Minute,
		client:   &http.Client{Timeout: 8 * time.Second},
	}
}

// SetCache 注入落库缓存回调。
func (w *WeatherClient) SetCache(get func(string) (string, error), put func(string, string) error) {
	w.getSetting = get
	w.putSetting = put
}

// SetTTL 设置缓存有效期（默认 15 分钟，可调 10~30 分钟）。
func (w *WeatherClient) SetTTL(d time.Duration) { w.ttl = d }

// Get 返回当前天气摘要。优先内存缓存；过期后重新打上游；
// 上游失败时依次用内存旧缓存、落库缓存兜底，均无则返回占位。
func (w *WeatherClient) Get(now time.Time) WeatherSummary {
	w.mu.Lock()
	defer w.mu.Unlock()

	// 内存缓存未过期 → 直接返回
	if w.cached != nil && now.Sub(w.cachedAt) < w.ttl {
		return *w.cached
	}

	// 过期：先尝试打上游
	s := w.fetch()
	if s.Text == "--" {
		// 上游失败：优先用内存旧缓存兜底
		if w.cached != nil {
			return *w.cached
		}
		// 无内存缓存：用落库缓存兜底
		if w.getSetting != nil {
			if raw, err := w.getSetting("weather_cache"); err == nil && raw != "" {
				var cs WeatherSummary
				if json.Unmarshal([]byte(raw), &cs) == nil && cs.Text != "--" {
					w.cached = &cs
					w.cachedAt = now
					return cs
				}
			}
		}
		// 均无 → 占位
		return s
	}

	// 上游成功：更新内存 + 落库缓存
	w.cached = &s
	w.cachedAt = now
	if w.putSetting != nil {
		if raw, err := json.Marshal(s); err == nil {
			_ = w.putSetting("weather_cache", string(raw))
		}
	}
	return s
}

// fetch 调用和风天气 API。任何失败均返回占位。
func (w *WeatherClient) fetch() WeatherSummary {
	if w.APIKey == "" {
		return PlaceholderWeather()
	}
	// 和风天气改版后使用「个人 API Host」；未配置时兜底旧公共域名（已废弃，仅兼容）。
	host := NormalizeHost(w.Host)
	if host == "" {
		host = "devapi.qweather.com"
	}
	url := fmt.Sprintf("https://%s/v7/weather/now?location=%s&key=%s",
		host, w.Location, w.APIKey)
	resp, err := w.client.Get(url)
	if err != nil {
		return PlaceholderWeather()
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return PlaceholderWeather()
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return PlaceholderWeather()
	}
	var parsed struct {
		Code string `json:"code"` // 和风响应码，"200" 表示成功
		Now  struct {
			Temp      string `json:"temp"`
			Text      string `json:"text"`
			Icon      string `json:"icon"`
			FeelsLike string `json:"feelsLike"`
		} `json:"now"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return PlaceholderWeather()
	}
	if parsed.Code != "200" {
		return PlaceholderWeather()
	}
	return WeatherSummary{
		Temp: parsed.Now.Temp,
		Text: parsed.Now.Text,
		Code: parsed.Now.Icon,
	}
}

// CityInfo 城市搜索结果项（和风 geo/v2/city/lookup 的 location 数组元素）。
type CityInfo struct {
	ID   string `json:"id"`   // LocationID，如 101010100
	Name string `json:"name"` // 城市名，如 北京
	Adm1 string `json:"adm1"` // 一级行政区，如 北京市
	Adm2 string `json:"adm2"` // 二级行政区，如 北京
}

// NormalizeHost 规整用户填写的 Host：去掉 http(s):// 前缀、路径与首尾空白。
func NormalizeHost(h string) string {
	h = strings.TrimSpace(h)
	h = strings.TrimPrefix(h, "https://")
	h = strings.TrimPrefix(h, "http://")
	if i := strings.Index(h, "/"); i >= 0 {
		h = h[:i]
	}
	return h
}

// describeQWeatherError 把和风非 200 响应转成可读原因。
// 新版 API 返回 {"error":{"status":401,"title":"...","detail":"..."}}，
// 旧版返回 {"code":"401"}。
func describeQWeatherError(status int, body []byte) string {
	var e struct {
		Error struct {
			Title  string `json:"title"`
			Detail string `json:"detail"`
		} `json:"error"`
		Code string `json:"code"`
	}
	_ = json.Unmarshal(body, &e)
	reason := ""
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		reason = "Key 无效或与 Host 不匹配"
	case http.StatusTooManyRequests:
		reason = "请求过于频繁或额度已用完"
	case http.StatusNotFound:
		reason = "Host 不正确（接口不存在）"
	}
	detail := strings.TrimSpace(e.Error.Title + " " + e.Error.Detail)
	msg := fmt.Sprintf("和风天气返回 HTTP %d", status)
	if reason != "" {
		msg += "：" + reason
	}
	if detail != "" {
		msg += "（" + detail + "）"
	}
	return msg
}

// SearchCity 按关键字搜索城市，返回匹配列表（含 LocationID）。
// 调和风 geo/v2/city/lookup 接口；需已配置 API Key + Host。
func (w *WeatherClient) SearchCity(keyword string) ([]CityInfo, error) {
	if w.APIKey == "" {
		return nil, fmt.Errorf("weather key not configured")
	}
	host := NormalizeHost(w.Host)
	if host == "" {
		host = "geoapi.qweather.com" // 旧公共域名兜底（已废弃，仅兼容）
	}
	u := fmt.Sprintf("https://%s/geo/v2/city/lookup?location=%s&key=%s",
		host, url.QueryEscape(keyword), url.QueryEscape(w.APIKey))
	resp, err := w.client.Get(u)
	if err != nil {
		return nil, fmt.Errorf("无法连接和风天气 Host（%s）：请检查 Host 是否正确，网络是否可达", host)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s", describeQWeatherError(resp.StatusCode, body))
	}
	var parsed struct {
		Code     string `json:"code"`
		Location []struct {
			Name string `json:"name"`
			ID   string `json:"id"`
			Adm1 string `json:"adm1"`
			Adm2 string `json:"adm2"`
		} `json:"location"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	if parsed.Code == "404" {
		return []CityInfo{}, nil // 无匹配城市
	}
	if parsed.Code != "200" {
		return nil, fmt.Errorf("和风天气返回错误码 %s", parsed.Code)
	}
	cities := make([]CityInfo, 0, len(parsed.Location))
	for _, loc := range parsed.Location {
		cities = append(cities, CityInfo{
			ID:   loc.ID,
			Name: loc.Name,
			Adm1: loc.Adm1,
			Adm2: loc.Adm2,
		})
	}
	return cities, nil
}
