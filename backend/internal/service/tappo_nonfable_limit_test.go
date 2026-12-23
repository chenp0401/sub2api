package service

import (
	"testing"
	"time"
)

func TestTappoNonFableWeeklyLimitDecision(t *testing.T) {
	now := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	weekStart := now.Add(-5 * 24 * time.Hour)
	resetAt := weekStart.Add(tappoWeeklyWindow)

	// 未配置限额：放行
	if _, exceeded := tappoNonFableWeeklyLimitDecision(999, 0, &weekStart, now); exceeded {
		t.Fatalf("zero limit must not reject")
	}
	// 窗口内未达限额：放行
	if _, exceeded := tappoNonFableWeeklyLimitDecision(676.84, 676.85, &weekStart, now); exceeded {
		t.Fatalf("usage below limit must not reject")
	}
	// 窗口内达到限额：拒绝并给出窗口结束时间
	gotReset, exceeded := tappoNonFableWeeklyLimitDecision(745.88, 676.85, &weekStart, now)
	if !exceeded || !gotReset.Equal(resetAt) {
		t.Fatalf("expected reject with reset %s, got reset=%s exceeded=%v", resetAt, gotReset, exceeded)
	}
	// 窗口已过期：按新窗口未用处理
	if _, exceeded := tappoNonFableWeeklyLimitDecision(800, 676.85, &weekStart, resetAt); exceeded {
		t.Fatalf("expired window must reset usage logically")
	}
}

func TestTappoNonFableFiveHourLimitDecision(t *testing.T) {
	now := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	windowStart := now.Add(-time.Hour)
	windowEnd := windowStart.Add(TappoFiveHourWindow)

	// 未配置限额：放行
	if _, exceeded := tappoNonFableFiveHourLimitDecision(999, 0, &windowStart, now); exceeded {
		t.Fatalf("zero limit must not reject")
	}
	// 窗口内未达限额：放行
	if _, exceeded := tappoNonFableFiveHourLimitDecision(3.885, 143.09, &windowStart, now); exceeded {
		t.Fatalf("usage below limit must not reject")
	}
	// 窗口内达到限额：拒绝并给出窗口结束时间
	gotReset, exceeded := tappoNonFableFiveHourLimitDecision(143.09, 143.09, &windowStart, now)
	if !exceeded || !gotReset.Equal(windowEnd) {
		t.Fatalf("expected reject with reset %s, got reset=%s exceeded=%v", windowEnd, gotReset, exceeded)
	}
	// 窗口已过期：按新窗口未用处理
	if _, exceeded := tappoNonFableFiveHourLimitDecision(200, 143.09, &windowStart, windowEnd); exceeded {
		t.Fatalf("expired window must reset usage logically")
	}
}
