package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestTappoAlignSubscriptionWindow(t *testing.T) {
	now := time.Date(2026, 12, 17, 5, 30, 0, 0, time.UTC)
	period := TappoFiveHourWindow
	reset := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	desired := reset.Add(-period) // 05:00 UTC
	ptr := func(t time.Time) *time.Time { return &t }

	tests := []struct {
		name        string
		cur         *time.Time
		wantStart   time.Time
		wantReset   bool
		wantChanged bool
	}{
		{"nil start anchors to vm2api window", nil, desired, false, true},
		{"already aligned no-op", ptr(desired), desired, false, false},
		{"within tolerance no-op", ptr(desired.Add(time.Second)), desired.Add(time.Second), false, false},
		{"forward after old window expired resets usage", ptr(desired.Add(-period)), desired, true, true},
		{"forward small drift keeps usage", ptr(desired.Add(-30 * time.Second)), desired, false, true},
		{"forward big jump resets usage", ptr(desired.Add(-4 * time.Hour)), desired, true, true},
		{"backward alignment keeps usage", ptr(desired.Add(time.Hour)), desired, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotStart, gotReset, gotChanged := tappoAlignSubscriptionWindow(tc.cur, now, reset, period)
			if !gotStart.Equal(tc.wantStart) || gotReset != tc.wantReset || gotChanged != tc.wantChanged {
				t.Fatalf("got (start=%s reset=%v changed=%v), want (start=%s reset=%v changed=%v)",
					gotStart, gotReset, gotChanged, tc.wantStart, tc.wantReset, tc.wantChanged)
			}
		})
	}
}

func TestTappoAlignSubscriptionWindowWeekly(t *testing.T) {
	now := time.Date(2026, 12, 17, 5, 30, 0, 0, time.UTC)
	reset := time.Date(2026, 12, 21, 2, 0, 0, 0, time.UTC)
	desired := reset.Add(-tappoWeeklyWindow) // 2026-12-14T02:00:00Z
	ptr := func(t time.Time) *time.Time { return &t }

	// 首次对齐：订阅按开通时刻起算（更晚），回退到 vm2api 窗口起点，保留已记录用量。
	cur := time.Date(2026, 12, 15, 9, 1, 6, 0, time.UTC)
	gotStart, gotReset, gotChanged := tappoAlignSubscriptionWindow(ptr(cur), now, reset, tappoWeeklyWindow)
	if !gotStart.Equal(desired) || gotReset || !gotChanged {
		t.Fatalf("backward alignment: got (start=%s reset=%v changed=%v), want (%s false true)", gotStart, gotReset, gotChanged, desired)
	}

	// 旧窗口已过期（上一个锚点）：前移并清零周用量。
	old := desired.Add(-tappoWeeklyWindow)
	gotStart, gotReset, gotChanged = tappoAlignSubscriptionWindow(ptr(old), now, reset, tappoWeeklyWindow)
	if !gotStart.Equal(desired) || !gotReset || !gotChanged {
		t.Fatalf("expired weekly advance: got (start=%s reset=%v changed=%v), want (%s true true)", gotStart, gotReset, gotChanged, desired)
	}
}

