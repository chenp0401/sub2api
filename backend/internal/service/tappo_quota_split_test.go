package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

func tappoTestPtr(v float64) *float64 { return &v }

type personalCapRepo struct {
	UserSubscriptionRepository
	used  map[int64]float64
	start time.Time
}

func (r *personalCapRepo) TappoGetFableWeeklyLimit(_ context.Context, id int64) (float64, bool, float64, *time.Time, error) {
	return 298.20, true, r.used[id], &r.start, nil
}
func (*personalCapRepo) TappoGetNonFableWeeklyLimit(context.Context, int64) (float64, bool, float64, *time.Time, error) {
	panic("unexpected non-Fable weekly gate")
}
func (*personalCapRepo) TappoGetNonFableFiveHourLimit(context.Context, int64) (float64, bool, float64, *time.Time, error) {
	panic("unexpected non-Fable 5h gate")
}
func (*personalCapRepo) TappoGetFableFiveHourLimit(context.Context, int64) (float64, bool, float64, *time.Time, error) {
	panic("unexpected Fable 5h gate")
}

func TestPersonalTotalsNestedWeeklyCap(t *testing.T) {
	t.Setenv("TAPPO_PERSONAL_TOTALS_GROUP_ID", "10")
	now := time.Now()
	start := now.Add(-time.Hour)
	g := &Group{ID: 10, FiveHourLimitUSD: tappoTestPtr(174.25), FiveHourFableLimitUSD: tappoTestPtr(55.81), WeeklyLimitUSD: tappoTestPtr(890.31), WeeklyFableLimitUSD: tappoTestPtr(298.20)}
	a := &UserSubscription{ID: 14, GroupID: 10, WeeklyWindowStart: &start, FiveHourWindowStart: &start, FiveHourUsageUSD: 125, WeeklyUsageUSD: 800, WeeklyFableUsageUSD: 298.20}
	b := &UserSubscription{ID: 15, GroupID: 10, WeeklyWindowStart: &start, FiveHourWindowStart: &start}
	bill := &BillingCacheService{subRepo: &personalCapRepo{used: map[int64]float64{14: 298.20, 15: 0}, start: start}}
	ctx := context.Background()
	if tappoFableWeeklySplitEnabled(g) || tappoFableFiveHourSplitEnabled(g) || !a.CheckWeeklyLimit(g, 0) || !a.CheckFiveHourLimitAt(g, 0, now) {
		t.Fatal("all-model totals not applied")
	}
	for _, v := range []struct {
		model   string
		sub     *UserSubscription
		blocked bool
	}{{"claude-opus-5-6", a, false}, {"claude-fable-5-2", a, true}, {"claude-mythos-5-2", a, true}, {"claude-fable-5-2", b, false}} {
		err := bill.CheckTappoFableWeeklyLimit(ctx, v.sub, v.model)
		if (err != nil) != v.blocked || (err != nil && !errors.Is(err, ErrFableWeeklyLimitExceeded)) {
			t.Fatalf("nested gate %s/%d: %v", v.model, v.sub.ID, err)
		}
		if bill.CheckTappoNonFableWeeklyLimit(ctx, v.sub, v.model) != nil || bill.CheckTappoNonFableFiveHourLimit(ctx, v.sub, v.model) != nil || bill.CheckTappoFableFiveHourLimit(ctx, v.sub, v.model) != nil {
			t.Fatal("extra series gate")
		}
	}
	p := &SubscriptionProgress{}
	tappoFillSeriesProgress(p, a, g)
	if p.WeeklyFable == nil || p.WeeklyFable.RemainingUSD != 0 || p.WeeklyNonFable != nil || p.FiveHourFable != nil || p.FiveHourNonFable != nil {
		t.Fatal("progress still shows reserved pool")
	}
	a.WeeklyUsageUSD = 890.31
	a.FiveHourUsageUSD = 174.25
	if a.CheckWeeklyLimit(g, 0) || a.CheckFiveHourLimitAt(g, 0, now) {
		t.Fatal("exact total boundary allowed")
	}
	cached := &subscriptionCacheData{FiveHourUsage: 174.25, FiveHourWindowStart: &start}
	if cached.tappoCheckFiveHourExhausted(g, now) == nil || cached.tappoCheckFiveHourCovers(g, 1, now) == nil {
		t.Fatal("cached enforcement failed")
	}
	g.ID = 9
	if !tappoFableWeeklySplitEnabled(g) || !tappoFableFiveHourSplitEnabled(g) {
		t.Fatal("other group changed")
	}
	t.Setenv("TAPPO_PERSONAL_TOTALS_GROUP_ID", "")
	g.ID = 10
	if !tappoFableWeeklySplitEnabled(g) {
		t.Fatal("off switch not compatible")
	}
}

