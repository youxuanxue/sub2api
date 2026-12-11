import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import TrustReportView from '../TrustReportView.vue'

const { replace, fetchPublicSettings, appStoreState, mockUseAppStore } = vi.hoisted(() => {
  const replaceFn = vi.fn()
  const fetchFn = vi.fn()
  const state = {
    publicSettingsLoaded: true,
    cachedPublicSettings: {
      trust_report_public_enabled: false,
    } as { trust_report_public_enabled?: boolean } | null,
  }
  return {
    replace: replaceFn,
    fetchPublicSettings: fetchFn,
    appStoreState: state,
    mockUseAppStore: () => ({
      get publicSettingsLoaded() {
        return state.publicSettingsLoaded
      },
      get cachedPublicSettings() {
        return state.cachedPublicSettings
      },
      fetchPublicSettings: fetchFn,
    }),
  }
})

vi.mock('vue-router', () => ({
  useRouter: () => ({ replace }),
}))

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => key,
  }),
}))

vi.mock('@/stores/app', () => ({
  useAppStore: mockUseAppStore,
}))

vi.mock('@/stores', () => ({
  useAppStore: mockUseAppStore,
}))

describe('customer TrustReportView (/trust-center)', () => {
  beforeEach(() => {
    replace.mockReset()
    fetchPublicSettings.mockReset()
    appStoreState.publicSettingsLoaded = true
    appStoreState.cachedPublicSettings = { trust_report_public_enabled: false }
  })

  it('redirects back to /dashboard when trust_report_public_enabled is false', async () => {
    const wrapper = mount(TrustReportView)
    await flushPromises()

    expect(replace).toHaveBeenCalledWith('/dashboard')
    expect(wrapper.find('[data-testid="trust-center-iframe"]').exists()).toBe(false)
  })

  it('renders embedded /trust iframe and new-tab link when trust_report_public_enabled is true', async () => {
    appStoreState.cachedPublicSettings = { trust_report_public_enabled: true }

    const wrapper = mount(TrustReportView)
    await flushPromises()

    expect(replace).not.toHaveBeenCalled()
    const iframe = wrapper.find('[data-testid="trust-center-iframe"]')
    expect(iframe.exists()).toBe(true)
    expect(iframe.attributes('src')).toBe('/trust')
    expect(wrapper.find('[data-testid="trust-center-open-link"]').attributes('href')).toBe('/trust')
  })
})
