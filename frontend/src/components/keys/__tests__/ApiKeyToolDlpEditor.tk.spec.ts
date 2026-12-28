import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ApiKeyToolDlpEditor from '../ApiKeyToolDlpEditor.tk.vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => key,
  }),
}))

describe('ApiKeyToolDlpEditor.tk.vue', () => {
  it('toggles DLP enabled with safe redact defaults and allows mode switching and custom patterns', async () => {
    const wrapper = mount(ApiKeyToolDlpEditor, {
      props: {
        modelValue: {
          enabled: false,
          mode: 'redact',
          redact_secrets: true,
          redact_pii: true,
          block_destructive_shell: true,
          block_destructive_sql: true,
          custom_blocked_patterns: [],
        },
      },
    })

    expect(wrapper.find('[data-testid="tool-dlp-mode-block"]').exists()).toBe(false)

    await wrapper.get('[data-testid="tool-dlp-enable-toggle"]').trigger('click')
    const firstEmit = wrapper.emitted('update:modelValue')?.[0]?.[0] as Record<string, unknown>
    expect(firstEmit).toMatchObject({
      enabled: true,
      mode: 'redact',
      redact_secrets: true,
      redact_pii: true,
      block_destructive_shell: true,
      block_destructive_sql: true,
    })

    await wrapper.setProps({ modelValue: firstEmit as never })
    await wrapper.get('[data-testid="tool-dlp-mode-block"]').trigger('click')
    const secondEmit = wrapper.emitted('update:modelValue')?.[1]?.[0] as Record<string, unknown>
    expect(secondEmit.mode).toBe('block')

    await wrapper.setProps({ modelValue: secondEmit as never })
    await wrapper.get('[data-testid="tool-dlp-custom-pattern-input"]').setValue('PROJECT-SECRET')
    await wrapper.get('[data-testid="tool-dlp-add-pattern"]').trigger('click')
    const thirdEmit = wrapper.emitted('update:modelValue')?.[2]?.[0] as Record<string, unknown>
    expect(thirdEmit.custom_blocked_patterns).toEqual(['PROJECT-SECRET'])
  })
})
