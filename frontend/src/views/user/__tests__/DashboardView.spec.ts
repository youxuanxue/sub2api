import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import DashboardView from '../DashboardView.vue'
import { USER_DASHBOARD_STATS_TIMEOUT_MS } from '@/api/usage'

const {
  getDashboardStats,
  getDashboardTrend,
  getDashboardModels,
  getByDateRange,
  getAutopilotSavings,
  getMyPlatformQuotas,
  refreshUser,
} = vi.hoisted(() => ({
  getDashboardStats: vi.fn(),
  getDashboardTrend: vi.fn(),
  getDashboardModels: vi.fn(),
  getByDateRange: vi.fn(),
  getAutopilotSavings: vi.fn(),
  getMyPlatformQuotas: vi.fn(),
  refreshUser: vi.fn(),
}))

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key,
    }),
  }
})

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: { id: 16, balance: 520.5 },
    isSimpleMode: false,
    refreshUser,
  }),
}))

vi.mock('@/api/usage', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api/usage')>()
  return {
    ...actual,
    usageAPI: {
      getDashboardStats,
      getDashboardTrend,
      getDashboardModels,
      getByDateRange,
      getAutopilotSavings,
    },
  }
})

vi.mock('@/api/user', () => ({
  getMyPlatformQuotas,
}))

describe('DashboardView (/dashboard)', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    refreshUser.mockResolvedValue(undefined)
    getDashboardTrend.mockResolvedValue({ trend: [{ date: '2026-12-13', requests: 10 }] })
    getDashboardModels.mockResolvedValue({ models: [{ model: 'gpt-5', requests: 10 }] })
    getByDateRange.mockResolvedValue({ items: [{ id: 1, model: 'gpt-5' }] })
    getAutopilotSavings.mockResolvedValue({ summary: null })
    getMyPlatformQuotas.mockResolvedValue({ platform_quotas: [] })
  })

  it('configures 60s axios timeout on getDashboardStats for cold whale historical prefix loads', () => {
    expect(USER_DASHBOARD_STATS_TIMEOUT_MS).toBe(60_000)
  })

  it('never renders a blank page when getDashboardStats fails and recovers cleanly on retry', async () => {
    getDashboardStats.mockRejectedValueOnce(new Error('timeout of 30000ms exceeded'))

    const wrapper = mount(DashboardView, {
      global: {
        stubs: {
          LoadingSpinner: { template: '<div data-testid="loading-spinner" />' },
          EmailVerificationGateBanner: true,
          UserQuickConnectCard: true,
          VariantCDashboardSpotlight: true,
          VariantCDashboardPolymorph: true,
          UserDashboardStats: { template: '<div data-testid="user-dashboard-stats" />' },
          UserDashboardCharts: { template: '<div data-testid="user-dashboard-charts" />' },
          UserDashboardRecentUsage: { template: '<div data-testid="user-dashboard-recent" />' },
          UserDashboardQuickActions: { template: '<div data-testid="user-dashboard-quick-actions" />' },
          AutopilotSavingsCard: { template: '<div data-testid="autopilot-savings-card" />' },
        },
      },
    })

    await flushPromises()

    // Charts, recent usage, and quick actions MUST still render even when stats fails
    expect(wrapper.find('[data-testid="user-dashboard-stats"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="dashboard-stats-error"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="user-dashboard-charts"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="user-dashboard-recent"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="user-dashboard-quick-actions"]').exists()).toBe(true)

    // Clicking retry reloads stats and replaces the error banner with UserDashboardStats
    getDashboardStats.mockResolvedValueOnce({
      total_api_keys: 2,
      active_api_keys: 2,
      total_requests: 5_000_100,
      today_requests: 100,
    })

    await wrapper.get('[data-testid="dashboard-stats-retry"]').trigger('click')
    await flushPromises()

    expect(getDashboardStats).toHaveBeenCalledTimes(2)
    expect(wrapper.find('[data-testid="dashboard-stats-error"]').exists()).toBe(false)
    expect(wrapper.find('[data-testid="user-dashboard-stats"]').exists()).toBe(true)
  })
})
