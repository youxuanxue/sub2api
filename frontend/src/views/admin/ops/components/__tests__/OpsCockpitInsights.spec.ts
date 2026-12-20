import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import OpsDashboardHeader from '../OpsDashboardHeader.vue'
import OpsPoolWatermarkFunnelCard from '../OpsPoolWatermarkFunnelCard.vue'
import OpsModelHealthCard from '../OpsModelHealthCard.vue'
import OpsCustomerRadarCard from '../OpsCustomerRadarCard.vue'
import { parseTimeRangeMinutes } from '../../utils/opsFormatters'
import type { OpsDashboardOverview } from '@/api/admin/ops'

vi.mock('@/api', () => ({ adminAPI: { groups: { getAll: vi.fn().mockResolvedValue([]) } } }))
vi.mock('@/api/admin/ops', () => ({
  opsAPI: {
    getRealtimeTrafficSummary: vi.fn().mockResolvedValue({ enabled: true, summary: null }),
    getUserConcurrencyStats: vi.fn().mockResolvedValue({ enabled: true, user: {} })
  }
}))
vi.mock('@/stores', () => ({
  useAdminSettingsStore: () => ({
    opsRealtimeMonitoringEnabled: true,
    setOpsRealtimeMonitoringEnabledLocal: vi.fn()
  })
}))
vi.mock('@/composables/usePlatformOptions', () => ({
  usePlatformOptions: () => ({
    optionsWithAll: (allLabel: () => string) => [{ value: '', label: allLabel() }]
  }),
  getPlatformLabel: (p: string) => p.toUpperCase()
}))
vi.mock('vue-i18n', async () => ({
  ...(await vi.importActual<typeof import('vue-i18n')>('vue-i18n')),
  useI18n: () => ({
    t: (key: string, params?: Record<string, unknown>) =>
      params ? `${key}:${JSON.stringify(params)}` : key
  })
}))

