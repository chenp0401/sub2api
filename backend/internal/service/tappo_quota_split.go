package service

import (
	"math"
	"os"
	"strconv"
	"time"
)

// tappo: Fable / 非 Fable 分池限额的启用判断、剩余额度与进度计算（2026-12-24）。
//
// 分组配置了 Fable 池限额（weekly_fable_limit_usd / five_hour_fable_limit_usd > 0）后，
// Fable 的费用同时计入总量（weekly_usage_usd / five_hour_usage_usd）与 Fable 池
// （weekly_fable_usage_usd / five_hour_fable_usage_usd）。此时传统「总量周限 / 总量 5 小时限」
// 不能再对全部模型生效：否则 Fable 桶仍有余额，也会被总量闸（包含 Fable 自身用量）或
// 非 Fable 池超支连带拦截（2026-12-24 user10 事故：非 Fable 池 705.61 ≥ 624.18 后切 Fable，
// 总周用量 956.77 越过 955.49 → Fable 被 WEEKLY_LIMIT_EXCEEDED 一并拒掉）。
//
// 分池启用后由网关 handler 按模型分池校验接管：
//   - Fable 模型：仅看 Fable 池（weekly_fable_limit_usd / five_hour_fable_limit_usd）；
//   - 非 Fable 模型：仅看非 Fable 池（= 总量 − Fable 池）。
// 未配置 Fable 分池限额的分组保持原有总量限额语义不变。
//
// 启用条件带配置不变量校验（tappo.7）：总量限额必须存在，且 0 < Fable 限额 < 总量限额。
// 违反不变量（例如 fable ≥ total、只配了 fable 没配 total）时 split 判定为未启用，
// 回退传统总量限额语义；避免此前非 Fable 池 = total − fable ≤ 0 时 hasLimit=false 变成
// 无限制（fail-open）。

// TappoPersonalTotals opts one explicitly configured group into all-model totals
// with a nested Fable weekly cap. Unset means no behavior change for any group.
func TappoPersonalTotals(groupID int64) bool {
	return groupID > 0 && os.Getenv("TAPPO_PERSONAL_TOTALS_GROUP_ID") == strconv.FormatInt(groupID, 10)
}

func tappoFableWeeklySplitEnabled(group *Group) bool {
	if group == nil || TappoPersonalTotals(group.ID) || group.WeeklyLimitUSD == nil || group.WeeklyFableLimitUSD == nil {
		return false
	}
	total, fable := *group.WeeklyLimitUSD, *group.WeeklyFableLimitUSD
	return total > 0 && fable > 0 && fable < total
}

func tappoFableFiveHourSplitEnabled(group *Group) bool {
	if group == nil || TappoPersonalTotals(group.ID) || group.FiveHourLimitUSD == nil || group.FiveHourFableLimitUSD == nil {
		return false
	}
	total, fable := *group.FiveHourLimitUSD, *group.FiveHourFableLimitUSD
	return total > 0 && fable > 0 && fable < total
}

// TappoWeeklySplitEnabled / TappoFiveHourSplitEnabled 导出给 handler 展示层复用（同一判定口径）。
func TappoWeeklySplitEnabled(group *Group) bool   { return tappoFableWeeklySplitEnabled(group) }
func TappoFiveHourSplitEnabled(group *Group) bool { return tappoFableFiveHourSplitEnabled(group) }

func tappoNonNeg(v float64) float64 {
	if v < 0 || math.IsNaN(v) {
		return 0
	}
	return v
}

// TappoFableSplitRemainingUSD 启用 Fable 分池后的「剩余可消费额度」（/v1/usage remaining 展示用）。
// 每个系列：remaining = min(周剩余, 5h 剩余)（仅统计已配置的窗口）；两个系列闸门相互独立 → 相加。
// 用于替代旧算法（按总量周限算，非 Fable 池超支时会把 remaining 显示为 0，但 Fable 其实还能用）。
// 调用前提：weekly / fivehour 分池均已按配置不变量启用（当前 5 个共享分组满足）。
func TappoFableSplitRemainingUSD(group *Group, sub *UserSubscription, now time.Time) float64 {
	if group == nil || sub == nil {
		return 0
	}

	weeklyUsedTotal, weeklyUsedFable := sub.WeeklyUsageUSD, sub.WeeklyFableUsageUSD
	if sub.NeedsWeeklyResetAt(now) {
		weeklyUsedTotal, weeklyUsedFable = 0, 0
	}
	nonFableWeeklyUsed := tappoNonNeg(weeklyUsedTotal - weeklyUsedFable)

	weeklyLimitTotal, weeklyLimitFable := 0.0, 0.0
	if group.WeeklyLimitUSD != nil && *group.WeeklyLimitUSD > 0 {
		weeklyLimitTotal = *group.WeeklyLimitUSD
	}
	if group.WeeklyFableLimitUSD != nil && *group.WeeklyFableLimitUSD > 0 {
		weeklyLimitFable = *group.WeeklyFableLimitUSD
	}
	nonFableWeeklyLimit := tappoNonNeg(weeklyLimitTotal - weeklyLimitFable)

	fiveHourUsedTotal := sub.FiveHourUsageAt(now)
	fiveHourUsedFable := 0.0
	if sub.FiveHourResetTimeAt(now) != nil {
		fiveHourUsedFable = sub.FiveHourFableUsageUSD
	}
	nonFableFiveHourUsed := tappoNonNeg(fiveHourUsedTotal - fiveHourUsedFable)

	fiveHourLimitTotal, fiveHourLimitFable := 0.0, 0.0
	if group.FiveHourLimitUSD != nil && *group.FiveHourLimitUSD > 0 {
		fiveHourLimitTotal = *group.FiveHourLimitUSD
	}
	if group.FiveHourFableLimitUSD != nil && *group.FiveHourFableLimitUSD > 0 {
		fiveHourLimitFable = *group.FiveHourFableLimitUSD
	}
	nonFableFiveHourLimit := tappoNonNeg(fiveHourLimitTotal - fiveHourLimitFable)

	seriesRemaining := func(weeklyUsed, weeklyLimit, fiveHourUsed, fiveHourLimit float64) float64 {
		rem := math.Inf(1)
		configured := false
		if weeklyLimit > 0 {
			configured = true
			rem = math.Min(rem, weeklyLimit-weeklyUsed)
		}
		if fiveHourLimit > 0 {
			configured = true
			rem = math.Min(rem, fiveHourLimit-fiveHourUsed)
		}
		if !configured {
			return 0
		}
		return tappoNonNeg(rem)
	}

	nonFableRemaining := seriesRemaining(nonFableWeeklyUsed, nonFableWeeklyLimit, nonFableFiveHourUsed, nonFableFiveHourLimit)
	fableRemaining := 0.0
	if weeklyLimitFable > 0 || fiveHourLimitFable > 0 {
		fableRemaining = seriesRemaining(weeklyUsedFable, weeklyLimitFable, fiveHourUsedFable, fiveHourLimitFable)
	}
	return nonFableRemaining + fableRemaining
}

