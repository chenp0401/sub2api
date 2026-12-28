package repository

import (
	"context"
	"database/sql"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// tappo: Fable 周子上限与订阅页共享 5h 快照的只读/填充仓储实现。
// 新增列与表通过原生 SQL 访问，不改上游 ent schema；写入由计费流水、周重置与
// vm2api 窗口同步协程直接维护。

// TappoGetFableWeeklyLimit 读取订阅所属分组的 Fable 周子上限与当前订阅的 Fable 周用量。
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

// tappoSharedWindowStaleAfter 超过该时间未更新则前端展示为“状态待确认”。
const tappoSharedWindowStaleAfter = 2 * time.Minute


// tappoFillPersonalFiveHourUsage 计算当前用户在当前官方 5h 窗口内的用量与占比。
// 窗口边界取共享快照的 reset_5h - 5h；reset 缺失/已过期/窗口成本为 0 时标记不可用，
// 不影响共享 5h 快照展示。占比是基于 usage_logs.actual_cost 的只读估算，不参与限额。
func tappoFillPersonalFiveHourUsage(ctx context.Context, client *dbent.Client, subscriptionID int64, snap *service.SharedFiveHourWindow, now time.Time) {
	if snap == nil || snap.Reset5hAt == nil || !snap.Reset5hAt.After(now) || snap.WindowCost5hUSD <= 0 {
		return
	}
	windowStart := snap.Reset5hAt.Add(-5 * time.Hour)
	rows, err := client.QueryContext(ctx, `
		SELECT COALESCE(SUM(actual_cost), 0)
		FROM usage_logs
		WHERE subscription_id = $1
			AND created_at >= $2
			AND created_at <= NOW()
	`, subscriptionID, windowStart.UTC())
	if err != nil {
		return
	}
	defer rows.Close()
	if !rows.Next() {
		return
	}
	var personalCost sql.NullFloat64
	if err := rows.Scan(&personalCost); err != nil {
		return
	}
	cost := personalCost.Float64
	if cost < 0 {
		cost = 0
	}
	share := cost / snap.WindowCost5hUSD * 100
	if share < 0 {
		share = 0
	}
	if share > 100 {
		share = 100
	}
	official := snap.Utilization5h * 100 * (share / 100)
	if official < 0 {
		official = 0
	}
	if official > 100 {
		official = 100
	}
	snap.PersonalUsageAvailable = true
	snap.PersonalCostUSD = cost
	snap.PersonalSharePct = share
	snap.PersonalOfficialPct = official
}

// TappoFillUserSubscriptionExtras 批量为订阅列表/进度补齐展示字段：
//   - user_subscriptions.weekly_fable_usage_usd
//   - 订阅 Group.WeeklyFableLimitUSD
//   - tappo_group_shared_window 共享 5h 快照（利用率、窗口成本、状态、reset_5h）
//
// 仅影响返回数据；任何读取失败都保持零值，不影响订阅列表本身。
func (r *userSubscriptionRepository) TappoFillUserSubscriptionExtras(ctx context.Context, subs []*service.UserSubscription) error {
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
		SELECT id, COALESCE(weekly_fable_usage_usd, 0)
		FROM user_subscriptions
		WHERE id = ANY($1)
	`, pq.Array(subIDs))
	if err != nil {
		return err
	}
	defer rows.Close()
	fableUsageByID := make(map[int64]float64, len(subIDs))
	for rows.Next() {
		var (
			id    int64
			usage sql.NullFloat64
		)
		if err := rows.Scan(&id, &usage); err != nil {
			return err
		}
		fableUsageByID[id] = usage.Float64
	}
	if err := rows.Err(); err != nil {
		return err
	}

	grows, err := client.QueryContext(ctx, `
		SELECT id, weekly_fable_limit_usd
		FROM groups
		WHERE id = ANY($1)
	`, pq.Array(groupIDs))
	if err != nil {
		return err
	}
	defer grows.Close()
	fableLimitByGroup := make(map[int64]*float64, len(groupIDs))
	for grows.Next() {
		var (
			id    int64
			limit sql.NullFloat64
		)
		if err := grows.Scan(&id, &limit); err != nil {
			return err
		}
		if limit.Valid {
			v := limit.Float64
			fableLimitByGroup[id] = &v
		}
	}
	if err := grows.Err(); err != nil {
		return err
	}

	type sharedRow struct {
		vmID        string
		util5h      float64
		windowCost  float64
		status5h    string
		reset5h     *time.Time
		updatedAt   time.Time
	}
	sharedByGroup := make(map[int64]sharedRow, len(groupIDs))
	srows, err := client.QueryContext(ctx, `
		SELECT group_id, vm_id, utilization_5h, window_5h_cost, status_5h, reset_5h, updated_at
		FROM tappo_group_shared_window
		WHERE group_id = ANY($1)
	`, pq.Array(groupIDs))
	if err != nil {
		// 表可能尚未迁移：展示字段缺失不应影响订阅主接口
		srows = nil
	} else {
		defer srows.Close()
		for srows.Next() {
			var (
				gid      int64
				vmID     sql.NullString
				util5h   sql.NullFloat64
				cost     sql.NullFloat64
				status   sql.NullString
				reset5h  sql.NullTime
				updated  sql.NullTime
			)
			if err := srows.Scan(&gid, &vmID, &util5h, &cost, &status, &reset5h, &updated); err != nil {
				srows = nil
				break
			}
			sr := sharedRow{
				vmID:       vmID.String,
				util5h:     util5h.Float64,
				windowCost: cost.Float64,
				status5h:   status.String,
				updatedAt:  updated.Time,
			}
			if reset5h.Valid {
				t := reset5h.Time
				sr.reset5h = &t
			}
			sharedByGroup[gid] = sr
		}
	}
	now := time.Now()
	for _, sub := range subs {
		if sub == nil {
			continue
		}
		if usage, ok := fableUsageByID[sub.ID]; ok {
			sub.WeeklyFableUsageUSD = usage
		}
		if sub.Group != nil {
			if limit, ok := fableLimitByGroup[sub.GroupID]; ok {
				sub.Group.WeeklyFableLimitUSD = limit
			}
		}
		if sr, ok := sharedByGroup[sub.GroupID]; ok {
			snap := &service.SharedFiveHourWindow{
				Available:       sr.status5h == "allowed",
				Status:          sr.status5h,
				Utilization5h:   sr.util5h,
				WindowCost5hUSD: sr.windowCost,
				Reset5hAt:       sr.reset5h,
				UpdatedAt:       sr.updatedAt,
			}
			snap.Stale = snap.IsStaleAt(now, tappoSharedWindowStaleAfter)
			tappoFillPersonalFiveHourUsage(ctx, client, sub.ID, snap, now)
			sub.SharedFiveHour = snap
		}
	}
	return nil
}
