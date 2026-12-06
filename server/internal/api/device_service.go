package api

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log/slog"
	"strings"
	"time"

	"esp-epd-server/internal/aggregator"
	"esp-epd-server/internal/layout"
	"esp-epd-server/internal/store"
)

// StateBuilder 组装设备专属 state（T08 核心）。
// 依赖 store + 聚合层（天气/单词/复习/日历）。
type StateBuilder struct {
	Store    *store.Store
	Weather  *aggregator.WeatherClient
	Word     *aggregator.WordProvider
	Review   *aggregator.ReviewScheduler
	Calendar *aggregator.LunarCalendar
	Quotes   *aggregator.QuoteClient

	now func() time.Time // 可注入时钟
}

// newWeatherClient 从 settings 构造天气客户端（供 StateBuilder 与城市搜索复用）。
func newWeatherClient(s *store.Store) *aggregator.WeatherClient {
	apiKey, _ := s.GetSetting("qweather_key")
	host, _ := s.GetSetting("qweather_host")
	city, _ := s.GetSetting("qweather_city")
	if city == "" {
		city = "101010100" // 默认北京
	}
	wc := aggregator.NewWeatherClient(apiKey, host, city)
	wc.SetCache(s.GetSetting, s.PutSetting)
	return wc
}

// NewStateBuilder 构造 state 组装器。
func NewStateBuilder(s *store.Store) *StateBuilder {
	return &StateBuilder{
		Store:    s,
		Weather:  newWeatherClient(s),
		Word:     aggregator.NewWordProvider(s),
		Review:   aggregator.NewReviewScheduler(s),
		Calendar: aggregator.NewLunarCalendar(),
		now:      time.Now,
	}
}

// SetNow 注入时钟（单测）。
func (b *StateBuilder) SetNow(fn func() time.Time) {
	b.now = fn
	b.Review.SetNow(fn)
}

// State 完整 state 结构（对应契约顶层字段）。
// 注意：device_status 已从契约移除（2026-12-02 确认），电量/信号等设备本地
// 状态由固件自行检测并渲染，服务端不再下发。
type State struct {
	Version     int64           `json:"version"`
	Screen      layout.Screen   `json:"screen"`
	Time        TimeInfo        `json:"time"`
	TimeBar     TimeBar         `json:"time_bar"`
	RefreshPlan RefreshPlan     `json:"refresh_plan"`
	Modules     []layout.Module `json:"modules"`
}

// TimeInfo 对应契约 time 字段。
type TimeInfo struct {
	ServerUTC   string `json:"server_utc"`
	TzOffsetMin int    `json:"tz_offset_min"`
	TzName      string `json:"tz_name"`
}

// TimeBar 对应契约 time_bar。
type TimeBar struct {
	Visible        bool `json:"visible"`
	ShowWeather    bool `json:"show_weather"`
	ShowLunar      bool `json:"show_lunar"`
	HolidayEnabled bool `json:"holiday_enabled"`
}

// RefreshPlan 对应契约 refresh_plan。
type RefreshPlan struct {
	FullRefreshMinutes   int   `json:"full_refresh_minutes"`
	PartialBeforeFull    int   `json:"partial_before_full"`
	WordSwitchHours      []int `json:"word_switch_hours"`
	HeartbeatIntervalSec int   `json:"heartbeat_interval_sec"`
	DeepSleepEnabled     bool  `json:"deep_sleep_enabled"`
}

// PreviewOptions 预览用的覆盖项（后台「保存前预览」）。零值 = 与设备实际 state 完全一致。
type PreviewOptions struct {
	// Orientation 非空时覆盖设备朝向。
	Orientation string
	// Modules 非空时用该草稿布局替换已保存布局（仍会 8 字节对齐并填充动态 data）。
	Modules []layout.Module
	// DryRun 为 true 时不产生副作用（不把今日新词记为已学）。后台预览使用。
	DryRun bool
}

// BuildState 组装设备完整 state。
func (b *StateBuilder) BuildState(deviceID string) (*State, error) {
	return b.BuildStatePreview(deviceID, PreviewOptions{})
}

