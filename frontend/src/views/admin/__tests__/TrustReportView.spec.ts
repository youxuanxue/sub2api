import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { createPinia, setActivePinia } from 'pinia'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const hoisted = vi.hoisted(() => ({
  apiGetMock: vi.fn(),
  updateSettingsMock: vi.fn(),
  routerReplaceMock: vi.fn(),
  fetchPublicSettingsMock: vi.fn(),
  adminSettingsFetchMock: vi.fn(),
  showSuccessMock: vi.fn(),
  showErrorMock: vi.fn(),
  appStoreState: {
    publicSettingsLoaded: true,
    cachedPublicSettings: {
      trust_report_public_enabled: false,
    } as Record<string, unknown> | null,
  },
  authStoreState: {
    isAdmin: false,
    user: {
      id: 1,
      role: 'user',
      trust_report_enabled: false,
    } as { id: number; role: string; trust_report_enabled?: boolean } | null,
  },
}))

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => key,
    locale: { value: 'zh' },
  }),
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({
    replace: hoisted.routerReplaceMock,
  }),
}))

vi.mock('@/api/client', () => ({
  apiClient: {
    get: hoisted.apiGetMock,
  },
}))

vi.mock('@/api', () => ({
  adminAPI: {
    settings: {
      updateSettings: hoisted.updateSettingsMock,
    },
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    get publicSettingsLoaded() {
      return hoisted.appStoreState.publicSettingsLoaded
    },
    get cachedPublicSettings() {
      return hoisted.appStoreState.cachedPublicSettings
    },
    fetchPublicSettings: hoisted.fetchPublicSettingsMock,
    showSuccess: hoisted.showSuccessMock,
    showError: hoisted.showErrorMock,
  }),
}))

vi.mock('@/stores', () => ({
  useAppStore: () => ({
    get publicSettingsLoaded() {
      return hoisted.appStoreState.publicSettingsLoaded
    },
    get cachedPublicSettings() {
      return hoisted.appStoreState.cachedPublicSettings
    },
    fetchPublicSettings: hoisted.fetchPublicSettingsMock,
    showSuccess: hoisted.showSuccessMock,
    showError: hoisted.showErrorMock,
  }),
  useAdminSettingsStore: () => ({
    fetch: hoisted.adminSettingsFetchMock,
  }),
  useAuthStore: () => ({
    get isAdmin() {
      return hoisted.authStoreState.isAdmin
    },
    get user() {
      return hoisted.authStoreState.user
    },
  }),
}))

import AdminTrustReportView from '../TrustReportView.vue'
import UserTrustReportView from '../../user/TrustReportView.vue'
import { prepareTrustReportSrcdoc } from '@/composables/useTkTrustReportIframe'

