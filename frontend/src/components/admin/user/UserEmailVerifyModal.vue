<template>
  <BaseDialog
    :show="show"
    :title="t('admin.users.emailVerify.modalTitle')"
    width="normal"
    @close="$emit('close')"
  >
    <div v-if="user" class="space-y-4">
      <!-- Current status summary -->
      <div class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-gray-200 bg-gray-50/80 px-3.5 py-2.5 dark:border-dark-600 dark:bg-dark-800/60">
        <span class="text-xs font-medium text-gray-500 dark:text-gray-400">
          {{ t('admin.users.emailVerify.currentStatus') }}
        </span>
        <span
          v-if="user.email_verified"
          class="inline-flex items-center gap-1 rounded-full bg-emerald-100 px-2.5 py-0.5 text-xs font-medium text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
        >
          <Icon name="checkCircle" size="xs" />
          {{ t('admin.users.emailVerify.badgeVerified') }}
        </span>
        <span
          v-else-if="user.email_verification_required"
          class="inline-flex items-center gap-1 rounded-full bg-amber-100 px-2.5 py-0.5 text-xs font-medium text-amber-800 dark:bg-amber-900/30 dark:text-amber-300"
        >
          <Icon name="lock" size="xs" />
          {{ t('admin.users.emailVerify.badgePending') }}
        </span>
        <span
          v-else
          class="inline-flex items-center gap-1 rounded-full bg-gray-200/80 px-2.5 py-0.5 text-xs font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-300"
        >
          {{ t('admin.users.emailVerify.badgeNotRequired') }}
        </span>
      </div>

      <!-- Editable target email -->
      <div>
        <label class="input-label">{{ t('admin.users.emailVerify.targetEmailLabel') }}</label>
        <input
          v-model="targetEmail"
          type="email"
          data-testid="admin-verify-email-input"
          class="input"
          :placeholder="t('admin.users.emailVerify.targetEmailPlaceholder')"
        />
        <div
          v-if="isPlaceholderEmail"
          data-testid="admin-verify-placeholder-warning"
          class="mt-2 flex items-start gap-2 rounded-lg border border-amber-200 bg-amber-50 p-2.5 text-xs text-amber-800 dark:border-amber-800/60 dark:bg-amber-950/30 dark:text-amber-200"
        >
          <Icon name="exclamationTriangle" size="sm" class="mt-0.5 shrink-0 text-amber-500" />
          <span>{{ t('admin.users.emailVerify.placeholderWarning') }}</span>
        </div>
      </div>

      <!-- Primary Action: Send Verification Email & Require Verification -->
      <div class="space-y-2.5 pt-1">
        <button
          type="button"
          data-testid="admin-send-verify-email-btn"
          :disabled="busy || isPlaceholderEmail"
          class="btn btn-primary w-full justify-center"
          @click="handleSendVerification"
        >
          <Icon name="mail" size="sm" class="mr-2" />
          {{
            sending
              ? t('admin.users.emailVerify.sendingBtn')
              : t('admin.users.emailVerify.sendAndRequireBtn')
          }}
        </button>

        <!-- Secondary Admin Overrides -->
        <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <button
            v-if="!user.email_verified"
            type="button"
            data-testid="admin-mark-email-verified-btn"
            :disabled="busy"
            class="btn btn-secondary w-full justify-center text-xs"
            @click="handleMarkVerified"
          >
            <Icon name="checkCircle" size="sm" class="mr-1.5 text-emerald-600 dark:text-emerald-400" />
            {{
              marking
                ? t('admin.users.emailVerify.markingBtn')
                : t('admin.users.emailVerify.markVerifiedBtn')
            }}
          </button>

          <button
            v-if="user.email_verification_required && !user.email_verified"
            type="button"
            data-testid="admin-disable-email-gate-btn"
            :disabled="busy"
            class="btn btn-secondary w-full justify-center text-xs"
            @click="handleDisableGate"
          >
            {{
              disabling
                ? t('admin.users.emailVerify.disablingBtn')
                : t('admin.users.emailVerify.disableGateBtn')
            }}
          </button>
        </div>
      </div>
    </div>

    <template #footer>
      <div class="flex justify-end">
        <button type="button" class="btn btn-secondary" @click="$emit('close')">
          {{ t('common.cancel') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { useAppStore } from '@/stores/app'
import type { AdminUser } from '@/types'
import { isPlaceholderOrInternalEmail } from '@/utils/userEmailVerify.tk'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{
  show: boolean
  user: AdminUser | null
}>()

const emit = defineEmits(['close', 'success'])
const { t } = useI18n()
const appStore = useAppStore()

const targetEmail = ref('')
const sending = ref(false)
const marking = ref(false)
const disabling = ref(false)

const busy = computed(() => sending.value || marking.value || disabling.value)
const isPlaceholderEmail = computed(() => isPlaceholderOrInternalEmail(targetEmail.value))

watch(
  () => [props.show, props.user] as const,
  ([show, u]) => {
    if (show && u) {
      targetEmail.value = u.email || ''
    }
  },
  { immediate: true }
)

const handleSendVerification = async () => {
  if (!props.user || busy.value) return
  const trimmed = targetEmail.value.trim()
  if (!trimmed || isPlaceholderOrInternalEmail(trimmed)) {
    appStore.showError(t('admin.users.emailRequired'))
    return
  }
  sending.value = true
  try {
    const res = await adminAPI.users.sendEmailVerification(props.user.id, {
      email: trimmed,
      require_verification: true,
    })
    if (res.email_sent) {
      appStore.showSuccess(
        t('admin.users.emailVerify.sendSuccess', { email: res.user?.email || trimmed })
      )
    } else {
      appStore.showError(
        t('admin.users.emailVerify.sendSavedButSmtpFailed', {
          error: res.email_error || 'SMTP unavailable',
        })
      )
    }
    emit('success')
    emit('close')
  } catch (e: any) {
    appStore.showError(e?.message || t('admin.users.failedToUpdate'))
  } finally {
    sending.value = false
  }
}

const handleMarkVerified = async () => {
  if (!props.user || busy.value) return
  marking.value = true
  try {
    await adminAPI.users.markEmailVerified(props.user.id)
    appStore.showSuccess(t('admin.users.emailVerify.markVerifiedSuccess'))
    emit('success')
    emit('close')
  } catch (e: any) {
    appStore.showError(e?.message || t('admin.users.failedToUpdate'))
  } finally {
    marking.value = false
  }
}

const handleDisableGate = async () => {
  if (!props.user || busy.value) return
  disabling.value = true
  try {
    await adminAPI.users.update(props.user.id, {
      email_verification_required: false,
    })
    appStore.showSuccess(t('admin.users.emailVerify.disableGateSuccess'))
    emit('success')
    emit('close')
  } catch (e: any) {
    appStore.showError(e?.message || t('admin.users.failedToUpdate'))
  } finally {
    disabling.value = false
  }
}
</script>
