package service

// tappo: Fable / 非 Fable 分池限额的启用判断（2026-12-24）。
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

func tappoFableWeeklySplitEnabled(group *Group) bool {
	return group != nil && group.WeeklyFableLimitUSD != nil && *group.WeeklyFableLimitUSD > 0
}

func tappoFableFiveHourSplitEnabled(group *Group) bool {
	return group != nil && group.FiveHourFableLimitUSD != nil && *group.FiveHourFableLimitUSD > 0
}
