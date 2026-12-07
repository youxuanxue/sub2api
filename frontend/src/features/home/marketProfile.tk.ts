export type HomepageProfile = 'current' | 'china-export'
export type FacadeId = 'tokenkey' | 'callmodel'

export interface SiteFacade {
  id: FacadeId
  brand: string
  apiOrigin: string
  humanOrigin: string
  homeProfile: HomepageProfile
}

export const CHINA_EXPORT_HOSTNAME = 'callmodel.io'
export const CHINA_EXPORT_APP_HOSTNAME = 'app.callmodel.io'
export const CHINA_EXPORT_API_ORIGIN = 'https://api.callmodel.io'
export const CHINA_EXPORT_BRAND = 'CallModel'
export const PRODUCT_ORIGIN = 'https://tokenkey.dev'
export const PRODUCT_HOSTNAME = 'tokenkey.dev'
export const PRODUCT_API_ORIGIN = 'https://api.tokenkey.dev'

function stripTrailingSlashes(value: string): string {
  return value.replace(/\/+$/, '')
}

const CALLMODEL_FACADE: SiteFacade = {
  id: 'callmodel',
  brand: CHINA_EXPORT_BRAND,
  apiOrigin: CHINA_EXPORT_API_ORIGIN,
  humanOrigin: `https://${CHINA_EXPORT_HOSTNAME}`,
  homeProfile: 'china-export',
}

const CALLMODEL_APP_FACADE: SiteFacade = {
  id: 'callmodel',
  brand: CHINA_EXPORT_BRAND,
  apiOrigin: CHINA_EXPORT_API_ORIGIN,
  humanOrigin: `https://${CHINA_EXPORT_APP_HOSTNAME}`,
  homeProfile: 'china-export',
}

const TOKENKEY_FACADE: SiteFacade = {
  id: 'tokenkey',
  brand: 'TokenKey',
  apiOrigin: PRODUCT_API_ORIGIN,
  humanOrigin: PRODUCT_ORIGIN,
  homeProfile: 'current',
}

export function normalizeHostname(hostname: string): string {
  return hostname.trim().toLowerCase().replace(/\.$/, '')
}

/** Single owner for dual-facade brand chrome + homepage narrative. */
export function resolveFacade(hostname: string): SiteFacade {
  const host = normalizeHostname(hostname)
  if (host === CHINA_EXPORT_HOSTNAME) return CALLMODEL_FACADE
  if (host === CHINA_EXPORT_APP_HOSTNAME) return CALLMODEL_APP_FACADE
  return TOKENKEY_FACADE
}

export function resolveHomepageProfile(hostname: string): HomepageProfile {
  return resolveFacade(hostname).homeProfile
}

/**
 * Chrome brand for sidebar / auth / document title / CCS providerName.
 * Hostname facade owns the paint — Settings site_name must never cross-contaminate
 * (prod may keep CallModel in site_name for email copy while tokenkey.dev stays TokenKey).
 * `settingsSiteName` is retained for call-site compatibility and ignored.
 */
export function resolveChromeBrand(hostname: string, _settingsSiteName?: string | null): string {
  return resolveFacade(hostname).brand
}

/**
 * Machine API base for Keys / Quickstart / CCS copy boards.
 * Production human hosts pin to facade.apiOrigin so Settings `api_base_url`
 * (CallModel commercial default) cannot paint api.callmodel.io onto tokenkey.dev.
 * Local/staging hosts keep Settings, then fallbackOrigin.
 */
export function resolveFacadeApiBaseUrl(
  hostname: string,
  settingsApiBaseUrl?: string | null,
  fallbackOrigin?: string | null,
): string {
  const host = normalizeHostname(hostname)
  if (host === CHINA_EXPORT_HOSTNAME || host === CHINA_EXPORT_APP_HOSTNAME) {
    return CHINA_EXPORT_API_ORIGIN
  }
  if (host === PRODUCT_HOSTNAME) {
    return PRODUCT_API_ORIGIN
  }
  const fromSettings = stripTrailingSlashes((settingsApiBaseUrl || '').trim())
  if (fromSettings) {
    return fromSettings
  }
  return stripTrailingSlashes((fallbackOrigin || '').trim())
}

/**
 * Former cross-facade kick to tokenkey.dev — removed under dual-facade.
 * Kept as a named no-op so call sites/tests fail closed if reintroduced incorrectly.
 */
export function resolveGlobalProductRedirect(_hostname: string, _fullPath: string): string | null {
  return null
}
