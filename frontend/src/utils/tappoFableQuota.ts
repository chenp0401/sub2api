// tappo: 按模型系列拆分订阅额度（Fable 池 / 非 Fable 池 各一套 5h + 7d）。
// 后端口径：groups.five_hour_limit_usd / weekly_limit_usd 为总量池，groups.five_hour_fable_limit_usd /
// weekly_fable_limit_usd 为 Fable 专属池；非 Fable 池 = 总量 − Fable 池（不小于 0）。
import type { Group, UserSubscription } from '@/types'

export interface QuotaWindowPair {
  used: number
  limit: number
}

export interface FableQuotaGroup {
  fiveHour: QuotaWindowPair
  weekly: QuotaWindowPair
}

export interface FableQuotaSnapshot {
  hasFable: boolean
  fable: FableQuotaGroup | null
  nonFable: FableQuotaGroup
}

export interface FlatSubscriptionQuotaInput {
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

  return {
    hasFable,
    fable: hasFable
      ? {
          fiveHour: { used: fable5hUsed, limit: fable5hLimit },
          weekly: { used: fable7dUsed, limit: fable7dLimit }
        }
      : null,
    nonFable: {
      fiveHour: {
        used: Math.max(total5hUsed - fable5hUsed, 0),
        limit: Math.max(total5hLimit - fable5hLimit, 0)
      },
      weekly: {
        used: Math.max(total7dUsed - fable7dUsed, 0),
        limit: Math.max(total7dLimit - fable7dLimit, 0)
      }
    }
  }
}

/** 从 /subscriptions 的 UserSubscription 构造两池快照。 */
export function buildFableQuotaFromSubscription(subscription: UserSubscription): FableQuotaSnapshot {
  return buildFableQuotaSnapshot({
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
