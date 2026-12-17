package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// tappo: Fable 专属周限额持久化部分，语义见 service/tappo_fable_weekly_limit.go。
// 为不改动上游 ent schema，读取使用原生 SQL；写入由订阅用量累加/周窗口重置语句直接维护列。

// TappoGetFableWeeklyLimit 读取订阅所属分组的 Fable 周限额与当前订阅的 Fable 周用量。
func (r *userSubscriptionRepository) TappoGetFableWeeklyLimit(ctx context.Context, subscriptionID int64) (float64, bool, float64, *time.Time, error) {
	client := clientFromContext(ctx, r.client)
	var (
		limit     sql.NullFloat64
		usage     sql.NullFloat64
		weekStart sql.NullTime
	)
	rows, err := client.QueryContext(ctx, `
		SELECT g.weekly_fable_limit_usd, us.weekly_fable_usage_usd, us.weekly_window_start
		FROM user_subscriptions us
		JOIN groups g ON g.id = us.group_id
		WHERE us.id = $1
			AND us.deleted_at IS NULL
	`, subscriptionID)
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
	if err := rows.Scan(&limit, &usage, &weekStart); err != nil {
		return 0, false, 0, nil, err
	}
	if err := rows.Err(); err != nil {
		return 0, false, 0, nil, err
	}
	var start *time.Time
	if weekStart.Valid {
		t := weekStart.Time
		start = &t
	}
	hasLimit := limit.Valid && limit.Float64 > 0
	used := 0.0
	if usage.Valid {
		used = usage.Float64
	}
	limitUSD := 0.0
	if limit.Valid {
		limitUSD = limit.Float64
	}
	return limitUSD, hasLimit, used, start, nil
}
