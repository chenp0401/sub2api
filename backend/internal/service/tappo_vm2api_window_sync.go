package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// tappo: 把订阅的 5 小时 / 7 天用量窗口锚定到 vm2api 面板上报的账号级重置时间。
//
// 背景：同一个 Claude Max 账号（例如 vm-01）的 5h / 7d 窗口由 Claude 按账号维度滚动，
// vm2api 会把当前窗口的重置时刻通过面板的 data.vm.reset_5h / reset_7d 暴露出来；
// 而 sub2api 默认按「订阅激活 / 首次计费」起算固定窗口，两边的重置时刻会对不上。
// 开启本同步后，后台协程按固定间隔轮询 vm2api 面板：
//
//	GET {base}/api/panel/vms/{vmID}  ->  data.vm.reset_5h / data.vm.reset_7d
//
// 并把目标分组下活跃订阅的 five_hour_window_start / weekly_window_start 对齐到
// 「reset - 窗口长度」（即窗口结束时间 == vm2api 的重置时间）。
//
// 对齐规则（只接受合法的重置时间；reset 必须落在未来才做常规对齐，避免用陈旧值回退窗口）：
//   - desired = reset - period
//   - 订阅窗口起点与 desired 相差在容差内：不动
//   - desired > 起点：窗口前移；若旧窗口已过期、或前移超过半个周期（说明中间发生过重置），
//     同时清零窗口用量（新窗口从 desired 起算）；否则只移动起点、保留已记录用量
//   - desired < 起点：窗口后移（提前结束），保留已记录用量（偏保守，不会多放额度）
//   - 5h 额外做「过期归位」：reset_5h 已经落到过去、而订阅侧 5h 窗口按自己的起点看还没结束
//     （首次对齐前 / 异常状态）时，把起点设为 reset_5h - 5h 并清零用量。该操作天然只生效一次：
//     归位后窗口即过期，之后新开的窗口起点必然晚于 reset_5h，不再满足条件。
//
// tappo: 官方用量清零检测（重置卡）：面板还上报 utilization_5h / utilization_7d / utilization_7d_oi
// （0..1 的官方桶利用率）。每轮把快照持久化到 tappo_vm2api_window_sync_state，下一轮比较：
// 任一周桶利用率从 ≥1% 掉回 0（重置卡 redeem 会立即清 five_hour / seven_day / seven_day_oi，
// 但 reset_7d 不变；官方周窗口自然轮转也会归零）时，把该分组订阅对应的周 / 周 Fable / 5 小时
// 用量清零（窗口起点不动，后续对齐逻辑幂等）。基线 <1% 的面板显示本来就是 0，不参与比较，
// 避免把小额用量误清零。
//
// 未配置环境变量时完全不启动协程，不影响上游默认行为。

const (
	// tappoWeeklyWindow 是 7 天用量窗口的长度。
	tappoWeeklyWindow = 7 * 24 * time.Hour

	// tappoWindowSyncTolerance 是判定「起点已对齐」的时间容差：
	// vm2api 的重置时间是秒级精度，sub2api 的窗口起点是微秒级，两者天然有 <1s 的误差。
	tappoWindowSyncTolerance = 2 * time.Second

	tappoWindowSyncDefaultInterval = 60 * time.Second
	tappoWindowSyncMinInterval     = 10 * time.Second
	tappoWindowSyncMaxInterval     = 3600 * time.Second
)

const (
	tappoWindowSyncEnabledEnv      = "TAPPO_VM2API_WINDOW_SYNC_ENABLED"
	tappoWindowSyncBaseURLEnv      = "TAPPO_VM2API_WINDOW_SYNC_BASE_URL"
	tappoWindowSyncAPIKeyEnv       = "TAPPO_VM2API_WINDOW_SYNC_API_KEY"
	tappoWindowSyncVMIDEnv         = "TAPPO_VM2API_WINDOW_SYNC_VM_ID"
	tappoWindowSyncGroupIDsEnv     = "TAPPO_VM2API_WINDOW_SYNC_GROUP_IDS"
	tappoWindowSyncExtraTargetsEnv = "TAPPO_VM2API_WINDOW_SYNC_EXTRA_TARGETS"
	tappoWindowSyncIntervalEnv     = "TAPPO_VM2API_WINDOW_SYNC_INTERVAL_SECONDS"
)

