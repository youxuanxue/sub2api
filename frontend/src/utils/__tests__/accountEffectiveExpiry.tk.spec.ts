import { describe, expect, it } from 'vitest'

import {
  getAccountExpiryRemainingDays,
  getAccountExpiryUrgency,
  parseAccountExpiryStringMs,
  resolveAccountEffectiveExpiryMs
} from '../accountEffectiveExpiry.tk'

describe('accountEffectiveExpiry.tk', () => {
  const nowMs = Date.parse('2026-12-16T06:00:00Z')

  it('prefers direct unix expires_at over subscription_expires_at and parent_subscription_expires_at', () => {
    const directUnix = Math.floor(Date.parse('2026-12-18T00:00:00Z') / 1000)
    expect(
      resolveAccountEffectiveExpiryMs({
        expires_at: directUnix,
        credentials: { subscription_expires_at: '2027-02-01T00:00:00Z' },
        parent_subscription_expires_at: '2027-03-01T00:00:00Z'
      })
    ).toBe(directUnix * 1000)
  })

  it('falls back to credentials.subscription_expires_at when expires_at is null', () => {
    expect(
      resolveAccountEffectiveExpiryMs({
        expires_at: null,
        credentials: { subscription_expires_at: '2026-12-17T05:34:23+00:00' },
        parent_subscription_expires_at: '2027-01-05T00:00:00Z'
      })
    ).toBe(Date.parse('2026-12-17T05:34:23+00:00'))
  })

  it('falls back to parent_subscription_expires_at when self credentials are absent or malformed', () => {
    expect(
      resolveAccountEffectiveExpiryMs({
        expires_at: null,
        credentials: { subscription_expires_at: 'not-a-timestamp' },
        parent_subscription_expires_at: '2026-12-19T00:00:00Z'
      })
    ).toBe(Date.parse('2026-12-19T00:00:00Z'))
  })

  it('returns null for missing or malformed timestamps', () => {
    expect(parseAccountExpiryStringMs(null)).toBeNull()
    expect(parseAccountExpiryStringMs('')).toBeNull()
    expect(parseAccountExpiryStringMs('12345')).toBeNull()
    expect(parseAccountExpiryStringMs('2026-99-99T00:00:00Z')).toBeNull()
    expect(resolveAccountEffectiveExpiryMs({ expires_at: null, credentials: {} })).toBeNull()
  })

  it('classifies urgency and remaining days across expired, <=3d soon, normal, and none', () => {
    const expired = { expires_at: null, credentials: { subscription_expires_at: '2026-12-16T05:59:59Z' } }
    expect(getAccountExpiryUrgency(expired, nowMs)).toBe('expired')
    expect(getAccountExpiryRemainingDays(expired, nowMs)).toBe(0)

    const withinOneDay = { expires_at: null, credentials: { subscription_expires_at: '2026-12-17T05:34:23+00:00' } }
    expect(getAccountExpiryUrgency(withinOneDay, nowMs)).toBe('soon')
    expect(getAccountExpiryRemainingDays(withinOneDay, nowMs)).toBe(1)

    const exactThreeDays = { expires_at: null, credentials: { subscription_expires_at: '2026-12-19T06:00:00Z' } }
    expect(getAccountExpiryUrgency(exactThreeDays, nowMs)).toBe('soon')
    expect(getAccountExpiryRemainingDays(exactThreeDays, nowMs)).toBe(3)

    const beyondThreeDays = { expires_at: null, credentials: { subscription_expires_at: '2026-12-20T00:00:00Z' } }
    expect(getAccountExpiryUrgency(beyondThreeDays, nowMs)).toBe('normal')
    expect(getAccountExpiryRemainingDays(beyondThreeDays, nowMs)).toBe(4)

    expect(getAccountExpiryUrgency({ expires_at: null }, nowMs)).toBe('none')
  })
})
