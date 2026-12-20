import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import type { AdminGroup, AdminUser, UserAttributeDefinition } from '@/types'
import type { PlatformQuotaItem } from '@/api/admin/users'
import UsersView from '../UsersView.vue'
import { resetUsersViewMetadataCache } from '../usersViewMetadataCache'

const {
  listUsers,
  getTierCounts,
  getAllGroups,
  getBatchUsersUsage,
  getPlatformQuotas,
  getBatchPlatformQuotas,
  listEnabledDefinitions,
  getBatchUserAttributes,
  showError,
  showSuccess
} = vi.hoisted(() => ({
  listUsers: vi.fn(),
  getTierCounts: vi.fn(),
  getAllGroups: vi.fn(),
  getBatchUsersUsage: vi.fn(),
  getPlatformQuotas: vi.fn(),
  getBatchPlatformQuotas: vi.fn(),
  listEnabledDefinitions: vi.fn(),
  getBatchUserAttributes: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    users: {
      list: listUsers,
      toggleStatus: vi.fn(),
      delete: vi.fn(),
      getTierCounts,
      bulkUpdateStatus: vi.fn(),
      getPlatformQuotas,
      getBatchPlatformQuotas
    },
    groups: {
      getAll: getAllGroups,
      getAllIncludingInactive: vi.fn().mockResolvedValue([])
    },
    dashboard: {
      getBatchUsersUsage
    },
    userAttributes: {
      listEnabledDefinitions,
      getBatchUserAttributes
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess
  })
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

const makeUser = (overrides: Partial<AdminUser> = {}): AdminUser => ({
  id: 10,
  username: 'u10',
  email: 'u10@example.com',
  role: 'user',
  balance: 100,
  concurrency: 5,
  status: 'active',
  allowed_groups: [],
  balance_notify_enabled: false,
  balance_notify_threshold: null,
  balance_notify_extra_emails: [],
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
  notes: '',
  last_active_at: '2026-12-19T00:00:00Z',
  last_used_at: '2026-12-20T00:00:00Z',
  current_concurrency: 0,
  ...overrides
})

const makeQuota = (platform: PlatformQuotaItem['platform'], dailyLimit: number): PlatformQuotaItem => ({
  platform,
  daily_limit_usd: dailyLimit,
  weekly_limit_usd: null,
  monthly_limit_usd: null,
  daily_usage_usd: 1.5,
  weekly_usage_usd: 1.5,
  monthly_usage_usd: 1.5
})

const DataTableStub = {
  props: ['columns', 'data'],
  template: `
    <div>
      <div v-for="row in data" :key="row.id">
        <div :data-test="'quota-' + row.id">
          <slot name="cell-balance_platform_quota" :row="row" />
        </div>
        <div :data-test="'attr-1-' + row.id">
          <slot name="cell-attr_1" :row="row" />
        </div>
      </div>
    </div>
  `
}

const mountUsersView = () =>
  mount(UsersView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        TablePageLayout: {
          template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
        },
        DataTable: DataTableStub,
        Pagination: true,
        ConfirmDialog: true,
        EmptyState: true,
        GroupBadge: true,
        Select: true,
        UserAttributesConfigModal: true,
        UserConcurrencyCell: true,
        UserCreateModal: true,
        InviteTrialModal: true,
        UserEditModal: true,
        UserEmailVerifyModal: true,
        BulkEditUserModal: true,
        UserPlatformQuotaModal: true,
        UserApiKeysModal: true,
        UserAllowedGroupsModal: true,
        UserBalanceModal: true,
        UserBalanceHistoryModal: true,
        GroupReplaceModal: true,
        UserPlatformQuotaCell: {
          props: ['quotas'],
          template: '<span data-test="quota-cell">{{ (quotas || []).map(q => q.platform + ":" + q.daily_limit_usd).join(",") }}</span>'
        },
        PlatformUsageBreakdown: true,
        PlatformCostCell: true,
        Icon: true,
        Teleport: true
      }
    }
  })

