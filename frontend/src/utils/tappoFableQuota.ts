import type { Group, UserSubscription } from '@/types'

export interface FableQuotaWindow {
  used: number
  limit: number
  /** tappo: 该系列周额度已满 → 5h 额度显示为满（不可用） */
  blocked?: boolean
}

export interface FableQuotaGroup {
  fiveHour: FableQuotaWindow
  weekly: FableQuotaWindow
}

export interface FableQuotaSnapshot {
  hasFable: boolean
  fable: FableQuotaGroup | null
  nonFable: FableQuotaGroup
}

export interface FlatSubscriptionQuotaInput {
  personal_totals?: boolean
  five_hour_usage_usd?: number | null
  five_hour_limit_usd?: number | null
  five_hour_fable_usage_usd?: number | null
  five_hour_fable_limit_usd?: number | null
  weekly_usage_usd?: number | null
  weekly_limit_usd?: number | null
  weekly_fable_usage_usd?: number | null
  weekly_fable_limit_usd?: number | null
}

function positive(value: number | null | undefined): number {
  return value != null && Number.isFinite(value) && value > 0 ? value : 0
}

/** 分组是否配置了 Fable 专属额度（5h 或 7d 任一）。 */
export function hasFableQuota(group: Group | null | undefined): boolean {
  if (!group) return false
  return positive(group.weekly_fable_limit_usd) > 0 || positive(group.five_hour_fable_limit_usd) > 0
}

/**
 * tappo: 某系列周额度已满时，把该系列 5h 显示为「满」（2026-12-24 规则：
 * 7 天额度满了则该系列 5h 也一直视为满，直到周额度重置；实际请求同样由周限闸拦截）。
 */
function applyWeeklyBlock(series: FableQuotaGroup): FableQuotaGroup {
  if (series.weekly.limit > 0 && series.weekly.used >= series.weekly.limit) {
    if (series.fiveHour.limit > 0) {
      return {
        weekly: series.weekly,
        fiveHour: { used: series.fiveHour.limit, limit: series.fiveHour.limit, blocked: true }
      }
    }
    return { weekly: series.weekly, fiveHour: { ...series.fiveHour, blocked: true } }
  }
  return series
}

/** 用扁平字段构造 Fable / 非 Fable 两池快照（同时适用于 /subscriptions 与 /v1/usage 响应）。 */
export function buildFableQuotaSnapshot(input: FlatSubscriptionQuotaInput): FableQuotaSnapshot {
  const total5hUsed = positive(input.five_hour_usage_usd)
  const total5hLimit = positive(input.five_hour_limit_usd)
  const fable5hUsed = positive(input.five_hour_fable_usage_usd)
  const fable5hLimit = positive(input.five_hour_fable_limit_usd)

  const total7dUsed = positive(input.weekly_usage_usd)
  const total7dLimit = positive(input.weekly_limit_usd)
  const fable7dUsed = positive(input.weekly_fable_usage_usd)
  const fable7dLimit = positive(input.weekly_fable_limit_usd)

  const hasFable = fable5hLimit > 0 || fable7dLimit > 0

  // The primary series is all models in this mode. The Fable row is a subset, never additive.
  if (input.personal_totals) {
    return {
      hasFable: fable7dLimit > 0,
      nonFable: { fiveHour: { used: total5hUsed, limit: total5hLimit }, weekly: { used: total7dUsed, limit: total7dLimit } },
      fable: fable7dLimit > 0 ? { fiveHour: { used: 0, limit: 0 }, weekly: { used: fable7dUsed, limit: fable7dLimit } } : null
    }
  }

  return {
    hasFable,
    fable: hasFable
      ? applyWeeklyBlock({
          fiveHour: { used: fable5hUsed, limit: fable5hLimit },
          weekly: { used: fable7dUsed, limit: fable7dLimit }
        })
      : null,
    nonFable: applyWeeklyBlock({
      fiveHour: {
        used: Math.max(total5hUsed - fable5hUsed, 0),
        limit: Math.max(total5hLimit - fable5hLimit, 0)
      },
      weekly: {
        used: Math.max(total7dUsed - fable7dUsed, 0),
        limit: Math.max(total7dLimit - fable7dLimit, 0)
      }
    })
  }
}

/** 从 /subscriptions 的 UserSubscription 构造两池快照。 */
export function buildFableQuotaFromSubscription(subscription: UserSubscription): FableQuotaSnapshot {
  return buildFableQuotaSnapshot({
    personal_totals: subscription.group?.personal_totals,
    five_hour_usage_usd: subscription.five_hour_usage_usd,
    five_hour_limit_usd: subscription.group?.five_hour_limit_usd,
    five_hour_fable_usage_usd: subscription.five_hour_fable_usage_usd,
    five_hour_fable_limit_usd: subscription.group?.five_hour_fable_limit_usd,
    weekly_usage_usd: subscription.weekly_usage_usd,
    weekly_limit_usd: subscription.group?.weekly_limit_usd,
    weekly_fable_usage_usd: subscription.weekly_fable_usage_usd,
    weekly_fable_limit_usd: subscription.group?.weekly_fable_limit_usd
  })
}
