package service

import (
	"context"
	"errors"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// tappo: 订阅个人周额度内的 Fable 子上限（统一口径）。
//
// 个人周限额（groups.weekly_limit_usd，原生功能）继续约束全部模型；
// 本文件只增加一个子上限：周窗口内 Fable 家族（Fable / Mythos）用量超过
// groups.weekly_fable_limit_usd 时，只拦截 Fable 请求，不影响其他模型。
// 用量字段 user_subscriptions.weekly_fable_usage_usd 由计费流水累加，随周窗口重置清零。

const tappoWeeklyWindow = 7 * 24 * time.Hour

// ErrFableWeeklyLimitExceeded 表示订阅的个人 Fable 周子上限已用尽。
var ErrFableWeeklyLimitExceeded = infraerrors.TooManyRequests("FABLE_WEEKLY_LIMIT_EXCEEDED", "Fable weekly usage limit exceeded")

// fableWeeklyLimitStore 由 repository 的订阅仓储通过原生 SQL 实现（不改 ent schema）。
type fableWeeklyLimitStore interface {
	TappoGetFableWeeklyLimit(ctx context.Context, subscriptionID int64) (limitUSD float64, hasLimit bool, usageUSD float64, weekStart *time.Time, err error)
}

// tappoFableWeeklyLimitDecision 纯函数：返回是否超限以及当前周窗口结束时间（可为零值）。
func tappoFableWeeklyLimitDecision(usageUSD, limitUSD float64, weekStart *time.Time, now time.Time) (time.Time, bool) {
	if limitUSD <= 0 {
		return time.Time{}, false
	}
	if weekStart != nil {
		end := weekStart.Add(tappoWeeklyWindow)
		if !now.Before(end) {
			// 窗口已过期但订阅周重置还没跑：按新窗口 0 用量处理。
			return time.Time{}, false
		}
		if usageUSD >= limitUSD {
			return end, true
		}
		return time.Time{}, false
	}
	if usageUSD >= limitUSD {
		return time.Time{}, true
	}
	return time.Time{}, false
}

// CheckFableWeeklyLimit 在 Fable 请求准入前校验订阅的 Fable 周子上限。
// 非 Fable 请求直接放行；未配置上限时放行；读取失败按上游惯例 fail-open 并记日志。
func (s *BillingCacheService) CheckFableWeeklyLimit(ctx context.Context, sub *UserSubscription, model string) error {
	if s == nil || sub == nil || !IsFableQuotaModel(model) {
		return nil
	}
	store, ok := s.subRepo.(fableWeeklyLimitStore)
	if !ok {
		return nil
	}
	limitUSD, hasLimit, usageUSD, weekStart, err := store.TappoGetFableWeeklyLimit(ctx, sub.ID)
	if err != nil {
		if !errors.Is(err, ErrSubscriptionNotFound) {
			logger.LegacyPrintf("service.tappo_fable_limit", "Warning: load fable weekly limit failed subscription=%d: %v", sub.ID, err)
		}
		return nil
	}
	if !hasLimit {
		return nil
	}
	resetAt, exceeded := tappoFableWeeklyLimitDecision(usageUSD, limitUSD, weekStart, time.Now())
	if !exceeded {
		return nil
	}
	if !resetAt.IsZero() {
		return withWindowResetsMetadata(ErrFableWeeklyLimitExceeded, resetAt)
	}
	return ErrFableWeeklyLimitExceeded
}

// SharedFiveHourWindow 是订阅级共享 5h 官方窗口的只读快照（来自 vm2api 面板）。
type SharedFiveHourWindow struct {
	Available       bool
	Status          string
	Utilization5h   float64 // 0..1，官方 5h 窗口利用率
	WindowCost5hUSD float64 // 官方 5h 窗口成本（美元）
	Reset5hAt       *time.Time
	UpdatedAt       time.Time
	Stale           bool // updated_at 超过阈值，视为待确认

	// 个人在当前官方 5h 窗口内的用量与占比（只读估算，不参与限额）。
	PersonalUsageAvailable bool    // false 表示窗口边界缺失/已过期，无法计算
	PersonalCostUSD        float64 // 个人本窗 actual_cost 合计
	PersonalSharePct       float64 // 占共享窗口成本百分比（0..100）
	PersonalOfficialPct    float64 // 按整槽官方利用率折算的个人官方额度占比（0..100）
}

// IsStaleAt reports whether the shared snapshot is older than maxAge at now.
func (w *SharedFiveHourWindow) IsStaleAt(now time.Time, maxAge time.Duration) bool {
	if w == nil || w.UpdatedAt.IsZero() {
		return true
	}
	return now.Sub(w.UpdatedAt) > maxAge
}
