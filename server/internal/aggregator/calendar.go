package aggregator

import (
	"container/list"
	"strings"
	"time"

	"github.com/6tail/lunar-go/calendar"
)

// maxHolidayRunes 节假日名最长字符数（超长截断，SDS §9.2）。
const maxHolidayRunes = 8

// CalendarResult 时间栏日历信息（公历 + 农历 + 节假日）。
type CalendarResult struct {
	Date    string // YYYY-MM-DD
	Weekday string // 周一~周日
	Lunar   string // 农历（如「农历十月廿三」，可空）
	Holiday string // 节假日名（如「春节」「国庆节」，可空）
}

// MonthCell 月历格子。Label 是格子里的一行小字。
type MonthCell struct {
	Day     int    `json:"day"`
	Label   string `json:"label"`
	Weekend bool   `json:"weekend"`
	Today   bool   `json:"today"`
	ChuYi   bool   `json:"chu_yi"`
	Term    bool   `json:"term"`
}

// MonthView 当月格子和距下一节气的天数。
type MonthView struct {
	Cells         []MonthCell
	FirstWeekday  int // 0=周日
	CountdownName string
	CountdownDays int
	HasCountdown  bool
}

// WeekdayNames 星期名。
var WeekdayNames = [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

// LunarCalendar 基于 lunar-go 的本地农历/节假日算法，无需联网。
type LunarCalendar struct{}

// NewLunarCalendar 构造农历历法器。
func NewLunarCalendar() *LunarCalendar { return &LunarCalendar{} }

// Resolve 根据公历日期（含时区）返回日历信息。
// 含农历闰月兜底、节假日名超长截断。
func (c *LunarCalendar) Resolve(t time.Time) CalendarResult {
	date := t.Format("2006-01-02")
	weekday := WeekdayNames[int(t.Weekday())]

	solar := calendar.NewSolarFromYmd(t.Year(), int(t.Month()), t.Day())
	lunar := solar.GetLunar()

	res := CalendarResult{
		Date:    date,
		Weekday: weekday,
	}

	// 农历月日（GetMonthInChinese 在闰月时已自带「闰」前缀）
	monthName := lunar.GetMonthInChinese() // 如「十」「闰六」
	dayName := lunar.GetDayInChinese()     // 如「廿三」
	res.Lunar = "农历" + monthName + "月" + dayName

	// 节假日：优先 lunar-go 内置节日/节气，其次法定节假日
	res.Holiday = c.resolveHoliday(solar, lunar)
	return res
}

// Month 返回公历当月的格子，以及从 t 到下一节气的天数。
// 不修改 Resolve 的单日字段。
func (c *LunarCalendar) Month(t time.Time) MonthView {
	loc := t.Location()
	year, month, _ := t.Date()
	first := time.Date(year, month, 1, 0, 0, 0, 0, loc)
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, loc).Day()
	view := MonthView{FirstWeekday: int(first.Weekday())}
	view.Cells = make([]MonthCell, 0, lastDay)
	for d := 1; d <= lastDay; d++ {
		solar := calendar.NewSolarFromYmd(year, int(month), d)
		lunar := solar.GetLunar()
		holiday := c.resolveHoliday(solar, lunar)
		chu := lunar.GetDay() == 1
		label := lunar.GetDayInChinese()
		if chu {
			label = lunar.GetMonthInChinese() + "月"
		}
		if holiday != "" {
			label = holiday
		}
		wd := time.Date(year, month, d, 0, 0, 0, 0, loc).Weekday()
		view.Cells = append(view.Cells, MonthCell{
			Day:     d,
			Label:   label,
			Weekend: wd == time.Sunday || wd == time.Saturday,
			Today:   d == t.Day() && t.Month() == month && t.Year() == year,
			ChuYi:   chu,
			Term:    holiday != "",
		})
	}
	if lunar := calendar.NewSolarFromYmd(year, int(month), t.Day()).GetLunar(); lunar != nil {
		if jq := lunar.GetNextJieQiByWholeDay(true); jq != nil && jq.GetSolar() != nil {
			s := jq.GetSolar()
			target := time.Date(s.GetYear(), time.Month(s.GetMonth()), s.GetDay(), 0, 0, 0, 0, loc)
			today := time.Date(year, month, t.Day(), 0, 0, 0, 0, loc)
			days := int(target.Sub(today).Hours() / 24)
			if days < 0 {
				days = 0
			}
			view.CountdownName = jq.GetName()
			view.CountdownDays = days
			view.HasCountdown = jq.GetName() != ""
		}
	}
	return view
}

// firstListString 取 *list.List 首个字符串元素。
func firstListString(l *list.List) string {
	if l == nil || l.Front() == nil {
		return ""
	}
	if s, ok := l.Front().Value.(string); ok {
		return s
	}
	return ""
}

// resolveHoliday 返回节假日名（优先农历传统节日，其次节气，最后公历节日）。
func (c *LunarCalendar) resolveHoliday(solar *calendar.Solar, lunar *calendar.Lunar) string {
	// 1) 农历传统节日
	if f := firstListString(lunar.GetFestivals()); f != "" {
		return truncateHoliday(f)
	}
	// 2) 节气
	if jq := lunar.GetJieQi(); jq != "" {
		return truncateHoliday(jq)
	}
	// 3) 公历节日
	if f := firstListString(solar.GetFestivals()); f != "" {
		return truncateHoliday(f)
	}
	return ""
}

// truncateHoliday 节假日名超长截断（SDS §9.2：服务端截断，屏端不换行溢出）。
func truncateHoliday(s string) string {
	runes := []rune(s)
	if len(runes) <= maxHolidayRunes {
		return s
	}
	return string(runes[:maxHolidayRunes]) + "…"
}

// truncateMeaning 中文释义超长截断到 n 字符 + 省略号（SDS §9.2）。
func truncateMeaning(s string, n int) string {
	if n <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

// normalizeSpace 清理字符串首尾空白。
func normalizeSpace(s string) string {
	return strings.TrimSpace(s)
}
