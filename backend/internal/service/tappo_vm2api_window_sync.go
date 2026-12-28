package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// tappo: vm2api 官方窗口同步（Wei-Shaw v0.2.33 最小补丁版）。
//
// 职责：
//  1. 把分组订阅的 weekly_window_start 对齐到 vm2api 面板的 reset_7d - 7d；
//     周窗口过期或官方周用量清零（重置卡/自然轮转，util_7d 从 >=1% 掉回 0）时
//     清零 weekly_usage_usd / weekly_fable_usage_usd；
//  2. 把每个分组的共享 5h 官方窗口快照（利用率、窗口成本、状态、reset_5h）写入
//     tappo_group_shared_window，供用户订阅页只读展示。
//
// 不再维护订阅级 5h 个人限额/个人 5h 用量；5h 完全由上游整槽共享闸控制。
// 环境变量沿用 TAPPO_VM2API_WINDOW_SYNC_*（默认关闭）。

const (
	tappoWeeklyWindowLength = 7 * 24 * time.Hour

	tappoWindowSyncTolerance       = 2 * time.Second
	tappoWindowSyncDefaultInterval = 60 * time.Second
	tappoWindowSyncMinInterval     = 10 * time.Second
	tappoWindowSyncMaxInterval     = 3600 * time.Second

	tappoWindowSyncEnabledEnv      = "TAPPO_VM2API_WINDOW_SYNC_ENABLED"
	tappoWindowSyncBaseURLEnv      = "TAPPO_VM2API_WINDOW_SYNC_BASE_URL"
	tappoWindowSyncAPIKeyEnv       = "TAPPO_VM2API_WINDOW_SYNC_API_KEY"
	tappoWindowSyncVMIDEnv         = "TAPPO_VM2API_WINDOW_SYNC_VM_ID"
	tappoWindowSyncGroupIDsEnv     = "TAPPO_VM2API_WINDOW_SYNC_GROUP_IDS"
	tappoWindowSyncExtraTargetsEnv = "TAPPO_VM2API_WINDOW_SYNC_EXTRA_TARGETS"
	tappoWindowSyncIntervalEnv     = "TAPPO_VM2API_WINDOW_SYNC_INTERVAL_SECONDS"

	tappoOfficialClearedPrevMinUtil = 0.01
)

type TappoWindowSyncRow struct {
	ID                int64
	UserID            int64
	GroupID           int64
	WeeklyWindowStart *time.Time
}

// tappoWindowSyncStore 由 repository 的订阅仓储额外实现（原生 SQL，不改上游大接口）。
type tappoWindowSyncStore interface {
	TappoListWindowSyncSubscriptions(ctx context.Context, groupIDs []int64) ([]TappoWindowSyncRow, error)
	TappoAdvanceSubscriptionWeeklyWindow(ctx context.Context, id int64, expectedStart *time.Time, newStart time.Time, resetUsage bool) (bool, error)
	TappoClearSubscriptionUsageForWindowSync(ctx context.Context, subscriptionID int64, weekly, weeklyFable bool) (bool, error)
	TappoGetWindowSyncState(ctx context.Context, vmID string) (TappoWindowSyncState, bool, error)
	TappoUpsertWindowSyncState(ctx context.Context, state TappoWindowSyncState) error
	TappoUpsertGroupSharedWindow(ctx context.Context, snap TappoGroupSharedWindow) error
}

// TappoWindowSyncState 每 VM 最近一次官方利用率快照（0..1，含 reset_7d），用于清零检测。
type TappoWindowSyncState struct {
	VMID     string
	Util5h   float64
	Util7d   float64
	Util7dOi float64
	Reset7d  *time.Time
}

// TappoGroupSharedWindow 每个分组的共享 5h 官方窗口只读快照。
type TappoGroupSharedWindow struct {
	GroupID         int64
	VMID            string
	Utilization5h   float64
	WindowCost5hUSD float64
	Status5h        string
	Reset5h         *time.Time
}

type tappoWindowSyncTarget struct {
	VMID     string
	GroupIDs []int64
}

