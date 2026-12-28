export type HomepageProfile = 'current' | 'china-export' | 'cn-enterprise'
export type FacadeId = 'tokenkey' | 'callmodel' | 'cn-gateway' | (string & {})
export type FacadeSkinId = '02' | '03' | '04' | '06'

export interface SiteFacade {
  id: FacadeId
  brand: string
  apiOrigin: string
  humanOrigin: string
  homeProfile: HomepageProfile
}

export interface FacadeThemeMeta {
  skinId: FacadeSkinId
  logoUrl: string | null
  keyPrefix: string
}

export interface ExtraBrandFacadeEntry {
  facade: SiteFacade
  skinId: FacadeSkinId
  logoUrl: string | null
  keyPrefix: string
}

export const CHINA_EXPORT_HOSTNAME = 'callmodel.io'
export const CHINA_EXPORT_APP_HOSTNAME = 'app.callmodel.io'
export const CHINA_EXPORT_API_ORIGIN = 'https://api.callmodel.io'
export const CHINA_EXPORT_BRAND = 'CallModel'
export const CN_GATEWAY_HOSTNAME = 'api.galaxywaveai.com'
export const CN_GATEWAY_API_ORIGIN = 'https://api.galaxywaveai.com'
export const CN_GATEWAY_BRAND = 'Enterprise AI Gateway'
export const PRODUCT_ORIGIN = 'https://tokenkey.dev'
export const PRODUCT_HOSTNAME = 'tokenkey.dev'
export const PRODUCT_API_ORIGIN = 'https://api.tokenkey.dev'

// Pre-encoded base64 SVG brand marks so they work identically in browser, SSR,
// and Node/jsdom tests while passing sanitizeUrl(..., { allowDataUrl: true }).
// 02 Sky Robin (#00969E) rounded badge with geometric "C" vector mark.
const CALLMODEL_LOGO_DATA_URL =
  'data:image/svg+xml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHZpZXdCb3g9IjAgMCA2NCA2NCIgd2lkdGg9IjY0IiBoZWlnaHQ9IjY0IiBmaWxsPSJub25lIj48cmVjdCB3aWR0aD0iNjQiIGhlaWdodD0iNjQiIHJ4PSIxNiIgZmlsbD0iIzAwOTY5RSIvPjxwYXRoIGQ9Ik00NCAyMS41QTE1LjUgMTUuNSAwIDEgMCA0NCA0Mi41IiBzdHJva2U9IiNGRkZGRkYiIHN0cm9rZS13aWR0aD0iNyIgc3Ryb2tlLWxpbmVjYXA9InJvdW5kIi8+PGNpcmNsZSBjeD0iNDQiIGN5PSIzMiIgcj0iNCIgZmlsbD0iI0NDRkJGMSIvPjwvc3ZnPg=='

// 03 Washi Klein Blue (#1E40FF) rounded badge with stacked-gateway vector mark.
const CN_GATEWAY_LOGO_DATA_URL =
  'data:image/svg+xml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciIHZpZXdCb3g9IjAgMCA2NCA2NCIgd2lkdGg9IjY0IiBoZWlnaHQ9IjY0IiBmaWxsPSJub25lIj48cmVjdCB3aWR0aD0iNjQiIGhlaWdodD0iNjQiIHJ4PSIxNiIgZmlsbD0iIzFFNDBGRiIvPjxyZWN0IHg9IjE2IiB5PSIxNyIgd2lkdGg9IjMyIiBoZWlnaHQ9IjciIHJ4PSIzLjUiIGZpbGw9IiNGRkZGRkYiLz48cmVjdCB4PSIxNiIgeT0iMjguNSIgd2lkdGg9IjI0IiBoZWlnaHQ9IjciIHJ4PSIzLjUiIGZpbGw9IiNEQkVBRkUiLz48cmVjdCB4PSIxNiIgeT0iNDAiIHdpZHRoPSIzMiIgaGVpZ2h0PSI3IiByeD0iMy41IiBmaWxsPSIjRkZGRkZGIi8+PGNpcmNsZSBjeD0iNDUiIGN5PSIzMiIgcj0iMy41IiBmaWxsPSIjOTNDNUZEIi8+PC9zdmc+'

