package aggregator

import (
	"testing"
	"time"

	"esp-epd-server/internal/store"
)

// TestLearnSetsNextDay 验证学习新词后 next_review_at = 次日（DoD 1）。
func TestLearnSetsNextDay(t *testing.T) {
	s := newTestStore(t)
	r := NewReviewScheduler(s)
	r.SetNow(func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) })

	if err := r.Learn(100); err != nil {
		t.Fatalf("Learn: %v", err)
	}
	prog, err := s.GetReviewProgress(100)
	if err != nil {
		t.Fatalf("GetReviewProgress: %v", err)
	}
	if prog.NextReviewAt != "2026-12-03" {
		t.Errorf("next_review_at = %q, want 2026-12-03（次日）", prog.NextReviewAt)
	}
	if prog.ReviewCount != 0 {
		t.Errorf("review_count = %d, want 0", prog.ReviewCount)
	}
	if prog.FirstLearned != "2026-12-02" {
		t.Errorf("first_learned = %q, want 2026-12-02", prog.FirstLearned)
	}
}

// TestReviewIntervalSequence 验证相邻间隔 [1,2,4,7,15]：每次复习后
// next_review_at = 本次复习日 + interval[review_count]（DoD 1）。
func TestReviewIntervalSequence(t *testing.T) {
	s := newTestStore(t)
	r := NewReviewScheduler(s)
	base := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	now := base
	r.SetNow(func() time.Time { return now })

	r.Learn(200) // 学习：first_learned=12-02，next=12-03（+1）

	// 相邻间隔 [1,2,4,7,15]：本次复习日 + 下一间隔。
	// 距学习日累计 = 1 / 3 / 7 / 14 / 29 天。
	steps := []struct {
		reviewDay string // 本次复习发生在哪天
		wantNext  string // 复习后的 next_review_at
	}{
		{"2026-12-03", "2026-12-05"}, // 首次复习在 +1 天，之后 +2
		{"2026-12-05", "2026-12-09"}, // +4
		{"2026-12-09", "2026-12-16"}, // +7
		{"2026-12-16", "2026-12-31"}, // +15
	}

	for i, st := range steps {
		d, _ := time.Parse("2006-01-02", st.reviewDay)
		now = time.Date(d.Year(), d.Month(), d.Day(), 10, 0, 0, 0, time.UTC)
		if err := r.Review(200); err != nil {
			t.Fatalf("Review #%d: %v", i+1, err)
		}
		prog, _ := s.GetReviewProgress(200)
		if prog.NextReviewAt != st.wantNext {
			t.Errorf("第 %d 次复习后 next_review_at = %q, want %q", i+1, prog.NextReviewAt, st.wantNext)
		}
		if prog.ReviewCount != int64(i+1) {
			t.Errorf("第 %d 次复习后 review_count = %d, want %d", i+1, prog.ReviewCount, i+1)
		}
	}
}

// TestReviewCountFiveRemoves 验证 review_count 达 5 后不再被抽选（DoD 2）。
func TestReviewCountFiveRemoves(t *testing.T) {
	s := newTestStore(t)
	r := NewReviewScheduler(s)
	base := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	r.SetNow(func() time.Time { return base })

	r.Learn(300)
	// 连续复习 4 次后 review_count=4，第 5 次应触发删除
	for i := 0; i < 4; i++ {
		if err := r.Review(300); err != nil {
			t.Fatalf("Review #%d: %v", i+1, err)
		}
	}
	prog, err := s.GetReviewProgress(300)
	if err != nil {
		t.Fatalf("复习 4 次后应仍在复习计划: %v", err)
	}
	if prog.ReviewCount != 4 {
		t.Errorf("复习 4 次后 review_count = %d, want 4", prog.ReviewCount)
	}

	// 第 5 次复习 → 移出计划
	if err := r.Review(300); err != nil {
		t.Fatalf("第5次 Review: %v", err)
	}
	if _, err := s.GetReviewProgress(300); err == nil {
		t.Errorf("review_count 达 5 后应从复习计划移除，但仍存在")
	}
}

// TestDueTodayPicksOne 验证同日多词到期只抽 1 个（DoD 3）。
func TestDueTodayPicksOne(t *testing.T) {
	s := newTestStore(t)
	r := NewReviewScheduler(s)
	base := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	r.SetNow(func() time.Time { return base })

	// 三个词都在今天到期
	for _, id := range []int64{1, 2, 3} {
		s.PutReviewProgress(&store.ReviewProgress{
			WordID:       id,
			FirstLearned: "2026-12-01",
			ReviewCount:  0,
			NextReviewAt: "2026-12-02",
		})
	}
	due, err := r.DueToday()
	if err != nil {
		t.Fatalf("DueToday: %v", err)
	}
	if due == nil {
		t.Fatalf("应抽到到期词，实际为空")
	}
	// 只抽 1 个（且是 next_review_at 最早的那个，这里三者同日期，取 word_id 最小者）
	if due.WordID != 1 {
		t.Errorf("抽到的词 word_id = %d, want 1（最早到期）", due.WordID)
	}
}

