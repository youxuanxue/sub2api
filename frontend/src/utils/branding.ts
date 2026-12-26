import { resolveFacadeLogo } from '@/features/home/marketProfile.tk'
import { sanitizeUrl } from '@/utils/url'

/** TokenKey product mark. `/logo.svg` remains the upstream Sub2API asset. */
export const DEFAULT_SITE_LOGO = '/logo.png'

export function resolveSiteLogo(logoUrl: string | undefined | null, hostname?: string): string {
  const host = hostname ?? (typeof window !== 'undefined' ? window.location.hostname : '')
  if (host) {
    const facadeLogo = resolveFacadeLogo(host)
    if (facadeLogo) {
      const sanitizedFacadeLogo = sanitizeUrl(facadeLogo, {
        allowRelative: true,
        allowDataUrl: true,
      })
      if (sanitizedFacadeLogo) {
        return sanitizedFacadeLogo
      }
    }
  }
  return (
    sanitizeUrl(logoUrl || '', {
      allowRelative: true,
      allowDataUrl: true,
    }) || DEFAULT_SITE_LOGO
  )
}

export function updateFavicon(logoUrl: string): void {
  const sanitizedLogoUrl = resolveSiteLogo(logoUrl)

  let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
  if (!link) {
    link = document.createElement('link')
    link.rel = 'icon'
    document.head.appendChild(link)
  }

  const type =
    sanitizedLogoUrl.endsWith('.svg') || sanitizedLogoUrl.startsWith('data:image/svg+xml')
      ? 'image/svg+xml'
      : 'image/png'
  if (link.type !== type) link.type = type
  // Bootstrap and reactive settings both call this owner. Reassigning the same
  // href can make the browser download the favicon again.
  if (link.href !== new URL(sanitizedLogoUrl, document.baseURI).href) {
    link.href = sanitizedLogoUrl
  }
}
