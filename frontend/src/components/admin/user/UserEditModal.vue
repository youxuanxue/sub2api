<template>
  <BaseDialog
    :show="show"
    :title="t('admin.users.editUser')"
    width="normal"
    @close="$emit('close')"
  >
    <form v-if="user" id="edit-user-form" @submit.prevent="handleUpdateUser" class="space-y-5">
      <div>
        <label class="input-label">{{ t('admin.users.email') }}</label>
        <input v-model="form.email" type="email" class="input" />
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.password') }}</label>
        <div class="flex gap-2">
          <div class="relative flex-1">
            <input v-model="form.password" type="text" class="input pr-10" :placeholder="t('admin.users.enterNewPassword')" />
            <button v-if="form.password" type="button" @click="copyPassword" class="absolute right-2 top-1/2 -translate-y-1/2 rounded-lg p-1 transition-colors hover:bg-gray-100 dark:hover:bg-dark-700" :class="passwordCopied ? 'text-green-500' : 'text-gray-400'">
              <svg v-if="passwordCopied" class="h-4 w-4" fill="none" stroke="currentColor" viewBox="0 0 24 24" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" /></svg>
              <svg v-else class="h-4 w-4" fill="none" stroke="currentColor" viewBox="0 0 24 24" stroke-width="1.5"><path stroke-linecap="round" stroke-linejoin="round" d="M15.666 3.888A2.25 2.25 0 0013.5 2.25h-3c-1.03 0-1.9.693-2.166 1.638m7.332 0c.055.194.084.4.084.612v0a.75.75 0 01-.75.75H9a.75.75 0 01-.75-.75v0c0-.212.03-.418.084-.612m7.332 0c.646.049 1.288.11 1.927.184 1.1.128 1.907 1.077 1.907 2.185V19.5a2.25 2.25 0 01-2.25 2.25H6.75A2.25 2.25 0 014.5 19.5V6.257c0-1.108.806-2.057 1.907-2.185a48.208 48.208 0 011.927-.184" /></svg>
            </button>
          </div>
          <button type="button" @click="generatePassword" class="btn btn-secondary px-3">
            <Icon name="refresh" size="md" />
          </button>
        </div>
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.username') }}</label>
        <input v-model="form.username" type="text" class="input" />
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.form.roleLabel') }}</label>
        <Select
          v-model="form.role"
          :options="roleOptions"
          :searchable="false"
        />
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.notes') }}</label>
        <textarea v-model="form.notes" rows="3" class="input"></textarea>
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.columns.concurrency') }}</label>
        <input
          v-model.number="form.concurrency"
          type="number"
          min="0"
          step="1"
          class="input"
          :placeholder="t('admin.users.form.concurrencyPlaceholder')"
          data-test="concurrency-input"
        />
        <p class="input-hint">{{ t('admin.users.form.concurrencyHint') }}</p>
      </div>
      <div>
        <label class="input-label">{{ t('admin.users.form.rpmLimit') }}</label>
        <input
          v-model.number="form.rpm_limit"
          type="number"
          min="0"
          step="1"
          class="input"
          :placeholder="t('admin.users.form.rpmLimitPlaceholder')"
        />
        <p class="input-hint">{{ t('admin.users.form.rpmLimitHint') }}</p>
      </div>
      <div>
        <label class="flex items-center gap-2 cursor-pointer">
          <input
            v-model="form.qa_capture_enabled"
            type="checkbox"
            class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
            data-test="qa-capture-enabled"
          />
          <span class="input-label mb-0">{{ t('admin.users.form.qaCaptureEnabled') }}</span>
        </label>
        <p class="input-hint">{{ t('admin.users.form.qaCaptureEnabledHint') }}</p>
      </div>
      <div>
        <label class="flex items-center gap-2 cursor-pointer">
          <input
            v-model="form.trust_report_enabled"
            type="checkbox"
            class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
            data-test="trust-report-enabled"
          />
          <span class="input-label mb-0">{{ t('admin.users.form.trustReportEnabled') }}</span>
        </label>
        <p class="input-hint">{{ t('admin.users.form.trustReportEnabledHint') }}</p>
      </div>
      <div v-if="form.role !== 'admin'" class="rounded-xl border border-gray-200 bg-gray-50/70 p-3 dark:border-dark-600 dark:bg-dark-800/50 space-y-2">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <label class="flex items-center gap-2 cursor-pointer">
            <input
              v-model="form.email_verification_required"
              type="checkbox"
              class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
              data-test="email-verification-required"
            />
            <span class="input-label mb-0">{{ t('admin.users.form.emailVerificationRequired') }}</span>
          </label>
          <div class="flex items-center gap-2">
            <span
              v-if="localEmailVerified"
              class="inline-flex items-center gap-1 rounded-full bg-emerald-100 px-2 py-0.5 text-xs font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
              data-test="edit-email-verified-badge"
            >
              <Icon name="checkCircle" size="xs" />
              {{ t('admin.users.emailVerify.badgeVerified') }}
            </span>
            <span
              v-else-if="form.email_verification_required"
              class="inline-flex items-center gap-1 rounded-full bg-amber-100 px-2 py-0.5 text-xs font-medium text-amber-800 dark:bg-amber-900/30 dark:text-amber-300"
              data-test="edit-email-pending-badge"
            >
              <Icon name="lock" size="xs" />
              {{ t('admin.users.emailVerify.badgePending') }}
            </span>
            <button
              v-if="!localEmailVerified"
              type="button"
              data-testid="edit-user-mark-verified-btn"
              :disabled="markingVerified || submitting"
              class="btn btn-secondary btn-sm text-xs py-1 px-2.5"
              @click="handleQuickMarkVerified"
            >
              {{
                markingVerified
                  ? t('admin.users.emailVerify.markingBtn')
                  : t('admin.users.emailVerify.quickMarkVerified')
              }}
            </button>
          </div>
        </div>
        <p class="input-hint">{{ t('admin.users.form.emailVerificationRequiredHint') }}</p>
      </div>
      <div>
        <label class="flex items-center gap-2 cursor-pointer">
          <input
            v-model="form.affiliate_enabled"
            type="checkbox"
            class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
            data-test="affiliate-enabled"
          />
          <span class="input-label mb-0">{{ t('admin.users.form.affiliateEnabled') }}</span>
        </label>
        <p class="input-hint">{{ t('admin.users.form.affiliateEnabledHint') }}</p>
      </div>
      <div>
        <label
          class="flex items-center gap-2"
          :class="isChildSubAccount ? 'cursor-not-allowed opacity-60' : 'cursor-pointer'"
        >
          <input
            v-model="form.sub_account_management_enabled"
            type="checkbox"
            :disabled="isChildSubAccount"
            class="rounded border-gray-300 text-primary-600 focus:ring-primary-500 disabled:cursor-not-allowed"
            data-test="sub-account-management-enabled"
          />
          <span class="input-label mb-0">{{ t('admin.users.form.subAccountManagementEnabled') }}</span>
        </label>
        <p class="input-hint">
          {{
            isChildSubAccount
              ? t('admin.users.form.subAccountNestingDisabledHint', { parentId: user?.parent_user_id })
              : t('admin.users.form.subAccountManagementEnabledHint')
          }}
        </p>
      </div>
      <UserAttributeForm v-model="form.customAttributes" :user-id="user?.id" />
    </form>
    <template #footer>
      <div class="flex justify-end gap-3">
        <button @click="$emit('close')" type="button" class="btn btn-secondary">{{ t('common.cancel') }}</button>
        <button type="submit" form="edit-user-form" :disabled="submitting" class="btn btn-primary">
          {{ submitting ? t('admin.users.updating') : t('common.update') }}
        </button>
      </div>
    </template>
  </BaseDialog>

  <!-- 角色提升为管理员时后端要求 step-up 2FA，弹出 TOTP 验证后自动重试 -->
  <TotpStepUpDialog :controller="stepUp" />