describe('Admin TrustReportView', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    hoisted.apiGetMock.mockReset()
    hoisted.updateSettingsMock.mockReset()
    hoisted.fetchPublicSettingsMock.mockReset().mockResolvedValue(null)
    hoisted.adminSettingsFetchMock.mockReset().mockResolvedValue(undefined)
    hoisted.showSuccessMock.mockReset()
    hoisted.showErrorMock.mockReset()
    hoisted.appStoreState.publicSettingsLoaded = true
    hoisted.appStoreState.cachedPublicSettings = {
      trust_report_public_enabled: false,
      trust_report_customer_enabled: false,
    }
  })

  it('fetches admin trust report HTML preview and independently toggles customer console and public link visibility', async () => {
    const sampleHtml = '<!doctype html><html><body><h1>Trust Preview</h1></body></html>'
    hoisted.apiGetMock.mockResolvedValue({
      data: {
        configured: true,
        public_enabled: false,
        customer_enabled: false,
        bytes: sampleHtml.length,
        sha256: 'abc123',
        updated_at: '2026-12-11T12:00:00Z',
        title: 'TokenKey Eval Report',
        html: sampleHtml,
      },
    })
    hoisted.updateSettingsMock
      .mockResolvedValueOnce({ trust_report_customer_enabled: true })
      .mockResolvedValueOnce({ trust_report_public_enabled: true })

    const wrapper = mount(AdminTrustReportView)
    await flushPromises()

    expect(hoisted.apiGetMock).toHaveBeenCalledWith('/admin/trust-report', {
      params: { include_html: '1' },
    })
    const page = wrapper.get('[data-testid="trust-report-admin-page"]')
    expect(page.classes()).toEqual(
      expect.arrayContaining(['trust-report-page', 'flex', 'flex-1', 'flex-col']),
    )
    const toolbar = wrapper.get('[data-testid="trust-report-toolbar"]')
    const togglePills = toolbar.findAll('.tk-trust-toggle-pill')
    expect(togglePills).toHaveLength(2)
    togglePills.forEach((pill) => {
      expect(pill.classes()).toContain('h-7')
    })
    const actionPills = toolbar.findAll('.tk-trust-action-pill')
    expect(actionPills.length).toBeGreaterThanOrEqual(2)
    actionPills.forEach((pill) => {
      expect(pill.classes()).toContain('h-7')
    })
    const previewCard = wrapper.get('[data-testid="trust-report-admin-card"]')
    expect(previewCard.classes()).toEqual(
      expect.arrayContaining(['card', 'flex', 'flex-1', 'flex-col']),
    )

    const iframe = wrapper.find('[data-testid="trust-report-admin-iframe"]')
    expect(iframe.exists()).toBe(true)
    expect(iframe.attributes('srcdoc')).toBe(sampleHtml)
    expect(iframe.classes()).toEqual(
      expect.arrayContaining(['flex-1', 'bg-slate-50', 'dark:bg-slate-950']),
    )
    expect(iframe.attributes('style')).toContain('flex: 1 1 auto')
    expect(iframe.attributes('style')).toContain(
      'min-height: max(640px, calc(100dvh / var(--tk-admin-ui-zoom, 1) - 180px))',
    )
    expect(iframe.attributes('style')).not.toContain('100vh - 175px')
    expect(wrapper.find('[data-testid="trust-report-customer-status-badge"]').text()).toBe(
      'trustReport.statusCustomerHidden',
    )
    expect(wrapper.find('[data-testid="trust-report-status-badge"]').text()).toBe(
      'trustReport.statusHidden',
    )
    expect(wrapper.find('[data-testid="trust-report-open-public"]').exists()).toBe(false)

    // Toggle customer console visibility ON
    await wrapper.find('[data-testid="trust-report-customer-toggle"]').trigger('click')
    await flushPromises()
    expect(hoisted.updateSettingsMock).toHaveBeenCalledWith({
      trust_report_customer_enabled: true,
    })
    expect(hoisted.showSuccessMock).toHaveBeenCalledWith('trustReport.customerEnabledToast')
    expect(wrapper.find('[data-testid="trust-report-customer-status-badge"]').text()).toBe(
      'trustReport.statusCustomerEnabled',
    )

    // Toggle public visibility ON
    await wrapper.find('[data-testid="trust-report-public-toggle"]').trigger('click')
    await flushPromises()

    expect(hoisted.updateSettingsMock).toHaveBeenCalledWith({
      trust_report_public_enabled: true,
    })
    expect(hoisted.fetchPublicSettingsMock).toHaveBeenCalledWith(true)
    expect(hoisted.adminSettingsFetchMock).toHaveBeenCalledWith(true)
    expect(hoisted.showSuccessMock).toHaveBeenCalledWith('trustReport.publicEnabledToast')
    expect(wrapper.find('[data-testid="trust-report-status-badge"]').text()).toBe(
      'trustReport.statusPublic',
    )
    expect(wrapper.find('[data-testid="trust-report-open-public"]').exists()).toBe(true)
  })

  it('renders clean empty state when configured is false', async () => {
    hoisted.apiGetMock.mockResolvedValue({
      data: {
        configured: false,
        public_enabled: false,
        bytes: 0,
        sha256: '',
        updated_at: '',
        title: '',
      },
    })

    const wrapper = mount(AdminTrustReportView)
    await flushPromises()

    expect(wrapper.find('[data-testid="trust-report-admin-iframe"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="trust-report-empty-state"]').exists()).toBe(true)
  })

  it('auto-expands iframe height from contentDocument scrollHeight via load + ResizeObserver and cleans up on refresh/unmount', async () => {
    const sampleHtml = '<!doctype html><html><body><h1>Auto Height</h1></body></html>'
    hoisted.apiGetMock.mockResolvedValue({
      data: {
        configured: true,
        public_enabled: true,
        bytes: sampleHtml.length,
        sha256: 'abc123',
        updated_at: '2026-12-11T12:00:00Z',
        title: 'TokenKey Eval Report',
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
      const wrapper = mount(AdminTrustReportView)
      await flushPromises()

      const iframe = wrapper.get('[data-testid="trust-report-admin-iframe"]')
      let mockedScrollHeight = 2480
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
      expect(iframe.attributes('style')).toContain('height: 2480px')

      mockedScrollHeight = 3120
      expect(observerCallback).not.toBeNull()
      observerCallback!()
      await flushPromises()
      expect(iframe.attributes('style')).toContain('height: 3120px')

      // Refreshing resets height back to zoom-compensated flex fallback and disconnects prior observer
      await wrapper.get('[data-testid="trust-report-refresh"]').trigger('click')
      await flushPromises()
      expect(disconnectMock).toHaveBeenCalledTimes(1)
      const refreshedIframe = wrapper.get('[data-testid="trust-report-admin-iframe"]')
      expect(refreshedIframe.attributes('style')).not.toContain('height: 3120px')

      wrapper.unmount()
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('downloads formal PDF, WeChat long image, and opens Moments cards + copy modal', async () => {
    const sampleHtml = '<!doctype html><html><body><h1>Promo Test</h1></body></html>'
    hoisted.apiGetMock.mockImplementation((url: string) => {
      if (url === '/admin/trust-report') {
        return Promise.resolve({
          data: {
            configured: true,
            public_enabled: true,
            customer_enabled: true,
            bytes: sampleHtml.length,
            sha256: 'abc123',
            updated_at: '2026-12-16T05:00:00Z',
            title: 'TokenKey V4 Report',
            html: sampleHtml,
            promo: {
              updated_at: '2026-12-16T05:00:00Z',
              pdf_filename: 'TokenKey-正式解读版.pdf',
              pdf_bytes: 1024,
              long_image_filename: 'TokenKey-微信长图.png',
              long_image_bytes: 2048,
              table_image_filename: 'TokenKey-纯能力大表.png',
              table_image_bytes: 1536,
              moments_copy: '朋友圈推广测试文案 83.0%',
              moments_cards: [{ filename: 'moments_01.png', title: '图1 · 总榜', bytes: 512 }],
            },
          },
        })
      }
      if (url === '/admin/trust-report/promo/pdf') {
        return Promise.resolve({ data: new Blob(['%PDF-1.4'], { type: 'application/pdf' }) })
      }
      if (url === '/admin/trust-report/promo/long-image') {
        return Promise.resolve({ data: new Blob(['PNG'], { type: 'image/png' }) })
      }
      if (url === '/admin/trust-report/promo/table-image') {
        return Promise.resolve({ data: new Blob(['PNG-TABLE'], { type: 'image/png' }) })
      }
      if (url === '/admin/trust-report/promo/moments') {
        return Promise.resolve({
          data: {
            copy_text: '朋友圈推广测试文案 83.0%',
            cards: [
              {
                filename: 'moments_01.png',
                title: '图1 · 总榜',
                png_b64: 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=',
              },
            ],
          },
        })
      }
      return Promise.reject(new Error(`unexpected url ${url}`))
    })

    const createObjectUrlMock = vi.fn(() => 'blob:mock-url')
    const revokeObjectUrlMock = vi.fn()
    vi.stubGlobal('URL', {
      createObjectURL: createObjectUrlMock,
      revokeObjectURL: revokeObjectUrlMock,
    })
    const writeTextMock = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText: writeTextMock },
      configurable: true,
    })

    try {
      const wrapper = mount(AdminTrustReportView, { attachTo: document.body })
      await flushPromises()

      expect(wrapper.find('[data-testid="trust-report-export-pdf"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="trust-report-export-long-image"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="trust-report-export-table-image"]').exists()).toBe(true)
      expect(wrapper.find('[data-testid="trust-report-open-moments"]').exists()).toBe(true)

      await wrapper.get('[data-testid="trust-report-export-pdf"]').trigger('click')
      await flushPromises()
      expect(hoisted.apiGetMock).toHaveBeenCalledWith('/admin/trust-report/promo/pdf', {
        responseType: 'blob',
      })
      expect(createObjectUrlMock).toHaveBeenCalledTimes(1)
      expect(hoisted.showSuccessMock).toHaveBeenCalledWith('trustReport.exportPdfSuccess')

      await wrapper.get('[data-testid="trust-report-export-long-image"]').trigger('click')
      await flushPromises()
      expect(hoisted.apiGetMock).toHaveBeenCalledWith('/admin/trust-report/promo/long-image', {
        responseType: 'blob',
      })
      expect(createObjectUrlMock).toHaveBeenCalledTimes(2)
      expect(hoisted.showSuccessMock).toHaveBeenCalledWith('trustReport.exportLongSuccess')

      await wrapper.get('[data-testid="trust-report-export-table-image"]').trigger('click')
      await flushPromises()
      expect(hoisted.apiGetMock).toHaveBeenCalledWith('/admin/trust-report/promo/table-image', {
        responseType: 'blob',
      })
      expect(createObjectUrlMock).toHaveBeenCalledTimes(3)
      expect(hoisted.showSuccessMock).toHaveBeenCalledWith('trustReport.exportTableSuccess')

      await wrapper.get('[data-testid="trust-report-open-moments"]').trigger('click')
      await flushPromises()
      expect(hoisted.apiGetMock).toHaveBeenCalledWith('/admin/trust-report/promo/moments')

      const modal = document.body.querySelector('[data-testid="trust-report-moments-modal"]')
      expect(modal).not.toBeNull()
      expect(modal?.textContent).toContain('朋友圈推广测试文案 83.0%')

      const copyBtn = document.body.querySelector(
        '[data-testid="trust-report-copy-moments-text"]',
      ) as HTMLButtonElement
      copyBtn.click()
      await flushPromises()
      expect(writeTextMock).toHaveBeenCalledWith('朋友圈推广测试文案 83.0%')
      expect(hoisted.showSuccessMock).toHaveBeenCalledWith('trustReport.copiedMomentsText')

      wrapper.unmount()
    } finally {
      vi.unstubAllGlobals()
    }
  })
})

