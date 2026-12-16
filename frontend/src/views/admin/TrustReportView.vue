<template>
  <div
    data-testid="trust-report-admin-page"
    class="trust-report-page flex flex-1 flex-col gap-4"
  >
    <!-- Top Control Bar -->
    <div class="card px-5 py-4">
      <div class="flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
        <div class="min-w-0 space-y-1.5">
          <div class="flex flex-wrap items-center gap-2.5">
            <h1 class="text-lg font-semibold text-gray-900 dark:text-white">
              {{ reportTitle || t('trustReport.title') }}
            </h1>
            <span
              v-if="customerEnabled"
              data-testid="trust-report-customer-status-badge"
              class="inline-flex items-center gap-1.5 rounded-full bg-blue-50 px-2.5 py-0.5 text-xs font-medium text-blue-700 ring-1 ring-inset ring-blue-600/20 dark:bg-blue-500/10 dark:text-blue-400 dark:ring-blue-500/30"
            >
              <span class="h-1.5 w-1.5 rounded-full bg-blue-500"></span>
              {{ t('trustReport.statusCustomerEnabled') }}
            </span>
            <span
              v-else
              data-testid="trust-report-customer-status-badge"
              class="inline-flex items-center gap-1.5 rounded-full bg-gray-100 px-2.5 py-0.5 text-xs font-medium text-gray-600 ring-1 ring-inset ring-gray-500/20 dark:bg-dark-700 dark:text-gray-300 dark:ring-gray-500/30"
            >
              <span class="h-1.5 w-1.5 rounded-full bg-gray-400"></span>
              {{ t('trustReport.statusCustomerHidden') }}
            </span>
            <span
              v-if="publicEnabled"
              data-testid="trust-report-status-badge"
              class="inline-flex items-center gap-1.5 rounded-full bg-emerald-50 px-2.5 py-0.5 text-xs font-medium text-emerald-700 ring-1 ring-inset ring-emerald-600/20 dark:bg-emerald-500/10 dark:text-emerald-400 dark:ring-emerald-500/30"
            >
              <span class="h-1.5 w-1.5 rounded-full bg-emerald-500"></span>
              {{ t('trustReport.statusPublic') }}
            </span>
            <span
              v-else
              data-testid="trust-report-status-badge"
              class="inline-flex items-center gap-1.5 rounded-full bg-amber-50 px-2.5 py-0.5 text-xs font-medium text-amber-700 ring-1 ring-inset ring-amber-600/20 dark:bg-amber-500/10 dark:text-amber-400 dark:ring-amber-500/30"
            >
              <span class="h-1.5 w-1.5 rounded-full bg-amber-500"></span>
              {{ t('trustReport.statusHidden') }}
            </span>
          </div>
          <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-gray-500 dark:text-gray-400">
            <span>{{ t('trustReport.adminSubtitle') }}</span>
            <template v-if="configured">
              <span v-if="formattedUpdatedAt">
                {{ t('trustReport.updatedAt') }}: {{ formattedUpdatedAt }}
              </span>
              <span v-if="reportBytes > 0">
                {{ t('trustReport.size') }}: {{ formattedBytes }}
              </span>
            </template>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-3">
          <!-- Prominent Customer Console Switch -->
          <div
            class="flex items-center gap-2.5 rounded-lg border border-blue-200 bg-blue-50/70 px-3.5 py-2 dark:border-blue-500/30 dark:bg-blue-500/10"
            :class="{ 'pointer-events-none opacity-60': togglingCustomer }"
          >
            <span class="text-sm font-medium text-gray-800 dark:text-gray-200">
              {{ t('trustReport.showInCustomerConsole') }}
            </span>
            <Toggle
              :model-value="customerEnabled"
              data-testid="trust-report-customer-toggle"
              @update:model-value="handleToggleCustomer"
            />
          </div>

          <!-- Prominent Public Link Switch -->
          <div
            class="flex items-center gap-2.5 rounded-lg border border-gray-200 bg-gray-50/80 px-3.5 py-2 dark:border-dark-700 dark:bg-dark-800/70"
            :class="{ 'pointer-events-none opacity-60': toggling }"
          >
            <span class="text-sm font-medium text-gray-800 dark:text-gray-200">
              {{ t('trustReport.showToCustomers') }}
            </span>
            <Toggle
              :model-value="publicEnabled"
              data-testid="trust-report-public-toggle"
              @update:model-value="handleTogglePublic"
            />
          </div>

          <a
            v-if="publicEnabled"
            href="/trust"
            target="_blank"
            rel="noopener noreferrer"
            data-testid="trust-report-open-public"
            class="btn btn-secondary btn-sm inline-flex items-center gap-1.5"
          >
            <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.5">
              <path stroke-linecap="round" stroke-linejoin="round" d="M13.5 6H5.25A2.25 2.25 0 003 8.25v10.5A2.25 2.25 0 005.25 21h10.5A2.25 2.25 0 0018 18.75V10.5m-10.5 6L21 3m0 0h-5.25M21 3v5.25" />
            </svg>
            {{ t('trustReport.openPublicPage') }}
          </a>

          <button
            type="button"
            class="btn btn-secondary btn-sm inline-flex items-center gap-1.5"
            data-testid="trust-report-refresh"
            :disabled="loading"
            @click="fetchReport"
          >
            <svg
              class="h-4 w-4"
              :class="{ 'animate-spin': loading }"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="1.5"
            >
              <path stroke-linecap="round" stroke-linejoin="round" d="M16.023 9.348h4.992v-.001M2.985 19.644v-4.992m0 0h4.992m-4.993 0l3.181 3.183a8.25 8.25 0 0013.803-3.7M4.031 9.865a8.25 8.25 0 0113.803-3.7l3.181 3.182m0-4.991v4.99" />
            </svg>
            {{ t('trustReport.refreshPreview') }}
          </button>
        </div>
      </div>
    </div>

    <!-- Report Preview Body -->
    <div
      data-testid="trust-report-admin-card"
      class="card flex flex-1 flex-col overflow-hidden p-0"
    >
      <div v-if="loading && !reportHtml" class="flex flex-1 items-center justify-center py-24">
        <div class="h-8 w-8 animate-spin rounded-full border-2 border-primary-500 border-t-transparent"></div>
      </div>

      <iframe
        v-else-if="configured && reportHtml"
        :key="previewVersion"
        ref="iframeRef"
        :srcdoc="reportHtml"
        :title="reportTitle || t('trustReport.title')"
        data-testid="trust-report-admin-iframe"
        class="trust-report-iframe block w-full flex-1 border-0 rounded-xl bg-slate-50 dark:bg-slate-950"
        :style="iframeStyle"
        @load="handleIframeLoad"
      />

      <div
        v-else
        data-testid="trust-report-empty-state"
        class="flex flex-1 flex-col items-center justify-center px-6 py-24 text-center"
      >
        <div class="mb-4 flex h-12 w-12 items-center justify-center rounded-full bg-gray-100 text-gray-500 dark:bg-dark-800 dark:text-gray-400">
          <svg class="h-6 w-6" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.5">
            <path stroke-linecap="round" stroke-linejoin="round" d="M9 12.75L11.25 15 15 9.75m-3-7.036A11.959 11.959 0 013.598 6 11.99 11.99 0 003 9.749c0 5.592 3.824 10.29 9 11.623 5.176-1.332 9-6.03 9-11.622 0-1.31-.21-2.571-.598-3.751h-.152c-3.196 0-6.1-1.248-8.25-3.285z" />
          </svg>
        </div>
        <h3 class="text-base font-semibold text-gray-900 dark:text-white">
          {{ t('trustReport.emptyTitle') }}
        </h3>
        <p class="mt-2 max-w-lg text-sm text-gray-500 dark:text-gray-400">
          {{ t('trustReport.emptyDesc') }}
        </p>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api'
