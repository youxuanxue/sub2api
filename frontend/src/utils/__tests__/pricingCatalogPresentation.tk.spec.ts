import { describe, expect, it } from 'vitest'
import {
  catalogAudioPrice,
  catalogImagePrice,
  catalogImageTokenPricePer1K,
  catalogTokenPricePer1M,
  formatCatalogMediaPrice,
  formatCatalogPrice,
  formatCatalogTokenPrice,
  formatCatalogUsd,
  formatCatalogUsdNumeric,
  pricingCatalogModality,
  sortCatalogForCallModel,
} from '../pricingCatalogPresentation.tk'

describe('pricingCatalogPresentation', () => {
  it('shows audio prices in their settlement units', () => {
    expect(pricingCatalogModality('stt')).toBe('audio')
    expect(pricingCatalogModality('tts')).toBe('audio')
    expect(catalogAudioPrice('stt', undefined, 0.00004)).toEqual({ value: 0.14400000000000002, unit: 'pricing.perHour' })
    expect(catalogAudioPrice('tts', 0.000045)?.value).toBeCloseTo(0.45)
    expect(catalogAudioPrice('stt')?.value).toBeUndefined()
    expect(catalogAudioPrice('token')).toBeUndefined()
  })
  it('derives text, image, video, and embedding from the catalog billing mode', () => {
    expect(pricingCatalogModality('image')).toBe('image')
    expect(pricingCatalogModality('video')).toBe('video')
    expect(pricingCatalogModality('embedding')).toBe('embedding')
    expect(pricingCatalogModality('token')).toBe('text')
    expect(pricingCatalogModality(undefined)).toBe('text')
  })

  it('formats numeric export amounts without a currency prefix', () => {
    expect(formatCatalogUsdNumeric(0)).toBe('')
    expect(formatCatalogUsdNumeric(0.1194)).toBe('0.119')
    expect(formatCatalogUsdNumeric(0.4478)).toBe('0.448')
    expect(formatCatalogUsdNumeric(0.006296)).toBe('0.006296')
  })

  it('retains six fractional digits for sub-cent catalog prices', () => {
    expect(formatCatalogUsd(0)).toBe('$0')
    expect(formatCatalogUsd(0.006674)).toBe('$0.006674')
    expect(formatCatalogUsd(0.03480597014925373)).toBe('$0.035')
    expect(formatCatalogUsd(0.6)).toBe('$0.6')
    expect(formatCatalogUsd(1.25)).toBe('$1.25')
    expect(formatCatalogUsd(Number.NaN)).toBe('—')
    expect(formatCatalogPrice(0.1264)).toBe('$0.126')
    expect(formatCatalogMediaPrice(0.6)).toBe('$0.6')
  })

  it('converts stored per-1K token prices to per-1M display', () => {
    expect(catalogTokenPricePer1M(0.000297)).toBeCloseTo(0.297, 6)
    expect(formatCatalogTokenPrice(0.000297)).toBe('$0.297')
    expect(formatCatalogTokenPrice(0.0001194)).toBe('$0.119')
    expect(formatCatalogTokenPrice(0.001844)).toBe('$1.844')
    expect(formatCatalogTokenPrice(0)).toBe('$0')
    expect(formatCatalogTokenPrice(Number.NaN)).toBe('—')
  })

  it('does not present missing or non-positive media prices as free', () => {
    expect(formatCatalogMediaPrice()).toBe('—')
    expect(formatCatalogMediaPrice(0)).toBe('—')
    expect(formatCatalogMediaPrice(-1)).toBe('—')
  })

  it('renders GPT Image token owners as / 1M token lines instead of a blank per-image price', () => {
    const tokenView = catalogImagePrice({
      outputCostPerImageToken: 3e-5,
      inputCostPerImageToken: 8e-6,
      inputPer1kTokens: 0.005,
    })
    expect(tokenView.kind).toBe('image_tokens')
    if (tokenView.kind !== 'image_tokens') return
    expect(tokenView.lines).toHaveLength(3)
    expect(tokenView.lines[0]).toEqual({ labelKey: 'pricing.modality.text', per1k: 0.005 })
    expect(tokenView.lines[1]).toEqual({ labelKey: 'pricing.imageInput', per1k: 0.008 })
    expect(tokenView.lines[2].labelKey).toBe('pricing.imageOutput')
    expect(tokenView.lines[2].per1k).toBeCloseTo(0.03, 12)
    expect(catalogImagePrice({ outputCostPerImage: 0.04 })).toEqual({
      kind: 'per_image',
      price: 0.04,
    })
    expect(catalogImagePrice({})).toEqual({ kind: 'missing' })
    expect(formatCatalogTokenPrice(catalogImageTokenPricePer1K(3e-5)!)).toBe('$30')
  })

  it('prioritizes standard international models ahead of specialty codenames only on CallModel host', () => {
    const items = [
      { model_id: 'claude-fable-5-2' },
      { model_id: 'gpt-6.3-astra' },
      { model_id: 'gemini-3-flash' },
      { model_id: 'claude-opus-4-6' },
      { model_id: 'deepseek-v4-pro' },
      { model_id: 'claude-sonnet-4-6' },
    ]
    expect(sortCatalogForCallModel(items, false).map((i) => i.model_id)).toEqual([
      'claude-fable-5-2',
      'gpt-6.3-astra',
      'gemini-3-flash',
      'claude-opus-4-6',
      'deepseek-v4-pro',
      'claude-sonnet-4-6',
    ])
    expect(sortCatalogForCallModel(items, true).map((i) => i.model_id)).toEqual([
      'claude-sonnet-4-6',
      'claude-opus-4-6',
      'deepseek-v4-pro',
      'gemini-3-flash',
      'claude-fable-5-2',
      'gpt-6.3-astra',
    ])
  })
})