// TestDueTodayEmpty 验证无到期词时返回 nil。
func TestDueTodayEmpty(t *testing.T) {
	s := newTestStore(t)
	r := NewReviewScheduler(s)
	r.SetNow(func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) })

	// 未来才到期的词
	s.PutReviewProgress(&store.ReviewProgress{
		WordID:       9,
		FirstLearned: "2026-12-02",
		ReviewCount:  0,
		NextReviewAt: "2026-12-10",
	})
	due, err := r.DueToday()
	if err != nil {
		t.Fatalf("DueToday: %v", err)
	}
	if due != nil {
		t.Errorf("未来到期词不应被抽到，实际抽到 %+v", due)
	}
}

// TestDueListReturnsMultiple 验证 DueList 一次返回多个到期词，未到期的不返回。
func TestDueListReturnsMultiple(t *testing.T) {
	s := newTestStore(t)
	r := NewReviewScheduler(s)
	r.SetNow(func() time.Time { return time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC) })

	for _, id := range []int64{1, 2, 3} {
		s.PutReviewProgress(&store.ReviewProgress{WordID: id, FirstLearned: "2026-12-01", NextReviewAt: "2026-12-02"})
	}
	s.PutReviewProgress(&store.ReviewProgress{WordID: 9, FirstLearned: "2026-12-02", NextReviewAt: "2026-12-10"})

	list, err := r.DueList(5)
	if err != nil {
		t.Fatalf("DueList: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("DueList 返回 %d 个，want 3（未到期的 9 不应返回）", len(list))
	}
	if limited, _ := r.DueList(2); len(limited) != 2 {
		t.Errorf("DueList(2) 返回 %d 个，want 2", len(limited))
	}
	if none, _ := r.DueList(0); len(none) != 0 {
		t.Errorf("DueList(0) 应为空")
	}
}

// TestReviewOnDeliveryIdempotentPerDay 验证下发即推进：同一天只推进一次；未到期的词不推进；
// 推进后当天仍在 DueList 中且排在未复习词之前（列表稳定）。
func TestReviewOnDeliveryIdempotentPerDay(t *testing.T) {
	s := newTestStore(t)
	r := NewReviewScheduler(s)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	r.SetNow(func() time.Time { return now })

	s.PutReviewProgress(&store.ReviewProgress{WordID: 1, FirstLearned: "2026-12-01", NextReviewAt: "2026-12-03"})
	s.PutReviewProgress(&store.ReviewProgress{WordID: 2, FirstLearned: "2026-12-02", NextReviewAt: "2026-12-03"})
	s.PutReviewProgress(&store.ReviewProgress{WordID: 3, FirstLearned: "2026-12-03", NextReviewAt: "2026-12-10"})

	for i := 0; i < 3; i++ {
		if err := r.ReviewOnDelivery(1); err != nil {
			t.Fatalf("ReviewOnDelivery #%d: %v", i+1, err)
		}
	}
	prog, _ := s.GetReviewProgress(1)
	if prog.ReviewCount != 1 || prog.LastReviewed != "2026-12-03" || prog.NextReviewAt != "2026-12-05" {
		t.Errorf("重复下发后进度 = %+v, want count=1 last=12-03 next=12-05", prog)
	}

	// 未到期的词不推进
	if err := r.ReviewOnDelivery(3); err != nil {
		t.Fatalf("ReviewOnDelivery(3): %v", err)
	}
	if p3, _ := s.GetReviewProgress(3); p3.ReviewCount != 0 {
		t.Errorf("未到期词不应推进，review_count = %d", p3.ReviewCount)
	}

	// 当天列表：已复习的 1 排在仍到期的 2 之前，未到期的 3 不在列表
	list, err := r.DueList(5)
	if err != nil {
		t.Fatalf("DueList: %v", err)
	}
	if len(list) != 2 || list[0].WordID != 1 || list[1].WordID != 2 {
		ids := []int64{}
		for _, p := range list {
			ids = append(ids, p.WordID)
		}
		t.Errorf("DueList 顺序 = %v, want [1 2]", ids)
	}

	// 次日：词 1 已推进到 12-05，不应在 12-04 的列表里
	now = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	next, _ := r.DueList(5)
	for _, p := range next {
		if p.WordID == 1 {
			t.Errorf("词 1 次日未到期，不应出现在列表中")
		}
	}
}

// TestCrossMonthYear 验证跨月/跨年日期计算正确（DoD 4）。
func TestCrossMonthYear(t *testing.T) {
	s := newTestStore(t)
	r := NewReviewScheduler(s)

	// 跨月：12-31 学习，次日应为次年 1-1
	r.SetNow(func() time.Time { return time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC) })
	r.Learn(400)
	prog, _ := s.GetReviewProgress(400)
	if prog.NextReviewAt != "2027-01-01" {
		t.Errorf("跨年 next_review_at = %q, want 2027-01-01", prog.NextReviewAt)
	}

	// 跨月复习推进：1-30 学习（next=1-31），1-31 首次复习 +2 → 2-02（跨月）
	r.SetNow(func() time.Time { return time.Date(2027, 1, 30, 10, 0, 0, 0, time.UTC) })
	r.Learn(500) // first_learned=1-30, next=1-31
	r.SetNow(func() time.Time { return time.Date(2027, 1, 31, 10, 0, 0, 0, time.UTC) })
	r.Review(500) // 本次复习日 1-31 + interval[1]=2 → 2-02
	prog2, _ := s.GetReviewProgress(500)
	if prog2.NextReviewAt != "2027-02-02" {
		t.Errorf("跨月 next_review_at = %q, want 2027-02-02", prog2.NextReviewAt)
	}
}
