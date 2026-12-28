import { describe, expect, it } from 'vitest'

import {
  CHINA_EXPORT_API_ORIGIN,
  CHINA_EXPORT_BRAND,
  CHINA_EXPORT_HOSTNAME,
  CN_GATEWAY_API_ORIGIN,
  CN_GATEWAY_BRAND,
  CN_GATEWAY_HOSTNAME,
  PRODUCT_API_ORIGIN,
  resolveChromeBrand,
  resolveFacade,
  resolveFacadeApiBaseUrl,
  resolveFacadeLogo,
  resolveFacadeSkinId,
  resolveFacadeThemeMeta,
  resolveGlobalProductRedirect,
  resolveHomepageProfile,
} from '../marketProfile.tk'
import homeOverlay from '@/i18n/tk/home.tk'
import { resolveSiteLogo } from '@/utils/branding'
import { sanitizeUrl } from '@/utils/url'

describe('resolveHomepageProfile', () => {
  it.each(['tokenkey.dev', 'localhost', 'preview.tokenkey.dev', 'global.tokenkey.dev', ''])(
    'keeps %s on the current homepage',
    (hostname) => {
      expect(resolveHomepageProfile(hostname)).toBe('current')
    },
  )

  it('selects the China model homepage only for the CallModel hostnames', () => {
    expect(CHINA_EXPORT_HOSTNAME).toBe('callmodel.io')
    expect(resolveHomepageProfile('callmodel.io')).toBe('china-export')
    expect(resolveHomepageProfile('CALLMODEL.IO.')).toBe('china-export')
    expect(resolveHomepageProfile('app.callmodel.io')).toBe('china-export')
  })

  it('does not treat lookalike or nested hostnames as the overseas entry', () => {
    expect(resolveHomepageProfile('callmodel.io.example.com')).toBe('current')
    expect(resolveHomepageProfile('www.callmodel.io')).toBe('current')
  })

  it('exposes the overseas API origin and brand for china-export surfaces', () => {
    expect(CHINA_EXPORT_API_ORIGIN).toBe('https://api.callmodel.io')
    expect(CHINA_EXPORT_BRAND).toBe('CallModel')
  })
})

describe('resolveFacade', () => {
  it('returns CallModel chrome and china-export narrative for the overseas hosts', () => {
    expect(resolveFacade('callmodel.io')).toEqual({
      id: 'callmodel',
      brand: 'CallModel',
      apiOrigin: 'https://api.callmodel.io',
      humanOrigin: 'https://callmodel.io',
      homeProfile: 'china-export',
    })
    expect(resolveFacade('app.callmodel.io')).toEqual({
      id: 'callmodel',
      brand: 'CallModel',
      apiOrigin: 'https://api.callmodel.io',
      humanOrigin: 'https://app.callmodel.io',
      homeProfile: 'china-export',
    })
  })

  it('returns TokenKey chrome for the domestic host', () => {
    expect(resolveFacade('tokenkey.dev').id).toBe('tokenkey')
    expect(resolveFacade('tokenkey.dev').brand).toBe('TokenKey')
    expect(resolveFacade('tokenkey.dev').homeProfile).toBe('current')
  })
})

describe('resolveChromeBrand', () => {
  it('forces CallModel on the overseas host even when Settings say TokenKey', () => {
    expect(resolveChromeBrand('callmodel.io', 'TokenKey')).toBe('CallModel')
  })

  it('forces TokenKey on the domestic host even when Settings say CallModel', () => {
    expect(resolveChromeBrand('tokenkey.dev', 'CallModel')).toBe('TokenKey')
    expect(resolveChromeBrand('tokenkey.dev', 'Acme Gateway')).toBe('TokenKey')
    expect(resolveChromeBrand('tokenkey.dev', '  ')).toBe('TokenKey')
    expect(resolveChromeBrand('localhost', null)).toBe('TokenKey')
  })
})

describe('resolveFacadeApiBaseUrl', () => {
  it('pins tokenkey.dev to api.tokenkey.dev even when Settings say CallModel', () => {
    expect(
      resolveFacadeApiBaseUrl('tokenkey.dev', 'https://api.callmodel.io', 'https://tokenkey.dev'),
    ).toBe(PRODUCT_API_ORIGIN)
  })

  it('pins callmodel.io and app.callmodel.io to api.callmodel.io even when Settings say TokenKey', () => {
    expect(
      resolveFacadeApiBaseUrl('callmodel.io', 'https://api.tokenkey.dev', 'https://callmodel.io'),
    ).toBe(CHINA_EXPORT_API_ORIGIN)
    expect(
      resolveFacadeApiBaseUrl('app.callmodel.io', 'https://api.tokenkey.dev', 'https://app.callmodel.io'),
    ).toBe(CHINA_EXPORT_API_ORIGIN)
  })

  it('keeps Settings for local/staging hosts', () => {
    expect(
      resolveFacadeApiBaseUrl('localhost', 'https://api.callmodel.io', 'http://localhost:5173'),
    ).toBe('https://api.callmodel.io')
    expect(
      resolveFacadeApiBaseUrl('preview.tokenkey.dev', '', 'https://preview.tokenkey.dev'),
    ).toBe('https://preview.tokenkey.dev')
  })
})