describe('User TrustReportView (/trust-center)', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    hoisted.apiGetMock.mockReset()
    hoisted.routerReplaceMock.mockReset()
    hoisted.fetchPublicSettingsMock.mockReset().mockResolvedValue(null)
    hoisted.authStoreState.isAdmin = false
    hoisted.authStoreState.user = { id: 1, role: 'user', trust_report_enabled: false }
  })

  it('redirects back to /dashboard when global customer switch is off or per-user trust_report_enabled is false', async () => {
    hoisted.appStoreState.publicSettingsLoaded = true
    hoisted.appStoreState.cachedPublicSettings = {
      trust_report_public_enabled: true,
      trust_report_customer_enabled: false,
    }
    hoisted.authStoreState.user = { id: 1, role: 'user', trust_report_enabled: true }

    const wrapperGlobalOff = mount(UserTrustReportView)
    await flushPromises()

    expect(hoisted.routerReplaceMock).toHaveBeenCalledWith('/dashboard')
    expect(hoisted.apiGetMock).not.toHaveBeenCalled()
    expect(wrapperGlobalOff.find('[data-testid="trust-center-iframe"]').exists()).toBe(false)

    hoisted.routerReplaceMock.mockReset()
    hoisted.appStoreState.cachedPublicSettings = {
      trust_report_public_enabled: true,
      trust_report_customer_enabled: true,
    }
    hoisted.authStoreState.user = { id: 1, role: 'user', trust_report_enabled: false }

    const wrapperRelay = mount(UserTrustReportView)
    await flushPromises()

    expect(hoisted.routerReplaceMock).toHaveBeenCalledWith('/dashboard')
    expect(hoisted.apiGetMock).not.toHaveBeenCalled()
    expect(wrapperRelay.find('[data-testid="trust-center-iframe"]').exists()).toBe(false)
  })

  it('embeds authenticated srcdoc report for terminal customer when global customer switch is ON even if public /trust is disabled', async () => {
    const sampleHtml = '<!doctype html><html><body><h1>Customer Report</h1></body></html>'
    hoisted.appStoreState.cachedPublicSettings = {
      trust_report_public_enabled: false,
      trust_report_customer_enabled: true,
    }
    hoisted.authStoreState.user = { id: 1, role: 'user', trust_report_enabled: true }
    hoisted.apiGetMock.mockResolvedValue({
      data: {
        configured: true,
        public_enabled: false,
        title: 'TokenKey Eval Report',
        updated_at: '2026-12-12T06:00:00Z',
        html: sampleHtml,
      },
    })

    const wrapper = mount(UserTrustReportView)
    await flushPromises()

    expect(hoisted.routerReplaceMock).not.toHaveBeenCalled()
    expect(hoisted.apiGetMock).toHaveBeenCalledWith('/user/trust-report')
    const iframe = wrapper.find('[data-testid="trust-center-iframe"]')
    expect(iframe.exists()).toBe(true)
    expect(iframe.attributes('srcdoc')).toBe(sampleHtml)
    expect(wrapper.find('[data-testid="trust-center-open-link"]').exists()).toBe(false)
  })
})

