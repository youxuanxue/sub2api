import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { defineComponent } from 'vue'

import AccountsView from '../AccountsView.vue'
import { EXPIRES_COL_VISIBLE_MIGRATION_KEY } from '@/utils/accountEffectiveExpiry.tk'

const { listAccounts } = vi.hoisted(() => ({
  listAccounts: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      list: listAccounts,
      listWithEtag: vi.fn(),
      getBatchTodayStats: vi.fn().mockResolvedValue({ stats: {} }),
      getBatchPassiveUsage: vi.fn().mockResolvedValue({ usage: {} }),
      getUpstreamBillingProbeSettings: vi.fn().mockResolvedValue({ enabled: true, interval_minutes: 30 }),
      delete: vi.fn(),
      batchClearError: vi.fn(),
      batchRefresh: vi.fn(),
      toggleSchedulable: vi.fn()
    },
    proxies: { getAll: vi.fn().mockResolvedValue([]), getAllWithCount: vi.fn().mockResolvedValue([]) },
    groups: { getAll: vi.fn().mockResolvedValue([]), getAllIncludingInactive: vi.fn().mockResolvedValue([]) }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError: vi.fn(), showWarning: vi.fn(), showSuccess: vi.fn(), showInfo: vi.fn() })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ token: 'test-token', isSimpleMode: false })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) =>
        params && 'days' in params ? `${key}:${String(params.days)}` : key
    })
  }
})

const DataTableStub = defineComponent({
  props: {
    columns: { type: Array, default: () => [] },
    data: { type: Array, default: () => [] },
    loading: Boolean
  },
  emits: ['sort'],
  template: `
    <div data-test="data-table">
      <span v-for="column in columns" :key="column.key" :data-column="column.key">
        {{ column.sortable ? 'sortable' : 'fixed' }}
      </span>
      <button data-test="sort-expires-asc" @click="$emit('sort', 'expires_at', 'asc')" />
      <button data-test="sort-expires-desc" @click="$emit('sort', 'expires_at', 'desc')" />
      <template v-if="!loading">
        <div v-for="row in data" :key="row.id" :data-expires-row="row.name">
          <slot name="cell-expires_at" :row="row" :value="row.expires_at" />
        </div>
      </template>
    </div>
  `
})

function mountView() {
  return mount(AccountsView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        TablePageLayout: {
          template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
        },
        DataTable: DataTableStub,
        AccountTableActions: { template: '<div><slot name="after" /></div>' },
        AccountTableFilters: true,
        AccountBulkActionsBar: true,
        Pagination: true,
        ConfirmDialog: true,
        AccountActionMenu: true,
        ImportDataModal: true,
        ReAuthAccountModal: true,
        AccountTestModal: true,
        AccountStatsModal: true,
        ScheduledTestsPanel: true,
        SyncFromCrsModal: true,
        TempUnschedStatusModal: true,
        ErrorPassthroughRulesModal: true,
        TLSFingerprintProfilesModal: true,
        CreateAccountModal: true,
        EditAccountModal: true,
        BulkEditAccountModal: true,
        PlatformTypeBadge: true,
        AccountCapacityCell: true,
        AccountStatusIndicator: true,
        AccountTodayStatsCell: true,
        AccountGroupsCell: true,
        AccountUsageCell: true,
        UpstreamBillingRateCell: true,
        AccountPriorityCell: true,
        HelpTooltip: true,
        Icon: true,
        Teleport: true
      }
    }
  })
}

