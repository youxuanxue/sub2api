import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import UserApiKeysModal from '../UserApiKeysModal.vue'
import type { AdminUser, ApiKey } from '@/types'

const { getUserApiKeys, getAllGroups, updateApiKey, showSuccess, showError } = vi.hoisted(() => ({
  getUserApiKeys: vi.fn(),
  getAllGroups: vi.fn(),
  updateApiKey: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    users: { getUserApiKeys },
    groups: { getAll: getAllGroups },
    apiKeys: {
      updateApiKey,
      updateApiKeyGroup: vi.fn()
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess, showError })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) =>
        params ? `${key}:${JSON.stringify(params)}` : key
    })
  }
})

const sampleUser = {
  id: 7,
  email: 'alice@example.com',
  username: 'alice'
} as AdminUser

const sampleKey = {
  id: 101,
  user_id: 7,
  key: 'sk-test-123456789012345678901234567890',
  name: 'Employee A',
  group_id: null,
  routing_mode: 'universal',
  status: 'active',
  ip_whitelist: [],
  ip_blacklist: [],
  last_used_at: null,
  last_used_ip: null,
  quota: 100,
  quota_used: 10,
  expires_at: null,
  created_at: '2026-12-20T00:00:00Z',
  updated_at: '2026-12-20T00:00:00Z',
  current_concurrency: 0,
  rate_limit_5h: 0,
  rate_limit_1d: 0,
  rate_limit_7d: 0,
  usage_5h: 0,
  usage_1d: 0,
  usage_7d: 0,
  window_5h_start: null,
  window_1d_start: null,
  window_7d_start: null,
  reset_5h_at: null,
  reset_1d_at: null,
  reset_7d_at: null,
  model_allowlist: {
    enabled: true,
    models: ['gpt-6.2', 'claude-sonnet-*']
  }
} as ApiKey

describe('UserApiKeysModal model_allowlist', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getUserApiKeys.mockResolvedValue({ items: [sampleKey] })
    getAllGroups.mockResolvedValue([])
    updateApiKey.mockResolvedValue({
      api_key: {
        ...sampleKey,
        model_allowlist: { enabled: true, models: ['gpt-6.2', 'claude-sonnet-*', 'gemini-3-pro'] }
      },
      auto_granted_group_access: false
    })
  })

  it('displays model_allowlist badge and saves updated model_allowlist via admin API', async () => {
    const wrapper = mount(UserApiKeysModal, {
      props: { show: true, user: sampleUser },
      global: {
        stubs: {
          BaseDialog: {
            props: ['show'],
            template: '<div v-if="show"><slot /></div>'
          },
          GroupBadge: true,
          UniversalKeyBadge: true,
          GroupOptionItem: true,
          Teleport: true
        }
      }
    })

    await flushPromises()

    expect(wrapper.get('[data-testid="admin-key-model-allowlist-badge"]').text()).toContain('2')

    await wrapper.get('[data-testid="admin-toggle-model-allowlist-btn"]').trigger('click')
    expect(wrapper.find('[data-testid="admin-model-allowlist-panel"]').exists()).toBe(true)

    await wrapper.get('[data-testid="model-allowlist-custom-input"]').setValue('gemini-3-pro')
    await wrapper.get('[data-testid="model-allowlist-add-btn"]').trigger('click')
    await wrapper.get('[data-testid="admin-save-model-allowlist-btn"]').trigger('click')
    await flushPromises()

    expect(updateApiKey).toHaveBeenCalledWith(101, {
      model_allowlist: {
        enabled: true,
        models: ['gpt-6.2', 'claude-sonnet-*', 'gemini-3-pro']
      }
    })
    expect(showSuccess).toHaveBeenCalled()
    expect(wrapper.find('[data-testid="admin-model-allowlist-panel"]').exists()).toBe(false)
  })
})
