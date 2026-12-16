<template>
  <div
    v-if="needsVerificationGate"
    data-testid="email-verification-gate-banner"
    role="alert"
    class="rounded-2xl border border-amber-300 bg-amber-50/90 p-4 shadow-sm dark:border-amber-800/70 dark:bg-amber-950/35 sm:p-5"
  >
    <div class="flex flex-col gap-4">
      <div class="flex items-start gap-3">
        <div class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-amber-100 text-amber-700 dark:bg-amber-900/50 dark:text-amber-300">
          <Icon name="mail" size="md" />
        </div>
        <div class="min-w-0 flex-1">
          <h3 class="text-sm font-semibold text-amber-950 dark:text-amber-100 sm:text-base">
            {{ t('dashboard.emailVerifyGate.title') }}
          </h3>
          <p class="mt-1 text-xs leading-relaxed text-amber-800/90 dark:text-amber-200/85 sm:text-sm">
            {{ t('dashboard.emailVerifyGate.description') }}
          </p>
        </div>
      </div>

      <div class="flex flex-col gap-3 rounded-xl border border-amber-200/80 bg-white/80 p-3.5 dark:border-amber-900/50 dark:bg-dark-800/70">
        <!-- Email display or replacement input -->
        <div v-if="editingEmail || isCurrentEmailPlaceholder" class="flex flex-col gap-1.5">
          <label class="text-xs font-medium text-amber-900 dark:text-amber-200">
            {{
              isCurrentEmailPlaceholder
                ? t('dashboard.emailVerifyGate.placeholderHint')
                : t('dashboard.emailVerifyGate.currentEmailLabel')
            }}
          </label>
          <input
            v-model="emailInput"
            type="email"
            data-testid="email-verify-address-input"
            class="input max-w-md text-sm"
            :placeholder="t('dashboard.emailVerifyGate.emailPlaceholder')"
          />
        </div>
        <div v-else class="flex flex-wrap items-center gap-2 text-xs sm:text-sm">
          <span class="text-gray-500 dark:text-gray-400">
            {{ t('dashboard.emailVerifyGate.currentEmailLabel') }}:
          </span>
          <code class="rounded bg-gray-100 px-2 py-0.5 font-mono text-xs font-medium text-gray-900 dark:bg-dark-700 dark:text-white">
            {{ user?.email }}
          </code>
          <button
            type="button"
            class="text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
            @click="editingEmail = true"
          >
            {{ t('dashboard.emailVerifyGate.changeEmailBtn') }}
          </button>
        </div>

        <!-- Send Code + 6-digit OTP Input + Confirm -->
        <div class="flex flex-wrap items-center gap-2.5">
          <button
            type="button"
            data-testid="send-email-verify-code-btn"
            :disabled="sending || countdown > 0"
            class="btn btn-secondary btn-sm whitespace-nowrap"
            @click="handleSendCode"
          >
            <Icon name="mail" size="sm" class="mr-1.5" />
            <span v-if="sending">{{ t('dashboard.emailVerifyGate.sendingBtn') }}</span>
            <span v-else-if="countdown > 0">{{ t('dashboard.emailVerifyGate.resendCountdown', { seconds: countdown }) }}</span>
            <span v-else>{{ t('dashboard.emailVerifyGate.sendCodeBtn') }}</span>
          </button>

          <input
            v-model="codeInput"
            type="text"
            inputmode="numeric"
            maxlength="6"
            data-testid="email-verify-code-input"
            class="input h-9 w-40 font-mono text-sm tracking-widest"
            :placeholder="t('dashboard.emailVerifyGate.codePlaceholder')"
            @keyup.enter="handleConfirm"
          />

          <button
            type="button"
            data-testid="confirm-email-verify-btn"
            :disabled="confirming || codeInput.trim().length !== 6"
            class="btn btn-primary btn-sm whitespace-nowrap"
            @click="handleConfirm"
          >
            <Icon name="checkCircle" size="sm" class="mr-1.5" />
            {{
              confirming
                ? t('dashboard.emailVerifyGate.confirmingBtn')
                : t('dashboard.emailVerifyGate.confirmBtn')
            }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import * as userApi from '@/api/user'
import { extractApiErrorMessage } from '@/utils/apiError'
import { isPlaceholderOrInternalEmail } from '@/utils/userEmailVerify.tk'
import Icon from '@/components/icons/Icon.vue'

const { t } = useI18n()
const authStore = useAuthStore()
const notifySuccess = (msg: string) => {
  try {
    useAppStore().showSuccess(msg)
  } catch {
    // No active Pinia in isolated view unit specs
  }
}
const notifyError = (msg: string) => {
  try {
    useAppStore().showError(msg)
  } catch {
    // No active Pinia in isolated view unit specs
  }
}

const user = computed(() => authStore.user)
const needsVerificationGate = computed(() => {
  const u = user.value
  return Boolean(u && u.role !== 'admin' && u.email_verification_required && !u.email_verified)
})

const isCurrentEmailPlaceholder = computed(() =>
  isPlaceholderOrInternalEmail(user.value?.email)
)

const editingEmail = ref(false)
const emailInput = ref('')
const codeInput = ref('')
const sending = ref(false)
const confirming = ref(false)
const countdown = ref(0)
let countdownTimer: ReturnType<typeof setInterval> | null = null

const clearTimer = () => {
  if (countdownTimer !== null) {
    clearInterval(countdownTimer)
    countdownTimer = null
  }
}

const startCountdown = (seconds: number) => {
  clearTimer()
  countdown.value = Math.max(0, seconds)
  if (countdown.value <= 0) return
  countdownTimer = setInterval(() => {
    if (countdown.value <= 1) {
      countdown.value = 0
      clearTimer()
    } else {
      countdown.value -= 1
    }
  }, 1000)
}

watch(
  () => user.value?.email,
  (em) => {
    if (em && !isPlaceholderOrInternalEmail(em)) {
      emailInput.value = em
    } else {
      emailInput.value = ''
    }
  },
  { immediate: true }
)

onUnmounted(() => {
  clearTimer()
})

const resolveTargetEmail = (): string | undefined => {
  if (editingEmail.value || isCurrentEmailPlaceholder.value) {
    return emailInput.value.trim()
  }
  return user.value?.email?.trim()
}

const handleSendCode = async () => {
  if (sending.value || countdown.value > 0) return
  const target = resolveTargetEmail()
  if (!target || isPlaceholderOrInternalEmail(target)) {
    notifyError(t('dashboard.emailVerifyGate.invalidEmail'))
    return
  }
  sending.value = true
  try {
    const res = await userApi.sendAccountEmailVerificationCode(target)
    startCountdown(res.countdown || 60)
    notifySuccess(
      t('dashboard.emailVerifyGate.codeSentSuccess', { email: res.email || target })
    )
  } catch (e: any) {
    notifyError(extractApiErrorMessage(e, t('dashboard.emailVerifyGate.invalidEmail')))
  } finally {
    sending.value = false
  }
}

const handleConfirm = async () => {
  if (confirming.value) return
  const code = codeInput.value.trim()
  if (!/^\d{6}$/.test(code)) {
    notifyError(t('dashboard.emailVerifyGate.invalidCode'))
    return
  }
  const target = resolveTargetEmail()
  if (!target || isPlaceholderOrInternalEmail(target)) {
    notifyError(t('dashboard.emailVerifyGate.invalidEmail'))
    return
  }
  confirming.value = true
  try {
    await userApi.confirmAccountEmailVerification({ code, email: target })
    await authStore.refreshUser()
    codeInput.value = ''
    notifySuccess(t('dashboard.emailVerifyGate.verifySuccess'))
  } catch (e: any) {
    notifyError(extractApiErrorMessage(e, t('dashboard.emailVerifyGate.invalidCode')))
  } finally {
    confirming.value = false
  }
}
</script>
