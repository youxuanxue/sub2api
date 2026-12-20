import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import type { AdminUser } from '@/types'
import UsersView from '../UsersView.vue'
import { resetUsersViewMetadataCache } from '../usersViewMetadataCache'

const {
  listUsers,
  toggleStatus,
  deleteUser,
  getTierCounts,
  bulkUpdateStatus,
  showError,
  showSuccess,
  getAllGroups,
  getBatchUsersUsage,
  getPlatformQuotas,
  listEnabledDefinitions,
  getBatchUserAttributes
} = vi.hoisted(() => ({
  listUsers: vi.fn(),
  toggleStatus: vi.fn(),
  deleteUser: vi.fn(),
  getTierCounts: vi.fn(),
  bulkUpdateStatus: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
  getAllGroups: vi.fn(),
  getBatchUsersUsage: vi.fn(),
  getPlatformQuotas: vi.fn(),
  listEnabledDefinitions: vi.fn(),
  getBatchUserAttributes: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    users: {
      list: listUsers,
      toggleStatus,
      delete: deleteUser,
      getTierCounts,
      bulkUpdateStatus,
      getPlatformQuotas
    },
    groups: {
      getAll: getAllGroups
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
      t: (key: string, params?: { count?: number }) =>
        params?.count === undefined ? key : `${key}:${params.count}`
    })
  }
})

const createAdminUser = (overrides: Partial<AdminUser> = {}): AdminUser => ({
  id: 42,
  username: 'scoped-user',
  email: 'scoped@example.com',
  role: 'user',
  balance: 0,
  concurrency: 1,
  status: 'active',
  allowed_groups: [],
  balance_notify_enabled: false,
  balance_notify_threshold: null,
  balance_notify_extra_emails: [],
  created_at: '2026-04-17T00:00:00Z',
  updated_at: '2026-04-17T00:00:00Z',
  notes: '',
  last_active_at: '2026-04-16T02:00:00Z',
  last_used_at: '2026-04-17T02:00:00Z',
  current_concurrency: 0,
  ...overrides
})

const DataTableStub = {
  props: ['columns', 'data', 'selectedKeys'],
  emits: ['sort', 'update:selectedKeys'],
  template: `
    <div>
      <div data-test="columns">{{ columns.map(col => col.key).join(',') }}</div>
      <div data-test="row-order">{{ data.map(row => row.email).join(',') }}</div>
      <div data-test="row-state">{{ data.map(row => [row.id, row.status, row.current_concurrency].join(':')).join(',') }}</div>
      <div data-test="selected-keys">{{ (selectedKeys || []).join(',') }}</div>
      <button data-test="sort-last-used" @click="$emit('sort', 'last_used_at', 'desc')">sort</button>
      <button
        v-for="row in data"
        :key="'select-' + row.id"
        :data-test="'select-' + row.id"
        @click="$emit('update:selectedKeys', Array.from(new Set([...(selectedKeys || []), row.id])))"
      >
        select
      </button>
      <template v-for="col in columns" :key="col.key">
        <slot :name="'header-' + col.key" :column="col" />
      </template>
      <div v-for="row in data" :key="row.id">
        <div :data-test="'email-cell-' + row.id"><slot name="cell-email" :value="row.email" :row="row" /></div>
        <slot name="cell-last_used_at" :value="row.last_used_at" :row="row" />
        <div :data-test="'usage-google-' + row.id">
          <slot name="cell-usage_google" :row="row" />
        </div>
        <div :data-test="'actions-' + row.id"><slot name="cell-actions" :row="row" /></div>
      </div>
    </div>
  `
}

const PaginationStub = {
  emits: ['update:page'],
  template: '<button data-test="next-page" @click="$emit(\'update:page\', 2)">next</button>'
}

const BulkEditUserModalStub = {
  props: ['show', 'selectedIds'],
  emits: ['close', 'success'],
  template: `
    <div v-if="show" data-test="bulk-modal">
      <span data-test="bulk-modal-ids">{{ selectedIds.join(',') }}</span>
      <button data-test="bulk-success" @click="$emit('success', selectedIds.length)">success</button>
    </div>
  `
}

