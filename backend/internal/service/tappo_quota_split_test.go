package service

import (
	"testing"
	"time"
)

func tappoTestPtr(v float64) *float64 { return &v }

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
