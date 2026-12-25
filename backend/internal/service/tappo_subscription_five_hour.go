package service

import (
	"context"
	"errors"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// tappo: 订阅 5 小时滚动窗口限额。
//
// 语义与 ChatGPT / Claude 订阅的 5 小时用量窗口一致：窗口从上一个窗口结束后的首次计费开始，
// 持续 5 小时；窗口内用量达到分组的 FiveHourLimitUSD 后拒绝请求，直到窗口结束。
// 开窗与累加由用量累加 SQL 和 Redis 脚本各自在一条语句内原子完成
// （见 repository/tappo_subscription_five_hour.go），不经过日/周/月的窗口维护流程；
// 读路径只需把已结束窗口的用量视为 0。

// TappoFiveHourWindow 是 5 小时窗口的长度。
const TappoFiveHourWindow = 5 * time.Hour

var ErrFiveHourLimitExceeded = infraerrors.TooManyRequests("FIVE_HOUR_LIMIT_EXCEEDED", "five-hour usage limit exceeded")

var errTappoFiveHourResetUnsupported = errors.New("subscription repository does not support five-hour usage reset")

// tappoFiveHourUsageResetter 由 repository 的订阅仓储实现。单独定义而不加进
// UserSubscriptionRepository，避免改动上游接口后要同步修改所有测试桩。
type tappoFiveHourUsageResetter interface {
	// TappoResetFiveHourUsage 清零 5 小时用量并清空窗口起点，下次计费重新开窗。
	TappoResetFiveHourUsage(ctx context.Context, id int64) error
}

// HasFiveHourLimit 与日/周/月限额一致：nil 或非正数表示不限制。
func (g *Group) HasFiveHourLimit() bool {
	return g.FiveHourLimitUSD != nil && *g.FiveHourLimitUSD > 0
}

// tappoFiveHourWindowEnd 返回 now 时仍在进行的窗口的结束时间；窗口未开始或已结束时 ok 为 false。
func tappoFiveHourWindowEnd(windowStart *time.Time, now time.Time) (end time.Time, ok bool) {
	if windowStart == nil {
		return time.Time{}, false
	}
	end = windowStart.Add(TappoFiveHourWindow)
	if !now.Before(end) {
		return time.Time{}, false
	}
	return end, true
}

// tappoFiveHourUsageAt 返回 now 时当前窗口内的用量，窗口未开始或已结束为 0。
func tappoFiveHourUsageAt(usage float64, windowStart *time.Time, now time.Time) float64 {
	if _, ok := tappoFiveHourWindowEnd(windowStart, now); !ok {
		return 0
	}
	return usage
}

// tappoFiveHourLimitError 返回带 window_resets_at 元数据的超限错误，网关据此设置 Retry-After。
func tappoFiveHourLimitError(windowStart *time.Time, now time.Time) error {
	if end, ok := tappoFiveHourWindowEnd(windowStart, now); ok {
		return withWindowResetsMetadata(ErrFiveHourLimitExceeded, end)
	}
	return ErrFiveHourLimitExceeded
}

// FiveHourUsageAt 返回 now 时当前 5 小时窗口内的用量，窗口未开始或已结束为 0。
func (s *UserSubscription) FiveHourUsageAt(now time.Time) float64 {
	return tappoFiveHourUsageAt(s.FiveHourUsageUSD, s.FiveHourWindowStart, now)
}

// FiveHourResetTimeAt 返回当前 5 小时窗口的结束时间；窗口未开始或已结束返回 nil。
func (s *UserSubscription) FiveHourResetTimeAt(now time.Time) *time.Time {
	end, ok := tappoFiveHourWindowEnd(s.FiveHourWindowStart, now)
	if !ok {
		return nil
	}
	return &end
}

// CheckFiveHourLimitAt 与 CheckDailyLimit 同语义：当前窗口用量加 additionalCost 不超过限额即通过。
func (s *UserSubscription) CheckFiveHourLimitAt(group *Group, additionalCost float64, now time.Time) bool {
	if !group.HasFiveHourLimit() {
		return true
	}
	// tappo: 启用 Fable 分池后，5 小时限额按模型交由网关分池校验，总量 5 小时限不再直接拦截。
	if tappoFableFiveHourSplitEnabled(group) {
		return true
	}
	used := s.FiveHourUsageAt(now)
	if TappoPersonalTotals(group.ID) && used >= *group.FiveHourLimitUSD {
		return false
	}
	return used+additionalCost <= *group.FiveHourLimitUSD
}

// tappoCheckFiveHourLimit 供中间件预检查（ValidateAndCheckLimits / CheckUsageLimits）使用。
func (s *UserSubscription) tappoCheckFiveHourLimit(group *Group, additionalCost float64, now time.Time) error {
	if s.CheckFiveHourLimitAt(group, additionalCost, now) {
		return nil
	}
	return tappoFiveHourLimitError(s.FiveHourWindowStart, now)
}

// tappoCheckFiveHourExhausted 与 checkSubscriptionEligibility 中日/周/月的判断一致：用量达到限额即拒绝。
func (d *subscriptionCacheData) tappoCheckFiveHourExhausted(group *Group, now time.Time) error {
	if !group.HasFiveHourLimit() {
		return nil
	}
	// tappo: 启用 Fable 分池后，总量 5 小时限不再拦截（由网关分池校验接管）。
	if tappoFableFiveHourSplitEnabled(group) {
		return nil
	}
	if tappoFiveHourUsageAt(d.FiveHourUsage, d.FiveHourWindowStart, now) >= *group.FiveHourLimitUSD {
		return tappoFiveHourLimitError(d.FiveHourWindowStart, now)
	}
	return nil
}

// tappoCheckFiveHourCovers 与 checkFixedChargeSubscription 中日/周/月的判断一致：剩余额度须覆盖 pending。
func (d *subscriptionCacheData) tappoCheckFiveHourCovers(group *Group, pending float64, now time.Time) error {
	if !group.HasFiveHourLimit() {
		return nil
	}
	// tappo: 启用 Fable 分池后，总量 5 小时限不再拦截（由网关分池校验接管）。
	if tappoFableFiveHourSplitEnabled(group) {
		return nil
	}
	if tappoFiveHourUsageAt(d.FiveHourUsage, d.FiveHourWindowStart, now)+pending > *group.FiveHourLimitUSD {
		return tappoFiveHourLimitError(d.FiveHourWindowStart, now)
	}
	return nil
}

// tappoNormalizeExpiredFiveHourWindow 列表展示时把已结束的 5 小时窗口清零（只影响返回数据）。
func tappoNormalizeExpiredFiveHourWindow(sub *UserSubscription, now time.Time) {
	if _, ok := tappoFiveHourWindowEnd(sub.FiveHourWindowStart, now); !ok {
		sub.FiveHourWindowStart = nil
		sub.FiveHourUsageUSD = 0
		sub.FiveHourFableUsageUSD = 0 // tappo: Fable 池 5h 用量同窗口
	}
}

// tappoFiveHourProgress 计算 5 小时窗口进度；与日/周/月一致，窗口未开始（或已结束）时不返回。
func tappoFiveHourProgress(sub *UserSubscription, group *Group, now time.Time) *UsageWindowProgress {
	if !group.HasFiveHourLimit() {
		return nil
	}
	end, ok := tappoFiveHourWindowEnd(sub.FiveHourWindowStart, now)
	if !ok {
		return nil
	}
	limit := *group.FiveHourLimitUSD
	progress := &UsageWindowProgress{
		LimitUSD:        limit,
		UsedUSD:         sub.FiveHourUsageUSD,
		RemainingUSD:    limit - sub.FiveHourUsageUSD,
		Percentage:      (sub.FiveHourUsageUSD / limit) * 100,
		WindowStart:     *sub.FiveHourWindowStart,
		ResetsAt:        end,
		ResetsInSeconds: int64(end.Sub(now).Seconds()),
	}
	if progress.RemainingUSD < 0 {
		progress.RemainingUSD = 0
	}
	if progress.Percentage > 100 {
		progress.Percentage = 100
	}
	return progress
}

// TappoAdminResetQuota 在 AdminResetQuota 的基础上支持重置 5 小时窗口：清零用量并清空窗口起点，
// 下次计费重新开窗。不重置 5 小时窗口时与 AdminResetQuota 完全相同。
func (s *SubscriptionService) TappoAdminResetQuota(ctx context.Context, subscriptionID int64, resetFiveHour, resetDaily, resetWeekly, resetMonthly bool) (*UserSubscription, error) {
	if !resetFiveHour {
		return s.AdminResetQuota(ctx, subscriptionID, resetDaily, resetWeekly, resetMonthly)
	}
	sub, err := s.userSubRepo.GetByID(ctx, subscriptionID)
	if err != nil {
		return nil, err
	}
	resetter, ok := s.userSubRepo.(tappoFiveHourUsageResetter)
	if !ok {
		return nil, errTappoFiveHourResetUnsupported
	}
	if err := resetter.TappoResetFiveHourUsage(ctx, sub.ID); err != nil {
		return nil, err
	}
	if resetDaily || resetWeekly || resetMonthly {
		// AdminResetQuota 会失效缓存并返回最新快照。
		return s.AdminResetQuota(ctx, subscriptionID, resetDaily, resetWeekly, resetMonthly)
	}
	s.InvalidateSubCacheSync(sub.UserID, sub.GroupID)
	if s.billingCacheService != nil {
		_ = s.billingCacheService.InvalidateSubscription(ctx, sub.UserID, sub.GroupID)
	}
	return s.userSubRepo.GetByID(ctx, subscriptionID)
}