func TestTappoParseVM2APIReset(t *testing.T) {
	now := time.Date(2026, 12, 17, 5, 30, 0, 0, time.UTC)

	if _, ok := tappoParseVM2APIReset("2026-12-17T05:10:00+00:00", TappoFiveHourWindow, now); ok {
		t.Fatalf("past reset must be rejected as future reset")
	}
	if got, ok := tappoParseVM2APIReset("2026-12-17T10:00:00+00:00", TappoFiveHourWindow, now); !ok || !got.Equal(time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("future reset parse: got (%s, %v)", got, ok)
	}
	if _, ok := tappoParseVM2APIReset("2026-12-20T00:00:00Z", TappoFiveHourWindow, now); ok {
		t.Fatalf("reset beyond period+24h must be rejected")
	}
	if _, ok := tappoParseVM2APIReset("", TappoFiveHourWindow, now); ok {
		t.Fatalf("empty reset must be rejected")
	}
	if got, ok := tappoParseVM2APIReset("2026-12-21T02:00:00+00:00", tappoWeeklyWindow, now); !ok || !got.Equal(time.Date(2026, 12, 21, 2, 0, 0, 0, time.UTC)) {
		t.Fatalf("weekly reset parse: got (%s, %v)", got, ok)
	}

	if got, ok := tappoParseVM2APIPastReset("2026-12-17T05:10:00+00:00", now); !ok || !got.Equal(time.Date(2026, 12, 17, 5, 10, 0, 0, time.UTC)) {
		t.Fatalf("recent past reset: got (%s, %v)", got, ok)
	}
	if _, ok := tappoParseVM2APIPastReset("2026-12-16T00:00:00+00:00", now); ok {
		t.Fatalf("past reset older than 12h must be rejected")
	}
	if _, ok := tappoParseVM2APIPastReset("2026-12-17T10:00:00+00:00", now); ok {
		t.Fatalf("future reset must not be treated as past")
	}
}

type tappoWindowSyncCall struct {
	kind       string
	id         int64
	newStart   time.Time
	resetUsage bool
}

type tappoWindowSyncFakeRepo struct {
	UserSubscriptionRepository
	rows  []TappoWindowSyncRow
	calls []tappoWindowSyncCall
}

func (f *tappoWindowSyncFakeRepo) TappoListWindowSyncSubscriptions(_ context.Context, groupIDs []int64) ([]TappoWindowSyncRow, error) {
	out := make([]TappoWindowSyncRow, 0, len(f.rows))
	for _, r := range f.rows {
		if slices.Contains(groupIDs, r.GroupID) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *tappoWindowSyncFakeRepo) TappoAdvanceSubscriptionFiveHourWindow(_ context.Context, id int64, expectedStart *time.Time, newStart time.Time, resetUsage bool) (bool, error) {
	for i := range f.rows {
		if f.rows[i].ID != id || !tappoWindowSyncSameTimePtr(f.rows[i].FiveHourWindowStart, expectedStart) {
			continue
		}
		t := newStart
		f.rows[i].FiveHourWindowStart = &t
		f.calls = append(f.calls, tappoWindowSyncCall{kind: "5h", id: id, newStart: newStart, resetUsage: resetUsage})
		return true, nil
	}
	return false, nil
}

func (f *tappoWindowSyncFakeRepo) TappoAdvanceSubscriptionWeeklyWindow(_ context.Context, id int64, expectedStart *time.Time, newStart time.Time, resetUsage bool) (bool, error) {
	for i := range f.rows {
		if f.rows[i].ID != id || !tappoWindowSyncSameTimePtr(f.rows[i].WeeklyWindowStart, expectedStart) {
			continue
		}
		t := newStart
		f.rows[i].WeeklyWindowStart = &t
		f.calls = append(f.calls, tappoWindowSyncCall{kind: "7d", id: id, newStart: newStart, resetUsage: resetUsage})
		return true, nil
	}
	return false, nil
}

func tappoWindowSyncSameTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func tappoWindowSyncTestServer(t *testing.T, reset5h, reset7d string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/panel/vms/vm-01" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("unexpected auth header %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"data": map[string]any{
				"vm": map[string]any{
					"reset_5h": reset5h,
					"reset_7d": reset7d,
				},
			},
		})
	}))
}