</template>

<script setup lang="ts">
import { computed, ref, reactive, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useClipboard } from '@/composables/useClipboard'
import { adminAPI } from '@/api/admin'
import type { AdminUser, UserAttributeValuesMap } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import UserAttributeForm from '@/components/user/UserAttributeForm.vue'
import Icon from '@/components/icons/Icon.vue'
import { useStepUp, isStepUpBlocked, isStepUpCancelled, stepUpBlockReason } from '@/composables/useStepUp'
import TotpStepUpDialog from '@/components/auth/TotpStepUpDialog.vue'

const props = defineProps<{ show: boolean, user: AdminUser | null }>()
const emit = defineEmits(['close', 'success'])
const { t } = useI18n(); const appStore = useAppStore(); const { copyToClipboard } = useClipboard()

const submitting = ref(false); const passwordCopied = ref(false); const markingVerified = ref(false); const localEmailVerified = ref(false)
const roleOptions = computed(() => [
  { value: 'user', label: t('admin.users.roles.user') },
  { value: 'admin', label: t('admin.users.roles.admin') }
])
const isChildSubAccount = computed(() => Boolean(props.user?.parent_user_id))
const form = reactive({ email: '', password: '', username: '', notes: '', role: 'user', concurrency: 1, rpm_limit: 0, qa_capture_enabled: true, trust_report_enabled: true, affiliate_enabled: true, sub_account_management_enabled: false, email_verification_required: false, customAttributes: {} as UserAttributeValuesMap })