// TappoWindowSyncRow 是窗口同步需要的最小订阅快照（由仓储层查询后交给 service）。
type TappoWindowSyncRow struct {
	ID                  int64
	UserID              int64
	GroupID             int64
	FiveHourWindowStart *time.Time
	WeeklyWindowStart   *time.Time
}

// tappoWindowSyncStore 由 repository 的订阅仓储额外实现。
// 单独定义而不加进 UserSubscriptionRepository，避免改动上游接口后要同步修改所有测试桩。
type tappoWindowSyncStore interface {
	TappoListWindowSyncSubscriptions(ctx context.Context, groupIDs []int64) ([]TappoWindowSyncRow, error)
	// TappoAdvanceSubscriptionFiveHourWindow 以 expectedStart 做乐观锁更新 5h 窗口起点；
	// resetUsage 为 true 时同时清零 five_hour_usage_usd。返回是否实际更新了一行。
	TappoAdvanceSubscriptionFiveHourWindow(ctx context.Context, id int64, expectedStart *time.Time, newStart time.Time, resetUsage bool) (bool, error)
	// TappoAdvanceSubscriptionWeeklyWindow 以 expectedStart 做乐观锁更新周窗口起点；
	// resetUsage 为 true 时同时清零 weekly_usage_usd。返回是否实际更新了一行。
	TappoAdvanceSubscriptionWeeklyWindow(ctx context.Context, id int64, expectedStart *time.Time, newStart time.Time, resetUsage bool) (bool, error)
}

type tappoWindowSyncConfig struct {
	BaseURL  string
	APIKey   string
	VMID     string
	GroupIDs []int64
	Interval time.Duration
}

// tappoWindowSyncTarget 表示一个 vm2api 槽位及其需要对齐的 sub2api 分组。
type tappoWindowSyncTarget struct {
	VMID     string
	GroupIDs []int64
}

// tappoWindowSyncTargetsConfig 是协程级配置：同一组 API 凭据下可配置多个 vm→分组映射。
type tappoWindowSyncTargetsConfig struct {
	BaseURL  string
	APIKey   string
	Targets  []tappoWindowSyncTarget
	Interval time.Duration
}

type tappoVM2APIWindowResets struct {
	Reset5h string
	Reset7d string
	// 官方利用率快照（0..1）：用于识别「重置卡」等官方用量清零事件。
	// 面板未上报这些字段时 HasUtil 为 false，跳过清零检测（兼容旧面板/测试桩）。
	HasUtil  bool
	Util5h   float64
	Util7d   float64
	Util7dOi float64
}

// tappoWindowSyncStateStore 由 repository 的订阅仓储实现：持久化每 VM 最近一次观察到的
// 官方利用率快照，使重置卡清零检测在进程重启后仍能工作。
type tappoWindowSyncStateStore interface {
	TappoGetWindowSyncState(ctx context.Context, vmID string) (TappoWindowSyncState, bool, error)
	TappoUpsertWindowSyncState(ctx context.Context, state TappoWindowSyncState) error
}

// tappoWindowSyncUsageResetter 由 repository 的订阅仓储实现：按官方清零事件清掉订阅对应
// 用量字段（窗口起点保持不变）。
type tappoWindowSyncUsageResetter interface {
	TappoClearSubscriptionUsageForWindowSync(ctx context.Context, subscriptionID int64, weekly, weeklyFable, fiveHour bool) (bool, error)
}

// TappoWindowSyncState 是每 VM 最近一次官方利用率快照（0..1，含 reset_7d）。
type TappoWindowSyncState struct {
	VMID     string
	Util5h   float64
	Util7d   float64
	Util7dOi float64
	Reset7d  *time.Time
}

// tappoOfficialClearedPrevMinUtil 是判定「官方用量被清零」前一次快照的最小利用率（1%）。
// 官方利用率按 1% 步进取整，低于 1% 的用量本来就显示为 0，无法也不需要通过清零检测处理。
const tappoOfficialClearedPrevMinUtil = 0.01