const mountBulkDeleteView = () => mount(UsersView, {
  global: {
    stubs: {
      AppLayout: { template: '<div><slot /></div>' },
      TablePageLayout: {
        template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
      },
      DataTable: DataTableStub,
      Pagination: PaginationStub,
      ConfirmDialog: {
        props: ['show', 'message'],
        emits: ['confirm', 'cancel'],
        template: `<div v-if="show" data-test="delete-dialog">
          <span>{{ message }}</span>
          <button data-test="confirm-delete" @click="$emit('confirm')">confirm</button>
          <button data-test="cancel-delete" @click="$emit('cancel')">cancel</button>
        </div>`
      },
      EmptyState: true,
      GroupBadge: true,
      Select: true,
      UserAttributesConfigModal: true,
      UserConcurrencyCell: true,
      UserCreateModal: true,
      UserEditModal: true,
      BulkEditUserModal: true,
      UserPlatformQuotaModal: true,
      UserApiKeysModal: true,
      UserAllowedGroupsModal: true,
      UserBalanceModal: true,
      UserBalanceHistoryModal: true,
      GroupReplaceModal: true,
      Icon: true,
      Teleport: true
    }
  }
})

const getToggleStatusButton = (wrapper: ReturnType<typeof mountBulkDeleteView>, id: number) => {
  const button = wrapper
    .get(`[data-test="actions-${id}"]`)
    .findAll('button')
    .find((candidate) => /admin\.users\.(disable|enable)$/.test(candidate.text()))
  if (!button) throw new Error(`toggle status button not found for user ${id}`)
  return button
}

