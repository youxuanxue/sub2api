<template>
  <div
    v-if="cards.length > 0"
    class="card p-3.5"
    data-testid="platform-usage-breakdown"
  >
    <div class="mb-2.5 flex flex-wrap items-center justify-between gap-2">
      <div class="flex items-center gap-2">
        <h3 class="text-xs font-semibold text-gray-900 dark:text-white">
          {{ isModelFamilyView ? modelFamilyHeading : t('dashboard.platformBreakdown') }}
        </h3>
        <div
          v-if="hasModelFamilyData"
          class="inline-flex items-center rounded-md border border-gray-200 bg-gray-50 p-0.5 text-[11px] dark:border-dark-600 dark:bg-dark-800"
          role="tablist"
          data-testid="platform-breakdown-mode-toggle"
        >
          <button
            type="button"
            role="tab"
            :aria-selected="isModelFamilyView"
            data-testid="mode-model-family"
            class="rounded px-2 py-0.5 font-medium transition-colors"
            :class="isModelFamilyView ? 'bg-white text-gray-900 shadow-xs dark:bg-dark-600 dark:text-white' : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
            @click="viewMode = 'model_family'"
          >
            {{ isZhLocale ? '按模型类别' : 'By Model Family' }}
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="!isModelFamilyView"
            data-testid="mode-platform"
            class="rounded px-2 py-0.5 font-medium transition-colors"
            :class="!isModelFamilyView ? 'bg-white text-gray-900 shadow-xs dark:bg-dark-600 dark:text-white' : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
            @click="viewMode = 'platform'"
          >
            {{ isZhLocale ? '按接入平台' : 'By Platform' }}
          </button>
        </div>
      </div>
      <span class="text-[11px] text-gray-500 dark:text-gray-400">
        {{ countLabel }}
      </span>
    </div>
    <div
      class="grid grid-cols-2 gap-2 sm:grid-cols-4"
      :class="desktopGridColsClass"
    >
      <div
        v-for="item in cards"
        :key="item.platform"
        data-testid="platform-card"
        :data-platform="item.platform"
        :class="[
          'min-w-0 rounded-lg border p-2',
          item.isOther
            ? 'border-dashed border-gray-300 bg-gray-50 dark:border-dark-500 dark:bg-dark-700/30'
            : 'border-gray-200 dark:border-dark-600'
        ]"
      >
        <div class="flex items-center justify-between gap-1">
          <span
            class="min-w-0 truncate text-xs font-semibold text-gray-900 dark:text-white"
            :title="cardLabel(item)"
          >
            {{ cardLabel(item) }}
          </span>
          <span
            class="shrink-0 font-mono font-semibold tabular-nums text-gray-900 tk-primary-ink dark:text-gray-100"
            :class="cards.length >= 7 ? 'text-[11px]' : 'text-xs'"
            :title="t('dashboard.actual')"
          >
            ${{ formatCost(item.total_actual_cost) }}
          </span>
        </div>
        <div class="mt-1.5 space-y-0.5 text-[11px]">
          <div class="flex items-center justify-between gap-1">
            <span class="truncate text-gray-500 dark:text-gray-400">{{ t('dashboard.todayCost') }}</span>
            <span class="shrink-0 font-mono tabular-nums text-gray-900 dark:text-white">${{ formatCost(item.today_actual_cost) }}</span>
          </div>
          <div class="flex items-center justify-between gap-1">
            <span class="truncate text-gray-500 dark:text-gray-400">{{ t('dashboard.requests') }}</span>
            <span class="shrink-0 font-mono tabular-nums text-gray-700 dark:text-gray-300">
              {{ item.total_requests > 0 ? formatNumber(item.total_requests) : '-' }}
            </span>
          </div>
          <div class="flex items-center justify-between gap-1">
            <span class="truncate text-gray-500 dark:text-gray-400">{{ t('dashboard.tokens') }}</span>
            <span class="shrink-0 font-mono tabular-nums text-gray-700 dark:text-gray-300">
              {{ item.total_tokens > 0 ? formatTokens(item.total_tokens) : '-' }}
            </span>
          </div>
        </div>

        <div v-if="hasAnyLimit(item.quota) && !item.isOther" class="mt-3 space-y-1.5 border-t border-gray-200 pt-2 dark:border-dark-700">
          <p class="text-[10px] uppercase tracking-wide text-gray-400">
            {{ t('dashboard.platformQuota.title') }}
          </p>
          <template v-for="window in (['daily', 'weekly', 'monthly'] as const)" :key="window">
            <div v-if="quotaVal(item.quota, `${window}_limit_usd`) != null" class="space-y-0.5">
              <template v-if="(quotaVal(item.quota, `${window}_limit_usd`) as number) === 0">
                <div class="flex items-center justify-between text-xs">
                  <span class="text-gray-600 dark:text-gray-300">{{ t(`dashboard.platformQuota.${window}`) }}</span>
                  <span class="font-mono text-red-500">{{ t('dashboard.platformQuota.disabled') }}</span>
                </div>
                <div class="h-1.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700">
                  <div class="h-full w-full rounded-full bg-red-500" />
                </div>
              </template>
              <template v-else>
                <div class="flex items-center justify-between text-xs">
                  <span class="text-gray-600 dark:text-gray-300">{{ t(`dashboard.platformQuota.${window}`) }}</span>
                  <span class="font-mono text-gray-700 dark:text-gray-200">
                    ${{ formatUsd((quotaVal(item.quota, `${window}_usage_usd`) as number) ?? 0) }} /
                    ${{ formatUsd(quotaVal(item.quota, `${window}_limit_usd`) as number) }}
                  </span>
                </div>
                <div class="h-1.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700">
                  <div
                    class="h-full rounded-full transition-all"
                    :class="quotaBarClass(calcPercent((quotaVal(item.quota, `${window}_usage_usd`) as number) ?? 0, quotaVal(item.quota, `${window}_limit_usd`) as number))"
                    :style="{ width: calcPercent((quotaVal(item.quota, `${window}_usage_usd`) as number) ?? 0, quotaVal(item.quota, `${window}_limit_usd`) as number) + '%' }"
                  />
                </div>
                <p v-if="quotaVal(item.quota, `${window}_window_resets_at`)" class="text-[10px] text-gray-400">
                  {{ t('dashboard.platformQuota.resetsAt', { time: formatResetTime(quotaVal(item.quota, `${window}_window_resets_at`) as string) }) }}
                </p>
              </template>
            </div>
          </template>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { PlatformDashboardStats, PlatformQuotaItem } from '@/types'
