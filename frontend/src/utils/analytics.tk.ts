/**
 * Lightweight GA4 & Google Ads attribution / conversion tracker for CallModel facade.
 * - Captures incoming utm_* / gclid / ref / lang query params into localStorage.
 * - Loads gtag.js lazily when VITE_GA4_ID or VITE_GOOGLE_ADS_ID is configured (or uses existing window.gtag).
 * - Deduplicates sign_up / purchase events per session to prevent double-counting on refresh.
 */

const ATTRIBUTION_STORAGE_KEY = 'callmodel_ads_attribution_v1'
const TRACKED_EVENTS_STORAGE_KEY = 'callmodel_ads_tracked_events_v1'
const ATTRIBUTION_KEYS = [
  'utm_source',
  'utm_medium',
  'utm_campaign',
  'utm_term',
  'utm_content',
  'gclid',
  'ref',
  'lang',
] as const

export interface AttributionParams {
  utm_source?: string
  utm_medium?: string
  utm_campaign?: string
  utm_term?: string
  utm_content?: string
  gclid?: string
  ref?: string
  lang?: string
}

export interface PurchaseConversionPayload {
  transactionId: string
  value: number
  currency?: string
  paymentType?: string
}

declare global {
  interface Window {
    dataLayer?: unknown[]
    gtag?: (...args: unknown[]) => void
  }
}

let gtagBootstrapped = false

function readEnv(key: string): string {
  const env = (import.meta as unknown as { env?: Record<string, string | undefined> }).env
  return (env?.[key] || '').trim()
}

export function getStoredAttribution(): AttributionParams {
  if (typeof window === 'undefined') return {}
  try {
    const raw = window.localStorage.getItem(ATTRIBUTION_STORAGE_KEY)
    if (!raw) return {}
    const parsed = JSON.parse(raw)
    return parsed && typeof parsed === 'object' ? (parsed as AttributionParams) : {}
  } catch {
    return {}
  }
}

export function captureAttributionParams(search?: string): AttributionParams {
  if (typeof window === 'undefined') return {}
  const query = search ?? window.location.search
  const params = new URLSearchParams(query)
  const existing = getStoredAttribution()
  const next: AttributionParams = { ...existing }
  let updated = false

  for (const key of ATTRIBUTION_KEYS) {
    const val = params.get(key)?.trim()
    if (val) {
      next[key] = val
      updated = true
    }
  }

  if (updated) {
    try {
      window.localStorage.setItem(ATTRIBUTION_STORAGE_KEY, JSON.stringify(next))
    } catch {
      // Ignore storage quota or private-mode failures.
    }
  }
  return next
}

export function initGoogleTagIfConfigured(): void {
  if (typeof window === 'undefined' || typeof document === 'undefined' || gtagBootstrapped) return

  const ga4Id = readEnv('VITE_GA4_ID')
  const gadsId = readEnv('VITE_GOOGLE_ADS_ID')
  const primaryId = ga4Id || gadsId
  if (!primaryId) return

  gtagBootstrapped = true
  window.dataLayer = window.dataLayer || []
  if (typeof window.gtag !== 'function') {
    window.gtag = function gtag(...args: unknown[]) {
      window.dataLayer?.push(args)
    }
  }

  const scriptSrc = `https://www.googletagmanager.com/gtag/js?id=${encodeURIComponent(primaryId)}`
  if (!document.querySelector(`script[src="${scriptSrc}"]`)) {
    const script = document.createElement('script')
    script.async = true
    script.src = scriptSrc
    document.head.appendChild(script)
  }

  window.gtag('js', new Date())
  if (ga4Id) window.gtag('config', ga4Id)
  if (gadsId) window.gtag('config', gadsId)
}

function hasTrackedOnce(dedupeKey: string): boolean {
  if (typeof window === 'undefined') return false
  try {
    const raw = window.sessionStorage.getItem(TRACKED_EVENTS_STORAGE_KEY)
    const set: string[] = raw ? JSON.parse(raw) : []
    return Array.isArray(set) && set.includes(dedupeKey)
  } catch {
    return false
  }
}

function markTrackedOnce(dedupeKey: string): void {
  if (typeof window === 'undefined') return
  try {
    const raw = window.sessionStorage.getItem(TRACKED_EVENTS_STORAGE_KEY)
    const set: string[] = raw ? JSON.parse(raw) : []
    if (!set.includes(dedupeKey)) {
      set.push(dedupeKey)
      window.sessionStorage.setItem(TRACKED_EVENTS_STORAGE_KEY, JSON.stringify(set.slice(-50)))
    }
  } catch {
    // Ignore storage failures.
  }
}

export function trackSignUpConversion(method = 'email'): void {
  if (typeof window === 'undefined') return
  initGoogleTagIfConfigured()
  if (typeof window.gtag !== 'function') return

  const attribution = getStoredAttribution()
  window.gtag('event', 'sign_up', {
    method,
    ...attribution,
  })

  const gadsId = readEnv('VITE_GOOGLE_ADS_ID')
  const signupLabel = readEnv('VITE_GADS_SIGNUP_LABEL')
  if (gadsId && signupLabel) {
    window.gtag('event', 'conversion', {
      send_to: `${gadsId}/${signupLabel}`,
    })
  }
}

export function trackPurchaseConversion(payload: PurchaseConversionPayload): void {
  if (typeof window === 'undefined') return
  const txId = String(payload.transactionId || '').trim()
  const value = Number(payload.value)
  if (!txId || !Number.isFinite(value) || value <= 0) return

  const dedupeKey = `purchase:${txId}`
  if (hasTrackedOnce(dedupeKey)) return

  initGoogleTagIfConfigured()
  if (typeof window.gtag !== 'function') return

  markTrackedOnce(dedupeKey)
  const currency = (payload.currency || 'USD').toUpperCase()
  const attribution = getStoredAttribution()

  window.gtag('event', 'purchase', {
    transaction_id: txId,
    value,
    currency,
    payment_type: payload.paymentType || undefined,
    ...attribution,
  })

  const gadsId = readEnv('VITE_GOOGLE_ADS_ID')
  const purchaseLabel = readEnv('VITE_GADS_PURCHASE_LABEL')
  if (gadsId && purchaseLabel) {
    window.gtag('event', 'conversion', {
      send_to: `${gadsId}/${purchaseLabel}`,
      value,
      currency,
      transaction_id: txId,
    })
  }
}
