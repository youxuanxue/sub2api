import { resolveFacadeSkinId, type FacadeSkinId } from '@/features/home/marketProfile.tk'

export const THEME_STORAGE_KEY = 'theme'
export const FACADE_VARIANT_STORAGE_KEY = 'tk_ui_variant'

export type FacadeUiVariant = 'a' | 'b' | 'c'

/**
 * Console default-light lock: only enter dark mode when the user has explicitly
 * chosen dark and persisted `localStorage.theme = 'dark'`. OS-level dark color
 * scheme settings must NOT auto-enable dark mode.
 */
export function shouldUseDarkTheme(savedTheme: string | null | undefined): boolean {
  return savedTheme === 'dark'
}

function readStoredTheme(storage?: Pick<Storage, 'getItem'>): string | null {
  try {
    const resolvedStorage =
      storage ?? (typeof window !== 'undefined' ? window.localStorage : undefined)
    return resolvedStorage?.getItem(THEME_STORAGE_KEY) ?? null
  } catch {
    return null
  }
}

export function applyStoredTheme(storage?: Pick<Storage, 'getItem'>): boolean {
  if (typeof document !== 'undefined' && document.documentElement.dataset.tkVariant === 'c') {
    document.documentElement.classList.remove('dark')
    return false
  }
  const isDark = shouldUseDarkTheme(readStoredTheme(storage))
  if (typeof document !== 'undefined') {
    document.documentElement.classList.toggle('dark', isDark)
  }
  return isDark
}

export function applyFacadeSkin(hostname?: string): FacadeSkinId {
  const host = hostname ?? (typeof window !== 'undefined' ? window.location.hostname : '')
  const skinId = resolveFacadeSkinId(host)
  if (typeof document !== 'undefined') {
    document.documentElement.dataset.tkSkin = skinId
  }
  return skinId
}

function normalizeFacadeVariant(raw: string | null | undefined): FacadeUiVariant | null {
  const cleaned = (raw ?? '').trim().toLowerCase()
  if (cleaned === 'a' || cleaned === 'b' || cleaned === 'c') {
    return cleaned
  }
  return null
}

/**
 * Resolve the visual layout variant (`a`, `b`, or `c`) for the current facade.
 * Priority: explicit `?tk_variant=a|b|c` query param (persisted to sessionStorage
 * for seamless navigation inside a preview session) -> sessionStorage -> `'c'`.
 */
export function resolveFacadeVariant(
  _hostname?: string,
  search?: string,
  storage?: Pick<Storage, 'getItem' | 'setItem'>,
): FacadeUiVariant {
  const rawSearch = search ?? (typeof window !== 'undefined' ? window.location.search : '')
  const resolvedStorage =
    storage ?? (typeof window !== 'undefined' ? window.sessionStorage : undefined)

  if (rawSearch) {
    try {
      const fromQuery = normalizeFacadeVariant(new URLSearchParams(rawSearch).get('tk_variant'))
      if (fromQuery) {
        try {
          resolvedStorage?.setItem(FACADE_VARIANT_STORAGE_KEY, fromQuery)
        } catch {
          // Ignore storage quota / privacy-mode errors.
        }
        return fromQuery
      }
    } catch {
      // Ignore malformed query string.
    }
  }

  try {
    const fromStorage = normalizeFacadeVariant(resolvedStorage?.getItem(FACADE_VARIANT_STORAGE_KEY))
    if (fromStorage) {
      return fromStorage
    }
  } catch {
    // Ignore storage access errors.
  }

  return 'c'
}

export function applyFacadeVariant(
  hostname?: string,
  search?: string,
  storage?: Pick<Storage, 'getItem' | 'setItem'>,
): FacadeUiVariant {
  const variant = resolveFacadeVariant(hostname, search, storage)
  if (typeof document !== 'undefined') {
    document.documentElement.dataset.tkVariant = variant
  }
  return variant
}

export function getActiveFacadeVariant(): FacadeUiVariant {
  if (typeof document !== 'undefined') {
    const fromAttr = normalizeFacadeVariant(document.documentElement.dataset.tkVariant)
    if (fromAttr) return fromAttr
  }
  return resolveFacadeVariant()
}