describe('resolveGlobalProductRedirect', () => {
  it('never kicks product paths off the CallModel host under dual-facade', () => {
    expect(resolveGlobalProductRedirect('callmodel.io', '/')).toBeNull()
    expect(resolveGlobalProductRedirect('callmodel.io', '/home?ref=launch#models')).toBeNull()
    expect(resolveGlobalProductRedirect('callmodel.io', '/register?ref=launch#email')).toBeNull()
    expect(resolveGlobalProductRedirect('callmodel.io', '/dashboard')).toBeNull()
    expect(resolveGlobalProductRedirect('callmodel.io', '/models')).toBeNull()
    expect(resolveGlobalProductRedirect('callmodel.io', '//example.com/register')).toBeNull()
  })

  it('does not redirect another hostname', () => {
    expect(resolveGlobalProductRedirect('tokenkey.dev', '/register')).toBeNull()
  })
})

function decodeSvgDataUrl(dataUrl: string): string {
  const prefix = 'data:image/svg+xml;base64,'
  expect(dataUrl.startsWith(prefix)).toBe(true)
  return Buffer.from(dataUrl.slice(prefix.length), 'base64').toString('utf8')
}

describe('multi-brand zero-link facade isolation', () => {
  it('resolves isolated CallModel SVG logo for callmodel.io and app.callmodel.io without TokenKey leakage', () => {
    const appLogo = resolveSiteLogo('/logo.png', 'app.callmodel.io')
    const apexLogo = resolveSiteLogo(null, 'callmodel.io')

    expect(appLogo).toMatch(/^data:image\/svg\+xml;base64,/)
    expect(appLogo).not.toBe('/logo.png')
    expect(apexLogo).toBe(appLogo)
    expect(sanitizeUrl(appLogo, { allowRelative: true, allowDataUrl: true })).toBe(appLogo)

    const decoded = decodeSvgDataUrl(appLogo)
    expect(decoded).toContain('#00969E')
    expect(decoded).not.toMatch(/tokenkey|\bTK\b/i)
  })

  it('resolves cn-gateway facade, API origin pinning, and Klein-blue SVG logo for api.galaxywaveai.com', () => {
    expect(CN_GATEWAY_HOSTNAME).toBe('api.galaxywaveai.com')
    expect(resolveFacade('api.galaxywaveai.com')).toEqual({
      id: 'cn-gateway',
      brand: CN_GATEWAY_BRAND,
      apiOrigin: CN_GATEWAY_API_ORIGIN,
      humanOrigin: 'https://api.galaxywaveai.com',
      homeProfile: 'cn-enterprise',
    })
    expect(resolveChromeBrand('api.galaxywaveai.com', 'TokenKey')).toBe('Enterprise AI Gateway')
    expect(
      resolveFacadeApiBaseUrl(
        'api.galaxywaveai.com',
        'https://api.tokenkey.dev',
        'https://tokenkey.dev',
      ),
    ).toBe('https://api.galaxywaveai.com')

    const cnLogo = resolveSiteLogo('/logo.png', 'api.galaxywaveai.com')
    expect(cnLogo).toMatch(/^data:image\/svg\+xml;base64,/)
    expect(cnLogo).not.toBe('/logo.png')
    expect(sanitizeUrl(cnLogo, { allowRelative: true, allowDataUrl: true })).toBe(cnLogo)

    const decoded = decodeSvgDataUrl(cnLogo)
    expect(decoded).toContain('#1E40FF')
    expect(decoded).not.toMatch(/tokenkey|\bTK\b/i)
  })

  it('preserves default /logo.png on tokenkey.dev', () => {
    expect(resolveFacadeLogo('tokenkey.dev')).toBeNull()
    expect(resolveSiteLogo(null, 'tokenkey.dev')).toBe('/logo.png')
  })

  it('maps facade skins and theme metadata per brand host', () => {
    expect(resolveFacadeSkinId('callmodel.io')).toBe('02')
    expect(resolveFacadeSkinId('app.callmodel.io')).toBe('02')
    expect(resolveFacadeSkinId('api.galaxywaveai.com')).toBe('03')
    expect(resolveFacadeSkinId('tokenkey.dev')).toBe('04')

    expect(resolveFacadeThemeMeta('callmodel.io').keyPrefix).toBe('cm_live_')
    expect(resolveFacadeThemeMeta('api.galaxywaveai.com').keyPrefix).toBe('xy_ent_')
    expect(resolveFacadeThemeMeta('tokenkey.dev')).toEqual({
      skinId: '04',
      logoUrl: null,
      keyPrefix: 'tk_live_',
    })
  })

  it('keeps chinaExport EN and ZH i18n overlays completely free of TokenKey leakage', () => {
    expect(JSON.stringify(homeOverlay.en.home.chinaExport)).not.toMatch(/tokenkey/i)
    expect(JSON.stringify(homeOverlay.zh.home.chinaExport)).not.toMatch(/tokenkey/i)
  })

  it('normalizes optional ports/trailing dots and ignores Object.prototype keys', () => {
    expect(resolveFacade('callmodel.io:443').id).toBe('callmodel')
    expect(resolveFacade('api.galaxywaveai.com.:8443').id).toBe('cn-gateway')
    expect(resolveFacade('constructor').id).toBe('tokenkey')
    expect(resolveFacade('toString').id).toBe('tokenkey')
    expect(resolveFacade('__proto__').id).toBe('tokenkey')
    expect(resolveFacadeApiBaseUrl('toString', 'https://custom.local', '')).toBe('https://custom.local')
    expect(resolveFacadeLogo('constructor')).toBeNull()
  })
})
