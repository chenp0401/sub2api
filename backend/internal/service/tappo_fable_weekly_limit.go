package service

import (
	"context"
	"errors"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// tappo: 订阅分组 Fable 模型专属周限额。
//
// Claude Max 的 Fable 模型走独立的 7d_oi 周桶。本限额按订阅（user_subscription）
// 单独累计 Fable 模型用量，并复用已有的 weekly_window_start 窗口（由 vm2api
// reset_7d 同步锚定）。只有请求模型属于 Fable 家族时才在准入阶段校验并可能拒绝；
// 普通 Claude 模型不受影响。

var ErrFableWeeklyLimitExceeded = infraerrors.TooManyRequests("FABLE_WEEKLY_LIMIT_EXCEEDED", "Fable weekly usage limit exceeded")

// tappoFableWeeklyLimitStore 由 repository 的订阅仓储实现；单独定义避免改动上游大接口。
type tappoFableWeeklyLimitStore interface {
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
			// 窗口已过期但订阅周重置还没跑（窗口维护在准入前执行，通常不会走到这里）：按新窗口 0 处理。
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

// CheckTappoFableWeeklyLimit 在 Fable 请求准入前检查该订阅的 Fable 专属周限额。
// 非 Fable 请求直接放行；未配置限额或读取失败时 fail-open（不影响正常转发）。
func (s *BillingCacheService) CheckTappoFableWeeklyLimit(ctx context.Context, sub *UserSubscription, model string) error {
	if s == nil || sub == nil || !isAnthropicFableModel(model) {
		return nil
	}
	store, ok := s.subRepo.(tappoFableWeeklyLimitStore)
	if !ok {
		if TappoPersonalTotals(sub.GroupID) {
			return ErrBillingServiceUnavailable
		}
		return nil
	}
	limitUSD, hasLimit, usageUSD, weekStart, err := store.TappoGetFableWeeklyLimit(ctx, sub.ID)
	if err != nil {
		if TappoPersonalTotals(sub.GroupID) {
			return ErrBillingServiceUnavailable.WithCause(err)
		}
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

// tappo: 订阅分组 Fable 模型专属 5 小时限额。
// 与 7d 限额同语义，但窗口复用 five_hour_window_start（5 小时滚动）；只有 Fable 家族请求校验，
// 未配置限额（NULL/<=0）时 fail-open。非 Fable 池的额度 = 总量 − Fable 池（展示层计算）。

var ErrFableFiveHourLimitExceeded = infraerrors.TooManyRequests("FABLE_FIVE_HOUR_LIMIT_EXCEEDED", "Fable five-hour usage limit exceeded")

// tappoFableFiveHourLimitStore 由 repository 的订阅仓储实现。
type tappoFableFiveHourLimitStore interface {
	TappoGetFableFiveHourLimit(ctx context.Context, subscriptionID int64) (limitUSD float64, hasLimit bool, usageUSD float64, windowStart *time.Time, err error)
}

// tappoFableFiveHourLimitDecision 纯函数：返回是否超限以及当前 5h 窗口结束时间（窗口未开始/已结束视为 0 用量）。
func tappoFableFiveHourLimitDecision(usageUSD, limitUSD float64, windowStart *time.Time, now time.Time) (time.Time, bool) {
	if limitUSD <= 0 {
		return time.Time{}, false
	}
	end, ok := tappoFiveHourWindowEnd(windowStart, now)
	if !ok {
		return time.Time{}, false
	}
	if usageUSD >= limitUSD {
		return end, true
	}
	return time.Time{}, false
}

// CheckTappoFableFiveHourLimit 在 Fable 请求准入前检查该订阅的 Fable 专属 5 小时限额。
// 非 Fable 请求直接放行；未配置限额或读取失败时 fail-open（不影响正常转发）。
func (s *BillingCacheService) CheckTappoFableFiveHourLimit(ctx context.Context, sub *UserSubscription, model string) error {
	if s == nil || sub == nil || !isAnthropicFableModel(model) {
		return nil
	}
	if TappoPersonalTotals(sub.GroupID) {
		return nil // The personal 5h limit already covers every model.
	}
	store, ok := s.subRepo.(tappoFableFiveHourLimitStore)
	if !ok {
		return nil
	}
	limitUSD, hasLimit, usageUSD, windowStart, err := store.TappoGetFableFiveHourLimit(ctx, sub.ID)
	if err != nil {
		if !errors.Is(err, ErrSubscriptionNotFound) {
			logger.LegacyPrintf("service.tappo_fable_five_hour_limit", "Warning: load fable five-hour limit failed subscription=%d: %v", sub.ID, err)
		}
		return nil
	}
	if !hasLimit {
		return nil
	}
	resetAt, exceeded := tappoFableFiveHourLimitDecision(usageUSD, limitUSD, windowStart, time.Now())
	if !exceeded {
		return nil
	}
	if !resetAt.IsZero() {
		return withWindowResetsMetadata(ErrFableFiveHourLimitExceeded, resetAt)
	}
	return ErrFableFiveHourLimitExceeded
}

// tappoFableUsageFiller 由 repository 的订阅仓储实现：批量填充 Fable 池展示字段（仅展示，不参与准入）。
type tappoFableUsageFiller interface {
	TappoFillFableUsage(ctx context.Context, subs []*UserSubscription) error
}

// TappoFillFableUsage 为订阅列表/详情补齐 Fable 池用量与分组 Fable 限额（读失败时静默保持零值）。
func (s *BillingCacheService) TappoFillFableUsage(ctx context.Context, subs []*UserSubscription) {
	if s == nil {
		return
	}
	filler, ok := s.subRepo.(tappoFableUsageFiller)
	if !ok {
		return
	}
	if err := filler.TappoFillFableUsage(ctx, subs); err != nil {
		logger.LegacyPrintf("service.tappo_fable_five_hour_limit", "Warning: fill fable usage failed: %v", err)
	}
}
