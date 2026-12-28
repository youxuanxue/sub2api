<template>
  <!-- 2C (02): Dark Obsidian 4-Cell Monospace Telemetry Strip -->
  <div
    v-if="vcSkinId === '02'"
    class="grid grid-cols-2 divide-x divide-cyan-500/20 overflow-hidden rounded-xl border border-[#144350] bg-[#06161d] text-cyan-50 shadow-[0_12px_28px_rgba(6,22,29,0.18)] lg:grid-cols-4"
  >
    <div class="px-5 py-3.5">
      <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('usage.totalRequests') }}</p>
      <p class="mt-1 font-mono text-2xl font-bold text-white tabular-nums">{{ stats?.total_requests?.toLocaleString() || '0' }}</p>
      <p class="font-mono text-[10px] text-cyan-200/55">{{ t('usage.inSelectedRange') }}</p>
    </div>
    <div class="px-5 py-3.5">
      <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('usage.totalTokens') }}</p>
      <p class="mt-1 font-mono text-2xl font-bold text-cyan-300 tabular-nums">{{ formatTokens(stats?.total_tokens || 0) }}</p>
      <p class="font-mono text-[10px] text-cyan-200/60">IN {{ formatTokens(stats?.total_input_tokens || 0) }} · OUT {{ formatTokens(stats?.total_output_tokens || 0) }}</p>
    </div>
    <div class="px-5 py-3.5">
      <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('usage.totalCost') }}</p>
      <p class="mt-1 font-mono text-2xl font-bold text-emerald-300 tabular-nums">${{ formatMoney(stats?.total_actual_cost || 0) }}</p>
      <p v-if="showStandardCost" class="font-mono text-[10px] text-cyan-200/55">STD ${{ formatMoney(stats?.total_cost || 0) }}</p>
    </div>
    <div class="px-5 py-3.5">
      <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('usage.avgGatewayLatency') }}</p>
      <p class="mt-1 font-mono text-2xl font-bold text-amber-300 tabular-nums">{{ formatDuration(stats?.average_gateway_latency_ms || 0) }}</p>
      <p class="font-mono text-[10px] text-cyan-200/55">p50 gateway transit</p>
    </div>
  </div>

  <!-- 3C (03): Enterprise Sapphire-Gold Top-Ruled Full-Grid Metering Strip -->
  <div
    v-else-if="vcSkinId === '03'"
    class="overflow-hidden rounded-[6px] border border-[#b9cbe8] border-t-[3px] border-t-[#1d4ed8] bg-white shadow-sm"
  >
    <div class="grid grid-cols-2 divide-x divide-y divide-[#d5e0f2] lg:grid-cols-4 lg:divide-y-0">
      <div class="px-4 py-3">
        <p class="text-[11px] font-medium text-[#5b6f94]">{{ t('usage.totalRequests') }}</p>
        <p class="mt-1 font-mono text-xl font-bold text-[#0b2254] tabular-nums">{{ stats?.total_requests?.toLocaleString() || '0' }}</p>
        <p class="text-[11px] text-[#64748b]">{{ t('usage.inSelectedRange') }}</p>
      </div>
      <div class="px-4 py-3">
        <p class="text-[11px] font-medium text-[#5b6f94]">{{ t('usage.totalTokens') }}</p>
        <p class="mt-1 font-mono text-xl font-bold text-[#1d4ed8] tabular-nums">{{ formatTokens(stats?.total_tokens || 0) }}</p>
        <p class="text-[11px] text-[#64748b]">输入 {{ formatTokens(stats?.total_input_tokens || 0) }} / 输出 {{ formatTokens(stats?.total_output_tokens || 0) }}</p>
      </div>
      <div class="px-4 py-3">
        <p class="text-[11px] font-medium text-[#5b6f94]">{{ t('usage.totalCost') }}</p>
        <p class="mt-1 font-mono text-xl font-bold text-emerald-700 tabular-nums">${{ formatMoney(stats?.total_actual_cost || 0) }}</p>
        <p v-if="showStandardCost" class="text-[11px] text-[#64748b]">标准 ${{ formatMoney(stats?.total_cost || 0) }}</p>
      </div>
      <div class="px-4 py-3">
        <p class="text-[11px] font-medium text-[#5b6f94]">{{ t('usage.avgGatewayLatency') }}</p>
        <p class="mt-1 font-mono text-xl font-bold text-[#0b2254] tabular-nums">{{ formatDuration(stats?.average_gateway_latency_ms || 0) }}</p>
        <p class="text-[11px] text-[#64748b]">网关平均耗时</p>
      </div>
    </div>
  </div>

  <!-- 1C (04): Pastel Floating Pills & Default Upstream -->
  <div v-else class="grid grid-cols-2 gap-4 lg:grid-cols-4">
    <div class="card p-4 flex items-center gap-3">
      <div class="rounded-lg bg-blue-100 p-2 dark:bg-blue-900/30 text-blue-600">
        <Icon name="document" size="md" />
      </div>
      <div>
        <p class="text-xs font-medium text-gray-500">{{ t('usage.totalRequests') }}</p>
        <p class="text-xl font-bold">{{ stats?.total_requests?.toLocaleString() || '0' }}</p>
        <p class="text-xs text-gray-400">{{ t('usage.inSelectedRange') }}</p>
      </div>
    </div>
    <div class="card p-4 flex items-center gap-3">
      <div class="rounded-lg bg-amber-100 p-2 dark:bg-amber-900/30 text-amber-600"><svg class="h-5 w-5" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="m21 7.5-9-5.25L3 7.5m18 0-9 5.25m9-5.25v9l-9 5.25M3 7.5l9 5.25M3 7.5v9l9 5.25m0-9v9" /></svg></div>
      <div>
        <p class="text-xs font-medium text-gray-500">{{ t('usage.totalTokens') }}</p>
        <p class="text-xl font-bold">{{ formatTokens(stats?.total_tokens || 0) }}</p>
        <p class="flex flex-wrap items-center gap-x-1 text-xs text-gray-500">
          <span>{{ t('usage.in') }}: {{ formatTokens(stats?.total_input_tokens || 0) }}</span>
          <span>/</span>
          <span>{{ t('usage.out') }}: {{ formatTokens(stats?.total_output_tokens || 0) }}</span>
          <span>/</span>
          <HelpTooltip width-class="w-56">
            <template #trigger>
              <span class="inline-flex cursor-help items-center gap-0.5">
                <span>{{ cacheLabel() }}: {{ formatTokens(stats?.total_cache_tokens || 0) }}</span>
                <svg
                  class="h-3.5 w-3.5 text-gray-400"
                  fill="none"
                  stroke="currentColor"
                  viewBox="0 0 24 24"
                >
                  <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    stroke-width="2"
                    d="M13 16h-1v-4h-1m1-4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z"
                  />
                </svg>
              </span>
            </template>
            <span class="mb-2 block font-medium">{{ cacheDetailLabel() }}</span>
            <span class="flex items-center justify-between gap-3 text-gray-300">
              <span>{{ t('usage.cacheCreationTokensLabel') }}</span>
              <span class="tabular-nums">
                {{ formatTokens(stats?.total_cache_creation_tokens || 0) }}
              </span>
            </span>
            <span class="mt-1 flex items-center justify-between gap-3 text-gray-300">
              <span>{{ t('usage.cacheReadTokensLabel') }}</span>
              <span class="tabular-nums">
                {{ formatTokens(stats?.total_cache_read_tokens || 0) }}
              </span>
            </span>
          </HelpTooltip>
        </p>
      </div>
    </div>
    <div class="card p-4 flex items-center gap-3">
      <div class="rounded-lg bg-green-100 p-2 dark:bg-green-900/30 text-green-600">
        <Icon name="dollar" size="md" />
      </div>
      <div class="min-w-0 flex-1">
        <p class="text-xs font-medium text-gray-500">{{ t('usage.totalCost') }}</p>
        <p class="text-xl font-bold text-green-600">
          ${{ formatMoney(stats?.total_actual_cost || 0) }}
        </p>
        <p v-if="(showAccountCost && totalAccountCost != null) || showStandardCost" class="text-xs text-gray-400">
          <template v-if="showAccountCost && totalAccountCost != null">
            <span class="text-orange-500">{{ t('usage.accountCost') }} ${{ formatMoney(totalAccountCost) }}</span>
            <span v-if="showStandardCost"> · </span>
          </template>
          <span v-if="showStandardCost">
            {{ t('usage.standardCost') }}
            <span :class="{ 'line-through': strikeStandardCost }">${{ formatMoney(stats?.total_cost || 0) }}</span>
          </span>
        </p>
      </div>
    </div>
    <div class="card p-4 flex items-center gap-3">
      <div class="rounded-lg bg-purple-100 p-2 dark:bg-purple-900/30 text-purple-600">
        <Icon name="clock" size="md" />
      </div>
      <div><p class="text-xs font-medium text-gray-500">{{ t('usage.avgGatewayLatency') }}</p><p class="text-xl font-bold">{{ formatDuration(stats?.average_gateway_latency_ms || 0) }}</p></div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AdminUsageStatsResponse } from '@/api/admin/usage'