type tappoWindowSyncConfig struct {
	BaseURL  string
	APIKey   string
	Targets  []tappoWindowSyncTarget
	Interval time.Duration
}

func tappoEnvBool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func parseTappoWindowSyncGroupIDs(raw string) ([]int64, bool) {
	var out []int64
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 {
			return nil, false
		}
		out = append(out, id)
	}
	return out, len(out) > 0
}

func appendTappoWindowSyncTarget(targets []tappoWindowSyncTarget, vmid string, groupIDs []int64) []tappoWindowSyncTarget {
	for i := range targets {
		if targets[i].VMID != vmid {
			continue
		}
		for _, id := range groupIDs {
			found := false
			for _, existing := range targets[i].GroupIDs {
				if existing == id {
					found = true
					break
				}
			}
			if !found {
				targets[i].GroupIDs = append(targets[i].GroupIDs, id)
			}
		}
		return targets
	}
	return append(targets, tappoWindowSyncTarget{VMID: vmid, GroupIDs: groupIDs})
}

func loadTappoWindowSyncConfig() (tappoWindowSyncConfig, bool) {
	if !tappoEnvBool(tappoWindowSyncEnabledEnv) {
		return tappoWindowSyncConfig{}, false
	}
	cfg := tappoWindowSyncConfig{
		BaseURL:  strings.TrimRight(strings.TrimSpace(os.Getenv(tappoWindowSyncBaseURLEnv)), "/"),
		APIKey:   strings.TrimSpace(os.Getenv(tappoWindowSyncAPIKeyEnv)),
		Interval: tappoWindowSyncDefaultInterval,
	}
	vmid := strings.TrimSpace(os.Getenv(tappoWindowSyncVMIDEnv))
	if cfg.BaseURL == "" || cfg.APIKey == "" || vmid == "" {
		return tappoWindowSyncConfig{}, false
	}
	groupIDs, ok := parseTappoWindowSyncGroupIDs(os.Getenv(tappoWindowSyncGroupIDsEnv))
	if !ok {
		return tappoWindowSyncConfig{}, false
	}
	cfg.Targets = appendTappoWindowSyncTarget(nil, vmid, groupIDs)

	if raw := strings.TrimSpace(os.Getenv(tappoWindowSyncExtraTargetsEnv)); raw != "" {
		for _, entry := range strings.Split(raw, ",") {
			entry = strings.TrimSpace(entry)
			if entry == "" {
				continue
			}
			pair := strings.SplitN(entry, ":", 2)
			if len(pair) != 2 {
				logger.LegacyPrintf("service.tappo_window_sync", "Warning: ignore malformed extra target %q (want vm-id:group-id)", entry)
				continue
			}
			extraVMID := strings.TrimSpace(pair[0])
			groupPart := strings.NewReplacer("|", ",", "+", ",").Replace(pair[1])
			extraGroups, ok := parseTappoWindowSyncGroupIDs(groupPart)
			if extraVMID == "" || !ok {
				logger.LegacyPrintf("service.tappo_window_sync", "Warning: ignore malformed extra target %q (want vm-id:group-id)", entry)
				continue
			}
			cfg.Targets = appendTappoWindowSyncTarget(cfg.Targets, extraVMID, extraGroups)
		}
	}
	if raw := strings.TrimSpace(os.Getenv(tappoWindowSyncIntervalEnv)); raw != "" {
		if secs, err := strconv.Atoi(raw); err == nil {
			interval := time.Duration(secs) * time.Second
			if interval < tappoWindowSyncMinInterval {
				interval = tappoWindowSyncMinInterval
			}
			if interval > tappoWindowSyncMaxInterval {
				interval = tappoWindowSyncMaxInterval
			}
			cfg.Interval = interval
		}
	}
	return cfg, true
}

func tappoWindowSyncTargetsString(targets []tappoWindowSyncTarget) string {
	parts := make([]string, 0, len(targets))
	for _, t := range targets {
		parts = append(parts, fmt.Sprintf("%s:%v", t.VMID, t.GroupIDs))
	}
	return strings.Join(parts, ", ")
}

