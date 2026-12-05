package api

import (
	"errors"

	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/aggregator"
	"esp-epd-server/internal/store"
)

// errNoTodayWords 当前没有可标记的今日词。
var errNoTodayWords = errors.New("今天没有可标记的单词")

// TodayWord 后台看到的一条今日词。
type TodayWord struct {
	ID       int64             `json:"id"`
	Word     string            `json:"word"`
	Phonetic string            `json:"phonetic"`
	Pos      string            `json:"pos"`
	Meaning  string            `json:"meaning"`
	Example  aggregator.WordEx `json:"example"`
	Kind     string            `json:"kind"`
}

// TodayWords 设备今天会显示的词。只读，不写学习记录。
type TodayWords struct {
	Date     string      `json:"date"`
	Period   string      `json:"period"`
	DeviceID string      `json:"device_id"`
	Words    []TodayWord `json:"words"`
}

// MarkTodayResult 标记已学之后的结果。Today 是换掉这批之后的新列表。
type MarkTodayResult struct {
	Marked  int         `json:"marked"`
	Devices int         `json:"devices"`
	Today   *TodayWords `json:"today"`
}

// deviceForWords 决定按哪台设备的单词区域取词。
// 指定了 device_id 就用那台；没指定就用 id 最小的一台；一台都没有则按全局默认布局。
func (b *StateBuilder) deviceForWords(deviceID string) (string, error) {
	if deviceID != "" {
		if _, err := b.Store.GetDevice(deviceID); err != nil {
			return "", err
		}
		return deviceID, nil
	}
	return b.Store.FirstDeviceID()
}

// TodayWords 返回设备今天会显示的词。DryRun，不写复习进度。
func (b *StateBuilder) TodayWords(deviceID string) (*TodayWords, error) {
	id, err := b.deviceForWords(deviceID)
	if err != nil {
		return nil, err
	}
	st, err := b.BuildStatePreview(id, PreviewOptions{DryRun: true})
	if err != nil {
		return nil, err
	}
	local := b.deviceLocalNow()
	out := &TodayWords{
		Date:     local.Format("2006-01-02"),
		Period:   string(aggregator.PeriodOf(local.Hour())),
		DeviceID: id,
		Words:    []TodayWord{},
	}
	for _, m := range st.Modules {
		if m.Type != "word" || !m.Visible {
			continue
		}
		data, ok := m.Data.(map[string]interface{})
		if !ok {
			break
		}
		items, ok := data["words"].([]aggregator.WordItem)
		if !ok {
			break
		}
		for _, it := range items {
			w, err := b.Store.GetWord(it.Word)
			if err != nil {
				continue
			}
			out.Words = append(out.Words, TodayWord{
				ID:       w.ID,
				Word:     it.Word,
				Phonetic: it.Phonetic,
				Pos:      it.Pos,
				Meaning:  it.Meaning,
				Example:  it.Example,
				Kind:     it.Kind,
			})
		}
		break
	}
	return out, nil
}

// MarkTodayLearned 把当前这批今日词记为已学，今天不再展示，并让所有设备 version+1。
// 新词和补位词进入复习计划；已经在复习中的词按遗忘曲线推进一次（同一天不重复推进）。
func (b *StateBuilder) MarkTodayLearned(deviceID string) (*MarkTodayResult, error) {
	cur, err := b.TodayWords(deviceID)
	if err != nil {
		return nil, err
	}
	if len(cur.Words) == 0 {
		return nil, errNoTodayWords
	}
	for _, w := range cur.Words {
		var learnErr error
		if w.Kind == aggregator.WordKindReview {
			learnErr = b.Review.ReviewOnDelivery(w.ID)
		} else {
			learnErr = b.Review.EnsureLearned(w.ID)
		}
		if learnErr != nil {
			return nil, learnErr
		}
		if err := b.Store.MarkWordDone(cur.Date, w.ID); err != nil {
			return nil, err
		}
	}
	devices, err := b.Store.ListDevices()
	if err != nil {
		return nil, err
	}
	for _, d := range devices {
		if _, err := b.Store.BumpVersion(d.ID); err != nil {
			return nil, err
		}
	}
	next, err := b.TodayWords(cur.DeviceID)
	if err != nil {
		return nil, err
	}
	return &MarkTodayResult{Marked: len(cur.Words), Devices: len(devices), Today: next}, nil
}

// wordsTodayHandler 实现 GET /api/v1/admin/words/today。
func (s *Server) wordsTodayHandler(c *gin.Context) {
	today, err := s.stateBuilder().TodayWords(c.Query("device_id"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			Err(c, CodeNotFound, "device not found")
			return
		}
		Err(c, CodeInternal, "读取今日单词失败")
		return
	}
	OK(c, today)
}

// wordsTodayLearnedHandler 实现 POST /api/v1/admin/words/today/learned。
func (s *Server) wordsTodayLearnedHandler(c *gin.Context) {
	var req struct {
		DeviceID string `json:"device_id"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			Err(c, CodeBadRequest, "invalid body")
			return
		}
	}
	res, err := s.stateBuilder().MarkTodayLearned(req.DeviceID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			Err(c, CodeNotFound, "device not found")
			return
		}
		if errors.Is(err, errNoTodayWords) {
			Err(c, CodeBadRequest, err.Error())
			return
		}
		Err(c, CodeInternal, "标记已学失败")
		return
	}
	OK(c, res)
}
