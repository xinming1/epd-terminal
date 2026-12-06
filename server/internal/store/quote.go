package store

import (
	"database/sql"
	"fmt"
	"time"
)

// 每日一句的选择指针。不进管理后台的通用设置表单，避免被「保存设置」清掉。
const (
	SettingQuotePinID  = "quote_pin_id"
	SettingQuoteShowID = "quote_show_id"
)

// Quote 对应 quotes 表。ID 是一言的 uuid。
type Quote struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	Source    string `json:"source"`
	Author    string `json:"author"`
	FetchedOn string `json:"fetched_on"`
	Hidden    bool   `json:"hidden"`
	CreatedAt string `json:"created_at"`
}

// LocalDate 按 settings.tz_offset_min 把 now 折成本地日期（YYYY-MM-DD）。缺省东八区。
func (s *Store) LocalDate(now time.Time) string {
	offset := 480
	if v, err := s.GetSetting("tz_offset_min"); err == nil {
		fmt.Sscanf(v, "%d", &offset)
	}
	return now.UTC().Add(time.Duration(offset) * time.Minute).Format("2006-01-02")
}

// HasQuoteOn 当天是否已经有句子（含被隐藏的）。有则不再请求上游。
func (s *Store) HasQuoteOn(date string) (bool, error) {
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM quotes WHERE fetched_on = ? LIMIT 1`, date).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// UpsertQuoteFetch 写入今日句子。同一 id 再次出现时只更新 fetched_on，不改隐藏状态。
func (s *Store) UpsertQuoteFetch(q *Quote) error {
	if q.CreatedAt == "" {
		q.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	}
	_, err := s.db.Exec(`INSERT INTO quotes (id, text, source, author, fetched_on, hidden, created_at)
		VALUES (?, ?, ?, ?, ?, 0, ?)
		ON CONFLICT(id) DO UPDATE SET fetched_on = excluded.fetched_on`,
		q.ID, q.Text, q.Source, q.Author, q.FetchedOn, q.CreatedAt)
	return err
}

// GetQuote 按 id 查询；不存在返回 ErrNotFound。
func (s *Store) GetQuote(id string) (*Quote, error) {
	row := s.db.QueryRow(`SELECT id, text, source, author, fetched_on, hidden, created_at FROM quotes WHERE id = ?`, id)
	return scanQuote(row)
}

// ListQuotes 按拉取日期新到旧列出全部句子。
func (s *Store) ListQuotes() ([]*Quote, error) {
	rows, err := s.db.Query(`SELECT id, text, source, author, fetched_on, hidden, created_at
		FROM quotes ORDER BY fetched_on DESC, created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*Quote, 0)
	for rows.Next() {
		q, err := scanQuote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// SetQuoteHidden 标记展示或隐藏。句子不存在返回 ErrNotFound。
func (s *Store) SetQuoteHidden(id string, hidden bool) error {
	h := 0
	if hidden {
		h = 1
	}
	res, err := s.db.Exec(`UPDATE quotes SET hidden = ? WHERE id = ?`, h, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ClearSettingIf 仅当 key 的当前值等于 value 时清空。
func (s *Store) ClearSettingIf(key, value string) error {
	cur, err := s.GetSetting(key)
	if err == ErrNotFound || cur != value {
		if err == ErrNotFound {
			return nil
		}
		return err
	}
	return s.PutSetting(key, "")
}

// QuotePinActive 默认句存在且未隐藏。
func (s *Store) QuotePinActive() (bool, error) {
	id, err := s.settingOrEmpty(SettingQuotePinID)
	if err != nil || id == "" {
		return false, err
	}
	q, err := s.GetQuote(id)
	if err == ErrNotFound {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !q.Hidden, nil
}

// DisplayQuote 解析当前应上屏的句子。
// 顺序：未隐藏的默认句，否则未隐藏的临时句，否则最近一条未隐藏的句子。
// 没有可展示句子时返回 ErrNotFound。
func (s *Store) DisplayQuote() (*Quote, error) {
	for _, key := range []string{SettingQuotePinID, SettingQuoteShowID} {
		id, err := s.settingOrEmpty(key)
		if err != nil {
			return nil, err
		}
		if id == "" {
			continue
		}
		q, err := s.GetQuote(id)
		if err == ErrNotFound {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !q.Hidden {
			return q, nil
		}
	}
	row := s.db.QueryRow(`SELECT id, text, source, author, fetched_on, hidden, created_at
		FROM quotes WHERE hidden = 0
		ORDER BY fetched_on DESC, created_at DESC LIMIT 1`)
	return scanQuote(row)
}

// DisplayQuoteID 返回当前上屏句子的 id。没有可展示句子时返回空字符串。
func (s *Store) DisplayQuoteID() (string, error) {
	q, err := s.DisplayQuote()
	if err == ErrNotFound {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return q.ID, nil
}

func (s *Store) settingOrEmpty(key string) (string, error) {
	v, err := s.GetSetting(key)
	if err == ErrNotFound {
		return "", nil
	}
	return v, err
}

type scanner interface {
	Scan(dest ...any) error
}

func scanQuote(sc scanner) (*Quote, error) {
	q := &Quote{}
	var hidden int
	err := sc.Scan(&q.ID, &q.Text, &q.Source, &q.Author, &q.FetchedOn, &hidden, &q.CreatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	q.Hidden = hidden != 0
	return q, nil
}
