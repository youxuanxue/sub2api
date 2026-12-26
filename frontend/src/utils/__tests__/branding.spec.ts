import { beforeEach, describe, expect, it, vi } from 'vitest'
import { DEFAULT_SITE_LOGO, updateFavicon } from '@/utils/branding'

describe('updateFavicon', () => {
  beforeEach(() => {
    document.head.innerHTML = '<link rel="icon" href="/logo.svg">'
  })

  it('replaces the default favicon with the configured logo', () => {
    updateFavicon('https://example.com/custom-logo.png')

    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    expect(link?.href).toBe('https://example.com/custom-logo.png')
  })

  it('falls back to the TokenKey logo when the URL is empty or unsafe', () => {
    updateFavicon('javascript:alert(1)')

    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
    expect(link?.getAttribute('href')).toBe(DEFAULT_SITE_LOGO)
    expect(link?.getAttribute('href')).not.toBe('/logo.svg')
  })

  it('does not reload an unchanged favicon during settings initialization', () => {
    updateFavicon('/logo.png')
    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')!
    const setHref = vi.spyOn(link, 'href', 'set')

    updateFavicon('/logo.png')
    updateFavicon(new URL('/logo.png', document.baseURI).href)
    expect(setHref).not.toHaveBeenCalled()

    updateFavicon('/changed.png')
    expect(setHref).toHaveBeenCalledTimes(1)
    setHref.mockRestore()
  })

  it('sets image/svg+xml type for SVG data URL favicons and stays idempotent on repeat calls', () => {
    const svgDataUrl =
      'data:image/svg+xml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciPjwvc3ZnPg=='
    updateFavicon(svgDataUrl)

    const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')!
    expect(link.type).toBe('image/svg+xml')
    expect(link.getAttribute('href')).toBe(svgDataUrl)

    const setHref = vi.spyOn(link, 'href', 'set')
    updateFavicon(svgDataUrl)
    expect(setHref).not.toHaveBeenCalled()
    setHref.mockRestore()
  })
})