// tappoDetectOfficialUsageCleared 比较前后两次官方利用率快照，判断哪些窗口的官方用量
// 被清回 0（重置卡 redeem 会立即清 five_hour / seven_day / seven_day_oi，但 reset_7d /
// reset_5h 可能不变；官方周窗口自然轮转也会让利用率归零，同样应当清零订阅用量）。
func tappoDetectOfficialUsageCleared(prev, cur TappoWindowSyncState) (weekly, weeklyFable, fiveHour bool) {
	weekly = prev.Util7d >= tappoOfficialClearedPrevMinUtil && cur.Util7d == 0
	weeklyFable = prev.Util7dOi >= tappoOfficialClearedPrevMinUtil && cur.Util7dOi == 0
	fiveHour = prev.Util5h >= tappoOfficialClearedPrevMinUtil && cur.Util5h == 0
	return weekly, weeklyFable, fiveHour
}

// tappoWindowSyncStateChanged 判断两次官方利用率快照是否需要落库（浮点按原值比较即可，面板值稳定）。
func tappoWindowSyncStateChanged(prev, cur TappoWindowSyncState) bool {
	if prev.Util5h != cur.Util5h || prev.Util7d != cur.Util7d || prev.Util7dOi != cur.Util7dOi {
		return true
	}
	if prev.Reset7d == nil || cur.Reset7d == nil {
		return (prev.Reset7d == nil) != (cur.Reset7d == nil)
	}
	return !prev.Reset7d.Equal(*cur.Reset7d)
}

func tappoEnvBool(name string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(name))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// parseTappoWindowSyncGroupIDs 解析逗号分隔的分组 id 列表。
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

// appendTappoWindowSyncTarget 合并同一 VM 的分组集合，避免重复同步同一订阅。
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

