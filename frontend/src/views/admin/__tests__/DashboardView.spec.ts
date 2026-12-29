import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import type { DashboardStats, GroupStat } from '@/types'
import DashboardView from '../DashboardView.vue'

const { getSnapshotV2, getUserUsageTrend, getUserSpendingRanking, routerPush } = vi.hoisted(() => ({
  getSnapshotV2: vi.fn(),
  getUserUsageTrend: vi.fn(),
  getUserSpendingRanking: vi.fn(),
  routerPush: vi.fn()
}))

vi.mock('vue-chartjs', () => ({
  Line: { name: 'Line', props: ['data', 'options'], template: '<div class="line-chart" />' }
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    dashboard: {
      getSnapshotV2,
      getUserUsageTrend,
      getUserSpendingRanking
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn()
  })
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({
    push: routerPush
  })
}))

vi.mock('@/composables/useBatchImageAccess', () => ({
  useBatchImageAccess: () => ({
    canUseBatchImage: { value: false },
    refreshBatchImageAccess: vi.fn()
  })
}))

vi.mock('vue-chartjs', () => ({
  Line: {
    name: 'Line',
    props: ['data', 'options'],
    template: '<div data-test="line-chart"></div>'
  }
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key
    })
  }
})

const formatLocalDate = (date: Date): string => {
  const year = date.getFullYear()
  const month = String(date.getMonth() + 1).padStart(2, '0')
  const day = String(date.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

const createDashboardStats = (): DashboardStats => ({
  total_users: 0,
  today_new_users: 0,
  active_users: 0,
  hourly_active_users: 0,
  stats_updated_at: '',
  stats_stale: false,
  total_api_keys: 0,
  active_api_keys: 0,
  total_accounts: 0,
  normal_accounts: 0,
  error_accounts: 0,
  ratelimit_accounts: 0,
  overload_accounts: 0,
  total_requests: 0,
  total_input_tokens: 0,
  total_output_tokens: 0,
  total_cache_creation_tokens: 0,
  total_cache_read_tokens: 0,
  total_tokens: 0,
  total_cost: 0,
  total_actual_cost: 0,
  total_account_cost: 0,
  today_requests: 0,
  today_input_tokens: 0,
  today_output_tokens: 0,
  today_cache_creation_tokens: 0,
  today_cache_read_tokens: 0,
  today_tokens: 0,
  today_cost: 0,
  today_actual_cost: 0,
  today_account_cost: 0,
  average_duration_ms: 0,
  average_gateway_latency_ms: 0,
  uptime: 0,
  rpm: 0,
  tpm: 0,
  by_platform: []
})

const createGroupStat = (overrides: Partial<GroupStat>): GroupStat => ({
  group_id: 1,
  group_name: 'group-1',
  requests: 1,
  input_tokens: 0,
  output_tokens: 0,
  cache_creation_tokens: 0,
  cache_read_tokens: 0,
  cache_telemetry_unavailable_input_tokens: 0,
  total_tokens: 0,
  cost: 0,
  actual_cost: 0,
  account_cost: 0,
  ...overrides
})

const mountDashboard = () =>
  mount(DashboardView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        LoadingSpinner: true,
        Icon: true,
        DateRangePicker: true,
        Select: true,
        ModelDistributionChart: true,
        TokenUsageTrend: true,
        OpsDashboard: true,
        Line: true
      }
    }
  })