import { apiClient } from '@/api/client'
import Toggle from '@/components/common/Toggle.vue'
import { useTkTrustReportIframe } from '@/composables/useTkTrustReportIframe'
import { useAdminSettingsStore, useAppStore } from '@/stores'
import { extractApiErrorMessage } from '@/utils/apiError'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'

interface TrustReportAdminResponse {
  configured: boolean
  public_enabled: boolean
  customer_enabled?: boolean
  bytes: number
  sha256: string
  updated_at: string
  title: string
  html?: string
}

const { t } = useI18n()
const appStore = useAppStore()
const adminSettingsStore = useAdminSettingsStore()

const loading = ref(false)
const toggling = ref(false)
const togglingCustomer = ref(false)
const configured = ref(false)
const publicEnabled = ref(isFeatureFlagEnabled(FeatureFlags.trustReportPublic))
const customerEnabled = ref(isFeatureFlagEnabled(FeatureFlags.trustReportCustomer))
const reportBytes = ref(0)
const reportUpdatedAt = ref('')
const reportTitle = ref('')
const reportHtml = ref('')
const previewVersion = ref(0)

const {
  iframeRef,
  iframeStyle,
  handleIframeLoad,
  resetIframeHeight,
} = useTkTrustReportIframe({
  minHeightCss: 'max(640px, calc(100dvh / var(--tk-admin-ui-zoom, 1) - 180px))',
})

