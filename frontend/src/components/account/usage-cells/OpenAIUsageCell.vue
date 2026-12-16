<template>
  <div ref="rootRef" :aria-busy="loading || activeQueryLoading">
    <div class="space-y-1">
      <div v-if="isOpenAIOAuth && (error || usageInfo?.error || usageInfo?.error_code)"
        role="alert" class="text-[10px] text-amber-700 dark:text-amber-300">
        {{ t(hasOpenAIQuotaObservation
          ? 'admin.accounts.usageWindow.quotaRefreshFailedCached'
          : 'admin.accounts.usageWindow.quotaRefreshFailedUnknown') }}
        <span v-if="error">{{ error }}</span>
      </div>
      <TodayStatsBadges :stats="todayStats" :loading="todayStatsLoading" />
      <UsageProgressBar
        v-if="hasOpenAIUsageFallback && usageInfo?.five_hour"
        :label="codexQuotaWindowLabel(account.extra?.codex_5h_window_minutes, '5h')"
        :utilization="usageInfo.five_hour.utilization"
        :utilization-unknown="usageInfo.five_hour.utilization_unknown"
        :quota-source="resolveWindowQuotaSource(usageInfo.five_hour, 'newapi_5h')"
        :window-stats-label="usesLocalUsageWindows(account) ? t('admin.accounts.usageWindow.rollingStats', { window: '5h' }) : undefined"
        :resets-at="usageInfo.five_hour.resets_at"
        :window-stats="usageInfo.five_hour.window_stats"
        :show-now-when-idle="showNowWhenIdleForWindow(usageInfo.five_hour)"
        color="indigo"
      />
      <UsageProgressBar
        v-if="hasOpenAIUsageFallback && usageInfo?.seven_day"
        :label="codexQuotaWindowLabel(account.extra?.codex_7d_window_minutes, '7d')"
        :estimated-total-cost="sevenDayEstimatedTotalCost"
        :utilization="usageInfo.seven_day.utilization"
        :utilization-unknown="usageInfo.seven_day.utilization_unknown"
        :quota-source="resolveWindowQuotaSource(usageInfo.seven_day, 'newapi_7d', 'newapi_weekly')"
        :window-stats-label="usesLocalUsageWindows(account) ? t('admin.accounts.usageWindow.rollingStats', { window: '7d' }) : undefined"
        :resets-at="usageInfo.seven_day.resets_at"
        :window-stats="usageInfo.seven_day.window_stats"
        :show-now-when-idle="showNowWhenIdleForWindow(usageInfo.seven_day)"
        color="emerald"
      />
      <div v-if="isOpenAIOAuth && hasOpenAIQuotaObservation" class="text-[10px] text-gray-500 dark:text-gray-400">
        {{ t('admin.accounts.usageWindow.quotaObservedAt') }}
        <time v-if="usageInfo?.updated_at" :datetime="usageInfo.updated_at">{{ formatDateTime(usageInfo.updated_at) }}</time>
        <span v-else>{{ t('admin.accounts.usageWindow.quotaObservationUnknown') }}</span>
      </div>
      <div v-for="windowQuota in windowQuotas" :key="windowQuota.key" data-testid="window-quota">
        <div
          v-if="windowQuota.key.includes(':')"
          class="max-w-[180px] truncate text-[10px] text-gray-500 dark:text-gray-400"
          :title="windowQuota.label"
        >
          {{ windowQuota.label }}
        </div>
        <UsageProgressBar
          :label="windowQuota.window || '1mo'"
          :utilization="windowQuota.utilization ?? 0"
          :utilization-unknown="windowQuota.utilization == null"
          :quota-source="windowQuota.source"
          :resets-at="windowQuota.resets_at"
          color="amber"
        />
      </div>
      <UpstreamQuotaSummary
        :quota="usageInfo?.upstream_quota"
        :hidden-dimension-keys="upstreamQuotaWindowDimensionKeys"
      />
      <GrokQuotaProbeCell
        v-if="account.platform === 'grok' && account.type === 'oauth'"
        :account="account"
        :usage="usageInfo"
        :active-usage-loader="activeUsageLoader"
      />
      <div v-if="!hasOpenAIUsageFallback && loading" class="space-y-1.5">
        <div class="flex items-center gap-1">
          <div class="h-3 w-[32px] animate-pulse rounded bg-gray-200 dark:bg-gray-700"></div>
          <div class="h-1.5 w-8 animate-pulse rounded-full bg-gray-200 dark:bg-gray-700"></div>
          <div class="h-3 w-[32px] animate-pulse rounded bg-gray-200 dark:bg-gray-700"></div>
        </div>
        <div class="flex items-center gap-1">
          <div class="h-3 w-[32px] animate-pulse rounded bg-gray-200 dark:bg-gray-700"></div>
          <div class="h-1.5 w-8 animate-pulse rounded-full bg-gray-200 dark:bg-gray-700"></div>
          <div class="h-3 w-[32px] animate-pulse rounded bg-gray-200 dark:bg-gray-700"></div>
        </div>
      </div>
      <div v-else-if="!hasOpenAIUsageFallback" class="text-xs text-gray-400">-</div>
      <div v-if="error && !isOpenAIOAuth" role="alert" class="text-xs text-red-500">{{ error }}</div>
      <OpenAIQuotaResetCell
        v-if="hasOpenAIUsageFallback || !loading"
        :account="account"
        @account-updated="onAccountUpdated"
        @quota-updated="refreshQuotaUsage"
      >
        <template #pre-actions>
          <button
            type="button"
            class="inline-flex items-center gap-0.5 rounded px-1.5 py-0.5 text-[10px] font-medium text-blue-600 hover:bg-blue-50 dark:text-blue-400 dark:hover:bg-blue-900/30 transition-colors disabled:cursor-not-allowed disabled:opacity-50"
            :disabled="activeQueryLoading || loading"
            @click="loadActiveUsage"
          >
            <svg
              class="h-2.5 w-2.5"
              :class="{ 'animate-spin': activeQueryLoading || loading }"
              fill="none"
              stroke="currentColor"
              viewBox="0 0 24 24"
            >
              <path
                stroke-linecap="round"
                stroke-linejoin="round"
                stroke-width="2"
                d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15"
              />
            </svg>
            {{ t('admin.accounts.usageWindow.activeQuery') }}
          </button>
        </template>
      </OpenAIQuotaResetCell>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Account } from '@/types'