// tappoPoolProgress 构造单个池的 UsageWindowProgress（展示用；limit<=0 返回 nil）。
func tappoPoolProgress(limit, used float64, windowStart *time.Time, resetsAt time.Time, now time.Time) *UsageWindowProgress {
	if limit <= 0 || windowStart == nil {
		return nil
	}
	used = tappoNonNeg(used)
	limit = tappoNonNeg(limit)
	p := &UsageWindowProgress{
		LimitUSD:        limit,
		UsedUSD:         used,
		RemainingUSD:    tappoNonNeg(limit - used),
		Percentage:      (used / limit) * 100,
		WindowStart:     *windowStart,
		ResetsAt:        resetsAt,
		ResetsInSeconds: int64(time.Until(resetsAt).Seconds()),
	}
	if p.Percentage > 100 {
		p.Percentage = 100
	}
	if p.ResetsInSeconds < 0 {
		p.ResetsInSeconds = 0
	}
	return p
}

// tappoFillSeriesProgress 启用 Fable 分池时填充 SubscriptionProgress 的四个分池进度字段（仅展示）。
func tappoFillSeriesProgress(progress *SubscriptionProgress, sub *UserSubscription, group *Group) {
	if progress == nil || sub == nil || group == nil {
		return
	}
	if TappoPersonalTotals(group.ID) {
		if end := sub.WeeklyResetTime(); end != nil && group.WeeklyFableLimitUSD != nil {
			progress.WeeklyFable = tappoPoolProgress(*group.WeeklyFableLimitUSD, sub.WeeklyFableUsageUSD, sub.WeeklyWindowStart, *end, time.Now())
		}
		return // progress.Weekly and progress.FiveHour already contain all-model totals.
	}
	if !tappoFableWeeklySplitEnabled(group) && !tappoFableFiveHourSplitEnabled(group) {
		return
	}
	now := time.Now()
	if sub.WeeklyWindowStart != nil && group.WeeklyLimitUSD != nil && *group.WeeklyLimitUSD > 0 {
		limitTotal := *group.WeeklyLimitUSD
		limitFable := 0.0
		if group.WeeklyFableLimitUSD != nil && *group.WeeklyFableLimitUSD > 0 {
			limitFable = *group.WeeklyFableLimitUSD
		}
		resetsAt := sub.WeeklyWindowStart.Add(7 * 24 * time.Hour)
		if rt := sub.WeeklyResetTime(); rt != nil {
			resetsAt = *rt
		}
		usedTotal, usedFable := sub.WeeklyUsageUSD, sub.WeeklyFableUsageUSD
		progress.WeeklyNonFable = tappoPoolProgress(tappoNonNeg(limitTotal-limitFable), tappoNonNeg(usedTotal-usedFable), sub.WeeklyWindowStart, resetsAt, now)
		if limitFable > 0 {
			progress.WeeklyFable = tappoPoolProgress(limitFable, usedFable, sub.WeeklyWindowStart, resetsAt, now)
		}
	}
	if end, ok := tappoFiveHourWindowEnd(sub.FiveHourWindowStart, now); ok && group.FiveHourLimitUSD != nil && *group.FiveHourLimitUSD > 0 {
		limitTotal := *group.FiveHourLimitUSD
		limitFable := 0.0
		if group.FiveHourFableLimitUSD != nil && *group.FiveHourFableLimitUSD > 0 {
			limitFable = *group.FiveHourFableLimitUSD
		}
		usedTotal := sub.FiveHourUsageAt(now)
		usedFable := 0.0
		if sub.FiveHourResetTimeAt(now) != nil {
			usedFable = sub.FiveHourFableUsageUSD
		}
		progress.FiveHourNonFable = tappoPoolProgress(tappoNonNeg(limitTotal-limitFable), tappoNonNeg(usedTotal-usedFable), sub.FiveHourWindowStart, end, now)
		if limitFable > 0 {
			progress.FiveHourFable = tappoPoolProgress(limitFable, usedFable, sub.FiveHourWindowStart, end, now)
		}
	}
}