// BuildStatePreview 组装 state，可用草稿布局/朝向覆盖。deviceID 为空时不查设备
// （用于未选设备的全局预览，version 为 0，朝向取 opts.Orientation，缺省横屏）。
func (b *StateBuilder) BuildStatePreview(deviceID string, opts PreviewOptions) (*State, error) {
	// 在读出版本号之前确保今日一句。句子换了才抬版本，这样后面读到的 version 已经包含这次变更。
	b.ensureDailyQuote()

	var dev *store.Device
	if deviceID != "" {
		d, err := b.Store.GetDevice(deviceID)
		if err != nil {
			return nil, err
		}
		dev = d
	} else {
		dev = &store.Device{}
	}

	now := b.now()
	orientation := layout.Orientation(dev.Orientation)
	if opts.Orientation != "" {
		orientation = layout.Orientation(opts.Orientation)
	}
	if orientation == "" {
		orientation = layout.OrientationLandscape
	}

	// 屏幕信息
	var screen layout.Screen
	if orientation == layout.OrientationPortrait {
		screen = layout.PortraitScreen()
	} else {
		screen = layout.LandscapeScreen()
	}

	// 时区（settings）
	tzName, _ := b.Store.GetSetting("tz_name")
	tzOffsetMin := b.tzOffsetMin()
	if tzName == "" {
		tzName = "Asia/Shanghai"
	}

	// 设备本地时间 = server_utc + tz_offset。切词时段、农历日期必须按设备时区
	// 判定，而非服务器本地时区（Docker 默认 UTC 会导致切词错位）。
	localNow := b.deviceLocalNow()

	// 模块骨架（含静态 data：memo text、image items）
	// 非预览（设备实际拉取 state）时，把今日新词记为已学，进入复习计划
	modules := b.buildModules(deviceID, orientation, localNow, opts.Modules, !opts.DryRun)

	return &State{
		Version: dev.Version,
		Screen:  screen,
		Time: TimeInfo{
			ServerUTC:   now.UTC().Format(time.RFC3339),
			TzOffsetMin: tzOffsetMin,
			TzName:      tzName,
		},
		TimeBar: TimeBar{
			Visible:        true,
			ShowWeather:    true,
			ShowLunar:      settingBool(b.Store, "show_lunar", true),
			HolidayEnabled: settingBool(b.Store, "holiday", true),
		},
		RefreshPlan: RefreshPlan{
			FullRefreshMinutes:   1440,
			PartialBeforeFull:    10,
			WordSwitchHours:      []int{0, 14},
			HeartbeatIntervalSec: 300,
			DeepSleepEnabled:     true,
		},
		Modules: modules,
	}, nil
}

// buildModules 组装模块骨架并填充动态 data（time 天气/农历、word 今日词/复习词、memo 文本）。
// localNow 为设备本地时间（server_utc + tz_offset）。
func (b *StateBuilder) buildModules(deviceID string, orientation layout.Orientation, localNow time.Time, override []layout.Module, learn bool) []layout.Module {
	// 预览草稿优先；否则从 layouts 表读布局 payload，无则用默认模板
	var modules []layout.Module
	if len(override) > 0 {
		modules = layout.AlignModules(override)
	} else {
		modules = b.loadLayoutModules(deviceID, orientation)
	}
	normalizeModuleIDs(modules)

	// 为每个模块填充动态 data
	for i := range modules {
		m := &modules[i]
		switch m.Type {
		case "time":
			b.fillTimeData(m, localNow)
		case "word":
			b.fillWordData(m, localNow, learn)
		case "memo":
			// 底栏左侧一句话。有可展示的每日一句时只放这一句；否则退回备忘列表。
			m.Visible = true
			m.Data = map[string]interface{}{"text": b.footerText(deviceID)}
		case "image":
			// 拼合图片并填充下载信息（T07 渲染接线）
			if len(m.Items) > 0 && m.Preset != "" {
				if composedID, err := b.composeImage(m); err == nil {
					m.Data = map[string]interface{}{
						"image_id":  composedID,
						"image_url": "/api/v1/device/image/" + composedID,
					}
				} else {
					// 拼合失败（原始图缺失/解码失败）：隐藏图片模块，避免残影
					m.Visible = false
				}
			} else {
				m.Visible = false
			}
		}
	}
	return modules
}

