package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

type stubFableWeeklyRepo struct {
	UserSubscriptionRepository
	limit   float64
	has     bool
	usage   float64
	weekBeg *time.Time
	err     error
}

func (s *stubFableWeeklyRepo) TappoGetFableWeeklyLimit(context.Context, int64) (float64, bool, float64, *time.Time, error) {
	return s.limit, s.has, s.usage, s.weekBeg, s.err
}

func TestTappoFableWeeklyLimitDecision(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	weekStart := now.Add(-48 * time.Hour)
	if _, exceeded := tappoFableWeeklyLimitDecision(10, 0, &weekStart, now); exceeded {
		t.Fatal("zero limit must not exceed")
	}
	if _, exceeded := tappoFableWeeklyLimitDecision(9.99, 10, &weekStart, now); exceeded {
		t.Fatal("under limit must not exceed")
	}
	resetAt, exceeded := tappoFableWeeklyLimitDecision(10, 10, &weekStart, now)
	if !exceeded || !resetAt.Equal(weekStart.Add(tappoWeeklyWindow)) {
		t.Fatalf("expected exceeded with reset, got exceeded=%v reset=%v", exceeded, resetAt)
	}
	expired := now.Add(-8 * 24 * time.Hour)
	if _, exceeded := tappoFableWeeklyLimitDecision(999, 10, &expired, now); exceeded {
		t.Fatal("expired window must be treated as zero usage")
	}
}

func TestCheckFableWeeklyLimit(t *testing.T) {
	now := time.Now().UTC()
	weekStart := now.Add(-time.Hour)
	sub := &UserSubscription{ID: 1}
	bc := &BillingCacheService{subRepo: &stubFableWeeklyRepo{has: true, limit: 100, usage: 100, weekBeg: &weekStart}}
	if err := bc.CheckFableWeeklyLimit(context.Background(), sub, "claude-opus-5-6"); err != nil {
		t.Fatalf("non-fable model must pass: %v", err)
	}
	if err := bc.CheckFableWeeklyLimit(context.Background(), sub, "claude-fable-5-2"); err == nil {
		t.Fatal("fable model at limit must be rejected")
	}
	if err := bc.CheckFableWeeklyLimit(context.Background(), sub, "claude-mythos-5-2"); err == nil {
		t.Fatal("mythos belongs to the fable quota family and must be rejected")
	}
	bc2 := &BillingCacheService{subRepo: &stubFableWeeklyRepo{has: false}}
	if err := bc2.CheckFableWeeklyLimit(context.Background(), sub, "claude-fable-5-2"); err != nil {
		t.Fatalf("no limit must pass: %v", err)
	}
	bc3 := &BillingCacheService{subRepo: &stubFableWeeklyRepo{has: true, limit: 100, usage: 0, weekBeg: &weekStart, err: errors.New("db down")}}
	if err := bc3.CheckFableWeeklyLimit(context.Background(), sub, "claude-fable-5-2"); err != nil {
		t.Fatalf("read error is fail-open by design: %v", err)
	}
}
