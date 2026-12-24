-- tappo: vm2api 窗口同步的官方利用率快照状态（每 VM 一行）。
-- 用于识别「重置卡」等官方用量清零事件：官方 utilization_7d / utilization_7d_oi / utilization_5h
-- 从 ≥1% 掉回 0 时，即使 reset_7d 没有变化（重置卡不移动周窗口结束时间），窗口同步也要把
-- 对应订阅的周/5 小时用量清零。状态落库保证进程重启期间发生的清零跳变不会漏检。
CREATE TABLE IF NOT EXISTS tappo_vm2api_window_sync_state (
    vm_id      VARCHAR(64) PRIMARY KEY,
    util_5h    DOUBLE PRECISION NOT NULL DEFAULT 0,
    util_7d    DOUBLE PRECISION NOT NULL DEFAULT 0,
    util_7d_oi DOUBLE PRECISION NOT NULL DEFAULT 0,
    reset_7d   TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE tappo_vm2api_window_sync_state IS 'tappo: vm2api 窗口同步最近一次观察到的官方利用率快照（用于识别重置卡清零）';
