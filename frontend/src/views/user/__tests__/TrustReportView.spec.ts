import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import TrustReportView from '../TrustReportView.vue'

const { replace, apiGet, showError, authState } = vi.hoisted(() => {
  const replaceFn = vi.fn()
  const getFn = vi.fn()
  const errorFn = vi.fn()
  const state = {
    isAdmin: false,
    user: {
      id: 10,
      role: 'user',
      trust_report_enabled: false,
    } as { id: number; role: string; trust_report_enabled?: boolean } | null,
  }
  return {
    replace: replaceFn,
    apiGet: getFn,
    showError: errorFn,
    authState: state,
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

vi.mock('@/api/client', () => ({
  apiClient: {
    get: apiGet,
  },
}))

vi.mock('@/stores', () => ({
  useAppStore: () => ({
    showError,
  }),
  useAuthStore: () => ({
    get isAdmin() {
      return authState.isAdmin
    },
    get user() {
      return authState.user
    },
  }),
}))

describe('customer TrustReportView (/trust-center)', () => {
  beforeEach(() => {
    replace.mockReset()
    apiGet.mockReset()
    showError.mockReset()
    authState.isAdmin = false
    authState.user = { id: 10, role: 'user', trust_report_enabled: false }
  })

  it('redirects non-whitelisted users (e.g. relay resellers) to /dashboard without fetching report', async () => {
    const wrapper = mount(TrustReportView)
    await flushPromises()

    expect(replace).toHaveBeenCalledWith('/dashboard')
    expect(apiGet).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="trust-center-iframe"]').exists()).toBe(false)
  })

  it('renders embedded srcdoc report for whitelisted end-customers even when public /trust is disabled', async () => {
    const sampleHtml = '<!doctype html><html><body><h1>Whitelisted Report</h1></body></html>'
    authState.user = { id: 11, role: 'user', trust_report_enabled: true }
    apiGet.mockResolvedValue({
      data: {
        configured: true,
        public_enabled: false,
        title: 'TokenKey Eval Report',
        updated_at: '2026-12-12T06:00:00Z',
        html: sampleHtml,
      },
    })

    const wrapper = mount(TrustReportView)
    await flushPromises()

    expect(replace).not.toHaveBeenCalled()
    expect(apiGet).toHaveBeenCalledWith('/user/trust-report')
    const iframe = wrapper.find('[data-testid="trust-center-iframe"]')
    expect(iframe.exists()).toBe(true)
    expect(iframe.attributes('srcdoc')).toBe(sampleHtml)
    // Unauthenticated /trust link stays hidden while public_enabled is false
    expect(wrapper.find('[data-testid="trust-center-open-link"]').exists()).toBe(false)
  })

  it('shows external /trust link for whitelisted end-customers when public_enabled is also true', async () => {
    const sampleHtml = '<!doctype html><html><body><h1>Public Report</h1></body></html>'
    authState.user = { id: 11, role: 'user', trust_report_enabled: true }
    apiGet.mockResolvedValue({
      data: {
        configured: true,
        public_enabled: true,
        title: 'TokenKey Eval Report',
        updated_at: '2026-12-12T06:00:00Z',
        html: sampleHtml,
      },
    })

    const wrapper = mount(TrustReportView)
    await flushPromises()

    expect(wrapper.find('[data-testid="trust-center-open-link"]').attributes('href')).toBe('/trust')
  })
})
