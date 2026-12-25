import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  __resetAnalyticsStateForTests,
  CALLMODEL_DEFAULT_GA4_ID,
  captureAttributionParams,
  getStoredAttribution,
  initGoogleTagIfConfigured,
  resolveAnalyticsIds,
  trackPurchaseConversion,
  trackSignUpConversion,
} from '../analytics.tk'

describe('analytics.tk', () => {
  beforeEach(() => {
    __resetAnalyticsStateForTests()
    window.localStorage.clear()
    window.sessionStorage.clear()
    document.head.querySelectorAll('script[src*="googletagmanager.com/gtag/js"]').forEach((el) => el.remove())
    window.gtag = vi.fn()
  })

  it('resolves CallModel default GA4 ID strictly on callmodel facade and leaves tokenkey.dev untouched', () => {
    expect(resolveAnalyticsIds('app.callmodel.io')).toEqual({
      ga4Id: CALLMODEL_DEFAULT_GA4_ID,
      gadsId: '',
      isCallModelFacade: true,
    })
    expect(resolveAnalyticsIds('callmodel.io')).toEqual({
      ga4Id: CALLMODEL_DEFAULT_GA4_ID,
      gadsId: '',
      isCallModelFacade: true,
    })
    expect(resolveAnalyticsIds('tokenkey.dev')).toEqual({
      ga4Id: '',
      gadsId: '',
      isCallModelFacade: false,
    })
  })

  it('bootstraps gtag.js with cross-domain linker on app.callmodel.io and skips tokenkey.dev', () => {
    initGoogleTagIfConfigured('tokenkey.dev')
    expect(document.head.querySelector('script[src*="googletagmanager.com/gtag/js"]')).toBeNull()
    expect(window.gtag).not.toHaveBeenCalled()

    initGoogleTagIfConfigured('app.callmodel.io')
    const script = document.head.querySelector(
      `script[src="https://www.googletagmanager.com/gtag/js?id=${CALLMODEL_DEFAULT_GA4_ID}"]`,
    )
    expect(script).not.toBeNull()
    expect(window.gtag).toHaveBeenCalledWith('set', 'linker', {
      domains: ['callmodel.io', 'app.callmodel.io'],
    })
    expect(window.gtag).toHaveBeenCalledWith('config', CALLMODEL_DEFAULT_GA4_ID)
  })

  it('captures and persists UTM / gclid / gbraid / wbraid / aff / ref / lang attribution params', () => {
    const captured = captureAttributionParams(
      '?utm_source=google&utm_medium=cpc&utm_campaign=ja_gateway&gclid=abc123&gbraid=gb1&wbraid=wb2&aff=partner1&lang=ja',
    )
    expect(captured).toEqual({
      utm_source: 'google',
      utm_medium: 'cpc',
      utm_campaign: 'ja_gateway',
      gclid: 'abc123',
      gbraid: 'gb1',
      wbraid: 'wb2',
      aff: 'partner1',
      lang: 'ja',
    })
    expect(getStoredAttribution()).toEqual(captured)
  })

  it('fires sign_up event with stored attribution params when gtag exists', () => {
    captureAttributionParams('?utm_source=google&gclid=xyz789')
    trackSignUpConversion('email_verify')
    expect(window.gtag).toHaveBeenCalledWith('event', 'sign_up', {
      method: 'email_verify',
      utm_source: 'google',
      gclid: 'xyz789',
    })
  })

  it('fires purchase event once per transactionId and deduplicates refreshes', () => {
    captureAttributionParams('?utm_campaign=en_fix429')
    trackPurchaseConversion({
      transactionId: 'ORD-1001',
      value: 20,
      currency: 'usd',
      paymentType: 'stripe',
    })
    trackPurchaseConversion({
      transactionId: 'ORD-1001',
      value: 20,
      currency: 'usd',
      paymentType: 'stripe',
    })

    expect(window.gtag).toHaveBeenCalledTimes(1)
    expect(window.gtag).toHaveBeenCalledWith('event', 'purchase', {
      transaction_id: 'ORD-1001',
      value: 20,
      currency: 'USD',
      payment_type: 'stripe',
      utm_campaign: 'en_fix429',
    })
  })
})