func TestSyncTappoVM2APIWindows(t *testing.T) {
	now := time.Now().UTC()
	reset5h := now.Add(2 * time.Hour).Truncate(time.Second)
	reset7d := now.Add(4 * 24 * time.Hour).Truncate(time.Second)
	desired5h := reset5h.Add(-TappoFiveHourWindow)
	desired7d := reset7d.Add(-tappoWeeklyWindow)

	srv := tappoWindowSyncTestServer(t, reset5h.Format(time.RFC3339), reset7d.Format(time.RFC3339))
	defer srv.Close()

	weeklyLater := desired7d.Add(time.Hour)              // 首次对齐：向后（提前结束）对齐，保留用量
	weeklyOldAnchor := desired7d.Add(-tappoWeeklyWindow) // 旧窗口已过期：前移并清零

	fake := &tappoWindowSyncFakeRepo{rows: []TappoWindowSyncRow{
		{ID: 1, UserID: 2, GroupID: 5, FiveHourWindowStart: nil, WeeklyWindowStart: &weeklyLater},
		{ID: 3, UserID: 4, GroupID: 5, FiveHourWindowStart: &desired5h, WeeklyWindowStart: &weeklyOldAnchor},
		{ID: 9, UserID: 9, GroupID: 9, FiveHourWindowStart: nil, WeeklyWindowStart: &weeklyLater}, // 不在目标分组
	}}
	svc := &SubscriptionService{userSubRepo: fake}
	cfg := tappoWindowSyncConfig{BaseURL: srv.URL, APIKey: "test-key", VMID: "vm-01", GroupIDs: []int64{5}}

	summary, err := svc.syncTappoVM2APIWindows(context.Background(), srv.Client(), cfg)
	if err != nil {
		t.Fatalf("sync failed: %v", err)
	}
	if summary == "" {
		t.Fatalf("expected non-empty summary")
	}

	if len(fake.calls) != 3 {
		t.Fatalf("expected 3 updates, got %d: %+v", len(fake.calls), fake.calls)
	}
	// 5h：订阅 1 起点为空 → 锚定到 vm2api 窗口起点；订阅 3 已对齐 → 不动。
	if c := fake.calls[0]; c.kind != "5h" || c.id != 1 || !c.newStart.Equal(desired5h) || c.resetUsage {
		t.Fatalf("unexpected first call: %+v (want 5h id=1 start=%s reset=false)", c, desired5h)
	}
	// 周：订阅 1 首次对齐，起点回退到 vm2api 窗口起点，保留用量。
	if c := fake.calls[1]; c.kind != "7d" || c.id != 1 || !c.newStart.Equal(desired7d) || c.resetUsage {
		t.Fatalf("unexpected second call: %+v (want 7d id=1 start=%s reset=false)", c, desired7d)
	}
	// 周：订阅 3 旧窗口已过期，前移并清零。
	if c := fake.calls[2]; c.kind != "7d" || c.id != 3 || !c.newStart.Equal(desired7d) || !c.resetUsage {
		t.Fatalf("unexpected third call: %+v (want 7d id=3 start=%s reset=true)", c, desired7d)
	}

	// 第二轮：已全部对齐，不应再产生写操作。
	fake.calls = nil
	summary, err = svc.syncTappoVM2APIWindows(context.Background(), srv.Client(), cfg)
	if err != nil {
		t.Fatalf("second sync failed: %v", err)
	}
	if len(fake.calls) != 0 || summary != "" {
		t.Fatalf("expected no-op on second sync, got calls=%+v summary=%q", fake.calls, summary)
	}
}