// ensureDailyQuote 当天还没有句子时向一言拉一次。
// 屏幕上的句子因此换成另一句时，给所有设备抬版本。上游失败只记日志。
func (b *StateBuilder) ensureDailyQuote() {
	if b == nil || b.Quotes == nil || b.Store == nil {
		return
	}
	changed, err := b.Quotes.EnsureToday(b.Store, b.Store.LocalDate(b.now()))
	if err != nil {
		slog.Warn("quote_fetch_failed", "error", err.Error())
	}
	if !changed {
		return
	}
	devices, err := b.Store.ListDevices()
	if err != nil {
		slog.Warn("quote_bump_failed", "error", err.Error())
		return
	}
	for _, d := range devices {
		if _, err := b.Store.BumpVersion(d.ID); err != nil {
			slog.Warn("quote_bump_failed", "device_id", d.ID, "error", err.Error())
		}
	}
}

// footerText 底栏左侧文本。有可展示的每日一句时只用这一句，否则按备忘序号拼接。
func (b *StateBuilder) footerText(deviceID string) string {
	if q, err := b.Store.DisplayQuote(); err == nil {
		if t := strings.TrimSpace(q.Text); t != "" {
			return t
		}
	}
	memos, err := b.Store.ListMemos(deviceID)
	if err != nil {
		return ""
	}
	lines := make([]string, 0, len(memos))
	for _, memo := range memos {
		if t := strings.TrimSpace(memo.Text); t != "" {
			lines = append(lines, t)
		}
	}
	if len(lines) == 1 {
		return lines[0]
	}
	if len(lines) > 1 {
		for idx, line := range lines {
			lines[idx] = fmt.Sprintf("%d. %s", idx+1, line)
		}
		return strings.Join(lines, "\n")
	}
	return ""
}

// normalizeModuleIDs 保证每种类型（time/word/memo/image）的第一个模块 id 等于类型名。
// 固件按固定 id（"time"/"word"/"memo"/"image"）定位模块，而后台画布「+ 图片」等按钮
// 会生成 "image-<时间戳>" 这类 id，固件找不到就不会渲染。这里在下发前统一规整；
// 若该类型名已被其他模块占用则保持原样。原地修改 modules。
func normalizeModuleIDs(modules []layout.Module) {
	used := make(map[string]bool, len(modules))
	for _, m := range modules {
		used[m.ID] = true
	}
	seen := make(map[string]bool, 4)
	for i := range modules {
		m := &modules[i]
		switch m.Type {
		case "time", "word", "memo", "image":
		default:
			continue
		}
		if seen[m.Type] {
			continue
		}
		seen[m.Type] = true
		if m.ID != m.Type && !used[m.Type] {
			delete(used, m.ID)
			m.ID = m.Type
			used[m.Type] = true
		}
	}
}

// loadLayoutModules 从 layouts 表读模块骨架；无则用默认模板。
// 读出的自定义布局做 8 字节对齐（partial 模块 x/w），对齐后再下发。
func (b *StateBuilder) loadLayoutModules(deviceID string, orientation layout.Orientation) []layout.Module {
	// 尝试按 device_id + orientation 读
	payload, err := b.Store.GetLayoutPayload(deviceID, string(orientation))
	screen := layout.LandscapeScreen()
	if orientation == layout.OrientationPortrait {
		screen = layout.PortraitScreen()
	}
	if err == nil && payload != "" {
		var mods []layout.Module
		if json.Unmarshal([]byte(payload), &mods) == nil && len(mods) > 0 {
			if next, ok := layout.MigrateLegacyDaily(mods, screen); ok {
				return next
			}
			return layout.AlignModules(mods)
		}
	}
	return layout.DailyModules(screen)
}