describe('admin UsersView performance optimizations', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-20T10:00:00Z'))
    localStorage.clear()
    resetUsersViewMetadataCache()

    listUsers.mockReset()
    getTierCounts.mockReset()
    getAllGroups.mockReset()
    getBatchUsersUsage.mockReset()
    getPlatformQuotas.mockReset()
    getBatchPlatformQuotas.mockReset()
    listEnabledDefinitions.mockReset()
    getBatchUserAttributes.mockReset()
    showError.mockReset()
    showSuccess.mockReset()

    listUsers.mockResolvedValue({
      items: [makeUser({ id: 10 }), makeUser({ id: 20, email: 'u20@example.com' })],
      total: 2,
      page: 1,
      page_size: 20,
      pages: 1
    })
    getTierCounts.mockResolvedValue({ all: 2, active_paid: 2, trial_watch: 0, dormant: 0 })
    getAllGroups.mockResolvedValue([])
    getBatchUsersUsage.mockResolvedValue({ stats: {} })
    getPlatformQuotas.mockResolvedValue({ platform_quotas: [] })
    getBatchPlatformQuotas.mockResolvedValue({ quotas: {} })
    listEnabledDefinitions.mockResolvedValue([])
    getBatchUserAttributes.mockResolvedValue({ attributes: {} })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('starts users.list immediately without waiting for listEnabledDefinitions and loads attributes if definitions resolve late', async () => {
    let resolveDefs!: (defs: UserAttributeDefinition[]) => void
    listEnabledDefinitions.mockImplementation(
      () => new Promise<UserAttributeDefinition[]>((resolve) => { resolveDefs = resolve })
    )
    getBatchUserAttributes.mockResolvedValue({
      attributes: {
        10: { 1: 'Acme Corp' },
        20: { 1: 'Beta Labs' }
      }
    })

    const wrapper = mountUsersView()

    // Immediately after mount, users.list MUST already be in flight even though
    // listEnabledDefinitions has not resolved yet (no serial waterfall).
    expect(listEnabledDefinitions).toHaveBeenCalledTimes(1)
    expect(listUsers).toHaveBeenCalledTimes(1)

    // Let users.list resolve and secondary timer fire BEFORE definitions arrive.
    await flushPromises()
    await vi.advanceTimersByTimeAsync(60)
    await flushPromises()
    expect(getBatchUserAttributes).not.toHaveBeenCalled()

    // Now attribute definitions resolve late -> must fetch batch attributes ONCE.
    resolveDefs([
      {
        id: 1,
        key: 'company',
        name: 'Company',
        description: '',
        type: 'text',
        required: false,
        validation: {},
        placeholder: '',
        display_order: 0,
        enabled: true,
        created_at: '2026-12-01T00:00:00Z',
        updated_at: '2026-12-01T00:00:00Z'
      }
    ])
    await flushPromises()

    expect(getBatchUserAttributes).toHaveBeenCalledTimes(1)
    expect(getBatchUserAttributes).toHaveBeenCalledWith([10, 20])
    expect(wrapper.get('[data-test="attr-1-10"]').text()).toContain('Acme Corp')
    expect(wrapper.get('[data-test="attr-1-20"]').text()).toContain('Beta Labs')
    wrapper.unmount()
  })

  it('fetches platform quotas in ONE batch request instead of per-user requests', async () => {
    localStorage.setItem('user-column-settings-version', '4')
    localStorage.setItem('user-hidden-columns', JSON.stringify([]))
    getBatchPlatformQuotas.mockResolvedValue({
      quotas: {
        '10': [makeQuota('anthropic', 50)],
        '20': [makeQuota('openai', 100)]
      }
    })

    const wrapper = mountUsersView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(60)
    await flushPromises()

    expect(getBatchPlatformQuotas).toHaveBeenCalledTimes(1)
    expect(getBatchPlatformQuotas).toHaveBeenCalledWith([10, 20], expect.objectContaining({ signal: expect.any(AbortSignal) }))
    expect(getPlatformQuotas).not.toHaveBeenCalled()
    expect(wrapper.get('[data-test="quota-10"]').text()).toContain('anthropic:50')
    expect(wrapper.get('[data-test="quota-20"]').text()).toContain('openai:100')
    wrapper.unmount()
  })

  it('falls back to chunked per-user getPlatformQuotas when batch endpoint returns 404', async () => {
    localStorage.setItem('user-column-settings-version', '4')
    localStorage.setItem('user-hidden-columns', JSON.stringify([]))
    getBatchPlatformQuotas.mockRejectedValue({ response: { status: 404 } })
    getPlatformQuotas.mockImplementation(async (id: number) => ({
      platform_quotas: id === 10 ? [makeQuota('anthropic', 25)] : [makeQuota('gemini', 40)]
    }))

    const wrapper = mountUsersView()
    await flushPromises()
    await vi.advanceTimersByTimeAsync(60)
    await flushPromises()

    expect(getBatchPlatformQuotas).toHaveBeenCalledTimes(1)
    expect(getPlatformQuotas).toHaveBeenCalledTimes(2)
    expect(getPlatformQuotas).toHaveBeenCalledWith(10)
    expect(getPlatformQuotas).toHaveBeenCalledWith(20)
    expect(wrapper.get('[data-test="quota-10"]').text()).toContain('anthropic:25')
    expect(wrapper.get('[data-test="quota-20"]').text()).toContain('gemini:40')
    wrapper.unmount()
  })

  it('caches attributeDefinitions and allGroups for 60s across mounts and bypasses cache on manual refresh', async () => {
    localStorage.setItem('user-column-settings-version', '4')
    localStorage.setItem('user-hidden-columns', JSON.stringify([]))
    const sampleGroups = [
      { id: 1, name: 'Public-1', platform: 'openai', status: 'active', subscription_type: 'standard', is_exclusive: false }
    ] as unknown as AdminGroup[]
    getAllGroups.mockResolvedValue(sampleGroups)
    listEnabledDefinitions.mockResolvedValue([])

    // Mount #1: cold cache -> fetches both
    const w1 = mountUsersView()
    await flushPromises()
    expect(listEnabledDefinitions).toHaveBeenCalledTimes(1)
    expect(getAllGroups).toHaveBeenCalledTimes(1)
    w1.unmount()

    // Mount #2 after 30s (within 60s TTL): cache HIT -> zero metadata fetches
    vi.advanceTimersByTime(30_000)
    const w2 = mountUsersView()
    await flushPromises()
    expect(listEnabledDefinitions).toHaveBeenCalledTimes(1)
    expect(getAllGroups).toHaveBeenCalledTimes(1)

    // Manual refresh bypasses cache -> fetches fresh metadata
    await w2.get('[data-testid="users-refresh-btn"]').trigger('click')
    await flushPromises()
    expect(listEnabledDefinitions).toHaveBeenCalledTimes(2)
    expect(getAllGroups).toHaveBeenCalledTimes(2)
    w2.unmount()

    // Mount #3 after 61s (TTL expired): cache MISS -> fetches again
    vi.advanceTimersByTime(61_000)
    const w3 = mountUsersView()
    await flushPromises()
    expect(listEnabledDefinitions).toHaveBeenCalledTimes(3)
    expect(getAllGroups).toHaveBeenCalledTimes(3)
    w3.unmount()
  })
})
