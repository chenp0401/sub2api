package service

import (
	"math"
	"testing"
	"time"
)

func tappoHardPtr(v float64) *float64 { return &v }

func TestTappoFableSplitInvariants(t *testing.T) {
	cases := []struct {
		total, fable *float64
		want         bool
	}{
		{tappoHardPtr(955.49), tappoHardPtr(331.31), true},
		{tappoHardPtr(100), tappoHardPtr(100), false}, // fable == total → disabled
		{tappoHardPtr(100), tappoHardPtr(120), false}, // fable > total → disabled
		{nil, tappoHardPtr(50), false},                // 缺 total → disabled
		{tappoHardPtr(100), nil, false},               // 缺 fable → disabled（回退总量语义）
		{tappoHardPtr(100), tappoHardPtr(0), false},
	}
	for i, c := range cases {
		if got := tappoFableWeeklySplitEnabled(&Group{WeeklyLimitUSD: c.total, WeeklyFableLimitUSD: c.fable}); got != c.want {
			t.Fatalf("weekly case %d split=%v want %v", i, got, c.want)
		}
		if got := tappoFableFiveHourSplitEnabled(&Group{FiveHourLimitUSD: c.total, FiveHourFableLimitUSD: c.fable}); got != c.want {
			t.Fatalf("fivehour case %d split=%v want %v", i, got, c.want)
		}
	}
}

func TestTappoFableSplitRemainingUSD(t *testing.T) {
	now := time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC)
	weekStart := now.Add(-3 * 24 * time.Hour)
	fiveStart := now.Add(-time.Hour)

	// 场景同 2026-12-24 user10：非 Fable 池超支、Fable 池有余量、总量周限被越过
	g := &Group{
		WeeklyLimitUSD:        tappoHardPtr(1055.49),
		WeeklyFableLimitUSD:   tappoHardPtr(431.31),
		FiveHourLimitUSD:      tappoHardPtr(184.97),
		FiveHourFableLimitUSD: tappoHardPtr(64.14),
	}
	sub := &UserSubscription{
		WeeklyUsageUSD: 956.77, WeeklyFableUsageUSD: 251.03, WeeklyWindowStart: &weekStart,
		FiveHourUsageUSD: 22.88, FiveHourFableUsageUSD: 20.00, FiveHourWindowStart: &fiveStart,
	}
	// nonFable weekly: 705.74 vs 624.18 → 0；fable: min(180.28, 44.14) = 44.14
	got := TappoFableSplitRemainingUSD(g, sub, now)
	if math.Abs(got-44.14) > 0.01 {
		t.Fatalf("remaining=%v want 44.14", got)
	}

	// 5h 窗口已过期：5h 用量按 0 处理 → fable 5h rem 回到整额 64.14，min(周 180.28, 5h 64.14) = 64.14
	sub2 := &UserSubscription{
		WeeklyUsageUSD: 956.77, WeeklyFableUsageUSD: 251.03, WeeklyWindowStart: &weekStart,
		FiveHourUsageUSD: 22.88, FiveHourFableUsageUSD: 22.88, FiveHourWindowStart: &fiveStart,
	}
	got2 := TappoFableSplitRemainingUSD(g, sub2, fiveStart.Add(6*time.Hour))
	if math.Abs(got2-64.14) > 0.01 {
		t.Fatalf("expired-5h remaining=%v want 64.14", got2)
	}
}