describe('Ops Cockpit redesign components', () => {
  it('renders healthy and critical states in OpsDashboardHeader incident banner', async () => {
    const overview = { tps: { avg: 100 } } as OpsDashboardOverview
    const wrapper = mount(OpsDashboardHeader, {
      props: {
        overview,
        platform: '',
        groupId: null,
        timeRange: '1h',
        queryMode: 'auto',
        loading: false,
        lastUpdated: null,
        activeAlertCount: 0,
        poolCriticalCount: 0,
        poolWarningCount: 0
      },
      global: { stubs: { Select: true, HelpTooltip: true, BaseDialog: true, Icon: true } }
    })
    await flushPromises()

    const banner = wrapper.get('[data-testid="ops-incident-banner"]')
    expect(banner.text()).toContain('admin.ops.cockpit.bannerHealthy')

    await wrapper.setProps({ activeAlertCount: 2, poolCriticalCount: 1, paidFallbackSharePct: 35.5, paidFallbackCost: 12.34 })
    expect(banner.text()).toContain('admin.ops.cockpit.bannerActiveAlerts')
    expect(banner.text()).toContain('admin.ops.cockpit.bannerPoolCritical')
    expect(banner.text()).toContain('admin.ops.cockpit.bannerPaidFallbackHigh')

    wrapper.unmount()
  })

  it('renders pool watermarks and 3-tier fallback funnel and emits filter selection', async () => {
    const wrapper = mount(OpsPoolWatermarkFunnelCard, {
      props: {
        loading: false,
        refreshToken: 1,
        fallbackFunnel: {
          total_requests: 100,
          total_actual_cost: 20,
          paid_fallback_share_pct: 30,
          paid_fallback_cost: 9.5,
          tiers: [
            { tier: 'tier1_free_oauth', requests: 60, share_pct: 60, actual_cost: 8, total_cost: 8 },
            { tier: 'tier2_direct_grant', requests: 10, share_pct: 10, actual_cost: 2.5, total_cost: 2.5 },
            { tier: 'tier3_paid_fallback', requests: 30, share_pct: 30, actual_cost: 9.5, total_cost: 9.5 }
          ]
        },
        poolWatermarks: [
          {
            platform: 'openai',
            group_id: 2,
            group_name: 'GPT',
            total_accounts: 12,
            healthy_schedulable: 8,
            rate_limited: 3,
            recovering_within_60m: 3,
            hard_unavailable: 1,
            in_flight: 18,
            seats: 80,
            waiting: 0,
            load_rate_pct: 22.5,
            healthy_ratio: 66.7,
            projected_healthy_60m: 11,
            suggested_add_accounts: 0,
            verdict: 'self_healing_watch',
            strategy: 'balanced',
            summary_cn: '60m 自愈观察'
          }
        ]
      },
      global: { stubs: { OpsConcurrencyCard: true } }
    })

    expect(wrapper.text()).toContain('30.0%')
    expect(wrapper.text()).toContain('GPT')
    expect(wrapper.text()).toContain('8/12')
    expect(wrapper.text()).toContain('admin.ops.cockpit.poolSelfHealing')

    const poolBtn = wrapper.findAll('button').find((b) => b.text().includes('GPT'))
    expect(poolBtn).toBeTruthy()
    await poolBtn!.trigger('click')
    expect(wrapper.emitted('selectPlatform')?.[0]).toEqual(['openai'])
    expect(wrapper.emitted('selectGroup')?.[0]).toEqual([2])
    wrapper.unmount()
  })

  it('renders cross-platform model health scorecard and emits platform drill-down', async () => {
    const wrapper = mount(OpsModelHealthCard, {
      props: {
        loading: false,
        items: [
          {
            model: 'claude-opus-4-6',
            platform: 'anthropic',
            success_count: 99,
            platform_error_count: 1,
            client_error_count: 0,
            rate_limit_429_count: 2,
            total_requests: 100,
            sla_pct: 99.0,
            avg_ttft_ms: 820,
            avg_duration_ms: 4200,
            avg_tokens_per_sec: 48.6,
            total_tokens: 150000
          }
        ]
      }
    })

    expect(wrapper.text()).toContain('claude-opus-4-6')
    expect(wrapper.text()).toContain('99.0%')
    expect(wrapper.text()).toContain('820ms')
    expect(wrapper.text()).toContain('48.6')

    const platformBtn = wrapper.findAll('button').find((b) => b.text().includes('ANTHROPIC'))
    await platformBtn!.trigger('click')
    expect(wrapper.emitted('selectPlatform')?.[0]).toEqual(['anthropic'])
    wrapper.unmount()
  })

  it('renders customer error radar separating platform and client faults', async () => {
    const wrapper = mount(OpsCustomerRadarCard, {
      props: {
        loading: false,
        refreshToken: 1,
        errorUsers: [
          {
            user_id: 16,
            user_email: 'ict@example.com',
            username: '计算所',
            platform_error_count: 3,
            client_error_count: 7,
            total_error_count: 10,
            top_model: 'gpt-5.4',
            latest_status_code: 503,
            last_error_at: '2026-12-20T01:30:00Z'
          }
        ]
      }
    })

    expect(wrapper.text()).toContain('计算所')
    expect(wrapper.text()).toContain('HTTP 503')
    expect(wrapper.text()).toContain('admin.ops.cockpit.customerPlatformErr')
    expect(wrapper.text()).toContain('admin.ops.cockpit.customerClientErr')
    wrapper.unmount()
  })

  it('shows incomplete SLA badge with operational SLA fallback and parses long-range presets', async () => {
    const overview = {
      sla: 0.9995,
      request_count_total: 10000,
      success_count: 9995,
      official_sla: { incomplete: true, requests: 10000, faults: 1, rate: null }
    } as OpsDashboardOverview

    const wrapper = mount(OpsDashboardHeader, {
      props: {
        overview,
        platform: '',
        groupId: null,
        timeRange: 'this_month',
        queryMode: 'auto',
        loading: false,
        lastUpdated: null
      },
      global: { stubs: { Select: true, HelpTooltip: true, BaseDialog: true, Icon: true } }
    })
    await flushPromises()

    const slaCard = wrapper.get('[data-testid="ops-sla-card"]')
    expect(slaCard.get('[data-testid="ops-sla-incomplete-badge"]').text()).toContain('admin.ops.cockpit.slaIncompleteBadge')
    expect(slaCard.text()).toContain('admin.ops.cockpit.slaOperationalRef')
    expect(slaCard.text()).toContain('99.950')
    expect(slaCard.text()).toContain('admin.ops.timeRange.this_month')
    wrapper.unmount()

    expect(parseTimeRangeMinutes('7d')).toBe(7 * 24 * 60)
    expect(parseTimeRangeMinutes('14d')).toBe(14 * 24 * 60)
    expect(parseTimeRangeMinutes('30d')).toBe(30 * 24 * 60)
    expect(parseTimeRangeMinutes('this_month')).toBeGreaterThanOrEqual(60)
  })
})
