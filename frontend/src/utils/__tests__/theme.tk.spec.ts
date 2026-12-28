import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  applyFacadeSkin,
  applyFacadeVariant,
  applyStoredTheme,
  FACADE_VARIANT_STORAGE_KEY,
  resolveFacadeVariant,
  shouldUseDarkTheme,
} from '../theme.tk'

describe('theme.tk default-light lock & facade skin engine', () => {
  beforeEach(() => {
    localStorage.clear()
    sessionStorage.clear()
    document.documentElement.classList.remove('dark')
    delete document.documentElement.dataset.tkSkin
    delete document.documentElement.dataset.tkVariant
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('only enables dark mode when savedTheme is explicitly "dark"', () => {
    expect(shouldUseDarkTheme(null)).toBe(false)
    expect(shouldUseDarkTheme(undefined)).toBe(false)
    expect(shouldUseDarkTheme('')).toBe(false)
    expect(shouldUseDarkTheme('light')).toBe(false)
    expect(shouldUseDarkTheme('system')).toBe(false)
    expect(shouldUseDarkTheme('dark')).toBe(true)
  })

  it('locks to light mode when no theme is stored even if OS prefers-color-scheme is dark', () => {
    vi.spyOn(window, 'matchMedia').mockReturnValue({
      matches: true,
      media: '(prefers-color-scheme: dark)',
    } as MediaQueryList)

    document.documentElement.classList.add('dark')

    expect(applyStoredTheme()).toBe(false)
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })

  it('applies dark mode when localStorage explicitly stores theme="dark"', () => {
    localStorage.setItem('theme', 'dark')

    expect(applyStoredTheme()).toBe(true)
    expect(document.documentElement.classList.contains('dark')).toBe(true)
  })

  it('removes dark class when localStorage explicitly stores theme="light"', () => {
    document.documentElement.classList.add('dark')
    localStorage.setItem('theme', 'light')

    expect(applyStoredTheme()).toBe(false)
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })

  it('maps multi-brand hostnames to their facade skin ids and sets data-tk-skin', () => {
    expect(applyFacadeSkin('callmodel.io')).toBe('02')
    expect(document.documentElement.dataset.tkSkin).toBe('02')

    expect(applyFacadeSkin('app.callmodel.io')).toBe('02')
    expect(document.documentElement.dataset.tkSkin).toBe('02')

    expect(applyFacadeSkin('api.galaxywaveai.com')).toBe('03')
    expect(document.documentElement.dataset.tkSkin).toBe('03')

    expect(applyFacadeSkin('tokenkey.dev')).toBe('04')
    expect(document.documentElement.dataset.tkSkin).toBe('04')

    expect(applyFacadeSkin('localhost')).toBe('04')
    expect(document.documentElement.dataset.tkSkin).toBe('04')
  })

  it('defaults to variant c, resolves overrides from query string, and persists to sessionStorage', () => {
    expect(resolveFacadeVariant('tokenkey.dev', '')).toBe('c')
    expect(applyFacadeVariant('tokenkey.dev', '?tk_variant=a')).toBe('a')
    expect(document.documentElement.dataset.tkVariant).toBe('a')
    expect(sessionStorage.getItem(FACADE_VARIANT_STORAGE_KEY)).toBe('a')
    expect(resolveFacadeVariant('tokenkey.dev', '')).toBe('a')
    expect(applyFacadeVariant('tokenkey.dev', '?tk_variant=b')).toBe('b')
    expect(document.documentElement.dataset.tkVariant).toBe('b')
    expect(sessionStorage.getItem(FACADE_VARIANT_STORAGE_KEY)).toBe('b')
    expect(applyFacadeVariant('tokenkey.dev', '?tk_variant=invalid')).toBe('b')
    expect(applyFacadeVariant('tokenkey.dev', '?tk_variant=c')).toBe('c')
    expect(document.documentElement.dataset.tkVariant).toBe('c')
    expect(sessionStorage.getItem(FACADE_VARIANT_STORAGE_KEY)).toBe('c')
  })

  it('strictly locks light mode when data-tk-variant="c" even if localStorage stores theme="dark"', () => {
    document.documentElement.dataset.tkVariant = 'c'
    document.documentElement.classList.add('dark')
    localStorage.setItem('theme', 'dark')

    expect(applyStoredTheme()).toBe(false)
    expect(document.documentElement.classList.contains('dark')).toBe(false)
  })
})
