package aggregator

import (
	"time"

	"esp-epd-server/internal/store"
)

// ReviewIntervalDays 艾宾浩斯遗忘曲线「相邻间隔」序列（天）。
// 语义（2026-12-02 确认）：相邻两次复习之间的间隔，非距首次学习日的累计天数。
//
//	interval[0]=1  ：学习后 1 天进行第 1 次复习
//	interval[1]=2  ：第 1 次复习后 2 天进行第 2 次复习
//	interval[2]=4  ：第 2 次复习后 4 天进行第 3 次复习
//	interval[3]=7  ：第 3 次复习后 7 天进行第 4 次复习
//	interval[4]=15 ：第 4 次复习后 15 天进行第 5 次复习
//
// 距学习日的累计天数依次为 1 / 3 / 7 / 14 / 29 天。
// 满 5 次（review_count 达 5）移出复习计划。
var ReviewIntervalDays = []int{1, 2, 4, 7, 15}

// MaxReviewCount 满该次数后视为已掌握，不再抽选。
const MaxReviewCount = 5

// ReviewScheduler 复习调度引擎（注入时钟便于单测）。
type ReviewScheduler struct {
	store *store.Store

	// now 返回当前时间（默认 time.Now，单测可注入）。
	now func() time.Time
}

// NewReviewScheduler 构造复习调度器。
func NewReviewScheduler(s *store.Store) *ReviewScheduler {
	return &ReviewScheduler{store: s, now: time.Now}
}

// SetNow 注入时钟（单测用）。
func (r *ReviewScheduler) SetNow(fn func() time.Time) { r.now = fn }

// Learn 记录「学习新词」，写入复习进度：
// first_learned=今日，review_count=0，next_review_at=+1 天。
func (r *ReviewScheduler) Learn(wordID int64) error {
	now := r.now()
	today := store.FormatDate(now)
	next := store.FormatDate(now.AddDate(0, 0, ReviewIntervalDays[0]))
	return r.store.PutReviewProgress(&store.ReviewProgress{
		WordID:       wordID,
		FirstLearned: today,
		ReviewCount:  0,
		NextReviewAt: next,
		LastReviewed: "",
	})
}

// EnsureLearned 若该词尚未进入复习计划则记为已学（幂等：已存在则不改动进度）。
// 用于「今日新词下发给设备时自动记为已学」，避免每次拉取 state 都重置复习进度。
func (r *ReviewScheduler) EnsureLearned(wordID int64) error {
	_, err := r.store.GetReviewProgress(wordID)
	if err == nil {
		return nil
	}
	if err != store.ErrNotFound {
		return err
	}
	return r.Learn(wordID)
}

// DueToday 抽选今日到期的最早一个复习词（每日复习 1 词）。
// 返回 nil 表示今日无到期复习词。
func (r *ReviewScheduler) DueToday() (*store.ReviewProgress, error) {
	today := store.FormatDate(r.now())
	due, err := r.store.GetDueReviews(today, 1)
	if err != nil {
		return nil, err
	}
	if len(due) == 0 {
		return nil, nil
	}
	return due[0], nil
}

// DueList 返回今日复习列表（最多 n 个）：今天到期的词 + 今天已复习过的词。
// 已复习的排在前面，推进前后同一天内的顺序保持稳定。
func (r *ReviewScheduler) DueList(n int) ([]*store.ReviewProgress, error) {
	if n <= 0 {
		return nil, nil
	}
	return r.store.ListReviewsForDay(store.FormatDate(r.now()), n)
}

// ReviewOnDelivery 复习词下发给设备时记为已复习（同一天幂等）。
// 今天已复习过（last_reviewed 为今天）则不再推进；尚未到期的词也不推进。
func (r *ReviewScheduler) ReviewOnDelivery(wordID int64) error {
	prog, err := r.store.GetReviewProgress(wordID)
	if err != nil {
		return err
	}
	today := store.FormatDate(r.now())
	if prog.LastReviewed == today || prog.NextReviewAt > today {
		return nil
	}
	return r.Review(wordID)
}

// Review 记录一次复习：review_count+1 并按遗忘曲线推进 next_review_at。
// 语义（2026-12-02 确认）：相邻间隔，next_review_at = 本次复习日 + interval[newCount]。
// 满 MaxReviewCount 次后移出复习计划（删除记录）。
func (r *ReviewScheduler) Review(wordID int64) error {
	prog, err := r.store.GetReviewProgress(wordID)
	if err != nil {
		return err
	}
	newCount := prog.ReviewCount + 1
	if newCount >= MaxReviewCount {
		// 已掌握，移出复习计划
		return r.store.DeleteReviewProgress(wordID)
	}

	// 下次复习 = 本次复习日 + 下一相邻间隔（艾宾浩斯遗忘曲线）。
	// 不复用 first_learned 累加，避免「错过复习日」时下次复习日漂移。
	now := r.now()
	next := store.FormatDate(now.AddDate(0, 0, ReviewIntervalDays[newCount]))
	return r.store.PutReviewProgress(&store.ReviewProgress{
		WordID:       wordID,
		FirstLearned: prog.FirstLearned,
		ReviewCount:  newCount,
		NextReviewAt: next,
		LastReviewed: store.FormatDate(now),
	})
}