// fillTimeData 填充 time 模块 data（日期/农历/节假日/天气）。
// now 为设备本地时间（server_utc + tz_offset），保证农历/日期按设备时区。
func (b *StateBuilder) fillTimeData(m *layout.Module, now time.Time) {
	cal := b.Calendar.Resolve(now)
	weather := b.Weather.Get(now)
	month := b.Calendar.Month(now)

	place, _ := b.Store.GetSetting("qweather_city_name")
	place = strings.TrimSpace(place)
	summary := map[string]string{
		"temp": weather.Temp,
		"text": weather.Text,
		"code": weather.Code,
	}
	if place != "" {
		summary["place"] = place
	}
	data := map[string]interface{}{
		"date":            cal.Date,
		"weekday":         cal.Weekday,
		"lunar":           cal.Lunar,
		"holiday":         cal.Holiday,
		"month_cells":     month.Cells,
		"first_weekday":   month.FirstWeekday,
		"weather_summary": summary,
	}
	if month.HasCountdown {
		data["countdown"] = map[string]interface{}{
			"name": month.CountdownName,
			"days": month.CountdownDays,
		}
	}
	m.Data = data
}

// fillWordData 填充 word 模块 data（今日词 + 复习词）。
// now 为设备本地时间（server_utc + tz_offset），时段判定按设备时区。
// learn 为 true 时，把下发的今日新词记为已学（进入艾宾浩斯复习计划，次日起可能被抽为复习词）。
func (b *StateBuilder) fillWordData(m *layout.Module, now time.Time, learn bool) {
	date := now.Format("2006-01-02")
	period := aggregator.PeriodOf(now.Hour())
	done := map[int64]bool{}
	if ids, err := b.Store.WordDoneIDs(date); err == nil {
		done = ids
	}

	capacity := wordCapacity(m.H)
	limit := capacity + 1
	if limit > maxWordItems {
		limit = maxWordItems
	}

	items := make([]aggregator.WordItem, 0, limit)
	seen := make(map[int64]bool, limit)

	// 新词：当前时段的词在前；下午时段再带上当天上午的词（kind 都是 new）。
	periods := []aggregator.Period{period}
	if period == aggregator.PeriodPM {
		periods = append(periods, aggregator.PeriodAM)
	}
	var today *aggregator.WordEntry
	for i, p := range periods {
		entry, err := b.Word.DailyWord(date, p)
		if err != nil {
			continue
		}
		id, err := b.Store.GetDailyWord(date, string(p))
		if err != nil || seen[id] || done[id] {
			continue
		}
		seen[id] = true
		if i == 0 {
			today = entry
		}
		// 新词下发即视为已学：写入 review_progress（幂等，已存在则不改）
		if learn {
			_ = b.Review.EnsureLearned(id) // 记录失败不影响屏端展示
		}
		items = append(items, aggregator.WordItem{WordEntry: *entry, Kind: aggregator.WordKindNew})
	}

	// 复习词：补满列表。下发即推进，仅推进排在前 capacity 位的词（后面的词设备可能放不下）。
	var firstReview *aggregator.WordEntry
	if due, err := b.Review.DueList(maxWordItems + len(periods)); err == nil {
		for _, prog := range due {
			if len(items) >= limit {
				break
			}
			if seen[prog.WordID] || done[prog.WordID] {
				continue
			}
			entry, err := b.Word.WordByID(prog.WordID)
			if err != nil {
				continue
			}
			seen[prog.WordID] = true
			if learn && len(items) < capacity {
				_ = b.Review.ReviewOnDelivery(prog.WordID)
			}
			if firstReview == nil {
				firstReview = entry
			}
			items = append(items, aggregator.WordItem{WordEntry: *entry, Kind: aggregator.WordKindReview})
		}
	}

	// 新词和到期复习填不满屏幕时，用还没学过的词补位。不记入复习计划。
	items = b.appendExtraWords(items, seen, done, date, capacity)

	// today / review 为旧版固件保留的兼容字段；新固件读 words。
	data := map[string]interface{}{
		"period": string(period),
		"words":  items,
		"today":  nil,
		"review": nil,
	}
	if today != nil {
		data["today"] = today
	}
	if firstReview != nil {
		data["review"] = firstReview
	}
	m.Data = data
}