/**
 * Extensible zero-link registry for additional overseas ad / OEM brand domains.
 * Keyed by normalized hostname (lowercase, no trailing dot).
 *
 * Adding one entry registers a new isolated brand domain across facade resolution,
 * API base pinning, skin selection, logo/favicon override, and key prefix display:
 *
 *   'app.example-ai.io': {
 *     facade: {
 *       id: 'example-ai',
 *       brand: 'ExampleAI',
 *       apiOrigin: 'https://api.example-ai.io',
 *       humanOrigin: 'https://app.example-ai.io',
 *       homeProfile: 'china-export',
 *     },
 *     skinId: '06',
 *     logoUrl: 'data:image/svg+xml;base64,...',
 *     keyPrefix: 'ex_live_',
 *   },
 */
export const EXTRA_BRAND_FACADES: Record<string, ExtraBrandFacadeEntry> = {}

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
  ...CALLMODEL_FACADE,
  humanOrigin: `https://${CHINA_EXPORT_APP_HOSTNAME}`,
}

const CN_GATEWAY_FACADE: SiteFacade = {
  id: 'cn-gateway',
  brand: CN_GATEWAY_BRAND,
  apiOrigin: CN_GATEWAY_API_ORIGIN,
  humanOrigin: `https://${CN_GATEWAY_HOSTNAME}`,
  homeProfile: 'cn-enterprise',
}

const TOKENKEY_FACADE: SiteFacade = {
  id: 'tokenkey',
  brand: 'TokenKey',
  apiOrigin: PRODUCT_API_ORIGIN,
  humanOrigin: PRODUCT_ORIGIN,
  homeProfile: 'current',
}

function getExtraBrandFacade(host: string): ExtraBrandFacadeEntry | undefined {
  return Object.prototype.hasOwnProperty.call(EXTRA_BRAND_FACADES, host)
    ? EXTRA_BRAND_FACADES[host]
    : undefined
}

export function normalizeHostname(hostname: string | undefined | null): string {
  return (hostname ?? '').trim().toLowerCase().replace(/:\d+$/, '').replace(/\.+$/, '')
}

/** Single owner for multi-brand facade chrome + homepage narrative. */
export function resolveFacade(hostname: string): SiteFacade {
  const host = normalizeHostname(hostname)
  if (host === CHINA_EXPORT_HOSTNAME) return CALLMODEL_FACADE
  if (host === CHINA_EXPORT_APP_HOSTNAME) return CALLMODEL_APP_FACADE
  if (host === CN_GATEWAY_HOSTNAME) return CN_GATEWAY_FACADE
  const extra = getExtraBrandFacade(host)
  if (extra) return extra.facade
  return TOKENKEY_FACADE
}

export function resolveFacadeThemeMeta(hostname: string): FacadeThemeMeta {
  const host = normalizeHostname(hostname)
  if (host === CHINA_EXPORT_HOSTNAME || host === CHINA_EXPORT_APP_HOSTNAME) {
    return {
      skinId: '02',
      logoUrl: CALLMODEL_LOGO_DATA_URL,
      keyPrefix: 'cm_live_',
    }
  }
  if (host === CN_GATEWAY_HOSTNAME) {
    return {
      skinId: '03',
      logoUrl: CN_GATEWAY_LOGO_DATA_URL,
      keyPrefix: 'xy_ent_',
    }
  }
  const extra = getExtraBrandFacade(host)
  if (extra) {
    return {
      skinId: extra.skinId,
      logoUrl: extra.logoUrl,
      keyPrefix: extra.keyPrefix,
    }
  }
  return {
    skinId: '04',
    logoUrl: null,
    keyPrefix: 'tk_live_',
  }
}

export function resolveFacadeSkinId(hostname: string): FacadeSkinId {
  return resolveFacadeThemeMeta(hostname).skinId
}

export function resolveFacadeLogo(hostname: string): string | null {
  return resolveFacadeThemeMeta(hostname).logoUrl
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
  if (host === CN_GATEWAY_HOSTNAME) {
    return CN_GATEWAY_API_ORIGIN
  }
  const extra = getExtraBrandFacade(host)
  if (extra) {
    return stripTrailingSlashes(extra.facade.apiOrigin)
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
