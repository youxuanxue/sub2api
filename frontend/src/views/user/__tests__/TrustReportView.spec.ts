import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import TrustReportView from '../TrustReportView.vue'

const { replace, apiGet, showError, authState, appState } = vi.hoisted(() => {
  const replaceFn = vi.fn()
  const getFn = vi.fn()
  const errorFn = vi.fn()
  const state = {
    isAdmin: false,
    user: {
      id: 10,
      role: 'user',
      trust_report_enabled: true,
    } as { id: number; role: string; trust_report_enabled?: boolean } | null,
  }
  const pubState = {
    cachedPublicSettings: {
      trust_report_customer_enabled: true,
      trust_report_public_enabled: false,
    } as Record<string, unknown> | null,
  }
  return {
    replace: replaceFn,
    apiGet: getFn,
    showError: errorFn,
    authState: state,
    appState: pubState,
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

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    get cachedPublicSettings() {
      return appState.cachedPublicSettings
    },
    showError,
  }),
}))

vi.mock('@/stores', () => ({
  useAppStore: () => ({
    get cachedPublicSettings() {
      return appState.cachedPublicSettings
    },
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
    appState.cachedPublicSettings = {
      trust_report_customer_enabled: true,
      trust_report_public_enabled: false,
    }
  })

  it('redirects terminal customers to /dashboard when global trust_report_customer_enabled is false', async () => {
    appState.cachedPublicSettings = {
      trust_report_customer_enabled: false,
      trust_report_public_enabled: true,
    }
    authState.user = { id: 11, role: 'user', trust_report_enabled: true }
    const wrapper = mount(TrustReportView)
    await flushPromises()

    expect(replace).toHaveBeenCalledWith('/dashboard')
    expect(apiGet).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="trust-center-iframe"]').exists()).toBe(false)
  })

  it('redirects relay resellers (trust_report_enabled=false) to /dashboard even when global switch is enabled', async () => {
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
    const page = wrapper.get('[data-testid="trust-center-page"]')
    expect(page.classes()).toEqual(
      expect.arrayContaining(['trust-report-page', 'flex', 'flex-1', 'flex-col']),
    )
    const card = wrapper.get('[data-testid="trust-center-card"]')
    expect(card.classes()).toEqual(expect.arrayContaining(['card', 'flex', 'flex-1', 'flex-col']))

    const iframe = wrapper.find('[data-testid="trust-center-iframe"]')
    expect(iframe.exists()).toBe(true)
    expect(iframe.attributes('srcdoc')).toBe(sampleHtml)
    expect(iframe.classes()).toEqual(
      expect.arrayContaining(['flex-1', 'bg-slate-50', 'dark:bg-slate-950']),
    )
    expect(iframe.attributes('style')).toContain('flex: 1 1 auto')
    expect(iframe.attributes('style')).toContain('min-height: max(640px, calc(100dvh - 135px))')
    expect(iframe.attributes('style')).not.toContain('100vh - 130px')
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

  it('syncs iframe height to same-origin srcdoc scrollHeight via load + ResizeObserver and disconnects on unmount', async () => {
    const sampleHtml = '<!doctype html><html><body><h1>Expandable Report</h1></body></html>'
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

    let observerCallback: (() => void) | null = null
    const observeMock = vi.fn()
    const disconnectMock = vi.fn()
    class ResizeObserverMock {
      constructor(cb: () => void) {
        observerCallback = cb
      }
      observe = observeMock
      disconnect = disconnectMock
      unobserve = vi.fn()
    }
    vi.stubGlobal('ResizeObserver', ResizeObserverMock)

    try {
      const wrapper = mount(TrustReportView)
      await flushPromises()

      const iframe = wrapper.get('[data-testid="trust-center-iframe"]')
      let mockedScrollHeight = 1960
      const mockDocEl = {}
      Object.defineProperty(mockDocEl, 'scrollHeight', {
        get: () => mockedScrollHeight,
        configurable: true,
      })
      Object.defineProperty(iframe.element, 'contentDocument', {
        value: { documentElement: mockDocEl },
        configurable: true,
      })

      await iframe.trigger('load')
      await flushPromises()

      expect(observeMock).toHaveBeenCalledWith(mockDocEl)
      expect(iframe.attributes('style')).toContain('height: 1960px')

      mockedScrollHeight = 2740
      observerCallback?.()
      await flushPromises()
      expect(iframe.attributes('style')).toContain('height: 2740px')

      wrapper.unmount()
      expect(disconnectMock).toHaveBeenCalledTimes(1)
    } finally {
      vi.unstubAllGlobals()
    }
  })
})
