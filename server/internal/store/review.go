package store

import (
	"database/sql"
	"time"
)

// ReviewProgress 对应 review_progress 表。
type ReviewProgress struct {
	WordID       int64
	FirstLearned string
	ReviewCount  int64
	NextReviewAt string
	LastReviewed string
}

// PutReviewProgress 写入/更新复习进度（UPSERT）。
func (s *Store) PutReviewProgress(r *ReviewProgress) error {
	_, err := s.db.Exec(`INSERT INTO review_progress (word_id, first_learned, review_count, next_review_at, last_reviewed)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(word_id) DO UPDATE SET
			first_learned = excluded.first_learned,
			review_count = excluded.review_count,
			next_review_at = excluded.next_review_at,
			last_reviewed = excluded.last_reviewed`,
		r.WordID, r.FirstLearned, r.ReviewCount, r.NextReviewAt, r.LastReviewed)
	return err
}

// GetReviewProgress 按 word_id 查询；不存在返回 ErrNotFound。
func (s *Store) GetReviewProgress(wordID int64) (*ReviewProgress, error) {
	row := s.db.QueryRow(`SELECT word_id, first_learned, review_count, next_review_at, last_reviewed
		FROM review_progress WHERE word_id = ?`, wordID)
	r := &ReviewProgress{}
	var firstLearned, nextReviewAt, lastReviewed sql.NullString
	err := row.Scan(&r.WordID, &firstLearned, &r.ReviewCount, &nextReviewAt, &lastReviewed)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	r.FirstLearned = firstLearned.String
	r.NextReviewAt = nextReviewAt.String
	r.LastReviewed = lastReviewed.String
	return r, nil
}

// GetDueReviews 抽选到期复习词：按 next_review_at 升序，返回截止日之前最早到期的词。
// dueDate 为「今日」的 YYYY-MM-DD 字符串。满足 DoD：WHERE next_review_at <= ? ORDER BY next_review_at。
func (s *Store) GetDueReviews(dueDate string, limit int) ([]*ReviewProgress, error) {
	rows, err := s.db.Query(`SELECT word_id, first_learned, review_count, next_review_at, last_reviewed
		FROM review_progress
		WHERE next_review_at <= ?
		ORDER BY next_review_at ASC
		LIMIT ?`, dueDate, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ReviewProgress
	for rows.Next() {
		r := &ReviewProgress{}
		var firstLearned, nextReviewAt, lastReviewed sql.NullString
		if err := rows.Scan(&r.WordID, &firstLearned, &r.ReviewCount, &nextReviewAt, &lastReviewed); err != nil {
			return nil, err
		}
		r.FirstLearned = firstLearned.String
		r.NextReviewAt = nextReviewAt.String
		r.LastReviewed = lastReviewed.String
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListReviewsForDay 返回「今日复习列表」：今天到期的词，加上今天已经复习过的词。
// 包含后者是为了让「下发即推进」之后，同一天再次拉取 state 时列表保持稳定。
// 排序：今天已复习的在前，其余按 first_learned、word_id 升序，保证推进前后顺序不变。
func (s *Store) ListReviewsForDay(day string, limit int) ([]*ReviewProgress, error) {
	rows, err := s.db.Query(`SELECT word_id, first_learned, review_count, next_review_at, last_reviewed
		FROM review_progress
		WHERE next_review_at <= ? OR last_reviewed = ?
		ORDER BY CASE WHEN last_reviewed = ? THEN 0 ELSE 1 END, first_learned ASC, word_id ASC
		LIMIT ?`, day, day, day, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ReviewProgress
	for rows.Next() {
		r := &ReviewProgress{}
		var firstLearned, nextReviewAt, lastReviewed sql.NullString
		if err := rows.Scan(&r.WordID, &firstLearned, &r.ReviewCount, &nextReviewAt, &lastReviewed); err != nil {
			return nil, err
		}
		r.FirstLearned = firstLearned.String
		r.NextReviewAt = nextReviewAt.String
		r.LastReviewed = lastReviewed.String
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteReviewProgress 删除复习进度（满 5 次移出复习计划）。
func (s *Store) DeleteReviewProgress(wordID int64) error {
	_, err := s.db.Exec(`DELETE FROM review_progress WHERE word_id = ?`, wordID)
	return err
}

// FormatDate 将 time.Time 格式化为 YYYY-MM-DD（本地日期）。
func FormatDate(t time.Time) string {
	return t.Format("2006-01-02")
}
