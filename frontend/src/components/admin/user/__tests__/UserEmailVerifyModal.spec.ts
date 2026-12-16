import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import UserEmailVerifyModal from '../UserEmailVerifyModal.vue'

const { sendEmailVerification, markEmailVerified, updateUser, showSuccess, showError } =
  vi.hoisted(() => ({
    sendEmailVerification: vi.fn(),
    markEmailVerified: vi.fn(),
    updateUser: vi.fn(),
    showSuccess: vi.fn(),
    showError: vi.fn(),
  }))

vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string) => key }),
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    users: {
      sendEmailVerification,
      markEmailVerified,
      update: updateUser,
    },
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess, showError }),
}))

describe('UserEmailVerifyModal', () => {
  beforeEach(() => {
    sendEmailVerification.mockReset().mockResolvedValue({
      email_sent: true,
      user: { id: 50, email: 'real@acme.com' },
    })
    markEmailVerified.mockReset().mockResolvedValue({})
    updateUser.mockReset().mockResolvedValue({})
    showSuccess.mockClear()
    showError.mockClear()
  })

  it('warns on @tk.com placeholder email and lets admin replace & send verification email', async () => {
    const wrapper = mount(UserEmailVerifyModal, {
      props: {
        show: true,
        user: {
          id: 50,
          email: 'client50@tk.com',
          role: 'user',
          email_verification_required: false,
          email_verified: false,
        } as any,
      },
      global: {
        stubs: {
          BaseDialog: {
            props: ['show'],
            template: '<div v-if="show"><slot /><slot name="footer" /></div>',
          },
        },
      },
    })

    expect(wrapper.find('[data-testid="admin-verify-placeholder-warning"]').exists()).toBe(true)
    const sendBtn = wrapper.get('[data-testid="admin-send-verify-email-btn"]')
    expect((sendBtn.element as HTMLButtonElement).disabled).toBe(true)

    await wrapper.get('[data-testid="admin-verify-email-input"]').setValue('real@acme.com')
    expect(wrapper.find('[data-testid="admin-verify-placeholder-warning"]').exists()).toBe(false)
    expect((sendBtn.element as HTMLButtonElement).disabled).toBe(false)

    await sendBtn.trigger('click')
    await flushPromises()

    expect(sendEmailVerification).toHaveBeenCalledWith(50, {
      email: 'real@acme.com',
      require_verification: true,
    })
    expect(showSuccess).toHaveBeenCalled()
    expect(wrapper.emitted('success')).toBeTruthy()
  })

  it('supports manual mark-verified and disabling the gate', async () => {
    const wrapper = mount(UserEmailVerifyModal, {
      props: {
        show: true,
        user: {
          id: 51,
          email: 'locked@acme.com',
          role: 'user',
          email_verification_required: true,
          email_verified: false,
        } as any,
      },
      global: {
        stubs: {
          BaseDialog: {
            props: ['show'],
            template: '<div v-if="show"><slot /><slot name="footer" /></div>',
          },
        },
      },
    })

    await wrapper.get('[data-testid="admin-disable-email-gate-btn"]').trigger('click')
    await flushPromises()
    expect(updateUser).toHaveBeenCalledWith(51, { email_verification_required: false })

    await wrapper.get('[data-testid="admin-mark-email-verified-btn"]').trigger('click')
    await flushPromises()
    expect(markEmailVerified).toHaveBeenCalledWith(51)
  })
})