describe('admin AccountsView expires_at visibility, sorting, and effective subscription display', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-16T06:00:00Z'))
    localStorage.clear()
    listAccounts.mockReset().mockResolvedValue({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
      pages: 0
    })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('shows expires_at by default on fresh profiles and forwards sort_by=expires_at', async () => {
    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.get('[data-column="expires_at"]').text()).toBe('sortable')
    expect(localStorage.getItem(EXPIRES_COL_VISIBLE_MIGRATION_KEY)).toBe('1')

    await wrapper.get('[data-test="sort-expires-asc"]').trigger('click')
    await flushPromises()

    expect(listAccounts).toHaveBeenLastCalledWith(
      1,
      100,
      expect.objectContaining({ sort_by: 'expires_at', sort_order: 'asc' }),
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    )
  })

  it('unhides expires_at once for cached column preferences without losing other custom hidden columns', async () => {
    localStorage.setItem('account-hidden-columns', JSON.stringify(['id', 'proxy', 'expires_at', 'notes']))
    localStorage.setItem('account-column-settings-version', '3')

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.get('[data-column="expires_at"]').text()).toBe('sortable')
    expect(wrapper.find('[data-column="proxy"]').exists()).toBe(false)
    expect(JSON.parse(localStorage.getItem('account-hidden-columns') || '[]')).toEqual(['id', 'proxy', 'notes'])
    expect(localStorage.getItem(EXPIRES_COL_VISIBLE_MIGRATION_KEY)).toBe('1')
  })

  it('respects an operator manually hiding expires_at after the one-time migration has run', async () => {
    localStorage.setItem('account-hidden-columns', JSON.stringify(['expires_at', 'notes']))
    localStorage.setItem('account-column-settings-version', '3')
    localStorage.setItem(EXPIRES_COL_VISIBLE_MIGRATION_KEY, '1')

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.find('[data-column="expires_at"]').exists()).toBe(false)
  })

  it('renders effective subscription expiry, <=3d amber badge, expired badge, and direct auto-pause badge', async () => {
    const directUnix = Math.floor(Date.parse('2027-02-01T10:00:00Z') / 1000)
    listAccounts.mockResolvedValue({
      items: [
        {
          id: 1,
          name: 'oauth-soon',
          platform: 'openai',
          type: 'oauth',
          status: 'active',
          schedulable: true,
          concurrency: 5,
          priority: 1,
          expires_at: null,
          auto_pause_on_expired: true,
          credentials: { subscription_expires_at: '2026-12-17T05:34:23+00:00' },
          extra: {},
          created_at: '2026-12-01T00:00:00Z',
          updated_at: '2026-12-01T00:00:00Z'
        },
        {
          id: 2,
          name: 'shadow-expired',
          platform: 'openai',
          type: 'oauth',
          status: 'active',
          schedulable: true,
          concurrency: 5,
          priority: 1,
          expires_at: null,
          auto_pause_on_expired: true,
          credentials: {},
          parent_subscription_expires_at: '2026-12-15T00:00:00Z',
          extra: {},
          created_at: '2026-12-01T00:00:00Z',
          updated_at: '2026-12-01T00:00:00Z'
        },
        {
          id: 3,
          name: 'direct-expiry',
          platform: 'anthropic',
          type: 'apikey',
          status: 'active',
          schedulable: true,
          concurrency: 5,
          priority: 1,
          expires_at: directUnix,
          auto_pause_on_expired: true,
          credentials: {},
          extra: {},
          created_at: '2026-12-01T00:00:00Z',
          updated_at: '2026-12-01T00:00:00Z'
        },
        {
          id: 4,
          name: 'no-expiry',
          platform: 'openai',
          type: 'apikey',
          status: 'active',
          schedulable: true,
          concurrency: 5,
          priority: 1,
          expires_at: null,
          auto_pause_on_expired: true,
          credentials: {},
          extra: {},
          created_at: '2026-12-01T00:00:00Z',
          updated_at: '2026-12-01T00:00:00Z'
        }
      ],
      total: 4,
      page: 1,
      page_size: 20,
      pages: 1
    })

    const wrapper = mountView()
    await flushPromises()

    const oauthSoonCell = wrapper.get('[data-expires-row="oauth-soon"]')
    expect(oauthSoonCell.text()).toContain('2026-')
    expect(oauthSoonCell.text()).toContain('admin.accounts.expiringInDays:1')
    expect(oauthSoonCell.text()).not.toContain('admin.accounts.autoPauseOnExpired')

    const shadowExpiredCell = wrapper.get('[data-expires-row="shadow-expired"]')
    expect(shadowExpiredCell.text()).toContain('2026-')
    expect(shadowExpiredCell.text()).toContain('admin.accounts.expired')
    expect(shadowExpiredCell.text()).not.toContain('admin.accounts.autoPauseOnExpired')

    const directCell = wrapper.get('[data-expires-row="direct-expiry"]')
    expect(directCell.text()).toContain('2027-')
    expect(directCell.text()).toContain('admin.accounts.autoPauseOnExpired')

    const emptyCell = wrapper.get('[data-expires-row="no-expiry"]')
    expect(emptyCell.text().trim()).toBe('-')
  })
})
