import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

import EmailVerificationGateBanner from '../EmailVerificationGateBanner.vue'

const {
  authState,
  refreshUser,
  sendAccountEmailVerificationCode,
  confirmAccountEmailVerification,
  showSuccess,
  showError,
} = vi.hoisted(() => ({
  authState: {
    user: null as any,
  },
  refreshUser: vi.fn(),
  sendAccountEmailVerificationCode: vi.fn(),
  confirmAccountEmailVerification: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn(),
}))

vi.mock('vue-i18n', async (importOriginal) => ({
  ...(await importOriginal<typeof import('vue-i18n')>()),
  useI18n: () => ({ t: (key: string) => key }),
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    get user() {
      return authState.user
    },
    refreshUser,
  }),
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess, showError }),
}))

vi.mock('@/api/user', () => ({
  sendAccountEmailVerificationCode,
  confirmAccountEmailVerification,
}))

describe('EmailVerificationGateBanner', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    refreshUser.mockResolvedValue(undefined)
    sendAccountEmailVerificationCode.mockResolvedValue({
      message: 'ok',
      email: 'customer@acme.com',
      countdown: 60,
    })
    confirmAccountEmailVerification.mockResolvedValue({
      id: 20,
      email: 'customer@acme.com',
      email_verification_required: true,
      email_verified: true,
    })
  })

  it('stays hidden for existing B2B users where email_verification_required is false', () => {
    authState.user = {
      id: 10,
      email: 'existing@acme.com',
      role: 'user',
      email_verification_required: false,
      email_verified: false,
    }
    const wrapper = mount(EmailVerificationGateBanner)
    expect(wrapper.find('[data-testid="email-verification-gate-banner"]').exists()).toBe(false)
  })

  it('renders activation card for locked unverified users, sends OTP, confirms, and refreshes profile', async () => {
    authState.user = {
      id: 20,
      email: 'customer@acme.com',
      role: 'user',
      email_verification_required: true,
      email_verified: false,
    }

    const wrapper = mount(EmailVerificationGateBanner)
    expect(wrapper.find('[data-testid="email-verification-gate-banner"]').exists()).toBe(true)

    await wrapper.get('[data-testid="send-email-verify-code-btn"]').trigger('click')
    await flushPromises()
    expect(sendAccountEmailVerificationCode).toHaveBeenCalledWith('customer@acme.com')

    await wrapper.get('[data-testid="email-verify-code-input"]').setValue('884422')
    await wrapper.get('[data-testid="confirm-email-verify-btn"]').trigger('click')
    await flushPromises()

    expect(confirmAccountEmailVerification).toHaveBeenCalledWith({
      code: '884422',
      email: 'customer@acme.com',
    })
    expect(refreshUser).toHaveBeenCalledTimes(1)
    expect(showSuccess).toHaveBeenCalledWith('dashboard.emailVerifyGate.verifySuccess')
  })
})
