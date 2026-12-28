import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'

import ModelDistributionChart from '../ModelDistributionChart.vue'

const { getUserBreakdown } = vi.hoisted(() => ({
  getUserBreakdown: vi.fn(),
}))

vi.mock('@/api/admin/dashboard', () => ({
  getUserBreakdown,
}))

const messages: Record<string, string> = {
  'admin.dashboard.modelDistribution': 'Model Distribution',
  'admin.dashboard.spendingRankingTitle': 'User Spending Ranking',
  'admin.dashboard.viewModelDistribution': 'Model Distribution',
  'admin.dashboard.viewSpendingRanking': 'User Spending Ranking',
  'admin.dashboard.spendingRankingUser': 'User',
  'admin.dashboard.spendingRankingRequests': 'Requests',
  'admin.dashboard.spendingRankingTokens': 'Tokens',
  'admin.dashboard.spendingRankingSpend': 'Spend',
  'admin.dashboard.spendingRankingOther': 'Others',
  'admin.dashboard.model': 'Model',
  'admin.dashboard.requests': 'Requests',
  'admin.dashboard.tokens': 'Tokens',
  'admin.dashboard.actual': 'Actual',
  'admin.dashboard.accountCost': 'Account Cost',
  'usage.cost': 'Cost',
  'admin.dashboard.standard': 'Standard',
  'admin.dashboard.metricTokens': 'By Tokens',
  'admin.dashboard.metricActualCost': 'By Actual Cost',
  'admin.dashboard.noDataAvailable': 'No data available',
  'admin.redeem.userPrefix': 'User #{id}',
}

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) => {
        const message = messages[key] ?? key
        return params
          ? message.replace(/\{(\w+)\}/g, (_, name: string) => String(params[name]))
          : message
      },
    }),
  }
})

vi.mock('vue-chartjs', () => ({
  Doughnut: {
    props: ['data'],
    template: '<div class="chart-data">{{ JSON.stringify(data) }}</div>',
  },
}))

