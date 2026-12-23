package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// tappo: vm2api 5h/7d 窗口锚定同步的持久化方法，语义见 service/tappo_vm2api_window_sync.go。
//
// 这些方法只挂在具体仓储 *userSubscriptionRepository 上，不加入 service.UserSubscriptionRepository
// 接口，避免改动上游接口牵连所有测试桩；service 侧通过可选接口做类型断言使用。

// TappoListWindowSyncSubscriptions 列出目标分组下仍在有效期内的活跃订阅及其 5h / 周窗口起点。
func (r *userSubscriptionRepository) TappoListWindowSyncSubscriptions(ctx context.Context, groupIDs []int64) ([]service.TappoWindowSyncRow, error) {
	if len(groupIDs) == 0 {
		return nil, nil
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, `
		SELECT id, user_id, group_id, five_hour_window_start, weekly_window_start
		FROM user_subscriptions
		WHERE deleted_at IS NULL
			AND status = $2
			AND expires_at > NOW()
			AND group_id = ANY($1)
		ORDER BY id
	`, pq.Array(groupIDs), service.SubscriptionStatusActive)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]service.TappoWindowSyncRow, 0, 8)
	for rows.Next() {
		var (
			row      service.TappoWindowSyncRow
			fiveHour sql.NullTime
			weekly   sql.NullTime
		)
		if err := rows.Scan(&row.ID, &row.UserID, &row.GroupID, &fiveHour, &weekly); err != nil {
			return nil, err
		}
		if fiveHour.Valid {
			t := fiveHour.Time
			row.FiveHourWindowStart = &t
		}
		if weekly.Valid {
			t := weekly.Time
			row.WeeklyWindowStart = &t
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// TappoAdvanceSubscriptionFiveHourWindow 更新订阅的 5h 窗口起点（以读取到的旧值做乐观锁，
// 期间被并发请求改过则本次不生效，等下一轮同步重读）。resetUsage 为 true 时同时清零 5h 用量。
func (r *userSubscriptionRepository) TappoAdvanceSubscriptionFiveHourWindow(ctx context.Context, id int64, expectedStart *time.Time, newStart time.Time, resetUsage bool) (bool, error) {
	client := clientFromContext(ctx, r.client)
	var expected any
	if expectedStart != nil {
		expected = expectedStart.UTC()
	}
	res, err := client.ExecContext(ctx, `
		UPDATE user_subscriptions
		SET five_hour_window_start = $3,
			five_hour_usage_usd = CASE WHEN $4 THEN 0 ELSE five_hour_usage_usd END,
			five_hour_fable_usage_usd = CASE WHEN $4 THEN 0 ELSE five_hour_fable_usage_usd END,
			updated_at = NOW()
		WHERE id = $1
			AND deleted_at IS NULL
			AND five_hour_window_start IS NOT DISTINCT FROM $2::timestamptz
	`, id, expected, newStart.UTC(), resetUsage)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// TappoAdvanceSubscriptionWeeklyWindow 更新订阅的周窗口起点（乐观锁语义同上）；
// resetUsage 为 true 时同时清零 weekly_usage_usd。
func (r *userSubscriptionRepository) TappoAdvanceSubscriptionWeeklyWindow(ctx context.Context, id int64, expectedStart *time.Time, newStart time.Time, resetUsage bool) (bool, error) {
	client := clientFromContext(ctx, r.client)
	var expected any
	if expectedStart != nil {
		expected = expectedStart.UTC()
	}
	res, err := client.ExecContext(ctx, `
		UPDATE user_subscriptions
		SET weekly_window_start = $3,
			weekly_usage_usd = CASE WHEN $4 THEN 0 ELSE weekly_usage_usd END,
			weekly_fable_usage_usd = CASE WHEN $4 THEN 0 ELSE weekly_fable_usage_usd END,
			updated_at = NOW()
		WHERE id = $1
			AND deleted_at IS NULL
			AND weekly_window_start IS NOT DISTINCT FROM $2::timestamptz
	`, id, expected, newStart.UTC(), resetUsage)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}