import UsageProgressBar from '../UsageProgressBar.vue'
import OpenAIQuotaResetCell from '../OpenAIQuotaResetCell.vue'
import GrokQuotaProbeCell from '../GrokQuotaProbeCell.vue'
import UpstreamQuotaSummary from './UpstreamQuotaSummary.vue'
import TodayStatsBadges from './TodayStatsBadges.vue'
import {
  accountUsageCellPropDefaults,
  type AccountUsageCellProps
} from '../accountUsageCellProps'
import { estimateWindowTotalCost, useAccountUsageFetch } from './useAccountUsageFetch'
import { formatDateTime } from '@/utils/format'
import { usesLocalUsageWindows } from '@/utils/accountUsageBatch.tk'
import { codexQuotaWindowLabel } from '@/constants/codexRateLimitWindows.tk'

const props = withDefaults(defineProps<AccountUsageCellProps>(), accountUsageCellPropDefaults)
const emit = defineEmits<{ 'account-updated': [account: Account] }>()

const { t } = useI18n()
const rootRef = ref<HTMLElement | null>(null)
const upstreamQuotaWindowDimensionKeys = computed(() => [
  'openai_codex_7d',
  // NewAPI weekly exhaustion is mirrored onto the 7d progress bar; hide the
  // duplicate UpstreamQuota chip so the cell stays one composition.
  'newapi_weekly',
  'newapi_7d',
  'newapi_5h',
  ...windowQuotas.value.map(dimension => dimension.key),
])

const { loading, activeQueryLoading, error, usageInfo, loadUsage, loadActiveUsage, acknowledgeAccountUpdate } = useAccountUsageFetch(
  props,
  rootRef,
  { enableOpenAIRefreshKeyWatch: true }
)

const windowQuotas = computed(() => (usageInfo.value?.upstream_quota?.dimensions ?? []).filter(
  dimension => dimension.key === 'newapi_monthly' || /^newapi_(monthly|weekly|5h|7d):/.test(dimension.key)
))

function refreshQuotaUsage() {
  return loadUsage({ source: 'passive', bypassCache: true })
}

function onAccountUpdated(account: Account) {
  acknowledgeAccountUpdate(account)
  void refreshQuotaUsage()
  emit('account-updated', account)
}

const isOpenAIOAuth = computed(() => props.account.platform === 'openai' && props.account.type === 'oauth')
const hasOpenAIQuotaObservation = computed(() =>
  [usageInfo.value?.five_hour, usageInfo.value?.seven_day].some(window => window && !window.utilization_unknown)
)

const hasOpenAIUsageFallback = computed(() => {
  return !!usageInfo.value?.five_hour || !!usageInfo.value?.seven_day
})

const sevenDayEstimatedTotalCost = computed(() => isOpenAIOAuth.value ? estimateWindowTotalCost(usageInfo.value?.seven_day) : null)

function resolveWindowQuotaSource(
  progress: { source?: string | null } | null | undefined,
  ...dimensionKeys: string[]
): string | undefined {
  if (progress?.source) {
    return progress.source
  }
  const dims = usageInfo.value?.upstream_quota?.dimensions ?? []
  for (const key of dimensionKeys) {
    const found = dims.find(dim => dim.key === key && dim.source)
    if (found?.source) {
      return found.source
    }
  }
  return undefined
}

/** Upstream codex % missing/stale but local rolling window stats show activity — don't show「现在」. */
function showNowWhenIdleForWindow(
  progress: { utilization?: number; resets_at?: string | null; window_stats?: { requests?: number; tokens?: number } | null } | null | undefined
): boolean {
  if (!progress) return true
  const ws = progress.window_stats
  const hasLocalActivity = !!(ws && ((ws.requests ?? 0) > 0 || (ws.tokens ?? 0) > 0))
  if (progress.utilization != null && progress.utilization <= 0 && hasLocalActivity && !progress.resets_at) {
    return false
  }
  return true
}
</script>
