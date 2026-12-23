package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// tappo: 非 Fable 周限额 / 5 小时限额持久化部分，语义见 service/tappo_nonfable_limit.go。
// 非 Fable 池额度/用量 = 分组总量池 − Fable 专属池（与前端展示口径一致），不改表结构。

// TappoGetNonFableWeeklyLimit 读取订阅所属分组的非 Fable 周限额与当前订阅的非 Fable 周用量。
// 仅当总量周限额 > 0 且扣除 Fable 周限额后的非 Fable 池额度 > 0 时 hasLimit 为 true。
func (r *userSubscriptionRepository) TappoGetNonFableWeeklyLimit(ctx context.Context, subscriptionID int64) (float64, bool, float64, *time.Time, error) {
	return r.tappoGetNonFableLimit(ctx, subscriptionID, true)
}

// TappoGetNonFableFiveHourLimit 读取订阅所属分组的非 Fable 5 小时限额与当前订阅的非 Fable 5 小时用量。
// 仅当总量 5 小时限额 > 0 且扣除 Fable 5 小时限额后的非 Fable 池额度 > 0 时 hasLimit 为 true。
func (r *userSubscriptionRepository) TappoGetNonFableFiveHourLimit(ctx context.Context, subscriptionID int64) (float64, bool, float64, *time.Time, error) {
	return r.tappoGetNonFableLimit(ctx, subscriptionID, false)
}

func (r *userSubscriptionRepository) tappoGetNonFableLimit(ctx context.Context, subscriptionID int64, weekly bool) (float64, bool, float64, *time.Time, error) {
	query := `
		SELECT g.five_hour_limit_usd, g.five_hour_fable_limit_usd,
		       us.five_hour_usage_usd, us.five_hour_fable_usage_usd, us.five_hour_window_start
		FROM user_subscriptions us
		JOIN groups g ON g.id = us.group_id
		WHERE us.id = $1
			AND us.deleted_at IS NULL
	`
	if weekly {
		query = `
		SELECT g.weekly_limit_usd, g.weekly_fable_limit_usd,
		       us.weekly_usage_usd, us.weekly_fable_usage_usd, us.weekly_window_start
		FROM user_subscriptions us
		JOIN groups g ON g.id = us.group_id
		WHERE us.id = $1
			AND us.deleted_at IS NULL
	`
	}
	client := clientFromContext(ctx, r.client)
	var (
		totalLimit sql.NullFloat64
		fableLimit sql.NullFloat64
		totalUsage sql.NullFloat64
		fableUsage sql.NullFloat64
		windowBeg  sql.NullTime
	)
	rows, err := client.QueryContext(ctx, query, subscriptionID)
	if err != nil {
		return 0, false, 0, nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, false, 0, nil, err
		}
		return 0, false, 0, nil, service.ErrSubscriptionNotFound
	}
	if err := rows.Scan(&totalLimit, &fableLimit, &totalUsage, &fableUsage, &windowBeg); err != nil {
		return 0, false, 0, nil, err
	}
	if err := rows.Err(); err != nil {
		return 0, false, 0, nil, err
	}
	var start *time.Time
	if windowBeg.Valid {
		t := windowBeg.Time
		start = &t
	}
	limitUSD := 0.0
	if totalLimit.Valid && totalLimit.Float64 > 0 {
		limitUSD = totalLimit.Float64
		if fableLimit.Valid && fableLimit.Float64 > 0 {
			limitUSD -= fableLimit.Float64
		}
		if limitUSD < 0 {
			limitUSD = 0
		}
	}
	used := 0.0
	if totalUsage.Valid {
		used = totalUsage.Float64
	}
	if fableUsage.Valid {
		used -= fableUsage.Float64
	}
	if used < 0 {
		used = 0
	}
	hasLimit := limitUSD > 0
	return limitUSD, hasLimit, used, start, nil
}
