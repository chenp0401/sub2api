package service

import (
	"testing"
	"time"
)

func TestTappoAlignSubscriptionWindowWeekly(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	reset := now.Add(48 * time.Hour)
	desired := reset.Add(-tappoWeeklyWindowLength)

	if got, resetUsage, changed := tappoAlignSubscriptionWindow(nil, now, reset, tappoWeeklyWindowLength); !changed || resetUsage || !got.Equal(desired) {
		t.Fatalf("nil start: got=%v reset=%v changed=%v", got, resetUsage, changed)
	}
	if got, resetUsage, changed := tappoAlignSubscriptionWindow(&desired, now, reset, tappoWeeklyWindowLength); changed || resetUsage || !got.Equal(desired) {
		t.Fatalf("aligned start must be no-op: got=%v reset=%v changed=%v", got, resetUsage, changed)
	}
	old := desired.Add(-10 * time.Minute)
	if got, resetUsage, changed := tappoAlignSubscriptionWindow(&old, now, reset, tappoWeeklyWindowLength); !changed || resetUsage || !got.Equal(desired) {
		t.Fatalf("small forward align keeps usage: got=%v reset=%v changed=%v", got, resetUsage, changed)
	}
	expired := desired.Add(-8 * 24 * time.Hour)
	if got, resetUsage, changed := tappoAlignSubscriptionWindow(&expired, now, reset, tappoWeeklyWindowLength); !changed || !resetUsage || !got.Equal(desired) {
		t.Fatalf("expired window must be reset on align: got=%v reset=%v changed=%v", got, resetUsage, changed)
	}
}

func TestTappoParseVM2APIReset(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	if _, ok := tappoParseResetTimestamp("2026-12-28T20:00:00+00:00"); !ok {
		t.Fatal("expected RFC3339 with numeric offset to parse")
	}
	if got, ok := tappoParseVM2APIReset("2026-12-29T20:00:00+00:00", tappoWeeklyWindowLength, now); !ok || !got.Equal(time.Date(2026, 12, 29, 20, 0, 0, 0, time.UTC)) {
		t.Fatalf("valid reset rejected: %v %v", got, ok)
	}
	if _, ok := tappoParseVM2APIReset("2026-12-20T00:00:00Z", tappoWeeklyWindowLength, now); ok {
		t.Fatal("past reset must be rejected")
	}
}
