import { describe, expect, it } from 'vitest'
import {
  DEFAULT_MODEL_LAUNCH_SKINS,
  formatUsdPer1M,
  hydrateModelCardFromCatalog,
  renderModelLaunchEmailPreviewClient
} from '@/utils/modelLaunchEmailRenderer.tk'
import type { ModelLaunchEmailDraft } from '@/api/admin/tk/modelLaunchEmails'

describe('modelLaunchEmailRenderer.tk', () => {
  it('preserves all 5 light-mode visual skins (00, 01, 02, 04, 05)', () => {
    expect(DEFAULT_MODEL_LAUNCH_SKINS.map((s) => s.id)).toEqual(['00', '01', '02', '04', '05'])
  })

  it('auto-hydrates per-1M pricing, cache discount, and context window from public pricing catalog', () => {
    const card = hydrateModelCardFromCatalog(
      {
        model_id: 'minimax-m4',
        vendor: 'minimax',
        context_window: 1_000_000,
        max_output_tokens: 131_072,
        capabilities: ['vision', 'tools'],
        pricing: {
          currency: 'USD',
          input_per_1k_tokens: 0.0008,
          output_per_1k_tokens: 0.0031,
          cache_read_per_1k: 0.00005
        }
      },
      'zh'
    )
    expect(card.display_name).toBe('MiniMax-M4')
    expect(card.input_per_1m).toBe('$0.80')
    expect(card.output_per_1m).toBe('$3.10')
    expect(card.cache_read_per_1m).toBe('$0.05')
    expect(card.cache_savings_label).toBe('缓存省 94%')
    expect(card.context_window_label).toBe('1M Context')
    expect(formatUsdPer1M(0.008)).toBe('$8.00')
  })

  it('renders clean HTML across skins under 30KB and escapes untrusted user input', () => {
    const draft: ModelLaunchEmailDraft = {
      id: 'd1',
      name: 'Test',
      skin_id: '04',
      brand: 'auto',
      locale: 'zh',
      eyebrow: 'NEW',
      subject: '',
      preheader: '',
      headline: '<img src=x onerror=alert(1)>',
      intro: 'Safe intro',
      metrics: [{ value: '2.74T', label: '参数规模' }],
      models: [
        {
          model_id: 'gpt-6.3-astra',
          display_name: 'GPT-6.3-Astra',
          vendor: 'OpenAI',
          badge: 'FLAGSHIP',
          summary: 'Deep reasoning',
          input_per_1m: '$8.00',
          output_per_1m: '$40.00',
          cache_read_per_1m: '$0.40'
        }
      ],
      quickstart_note: 'model: "gpt-6.3-astra"',
      cta_label: '体验',
      cta_url: 'javascript:alert(1)'
    }

    const res = renderModelLaunchEmailPreviewClient(
      draft,
      DEFAULT_MODEL_LAUNCH_SKINS,
      'TokenKey',
      'https://api.galaxywaveai.com'
    )
    expect(res.subject).toContain('[CallModel]')
    expect(res.byteLength).toBeLessThan(30000)
    expect(res.html).toContain('#5B3DF5')
    expect(res.html).not.toContain('<img src=x')
    expect(res.html).not.toContain('javascript:alert')
    expect(res.html).toContain('https://api.galaxywaveai.com/models')
  })
})
