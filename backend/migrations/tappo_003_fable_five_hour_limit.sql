-- tappo: 订阅分组 Fable 模型专属 5 小时限额与用量。
-- 与 five_hour_limit_usd / five_hour_usage_usd 共用 five_hour_window_start 窗口（同一 5h 时间轴），
-- 但 Fable 模型与非 Fable 模型分池计量：Fable 池用本文件的列，非 Fable 池 = 总量 − Fable 池。
ALTER TABLE groups
    ADD COLUMN IF NOT EXISTS five_hour_fable_limit_usd DECIMAL(20, 8) DEFAULT NULL;

COMMENT ON COLUMN groups.five_hour_fable_limit_usd IS '订阅分组 Fable 模型专属 5h 限额（USD），NULL 或 <=0 表示不单独限制';

ALTER TABLE user_subscriptions
    ADD COLUMN IF NOT EXISTS five_hour_fable_usage_usd DECIMAL(20, 10) NOT NULL DEFAULT 0;

COMMENT ON COLUMN user_subscriptions.five_hour_fable_usage_usd IS '当前 5 小时窗口内 Fable 模型用量（USD），随 five_hour_window_start 重置';

-- 初始值：按分组现有 5h/7d 限额比例折算 Fable 专属 5h 限额（仅回填一次，已有值不覆盖）。
UPDATE groups
SET five_hour_fable_limit_usd = ROUND(weekly_fable_limit_usd * five_hour_limit_usd / NULLIF(weekly_limit_usd, 0), 8)
WHERE five_hour_fable_limit_usd IS NULL
  AND weekly_fable_limit_usd IS NOT NULL AND weekly_fable_limit_usd > 0
  AND five_hour_limit_usd IS NOT NULL AND five_hour_limit_usd > 0
  AND weekly_limit_usd IS NOT NULL AND weekly_limit_usd > 0;
