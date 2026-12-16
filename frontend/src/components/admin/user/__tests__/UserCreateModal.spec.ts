import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import UserCreateModal from '../UserCreateModal.vue'

const { createUser, stepUpRun, showSuccess, showError } = vi.hoisted(() => ({
  createUser: vi.fn(),
  stepUpRun: vi.fn((fn: () => Promise<unknown>) => fn()),
  showSuccess: vi.fn(),
  showError: vi.fn(),
}))

vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string) => key }),
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    users: { create: createUser },
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess, showError }),
}))

vi.mock('@/composables/useStepUp', () => ({
  useStepUp: () => ({ run: stepUpRun }),
  isStepUpBlocked: vi.fn(() => false),
  isStepUpCancelled: vi.fn(() => false),
  stepUpBlockReason: vi.fn(),
}))

describe('UserCreateModal', () => {
  beforeEach(() => {
    createUser.mockReset().mockResolvedValue({ verification_email_sent: true })
    stepUpRun.mockClear()
    showSuccess.mockClear()
    showError.mockClear()
  })

  it('auto-defaults email verification toggle to true for real emails and false for @tk.com placeholders', async () => {
    const wrapper = mount(UserCreateModal, {
      props: { show: true },
      global: {
        stubs: {
          BaseDialog: {
            props: ['show'],
            template: '<div v-if="show"><slot /><slot name="footer" /></div>',
          },
          TotpStepUpDialog: true,
        },
      },
    })

    const emailInput = wrapper.get('input[type="email"]')
    const toggle = wrapper.get('[data-testid="create-user-email-verify-toggle"]')

    expect((toggle.element as HTMLInputElement).checked).toBe(false)

    await emailInput.setValue('buyer@acme.com')
    expect((toggle.element as HTMLInputElement).checked).toBe(true)

    await emailInput.setValue('internal@tk.com')
    expect((toggle.element as HTMLInputElement).checked).toBe(false)

    // Real email again + submit -> sends email_verification_required & send_verification_email
    await emailInput.setValue('cto@enterprise.io')
    await wrapper.get('input[type="text"]').setValue('SecretPass123!')
    await wrapper.get('#create-user-form').trigger('submit')
    await flushPromises()

    expect(createUser).toHaveBeenCalledWith(
      expect.objectContaining({
        email: 'cto@enterprise.io',
        email_verification_required: true,
        send_verification_email: true,
      })
    )
    expect(showSuccess).toHaveBeenCalledWith('admin.users.emailVerify.createWithVerifySuccess')
  })

  it('reports SMTP failure toast clearly when user is created with gate on but SMTP fails', async () => {
    createUser.mockResolvedValueOnce({
      verification_email_sent: false,
      verification_email_error: 'email service not configured',
    })

    const wrapper = mount(UserCreateModal, {
      props: { show: true },
      global: {
        stubs: {
          BaseDialog: {
            props: ['show'],
            template: '<div v-if="show"><slot /><slot name="footer" /></div>',
          },
          TotpStepUpDialog: true,
        },
      },
    })

    await wrapper.get('input[type="email"]').setValue('client@company.com')
    await wrapper.get('input[type="text"]').setValue('SecretPass123!')
    await wrapper.get('#create-user-form').trigger('submit')
    await flushPromises()

    expect(showError).toHaveBeenCalledWith('admin.users.emailVerify.createSavedButSmtpFailed')
    expect(wrapper.emitted('success')).toBeTruthy()
  })
})