describe('SettingsView & FeaturesPanel trust_report_public_enabled wiring', () => {
  const here = dirname(fileURLToPath(import.meta.url))
  const settingsViewSource = readFileSync(resolve(here, '../SettingsView.vue'), 'utf8')
  const featuresPanelSource = readFileSync(resolve(here, '../settings/FeaturesPanel.vue'), 'utf8')
  const adminZoomCssSource = readFileSync(
    resolve(here, '../../../styles/admin-ui-zoom.tk.css'),
    'utf8',
  )

  it('wires trust_report_public_enabled and trust_report_customer_enabled through SettingsView save payload and FeaturesPanel toggles', () => {
    expect(settingsViewSource).toContain('trust_report_public_enabled: false')
    expect(settingsViewSource).toContain('trust_report_customer_enabled: false')
    expect(settingsViewSource).toContain(
      'trust_report_public_enabled: form.trust_report_public_enabled',
    )
    expect(settingsViewSource).toContain(
      'trust_report_customer_enabled: form.trust_report_customer_enabled',
    )
    expect(featuresPanelSource).toContain('v-model="form.trust_report_customer_enabled"')
    expect(featuresPanelSource).toContain('v-model="form.trust_report_public_enabled"')
    expect(featuresPanelSource).toContain('to="/admin/trust-report"')
  })

  it('registers .trust-report-page flex-fill under html.tk-admin-ui-zoom so zoomed-out admin shell leaves no bottom dead band', () => {
    expect(adminZoomCssSource).toContain('html.tk-admin-ui-zoom .trust-report-page')
  })

  it('injects the host SPA CSP nonce into executable srcdoc <script> tags while skipping application/json blocks', () => {
    const raw =
      '<!doctype html><html><body><script type="application/json">{"a":1}</script><script>window.__ok=1;</script><script nonce="existing">ok()</script></body></html>'
    expect(prepareTrustReportSrcdoc(raw)).toBe(raw)

    const hostScript = document.createElement('script')
    hostScript.setAttribute('nonce', 'hostNonce42==')
    document.head.appendChild(hostScript)
    try {
      const prepared = prepareTrustReportSrcdoc(raw)
      expect(prepared).toContain('<script type="application/json">{"a":1}</script>')
      expect(prepared).toContain('<script nonce="hostNonce42==">window.__ok=1;</script>')
      expect(prepared).toContain('<script nonce="existing">ok()</script>')
    } finally {
      hostScript.remove()
    }
  })
})