// startTappoVM2APIWindowSync 按环境变量配置启动同步协程（默认关闭）。
func (s *SubscriptionService) startTappoVM2APIWindowSync() {
	cfg, ok := loadTappoWindowSyncConfig()
	if !ok {
		return
	}
	if _, ok := s.userSubRepo.(tappoWindowSyncStore); !ok {
		logger.LegacyPrintf("service.tappo_window_sync", "Warning: subscription repository does not support vm2api window sync; sync disabled")
		return
	}
	logger.LegacyPrintf("service.tappo_window_sync", "vm2api window sync enabled: base=%s targets=%s interval=%s", cfg.BaseURL, tappoWindowSyncTargetsString(cfg.Targets), cfg.Interval)
	go s.runTappoVM2APIWindowSync(context.Background(), cfg)
}

type tappoWindowSyncErrState struct {
	err string
	at  time.Time
}

func (s *SubscriptionService) runTappoVM2APIWindowSync(ctx context.Context, cfg tappoWindowSyncConfig) {
	client := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			Proxy:                 nil,
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   5 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConnsPerHost:   2,
			ResponseHeaderTimeout: 25 * time.Second,
		},
	}
	interval := cfg.Interval
	if interval <= 0 {
		interval = tappoWindowSyncDefaultInterval
	}

	lastErrs := make(map[string]tappoWindowSyncErrState)
	runOnce := func() {
		if ctx.Err() != nil {
			return
		}
		vms, err := fetchTappoVM2APIPanelVMs(ctx, client, cfg)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			for _, target := range cfg.Targets {
				state := lastErrs[target.VMID]
				if err.Error() != state.err || time.Since(state.at) >= 10*time.Minute {
					logger.LegacyPrintf("service.tappo_window_sync", "Warning: vm2api window sync failed (vm=%s groups=%v): %v", target.VMID, target.GroupIDs, err)
					lastErrs[target.VMID] = tappoWindowSyncErrState{err: err.Error(), at: time.Now()}
				}
			}
			return
		}
		for _, target := range cfg.Targets {
			if ctx.Err() != nil {
				return
			}
			vm, ok := vms[target.VMID]
			if !ok {
				logger.LegacyPrintf("service.tappo_window_sync", "Warning: vm2api window sync failed (vm=%s groups=%v): vm missing in panel", target.VMID, target.GroupIDs)
				continue
			}
			summary, err := s.syncTappoVM2APIWindows(ctx, target, vm)
			if ctx.Err() != nil {
				return
			}
			state := lastErrs[target.VMID]
			if err != nil {
				if err.Error() != state.err || time.Since(state.at) >= 10*time.Minute {
					logger.LegacyPrintf("service.tappo_window_sync", "Warning: vm2api window sync failed (vm=%s groups=%v): %v", target.VMID, target.GroupIDs, err)
					lastErrs[target.VMID] = tappoWindowSyncErrState{err: err.Error(), at: time.Now()}
				}
				continue
			}
			if state.err != "" {
				logger.LegacyPrintf("service.tappo_window_sync", "vm2api window sync recovered (vm=%s)", target.VMID)
				delete(lastErrs, target.VMID)
			}
			if summary != "" {
				logger.LegacyPrintf("service.tappo_window_sync", "%s", summary)
			}
		}
	}

	runOnce()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runOnce()
		}
	}
}

type tappoPanelVM struct {
	ID          string
	Reset5h     string
	Reset7d     string
	Util5h      *float64
	Util7d      *float64
	Util7dOi    *float64
	Window5hCost *float64
	Status5h    string
}