watch(() => props.user, (u) => {
  if (u) {
    Object.assign(form, { email: u.email, password: '', username: u.username || '', notes: u.notes || '', role: u.role || 'user', concurrency: u.concurrency, rpm_limit: u.rpm_limit ?? 0, qa_capture_enabled: u.qa_capture_enabled !== false, trust_report_enabled: u.trust_report_enabled !== false, affiliate_enabled: u.affiliate_enabled !== false, sub_account_management_enabled: !u.parent_user_id && u.sub_account_management_enabled === true, email_verification_required: u.email_verification_required === true, customAttributes: {} })
    localEmailVerified.value = u.email_verified === true
    passwordCopied.value = false
  }
}, { immediate: true })

const handleQuickMarkVerified = async () => {
  if (!props.user || markingVerified.value) return
  markingVerified.value = true
  try {
    await adminAPI.users.markEmailVerified(props.user.id)
    localEmailVerified.value = true
    appStore.showSuccess(t('admin.users.emailVerify.markVerifiedSuccess'))
    emit('success')
  } catch (e: any) {
    appStore.showError(e?.message || t('admin.users.failedToUpdate'))
  } finally {
    markingVerified.value = false
  }
}

const generatePassword = () => {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789!@#$%^&*'
  let p = ''; for (let i = 0; i < 16; i++) p += chars.charAt(Math.floor(Math.random() * chars.length))
  form.password = p
}
const copyPassword = async () => {
  if (form.password && await copyToClipboard(form.password, t('admin.users.passwordCopied'))) {
    passwordCopied.value = true; setTimeout(() => passwordCopied.value = false, 2000)
  }
}
const stepUp = useStepUp()

const handleUpdateUser = async () => {
  if (!props.user) return
  if (!form.email.trim()) {
    appStore.showError(t('admin.users.emailRequired'))
    return
  }
  // 0 = 不限制，与网关 (AcquireUserSlot: maxConcurrency <= 0) 和批量改限额一致
  if (!Number.isInteger(form.concurrency) || form.concurrency < 0) {
    appStore.showError(t('admin.users.concurrencyNonNegative'))
    return
  }
  const userId = props.user.id
  submitting.value = true
  try {
    const data: any = { email: form.email, username: form.username, notes: form.notes, role: form.role, concurrency: form.concurrency, rpm_limit: form.rpm_limit, qa_capture_enabled: form.qa_capture_enabled, trust_report_enabled: form.trust_report_enabled, affiliate_enabled: form.affiliate_enabled, sub_account_management_enabled: !isChildSubAccount.value ? form.sub_account_management_enabled : false, email_verification_required: form.role !== 'admin' ? form.email_verification_required : false }
    if (form.password.trim()) data.password = form.password.trim()
    // 提升为管理员属敏感操作：后端返回 STEP_UP_REQUIRED 时弹 TOTP 验证并重试
    await stepUp.run(() => adminAPI.users.update(userId, data))
    if (Object.keys(form.customAttributes).length > 0) await adminAPI.userAttributes.updateUserAttributeValues(userId, form.customAttributes)
    appStore.showSuccess(t('admin.users.userUpdated'))
    emit('success'); emit('close')
  } catch (e: any) {
    if (isStepUpCancelled(e)) {
      // 用户主动取消二次验证：静默返回，表单保持打开。
    } else if (isStepUpBlocked(e)) {
      appStore.showError(
        stepUpBlockReason(e) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN'
          ? t('stepUp.adminApiKeyForbidden')
          : t('stepUp.notEnabled')
      )
    } else {
      appStore.showError(e?.message || t('admin.users.failedToUpdate'))
    }
  } finally { submitting.value = false }
}
</script>
