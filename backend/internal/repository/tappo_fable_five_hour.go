package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// tappo: 订阅分组 Fable 模型专属 5 小时限额/用量与订阅列表 Fable 展示字段的持久化部分。
// 语义见 service/tappo_fable_weekly_limit.go 与 service/tappo_subscription_five_hour.go。
// 新增列（groups.five_hour_fable_limit_usd / user_subscriptions.five_hour_fable_usage_usd）沿用
// tappo_002 的做法走原生 SQL，不改上游 ent schema。

// TappoGetFableFiveHourLimit 读取订阅所属分组的 Fable 5h 限额与当前订阅的 Fable 5h 用量（共用 five_hour_window_start 窗口）。
func (r *userSubscriptionRepository) TappoGetFableFiveHourLimit(ctx context.Context, subscriptionID int64) (float64, bool, float64, *time.Time, error) {
	client := clientFromContext(ctx, r.client)
	var (
		limit     sql.NullFloat64
		usage     sql.NullFloat64
		windowBeg sql.NullTime
	)
	rows, err := client.QueryContext(ctx, `
		SELECT g.five_hour_fable_limit_usd, us.five_hour_fable_usage_usd, us.five_hour_window_start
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
	if err := rows.Scan(&limit, &usage, &windowBeg); err != nil {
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

// TappoFillFableUsage 批量把 Fable 池用量（5h/7d）填进订阅，并把分组 Fable 限额（5h/7d）填进订阅的 Group。
// 展示路径专用：读取失败时保持零值（fail-open），不影响订阅列表本身。
func (r *userSubscriptionRepository) TappoFillFableUsage(ctx context.Context, subs []*service.UserSubscription) error {
	if len(subs) == 0 {
		return nil
	}
	subIDs := make([]int64, 0, len(subs))
	groupIDs := make([]int64, 0, len(subs))
	seenGroup := make(map[int64]struct{}, len(subs))
	for _, sub := range subs {
		if sub == nil {
			continue
		}
		subIDs = append(subIDs, sub.ID)
		if _, ok := seenGroup[sub.GroupID]; !ok {
			seenGroup[sub.GroupID] = struct{}{}
			groupIDs = append(groupIDs, sub.GroupID)
		}
	}
	if len(subIDs) == 0 {
		return nil
	}

	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, `
		SELECT id, weekly_fable_usage_usd, five_hour_fable_usage_usd
		FROM user_subscriptions
		WHERE id = ANY($1)
	`, pq.Array(subIDs))
	if err != nil {
		return err
	}
	defer rows.Close()
	usageByID := make(map[int64][2]float64, len(subIDs))
	for rows.Next() {
		var (
			id       int64
			weekly   sql.NullFloat64
			fiveHour sql.NullFloat64
		)
		if err := rows.Scan(&id, &weekly, &fiveHour); err != nil {
			return err
		}
		usageByID[id] = [2]float64{weekly.Float64, fiveHour.Float64}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	grows, err := client.QueryContext(ctx, `
		SELECT id, weekly_fable_limit_usd, five_hour_fable_limit_usd
		FROM groups
		WHERE id = ANY($1)
	`, pq.Array(groupIDs))
	if err != nil {
		return err
	}
	defer grows.Close()
	type limitPair struct {
		weekly   *float64
		fiveHour *float64
	}
	limitByGroup := make(map[int64]limitPair, len(groupIDs))
	for grows.Next() {
		var (
			id       int64
			weekly   sql.NullFloat64
			fiveHour sql.NullFloat64
		)
		if err := grows.Scan(&id, &weekly, &fiveHour); err != nil {
			return err
		}
		var lp limitPair
		if weekly.Valid {
			v := weekly.Float64
			lp.weekly = &v
		}
		if fiveHour.Valid {
			v := fiveHour.Float64
			lp.fiveHour = &v
		}
		limitByGroup[id] = lp
	}
	if err := grows.Err(); err != nil {
		return err
	}

	for _, sub := range subs {
		if sub == nil {
			continue
		}
		if u, ok := usageByID[sub.ID]; ok {
			sub.WeeklyFableUsageUSD = u[0]
			sub.FiveHourFableUsageUSD = u[1]
		}
		if sub.Group != nil {
			if lp, ok := limitByGroup[sub.GroupID]; ok {
				sub.Group.WeeklyFableLimitUSD = lp.weekly
				sub.Group.FiveHourFableLimitUSD = lp.fiveHour
			}
		}
	}
	return nil
}
