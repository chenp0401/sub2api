package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// tappo: vm2api 周窗口同步与共享 5h 快照的原生 SQL 持久化实现。
// 这些方法只挂在具体 *userSubscriptionRepository 上，不修改上游大接口；
// service 通过可选接口类型断言使用。

func (r *userSubscriptionRepository) TappoListWindowSyncSubscriptions(ctx context.Context, groupIDs []int64) ([]service.TappoWindowSyncRow, error) {
	if len(groupIDs) == 0 {
		return nil, nil
	}
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, `
		SELECT id, user_id, group_id, weekly_window_start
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
			row    service.TappoWindowSyncRow
			weekly sql.NullTime
		)
		if err := rows.Scan(&row.ID, &row.UserID, &row.GroupID, &weekly); err != nil {
			return nil, err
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

// TappoAdvanceSubscriptionWeeklyWindow 更新订阅周窗口起点（乐观锁）；resetUsage 为 true 时
// 同时清零周总量与 Fable 周用量。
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

// TappoClearSubscriptionUsageForWindowSync 在官方用量清零（重置卡/自然轮转）时清零周用量。
func (r *userSubscriptionRepository) TappoClearSubscriptionUsageForWindowSync(ctx context.Context, subscriptionID int64, weekly, weeklyFable bool) (bool, error) {
	client := clientFromContext(ctx, r.client)
	res, err := client.ExecContext(ctx, `
		UPDATE user_subscriptions
		SET weekly_usage_usd = CASE WHEN $2 THEN 0 ELSE weekly_usage_usd END,
			weekly_fable_usage_usd = CASE WHEN $3 THEN 0 ELSE weekly_fable_usage_usd END,
			updated_at = NOW()
		WHERE id = $1
			AND deleted_at IS NULL
			AND (
				($2 AND weekly_usage_usd <> 0)
				OR ($3 AND weekly_fable_usage_usd <> 0)
			)
	`, subscriptionID, weekly, weeklyFable)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// TappoGetWindowSyncState 读取某 VM 最近一次持久化的官方利用率快照。
func (r *userSubscriptionRepository) TappoGetWindowSyncState(ctx context.Context, vmID string) (service.TappoWindowSyncState, bool, error) {
	client := clientFromContext(ctx, r.client)
	rows, err := client.QueryContext(ctx, `
		SELECT util_5h, util_7d, util_7d_oi, reset_7d
		FROM tappo_vm2api_window_sync_state
		WHERE vm_id = $1
	`, vmID)
	if err != nil {
		return service.TappoWindowSyncState{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return service.TappoWindowSyncState{}, false, err
		}
		return service.TappoWindowSyncState{}, false, nil
	}
	var (
		state   service.TappoWindowSyncState
		reset7d sql.NullTime
	)
	if err := rows.Scan(&state.Util5h, &state.Util7d, &state.Util7dOi, &reset7d); err != nil {
		return service.TappoWindowSyncState{}, false, err
	}
	if err := rows.Err(); err != nil {
		return service.TappoWindowSyncState{}, false, err
	}
	state.VMID = vmID
	if reset7d.Valid {
		t := reset7d.Time
		state.Reset7d = &t
	}
	return state, true, nil
}

// TappoUpsertWindowSyncState 写入某 VM 最近一次官方利用率快照。
func (r *userSubscriptionRepository) TappoUpsertWindowSyncState(ctx context.Context, state service.TappoWindowSyncState) error {
	client := clientFromContext(ctx, r.client)
	var reset7d any
	if state.Reset7d != nil {
		reset7d = state.Reset7d.UTC()
	}
	_, err := client.ExecContext(ctx, `
		INSERT INTO tappo_vm2api_window_sync_state (vm_id, util_5h, util_7d, util_7d_oi, reset_7d, updated_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
		ON CONFLICT (vm_id) DO UPDATE SET
			util_5h = EXCLUDED.util_5h,
			util_7d = EXCLUDED.util_7d,
			util_7d_oi = EXCLUDED.util_7d_oi,
			reset_7d = EXCLUDED.reset_7d,
			updated_at = NOW()
	`, state.VMID, state.Util5h, state.Util7d, state.Util7dOi, reset7d)
	return err
}

// TappoUpsertGroupSharedWindow 写入每个分组的订阅级共享 5h 官方窗口快照。
func (r *userSubscriptionRepository) TappoUpsertGroupSharedWindow(ctx context.Context, snap service.TappoGroupSharedWindow) error {
	client := clientFromContext(ctx, r.client)
	var reset5h any
	if snap.Reset5h != nil {
		reset5h = snap.Reset5h.UTC()
	}
	_, err := client.ExecContext(ctx, `
		INSERT INTO tappo_group_shared_window (group_id, vm_id, utilization_5h, window_5h_cost, status_5h, reset_5h, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW())
		ON CONFLICT (group_id) DO UPDATE SET
			vm_id = EXCLUDED.vm_id,
			utilization_5h = EXCLUDED.utilization_5h,
			window_5h_cost = EXCLUDED.window_5h_cost,
			status_5h = EXCLUDED.status_5h,
			reset_5h = EXCLUDED.reset_5h,
			updated_at = NOW()
	`, snap.GroupID, snap.VMID, snap.Utilization5h, snap.WindowCost5hUSD, snap.Status5h, reset5h)
	return err
}
