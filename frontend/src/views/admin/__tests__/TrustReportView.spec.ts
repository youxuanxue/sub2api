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
    hoisted.appStoreState.cachedPublicSettings = { trust_report_public_enabled: false }
  })

  it('fetches admin trust report HTML preview even while hidden from customers and toggles public visibility', async () => {
    const sampleHtml = '<!doctype html><html><body><h1>Trust Preview</h1></body></html>'
    hoisted.apiGetMock.mockResolvedValue({
      data: {
        configured: true,
        public_enabled: false,
        bytes: sampleHtml.length,
        sha256: 'abc123',
        updated_at: '2026-12-11T12:00:00Z',
        title: 'TokenKey Eval Report',
        html: sampleHtml,
      },
    })
    hoisted.updateSettingsMock.mockResolvedValue({
      trust_report_public_enabled: true,
    })

    const wrapper = mount(AdminTrustReportView)
    await flushPromises()

    expect(hoisted.apiGetMock).toHaveBeenCalledWith('/admin/trust-report', {
      params: { include_html: '1' },
    })
    const iframe = wrapper.find('[data-testid="trust-report-admin-iframe"]')
    expect(iframe.exists()).toBe(true)
    expect(iframe.attributes('srcdoc')).toBe(sampleHtml)
    expect(wrapper.find('[data-testid="trust-report-status-badge"]').text()).toBe(
      'trustReport.statusHidden',
    )
    expect(wrapper.find('[data-testid="trust-report-open-public"]').exists()).toBe(false)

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

  it('redirects back to /dashboard when per-user trust_report_enabled is false even if public link is enabled', async () => {
    hoisted.appStoreState.publicSettingsLoaded = true
    hoisted.appStoreState.cachedPublicSettings = { trust_report_public_enabled: true }

    const wrapper = mount(UserTrustReportView)
    await flushPromises()

    expect(hoisted.routerReplaceMock).toHaveBeenCalledWith('/dashboard')
    expect(hoisted.apiGetMock).not.toHaveBeenCalled()
    expect(wrapper.find('[data-testid="trust-center-iframe"]').exists()).toBe(false)
  })

  it('embeds authenticated srcdoc report for whitelisted customer even when public /trust is disabled', async () => {
    const sampleHtml = '<!doctype html><html><body><h1>Customer Report</h1></body></html>'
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

  it('wires trust_report_public_enabled through SettingsView save payload and FeaturesPanel toggle', () => {
    expect(settingsViewSource).toContain('trust_report_public_enabled: false')
    expect(settingsViewSource).toContain(
      'trust_report_public_enabled: form.trust_report_public_enabled',
    )
    expect(featuresPanelSource).toContain('v-model="form.trust_report_public_enabled"')
    expect(featuresPanelSource).toContain('to="/admin/trust-report"')
  })
})