// loadTappoWindowSyncConfig 从环境变量读取同步配置；任一必填项缺失则视为未开启。
// 主映射仍用 VM_ID + GROUP_IDS；额外映射用 EXTRA_TARGETS，格式 "vm-09:7,vm-10:8"（逗号分隔条目）。
func loadTappoWindowSyncConfig() (tappoWindowSyncTargetsConfig, bool) {
	if !tappoEnvBool(tappoWindowSyncEnabledEnv) {
		return tappoWindowSyncTargetsConfig{}, false
	}
	cfg := tappoWindowSyncTargetsConfig{
		BaseURL:  strings.TrimRight(strings.TrimSpace(os.Getenv(tappoWindowSyncBaseURLEnv)), "/"),
		APIKey:   strings.TrimSpace(os.Getenv(tappoWindowSyncAPIKeyEnv)),
		Interval: tappoWindowSyncDefaultInterval,
	}
	vmid := strings.TrimSpace(os.Getenv(tappoWindowSyncVMIDEnv))
	if cfg.BaseURL == "" || cfg.APIKey == "" || vmid == "" {
		return tappoWindowSyncTargetsConfig{}, false
	}
	groupIDs, ok := parseTappoWindowSyncGroupIDs(os.Getenv(tappoWindowSyncGroupIDsEnv))
	if !ok {
		return tappoWindowSyncTargetsConfig{}, false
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
			// group 部分支持 "7" 或 "7+8"/"7|8" 多分组写法。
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

// startTappoVM2APIWindowSync 按环境变量配置启动 vm2api 窗口锚定同步协程（默认关闭）。
func (s *SubscriptionService) startTappoVM2APIWindowSync() {
	cfg, ok := loadTappoWindowSyncConfig()
	if !ok {
		return
	}
	if _, ok := s.userSubRepo.(tappoWindowSyncStore); !ok {
		logger.LegacyPrintf("service.tappo_window_sync", "Warning: subscription repository does not support vm2api window sync; sync disabled")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.windowSyncCancel = cancel
	logger.LegacyPrintf("service.tappo_window_sync", "vm2api window sync enabled: base=%s targets=%s interval=%s", cfg.BaseURL, tappoWindowSyncTargetsString(cfg.Targets), cfg.Interval)
	go s.runTappoVM2APIWindowSync(ctx, cfg)
}

type tappoWindowSyncErrState struct {
	err string
	at  time.Time
}

func (s *SubscriptionService) runTappoVM2APIWindowSync(ctx context.Context, cfg tappoWindowSyncTargetsConfig) {
	client := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			Proxy:                 nil, // 直连 tailnet / 内网地址，不走环境代理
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
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	lastErrs := make(map[string]tappoWindowSyncErrState)
	for {
		for _, target := range cfg.Targets {
			if ctx.Err() != nil {
				return
			}
			single := tappoWindowSyncConfig{
				BaseURL:  cfg.BaseURL,
				APIKey:   cfg.APIKey,
				VMID:     target.VMID,
				GroupIDs: target.GroupIDs,
				Interval: cfg.Interval,
			}
			summary, err := s.syncTappoVM2APIWindows(ctx, client, single)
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
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// syncTappoVM2APIWindows 执行一轮同步；有实际更新时返回摘要，否则返回空串。
func (s *SubscriptionService) syncTappoVM2APIWindows(ctx context.Context, client *http.Client, cfg tappoWindowSyncConfig) (string, error) {
	now := time.Now().UTC()
	resets, err := fetchTappoVM2APIWindowResets(ctx, client, cfg)
	if err != nil {
		return "", err
	}

	reset5h, ok5 := tappoParseVM2APIReset(resets.Reset5h, TappoFiveHourWindow, now)
	reset7d, ok7 := tappoParseVM2APIReset(resets.Reset7d, tappoWeeklyWindow, now)
	past5h, past5hOK := tappoParseVM2APIPastReset(resets.Reset5h, now)
	// tappo: 官方利用率快照比较（识别重置卡/官方用量清零）单独于 reset 时间对齐：
	// 重置卡不会移动 reset_7d，清 5h 后 reset_5h 也可能为空，不能依赖 reset 合法才处理。
	hasUtilState := false
	var (
		prevState     TappoWindowSyncState
		hasPrevState  bool
		curState      TappoWindowSyncState
		stateStore    tappoWindowSyncStateStore
		clearWeekly   bool
		clearFable    bool
		clearFiveHour bool
	)
	if resets.HasUtil {
		if store, ok := s.userSubRepo.(tappoWindowSyncStateStore); ok {
			curState = TappoWindowSyncState{
				VMID:     cfg.VMID,
				Util5h:   resets.Util5h,
				Util7d:   resets.Util7d,
				Util7dOi: resets.Util7dOi,
			}
			if reset7dRaw, ok := tappoParseResetTimestamp(resets.Reset7d); ok {
				curState.Reset7d = &reset7dRaw
			}
			prev, found, err := store.TappoGetWindowSyncState(ctx, cfg.VMID)
			if err != nil {
				logger.LegacyPrintf("service.tappo_window_sync", "Warning: load window sync state (vm=%s) failed: %v", cfg.VMID, err)
			} else {
				stateStore = store
				hasUtilState = true
				prevState = prev
				hasPrevState = found
				if found {
					clearWeekly, clearFable, clearFiveHour = tappoDetectOfficialUsageCleared(prevState, curState)
				}
			}
		}
	}
	if !ok5 && !ok7 && !past5hOK && !(resets.HasUtil && hasUtilState) {
		return "", nil
	}

	store, ok := s.userSubRepo.(tappoWindowSyncStore)
	if !ok {
		return "", errors.New("subscription repository does not support vm2api window sync")
	}
	rows, err := store.TappoListWindowSyncSubscriptions(ctx, cfg.GroupIDs)
	if err != nil {
		return "", fmt.Errorf("list subscriptions: %w", err)
	}

	expired5hStart := past5h.Add(-TappoFiveHourWindow)
	var (
		changed5h       int
		changed7d       int
		expired5hCount  int
		clearedWeekly   int
		clearedFable    int
		clearedFiveHour int
	)
	for _, row := range rows {
		rowChanged := false

		// 官方用量被清零（重置卡或周窗口自然重置）：先把订阅对应用量归零。
		// 窗口起点保持不变，后续对齐逻辑照常跑（幂等）。
		if clearWeekly || clearFable || clearFiveHour {
			if resetter, ok := s.userSubRepo.(tappoWindowSyncUsageResetter); ok {
				updated, err := resetter.TappoClearSubscriptionUsageForWindowSync(ctx, row.ID, clearWeekly, clearFable, clearFiveHour)
				if err != nil {
					return "", fmt.Errorf("clear official-reset usage for subscription %d: %w", row.ID, err)
				}
				if updated {
					rowChanged = true
					if clearWeekly {
						clearedWeekly++
					}
					if clearFable {
						clearedFable++
					}
					if clearFiveHour {
						clearedFiveHour++
					}
				}
			}
		}

		if ok5 {
			newStart, resetUsage, changed := tappoAlignSubscriptionWindow(row.FiveHourWindowStart, now, reset5h, TappoFiveHourWindow)
			if changed {
				updated, err := store.TappoAdvanceSubscriptionFiveHourWindow(ctx, row.ID, row.FiveHourWindowStart, newStart, resetUsage)
				if err != nil {
					return "", fmt.Errorf("update 5h window for subscription %d: %w", row.ID, err)
				}
				if updated {
					rowChanged = true
					changed5h++
				}
			}
		} else if past5hOK && row.FiveHourWindowStart != nil {
			// 订阅侧 5h 窗口在 sub2api 看来还没结束（起点 + 5h > now），但起点早于 vm2api 的
			// reset_5h（该 reset 已经过去）→ 窗口实际已结束：归位为 reset_5h - 5h 并清零用量。
			// 归位后起点 + 5h == reset_5h <= now，不再满足条件，因此不会重复触发；
			// 之后新开的窗口起点必然晚于 reset_5h，同样不会被误伤。
			cur := *row.FiveHourWindowStart
			if now.Before(cur.Add(TappoFiveHourWindow)) && cur.Before(past5h) {
				updated, err := store.TappoAdvanceSubscriptionFiveHourWindow(ctx, row.ID, row.FiveHourWindowStart, expired5hStart, true)
				if err != nil {
					return "", fmt.Errorf("expire stale 5h window for subscription %d: %w", row.ID, err)
				}
				if updated {
					rowChanged = true
					changed5h++
					expired5hCount++
				}
			}
		}

		if ok7 && row.WeeklyWindowStart != nil {
			newStart, resetUsage, changed := tappoAlignSubscriptionWindow(row.WeeklyWindowStart, now, reset7d, tappoWeeklyWindow)
			if changed {
				updated, err := store.TappoAdvanceSubscriptionWeeklyWindow(ctx, row.ID, row.WeeklyWindowStart, newStart, resetUsage)
				if err != nil {
					return "", fmt.Errorf("update weekly window for subscription %d: %w", row.ID, err)
				}
				if updated {
					rowChanged = true
					changed7d++
				}
			}
		}

		if rowChanged {
			if err := s.invalidateSubscriptionCaches(row.UserID, row.GroupID); err != nil {
				logger.LegacyPrintf("service.tappo_window_sync", "Warning: invalidate caches for user=%d group=%d: %v", row.UserID, row.GroupID, err)
			}
		}
	}

	// 持久化本轮官方利用率快照（仅变化时写入），供下一轮比较检测官方清零事件。
	if hasUtilState {
		if !hasPrevState || tappoWindowSyncStateChanged(prevState, curState) {
			if err := stateStore.TappoUpsertWindowSyncState(ctx, curState); err != nil {
				logger.LegacyPrintf("service.tappo_window_sync", "Warning: persist window sync state (vm=%s) failed: %v", cfg.VMID, err)
			}
		}
	}

	if changed5h == 0 && changed7d == 0 && clearedWeekly == 0 && clearedFable == 0 && clearedFiveHour == 0 {
		return "", nil
	}
	parts := make([]string, 0, 4)
	if ok5 {
		parts = append(parts, "reset_5h="+reset5h.Format(time.RFC3339))
	}
	if ok7 {
		parts = append(parts, "reset_7d="+reset7d.Format(time.RFC3339))
	}
	summary := fmt.Sprintf("vm2api window sync applied (vm=%s groups=%v): %s; updated 5h=%d (expired=%d) weekly=%d",
		cfg.VMID, cfg.GroupIDs, strings.Join(parts, " "), changed5h, expired5hCount, changed7d)
	if clearedWeekly > 0 || clearedFable > 0 || clearedFiveHour > 0 {
		summary += fmt.Sprintf("; official-reset cleared weekly=%d fableWeekly=%d fiveHour=%d", clearedWeekly, clearedFable, clearedFiveHour)
	}
	return summary, nil
}

// tappoAlignSubscriptionWindow 计算订阅窗口起点如何对齐到 vm2api 的窗口起点。
// 入参 reset 必须是仍有效的窗口重置时刻（通常在未来）；返回新的窗口起点、
// 是否需要清零窗口用量，以及是否需要写库。
func tappoAlignSubscriptionWindow(cur *time.Time, now, reset time.Time, period time.Duration) (time.Time, bool, bool) {
	desired := reset.Add(-period)
	if cur == nil {
		// 窗口尚未开始（如 5h 首次计费前）：直接把起点锚定到 vm2api 当前窗口起点，用量保持不变。
		return desired, false, true
	}
	diff := desired.Sub(*cur)
	if diff >= -tappoWindowSyncTolerance && diff <= tappoWindowSyncTolerance {
		return *cur, false, false
	}
	if diff > 0 {
		// 新的窗口起点晚于订阅旧起点：旧窗口已过期、或前移超过半个周期（说明中间发生过重置）
		// 时清零用量；否则只是对齐误差，保留已记录用量。
		oldEnd := cur.Add(period)
		if !now.Before(oldEnd) || diff > period/2 {
			return desired, true, true
		}
		return desired, false, true
	}
	// desired 早于订阅起点：把窗口结束时间提前到 vm2api 的重置时刻，保留已记录用量。
	return desired, false, true
}

// tappoParseResetTimestamp 解析 vm2api 面板返回的 RFC3339 重置时间。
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

// tappoParseVM2APIReset 解析「仍在生效」的窗口重置时间：必须在未来，且不晚于 now + period + 24h
// （超出该范围的数值视为异常数据，跳过本轮，避免把窗口推到离谱的位置）。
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

// tappoParseVM2APIPastReset 解析「刚过去」的 5h 重置时间（仅在 now 之前 12 小时内才认为可信），
// 用于把订阅侧仍显示活跃、但实际已经结束的 5h 窗口归位。
func tappoParseVM2APIPastReset(raw string, now time.Time) (time.Time, bool) {
	t, ok := tappoParseResetTimestamp(raw)
	if !ok {
		return time.Time{}, false
	}
	if t.After(now) {
		return time.Time{}, false
	}
	if now.Sub(t) > 12*time.Hour {
		return time.Time{}, false
	}
	return t, true
}

type tappoVM2APIVMWindowPayload struct {
	OK   bool `json:"ok"`
	Data struct {
		VM struct {
			Reset5h string `json:"reset_5h"`
			Reset7d string `json:"reset_7d"`
			// 官方利用率快照（0..1）；字段缺失或为 null 时跳过清零检测。
			Util5h   *float64 `json:"utilization_5h"`
			Util7d   *float64 `json:"utilization_7d"`
			Util7dOi *float64 `json:"utilization_7d_oi"`
		} `json:"vm"`
	} `json:"data"`
}

// fetchTappoVM2APIWindowResets 读取 vm2api 面板中指定 VM 的 reset_5h / reset_7d。
// 面板接口：GET {base}/api/panel/vms/{vmID}，Authorization: Bearer <master key>。
func fetchTappoVM2APIWindowResets(ctx context.Context, client *http.Client, cfg tappoWindowSyncConfig) (tappoVM2APIWindowResets, error) {
	endpoint := cfg.BaseURL + "/api/panel/vms/" + url.PathEscape(cfg.VMID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return tappoVM2APIWindowResets{}, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return tappoVM2APIWindowResets{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return tappoVM2APIWindowResets{}, fmt.Errorf("vm2api panel HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return tappoVM2APIWindowResets{}, err
	}
	var payload tappoVM2APIVMWindowPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return tappoVM2APIWindowResets{}, fmt.Errorf("decode vm2api panel response: %w", err)
	}
	if !payload.OK {
		return tappoVM2APIWindowResets{}, errors.New("vm2api panel response ok=false")
	}
	out := tappoVM2APIWindowResets{
		Reset5h: payload.Data.VM.Reset5h,
		Reset7d: payload.Data.VM.Reset7d,
	}
	if payload.Data.VM.Util5h != nil && payload.Data.VM.Util7d != nil {
		out.HasUtil = true
		out.Util5h = *payload.Data.VM.Util5h
		out.Util7d = *payload.Data.VM.Util7d
		if payload.Data.VM.Util7dOi != nil {
			out.Util7dOi = *payload.Data.VM.Util7dOi
		} else {
			out.Util7dOi = out.Util7d
		}
	}
	return out, nil
}
