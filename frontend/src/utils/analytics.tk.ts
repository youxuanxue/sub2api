/**
 * Lightweight GA4 & Google Ads attribution / conversion tracker for CallModel facade.
 * - Captures incoming utm_* / gclid / gbraid / wbraid / ref / aff / promo / lang query params into localStorage.
 * - Defaults GA4 measurement ID to CallModel's G-PDZXB89J5Y strictly on the CallModel facade
 *   (app.callmodel.io / callmodel.io) so tokenkey.dev stays completely untouched.
 * - Configures cross-domain GA4 linker between callmodel.io and app.callmodel.io.
 * - Deduplicates purchase events per session to prevent double-counting on refresh.
 */
import { resolveFacade } from '@/features/home/marketProfile.tk'

export const CALLMODEL_DEFAULT_GA4_ID = 'G-PDZXB89J5Y'
const CALLMODEL_LINKER_DOMAINS = ['callmodel.io', 'app.callmodel.io']

const ATTRIBUTION_STORAGE_KEY = 'callmodel_ads_attribution_v1'
const TRACKED_EVENTS_STORAGE_KEY = 'callmodel_ads_tracked_events_v1'
const ATTRIBUTION_KEYS = [
  'utm_source',
  'utm_medium',
  'utm_campaign',
  'utm_term',
  'utm_content',
  'gclid',
  'gbraid',
  'wbraid',
  'ref',
  'aff',
  'aff_code',
  'promo',
  'lang',
] as const

export type AttributionParams = Partial<Record<(typeof ATTRIBUTION_KEYS)[number], string>>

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

export function resolveAnalyticsIds(hostname?: string): {
  ga4Id: string
  gadsId: string
  isCallModelFacade: boolean
} {
  const host = hostname ?? (typeof window !== 'undefined' ? window.location.hostname : '')
  const isCallModelFacade = resolveFacade(host).id === 'callmodel'
  const envGa4Id = readEnv('VITE_GA4_ID')
  const ga4Id = envGa4Id || (isCallModelFacade ? CALLMODEL_DEFAULT_GA4_ID : '')
  const gadsId = readEnv('VITE_GOOGLE_ADS_ID')
  return { ga4Id, gadsId, isCallModelFacade }
}

export function __resetAnalyticsStateForTests(): void {
  gtagBootstrapped = false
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

export function initGoogleTagIfConfigured(hostname?: string): void {
  if (typeof window === 'undefined' || typeof document === 'undefined' || gtagBootstrapped) return

  const { ga4Id, gadsId, isCallModelFacade } = resolveAnalyticsIds(hostname)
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
  if (isCallModelFacade) {
    window.gtag('set', 'linker', { domains: CALLMODEL_LINKER_DOMAINS })
  }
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
