import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { defineComponent, ref } from 'vue'
import ApiKeyModelAllowlistEditor from '../ApiKeyModelAllowlistEditor.vue'
import type { ModelAllowlist } from '@/types'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string, params?: Record<string, unknown>) =>
      params ? `${key}:${JSON.stringify(params)}` : key
  })
}))

function mountEditor(initial: ModelAllowlist, candidates: string[] = ['gpt-6.2', 'claude-sonnet-4-6', 'claude-opus-4-6']) {
  const Wrapper = defineComponent({
    components: { ApiKeyModelAllowlistEditor },
    setup() {
      const value = ref<ModelAllowlist>({ enabled: initial.enabled, models: [...initial.models] })
      return { value, candidates }
    },
    template: '<ApiKeyModelAllowlistEditor v-model="value" :candidates="candidates" />'
  })
  return mount(Wrapper)
}

describe('ApiKeyModelAllowlistEditor', () => {
  it('stays collapsed by default when disabled and expands on toggle', async () => {
    const wrapper = mountEditor({ enabled: false, models: [] })

    expect(wrapper.find('[data-testid="model-allowlist-body"]').exists()).toBe(false)
    await wrapper.get('[data-testid="model-allowlist-toggle"]').trigger('click')

    expect(wrapper.find('[data-testid="model-allowlist-body"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="model-allowlist-empty-warning"]').exists()).toBe(true)
  })

  it('supports adding custom exact models and wildcards with case-insensitive deduplication', async () => {
    const wrapper = mountEditor({ enabled: true, models: [] })

    const input = wrapper.get('[data-testid="model-allowlist-custom-input"]')
    await input.setValue('gpt-6.2, claude-sonnet-*')
    await wrapper.get('[data-testid="model-allowlist-add-btn"]').trigger('click')

    const tags = wrapper.findAll('[data-testid="model-allowlist-tag"]').map((el) => el.text().replace('×', '').trim())
    expect(tags).toEqual(['gpt-6.2', 'claude-sonnet-*'])
    expect(wrapper.find('[data-testid="model-allowlist-empty-warning"]').exists()).toBe(false)

    // Case-insensitive duplicate shows duplicate error and does not add
    await input.setValue('GPT-6.2')
    await input.trigger('keydown.enter')
    expect(wrapper.find('[data-testid="model-allowlist-add-error"]').exists()).toBe(true)
    expect(wrapper.findAll('[data-testid="model-allowlist-tag"]')).toHaveLength(2)
  })

  it('toggles candidate pills and clears selection', async () => {
    const wrapper = mountEditor({ enabled: true, models: [] }, ['gpt-6.2', 'claude-sonnet-4-6'])

    const pills = wrapper.findAll('[data-testid="model-allowlist-candidate-pill"]')
    expect(pills).toHaveLength(2)

    await pills[0].trigger('click')
    await pills[1].trigger('click')
    expect(wrapper.findAll('[data-testid="model-allowlist-tag"]')).toHaveLength(2)
    expect(wrapper.get('[data-testid="allowlist-count-badge"]').text()).toContain('2')

    // Toggle off first candidate
    await pills[0].trigger('click')
    expect(wrapper.findAll('[data-testid="model-allowlist-tag"]')).toHaveLength(1)

    // Clear all returns to empty warning
    await wrapper.get('[data-testid="model-allowlist-clear-btn"]').trigger('click')
    expect(wrapper.findAll('[data-testid="model-allowlist-tag"]')).toHaveLength(0)
    expect(wrapper.find('[data-testid="model-allowlist-empty-warning"]').exists()).toBe(true)
  })
})
