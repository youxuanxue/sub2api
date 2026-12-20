import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import SubAccountsView from '../SubAccountsView.vue'

const {
  authState,
  routerReplace,
  showError,
  showSuccess,
  subAccountsAPIMock,
  getAvailableGroupsMock,
  refreshUserMock,
} = vi.hoisted(() => ({
  authState: {
    user: {
      id: 10,
      role: 'user',
      balance: 200,
      concurrency: 20,
      rpm_limit: 120,
      sub_account_management_enabled: true,
      parent_user_id: null as number | null,
    } as Record<string, any> | null,
  },
  routerReplace: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
  refreshUserMock: vi.fn(),
  getAvailableGroupsMock: vi.fn(),
  subAccountsAPIMock: {
    list: vi.fn(),
    create: vi.fn(),
    update: vi.fn(),
    updateStatus: vi.fn(),
    resetPassword: vi.fn(),
    transfer: vi.fn(),
    reclaim: vi.fn(),
  },
}))

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => key,
  }),
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({
    replace: routerReplace,
  }),
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    get user() {
      return authState.user
    },
    refreshUser: refreshUserMock,
  }),
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess,
  }),
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard: vi.fn().mockResolvedValue(true),
  }),
}))

vi.mock('@/api/subAccounts', () => ({
  subAccountsAPI: subAccountsAPIMock,
}))

vi.mock('@/api/groups', () => ({
  userGroupsAPI: {
    getAvailable: getAvailableGroupsMock,
  },
}))

const sampleListResponse = {
  summary: {
    period: 'month',
    total_count: 1,
    active_count: 1,
    disabled_count: 0,
    parent_balance: 200,
    total_child_balance: 35.5,
    total_requests: 120,
    total_tokens: 45000,
    total_cost: 4.5,
    total_actual_cost: 2.25,
    total_active_api_keys: 2,
  },
  items: [
    {
      id: 101,
      parent_user_id: 10,
      email: 'alice@corp.test',
      username: 'Alice',
      notes: 'R&D seat',
      status: 'active',
      balance: 35.5,
      frozen_balance: 0,
      concurrency: 5,
      rpm_limit: 60,
      allowed_groups: [1],
      restrict_public_groups: true,
      created_at: '2026-12-20T00:00:00Z',
      updated_at: '2026-12-20T00:00:00Z',
      usage: {
        user_id: 101,
        request_count: 120,
        total_tokens: 45000,
        total_cost: 4.5,
        actual_cost: 2.25,
        active_api_keys: 2,
      },
    },
  ],
}

const mountOptions = {
  global: {
    stubs: {
      BaseDialog: {
        props: ['show', 'title'],
        template: '<div v-if="show" class="mock-dialog"><slot /><slot name="footer" /></div>',
      },
      Icon: true,
    },
  },
}