describe('admin UsersView', () => {
  beforeEach(() => {
    vi.useRealTimers()
    localStorage.clear()
    resetUsersViewMetadataCache()

    listUsers.mockReset()
    toggleStatus.mockReset()
    deleteUser.mockReset()
    getTierCounts.mockReset()
    bulkUpdateStatus.mockReset()
    showError.mockReset()
    showSuccess.mockReset()
    getAllGroups.mockReset()
    getBatchUsersUsage.mockReset()
    getPlatformQuotas.mockReset()
    listEnabledDefinitions.mockReset()
    getBatchUserAttributes.mockReset()

    listUsers.mockResolvedValue({
      items: [createAdminUser()],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1
    })
    getTierCounts.mockResolvedValue({
      all: 1,
      active_paid: 1,
      trial_watch: 0,
      dormant: 0
    })
    bulkUpdateStatus.mockResolvedValue({
      status: 'disabled',
      requested: 1,
      affected: 1,
      skipped_admin: 0,
      updated_ids: [42]
    })
    getAllGroups.mockResolvedValue([])
    getBatchUsersUsage.mockResolvedValue({ stats: {} })
    getPlatformQuotas.mockResolvedValue([])
    listEnabledDefinitions.mockResolvedValue([])
    getBatchUserAttributes.mockResolvedValue({ values: {} })
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('uses one Google usage column instead of source-channel columns', async () => {
    vi.useFakeTimers()
    localStorage.setItem('user-column-settings-version', '4')
    localStorage.setItem('user-hidden-columns', JSON.stringify([]))
    getBatchUsersUsage.mockResolvedValue({
      stats: {
        42: {
          user_id: 42,
          today_actual_cost: 4,
          total_actual_cost: 6,
          by_platform: [
            { platform: 'gemini', today_actual_cost: 1, total_actual_cost: 2 },
            { platform: 'antigravity', today_actual_cost: 3, total_actual_cost: 4 }
          ]
        }
      }
    })

    const wrapper = mount(UsersView, {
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
          UserEditModal: true,
          BulkEditUserModal: BulkEditUserModalStub,
          UserPlatformQuotaModal: true,
          UserApiKeysModal: true,
          UserAllowedGroupsModal: true,
          UserBalanceModal: true,
          UserBalanceHistoryModal: true,
          GroupReplaceModal: true,
          Icon: true,
          Teleport: true
        }
      }
    })

    await flushPromises()
    await vi.advanceTimersByTimeAsync(50)
    await flushPromises()

    const columns = wrapper.get('[data-test="columns"]').text().split(',')
    expect(columns).toContain('usage_google')
    expect(columns).not.toContain('usage_gemini')
    expect(columns).not.toContain('usage_antigravity')
    expect(wrapper.get('[data-test="usage-google-42"]').text()).toContain('$4.0000')
    expect(wrapper.get('[data-test="usage-google-42"]').text()).toContain('$6.0000')
  })

  it('cancels bulk deletion without deleting or clearing selected users', async () => {
    const wrapper = mountBulkDeleteView()
    await flushPromises()

    expect(wrapper.find('[data-test="bulk-delete-users"]').exists()).toBe(false)
    await wrapper.get('[data-test="select-42"]').trigger('click')
    await wrapper.get('[data-test="bulk-delete-users"]').trigger('click')
    expect(wrapper.get('[data-test="delete-dialog"]').text()).toContain('admin.users.bulkDelete.confirm:1')
    expect(deleteUser).not.toHaveBeenCalled()

    await wrapper.get('[data-test="cancel-delete"]').trigger('click')
    expect(wrapper.find('[data-test="delete-dialog"]').exists()).toBe(false)
    expect(deleteUser).not.toHaveBeenCalled()
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('42')
    wrapper.unmount()
  })

  it.each([
    { failedIds: [], remaining: '', deleted: 2 },
    { failedIds: [43], remaining: '43', deleted: 1 },
    { failedIds: [42, 43], remaining: '42,43', deleted: 0 }
  ])('deletes across pages and retains failures: $remaining', async ({ failedIds, remaining, deleted }) => {
    listUsers.mockImplementation(async (page: number) => ({
      items: [createAdminUser({ id: page === 2 ? 43 : 42 })],
      total: 2, page, page_size: 20, pages: 2
    }))
    deleteUser.mockImplementation(async (id: number) => {
      if (failedIds.includes(id)) throw new Error('Cannot delete user')
    })
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    await wrapper.get('[data-test="select-42"]').trigger('click')
    await wrapper.get('[data-test="next-page"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-test="select-43"]').trigger('click')
    await wrapper.get('[data-test="bulk-delete-users"]').trigger('click')
    expect(deleteUser).not.toHaveBeenCalled()

    await wrapper.get('[data-test="confirm-delete"]').trigger('click')
    await flushPromises()

    expect(deleteUser.mock.calls).toEqual([[42], [43]])
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe(remaining)
    expect(wrapper.find('[data-test="delete-dialog"]').exists()).toBe(false)
    if (deleted) {
      expect(showSuccess).toHaveBeenCalledWith(`admin.users.bulkDelete.success:${deleted}`)
      expect(listUsers.mock.lastCall?.[0]).toBe(1)
    } else {
      expect(showSuccess).not.toHaveBeenCalled()
    }
    if (failedIds.length) expect(showError).toHaveBeenCalledWith(`admin.users.bulkDelete.failed:${failedIds.length}`)
    else expect(showError).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('deletes the confirmed selection while preserving users selected during deletion', async () => {
    listUsers.mockResolvedValue({
      items: [createAdminUser({ id: 42 }), createAdminUser({ id: 43 })],
      total: 2, page: 1, page_size: 20, pages: 1
    })
    let finishDelete!: () => void
    deleteUser.mockImplementation(() => new Promise<void>(resolve => { finishDelete = resolve }))
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    await wrapper.get('[data-test="select-42"]').trigger('click')
    await wrapper.get('[data-test="bulk-delete-users"]').trigger('click')
    await wrapper.get('[data-test="confirm-delete"]').trigger('click')
    expect(wrapper.get('[data-test="bulk-delete-users"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[data-test="select-43"]').trigger('click')
    finishDelete()
    await flushPromises()

    expect(deleteUser.mock.calls).toEqual([[42]])
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('43')
    wrapper.unmount()
  })

  it('updates only the toggled row in place without reloading the list', async () => {
    listUsers.mockResolvedValue({
      items: [createAdminUser({ id: 42, current_concurrency: 3 }), createAdminUser({ id: 43 })],
      total: 2, page: 1, page_size: 20, pages: 1
    })
    toggleStatus.mockResolvedValue(
      createAdminUser({ id: 42, status: 'disabled', current_concurrency: undefined })
    )
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('42:active:3,43:active:0')

    await getToggleStatusButton(wrapper, 42).trigger('click')
    await flushPromises()

    expect(toggleStatus.mock.calls).toEqual([[42, 'disabled']])
    expect(listUsers).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('42:disabled:3,43:active:0')
    expect(getToggleStatusButton(wrapper, 42).text()).toBe('admin.users.enable')
    expect(showSuccess).toHaveBeenCalledWith('admin.users.userDisabled')
    wrapper.unmount()
  })

  it('keeps the row untouched when toggling status fails', async () => {
    toggleStatus.mockRejectedValue(new Error('boom'))
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    const wrapper = mountBulkDeleteView()
    await flushPromises()

    await getToggleStatusButton(wrapper, 42).trigger('click')
    await flushPromises()

    expect(listUsers).toHaveBeenCalledTimes(1)
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('42:active:0')
    expect(showError).toHaveBeenCalledWith('admin.users.failedToToggle')
    expect(showSuccess).not.toHaveBeenCalled()
    errorSpy.mockRestore()
    wrapper.unmount()
  })

  it('reloads the list when a list request is in flight as the toggle resolves', async () => {
    let finishToggle!: (user: AdminUser) => void
    toggleStatus.mockImplementation(() => new Promise<AdminUser>(resolve => { finishToggle = resolve }))
    const wrapper = mountBulkDeleteView()
    await flushPromises()

    await getToggleStatusButton(wrapper, 42).trigger('click')
    listUsers.mockImplementationOnce(() => new Promise(() => {}))
    await wrapper.get('[data-test="sort-last-used"]').trigger('click')
    await flushPromises()
    expect(listUsers).toHaveBeenCalledTimes(2)

    listUsers.mockResolvedValue({
      items: [createAdminUser({ status: 'disabled' })],
      total: 1, page: 1, page_size: 20, pages: 1
    })
    finishToggle(createAdminUser({ status: 'disabled' }))
    await flushPromises()

    expect(listUsers).toHaveBeenCalledTimes(3)
    expect(wrapper.get('[data-test="row-state"]').text()).toBe('42:disabled:0')
    wrapper.unmount()
  })

  it('shows active, used, and created activity columns in order and requests last_used_at sort', async () => {
    const wrapper = mount(UsersView, {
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
          UserEditModal: true,
          BulkEditUserModal: BulkEditUserModalStub,
          UserPlatformQuotaModal: true,
          UserApiKeysModal: true,
          UserAllowedGroupsModal: true,
          UserBalanceModal: true,
          UserBalanceHistoryModal: true,
          GroupReplaceModal: true,
          Icon: true,
          Teleport: true
        }
      }
    })

    await flushPromises()

    const columns = wrapper.get('[data-test="columns"]').text()
    const visibleColumns = columns.split(',')
    expect(visibleColumns.slice(-4, -1)).toEqual(['last_active_at', 'last_used_at', 'created_at'])
    expect(visibleColumns).not.toContain('last_login_at')

    await wrapper.get('[data-test="sort-last-used"]').trigger('click')
    await flushPromises()

    expect(listUsers).toHaveBeenLastCalledWith(
      1,
      20,
      expect.objectContaining({
        sort_by: 'last_used_at',
        sort_order: 'desc'
      }),
      expect.any(Object)
    )
  })

  it('requests global usage sorting and clears it when switching to last_used_at', async () => {
    vi.useFakeTimers()
    localStorage.setItem('user-column-settings-version', '3')
    localStorage.setItem(
      'user-hidden-columns',
      JSON.stringify([
        'notes',
        'groups',
        'subscriptions',
        'concurrency',
        'usage_anthropic',
        'usage_openai',
        'usage_gemini',
        'usage_antigravity',
        'balance_platform_quota'
      ])
    )

    listUsers.mockResolvedValue({
      items: [
        createAdminUser({ id: 1, email: 'last-used-first@example.com' }),
        createAdminUser({ id: 2, email: 'usage-first@example.com' })
      ],
      total: 2,
      page: 1,
      page_size: 20,
      pages: 1
    })
    getBatchUsersUsage.mockResolvedValue({
      stats: {
        1: { user_id: 1, today_actual_cost: 1, total_actual_cost: 1, by_platform: [] },
        2: { user_id: 2, today_actual_cost: 9, total_actual_cost: 9, by_platform: [] }
      }
    })

    const wrapper = mount(UsersView, {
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
          UserEditModal: true,
          BulkEditUserModal: BulkEditUserModalStub,
          UserPlatformQuotaModal: true,
          UserApiKeysModal: true,
          UserAllowedGroupsModal: true,
          UserBalanceModal: true,
          UserBalanceHistoryModal: true,
          GroupReplaceModal: true,
          Icon: true,
          Teleport: true
        }
      }
    })

    await flushPromises()
    await vi.advanceTimersByTimeAsync(50)
    await flushPromises()

    expect(wrapper.get('[data-test="row-order"]').text()).toBe('last-used-first@example.com,usage-first@example.com')

    await wrapper.get('[data-test="usage-sort-trigger-usage"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-test="usage-sort-usage-today"]').trigger('click')
    await flushPromises()

    expect(listUsers).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ sort_by: 'usage_today', sort_order: 'desc' }), expect.any(Object))
    // Keep server order even when the asynchronously loaded page costs disagree.
    await vi.advanceTimersByTimeAsync(50)
    await flushPromises()
    expect(wrapper.get('[data-test="row-order"]').text()).toBe('last-used-first@example.com,usage-first@example.com')
    expect(localStorage.getItem('admin-users-usage-sort')).toContain('"key":"usage"')

    await wrapper.get('[data-test="sort-last-used"]').trigger('click')
    await flushPromises()

    expect(localStorage.getItem('admin-users-usage-sort')).toBeNull()
    expect(wrapper.get('[data-test="row-order"]').text()).toBe('last-used-first@example.com,usage-first@example.com')
    expect(listUsers).toHaveBeenLastCalledWith(
      1,
      20,
      expect.objectContaining({
        sort_by: 'last_used_at',
        sort_order: 'desc'
      }),
      expect.any(Object)
    )
  })

  it('retains restored platform usage sorting across pages and resets the page on sort changes', async () => {
    localStorage.setItem('user-column-settings-version', '3')
    localStorage.setItem('user-hidden-columns', JSON.stringify(['balance_platform_quota', 'usage_anthropic', 'usage_openai', 'usage_gemini', 'usage_antigravity']))
    localStorage.setItem('admin-users-usage-sort', JSON.stringify({ key: 'usage_openai', metric: 'total', order: 'asc' }))
    listUsers.mockResolvedValue({ items: [createAdminUser()], total: 45, page: 1, page_size: 20, pages: 3 })
    const wrapper = mountBulkDeleteView()
    await flushPromises()
    expect(listUsers).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ sort_by: 'usage_openai_total', sort_order: 'asc' }), expect.any(Object))
    await wrapper.get('[data-test="next-page"]').trigger('click')
    await flushPromises()
    expect(listUsers).toHaveBeenLastCalledWith(2, 20, expect.objectContaining({ sort_by: 'usage_openai_total', sort_order: 'asc' }), expect.any(Object))
    await wrapper.get('[data-test="usage-sort-trigger-usage"]').trigger('click')
    await wrapper.get('[data-test="usage-sort-usage-today"]').trigger('click')
    await flushPromises()
    expect(listUsers).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ sort_by: 'usage_today', sort_order: 'desc' }), expect.any(Object))
    await wrapper.get('[data-test="usage-sort-trigger-usage"]').trigger('click')
    await wrapper.get('[data-test="usage-sort-usage-today"]').trigger('click')
    await flushPromises()
    expect(listUsers).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ sort_by: 'usage_today', sort_order: 'asc' }), expect.any(Object))
    await wrapper.get('[data-test="usage-sort-trigger-usage"]').trigger('click')
    await wrapper.get('[data-test="usage-sort-usage-today"]').trigger('click')
    await flushPromises()
    expect(listUsers).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ sort_by: 'created_at', sort_order: 'desc' }), expect.any(Object))
    expect(localStorage.getItem('admin-users-usage-sort')).toBeNull()
    wrapper.unmount()
  })

  it('keeps selected user IDs across pages and clears them after a successful bulk update', async () => {
    let refreshed = false
    listUsers.mockImplementation(async (page: number) => {
      const user = page === 2
        ? createAdminUser({
            id: 43,
            email: refreshed ? 'refreshed-page-two@example.com' : 'page-two@example.com'
          })
        : createAdminUser({ id: 42, email: 'page-one@example.com' })
      return {
        items: [user],
        total: 2,
        page,
        page_size: 20,
        pages: 2
      }
    })

    const wrapper = mount(UsersView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          TablePageLayout: {
            template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
          },
          DataTable: DataTableStub,
          Pagination: PaginationStub,
          ConfirmDialog: true,
          EmptyState: true,
          GroupBadge: true,
          Select: true,
          UserAttributesConfigModal: true,
          UserConcurrencyCell: true,
          UserCreateModal: true,
          UserEditModal: true,
          BulkEditUserModal: BulkEditUserModalStub,
          UserPlatformQuotaModal: true,
          UserApiKeysModal: true,
          UserAllowedGroupsModal: true,
          UserBalanceModal: true,
          UserBalanceHistoryModal: true,
          GroupReplaceModal: true,
          Icon: true,
          Teleport: true
        }
      }
    })

    await flushPromises()

    expect(wrapper.find('[data-test="bulk-edit-limits"]').exists()).toBe(false)
    await wrapper.get('[data-test="select-42"]').trigger('click')
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('42')
    expect(wrapper.find('[data-test="bulk-edit-limits"]').exists()).toBe(true)

    await wrapper.get('[data-test="next-page"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('42')

    await wrapper.get('[data-test="select-43"]').trigger('click')
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('42,43')

    await wrapper.get('[data-test="bulk-edit-limits"]').trigger('click')
    expect(wrapper.get('[data-test="bulk-modal-ids"]').text()).toBe('42,43')

    const callsBeforeSuccess = listUsers.mock.calls.length
    refreshed = true
    await wrapper.get('[data-test="bulk-success"]').trigger('click')
    await flushPromises()

    expect(listUsers.mock.calls.length).toBeGreaterThan(callsBeforeSuccess)
    expect(wrapper.get('[data-test="row-order"]').text()).toBe('refreshed-page-two@example.com')
    expect(wrapper.find('[data-test="bulk-edit-limits"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('')
  })

  it('mounts a single create-user form when opening the create modal', async () => {
    const wrapper = mount(UsersView, {
      attachTo: document.body,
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
          UserEditModal: true,
          BulkEditUserModal: BulkEditUserModalStub,
          UserPlatformQuotaModal: true,
          UserApiKeysModal: true,
          UserAllowedGroupsModal: true,
          UserBalanceModal: true,
          UserBalanceHistoryModal: true,
          GroupReplaceModal: true,
          InviteTrialModal: true,
          TotpStepUpDialog: true,
          Icon: true,
          Teleport: true
        }
      }
    })

    await flushPromises()
    await wrapper.get('[data-testid="user-create-btn"]').trigger('click')
    await flushPromises()

    expect(document.querySelectorAll('#create-user-form').length).toBe(1)

    wrapper.unmount()
    document.body.innerHTML = ''
  })

  it('renders email verification status badges and direct verify action button for non-admin users', async () => {
    listUsers.mockResolvedValueOnce({
      items: [
        createAdminUser({
          id: 101,
          email: 'pending@acme.com',
          email_verification_required: true,
          email_verified: false
        }),
        createAdminUser({
          id: 102,
          email: 'verified@acme.com',
          email_verification_required: true,
          email_verified: true,
          email_verified_at: '2026-12-16T06:00:00Z'
        }),
        createAdminUser({
          id: 1,
          email: 'boss@tokenkey.dev',
          role: 'admin',
          email_verification_required: false,
          email_verified: false
        })
      ],
      total: 3,
      page: 1,
      page_size: 20,
      pages: 1
    })

    const wrapper = mount(UsersView, {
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
          UserEditModal: true,
          UserEmailVerifyModal: {
            props: ['show', 'user'],
            template: '<div v-if="show" data-test="email-verify-modal">{{ user?.email }}</div>'
          },
          BulkEditUserModal: true,
          UserPlatformQuotaModal: true,
          UserApiKeysModal: true,
          UserAllowedGroupsModal: true,
          UserBalanceModal: true,
          UserBalanceHistoryModal: true,
          GroupReplaceModal: true,
          InviteTrialModal: true,
          Icon: true,
          Teleport: true
        }
      }
    })

    await flushPromises()

    // Pending user 101 shows amber pending badge + direct action button
    const row101Email = wrapper.get('[data-test="email-cell-101"]')
    expect(row101Email.find('[data-testid="user-email-pending-badge"]').exists()).toBe(true)
    const row101Actions = wrapper.get('[data-test="actions-101"]')
    const verifyBtn = row101Actions.find('[data-testid="user-verify-email-action"]')
    expect(verifyBtn.exists()).toBe(true)

    // Verified user 102 shows emerald verified badge and NO verify action button in actions column
    const row102Email = wrapper.get('[data-test="email-cell-102"]')
    expect(row102Email.find('[data-testid="user-email-verified-badge"]').exists()).toBe(true)
    expect(wrapper.get('[data-test="actions-102"]').find('[data-testid="user-verify-email-action"]').exists()).toBe(false)

    // Admin user 1 shows neither badge nor verify button
    expect(wrapper.get('[data-test="actions-1"]').find('[data-testid="user-verify-email-action"]').exists()).toBe(false)

    // Clicking the inline verify action button opens UserEmailVerifyModal for that user
    await verifyBtn.trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-test="email-verify-modal"]').text()).toBe('pending@acme.com')
  })

  it('defaults to active_paid tier tab with live badge counts and switches tiers cleanly', async () => {
    getTierCounts.mockResolvedValue({
      all: 150,
      active_paid: 28,
      trial_watch: 19,
      dormant: 103
    })

    const wrapper = mountBulkDeleteView()
    await flushPromises()

    const tabsBar = wrapper.get('[data-testid="user-tier-tabs"]')
    expect(tabsBar.exists()).toBe(true)
    expect(wrapper.get('[data-testid="user-tier-tab-active_paid"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[data-testid="user-tier-count-active_paid"]').text()).toBe('28')
    expect(wrapper.get('[data-testid="user-tier-count-trial_watch"]').text()).toBe('19')
    expect(wrapper.get('[data-testid="user-tier-count-dormant"]').text()).toBe('103')
    expect(wrapper.get('[data-testid="user-tier-count-all"]').text()).toBe('150')

    expect(listUsers).toHaveBeenLastCalledWith(
      1,
      20,
      expect.objectContaining({ tier: 'active_paid' }),
      expect.any(Object)
    )

    // Select a row on active_paid, then switch to dormant -> selection clears & tier='dormant' requested
    await wrapper.get('[data-test="select-42"]').trigger('click')
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('42')

    await wrapper.get('[data-testid="user-tier-tab-dormant"]').trigger('click')
    await flushPromises()

    expect(wrapper.get('[data-testid="user-tier-tab-dormant"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('')
    expect(listUsers).toHaveBeenLastCalledWith(
      1,
      20,
      expect.objectContaining({ tier: 'dormant' }),
      expect.any(Object)
    )
    wrapper.unmount()
  })

  it('renders cross-tier search hint when active tier has zero matches and 1-click switches to all', async () => {
    listUsers
      .mockResolvedValueOnce({
        items: [],
        total: 0,
        page: 1,
        page_size: 20,
        pages: 0
      })
      .mockResolvedValueOnce({
        items: [createAdminUser({ id: 99, email: 'dormant-match@scatter.io' })],
        total: 3,
        page: 1,
        page_size: 20,
        pages: 1
      })
    getTierCounts.mockResolvedValue({
      all: 3,
      active_paid: 0,
      trial_watch: 1,
      dormant: 2
    })

    const wrapper = mountBulkDeleteView()
    await flushPromises()

    const hint = wrapper.find('[data-testid="user-tier-switch-all-hint"]')
    expect(hint.exists()).toBe(true)
    expect(hint.text()).toContain('admin.users.tiers.crossTierMatchHint:3')

    await wrapper.get('[data-testid="user-tier-switch-all-btn"]').trigger('click')
    await flushPromises()

    expect(wrapper.get('[data-testid="user-tier-tab-all"]').attributes('aria-selected')).toBe('true')
    expect(listUsers).toHaveBeenLastCalledWith(
      1,
      20,
      expect.objectContaining({ tier: 'all' }),
      expect.any(Object)
    )
    expect(wrapper.find('[data-testid="user-tier-switch-all-hint"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('supports 1-click bulk disable and bulk enable on dormant/disabled selections', async () => {
    listUsers.mockResolvedValue({
      items: [
        createAdminUser({ id: 51, email: 'd1@scatter.io', status: 'active' }),
        createAdminUser({ id: 52, email: 'd2@scatter.io', status: 'active' })
      ],
      total: 2,
      page: 1,
      page_size: 20,
      pages: 1
    })
    getTierCounts.mockResolvedValue({
      all: 10,
      active_paid: 8,
      trial_watch: 0,
      dormant: 2
    })
    bulkUpdateStatus.mockResolvedValueOnce({
      status: 'disabled',
      requested: 2,
      affected: 2,
      skipped_admin: 0,
      updated_ids: [51, 52]
    })

    const wrapper = mountBulkDeleteView()
    await flushPromises()

    await wrapper.get('[data-testid="user-tier-tab-dormant"]').trigger('click')
    await flushPromises()

    await wrapper.get('[data-test="select-51"]').trigger('click')
    await wrapper.get('[data-test="select-52"]').trigger('click')

    const bulkDisableBtn = wrapper.find('[data-testid="bulk-disable-users"]')
    expect(bulkDisableBtn.exists()).toBe(true)
    await bulkDisableBtn.trigger('click')

    expect(wrapper.get('[data-test="delete-dialog"]').text()).toContain('admin.users.bulkStatus.disableConfirm:2')
    const tierCountCallsBefore = getTierCounts.mock.calls.length

    listUsers.mockResolvedValueOnce({
      items: [
        createAdminUser({ id: 51, email: 'd1@scatter.io', status: 'disabled' }),
        createAdminUser({ id: 52, email: 'd2@scatter.io', status: 'disabled' })
      ],
      total: 2,
      page: 1,
      page_size: 20,
      pages: 1
    })

    await wrapper.get('[data-test="confirm-delete"]').trigger('click')
    await flushPromises()

    expect(bulkUpdateStatus).toHaveBeenCalledWith([51, 52], 'disabled')
    expect(showSuccess).toHaveBeenCalledWith('admin.users.bulkStatus.disableSuccess:2')
    expect(wrapper.get('[data-test="selected-keys"]').text()).toBe('')
    expect(getTierCounts.mock.calls.length).toBeGreaterThan(tierCountCallsBefore)

    // Now select a disabled row -> bulk-enable-users button appears and re-enables cleanly
    bulkUpdateStatus.mockResolvedValueOnce({
      status: 'active',
      requested: 1,
      affected: 1,
      skipped_admin: 0,
      updated_ids: [51]
    })
    await wrapper.get('[data-test="select-51"]').trigger('click')
    const bulkEnableBtn = wrapper.find('[data-testid="bulk-enable-users"]')
    expect(bulkEnableBtn.exists()).toBe(true)
    await bulkEnableBtn.trigger('click')
    await wrapper.get('[data-test="confirm-delete"]').trigger('click')
    await flushPromises()

    expect(bulkUpdateStatus).toHaveBeenLastCalledWith([51], 'active')
    expect(showSuccess).toHaveBeenLastCalledWith('admin.users.bulkStatus.enableSuccess:1')
    wrapper.unmount()
  })
})
