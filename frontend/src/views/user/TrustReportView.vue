<template>
  <div
    v-if="hasAccess"
    data-testid="trust-center-page"
    class="trust-report-page flex flex-1 flex-col gap-3"
  >
    <div
      v-if="!(isVariantC && (skinId === '02' || skinId === '03'))"
      class="card flex flex-wrap items-center justify-between gap-3 px-4 py-3"
    >
      <div class="min-w-0">
        <h1 class="text-base font-semibold text-gray-900 dark:text-white">
          {{ reportTitle || t('trustReport.title') }}
        </h1>
        <p class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('trustReport.subtitle') }}
        </p>
      </div>
      <a
        v-if="publicEnabled"
        href="/trust"
        target="_blank"
        rel="noopener noreferrer"
        data-testid="trust-center-open-link"
        class="btn btn-secondary btn-sm inline-flex items-center gap-1.5"
      >
        <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.5">
          <path stroke-linecap="round" stroke-linejoin="round" d="M13.5 6H5.25A2.25 2.25 0 003 8.25v10.5A2.25 2.25 0 005.25 21h10.5A2.25 2.25 0 0018 18.75V10.5m-10.5 6L21 3m0 0h-5.25M21 3v5.25" />
        </svg>
        {{ t('trustReport.openPublicPage') }}
      </a>
    </div>

    <div
      data-testid="trust-center-card"
      class="card flex flex-1 flex-col overflow-hidden p-0"
    >
      <div v-if="loading && !reportHtml" class="flex flex-1 items-center justify-center py-24">
        <div class="h-8 w-8 animate-spin rounded-full border-2 border-primary-500 border-t-transparent"></div>
      </div>

      <iframe
        v-else-if="configured && reportHtml"
        ref="iframeRef"
        :srcdoc="iframeSrcdoc"
        :title="reportTitle || t('trustReport.title')"
        data-testid="trust-center-iframe"
        class="trust-report-iframe block w-full flex-1 border-0 rounded-xl bg-slate-50 dark:bg-slate-950"
        :style="iframeStyle"
        @load="handleIframeLoad"
      />

      <div
        v-else
        data-testid="trust-center-empty-state"
        class="flex flex-1 flex-col items-center justify-center px-6 py-24 text-center"
      >
        <h3 class="text-base font-semibold text-gray-900 dark:text-white">
          {{ t('trustReport.emptyTitle') }}
        </h3>
        <p class="mt-2 max-w-lg text-sm text-gray-500 dark:text-gray-400">
          {{ t('trustReport.subtitle') }}
        </p>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { apiClient } from '@/api/client'
import {
  prepareTrustReportSrcdoc,
  useTkTrustReportIframe,
} from '@/composables/useTkTrustReportIframe'
import { useAppStore, useAuthStore } from '@/stores'
import { extractApiErrorMessage } from '@/utils/apiError'
import { FeatureFlags, resolveFeatureFlag } from '@/utils/featureFlags'
import { resolveFacadeSkinId } from '@/features/home/marketProfile.tk'
import { getActiveFacadeVariant } from '@/utils/theme.tk'

interface UserTrustReportPayload {
  configured: boolean
  public_enabled: boolean
  customer_enabled?: boolean
  title: string
  updated_at: string
  html?: string
}

const { t } = useI18n()
const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()

const loading = ref(false)
const configured = ref(false)
const publicEnabled = ref(false)
const reportTitle = ref('')
const reportHtml = ref('')
const iframeSrcdoc = computed(() => prepareTrustReportSrcdoc(reportHtml.value))
const hostname = typeof window !== 'undefined' ? window.location.hostname : ''
const skinId = computed(() => resolveFacadeSkinId(hostname))
const isVariantC = computed(() => getActiveFacadeVariant() === 'c')

const {
  iframeRef,
  iframeStyle,
  handleIframeLoad,
  resetIframeHeight,
} = useTkTrustReportIframe({
  minHeightCss: 'max(640px, calc(100dvh - 135px))',
})

const hasAccess = computed(
  () =>
    authStore.isAdmin ||
    (resolveFeatureFlag(appStore.cachedPublicSettings, FeatureFlags.trustReportCustomer) &&
      authStore.user?.trust_report_enabled !== false),
)

async function fetchUserReport() {
  if (!hasAccess.value) {
    void router.replace('/dashboard')
    return
  }
  loading.value = true
  try {
    const { data } = await apiClient.get<UserTrustReportPayload>('/user/trust-report')
    configured.value = Boolean(data?.configured)
    publicEnabled.value = Boolean(data?.public_enabled)
    reportTitle.value = data?.title || ''
    resetIframeHeight()
    reportHtml.value = data?.html || ''
  } catch (err: any) {
    const status = err?.response?.status ?? err?.status
    if (status === 401 || status === 403) {
      void router.replace('/dashboard')
      return
    }
    appStore.showError?.(extractApiErrorMessage(err, t('trustReport.loadFailed')))
  } finally {
    loading.value = false
  }
}

watch(
  () =>
    [
      authStore.isAdmin,
      appStore.cachedPublicSettings?.trust_report_customer_enabled,
      authStore.user?.trust_report_enabled,
    ] as const,
  () => {
    if (!hasAccess.value) {
      void router.replace('/dashboard')
    }
  },
  { immediate: true },
)

onMounted(() => {
  if (!hasAccess.value) {
    void router.replace('/dashboard')
    return
  }
  void fetchUserReport()
})
</script>

<style scoped>
.trust-report-iframe {
  flex: 1 1 auto;
  min-height: 640px;
  min-height: max(640px, calc(100dvh - 135px));
}
</style>