import {
  PUBLIC_PLATFORM_ORDER,
  getModelFamilyLabel,
  getPublicPlatformLabel,
  normalizePlatformDashboardStats,
  normalizePublicPlatformQuotas,
} from '@/utils/publicPlatforms'

interface PlatformCard extends PlatformDashboardStats {
  isOther?: boolean
  quota?: PlatformQuotaItem
}

const props = defineProps<{
  byPlatform?: PlatformDashboardStats[] | null
  byModelFamily?: PlatformDashboardStats[] | null
  totalActualCost: number
  todayActualCost: number
  platformQuotas?: PlatformQuotaItem[] | null
}>()

const { t, locale } = useI18n()
const isZhLocale = computed(() => String(locale?.value ?? '').toLowerCase().startsWith('zh'))
const hasModelFamilyData = computed(() => (props.byModelFamily?.length ?? 0) > 0)
const viewMode = ref<'model_family' | 'platform'>('model_family')
const isModelFamilyView = computed(() => hasModelFamilyData.value && viewMode.value === 'model_family')
const modelFamilyHeading = computed(() => (isZhLocale.value ? '按模型类别拆分' : 'By Model Family'))
const countLabel = computed(() => {
  const n = cards.value.filter((item) => !item.isOther).length
  if (isModelFamilyView.value) {
    return isZhLocale.value ? `${n} 个模型类别` : `${n} families`
  }
  return t('dashboard.platformCount', { count: n })
})
const publicStats = computed(() => normalizePlatformDashboardStats(props.byPlatform))
const OTHER_THRESHOLD = 0.0001
const MAX_MODEL_FAMILY_PRIMARY_CARDS = 7

function cardLabel(item: PlatformCard): string {
  if (item.isOther) return t('dashboard.platformOther')
  return isModelFamilyView.value
    ? getModelFamilyLabel(item.platform, t('dashboard.platformOther'))
    : getPublicPlatformLabel(item.platform)
}

const modelFamilyCards = computed<PlatformCard[]>(() => {
  const source = (props.byModelFamily ?? []).filter(
    (item) => item.total_actual_cost > 0 || item.today_actual_cost > 0 || item.total_requests > 0
  )
  const sorted = [...source].sort((a, b) => {
    if (a.platform === 'other' && b.platform !== 'other') return 1
    if (b.platform === 'other' && a.platform !== 'other') return -1
    if (b.total_actual_cost !== a.total_actual_cost) return b.total_actual_cost - a.total_actual_cost
    return b.total_requests - a.total_requests
  })
  const primary: PlatformCard[] = []
  let otherBucket: PlatformCard | null = null
  for (const item of sorted) {
    const isTail = item.platform === 'other' || primary.length >= MAX_MODEL_FAMILY_PRIMARY_CARDS
    if (!isTail) {
      primary.push({ ...item })
      continue
    }
    if (!otherBucket) {
      otherBucket = {
        platform: '__other__',
        total_requests: 0,
        total_tokens: 0,
        total_actual_cost: 0,
        today_requests: 0,
        today_tokens: 0,
        today_actual_cost: 0,
        isOther: true,
      }
    }
    otherBucket.total_requests += item.total_requests
    otherBucket.total_tokens += item.total_tokens
    otherBucket.total_actual_cost += item.total_actual_cost
    otherBucket.today_requests += item.today_requests
    otherBucket.today_tokens += item.today_tokens
    otherBucket.today_actual_cost += item.today_actual_cost
  }
  if (otherBucket && (otherBucket.total_actual_cost > OTHER_THRESHOLD || otherBucket.total_requests > 0)) {
    primary.push(otherBucket)
  }
  return primary
})

