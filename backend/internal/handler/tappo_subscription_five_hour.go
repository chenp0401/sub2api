package handler

import (
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// tappo: 订阅 5 小时限额在网关 /v1/usage 响应中的展示。

// tappoAddFiveHourUsage 在 resp["subscription"] 中补充 5 小时窗口字段，已结束的窗口按未开始返回。
// tappo: 同时补充 Fable 池（5h/7d）用量与限额，供用户按模型系列查看两套额度（非 Fable 池 = 总量 − Fable 池）。
func tappoAddFiveHourUsage(resp gin.H, group *service.Group, sub *service.UserSubscription) {
	subscriptionInfo, ok := resp["subscription"].(gin.H)
	if !ok {
		return
	}
	now := time.Now()
	if service.TappoPersonalTotals(group.ID) {
		subscriptionInfo["personal_totals"] = true
	}
	subscriptionInfo["five_hour_usage_usd"] = sub.FiveHourUsageAt(now)
	subscriptionInfo["five_hour_limit_usd"] = group.FiveHourLimitUSD
	subscriptionInfo["five_hour_resets_at"] = sub.FiveHourResetTimeAt(now)

	fableFiveHourUsage := 0.0
	if sub.FiveHourResetTimeAt(now) != nil {
		fableFiveHourUsage = sub.FiveHourFableUsageUSD
	}
	fableWeeklyUsage := sub.WeeklyFableUsageUSD
	if resetAt := sub.WeeklyResetTime(); resetAt == nil || !resetAt.After(now) {
		fableWeeklyUsage = 0
	}
	subscriptionInfo["five_hour_fable_usage_usd"] = fableFiveHourUsage
	subscriptionInfo["five_hour_fable_limit_usd"] = group.FiveHourFableLimitUSD
	subscriptionInfo["weekly_fable_usage_usd"] = fableWeeklyUsage
	subscriptionInfo["weekly_fable_limit_usd"] = group.WeeklyFableLimitUSD
}

// tappoFiveHourRemaining 返回 5 小时窗口剩余额度；分组未配置 5 小时限额时 ok 为 false。
func tappoFiveHourRemaining(group *service.Group, sub *service.UserSubscription) (remaining float64, ok bool) {
	if !group.HasFiveHourLimit() {
		return 0, false
	}
	return *group.FiveHourLimitUSD - sub.FiveHourUsageAt(time.Now()), true
}
