package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func fableTestFloatPtr(v float64) *float64 { return &v }

// Regression: the auth-cache group snapshot used to drop the Fable split limit
// fields, which made tappoFableFiveHourSplitEnabled / tappoFableWeeklySplitEnabled
// fall back to the generic total-limit gates inside the auth middleware.
func TestAPIKeyAuthSnapshotGroupFableSplitLimitsRoundtrip(t *testing.T) {
	groupID := int64(60)
	apiKey := &APIKey{
		ID: 90, UserID: 41, GroupID: &groupID, Key: "sk-fable-split-roundtrip", Status: StatusActive,
		User: &User{ID: 41, Status: StatusActive},
		Group: &Group{
			ID: groupID, Name: "Anthropic-05", Platform: PlatformAnthropic, Status: StatusActive,
			Hydrated:              true,
			FiveHourLimitUSD:      fableTestFloatPtr(141.47),
			FiveHourFableLimitUSD: fableTestFloatPtr(51.01),
			WeeklyLimitUSD:        fableTestFloatPtr(844.11),
			WeeklyFableLimitUSD:   fableTestFloatPtr(298.20),
		},
	}
	svc := &APIKeyService{}

	payload, err := json.Marshal(&APIKeyAuthCacheEntry{Snapshot: svc.snapshotFromAPIKey(context.Background(), apiKey)})
	require.NoError(t, err)
	require.Contains(t, string(payload), `"five_hour_fable_limit_usd":51.01`)
	require.Contains(t, string(payload), `"weekly_fable_limit_usd":298.2`)

	var cached APIKeyAuthCacheEntry
	require.NoError(t, json.Unmarshal(payload, &cached))
	materialized, used, err := svc.applyAuthCacheEntry(apiKey.Key, &cached)
	require.NoError(t, err)
	require.True(t, used)
	require.NotNil(t, materialized.Group)
	require.NotNil(t, materialized.Group.FiveHourFableLimitUSD)
	require.NotNil(t, materialized.Group.WeeklyFableLimitUSD)
	require.InDelta(t, 51.01, *materialized.Group.FiveHourFableLimitUSD, 1e-9)
	require.InDelta(t, 298.20, *materialized.Group.WeeklyFableLimitUSD, 1e-9)
	require.True(t, tappoFableFiveHourSplitEnabled(materialized.Group))
	require.True(t, tappoFableWeeklySplitEnabled(materialized.Group))

	// With split enabled, the generic total gate must not short-circuit the request
	// even when the total 5h usage is at the total limit.
	now := time.Now()
	sub := &UserSubscription{
		FiveHourUsageUSD:      141.48,
		FiveHourFableUsageUSD: 63.69,
		FiveHourWindowStart:   &now,
	}
	require.True(t, sub.CheckFiveHourLimitAt(materialized.Group, 0, now.Add(time.Minute)))
}
