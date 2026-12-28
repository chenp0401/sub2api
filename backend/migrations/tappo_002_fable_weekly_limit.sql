-- tappo: 订阅分组 Fable 模型专属周限额。
-- 窗口复用 user_subscriptions.weekly_window_start（已由 TAPPO_VM2API_WINDOW_SYNC 对齐到 vm2api reset_7d）。
ALTER TABLE groups
    ADD COLUMN IF NOT EXISTS weekly_fable_limit_usd DECIMAL(20, 8) DEFAULT NULL;

COMMENT ON COLUMN groups.weekly_fable_limit_usd IS '订阅分组 Fable 模型专属周限额（USD），NULL 或 <=0 表示不单独限制';

ALTER TABLE user_subscriptions
    ADD COLUMN IF NOT EXISTS weekly_fable_usage_usd DECIMAL(20, 10) NOT NULL DEFAULT 0;

COMMENT ON COLUMN user_subscriptions.weekly_fable_usage_usd IS '当前周窗口内 Fable 模型用量（USD），随 weekly_window_start 重置';
