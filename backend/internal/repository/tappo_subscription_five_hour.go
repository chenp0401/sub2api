package repository

import (
	"context"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// tappo: 订阅 5 小时滚动窗口限额的持久化部分，语义见 service/tappo_subscription_five_hour.go。

// tappoFiveHourUsageSetSQL 拼进订阅用量累加 UPDATE（表别名 us，$1 为本次费用，$3 为本次 Fable 费用）的 SET 子句：
// 窗口未开始或已结束时以本次计费为起点重新开窗，否则在当前窗口内累加。
// SET 右侧读到的都是更新前的行，两列的 CASE 条件判断一致。
const tappoFiveHourUsageSetSQL = `
			five_hour_usage_usd = CASE
				WHEN us.five_hour_window_start IS NULL OR us.five_hour_window_start <= NOW() - INTERVAL '5 hours' THEN $1
				ELSE us.five_hour_usage_usd + $1
			END,
			five_hour_fable_usage_usd = CASE
				WHEN us.five_hour_window_start IS NULL OR us.five_hour_window_start <= NOW() - INTERVAL '5 hours' THEN $3
				ELSE us.five_hour_fable_usage_usd + $3
			END,
			five_hour_window_start = CASE
				WHEN us.five_hour_window_start IS NULL OR us.five_hour_window_start <= NOW() - INTERVAL '5 hours' THEN NOW()
				ELSE us.five_hour_window_start
			END,`

// TappoResetFiveHourUsage 实现 service 的 tappoFiveHourUsageResetter：清零 5 小时用量（含 Fable 池）并清空窗口起点。
func (r *userSubscriptionRepository) TappoResetFiveHourUsage(ctx context.Context, id int64) error {
	client := clientFromContext(ctx, r.client)
	res, err := client.ExecContext(ctx, `
		UPDATE user_subscriptions
		SET five_hour_usage_usd = 0,
			five_hour_fable_usage_usd = 0,
			five_hour_window_start = NULL,
			updated_at = NOW()
		WHERE id = $1
			AND deleted_at IS NULL
	`, id)
	if err != nil {
		return translatePersistenceError(err, service.ErrSubscriptionNotFound, nil)
	}
	if affected, rowsErr := res.RowsAffected(); rowsErr == nil && affected == 0 {
		return service.ErrSubscriptionNotFound
	}
	return nil
}

// tappoParseFiveHourSubscriptionCache 解析订阅缓存中的 5 小时窗口字段。
// 升级前写入的缓存没有这两个字段，按窗口未开始处理，与库中新列的初始值一致。
func tappoParseFiveHourSubscriptionCache(data map[string]string, result *service.SubscriptionCacheData) {
	if usageStr, ok := data[subFieldFiveHourUsage]; ok {
		result.FiveHourUsage, _ = strconv.ParseFloat(usageStr, 64)
	}
	if startStr, ok := data[subFieldFiveHourWindowStart]; ok {
		if unix, err := strconv.ParseInt(startStr, 10, 64); err == nil && unix > 0 {
			start := time.Unix(unix, 0)
			result.FiveHourWindowStart = &start
		}
	}
}

// tappoSetFiveHourSubscriptionCacheFields 把 5 小时窗口写入订阅缓存，窗口未开始时起点写 0。
func tappoSetFiveHourSubscriptionCacheFields(fields map[string]any, data *service.SubscriptionCacheData) {
	var windowStart int64
	if data.FiveHourWindowStart != nil {
		windowStart = data.FiveHourWindowStart.Unix()
	}
	fields[subFieldFiveHourUsage] = data.FiveHourUsage
	fields[subFieldFiveHourWindowStart] = windowStart
}
