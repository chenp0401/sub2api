package service

import (
	"context"
	"errors"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
)

// tappo: 非 Fable 模型专属限额（总量池 − Fable 池）。
//
// 订阅额度按模型系列拆成 Fable 池 / 非 Fable 池展示（非 Fable = 总量 − Fable）。
// 此前准入阶段只校验 Fable 池，非 Fable 池仅是展示口径；本校验补上非 Fable 模型这一侧，
// 让页面展示与实际拦截一致（非 Fable 模型超限返回 429 + 窗口重置 Retry-After）。
// 窗口与限额语义同 Fable 校验：周窗口复用 weekly_window_start（vm2api reset_7d 锚定），
// 5 小时窗口复用 five_hour_window_start；仅非 Fable 请求校验，未配置限额或读取失败时 fail-open。

var ErrNonFableWeeklyLimitExceeded = infraerrors.TooManyRequests("NON_FABLE_WEEKLY_LIMIT_EXCEEDED", "non-Fable weekly usage limit exceeded")

var ErrNonFableFiveHourLimitExceeded = infraerrors.TooManyRequests("NON_FABLE_FIVE_HOUR_LIMIT_EXCEEDED", "non-Fable five-hour usage limit exceeded")

// tappoNonFableWeeklyLimitStore 由 repository 的订阅仓储实现；单独定义避免改动上游大接口。
type tappoNonFableWeeklyLimitStore interface {
	TappoGetNonFableWeeklyLimit(ctx context.Context, subscriptionID int64) (limitUSD float64, hasLimit bool, usageUSD float64, weekStart *time.Time, err error)
}

// tappoNonFableFiveHourLimitStore 由 repository 的订阅仓储实现。
type tappoNonFableFiveHourLimitStore interface {
	TappoGetNonFableFiveHourLimit(ctx context.Context, subscriptionID int64) (limitUSD float64, hasLimit bool, usageUSD float64, windowStart *time.Time, err error)
}

// tappoNonFableWeeklyLimitDecision 纯函数：返回是否超限以及当前周窗口结束时间（可为零值）。
// 与 Fable 周限额同语义：窗口已过期按新窗口 0 处理。
func tappoNonFableWeeklyLimitDecision(usageUSD, limitUSD float64, weekStart *time.Time, now time.Time) (time.Time, bool) {
	return tappoFableWeeklyLimitDecision(usageUSD, limitUSD, weekStart, now)
}

// tappoNonFableFiveHourLimitDecision 纯函数：返回是否超限以及当前 5h 窗口结束时间
// （窗口未开始/已结束视为 0 用量）。
func tappoNonFableFiveHourLimitDecision(usageUSD, limitUSD float64, windowStart *time.Time, now time.Time) (time.Time, bool) {
	return tappoFableFiveHourLimitDecision(usageUSD, limitUSD, windowStart, now)
}

// CheckTappoNonFableWeeklyLimit 在非 Fable 请求准入前检查非 Fable 周限额（总量周限额 − Fable 周限额）。
// Fable 请求直接放行（由 CheckTappoFableWeeklyLimit 负责）；读取失败时 fail-open。
func (s *BillingCacheService) CheckTappoNonFableWeeklyLimit(ctx context.Context, sub *UserSubscription, model string) error {
	if s == nil || sub == nil || TappoPersonalTotals(sub.GroupID) || isAnthropicFableModel(model) {
		return nil
	}
	store, ok := s.subRepo.(tappoNonFableWeeklyLimitStore)
	if !ok {
		return nil
	}
	limitUSD, hasLimit, usageUSD, weekStart, err := store.TappoGetNonFableWeeklyLimit(ctx, sub.ID)
	if err != nil {
		if !errors.Is(err, ErrSubscriptionNotFound) {
			logger.LegacyPrintf("service.tappo_nonfable_limit", "Warning: load non-fable weekly limit failed subscription=%d: %v", sub.ID, err)
		}
		return nil
	}
	if !hasLimit {
		return nil
	}
	resetAt, exceeded := tappoNonFableWeeklyLimitDecision(usageUSD, limitUSD, weekStart, time.Now())
	if !exceeded {
		return nil
	}
	if !resetAt.IsZero() {
		return withWindowResetsMetadata(ErrNonFableWeeklyLimitExceeded, resetAt)
	}
	return ErrNonFableWeeklyLimitExceeded
}

// CheckTappoNonFableFiveHourLimit 在非 Fable 请求准入前检查非 Fable 5 小时限额
// （总量 5 小时限额 − Fable 5 小时限额）。Fable 请求直接放行；读取失败时 fail-open。
func (s *BillingCacheService) CheckTappoNonFableFiveHourLimit(ctx context.Context, sub *UserSubscription, model string) error {
	if s == nil || sub == nil || TappoPersonalTotals(sub.GroupID) || isAnthropicFableModel(model) {
		return nil
	}
	store, ok := s.subRepo.(tappoNonFableFiveHourLimitStore)
	if !ok {
		return nil
	}
	limitUSD, hasLimit, usageUSD, windowStart, err := store.TappoGetNonFableFiveHourLimit(ctx, sub.ID)
	if err != nil {
		if !errors.Is(err, ErrSubscriptionNotFound) {
			logger.LegacyPrintf("service.tappo_nonfable_five_hour_limit", "Warning: load non-fable five-hour limit failed subscription=%d: %v", sub.ID, err)
		}
		return nil
	}
	if !hasLimit {
		return nil
	}
	resetAt, exceeded := tappoNonFableFiveHourLimitDecision(usageUSD, limitUSD, windowStart, time.Now())
	if !exceeded {
		return nil
	}
	if !resetAt.IsZero() {
		return withWindowResetsMetadata(ErrNonFableFiveHourLimitExceeded, resetAt)
	}
	return ErrNonFableFiveHourLimitExceeded
}
