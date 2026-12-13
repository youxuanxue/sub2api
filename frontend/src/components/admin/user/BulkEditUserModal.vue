<template>
  <BaseDialog
    :show="show"
    :title="t('admin.users.bulkLimits.title')"
    width="normal"
    @close="emit('close')"
  >
    <form id="bulk-edit-user-limits-form" class="space-y-5" @submit.prevent="handleSubmit">
      <p class="text-sm font-medium text-gray-700 dark:text-gray-300">
        {{ t('admin.users.bulkLimits.selectedCount', { count: selectedIds.length }) }}
      </p>

      <div class="divide-y divide-gray-200 border-y border-gray-200 dark:divide-dark-700 dark:border-dark-700">
        <div class="space-y-3 py-4">
          <div class="flex items-center justify-between gap-4">
            <label for="bulk-concurrency" class="input-label mb-0">
              {{ t('admin.users.columns.concurrency') }}
            </label>
            <Toggle
              v-model="enableConcurrency"
              :aria-label="t('admin.users.bulkLimits.enableConcurrency')"
              data-test="enable-concurrency"
            />
          </div>
          <input
            v-if="enableConcurrency"
            id="bulk-concurrency"
            v-model="concurrencyValue"
            type="number"
            min="0"
            step="1"
            class="input"
            data-test="concurrency-input"
          />
        </div>

        <div class="space-y-3 py-4">
          <div class="flex items-center justify-between gap-4">
            <label for="bulk-rpm-limit" class="input-label mb-0">
              {{ t('admin.users.form.rpmLimit') }}
            </label>
            <Toggle
              v-model="enableRPMLimit"
              :aria-label="t('admin.users.bulkLimits.enableRPMLimit')"
              data-test="enable-rpm-limit"
            />
          </div>
          <div v-if="enableRPMLimit">
            <input
              id="bulk-rpm-limit"
              v-model="rpmLimitValue"
              type="number"
              min="0"
              step="1"
              class="input"
              data-test="rpm-limit-input"
            />
            <p v-if="parsedRPMLimit === 0" class="input-hint">
              {{ t('admin.users.bulkLimits.unlimited') }}
            </p>
          </div>
        </div>

        <div class="space-y-3 py-4">
          <div class="flex items-center justify-between gap-4">
            <label class="input-label mb-0">
              {{ t('admin.users.form.trustReportEnabled') }}
            </label>
            <Toggle
              v-model="enableTrustReport"
              :aria-label="t('admin.users.bulkLimits.enableTrustReport')"
              data-test="enable-trust-report"
            />
          </div>
          <div v-if="enableTrustReport" class="space-y-1.5">
            <div class="flex items-center gap-2">
              <button
                type="button"
                class="btn btn-sm"
                :class="trustReportValue ? 'btn-primary' : 'btn-secondary'"
                data-test="trust-report-on"
                @click="trustReportValue = true"
              >
                {{ t('admin.users.bulkLimits.trustReportOn') }}
              </button>
              <button
                type="button"
                class="btn btn-sm"
                :class="!trustReportValue ? 'btn-primary' : 'btn-secondary'"
                data-test="trust-report-off"
                @click="trustReportValue = false"
              >
                {{ t('admin.users.bulkLimits.trustReportOff') }}
              </button>
            </div>
            <p class="input-hint">
              {{ t('admin.users.form.trustReportEnabledHint') }}
            </p>
          </div>
        </div>

        <div class="space-y-3 py-4">
          <div class="flex items-center justify-between gap-4">
            <label class="input-label mb-0">
              {{ t('admin.users.form.affiliateEnabled') }}
            </label>
            <Toggle
              v-model="enableAffiliate"
              :aria-label="t('admin.users.bulkLimits.enableAffiliate')"
              data-test="enable-affiliate"
            />
          </div>
          <div v-if="enableAffiliate" class="space-y-1.5">
            <div class="flex items-center gap-2">
              <button
                type="button"
                class="btn btn-sm"
                :class="affiliateValue ? 'btn-primary' : 'btn-secondary'"
                data-test="affiliate-on"
                @click="affiliateValue = true"
              >
                {{ t('admin.users.bulkLimits.affiliateOn') }}
              </button>
              <button
                type="button"
                class="btn btn-sm"
                :class="!affiliateValue ? 'btn-primary' : 'btn-secondary'"
                data-test="affiliate-off"
                @click="affiliateValue = false"
              >
                {{ t('admin.users.bulkLimits.affiliateOff') }}
              </button>
            </div>
            <p class="input-hint">
              {{ t('admin.users.form.affiliateEnabledHint') }}
            </p>
          </div>
        </div>
      </div>

      <p v-if="hasInvalidValue" class="text-sm text-red-600 dark:text-red-400">
        {{ t('admin.users.bulkLimits.nonNegativeInteger') }}
      </p>
      <p v-if="selectionTooLarge" class="text-sm text-red-600 dark:text-red-400">
        {{ t('admin.users.bulkLimits.selectionLimit', { max: MAX_BATCH_USER_IDS }) }}
      </p>
    </form>

    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" class="btn btn-secondary" @click="emit('close')">
          {{ t('common.cancel') }}
        </button>
        <button
          type="submit"
          form="bulk-edit-user-limits-form"
          class="btn btn-primary"
          :disabled="!canSubmit"
          data-test="submit"
        >
          {{ submitting ? t('admin.users.bulkLimits.applying') : t('admin.users.bulkLimits.apply') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import { extractApiErrorMessage } from '@/utils/apiError'
import type { BatchUpdateUserLimitsRequest } from '@/api/admin/users'
import { useAppStore } from '@/stores/app'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Toggle from '@/components/common/Toggle.vue'

const props = defineProps<{
  show: boolean
  selectedIds: number[]
}>()

const emit = defineEmits<{
  close: []
  success: [affected: number]
}>()

const { t } = useI18n()
const appStore = useAppStore()
const enableConcurrency = ref(false)
const enableRPMLimit = ref(false)
const enableTrustReport = ref(false)
const enableAffiliate = ref(false)
const concurrencyValue = ref<string | number>('')
const rpmLimitValue = ref<string | number>('')
const trustReportValue = ref(true)
const affiliateValue = ref(true)
const submitting = ref(false)
const MAX_BATCH_USER_IDS = 500

const parseLimit = (value: string | number): number | null | undefined => {
  const trimmed = String(value).trim()
  if (!trimmed) return undefined
  const parsed = Number(trimmed)
  if (!Number.isInteger(parsed) || parsed < 0) return null
  return parsed
}

const parsedConcurrency = computed(() =>
  enableConcurrency.value ? parseLimit(concurrencyValue.value) : undefined
)
const parsedRPMLimit = computed(() =>
  enableRPMLimit.value ? parseLimit(rpmLimitValue.value) : undefined
)
const hasInvalidValue = computed(() =>
  parsedConcurrency.value === null || parsedRPMLimit.value === null
)
const hasLimitsUpdate = computed(() =>
  (parsedConcurrency.value !== undefined && parsedConcurrency.value !== null)
  || (parsedRPMLimit.value !== undefined && parsedRPMLimit.value !== null)
)
const hasUpdate = computed(() =>
  hasLimitsUpdate.value || enableTrustReport.value || enableAffiliate.value
)
const selectionTooLarge = computed(() => props.selectedIds.length > MAX_BATCH_USER_IDS)
const canSubmit = computed(() =>
  props.selectedIds.length > 0
  && !selectionTooLarge.value
  && hasUpdate.value
  && !hasInvalidValue.value
  && !submitting.value
)

const reset = () => {
  enableConcurrency.value = false
  enableRPMLimit.value = false
  enableTrustReport.value = false
  enableAffiliate.value = false
  concurrencyValue.value = ''
  rpmLimitValue.value = ''
  trustReportValue.value = true
  affiliateValue.value = true
  submitting.value = false
}

watch(
  () => props.show,
  (show) => {
    if (show) reset()
  }
)

const handleSubmit = async () => {
  if (!canSubmit.value) return

  const request: BatchUpdateUserLimitsRequest = {
    user_ids: [...props.selectedIds],
    all: false
  }
  const fields: string[] = []
  if (parsedConcurrency.value !== undefined && parsedConcurrency.value !== null) {
    request.concurrency = parsedConcurrency.value
    fields.push(
      t('admin.users.bulkLimits.concurrencyValue', { value: parsedConcurrency.value })
    )
  }
  if (parsedRPMLimit.value !== undefined && parsedRPMLimit.value !== null) {
    request.rpm_limit = parsedRPMLimit.value
    fields.push(
      parsedRPMLimit.value === 0
        ? t('admin.users.bulkLimits.rpmUnlimitedValue')
        : t('admin.users.bulkLimits.rpmValue', { value: parsedRPMLimit.value })
    )
  }
  if (enableTrustReport.value) {
    fields.push(
      trustReportValue.value
        ? t('admin.users.bulkLimits.trustReportEnabledValue')
        : t('admin.users.bulkLimits.trustReportDisabledValue')
    )
  }
  if (enableAffiliate.value) {
    fields.push(
      affiliateValue.value
        ? t('admin.users.bulkLimits.affiliateEnabledValue')
        : t('admin.users.bulkLimits.affiliateDisabledValue')
    )
  }

  const confirmed = window.confirm(
    t('admin.users.bulkLimits.confirm', {
      count: props.selectedIds.length,
      fields: fields.join(', ')
    })
  )
  if (!confirmed) return

  submitting.value = true
  try {
    let affected = 0
    if (hasLimitsUpdate.value) {
      const result = await adminAPI.users.batchUpdateLimits(request)
      affected = Math.max(affected, result.affected)
    }
    if (enableTrustReport.value) {
      const trustResult = await adminAPI.users.batchUpdateTrustReport({
        user_ids: [...props.selectedIds],
        trust_report_enabled: trustReportValue.value
      })
      affected = Math.max(affected, trustResult.affected)
    }
    if (enableAffiliate.value) {
      const affiliateResult = await adminAPI.users.batchUpdateAffiliate({
        user_ids: [...props.selectedIds],
        affiliate_enabled: affiliateValue.value
      })
      affected = Math.max(affected, affiliateResult.affected)
    }
    appStore.showSuccess(
      t('admin.users.bulkLimits.success', { count: affected })
    )
    emit('success', affected)
    emit('close')
  } catch (error: any) {
    appStore.showError(
      extractApiErrorMessage(error, t('admin.users.bulkLimits.failed'))
    )
  } finally {
    submitting.value = false
  }
}
</script>