func TestSyncTappoVM2APIWindowsExpiresStaleFiveHourWindow(t *testing.T) {
	now := time.Now().UTC()
	pastReset5h := now.Add(-10 * time.Minute).Truncate(time.Second)
	reset7d := now.Add(3 * 24 * time.Hour).Truncate(time.Second)

	srv := tappoWindowSyncTestServer(t, pastReset5h.Format(time.RFC3339), reset7d.Format(time.RFC3339))
	defer srv.Close()

	staleStart := now.Add(-3 * time.Hour)   // 起点早于 reset_5h、但按 sub2api 看窗口还没结束（典型错位状态）
	freshStart := now.Add(-5 * time.Minute) // 晚于 reset_5h：属于重置后新开的窗口，不能误伤

	fake := &tappoWindowSyncFakeRepo{rows: []TappoWindowSyncRow{
		{ID: 1, UserID: 2, GroupID: 5, FiveHourWindowStart: &staleStart},
		{ID: 3, UserID: 4, GroupID: 5, FiveHourWindowStart: &freshStart},
	}}
	svc := &SubscriptionService{userSubRepo: fake}
	cfg := tappoWindowSyncConfig{BaseURL: srv.URL, APIKey: "test-key", VMID: "vm-01", GroupIDs: []int64{5}}

	summary, err := svc.syncTappoVM2APIWindows(context.Background(), srv.Client(), cfg)
	if err != nil {
		t.Fatalf("sync failed: %v", err)
	}
	if summary == "" {
		t.Fatalf("expected non-empty summary")
	}
	wantExpired := pastReset5h.Add(-TappoFiveHourWindow)
	if len(fake.calls) != 1 {
		t.Fatalf("expected 1 update, got %d: %+v", len(fake.calls), fake.calls)
	}
	if c := fake.calls[0]; c.kind != "5h" || c.id != 1 || !c.newStart.Equal(wantExpired) || !c.resetUsage {
		t.Fatalf("unexpected call: %+v (want 5h id=1 start=%s reset=true)", c, wantExpired)
	}

	// 再跑一轮：订阅 1 已过期、订阅 3 起点晚于 reset_5h，均不应再更新。
	fake.calls = nil
	if _, err := svc.syncTappoVM2APIWindows(context.Background(), srv.Client(), cfg); err != nil {
		t.Fatalf("second sync failed: %v", err)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("expected no-op on second sync, got calls=%+v", fake.calls)
	}
}

func TestLoadTappoWindowSyncConfigTargets(t *testing.T) {
	t.Setenv(tappoWindowSyncEnabledEnv, "true")
	t.Setenv(tappoWindowSyncBaseURLEnv, "http://100.107.20.95:8787/")
	t.Setenv(tappoWindowSyncAPIKeyEnv, "test-key")
	t.Setenv(tappoWindowSyncVMIDEnv, "vm-01")
	t.Setenv(tappoWindowSyncGroupIDsEnv, "5")
	t.Setenv(tappoWindowSyncExtraTargetsEnv, "vm-09:7")

	cfg, ok := loadTappoWindowSyncConfig()
	if !ok {
		t.Fatalf("expected config to load")
	}
	if cfg.BaseURL != "http://100.107.20.95:8787" || cfg.APIKey != "test-key" {
		t.Fatalf("unexpected base config: base=%q key_len=%d", cfg.BaseURL, len(cfg.APIKey))
	}
	if len(cfg.Targets) != 2 {
		t.Fatalf("expected 2 targets, got %+v", cfg.Targets)
	}
	if cfg.Targets[0].VMID != "vm-01" || !slices.Equal(cfg.Targets[0].GroupIDs, []int64{5}) {
		t.Fatalf("unexpected first target: %+v", cfg.Targets[0])
	}
	if cfg.Targets[1].VMID != "vm-09" || !slices.Equal(cfg.Targets[1].GroupIDs, []int64{7}) {
		t.Fatalf("unexpected second target: %+v", cfg.Targets[1])
	}
}

func TestLoadTappoWindowSyncConfigExtraTargetsMergeAndMalformed(t *testing.T) {
	t.Setenv(tappoWindowSyncEnabledEnv, "true")
	t.Setenv(tappoWindowSyncBaseURLEnv, "http://127.0.0.1:8787")
	t.Setenv(tappoWindowSyncAPIKeyEnv, "test-key")
	t.Setenv(tappoWindowSyncVMIDEnv, "vm-01")
	t.Setenv(tappoWindowSyncGroupIDsEnv, "5")
	t.Setenv(tappoWindowSyncExtraTargetsEnv, "vm-09:7,bad-entry,vm-09:8")

	cfg, ok := loadTappoWindowSyncConfig()
	if !ok {
		t.Fatalf("expected config to load")
	}
	if len(cfg.Targets) != 2 {
		t.Fatalf("expected malformed entries ignored and same VM merged, got %+v", cfg.Targets)
	}
	if cfg.Targets[1].VMID != "vm-09" || !slices.Equal(cfg.Targets[1].GroupIDs, []int64{7, 8}) {
		t.Fatalf("unexpected merged target: %+v", cfg.Targets[1])
	}
}