func TestTappoFableSplitHelpers(t *testing.T) {
	if tappoFableWeeklySplitEnabled(nil) || tappoFableWeeklySplitEnabled(&Group{}) {
		t.Fatalf("nil/unset group must not enable weekly split")
	}
	if tappoFableWeeklySplitEnabled(&Group{WeeklyLimitUSD: tappoTestPtr(955.49)}) {
		t.Fatalf("weekly split requires weekly_fable_limit_usd")
	}
	if !tappoFableWeeklySplitEnabled(&Group{WeeklyLimitUSD: tappoTestPtr(955.49), WeeklyFableLimitUSD: tappoTestPtr(331.31)}) {
		t.Fatalf("weekly split must be enabled when weekly_fable_limit_usd > 0")
	}
	if tappoFableFiveHourSplitEnabled(&Group{FiveHourLimitUSD: tappoTestPtr(184.97)}) {
		t.Fatalf("five-hour split requires five_hour_fable_limit_usd")
	}
	if !tappoFableFiveHourSplitEnabled(&Group{FiveHourLimitUSD: tappoTestPtr(184.97), FiveHourFableLimitUSD: tappoTestPtr(64.14)}) {
		t.Fatalf("five-hour split must be enabled when five_hour_fable_limit_usd > 0")
	}
}

func TestCheckWeeklyLimitSkipsTotalGateWhenFableSplitEnabled(t *testing.T) {
	now := time.Now()
	weekStart := now.Add(-24 * time.Hour)
	sub := &UserSubscription{WeeklyUsageUSD: 956.77, WeeklyFableUsageUSD: 251.03, WeeklyWindowStart: &weekStart}

	// 未启用分池：总量周限照常拦截
	legacy := &Group{WeeklyLimitUSD: tappoTestPtr(955.49)}
	if sub.CheckWeeklyLimit(legacy, 0) {
		t.Fatalf("legacy total weekly gate must still reject when split not configured")
	}

	// 启用分池：总量周限不再拦截（由网关按 Fable / 非 Fable 池分别校验）
	split := &Group{WeeklyLimitUSD: tappoTestPtr(1055.49), WeeklyFableLimitUSD: tappoTestPtr(431.31)}
	if !sub.CheckWeeklyLimit(split, 0) {
		t.Fatalf("total weekly gate must be skipped once fable split is enabled")
	}
}

func TestCheckFiveHourLimitSkipsTotalGateWhenFableSplitEnabled(t *testing.T) {
	now := time.Now()
	windowStart := now.Add(-time.Hour)
	sub := &UserSubscription{FiveHourUsageUSD: 200, FiveHourFableUsageUSD: 10, FiveHourWindowStart: &windowStart}

	legacy := &Group{FiveHourLimitUSD: tappoTestPtr(184.97)}
	if sub.CheckFiveHourLimitAt(legacy, 0, now) {
		t.Fatalf("legacy total five-hour gate must still reject when split not configured")
	}

	split := &Group{FiveHourLimitUSD: tappoTestPtr(184.97), FiveHourFableLimitUSD: tappoTestPtr(64.14)}
	if !sub.CheckFiveHourLimitAt(split, 0, now) {
		t.Fatalf("total five-hour gate must be skipped once fable split is enabled")
	}

	// subscriptionCacheData 两条缓存路径同样跳过总量 5h 闸
	data := &subscriptionCacheData{FiveHourUsage: 200, FiveHourWindowStart: &windowStart}
	if err := data.tappoCheckFiveHourExhausted(split, now); err != nil {
		t.Fatalf("tappoCheckFiveHourExhausted must skip total gate when split enabled: %v", err)
	}
	if err := data.tappoCheckFiveHourCovers(split, 5, now); err != nil {
		t.Fatalf("tappoCheckFiveHourCovers must skip total gate when split enabled: %v", err)
	}
	if err := data.tappoCheckFiveHourExhausted(legacy, now); err == nil {
		t.Fatalf("tappoCheckFiveHourExhausted legacy must still reject")
	}
	if err := data.tappoCheckFiveHourCovers(legacy, 5, now); err == nil {
		t.Fatalf("tappoCheckFiveHourCovers legacy must still reject")
	}
}
