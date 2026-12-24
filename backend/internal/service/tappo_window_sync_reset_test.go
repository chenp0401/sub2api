package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTappoDetectOfficialUsageCleared(t *testing.T) {
	prev := TappoWindowSyncState{Util5h: 0.2, Util7d: 0.6, Util7dOi: 0.3}

	// 三个桶同时从 ≥1% 掉到 0：视为重置卡清零。
	weekly, fable, five := tappoDetectOfficialUsageCleared(prev, TappoWindowSyncState{})
	if !weekly || !fable || !five {
		t.Fatalf("expected all cleared, got weekly=%v fable=%v fiveHour=%v", weekly, fable, five)
	}

	// 仅 5h 掉零：只清 5h。
	weekly, fable, five = tappoDetectOfficialUsageCleared(prev, TappoWindowSyncState{Util7d: 0.6, Util7dOi: 0.3})
	if weekly || fable || !five {
		t.Fatalf("expected only fiveHour cleared, got weekly=%v fable=%v fiveHour=%v", weekly, fable, five)
	}

	// 没有变化：不清零。
	weekly, fable, five = tappoDetectOfficialUsageCleared(prev, prev)
	if weekly || fable || five {
		t.Fatalf("unchanged snapshot must not clear: weekly=%v fable=%v fiveHour=%v", weekly, fable, five)
	}

	// 前一次利用率低于 1%（面板显示为 0）：不触发清零，避免误伤小额用量。
	lowPrev := TappoWindowSyncState{Util5h: 0.005, Util7d: 0.008, Util7dOi: 0.005}
	weekly, fable, five = tappoDetectOfficialUsageCleared(lowPrev, TappoWindowSyncState{})
	if weekly || fable || five {
		t.Fatalf("sub-1%% utilization must not trigger clear: weekly=%v fable=%v fiveHour=%v", weekly, fable, five)
	}
}

type tappoResetClearCall struct {
	id     int64
	weekly bool
	fable  bool
	five   bool
}

type tappoResetTestRepo struct {
	*tappoWindowSyncFakeRepo
	states map[string]TappoWindowSyncState
	clears []tappoResetClearCall
}

func (f *tappoResetTestRepo) TappoGetWindowSyncState(_ context.Context, vmID string) (TappoWindowSyncState, bool, error) {
	s, ok := f.states[vmID]
	return s, ok, nil
}

func (f *tappoResetTestRepo) TappoUpsertWindowSyncState(_ context.Context, state TappoWindowSyncState) error {
	f.states[state.VMID] = state
	return nil
}

func (f *tappoResetTestRepo) TappoClearSubscriptionUsageForWindowSync(_ context.Context, subscriptionID int64, weekly, weeklyFable, fiveHour bool) (bool, error) {
	f.clears = append(f.clears, tappoResetClearCall{id: subscriptionID, weekly: weekly, fable: weeklyFable, five: fiveHour})
	return true, nil
}

func TestSyncTappoVM2APIWindowsOfficialUsageCleared(t *testing.T) {
	now := time.Now().UTC()
	reset5h := now.Add(2 * time.Hour).Truncate(time.Second)
	reset7d := now.Add(4 * 24 * time.Hour).Truncate(time.Second)
	desired5h := reset5h.Add(-TappoFiveHourWindow)
	desired7d := reset7d.Add(-tappoWeeklyWindow)

	var utils = map[string]float64{"5h": 0.2, "7d": 0.6, "7d_oi": 0.3}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"data": map[string]any{
				"vm": map[string]any{
					"reset_5h":          reset5h.Format(time.RFC3339),
					"reset_7d":          reset7d.Format(time.RFC3339),
					"utilization_5h":    utils["5h"],
					"utilization_7d":    utils["7d"],
					"utilization_7d_oi": utils["7d_oi"],
				},
			},
		})
	}))
	defer srv.Close()

	fake := &tappoResetTestRepo{
		tappoWindowSyncFakeRepo: &tappoWindowSyncFakeRepo{rows: []TappoWindowSyncRow{
			{ID: 8, UserID: 6, GroupID: 7, FiveHourWindowStart: &desired5h, WeeklyWindowStart: &desired7d},
			{ID: 9, UserID: 7, GroupID: 7, FiveHourWindowStart: &desired5h, WeeklyWindowStart: &desired7d},
		}},
		states: map[string]TappoWindowSyncState{},
	}
	svc := &SubscriptionService{userSubRepo: fake}
	cfg := tappoWindowSyncConfig{BaseURL: srv.URL, APIKey: "test-key", VMID: "vm-01", GroupIDs: []int64{7}}

	// 第一轮：记录初始官方利用率快照，不触发清零。
	summary, err := svc.syncTappoVM2APIWindows(context.Background(), srv.Client(), cfg)
	if err != nil {
		t.Fatalf("first sync failed: %v", err)
	}
	if summary != "" || len(fake.clears) != 0 {
		t.Fatalf("first sync must only record snapshot: summary=%q clears=%+v", summary, fake.clears)
	}
	if st := fake.states["vm-01"]; st.Util7d != 0.6 || st.Util7dOi != 0.3 || st.Util5h != 0.2 {
		t.Fatalf("snapshot not persisted: %+v", st)
	}

	// 第二轮：官方利用率从 ≥1% 掉到 0（重置卡；reset_7d 不变）→ 两个订阅都清零。
	utils = map[string]float64{"5h": 0, "7d": 0, "7d_oi": 0}
	summary, err = svc.syncTappoVM2APIWindows(context.Background(), srv.Client(), cfg)
	if err != nil {
		t.Fatalf("second sync failed: %v", err)
	}
	if len(fake.clears) != 2 {
		t.Fatalf("expected 2 clear calls, got %d: %+v", len(fake.clears), fake.clears)
	}
	for i, c := range fake.clears {
		if (i == 0 && c.id != 8) || (i == 1 && c.id != 9) || !c.weekly || !c.fable || !c.five {
			t.Fatalf("unexpected clear call: %+v", c)
		}
	}
	if !strings.Contains(summary, "official-reset cleared weekly=2 fableWeekly=2 fiveHour=2") {
		t.Fatalf("unexpected summary: %q", summary)
	}

	// 第三轮：快照已是 0，不再重复清零。
	fake.clears = nil
	summary, err = svc.syncTappoVM2APIWindows(context.Background(), srv.Client(), cfg)
	if err != nil {
		t.Fatalf("third sync failed: %v", err)
	}
	if summary != "" || len(fake.clears) != 0 {
		t.Fatalf("expected no repeat clear, got summary=%q clears=%+v", summary, fake.clears)
	}
}