const formattedUpdatedAt = computed(() => {
  if (!reportUpdatedAt.value) return ''
  const date = new Date(reportUpdatedAt.value)
  if (Number.isNaN(date.getTime())) return reportUpdatedAt.value
  return date.toLocaleString()
})

const formattedBytes = computed(() => {
  const bytes = reportBytes.value
  if (!bytes || bytes <= 0) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
})

async function fetchReport() {
  loading.value = true
  try {
    const { data } = await apiClient.get<TrustReportAdminResponse>('/admin/trust-report', {
      params: { include_html: '1' },
    })
    configured.value = Boolean(data?.configured)
    if (typeof data?.public_enabled === 'boolean') {
      publicEnabled.value = data.public_enabled
    }
    if (typeof data?.customer_enabled === 'boolean') {
      customerEnabled.value = data.customer_enabled
    }
    reportBytes.value = data?.bytes ?? 0
    reportUpdatedAt.value = data?.updated_at ?? ''
    reportTitle.value = data?.title ?? ''
    resetIframeHeight()
    reportHtml.value = data?.html ?? ''
    previewVersion.value++
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('trustReport.loadFailed')))
  } finally {
    loading.value = false
  }
}

async function handleTogglePublic(nextVal: boolean) {
  if (toggling.value) return
  const prevVal = publicEnabled.value
  publicEnabled.value = nextVal
  toggling.value = true
  try {
    const updated = await adminAPI.settings.updateSettings({
      trust_report_public_enabled: nextVal,
    })
    if (typeof updated?.trust_report_public_enabled === 'boolean') {
      publicEnabled.value = updated.trust_report_public_enabled
    }
    await Promise.all([
      appStore.fetchPublicSettings(true),
      adminSettingsStore.fetch(true),
    ])
    appStore.showSuccess(
      nextVal ? t('trustReport.publicEnabledToast') : t('trustReport.publicDisabledToast'),
    )
  } catch (err) {
    publicEnabled.value = prevVal
    appStore.showError(extractApiErrorMessage(err, t('trustReport.toggleFailed')))
  } finally {
    toggling.value = false
  }
}

async function handleToggleCustomer(nextVal: boolean) {
  if (togglingCustomer.value) return
  const prevVal = customerEnabled.value
  customerEnabled.value = nextVal
  togglingCustomer.value = true
  try {
    const updated = await adminAPI.settings.updateSettings({
      trust_report_customer_enabled: nextVal,
    })
    if (typeof updated?.trust_report_customer_enabled === 'boolean') {
      customerEnabled.value = updated.trust_report_customer_enabled
    }
    await Promise.all([
      appStore.fetchPublicSettings(true),
      adminSettingsStore.fetch(true),
    ])
    appStore.showSuccess(
      nextVal ? t('trustReport.customerEnabledToast') : t('trustReport.customerDisabledToast'),
    )
  } catch (err) {
    customerEnabled.value = prevVal
    appStore.showError(extractApiErrorMessage(err, t('trustReport.toggleCustomerFailed')))
  } finally {
    togglingCustomer.value = false
  }
}

onMounted(() => {
  void fetchReport()
})
</script>

<style scoped>
.trust-report-iframe {
  flex: 1 1 auto;
  min-height: 640px;
  min-height: max(640px, calc(100dvh / var(--tk-admin-ui-zoom, 1) - 180px));
}
</style>
