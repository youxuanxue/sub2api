import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  captureAttributionParams,
  getStoredAttribution,
  trackPurchaseConversion,
  trackSignUpConversion,
} from '../analytics.tk'

describe('analytics.tk', () => {
  beforeEach(() => {
    window.localStorage.clear()
    window.sessionStorage.clear()
    window.gtag = vi.fn()
  })

  it('captures and persists UTM / gclid / ref / lang attribution params', () => {
    const captured = captureAttributionParams(
      '?utm_source=google&utm_medium=cpc&utm_campaign=ja_gateway&gclid=abc123&lang=ja',
    )
    expect(captured).toEqual({
      utm_source: 'google',
      utm_medium: 'cpc',
      utm_campaign: 'ja_gateway',
      gclid: 'abc123',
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