describe('SubAccountsView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    authState.user = {
      id: 10,
      role: 'user',
      balance: 200,
      concurrency: 20,
      rpm_limit: 120,
      sub_account_management_enabled: true,
      parent_user_id: null,
    }
    subAccountsAPIMock.list.mockResolvedValue(sampleListResponse)
    subAccountsAPIMock.create.mockResolvedValue({ sub_account: sampleListResponse.items[0], transfer: null })
    subAccountsAPIMock.transfer.mockResolvedValue({
      direction: 'to_child',
      parent_user_id: 10,
      child_user_id: 101,
      amount: 15,
      parent_balance: 185,
      child_balance: 50.5,
    })
    subAccountsAPIMock.reclaim.mockResolvedValue({
      direction: 'from_child',
      parent_user_id: 10,
      child_user_id: 101,
      amount: 35.5,
      parent_balance: 235.5,
      child_balance: 0,
    })
    subAccountsAPIMock.updateStatus.mockResolvedValue({ ...sampleListResponse.items[0], status: 'disabled' })
    subAccountsAPIMock.resetPassword.mockResolvedValue({ message: 'Password reset successfully' })
    getAvailableGroupsMock.mockResolvedValue([{ id: 1, name: 'GPT Pro' }, { id: 2, name: 'Claude' }])
    refreshUserMock.mockResolvedValue(authState.user)
  })

  it('redirects retail users without sub_account_management_enabled to /dashboard without calling API', async () => {
    authState.user = {
      id: 30,
      role: 'user',
      balance: 10,
      sub_account_management_enabled: false,
      parent_user_id: null,
    }

    mount(SubAccountsView, mountOptions)
    await flushPromises()

    expect(routerReplace).toHaveBeenCalledWith('/dashboard')
    expect(subAccountsAPIMock.list).not.toHaveBeenCalled()
  })

  it('redirects child sub-accounts (parent_user_id set) to /dashboard without calling API', async () => {
    authState.user = {
      id: 101,
      role: 'user',
      balance: 10,
      sub_account_management_enabled: true,
      parent_user_id: 10,
    }

    mount(SubAccountsView, mountOptions)
    await flushPromises()

    expect(routerReplace).toHaveBeenCalledWith('/dashboard')
    expect(subAccountsAPIMock.list).not.toHaveBeenCalled()
  })

  it('renders KPI summary and sub-account rows for an enabled master account', async () => {
    const wrapper = mount(SubAccountsView, mountOptions)
    await flushPromises()

    expect(routerReplace).not.toHaveBeenCalled()
    expect(subAccountsAPIMock.list).toHaveBeenCalledWith('month')
    expect(wrapper.get('[data-testid="sub-accounts-kpi-parent-balance"]').text()).toContain('$200.00')
    expect(wrapper.get('[data-testid="sub-accounts-kpi-child-balance"]').text()).toContain('$35.50')
    expect(wrapper.get('[data-testid="sub-account-row-101"]').text()).toContain('alice@corp.test')
    expect(wrapper.get('[data-testid="sub-account-row-101"]').text()).toContain('GPT Pro')
  })

  it('creates a sub-account with initial budget and refreshes master profile', async () => {
    const wrapper = mount(SubAccountsView, mountOptions)
    await flushPromises()

    await wrapper.get('[data-testid="create-sub-account-btn"]').trigger('click')
    await wrapper.get('[data-testid="create-email-input"]').setValue('bob@corp.test')
    await wrapper.get('[data-testid="create-password-input"]').setValue('secret123')
    await wrapper.get('[data-testid="create-username-input"]').setValue('Bob')
    await wrapper.get('[data-testid="create-initial-balance-input"]').setValue('25')
    await wrapper.get('#create-sub-account-form').trigger('submit')
    await flushPromises()

    expect(subAccountsAPIMock.create).toHaveBeenCalledWith(
      expect.objectContaining({
        email: 'bob@corp.test',
        password: 'secret123',
        username: 'Bob',
        initial_balance: 25,
      })
    )
    expect(refreshUserMock).toHaveBeenCalled()
    expect(showSuccess).toHaveBeenCalled()
  })

  it('supports atomic transfer and reclaim-all flows', async () => {
    const wrapper = mount(SubAccountsView, mountOptions)
    await flushPromises()

    // Transfer
    await wrapper.get('[data-testid="action-transfer-101"]').trigger('click')
    await wrapper.get('[data-testid="balance-amount-input"]').setValue('15')
    await wrapper.get('[data-testid="balance-notes-input"]').setValue('monthly topup')
    await wrapper.get('#balance-sub-account-form').trigger('submit')
    await flushPromises()

    expect(subAccountsAPIMock.transfer).toHaveBeenCalledWith(101, {
      amount: 15,
      notes: 'monthly topup',
    })

    // Reclaim all
    await wrapper.get('[data-testid="action-reclaim-101"]').trigger('click')
    await wrapper.get('[data-testid="reclaim-all-checkbox"]').setValue(true)
    await wrapper.get('#balance-sub-account-form').trigger('submit')
    await flushPromises()

    expect(subAccountsAPIMock.reclaim).toHaveBeenCalledWith(101, {
      amount: undefined,
      reclaim_all: true,
      notes: undefined,
    })
  })

  it('disables a sub-account and resets password', async () => {
    const wrapper = mount(SubAccountsView, mountOptions)
    await flushPromises()

    await wrapper.get('[data-testid="action-toggle-status-101"]').trigger('click')
    await flushPromises()
    expect(subAccountsAPIMock.updateStatus).toHaveBeenCalledWith(101, 'disabled')

    await wrapper.get('[data-testid="action-reset-password-101"]').trigger('click')
    await wrapper.get('[data-testid="reset-password-input"]').setValue('newpass999')
    await wrapper.get('#reset-password-sub-account-form').trigger('submit')
    await flushPromises()
    expect(subAccountsAPIMock.resetPassword).toHaveBeenCalledWith(101, 'newpass999')
  })
})