describe('ModelDistributionChart', () => {
  const modelStats = [
    {
      model: 'model-a',
      requests: 8,
      input_tokens: 100,
      output_tokens: 50,
      cache_creation_tokens: 0,
      cache_read_tokens: 0,
      total_tokens: 1000,
      cost: 1.5,
      actual_cost: 0.2,
      account_cost: 1.1,
    },
    {
      model: 'model-b',
      requests: 3,
      input_tokens: 40,
      output_tokens: 20,
      cache_creation_tokens: 0,
      cache_read_tokens: 0,
      total_tokens: 500,
      cost: 0.5,
      actual_cost: 1.4,
      account_cost: 0.6,
    },
  ]

  it('uses total_tokens and token ordering by default', () => {
    const wrapper = mount(ModelDistributionChart, {
      props: {
        modelStats,
      },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

    const chartData = JSON.parse(wrapper.find('.chart-data').text())
    expect(chartData.labels).toEqual(['model-a', 'model-b'])
    expect(chartData.datasets[0].data).toEqual([1000, 500])

    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].text()).toContain('model-a')
    expect(rows[1].text()).toContain('model-b')

    const options = (wrapper.vm as any).$?.setupState.doughnutOptions
    const label = options.plugins.tooltip.callbacks.label({
      label: 'model-a',
      raw: 1000,
      dataset: { data: [1000, 500] },
    })
    expect(label).toBe('model-a: 1.00K (66.7%)')
  })

  it('uses actual_cost and reorders rows in actual cost mode', () => {
    const wrapper = mount(ModelDistributionChart, {
      props: {
        modelStats,
        metric: 'actual_cost',
      },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

    const chartData = JSON.parse(wrapper.find('.chart-data').text())
    expect(chartData.labels).toEqual(['model-b', 'model-a'])
    expect(chartData.datasets[0].data).toEqual([1.4, 0.2])

    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].text()).toContain('model-b')
    expect(rows[1].text()).toContain('model-a')

    const options = (wrapper.vm as any).$?.setupState.doughnutOptions
    const label = options.plugins.tooltip.callbacks.label({
      label: 'model-b',
      raw: 1.4,
      dataset: { data: [1.4, 0.2] },
    })
    expect(label).toBe('model-b: $1.40 (87.5%)')
  })

  it('can hide account cost for user usage stats without account_cost', () => {
    const wrapper = mount(ModelDistributionChart, {
      props: {
        modelStats,
        showAccountCost: false,
      },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

    expect(wrapper.text()).not.toContain('Account Cost')
    expect(wrapper.findAll('thead th')).toHaveLength(5)
    expect(wrapper.findAll('tbody tr')[0].findAll('td')).toHaveLength(5)
  })

  it('can hide standard cost for user usage stats', () => {
    const wrapper = mount(ModelDistributionChart, {
      props: {
        modelStats,
        showAccountCost: false,
        showStandardCost: false,
      },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

    expect(wrapper.text()).not.toContain('Standard')
    expect(wrapper.text()).toContain('Cost')
    expect(wrapper.findAll('thead th')).toHaveLength(4)
    expect(wrapper.findAll('tbody tr')[0].findAll('td')).toHaveLength(4)
  })

  it('passes the parent account and date window to model breakdowns', async () => {
    getUserBreakdown.mockResolvedValueOnce({
      users: [{
        user_id: 16,
        email: 'compute@example.com',
        requests: 25,
        input_tokens: 10,
        output_tokens: 5,
        cache_tokens: 0,
        total_tokens: 15,
        cost: 8,
        actual_cost: 2,
        account_cost: 8,
      }],
    })

    const wrapper = mount(ModelDistributionChart, {
      props: {
        modelStats,
        startDate: '2026-08-22',
        endDate: '2026-09-20',
        filters: { account_id: 150 },
        breakdownCostField: 'account_cost',
      },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

    await wrapper.findAll('tbody tr')[0].trigger('click')

    expect(getUserBreakdown).toHaveBeenCalledWith(expect.objectContaining({
      account_id: 150,
      start_date: '2026-08-22',
      end_date: '2026-09-20',
      model: 'model-a',
    }))
    expect(wrapper.text()).toContain('$8.00')
    expect(wrapper.text()).not.toContain('$2.00')
  })

  it('uses the dashboard user label policy and renders Others with a dedicated chart color', async () => {
    const wrapper = mount(ModelDistributionChart, {
      props: {
        modelStats: [],
        enableRankingView: true,
        rankingItems: [
          { user_id: 1, email: 'alpha@example.com', username: 'alpha', actual_cost: 12, requests: 10, tokens: 1000 },
          { user_id: 2, email: 'beta@example.com', username: '   ', actual_cost: 8, requests: 6, tokens: 600 },
          { user_id: 3, email: '   ', username: '', actual_cost: 0, requests: 0, tokens: 0 },
        ],
        rankingTotalActualCost: 30,
        rankingTotalRequests: 20,
        rankingTotalTokens: 2000,
      },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

    const rankingButton = wrapper.findAll('button').find((button) => button.text() === 'User Spending Ranking')
    expect(rankingButton).toBeTruthy()
    await rankingButton!.trigger('click')

    const chartData = JSON.parse(wrapper.find('.chart-data').text())
    expect(chartData.labels).toEqual([
      '#1 alpha',
      '#2 beta@example.com',
      '#3 User #3',
      'Others',
    ])
    expect(chartData.datasets[0].data).toEqual([12, 8, 0, 10])
    expect(chartData.datasets[0].backgroundColor[0]).toBe('#3b82f6')
    expect(chartData.datasets[0].backgroundColor[3]).toBe('#94a3b8')
    expect(chartData.datasets[0].backgroundColor[3]).not.toBe(chartData.datasets[0].backgroundColor[0])

    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(4)
    expect(rows[0].text()).toContain('alpha')
    expect(rows[0].text()).not.toContain('alpha@example.com')
    expect(rows[1].text()).toContain('beta@example.com')
    expect(rows[2].text()).toContain('User #3')
    expect(rows[3].text()).toContain('Others')
    expect(rows[3].text()).toContain('4')
    expect(rows[3].text()).toContain('400')
    expect(rows[3].text()).toContain('$10.00')
  })

  describe('polymorphic geometries across multi-brand skins', () => {
    afterEach(() => {
      delete document.documentElement.dataset.tkSkin
    })

    it('renders 1C (04) thin rounded jewel ring with center total readout', () => {
      document.documentElement.dataset.tkSkin = '04'
      const wrapper = mount(ModelDistributionChart, {
        props: { modelStats },
        global: { stubs: { LoadingSpinner: true } },
      })
      const options = (wrapper.vm as any).$?.setupState.doughnutOptions
      expect(options.cutout).toBe('72%')
      expect(wrapper.find('[data-testid="chart-jewel-ring-total"]').exists()).toBe(true)
      const chartData = JSON.parse(wrapper.find('.chart-data').text())
      expect(chartData.datasets[0].backgroundColor[0]).toBe('#5b3df5')
    })

    it('renders 2C (02) 180-degree semi-circle cyan-teal arch gauge', () => {
      document.documentElement.dataset.tkSkin = '02'
      const wrapper = mount(ModelDistributionChart, {
        props: { modelStats },
        global: { stubs: { LoadingSpinner: true } },
      })
      const options = (wrapper.vm as any).$?.setupState.doughnutOptions
      expect(options.rotation).toBe(-90)
      expect(options.circumference).toBe(180)
      expect(options.cutout).toBe('68%')
      expect(wrapper.find('[data-testid="chart-semi-gauge"]').exists()).toBe(true)
      const chartData = JSON.parse(wrapper.find('.chart-data').text())
      expect(chartData.datasets[0].backgroundColor[0]).toBe('#00848b')
    })

    it('renders 3C (03) solid sector pie in Riviera Sapphire & Gold palette', () => {
      document.documentElement.dataset.tkSkin = '03'
      const wrapper = mount(ModelDistributionChart, {
        props: { modelStats },
        global: { stubs: { LoadingSpinner: true } },
      })
      const options = (wrapper.vm as any).$?.setupState.doughnutOptions
      expect(options.cutout).toBe('0%')
      expect(wrapper.find('[data-testid="chart-solid-pie"]').exists()).toBe(true)
      const chartData = JSON.parse(wrapper.find('.chart-data').text())
      expect(chartData.datasets[0].backgroundColor[0]).toBe('#0b2254')
      expect(chartData.datasets[0].backgroundColor).not.toContain('#f59e0b')
      expect(chartData.datasets[0].backgroundColor).not.toContain('#10b981')
      expect(wrapper.find('table').classes()).toContain('text-[11px]')
      expect(wrapper.html()).not.toContain('text-green-600')
      expect(wrapper.html()).not.toContain('text-orange-500')
    })

    it('caps 1C table height when fillHeight is false and stretches flush when fillHeight is true', () => {
      document.documentElement.dataset.tkSkin = '04'
      const capped = mount(ModelDistributionChart, {
        props: { modelStats, fillHeight: false },
        global: { stubs: { LoadingSpinner: true } },
      })
      const cappedScroll = capped.find('table').element.parentElement!
      expect(cappedScroll.className).toContain('max-h-56')
      expect(cappedScroll.className).toContain('overflow-y-auto')

      const stretched = mount(ModelDistributionChart, {
        props: { modelStats, fillHeight: true },
        global: { stubs: { LoadingSpinner: true } },
      })
      expect(stretched.classes()).toContain('h-full')
      const stretchedScroll = stretched.find('table').element.parentElement!
      expect(stretchedScroll.className).toContain('flex-1')
      expect(stretchedScroll.className).toContain('overflow-y-auto')
      expect(stretchedScroll.className).toContain('lg:max-h-none')
    })
  })
})
