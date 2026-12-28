<template>
  <!-- Row 1: Single-Row 8 Compact Core & Token KPIs -->
  <div
    class="grid grid-cols-2 gap-2 sm:grid-cols-4"
    :class="isSimple ? 'lg:grid-cols-7' : 'lg:grid-cols-8'"
  >
    <!-- Balance (Primary Hero Metric) -->
    <div v-if="!isSimple" class="card tk-hero-stat-card flex min-w-0 flex-col justify-between p-2.5">
      <div class="flex items-center justify-between gap-1.5">
        <p class="truncate text-[11px] font-medium text-gray-500 dark:text-gray-400">{{ t('dashboard.balance') }}</p>
        <div class="tk-hero-stat-icon flex h-6 w-6 shrink-0 items-center justify-center rounded-md bg-primary-50 text-primary-600 dark:bg-primary-900/30 dark:text-primary-400">
          <svg class="h-3.5 w-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M2.25 18.75a60.07 60.07 0 0115.797 2.101c.727.198 1.453-.342 1.453-1.096V18.75M3.75 4.5v.75A.75.75 0 013 6h-.75m0 0v-.375c0-.621.504-1.125 1.125-1.125H20.25M2.25 6v9m18-10.5v.75c0 .414.336.75.75.75h.75m-1.5-1.5h.375c.621 0 1.125.504 1.125 1.125v9.75c0 .621-.504 1.125-1.125 1.125h-.375m1.5-1.5H21a.75.75 0 00-.75.75v.75m0 0H3.75m0 0h-.375a1.125 1.125 0 01-1.125-1.125V15m1.5 1.5v-.75A.75.75 0 003 15h-.75M15 10.5a3 3 0 11-6 0 3 3 0 016 0zm3 0h.008v.008H18V10.5zm-12 0h.008v.008H6V10.5z" />
          </svg>
        </div>
      </div>
      <p class="mt-1 truncate text-base font-bold tabular-nums text-primary-700 tk-primary-ink dark:text-primary-300 xl:text-lg">${{ formatBalance(balance) }}</p>
      <p class="mt-0.5 truncate text-[10.5px] text-gray-500 dark:text-gray-400">{{ t('common.available') }}</p>
    </div>

    <!-- API Keys -->
    <div class="card flex min-w-0 flex-col justify-between p-2.5">
      <div class="flex items-center justify-between gap-1.5">
        <p class="truncate text-[11px] font-medium text-gray-500 dark:text-gray-400">{{ t('dashboard.apiKeys') }}</p>
        <div class="tk-stat-icon-neutral flex h-6 w-6 shrink-0 items-center justify-center rounded-md bg-gray-100 text-gray-600 dark:bg-dark-700/70 dark:text-gray-300">
          <Icon name="key" size="xs" class="text-current" :stroke-width="2" />
        </div>
      </div>
      <p class="mt-1 truncate text-base font-bold tabular-nums text-gray-900 dark:text-white xl:text-lg">{{ stats?.total_api_keys || 0 }}</p>
      <p class="mt-0.5 truncate text-[10.5px] tabular-nums text-gray-600 dark:text-gray-300">{{ stats?.active_api_keys || 0 }} {{ t('common.active') }}</p>
    </div>

    <!-- Today Requests -->
    <div class="card flex min-w-0 flex-col justify-between p-2.5">
      <div class="flex items-center justify-between gap-1.5">
        <p class="truncate text-[11px] font-medium text-gray-500 dark:text-gray-400">{{ t('dashboard.todayRequests') }}</p>
        <div class="tk-stat-icon-neutral flex h-6 w-6 shrink-0 items-center justify-center rounded-md bg-gray-100 text-gray-600 dark:bg-dark-700/70 dark:text-gray-300">
          <Icon name="chart" size="xs" class="text-current" :stroke-width="2" />
        </div>
      </div>
      <p class="mt-1 truncate text-base font-bold tabular-nums text-gray-900 dark:text-white xl:text-lg">{{ stats?.today_requests || 0 }}</p>
      <p class="mt-0.5 truncate text-[10.5px] tabular-nums text-gray-500 dark:text-gray-400">{{ t('common.total') }}: {{ formatNumber(stats?.total_requests || 0) }}</p>
    </div>

    <!-- Today Cost -->
    <div class="card flex min-w-0 flex-col justify-between p-2.5">
      <div class="flex items-center justify-between gap-1.5">
        <p class="truncate text-[11px] font-medium text-gray-500 dark:text-gray-400">{{ t('dashboard.todayCost') }}</p>
        <div class="tk-stat-icon-neutral flex h-6 w-6 shrink-0 items-center justify-center rounded-md bg-gray-100 text-gray-600 dark:bg-dark-700/70 dark:text-gray-300">
          <Icon name="dollar" size="xs" class="text-current" :stroke-width="2" />
        </div>
      </div>
      <p class="mt-1 truncate text-base font-bold tabular-nums text-gray-900 dark:text-white xl:text-lg">
        <span class="text-gray-900 dark:text-white" :title="t('dashboard.actual')">${{ formatCost(stats?.today_actual_cost || 0) }}</span>
      </p>
      <p class="mt-0.5 truncate text-[10.5px] tabular-nums">
        <span class="text-gray-500 dark:text-gray-400">{{ t('common.total') }}: </span>
        <span class="font-medium text-gray-700 dark:text-gray-300" :title="t('dashboard.actual')">${{ formatCost(stats?.total_actual_cost || 0) }}</span>
      </p>
    </div>

    <!-- Today Tokens -->
    <div class="card flex min-w-0 flex-col justify-between p-2.5">
      <div class="flex items-center justify-between gap-1.5">
        <p class="truncate text-[11px] font-medium text-gray-500 dark:text-gray-400">{{ t('dashboard.todayTokens') }}</p>
        <div class="tk-stat-icon-neutral flex h-6 w-6 shrink-0 items-center justify-center rounded-md bg-gray-100 text-gray-600 dark:bg-dark-700/70 dark:text-gray-300">
          <Icon name="cube" size="xs" class="text-current" :stroke-width="2" />
        </div>
      </div>
      <p class="mt-1 truncate text-base font-bold tabular-nums text-gray-900 dark:text-white xl:text-lg">{{ formatTokens(stats?.today_tokens || 0) }}</p>
      <p
        class="mt-0.5 truncate text-[10.5px] tabular-nums text-gray-500 dark:text-gray-400"
        :title="`${t('dashboard.input')}: ${formatTokens(stats?.today_input_tokens || 0)} / ${t('dashboard.output')}: ${formatTokens(stats?.today_output_tokens || 0)} / ${t('dashboard.cache')}: ${formatTokens((stats?.today_cache_creation_tokens || 0) + (stats?.today_cache_read_tokens || 0))}`"
      >{{ t('dashboard.input') }}: {{ formatTokens(stats?.today_input_tokens || 0) }} / {{ t('dashboard.output') }}: {{ formatTokens(stats?.today_output_tokens || 0) }} / {{ t('dashboard.cache') }}: {{ formatTokens((stats?.today_cache_creation_tokens || 0) + (stats?.today_cache_read_tokens || 0)) }}</p>
    </div>

    <!-- Total Tokens -->
    <div class="card flex min-w-0 flex-col justify-between p-2.5">
      <div class="flex items-center justify-between gap-1.5">
        <p class="truncate text-[11px] font-medium text-gray-500 dark:text-gray-400">{{ t('dashboard.totalTokens') }}</p>
        <div class="tk-stat-icon-neutral flex h-6 w-6 shrink-0 items-center justify-center rounded-md bg-gray-100 text-gray-600 dark:bg-dark-700/70 dark:text-gray-300">
          <Icon name="database" size="xs" class="text-current" :stroke-width="2" />
        </div>
      </div>
      <p class="mt-1 truncate text-base font-bold tabular-nums text-gray-900 dark:text-white xl:text-lg">{{ formatTokens(stats?.total_tokens || 0) }}</p>
      <p
        class="mt-0.5 truncate text-[10.5px] tabular-nums text-gray-500 dark:text-gray-400"
        :title="`${t('dashboard.input')}: ${formatTokens(stats?.total_input_tokens || 0)} / ${t('dashboard.output')}: ${formatTokens(stats?.total_output_tokens || 0)} / ${t('dashboard.cache')}: ${formatTokens((stats?.total_cache_creation_tokens || 0) + (stats?.total_cache_read_tokens || 0))}`"
      >{{ t('dashboard.input') }}: {{ formatTokens(stats?.total_input_tokens || 0) }} / {{ t('dashboard.output') }}: {{ formatTokens(stats?.total_output_tokens || 0) }} / {{ t('dashboard.cache') }}: {{ formatTokens((stats?.total_cache_creation_tokens || 0) + (stats?.total_cache_read_tokens || 0)) }}</p>
    </div>

    <!-- Performance (RPM/TPM) -->
    <div class="card flex min-w-0 flex-col justify-between p-2.5">
      <div class="flex items-center justify-between gap-1.5">
        <p class="truncate text-[11px] font-medium text-gray-500 dark:text-gray-400">{{ t('dashboard.performance') }}</p>
        <div class="tk-stat-icon-neutral flex h-6 w-6 shrink-0 items-center justify-center rounded-md bg-gray-100 text-gray-600 dark:bg-dark-700/70 dark:text-gray-300">
          <Icon name="bolt" size="xs" class="text-current" :stroke-width="2" />
        </div>
      </div>
      <p class="mt-1 truncate text-base font-bold tabular-nums text-gray-900 dark:text-white xl:text-lg">{{ formatTokens(stats?.rpm || 0) }} <span class="text-[10px] font-normal text-gray-500 dark:text-gray-400">RPM</span></p>
      <p class="mt-0.5 truncate text-[10.5px] font-semibold tabular-nums text-gray-700 dark:text-gray-300">{{ formatTokens(stats?.tpm || 0) }} <span class="font-normal text-gray-500 dark:text-gray-400">TPM</span></p>
    </div>

    <!-- Gateway Latency -->
    <div class="card flex min-w-0 flex-col justify-between p-2.5">
      <div class="flex items-center justify-between gap-1.5">
        <p class="truncate text-[11px] font-medium text-gray-500 dark:text-gray-400" :title="t('dashboard.avgGatewayLatency')">{{ t('dashboard.avgGatewayLatency') }}</p>
        <div class="tk-stat-icon-neutral flex h-6 w-6 shrink-0 items-center justify-center rounded-md bg-gray-100 text-gray-600 dark:bg-dark-700/70 dark:text-gray-300">
          <Icon name="clock" size="xs" class="text-current" :stroke-width="2" />
        </div>
      </div>
      <p class="mt-1 truncate text-base font-bold tabular-nums text-gray-900 dark:text-white xl:text-lg">{{ formatDuration(stats?.average_gateway_latency_ms || 0) }}</p>
      <p class="mt-0.5 truncate text-[10.5px] text-gray-500 dark:text-gray-400" :title="t('dashboard.gatewayAverageTime')">{{ t('dashboard.gatewayAverageTime') }}</p>
    </div>
  </div>

  <PlatformUsageCards
    v-if="!isSimple"
    :by-platform="stats?.by_platform"
    :total-actual-cost="stats?.total_actual_cost ?? 0"
    :today-actual-cost="stats?.today_actual_cost ?? 0"
    :platform-quotas="platformQuotas"
  />
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import PlatformUsageCards from '@/components/user/PlatformUsageCards.vue'
import type { UserDashboardStats as UserStatsType } from '@/api/usage'
import type { PlatformQuotaItem } from '@/types'

defineProps<{
  stats: UserStatsType
  balance: number
  isSimple: boolean
  platformQuotas?: PlatformQuotaItem[] | null
}>()
const { t } = useI18n()

const formatBalance = (b: number) =>
  new Intl.NumberFormat('en-US', {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2
  }).format(b)

const formatNumber = (n: number) => n.toLocaleString()
const formatCost = (c: number) => (Number.isFinite(c) ? c : 0).toFixed(2)
const formatTokens = (t: number) => {
  if (t >= 1_000_000) return `${(t / 1_000_000).toFixed(1)}M`
  if (t >= 1000) return `${(t / 1000).toFixed(1)}K`
  return t.toString()
}
const formatDuration = (ms: number) => ms >= 1000 ? `${(ms / 1000).toFixed(2)}s` : `${ms.toFixed(0)}ms`
</script>
