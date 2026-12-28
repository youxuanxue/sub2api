import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import HarnessRecipeCards from '../HarnessRecipeCards.tk.vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => key,
  }),
}))

describe('HarnessRecipeCards.tk.vue', () => {
  it('renders all three tiers with client-tailored models and pending_eval metric slots', () => {
    const wrapper = mount(HarnessRecipeCards, {
      props: {
        clientId: 'claude-code',
        clientName: 'Claude Code',
      },
    })

    expect(wrapper.find('[data-tk="harness-recipe-eco_safe"]').text()).toContain('tokenkey/auto-code')
    expect(wrapper.find('[data-tk="harness-recipe-flagship"]').text()).toContain('claude-opus-4-6')
    expect(wrapper.find('[data-tk="harness-recipe-cn_compliant"]').text()).toContain('deepseek-v4.1-flash-1214')
    expect(wrapper.text()).toContain('quickstart.harnessRecipes.pendingEvalBadge')
  })

  it('renders verified Model Observatory metrics when benchmarkOverrides are supplied and emits apply', async () => {
    const wrapper = mount(HarnessRecipeCards, {
      props: {
        clientId: 'codex-cli',
        clientName: 'Codex CLI',
        benchmarkOverrides: {
          eco_safe: {
            status: 'verified',
            passAt1Pct: 78.5,
            avgTaskCostUsd: 0.42,
            loopRatePct: 2.1,
            evalBatchTag: 'obs-2026-12-v1',
            updatedAt: '2026-12-27',
          },
        },
      },
    })

    const ecoCard = wrapper.get('[data-tk="harness-recipe-eco_safe"]')
    expect(ecoCard.text()).toContain('78.5%')
    expect(ecoCard.text()).toContain('$0.42')
    expect(ecoCard.text()).toContain('2.1%')
    expect(ecoCard.text()).toContain('quickstart.harnessRecipes.verifiedBadge')

    await wrapper.get('[data-tk="apply-harness-recipe-cn_compliant"]').trigger('click')
    const emitted = wrapper.emitted('apply')
    expect(emitted).toHaveLength(1)
    expect(emitted?.[0][0]).toMatchObject({
      tier: 'cn_compliant',
      recommendedModel: 'deepseek-v4.1-flash-1214',
      recommendsToolDLP: true,
    })
  })
})
