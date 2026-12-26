import { resolveFacadeSkinId, type FacadeSkinId } from '@/features/home/marketProfile.tk'

export const THEME_STORAGE_KEY = 'theme'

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