const cards = computed<PlatformCard[]>(() => {
  if (isModelFamilyView.value) {
    return modelFamilyCards.value
  }
  const stats = new Map(publicStats.value.map((item) => [item.platform, item]))
  const publicQuotas = normalizePublicPlatformQuotas(props.platformQuotas)
    .filter(hasAnyLimit)
  const quotas = new Map<string, PlatformQuotaItem>(publicQuotas.map((item) => [item.platform, item]))
  const platforms = new Set(stats.keys())

  for (const quota of publicQuotas) {
    platforms.add(quota.platform)
  }

  const result = [...platforms].map<PlatformCard>((platform) => {
    const item = stats.get(platform)
    return {
      platform,
      total_requests: item?.total_requests ?? 0,
      total_tokens: item?.total_tokens ?? 0,
      total_actual_cost: item?.total_actual_cost ?? 0,
      today_requests: item?.today_requests ?? 0,
      today_tokens: item?.today_tokens ?? 0,
      today_actual_cost: item?.today_actual_cost ?? 0,
      quota: quotas.get(platform),
    }
  })

  result.sort((a, b) => {
    const ai = PUBLIC_PLATFORM_ORDER.indexOf(a.platform as typeof PUBLIC_PLATFORM_ORDER[number])
    const bi = PUBLIC_PLATFORM_ORDER.indexOf(b.platform as typeof PUBLIC_PLATFORM_ORDER[number])
    if (ai === -1 && bi === -1) return a.platform.localeCompare(b.platform)
    if (ai === -1) return 1
    if (bi === -1) return -1
    return ai - bi
  })

  const sumTotal = result.reduce((sum, item) => sum + item.total_actual_cost, 0)
  const sumToday = result.reduce((sum, item) => sum + item.today_actual_cost, 0)
  const totalDiff = Math.max(0, props.totalActualCost - sumTotal)
  const todayDiff = Math.max(0, props.todayActualCost - sumToday)
  if (totalDiff > OTHER_THRESHOLD || todayDiff > OTHER_THRESHOLD) {
    result.push({
      platform: '__other__',
      total_requests: 0,
      total_tokens: 0,
      total_actual_cost: totalDiff,
      today_requests: 0,
      today_tokens: 0,
      today_actual_cost: todayDiff,
      isOther: true,
    })
  }
  return result
})

const DESKTOP_GRID_COLS: Record<number, string> = {
  1: 'lg:grid-cols-1',
  2: 'lg:grid-cols-2',
  3: 'lg:grid-cols-3',
  4: 'lg:grid-cols-4',
  5: 'lg:grid-cols-5',
  6: 'lg:grid-cols-6',
  7: 'lg:grid-cols-7',
  8: 'lg:grid-cols-8',
  9: 'lg:grid-cols-9',
}

const desktopGridColsClass = computed(() => DESKTOP_GRID_COLS[cards.value.length] ?? 'lg:grid-cols-4')

type QuotaWindow = 'daily' | 'weekly' | 'monthly'
type QuotaField = `${QuotaWindow}_limit_usd` | `${QuotaWindow}_usage_usd` | `${QuotaWindow}_window_resets_at`

function quotaVal(quota: PlatformQuotaItem | undefined, key: QuotaField): PlatformQuotaItem[QuotaField] {
  return quota?.[key]
}

function hasAnyLimit(quota: PlatformQuotaItem | undefined): boolean {
  return !!quota && (
    quota.daily_limit_usd != null ||
    quota.weekly_limit_usd != null ||
    quota.monthly_limit_usd != null
  )
}

function calcPercent(usage: number, limit: number): number {
  if (!limit || limit <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((usage / limit) * 100)))
}

function quotaBarClass(percent: number): string {
  if (percent >= 95) return 'bg-red-500'
  if (percent >= 75) return 'bg-amber-500'
  return 'bg-green-500'
}

const usdFormatter = new Intl.NumberFormat('en-US', {
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

function formatUsd(value: number): string {
  return Number.isFinite(value) ? usdFormatter.format(value) : '0.00'
}

function formatResetTime(iso: string | null | undefined): string {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return iso
  return date.toLocaleString(undefined, {
    month: 'numeric',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

const formatNumber = (value: number) => value.toLocaleString()
const formatCost = (value: number) => (Number.isFinite(value) ? value : 0).toFixed(2)
const formatTokens = (value: number) => {
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1)}M`
  if (value >= 1000) return `${(value / 1000).toFixed(1)}K`
  return value.toString()
}
</script>
