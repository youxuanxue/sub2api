import { describe, expect, it } from 'vitest'

import {
  CHINA_EXPORT_API_ORIGIN,
  CHINA_EXPORT_BRAND,
  CHINA_EXPORT_HOSTNAME,
  PRODUCT_API_ORIGIN,
  resolveChromeBrand,
  resolveFacade,
  resolveFacadeApiBaseUrl,
  resolveGlobalProductRedirect,
  resolveHomepageProfile,
} from '../marketProfile.tk'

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