// appendExtraWords 用未学词把列表补到 capacity。同一天种子固定，换一天换词。
// 已在列表里的词（包括今天的新词，预览时它们还没写入复习进度）和当天已标记学完的词会被跳过。
// 不调用 EnsureLearned / ReviewOnDelivery。
func (b *StateBuilder) appendExtraWords(items []aggregator.WordItem, seen, done map[int64]bool, date string, capacity int) []aggregator.WordItem {
	if len(items) >= capacity {
		return items
	}
	total, err := b.Store.CountUnseenWords()
	if err != nil || total <= 0 {
		return items
	}
	for slot := 0; len(items) < capacity && slot < int(total); slot++ {
		h := fnv.New64a()
		_, _ = h.Write([]byte(fmt.Sprintf("%s|extra|%d", date, slot)))
		start := int64(h.Sum64() % uint64(total))
		id, ok := pickUnseen(b.Store, seen, start, total)
		if !ok {
			break
		}
		if done[id] {
			seen[id] = true
			continue
		}
		entry, err := b.Word.WordByID(id)
		if err != nil {
			seen[id] = true
			continue
		}
		seen[id] = true
		items = append(items, aggregator.WordItem{WordEntry: *entry, Kind: aggregator.WordKindExtra})
	}
	return items
}

// pickUnseen 从 start 起按 id 序环形查找第一个还没出现在列表里的未学词。
func pickUnseen(s *store.Store, seen map[int64]bool, start, total int64) (int64, bool) {
	for step := int64(0); step < total; step++ {
		id, err := s.UnseenWordIDAt((start + step) % total)
		if err != nil {
			return 0, false
		}
		if seen[id] {
			continue
		}
		return id, true
	}
	return 0, false
}

const (
	// wordItemHeightEstimate 单条词条的粗估高度（含条间距），用于估算模块能放几条。
	wordItemHeightEstimate = 110
	// maxWordCapacity 单个模块最多推进/计入的词条数。
	maxWordCapacity = 4
	// maxWordItems 单个单词模块一次最多下发的词条数（固件 kMaxWordItems 与之对应）。
	maxWordItems = 5
)

// deviceLocalNow 返回设备本地时间（server UTC + tz_offset_min）。
func (b *StateBuilder) deviceLocalNow() time.Time {
	return b.now().UTC().Add(time.Duration(b.tzOffsetMin()) * time.Minute)
}

func (b *StateBuilder) tzOffsetMin() int {
	tzOffsetMin := 480 // 默认东八区
	if v, err := b.Store.GetSetting("tz_offset_min"); err == nil {
		fmt.Sscanf(v, "%d", &tzOffsetMin)
	}
	return tzOffsetMin
}

// wordCapacity 按模块高度粗估能放下几条词条（1~maxWordCapacity）。
// 精确裁剪由固件按实际折行高度完成，这里只决定下发条数与复习推进范围。
func wordCapacity(h int) int {
	k := h / wordItemHeightEstimate
	if k < 1 {
		k = 1
	}
	if k > maxWordCapacity {
		k = maxWordCapacity
	}
	return k
}

// BuildVersion 返回设备当前 version（轻量）。
func (b *StateBuilder) BuildVersion(deviceID string) (int64, error) {
	dev, err := b.Store.GetDevice(deviceID)
	if err != nil {
		return 0, err
	}
	return dev.Version, nil
}

// settingBool 读 settings 布尔值（value 为 "true"/"false"），缺省返回 def。
func settingBool(s *store.Store, key string, def bool) bool {
	if v, err := s.GetSetting(key); err == nil {
		if v == "true" {
			return true
		}
		if v == "false" {
			return false
		}
	}
	return def
}
