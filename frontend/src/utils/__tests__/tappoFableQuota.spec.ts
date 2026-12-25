import { describe, expect, it } from 'vitest'
import { buildFableQuotaSnapshot } from '../tappoFableQuota'

describe('tappoFableQuota', () => {
  it('marks 5h as full when the series weekly quota is exhausted', () => {
    const snap = buildFableQuotaSnapshot({
      five_hour_usage_usd: 21.19,
      five_hour_limit_usd: 184.97,
      five_hour_fable_usage_usd: 0,
      five_hour_fable_limit_usd: 64.14,
      weekly_usage_usd: 956.77,
      weekly_limit_usd: 1055.49,
      weekly_fable_usage_usd: 251.03,
      weekly_fable_limit_usd: 431.31
    })
    // non-Fable: weekly used 705.74 >= limit 624.18 → 5h blocked & shown full
    expect(snap.nonFable.weekly.used).toBeCloseTo(705.74, 2)
    expect(snap.nonFable.weekly.limit).toBeCloseTo(624.18, 2)
    expect(snap.nonFable.fiveHour.blocked).toBe(true)
    expect(snap.nonFable.fiveHour.used).toBeCloseTo(snap.nonFable.fiveHour.limit, 6)
    // Fable: 251.03 / 431.31 not exhausted → unchanged
    expect(snap.fable?.weekly.used).toBeCloseTo(251.03, 2)
    expect(snap.fable?.fiveHour.blocked).toBeUndefined()
    expect(snap.fable?.fiveHour.used).toBeCloseTo(0, 6)
  })

  it('shows all-model totals and only a nested Fable week for an opted-in group', () => {
    const snap = buildFableQuotaSnapshot({ personal_totals: true, five_hour_limit_usd: 174.25, five_hour_usage_usd: 125,
      weekly_limit_usd: 890.31, weekly_usage_usd: 800, weekly_fable_limit_usd: 298.20, weekly_fable_usage_usd: 298.20,
      five_hour_fable_limit_usd: 55.81, five_hour_fable_usage_usd: 60 })
    expect(snap.nonFable.weekly).toEqual({ used: 800, limit: 890.31 })
    expect(snap.nonFable.fiveHour).toEqual({ used: 125, limit: 174.25 })
    expect(snap.fable?.weekly).toEqual({ used: 298.20, limit: 298.20 })
    expect(snap.fable?.fiveHour.limit).toBe(0)
  })

  it('falls back to totals when Fable quota is not configured', () => {
    const snap = buildFableQuotaSnapshot({
      five_hour_usage_usd: 10,
      five_hour_limit_usd: 100,
      weekly_usage_usd: 50,
      weekly_limit_usd: 200
    })
    expect(snap.hasFable).toBe(false)
    expect(snap.fable).toBeNull()
    expect(snap.nonFable.weekly.used).toBe(50)
    expect(snap.nonFable.fiveHour.used).toBe(10)
  })
})
