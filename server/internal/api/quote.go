package api

import (
	"github.com/gin-gonic/gin"

	"esp-epd-server/internal/aggregator"
	"esp-epd-server/internal/store"
)

type quoteView struct {
	store.Quote
	URL string `json:"url"`
}

// quoteListHandler 实现 GET /api/v1/admin/quote。
// 先确保今日一句，再返回历史、选择指针和当前屏幕上的句子。
func (s *Server) quoteListHandler(c *gin.Context) {
	s.stateBuilder().ensureDailyQuote()
	list, err := s.Store.ListQuotes()
	if err != nil {
		Err(c, CodeInternal, "list quote failed")
		return
	}
	views := make([]quoteView, 0, len(list))
	for _, q := range list {
		views = append(views, quoteView{Quote: *q, URL: aggregator.HitokotoSentenceURL(q.ID)})
	}
	pin, err := s.settingOrEmpty(store.SettingQuotePinID)
	if err != nil {
		Err(c, CodeInternal, "read quote pin failed")
		return
	}
	show, err := s.settingOrEmpty(store.SettingQuoteShowID)
	if err != nil {
		Err(c, CodeInternal, "read quote show failed")
		return
	}
	displayID, err := s.Store.DisplayQuoteID()
	if err != nil {
		Err(c, CodeInternal, "resolve quote failed")
		return
	}
	OK(c, gin.H{
		"quotes":        views,
		"pin_id":        pin,
		"show_id":       show,
		"display_id":    displayID,
		"hitokoto_home": aggregator.HitokotoHome,
		"hitokoto_docs": aggregator.HitokotoDocs,
	})
}

// quoteHiddenHandler 实现 POST /api/v1/admin/quote/:id/hidden。
func (s *Server) quoteHiddenHandler(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Hidden bool `json:"hidden"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Err(c, CodeBadRequest, "invalid body")
		return
	}
	if _, err := s.Store.GetQuote(id); err != nil {
		if err == store.ErrNotFound {
			Err(c, CodeNotFound, "quote not found")
			return
		}
		Err(c, CodeInternal, "internal error")
		return
	}
	before, err := s.Store.DisplayQuoteID()
	if err != nil {
		Err(c, CodeInternal, "resolve quote failed")
		return
	}
	if err := s.Store.SetQuoteHidden(id, req.Hidden); err != nil {
		Err(c, CodeInternal, "update quote failed")
		return
	}
	if req.Hidden {
		if err := s.Store.ClearSettingIf(store.SettingQuotePinID, id); err != nil {
			Err(c, CodeInternal, "clear pin failed")
			return
		}
		if err := s.Store.ClearSettingIf(store.SettingQuoteShowID, id); err != nil {
			Err(c, CodeInternal, "clear show failed")
			return
		}
	}
	s.bumpQuoteIfChanged(before)
	OK(c, gin.H{"id": id, "hidden": req.Hidden})
}

// quoteShowHandler 实现 POST /api/v1/admin/quote/:id/show。
// 已有未隐藏的默认句时不改屏幕。
func (s *Server) quoteShowHandler(c *gin.Context) {
	id := c.Param("id")
	q, err := s.Store.GetQuote(id)
	if err != nil {
		if err == store.ErrNotFound {
			Err(c, CodeNotFound, "quote not found")
			return
		}
		Err(c, CodeInternal, "internal error")
		return
	}
	if q.Hidden {
		Err(c, CodeBadRequest, "quote hidden")
		return
	}
	active, err := s.Store.QuotePinActive()
	if err != nil {
		Err(c, CodeInternal, "read quote pin failed")
		return
	}
	if active {
		OK(c, gin.H{"applied": false})
		return
	}
	before, err := s.Store.DisplayQuoteID()
	if err != nil {
		Err(c, CodeInternal, "resolve quote failed")
		return
	}
	if err := s.Store.PutSetting(store.SettingQuoteShowID, id); err != nil {
		Err(c, CodeInternal, "save quote show failed")
		return
	}
	s.bumpQuoteIfChanged(before)
	OK(c, gin.H{"applied": true})
}

// quotePinHandler 实现 POST /api/v1/admin/quote/:id/pin。
func (s *Server) quotePinHandler(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Pinned bool `json:"pinned"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		Err(c, CodeBadRequest, "invalid body")
		return
	}
	q, err := s.Store.GetQuote(id)
	if err != nil {
		if err == store.ErrNotFound {
			Err(c, CodeNotFound, "quote not found")
			return
		}
		Err(c, CodeInternal, "internal error")
		return
	}
	if req.Pinned && q.Hidden {
		Err(c, CodeBadRequest, "quote hidden")
		return
	}
	before, err := s.Store.DisplayQuoteID()
	if err != nil {
		Err(c, CodeInternal, "resolve quote failed")
		return
	}
	if req.Pinned {
		err = s.Store.PutSetting(store.SettingQuotePinID, id)
	} else {
		err = s.Store.ClearSettingIf(store.SettingQuotePinID, id)
	}
	if err != nil {
		Err(c, CodeInternal, "save quote pin failed")
		return
	}
	s.bumpQuoteIfChanged(before)
	OK(c, gin.H{"pinned": req.Pinned})
}

func (s *Server) bumpQuoteIfChanged(before string) {
	after, err := s.Store.DisplayQuoteID()
	if err != nil || before == after {
		return
	}
	s.bumpForLayout("")
}

func (s *Server) settingOrEmpty(key string) (string, error) {
	v, err := s.Store.GetSetting(key)
	if err == store.ErrNotFound {
		return "", nil
	}
	return v, err
}
