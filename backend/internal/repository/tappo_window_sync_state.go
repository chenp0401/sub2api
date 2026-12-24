package repository

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// tappo: vm2api 窗口同步的官方利用率状态与「官方清零」用量重置持久化方法。
// 语义见 service/tappo_vm2api_window_sync.go。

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

// TappoClearSubscriptionUsageForWindowSync 在官方用量清零（重置卡或周窗口自然重置）时，按需
// 把订阅的周/周 Fable/5 小时用量字段置 0；窗口起点保持不变。仅当至少一个字段实际由非 0 变 0
// 时返回 true。
func (r *userSubscriptionRepository) TappoClearSubscriptionUsageForWindowSync(ctx context.Context, subscriptionID int64, weekly, weeklyFable, fiveHour bool) (bool, error) {
	client := clientFromContext(ctx, r.client)
	res, err := client.ExecContext(ctx, `
		UPDATE user_subscriptions
		SET weekly_usage_usd = CASE WHEN $2 THEN 0 ELSE weekly_usage_usd END,
			weekly_fable_usage_usd = CASE WHEN $3 THEN 0 ELSE weekly_fable_usage_usd END,
			five_hour_usage_usd = CASE WHEN $4 THEN 0 ELSE five_hour_usage_usd END,
			five_hour_fable_usage_usd = CASE WHEN $4 THEN 0 ELSE five_hour_fable_usage_usd END,
			updated_at = NOW()
		WHERE id = $1
			AND deleted_at IS NULL
			AND (
				($2 AND weekly_usage_usd <> 0)
				OR ($3 AND weekly_fable_usage_usd <> 0)
				OR ($4 AND (five_hour_usage_usd <> 0 OR five_hour_fable_usage_usd <> 0))
			)
	`, subscriptionID, weekly, weeklyFable, fiveHour)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}