func fetchTappoVM2APIPanelVMs(ctx context.Context, client *http.Client, cfg tappoWindowSyncConfig) (map[string]tappoPanelVM, error) {
	endpoint := cfg.BaseURL + "/api/panel/vms"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return nil, fmt.Errorf("vm2api panel HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	var envelope struct {
		OK   *bool           `json:"ok"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("decode vm2api panel response: %w", err)
	}
	if envelope.OK != nil && !*envelope.OK {
		return nil, errors.New("vm2api panel response ok=false")
	}
	rawItems := envelope.Data
	if len(rawItems) > 0 {
		// data 可能是 {"items":[...]} / {"vms":[...]} / {"slots":[...]} 或直接数组
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(rawItems, &obj); err == nil {
			for _, key := range []string{"items", "vms", "slots"} {
				if v, ok := obj[key]; ok && len(v) > 0 {
					rawItems = v
					break
				}
			}
		}
	}
	var items []struct {
		ID           string   `json:"id"`
		Reset5h      string   `json:"reset_5h"`
		Reset7d      string   `json:"reset_7d"`
		Util5h       *float64 `json:"utilization_5h"`
		Util7d       *float64 `json:"utilization_7d"`
		Util7dOi     *float64 `json:"utilization_7d_oi"`
		Window5hCost *float64 `json:"window_5h_cost"`
		Status5h     any      `json:"status_5h"`
	}
	if err := json.Unmarshal(rawItems, &items); err != nil {
		return nil, fmt.Errorf("decode vm2api panel items: %w", err)
	}
	out := make(map[string]tappoPanelVM, len(items))
	for _, it := range items {
		if strings.TrimSpace(it.ID) == "" {
			continue
		}
		status := ""
		switch v := it.Status5h.(type) {
		case string:
			status = v
		}
		out[it.ID] = tappoPanelVM{
			ID:           it.ID,
			Reset5h:      it.Reset5h,
			Reset7d:      it.Reset7d,
			Util5h:       it.Util5h,
			Util7d:       it.Util7d,
			Util7dOi:     it.Util7dOi,
			Window5hCost: it.Window5hCost,
			Status5h:     status,
		}
	}
	return out, nil
}

// syncTappoVM2APIWindows 执行一个 vm→分组集合的同步；有实际更新/清零时返回摘要。
func (s *SubscriptionService) syncTappoVM2APIWindows(ctx context.Context, target tappoWindowSyncTarget, vm tappoPanelVM) (string, error) {
	now := time.Now().UTC()
	store, ok := s.userSubRepo.(tappoWindowSyncStore)
	if !ok {
		return "", errors.New("subscription repository does not support vm2api window sync")
	}
	if vm.Util5h == nil || vm.Util7d == nil {
		return "", errors.New("vm2api panel item missing utilization fields")
	}
	util7dOi := *vm.Util7d
	if vm.Util7dOi != nil {
		util7dOi = *vm.Util7dOi
	}
	curState := TappoWindowSyncState{
		VMID:     target.VMID,
		Util5h:   *vm.Util5h,
		Util7d:   *vm.Util7d,
		Util7dOi: util7dOi,
	}
	reset7d, hasReset7d := tappoParseVM2APIReset(vm.Reset7d, tappoWeeklyWindowLength, now)
	if hasReset7d {
		t := reset7d
		curState.Reset7d = &t
	}

	prevState, hasPrev, err := store.TappoGetWindowSyncState(ctx, target.VMID)
	if err != nil {
		logger.LegacyPrintf("service.tappo_window_sync", "Warning: load window sync state (vm=%s) failed: %v", target.VMID, err)
		hasPrev = false
	}
	clearWeekly, clearFable := false, false
	if hasPrev {
		clearWeekly = prevState.Util7d >= tappoOfficialClearedPrevMinUtil && curState.Util7d == 0
		clearFable = prevState.Util7dOi >= tappoOfficialClearedPrevMinUtil && curState.Util7dOi == 0
		if clearWeekly {
			clearFable = true
		}
	}

	rows, err := store.TappoListWindowSyncSubscriptions(ctx, target.GroupIDs)
	if err != nil {
		return "", fmt.Errorf("list subscriptions: %w", err)
	}

	var (
		changedWeekly  int
		clearedWeekly  int
		clearedFable   int
	)
	for _, row := range rows {
		rowChanged := false
		if clearWeekly || clearFable {
			updated, err := store.TappoClearSubscriptionUsageForWindowSync(ctx, row.ID, clearWeekly, clearFable)
			if err != nil {
				return "", fmt.Errorf("clear official-reset usage for subscription %d: %w", row.ID, err)
			}
			if updated {
				rowChanged = true
				if clearWeekly {
					clearedWeekly++
				} else {
					clearedFable++
				}
			}
		}
		if hasReset7d {
			newStart, resetUsage, changed := tappoAlignSubscriptionWindow(row.WeeklyWindowStart, now, reset7d, tappoWeeklyWindowLength)
			if changed {
				updated, err := store.TappoAdvanceSubscriptionWeeklyWindow(ctx, row.ID, row.WeeklyWindowStart, newStart, resetUsage)
				if err != nil {
					return "", fmt.Errorf("update weekly window for subscription %d: %w", row.ID, err)
				}
				if updated {
					rowChanged = true
					changedWeekly++
				}
			}
		}
		if rowChanged {
			s.invalidateSubscriptionCaches(row.UserID, row.GroupID)
		}
	}

	// 共享 5h 快照（每个目标分组一行）；按官方 reset_5h 与窗口成本展示。
	var reset5hAt *time.Time
	if t, ok := tappoParseResetTimestamp(vm.Reset5h); ok {
		reset5hAt = &t
	}
	cost5h := 0.0
	if vm.Window5hCost != nil {
		cost5h = *vm.Window5hCost
	}
	for _, gid := range target.GroupIDs {
		if err := store.TappoUpsertGroupSharedWindow(ctx, TappoGroupSharedWindow{
			GroupID:         gid,
			VMID:            target.VMID,
			Utilization5h:   *vm.Util5h,
			WindowCost5hUSD: cost5h,
			Status5h:        vm.Status5h,
			Reset5h:         reset5hAt,
		}); err != nil {
			return "", fmt.Errorf("upsert shared 5h snapshot for group %d: %w", gid, err)
		}
	}

	if !hasPrev || tappoWindowSyncStateChanged(prevState, curState) {
		if err := store.TappoUpsertWindowSyncState(ctx, curState); err != nil {
			logger.LegacyPrintf("service.tappo_window_sync", "Warning: persist window sync state (vm=%s) failed: %v", target.VMID, err)
		}
	}

	if changedWeekly == 0 && clearedWeekly == 0 && clearedFable == 0 {
		return "", nil
	}
	summary := fmt.Sprintf("vm2api window sync applied (vm=%s groups=%v): updated weekly=%d", target.VMID, target.GroupIDs, changedWeekly)
	if clearedWeekly > 0 || clearedFable > 0 {
		summary += fmt.Sprintf("; official-reset cleared weekly=%d fableWeekly=%d", clearedWeekly, clearedFable)
	}
	return summary, nil
}

// tappoAlignSubscriptionWindow 计算订阅窗口起点如何对齐到官方窗口起点（周窗口）。
func tappoAlignSubscriptionWindow(cur *time.Time, now, reset time.Time, period time.Duration) (time.Time, bool, bool) {
	desired := reset.Add(-period)
	if cur == nil {
		return desired, false, true
	}
	diff := desired.Sub(*cur)
	if diff >= -tappoWindowSyncTolerance && diff <= tappoWindowSyncTolerance {
		return *cur, false, false
	}
	if diff > 0 {
		oldEnd := cur.Add(period)
		if !now.Before(oldEnd) || diff > period/2 {
			return desired, true, true
		}
		return desired, false, true
	}
	return desired, false, true
}

func tappoParseResetTimestamp(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}, false
	}
	return t.UTC(), true
}

func tappoParseVM2APIReset(raw string, period time.Duration, now time.Time) (time.Time, bool) {
	t, ok := tappoParseResetTimestamp(raw)
	if !ok {
		return time.Time{}, false
	}
	if !t.After(now.Add(5 * time.Second)) {
		return time.Time{}, false
	}
	if t.Sub(now) > period+24*time.Hour {
		return time.Time{}, false
	}
	return t, true
}

func tappoWindowSyncStateChanged(prev, cur TappoWindowSyncState) bool {
	if prev.Util5h != cur.Util5h || prev.Util7d != cur.Util7d || prev.Util7dOi != cur.Util7dOi {
		return true
	}
	if prev.Reset7d == nil || cur.Reset7d == nil {
		return (prev.Reset7d == nil) != (cur.Reset7d == nil)
	}
	return !prev.Reset7d.Equal(*cur.Reset7d)
}