import type { UsageStatsResponse } from '@/types'
import Icon from '@/components/icons/Icon.vue'
import HelpTooltip from '@/components/common/HelpTooltip.vue'

const props = withDefaults(defineProps<{
  stats: (AdminUsageStatsResponse | UsageStatsResponse) | null
  showAccountCost?: boolean
  showStandardCost?: boolean
  strikeStandardCost?: boolean
}>(), {
  showAccountCost: true,
  showStandardCost: true,
  strikeStandardCost: false,
})

import { useVcSkinId } from '@/utils/vcSkin.tk'

const vcSkinId = useVcSkinId()
const { t } = useI18n()

const totalAccountCost = computed(() => {
  const stats = props.stats as (AdminUsageStatsResponse & { total_account_cost?: number }) | null
  return stats?.total_account_cost ?? null
})
const showAccountCost = computed(() => props.showAccountCost)
const showStandardCost = computed(() => props.showStandardCost)
const strikeStandardCost = computed(() => props.strikeStandardCost)

const formatMoney = (value: number) =>
  vcSkinId.value ? value.toFixed(2) : value.toFixed(4)

const formatDuration = (ms: number) =>
  ms < 1000 ? `${ms.toFixed(0)}ms` : `${(ms / 1000).toFixed(2)}s`

const formatTokens = (value: number) => {
  if (value >= 1e9) return (value / 1e9).toFixed(2) + 'B'
  if (value >= 1e6) return (value / 1e6).toFixed(2) + 'M'
  if (value >= 1e3) return (value / 1e3).toFixed(2) + 'K'
  return value.toLocaleString()
}

const cacheLabel = () => t('usage.cacheTotal')
const cacheDetailLabel = () => t('usage.cacheBreakdown')
</script>
