import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import OpenAIUsageCell from '../OpenAIUsageCell.vue'
import UsageProgressBar from '../../UsageProgressBar.vue'
import type { Account, AccountUsageInfo } from '@/types'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) =>
        params?.window ? `${key}:${params.window}` : key
    })
  }
})

function makeVolcAccount(): Account {
  return {
    id: 501,
    name: 'volc-agent-plan-1',
    platform: 'newapi',
    type: 'apikey',
    channel_type: 45,
    credentials: { base_url: 'https://ark.cn-beijing.volces.com/api/plan/v3' },
    extra: {},
    concurrency: 5,
    priority: 1,
    rate_multiplier: 1,
    status: 'active',
    error_message: '',
    auto_pause_on_expired: false,
    created_at: '2026-12-01T00:00:00Z',
    updated_at: '2026-12-01T00:00:00Z',
    schedulable: true
  } as Account
}

describe('OpenAIUsageCell dual-track Token Plan source badges', () => {
  it('propagates official vs estimated source badges onto 5h, 7d, and 1mo bars', async () => {
    const estimatedUsage: AccountUsageInfo = {
      source: 'passive',
      updated_at: '2026-12-16T03:00:00Z',
      five_hour: {
        utilization: 24.5,
        utilization_unknown: false,
        source: 'estimated',
        resets_at: null,
        remaining_seconds: 0
      },
      seven_day: {
        utilization: 51.2,
        utilization_unknown: false,
        source: 'estimated',
        resets_at: null,
        remaining_seconds: 0
      },
      seven_day_sonnet: null,
      upstream_quota: {
        provider: 'newapi',
        source: 'estimated',
        state: 'observed',
        dimensions: [
          { key: 'newapi_5h', label: '5h', window: '5h', utilization: 24.5, source: 'estimated' },
          { key: 'newapi_7d', label: '7d', window: '7d', utilization: 51.2, source: 'estimated' },
          { key: 'newapi_monthly', label: 'Monthly', window: '1mo', utilization: 68.0, source: 'estimated' }
        ]
      }
    }

    const wrapper = mount(OpenAIUsageCell, {
      props: {
        account: makeVolcAccount(),
        usageOverride: estimatedUsage
      },
      global: {
        stubs: {
          OpenAIQuotaResetCell: true,
          TodayStatsBadges: true
        }
      }
    })
    await flushPromises()

    const bars = wrapper.findAllComponents(UsageProgressBar)
    expect(bars).toHaveLength(3)
    expect(bars.map(b => b.props('quotaSource'))).toEqual(['estimated', 'estimated', 'estimated'])
    expect(wrapper.findAll('[data-testid="quota-source-badge"]').map(el => el.text())).toEqual([
      'admin.accounts.usageWindow.sourceEstimated',
      'admin.accounts.usageWindow.sourceEstimated',
      'admin.accounts.usageWindow.sourceEstimated'
    ])

    const officialUsage: AccountUsageInfo = {
      ...estimatedUsage,
      five_hour: { ...estimatedUsage.five_hour!, utilization: 15, source: 'official' },
      seven_day: { ...estimatedUsage.seven_day!, utilization: 33, source: 'official' },
      upstream_quota: {
        provider: 'newapi',
        source: 'official',
        state: 'observed',
        dimensions: [
          { key: 'newapi_5h', label: '5h', window: '5h', utilization: 15, source: 'official' },
          { key: 'newapi_7d', label: '7d', window: '7d', utilization: 33, source: 'official' },
          { key: 'newapi_monthly', label: 'Monthly', window: '1mo', utilization: 48, source: 'official' }
        ]
      }
    }

    await wrapper.setProps({ usageOverride: officialUsage })
    await flushPromises()

    expect(wrapper.findAll('[data-testid="quota-source-badge"]').map(el => el.text())).toEqual([
      'admin.accounts.usageWindow.sourceOfficial',
      'admin.accounts.usageWindow.sourceOfficial',
      'admin.accounts.usageWindow.sourceOfficial'
    ])
  })
})
