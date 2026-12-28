-- tappo: 订阅共享 5h 官方窗口快照（供用户订阅页只读展示）。
-- 每个分组一行：由 vm2api 窗口同步协程按 TAPPO_VM2API_WINDOW_SYNC_* 目标写入；
-- 字段直接来自 vm2api 面板：官方利用率、当前 5h 窗口成本、状态、reset_5h 与更新时间。
CREATE TABLE IF NOT EXISTS tappo_group_shared_window (
    group_id         BIGINT PRIMARY KEY,
    vm_id            VARCHAR(64) NOT NULL,
    utilization_5h   DOUBLE PRECISION NOT NULL DEFAULT 0,
    window_5h_cost   DOUBLE PRECISION NOT NULL DEFAULT 0,
    status_5h        VARCHAR(32) NOT NULL DEFAULT '',
    reset_5h         TIMESTAMPTZ,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE tappo_group_shared_window IS 'tappo: 每分组订阅级共享 5h 官方窗口快照（只读展示）';
