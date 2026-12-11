<template>
  <div v-if="isPublicEnabled" class="space-y-3">
    <div class="card flex flex-wrap items-center justify-between gap-3 px-4 py-3">
      <div class="min-w-0">
        <h1 class="text-base font-semibold text-gray-900 dark:text-white">
          {{ t('trustReport.title') }}
        </h1>
        <p class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('trustReport.subtitle') }}
        </p>
      </div>
      <a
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

    <div class="card overflow-hidden p-0">
      <iframe
        src="/trust"
        :title="t('trustReport.title')"
        data-testid="trust-center-iframe"
        class="w-full border-0 rounded-xl"
        style="height: calc(100vh - 130px); min-height: 640px;"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores'
import { FeatureFlags, makeSidebarFlag } from '@/utils/featureFlags'

const { t } = useI18n()
const router = useRouter()
const appStore = useAppStore()
const flagTrustReportPublic = makeSidebarFlag(FeatureFlags.trustReportPublic)

const isPublicEnabled = computed(() => flagTrustReportPublic())

function redirectIfDisabled() {
  if (!flagTrustReportPublic()) {
    void router.replace('/dashboard')
  }
}

watch(
  () => [appStore.publicSettingsLoaded, appStore.cachedPublicSettings?.trust_report_public_enabled] as const,
  ([loaded]) => {
    if (loaded && !flagTrustReportPublic()) {
      void router.replace('/dashboard')
    }
  },
  { immediate: true },
)

onMounted(async () => {
  if (!appStore.publicSettingsLoaded) {
    try {
      await appStore.fetchPublicSettings()
    } catch {
      // Fall through to opt-in check below (default false -> redirect).
    }
  }
  redirectIfDisabled()
})
</script>
