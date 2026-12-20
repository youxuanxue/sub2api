import { flushPromises, mount, shallowMount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import Select from '@/components/common/Select.vue'
import UserEditModal from '../UserEditModal.vue'

const { updateUser, markEmailVerified, stepUpRun } = vi.hoisted(() => {
  const updateFn = vi.fn()
  const markFn = vi.fn()
  return {
    updateUser: updateFn,
    markEmailVerified: markFn,
    stepUpRun: vi.fn((fn: () => Promise<unknown>) => fn()),
  }
})

vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string) => key })
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    users: { update: updateUser, markEmailVerified },
    userAttributes: { updateUserAttributeValues: vi.fn() },
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() })
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copyToClipboard: vi.fn() })
}))

vi.mock('@/composables/useStepUp', () => ({
  useStepUp: () => ({ run: stepUpRun }),
  isStepUpBlocked: vi.fn(() => false),
  isStepUpCancelled: vi.fn(() => false),
  stepUpBlockReason: vi.fn()
}))

describe('UserEditModal', () => {
  beforeEach(() => {
    updateUser.mockReset().mockResolvedValue({})
    markEmailVerified.mockReset().mockResolvedValue({})
    stepUpRun.mockClear()
  })

  it('uses the shared Select component for role selection', () => {
    const wrapper = shallowMount(UserEditModal, {
      props: {
        show: true,
        user: {
          id: 7,
          email: 'admin@example.com',
          username: 'admin',
          role: 'admin',
          concurrency: 3,
          rpm_limit: 0,
        } as any
      },
      global: {
        stubs: {
          BaseDialog: {
            props: ['show'],
            template: '<div v-if="show"><slot /><slot name="footer" /></div>'
          }
        }
      }
    })

    const roleSelect = wrapper.findComponent(Select)
    expect(roleSelect.exists()).toBe(true)
    expect(roleSelect.props('modelValue')).toBe('admin')
    expect(roleSelect.props('searchable')).toBe(false)
  })

  it('defaults trust_report_enabled to true and submits false when unchecked for relay resellers', async () => {
    const wrapper = mount(UserEditModal, {
      props: {
        show: true,
        user: {
          id: 42,
          email: 'customer@example.com',
          username: 'customer',
          role: 'user',
          concurrency: 5,
          rpm_limit: 0,
        } as any
      },
      global: {
        stubs: {
          BaseDialog: {
            props: ['show'],
            template: '<div v-if="show"><slot /><slot name="footer" /></div>'
          },
          UserAttributeForm: true,
          TotpStepUpDialog: true,
        }
      }
    })

    const checkbox = wrapper.get('[data-test="trust-report-enabled"]')
    expect((checkbox.element as HTMLInputElement).checked).toBe(true)

    await checkbox.setValue(false)
    await wrapper.get('#edit-user-form').trigger('submit')
    await flushPromises()

    expect(updateUser).toHaveBeenCalledWith(
      42,
      expect.objectContaining({
        email: 'customer@example.com',
        trust_report_enabled: false,
        affiliate_enabled: true,
      })
    )
  })

  it('defaults affiliate_enabled to true and submits false when unchecked for enterprise ToB accounts', async () => {
    const wrapper = mount(UserEditModal, {
      props: {
        show: true,
        user: {
          id: 88,
          email: 'ict@example.com',
          username: 'ict',
          role: 'user',
          concurrency: 10,
          rpm_limit: 0,
        } as any
      },
      global: {
        stubs: {
          BaseDialog: {
            props: ['show'],
            template: '<div v-if="show"><slot /><slot name="footer" /></div>'
          },
          UserAttributeForm: true,
          TotpStepUpDialog: true,
        }
      }
    })

    const checkbox = wrapper.get('[data-test="affiliate-enabled"]')
    expect((checkbox.element as HTMLInputElement).checked).toBe(true)

    await checkbox.setValue(false)
    await wrapper.get('#edit-user-form').trigger('submit')
    await flushPromises()

    expect(updateUser).toHaveBeenCalledWith(
      88,
      expect.objectContaining({
        email: 'ict@example.com',
        affiliate_enabled: false,
      })
    )
  })

  it('toggles email_verification_required and supports quick manual mark-verified', async () => {
    const wrapper = mount(UserEditModal, {
      props: {
        show: true,
        user: {
          id: 99,
          email: 'pending@acme.com',
          username: 'pending',
          role: 'user',
          concurrency: 5,
          rpm_limit: 0,
          email_verification_required: true,
          email_verified: false,
        } as any
      },
      global: {
        stubs: {
          BaseDialog: {
            props: ['show'],
            template: '<div v-if="show"><slot /><slot name="footer" /></div>'
          },
          UserAttributeForm: true,
          TotpStepUpDialog: true,
        }
      }
    })

    expect(wrapper.find('[data-test="edit-email-pending-badge"]').exists()).toBe(true)
    await wrapper.get('[data-testid="edit-user-mark-verified-btn"]').trigger('click')
    await flushPromises()

    expect(markEmailVerified).toHaveBeenCalledWith(99)
    expect(wrapper.find('[data-test="edit-email-verified-badge"]').exists()).toBe(true)

    const gateCheckbox = wrapper.get('[data-test="email-verification-required"]')
    expect((gateCheckbox.element as HTMLInputElement).checked).toBe(true)
    await gateCheckbox.setValue(false)
    await wrapper.get('#edit-user-form').trigger('submit')
    await flushPromises()

    expect(updateUser).toHaveBeenCalledWith(
      99,
      expect.objectContaining({
        email_verification_required: false,
      })
    )
  })

  it('defaults sub_account_management_enabled to false and allows enabling on master accounts while locking it on sub-accounts', async () => {
    const masterWrapper = mount(UserEditModal, {
      props: {
        show: true,
        user: {
          id: 10,
          email: 'master@acme.com',
          username: 'master',
          role: 'user',
          concurrency: 20,
          rpm_limit: 0,
        } as any
      },
      global: {
        stubs: {
          BaseDialog: {
            props: ['show'],
            template: '<div v-if="show"><slot /><slot name="footer" /></div>'
          },
          UserAttributeForm: true,
          TotpStepUpDialog: true,
        }
      }
    })

    const masterCheckbox = masterWrapper.get('[data-test="sub-account-management-enabled"]')
    expect((masterCheckbox.element as HTMLInputElement).checked).toBe(false)
    expect((masterCheckbox.element as HTMLInputElement).disabled).toBe(false)

    await masterCheckbox.setValue(true)
    await masterWrapper.get('#edit-user-form').trigger('submit')
    await flushPromises()

    expect(updateUser).toHaveBeenCalledWith(
      10,
      expect.objectContaining({
        sub_account_management_enabled: true,
      })
    )

    updateUser.mockClear()

    const childWrapper = mount(UserEditModal, {
      props: {
        show: true,
        user: {
          id: 101,
          parent_user_id: 10,
          email: 'child@acme.com',
          username: 'child',
          role: 'user',
          concurrency: 5,
          rpm_limit: 0,
          sub_account_management_enabled: false,
        } as any
      },
      global: {
        stubs: {
          BaseDialog: {
            props: ['show'],
            template: '<div v-if="show"><slot /><slot name="footer" /></div>'
          },
          UserAttributeForm: true,
          TotpStepUpDialog: true,
        }
      }
    })

    const childCheckbox = childWrapper.get('[data-test="sub-account-management-enabled"]')
    expect((childCheckbox.element as HTMLInputElement).disabled).toBe(true)
    await childWrapper.get('#edit-user-form').trigger('submit')
    await flushPromises()

    expect(updateUser).toHaveBeenCalledWith(
      101,
      expect.objectContaining({
        sub_account_management_enabled: false,
      })
    )
  })
})
