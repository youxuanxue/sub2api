export const ACCOUNT_EXPIRY_SOON_DAYS = 3
export const EXPIRES_COL_VISIBLE_MIGRATION_KEY = 'tk-account-expires-col-visible-v1'

const DAY_MS = 86_400_000

export interface AccountEffectiveExpirySource {
  expires_at?: number | null
  auto_pause_on_expired?: boolean
  credentials?: Record<string, unknown> | null
  parent_subscription_expires_at?: string | null
}

export type AccountExpiryUrgency = 'none' | 'normal' | 'soon' | 'expired'

export function parseAccountExpiryStringMs(raw: unknown): number | null {
  if (typeof raw !== 'string') return null
  const trimmed = raw.trim()
  if (!/^\d{4}-\d{2}-\d{2}/.test(trimmed)) return null
  const parsed = Date.parse(trimmed)
  return Number.isFinite(parsed) ? parsed : null
}

/**
 * Resolves an account's effective expiration timestamp (epoch milliseconds):
 *  1. account.expires_at (Unix seconds)
 *  2. account.credentials.subscription_expires_at (ISO-8601 / RFC3339 string)
 *  3. account.parent_subscription_expires_at (inherited shadow parent ISO-8601 / RFC3339 string)
 */
export function resolveAccountEffectiveExpiryMs(
  account: AccountEffectiveExpirySource | null | undefined
): number | null {
  if (!account) return null

  if (typeof account.expires_at === 'number' && Number.isFinite(account.expires_at) && account.expires_at > 0) {
    return account.expires_at * 1000
  }

  const selfSub = parseAccountExpiryStringMs(account.credentials?.subscription_expires_at)
  if (selfSub !== null) return selfSub

  const parentSub = parseAccountExpiryStringMs(account.parent_subscription_expires_at)
  if (parentSub !== null) return parentSub

  return null
}

export function getAccountExpiryUrgency(
  account: AccountEffectiveExpirySource | null | undefined,
  nowMs = Date.now()
): AccountExpiryUrgency {
  const expiryMs = resolveAccountEffectiveExpiryMs(account)
  if (expiryMs === null) return 'none'
  if (expiryMs <= nowMs) return 'expired'
  if (expiryMs - nowMs <= ACCOUNT_EXPIRY_SOON_DAYS * DAY_MS) return 'soon'
  return 'normal'
}

export function getAccountExpiryRemainingDays(
  account: AccountEffectiveExpirySource | null | undefined,
  nowMs = Date.now()
): number {
  const expiryMs = resolveAccountEffectiveExpiryMs(account)
  if (expiryMs === null || expiryMs <= nowMs) return 0
  return Math.max(1, Math.ceil((expiryMs - nowMs) / DAY_MS))
}