describe('admin DashboardView', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    getSnapshotV2.mockReset()
    getUserUsageTrend.mockReset()
    getUserSpendingRanking.mockReset()
    routerPush.mockReset()

    getSnapshotV2.mockResolvedValue({
      stats: createDashboardStats(),
      trend: [],
      models: [],
      groups: []
    })
    getUserUsageTrend.mockResolvedValue({
      trend: [],
      start_date: '',
      end_date: '',
      granularity: 'hour'
    })
    getUserSpendingRanking.mockResolvedValue({
      ranking: [],
      total_actual_cost: 0,
      total_requests: 0,
      total_tokens: 0,
      start_date: '',
      end_date: ''
    })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('uses last 24 hours as default dashboard range', async () => {
    mountDashboard()

    await flushPromises()

    const now = new Date()
    const yesterday = new Date(now.getTime() - 24 * 60 * 60 * 1000)

    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
    expect(getSnapshotV2).toHaveBeenCalledWith(expect.objectContaining({
      start_date: formatLocalDate(yesterday),
      end_date: formatLocalDate(now),
      granularity: 'hour',
      include_stats: true,
      include_trend: true,
      include_model_stats: true,
      include_group_stats: true,
      include_users_trend: true,
      users_trend_limit: 12
    }))

    vi.advanceTimersByTime(120)
    await flushPromises()

    expect(getSnapshotV2).toHaveBeenCalledTimes(1)
    expect(getUserSpendingRanking).toHaveBeenCalledTimes(1)
  })

  it('switches user metrics through the snapshot owner without a parallel trend request', async () => {
    const wrapper = mountDashboard()
    await flushPromises()
    const spending = wrapper.findAll('button').find(button => button.text() === 'admin.dashboard.actualSpending')!
    await spending.trigger('click')
    await flushPromises()
    expect(getSnapshotV2).toHaveBeenLastCalledWith(expect.objectContaining({ users_trend_metric: 'actual_cost' }))
    expect(getUserUsageTrend).not.toHaveBeenCalled()
    expect(spending.attributes('aria-pressed')).toBe('true')
    await spending.trigger('click')
    expect(getSnapshotV2).toHaveBeenCalledTimes(2)
    const tokens = wrapper.findAll('button').find(button => button.attributes('aria-pressed') === 'false')!
    await tokens.trigger('click')
    await flushPromises()
    expect(getSnapshotV2).toHaveBeenLastCalledWith(expect.objectContaining({ users_trend_metric: 'tokens' }))
    wrapper.unmount()
  })

  it('shows a canonical Google platform card without source-channel names', async () => {
    getSnapshotV2.mockResolvedValue({
      stats: {
        ...createDashboardStats(),
        total_actual_cost: 8,
        today_actual_cost: 6,
        by_platform: [{
          platform: 'google',
          total_requests: 8,
          total_tokens: 80,
          total_actual_cost: 8,
          today_requests: 6,
          today_tokens: 60,
          today_actual_cost: 6
        }]
      },
      trend: [],
      models: [],
      groups: []
    })

    const wrapper = mountDashboard()
    await flushPromises()

    const breakdown = wrapper.get('[data-testid="platform-usage-breakdown"]')
    expect(breakdown.text()).toContain('Google')
    expect(breakdown.text()).not.toContain('Gemini')
    expect(breakdown.text()).not.toContain('Antigravity')
    expect(breakdown.text()).toContain('$8.00')
    expect(breakdown.text()).not.toContain('$8.0000')
  })

  it('shows the observable rate and the five highest-impact groups', async () => {
    vi.setSystemTime(new Date('2026-07-16T08:43:21Z'))
    const endTs = Date.UTC(2026, 6, 16, 8, 43, 0)
    const startTs = endTs - 24 * 60 * 60 * 1000
    getSnapshotV2.mockResolvedValue({
      stats: createDashboardStats(),
      trend: [],
      models: [],
      groups: [
        createGroupStat({ group_id: 6, group_name: 'sixth', input_tokens: 10, total_tokens: 10 }),
        createGroupStat({ group_id: 2, group_name: 'kiro', input_tokens: 800, cache_telemetry_unavailable_input_tokens: 800, total_tokens: 800 }),
        createGroupStat({ group_id: 4, group_name: 'fourth', input_tokens: 100, cache_read_tokens: 100, total_tokens: 200 }),
        createGroupStat({ group_id: 1, group_name: 'largest', input_tokens: 600, cache_read_tokens: 400, total_tokens: 1000 }),
        createGroupStat({ group_id: 5, group_name: 'fifth', input_tokens: 100, total_tokens: 100 }),
        createGroupStat({ group_id: 3, group_name: 'partial', input_tokens: 300, cache_read_tokens: 100, cache_telemetry_unavailable_input_tokens: 200, total_tokens: 400 })
      ]
    })

    const wrapper = mountDashboard()
    await flushPromises()

    expect(wrapper.get('[data-testid="prompt-cache-card"] [data-testid="prompt-cache-rate"]').text()).toBe('39.7%')
    expect(wrapper.get('[data-testid="prompt-cache-overall-status"]').text()).toBe('admin.dashboard.promptCachePartiallyObservable')
    const rows = wrapper.findAll('[data-testid="prompt-cache-group-row"]')
    expect(rows).toHaveLength(5)
    expect(rows.map((row) => row.attributes('data-group-id'))).toEqual(['1', '2', '3', '4', '5'])
    expect(rows[1].get('[data-testid="prompt-cache-status"]').text()).toBe('admin.dashboard.promptCacheUnavailable')
    expect(rows[1].text()).not.toContain('0.0%')
    expect(rows[2].get('[data-testid="prompt-cache-status"]').text()).toBe('admin.dashboard.promptCachePartiallyObservable')
    expect(rows[2].get('[data-testid="prompt-cache-rate"]').text()).toBe('50.0%')

    await rows[0].trigger('click')
    expect(routerPush).toHaveBeenCalledWith(expect.objectContaining({
      path: '/admin/usage',
      query: expect.objectContaining({ group_id: '1', start_ts: startTs, end_ts: endTs })
    }))
  })

  it('shows unavailable instead of zero when all prompt traffic lacks cache telemetry', async () => {
    getSnapshotV2.mockResolvedValue({
      stats: createDashboardStats(),
      trend: [],
      models: [],
      groups: [createGroupStat({
        group_id: 9,
        group_name: 'kiro-only',
        input_tokens: 900,
        cache_telemetry_unavailable_input_tokens: 900,
        total_tokens: 900
      })]
    })

    const wrapper = mountDashboard()
    await flushPromises()

    const card = wrapper.get('[data-testid="prompt-cache-card"]')
    expect(card.get('[data-testid="prompt-cache-status"]').text()).toBe('admin.dashboard.promptCacheUnavailable')
    expect(card.text()).not.toContain('0.0%')
  })

  it('uses DOM legend buttons for recent usage and toggles the matching dataset', async () => {
    getSnapshotV2.mockResolvedValue({
      stats: createDashboardStats(),
      trend: [],
      models: [],
      users_trend: [
        {
          date: '2026-07-10',
          user_id: 1,
          username: 'alice',
          email: 'alice@example.com',
          requests: 1,
          tokens: 100,
          cost: 0,
          actual_cost: 0
        },
        {
          date: '2026-07-10',
          user_id: 2,
          username: '',
          email: 'bob@example.com',
          requests: 1,
          tokens: 200,
          cost: 0,
          actual_cost: 0
        }
      ]
    })

    const wrapper = mountDashboard()
    await flushPromises()

    const legend = wrapper.get('[data-test="recent-usage-legend"]')
    const buttons = legend.findAll('button')
    expect(buttons).toHaveLength(2)
    expect(buttons[0].text()).toContain('alice')
    expect(buttons[1].text()).toContain('bob@example.com')

    const line = wrapper.getComponent({ name: 'Line' })
    expect(line.props('options').plugins.legend.display).toBe(false)
    expect(line.props('data').datasets.map((dataset: any) => dataset.hidden)).toEqual([
      false,
      false
    ])

    await buttons[1].trigger('click')
    await flushPromises()

    expect(buttons[1].attributes('aria-pressed')).toBe('false')
    expect(wrapper.getComponent({ name: 'Line' }).props('data').datasets.map((dataset: any) => dataset.hidden)).toEqual([
      false,
      true
    ])
  })

  it('stacks recent usage (Top 12) directly inside the 1C right column and enables fillHeight on ModelDistributionChart', async () => {
    getSnapshotV2.mockResolvedValue({
      stats: createDashboardStats(),
      trend: [],
      models: [],
      users_trend: [
        {
          date: '2026-07-10',
          user_id: 1,
          username: 'alice',
          email: 'alice@example.com',
          requests: 1,
          tokens: 100,
          cost: 0,
          actual_cost: 0
        }
      ]
    })

    const wrapper = mountDashboard()
    await flushPromises()

    const rightStack = wrapper.get('[data-testid="admin-dashboard-1c-right-stack"]')
    expect(rightStack.findComponent({ name: 'TokenUsageTrend' }).exists() || rightStack.find('token-usage-trend-stub').exists()).toBe(true)
    expect(rightStack.findAll('[data-test="recent-usage-legend"]')).toHaveLength(1)
    expect(wrapper.findAll('[data-test="recent-usage-legend"]')).toHaveLength(1)

    const modelDist = wrapper.find('model-distribution-chart-stub')
    expect(modelDist.attributes('fill-height') ?? modelDist.attributes('fillheight')).toBe('true')
    wrapper.unmount()
  })

  it('defaults to domestic model-family breakdown when by_model_family is present and toggles back to by_platform', async () => {
    getSnapshotV2.mockResolvedValue({
      stats: {
        ...createDashboardStats(),
        total_actual_cost: 100,
        today_actual_cost: 15,
        by_platform: [{
          platform: 'newapi',
          total_requests: 1000,
          total_tokens: 100000,
          total_actual_cost: 100,
          today_requests: 100,
          today_tokens: 10000,
          today_actual_cost: 15
        }],
        by_model_family: [
          { platform: 'kimi', total_requests: 400, total_tokens: 40000, total_actual_cost: 60, today_requests: 40, today_tokens: 4000, today_actual_cost: 9 },
          { platform: 'deepseek', total_requests: 500, total_tokens: 50000, total_actual_cost: 30, today_requests: 50, today_tokens: 5000, today_actual_cost: 5 },
          { platform: 'qwen', total_requests: 100, total_tokens: 10000, total_actual_cost: 10, today_requests: 10, today_tokens: 1000, today_actual_cost: 1 }
        ]
      },
      trend: [],
      models: [],
      groups: []
    })

    const wrapper = mountDashboard()
    await flushPromises()

    const breakdown = wrapper.get('[data-testid="platform-usage-breakdown"]')
    expect(breakdown.text()).toContain('Kimi')
    expect(breakdown.text()).toContain('DeepSeek')
    expect(breakdown.text()).toContain('Qwen')
    expect(breakdown.text()).not.toContain('Extension Engine')

    await wrapper.get('[data-testid="mode-platform"]').trigger('click')
    await flushPromises()
    expect(breakdown.text()).toContain('Extension Engine')
    wrapper.unmount()
  })

  it('uses compact non-cyan brand-distinct prompt cache icon on Variant C default (1C) skin', async () => {
    const wrapper = mountDashboard()
    await flushPromises()

    const iconWrap = wrapper.get('[data-testid="prompt-cache-icon-wrap"]')
    expect(iconWrap.classes()).not.toContain('bg-cyan-100')
    expect(iconWrap.classes()).toContain('bg-[#f3eeff]')
    wrapper.unmount()
  })

  it('embeds OpsDashboard directly on the same page with zero nested sub-tab bar', async () => {
    const wrapper = mountDashboard()
    await flushPromises()

    const opsSection = wrapper.get('[data-testid="dashboard-embedded-ops"]')
    expect(opsSection.exists()).toBe(true)
    expect(opsSection.find('ops-dashboard-stub').exists() || opsSection.findComponent({ name: 'OpsDashboard' }).exists()).toBe(true)
    wrapper.unmount()
  })
})
