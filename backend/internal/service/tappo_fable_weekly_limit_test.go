package service

import (
	"testing"
	"time"
)

func TestTappoFableWeeklyLimitDecision(t *testing.T) {
	now := time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC)
	weekStart := now.Add(-48 * time.Hour)
	resetAt := weekStart.Add(tappoWeeklyWindow)

	// 未配置限额：放行
	if _, exceeded := tappoFableWeeklyLimitDecision(999, 0, &weekStart, now); exceeded {
		t.Fatalf("zero limit must not reject")
	}
	// 窗口内未达限额：放行
	if _, exceeded := tappoFableWeeklyLimitDecision(124.99, 125, &weekStart, now); exceeded {
		t.Fatalf("usage below limit must not reject")
	}
	// 窗口内达到限额：拒绝并给出窗口结束时间
	gotReset, exceeded := tappoFableWeeklyLimitDecision(125, 125, &weekStart, now)
	if !exceeded || !gotReset.Equal(resetAt) {
		t.Fatalf("expected reject with reset %s, got reset=%s exceeded=%v", resetAt, gotReset, exceeded)
	}
	// 窗口已过期：按新窗口未用处理
	if _, exceeded := tappoFableWeeklyLimitDecision(200, 125, &weekStart, resetAt); exceeded {
		t.Fatalf("expired window must reset usage logically")
	}
}
