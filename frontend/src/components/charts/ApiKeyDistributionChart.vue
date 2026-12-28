<template>
  <div
    class="card p-4"
    :class="
      skinId === '02'
        ? 'border-t-[3px] border-t-[#00848b]'
        : skinId === '03'
          ? 'tk-vc3-chart-cell'
          : skinId === '04'
            ? 'rounded-[24px] border border-[#e6defc] bg-gradient-to-b from-[#fcfbff] to-white shadow-[0_10px_26px_rgba(91,61,245,0.055)]'
            : ''
    "
  >
    <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
      <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
        {{ t('usage.apiKeyDistribution') }}
      </h3>
      <div
        v-if="showMetricToggle"
        class="inline-flex rounded-lg border border-gray-200 bg-gray-50 p-0.5 dark:border-dark-700 dark:bg-dark-800"
      >
        <button
          type="button"
          class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors"
          :class="metric === 'tokens'
            ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
            : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'"
          @click="emit('update:metric', 'tokens')"
        >
          {{ t('admin.dashboard.metricTokens') }}
        </button>
        <button
          type="button"
          class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors"
          :class="metric === 'actual_cost'
            ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
            : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'"
          @click="emit('update:metric', 'actual_cost')"
        >
          {{ t('admin.dashboard.metricActualCost') }}
        </button>
      </div>
    </div>

    <div v-if="loading" class="flex h-48 items-center justify-center">
      <LoadingSpinner />
    </div>
    <div
      v-else-if="displayApiKeyStats.length > 0 && chartData"
      :class="
        skinId === '04'
          ? 'flex flex-col items-center gap-3'
          : 'flex flex-col items-center gap-4 sm:flex-row sm:gap-5'
      "
    >
      <!-- 3C: Solid Sector Pie -->
      <div
        v-if="skinId === '03'"
        data-testid="chart-solid-pie"
        class="flex w-full shrink-0 flex-col items-center gap-2 sm:w-40"
      >
        <div class="relative h-36 w-36">
          <Doughnut :data="chartData" :options="doughnutOptions" />
        </div>
        <div class="w-full rounded-[4px] border border-[#d5e0f2] bg-[#f4f7fd] px-2 py-1 text-center">
          <p class="font-mono text-[9.5px] font-bold uppercase tracking-[0.08em] text-[#475b7c]">总负荷 · TOP {{ topSharePct }}%</p>
          <p class="font-mono text-xs font-bold tabular-nums text-[#0b2254]">{{ formattedTotal }}</p>
        </div>
      </div>

      <!-- 2C: 180° Semi-Circle Launch-Track Gauge -->
      <div
        v-else-if="skinId === '02'"
        data-testid="chart-semi-gauge"
        class="relative h-32 w-44 shrink-0"
      >
        <Doughnut :data="chartData" :options="doughnutOptions" />
        <div class="pointer-events-none absolute inset-x-0 bottom-2 flex flex-col items-center text-center">
          <span class="font-mono text-[9.5px] font-bold uppercase tracking-[0.12em] text-[#007076]">
            TOP #1 · {{ topSharePct }}%
          </span>
          <span class="font-mono text-sm font-extrabold tabular-nums text-[#0f1f26]">
            {{ formattedTotal }}
          </span>
        </div>
      </div>

      <!-- 1C: Thin Jewel Ring / Default -->
      <div v-else :class="skinId === '04' ? 'relative h-36 w-36 shrink-0' : 'h-48 w-48 shrink-0'">
        <Doughnut :data="chartData" :options="doughnutOptions" />
        <div
          v-if="skinId === '04'"
          data-testid="chart-jewel-ring-total"
          class="pointer-events-none absolute inset-0 flex flex-col items-center justify-center text-center"
        >
          <span class="font-mono text-[9px] font-bold uppercase tracking-[0.14em] text-[#6b6588]">TOTAL</span>
          <span class="font-mono text-sm font-bold tabular-nums text-[#18152e]">{{ formattedTotal }}</span>
        </div>
      </div>

      <div :class="skinId === '04' ? 'max-h-56 w-full min-w-0 overflow-y-auto pr-1' : 'max-h-56 w-full min-w-0 flex-1 overflow-auto'">
        <table class="w-full text-[11px] leading-tight">
          <thead class="sticky top-0 z-10 bg-white/95 text-[10.5px] backdrop-blur-sm dark:bg-dark-800/95">
            <tr class="text-gray-500 dark:text-gray-400">
              <th class="pb-1.5 text-left font-semibold">{{ t('usage.apiKeyFilter') }}</th>
              <th v-if="skinId === '04'" class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">占比</th>
              <th v-if="skinId !== '04'" class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('admin.dashboard.requests') }}</th>
              <th class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('admin.dashboard.tokens') }}</th>
              <th class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('usage.cost') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="(key, idx) in displayApiKeyStats"
              :key="key.api_key_id"
              class="border-t border-gray-100 dark:border-dark-700"
            >
              <td
                :class="['truncate py-1 font-medium text-gray-900 dark:text-white', skinId === '04' ? 'max-w-[165px]' : 'max-w-[175px]']"
                :title="keyLabel(key)"
              >
                <span class="inline-flex max-w-full items-center gap-1.5">
                  <span
                    v-if="skinId"
                    class="h-2 w-2 shrink-0"
                    :class="skinId === '03' ? 'rounded-[2px]' : 'rounded-full'"
                    :style="`background-color: ${activePalette[idx % activePalette.length]};`"
                  />
                  <span class="truncate">{{ keyLabel(key) }}</span>
                </span>
                <div v-if="skinId === '02'" class="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-[#e3f3f5]">
                  <div
                    class="h-full rounded-full"
                    :style="`width: ${Math.max(4, keySharePct(key))}%; background-color: ${activePalette[idx % activePalette.length]};`"
                  />
                </div>
              </td>
              <td v-if="skinId === '04'" class="whitespace-nowrap py-1 pl-1.5 text-right font-mono text-[10.5px] tabular-nums">
                <span class="rounded-full bg-[#f1ecfe] px-1.5 py-0.5 font-semibold text-[#5b3df5]">{{ keySharePct(key).toFixed(0) }}%</span>
              </td>
              <td v-if="skinId !== '04'" class="whitespace-nowrap py-1 pl-1.5 text-right tabular-nums text-slate-600 dark:text-gray-400">
                {{ formatNumber(key.requests) }}
              </td>
              <td class="whitespace-nowrap py-1 pl-1.5 text-right tabular-nums text-slate-600 dark:text-gray-400">
                {{ formatTokens(key.total_tokens) }}
              </td>
              <td :class="['whitespace-nowrap py-1 pl-1.5 text-right tabular-nums', actualCostClass]">
                ${{ formatCost(key.actual_cost) }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>
    <div
      v-else
      class="flex h-48 items-center justify-center text-sm text-gray-500 dark:text-gray-400"
    >
      {{ t('admin.dashboard.noDataAvailable') }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Chart as ChartJS, ArcElement, Tooltip, Legend } from 'chart.js'
import { Doughnut } from 'vue-chartjs'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import type { ApiKeyStat } from '@/types'

ChartJS.register(ArcElement, Tooltip, Legend)

const { t } = useI18n()

type DistributionMetric = 'tokens' | 'actual_cost'

const props = withDefaults(defineProps<{
  apiKeyStats: ApiKeyStat[]
  loading?: boolean
  metric?: DistributionMetric
  showMetricToggle?: boolean
}>(), {
  loading: false,
  metric: 'tokens',
  showMetricToggle: true,
})

const emit = defineEmits<{
  'update:metric': [value: DistributionMetric]
}>()

const chartColors = [
  '#3b82f6',
  '#10b981',
  '#f59e0b',
  '#ef4444',
  '#8b5cf6',
  '#ec4899',
  '#14b8a6',
  '#f97316',
  '#6366f1',
  '#84cc16',
]

const skinId = computed(() =>
  typeof document !== 'undefined' ? (document.documentElement.dataset.tkSkin || '').trim() : ''
)

const paletteBySkin: Record<string, string[]> = {
  '04': ['#5b3df5', '#f43f5e', '#10b981', '#f59e0b', '#8b5cf6', '#06b6d4', '#ec4899', '#6366f1', '#14b8a6', '#a855f7'],
  '02': ['#00848b', '#f96322', '#22c1d6', '#0ea5e9', '#14b8a6', '#fb923c', '#38bdf8', '#99f6e4', '#0e7490', '#67e8f9'],
  '03': ['#0b2254', '#1e40af', '#2563eb', '#4f46e5', '#0284c7', '#6366f1', '#3b82f6', '#64748b', '#7c3aed', '#38bdf8'],
}

const activePalette = computed(() => paletteBySkin[skinId.value] || chartColors)
const actualCostClass = computed(() => {
  if (skinId.value === '03') return 'font-semibold text-[#1e3a8a]'
  if (skinId.value === '04') return 'font-semibold text-[#5b3df5]'
  if (skinId.value === '02') return 'font-semibold text-[#007076]'
  return 'font-medium text-indigo-700 dark:text-indigo-400'
})

const keyLabel = (key: ApiKeyStat): string =>
  key.api_key_name?.trim() || (key.api_key_id > 0 ? `#${key.api_key_id}` : t('usage.unknownApiKey'))

const displayApiKeyStats = computed(() => {
  if (!props.apiKeyStats?.length) return []
  const metricKey = props.metric === 'actual_cost' ? 'actual_cost' : 'total_tokens'
  return [...props.apiKeyStats].sort((a, b) => toFiniteNumber(b[metricKey]) - toFiniteNumber(a[metricKey]))
})

const keyMetricValue = (key: ApiKeyStat): number =>
  toFiniteNumber(props.metric === 'actual_cost' ? key.actual_cost : key.total_tokens)

const totalMetricValue = computed(() =>
  displayApiKeyStats.value.reduce((sum, key) => sum + keyMetricValue(key), 0)
)

const formattedTotal = computed(() =>
  props.metric === 'actual_cost'
    ? `$${formatCost(totalMetricValue.value)}`
    : formatCompactTokens(totalMetricValue.value)
)

const keySharePct = (key: ApiKeyStat): number =>
  totalMetricValue.value > 0 ? (keyMetricValue(key) / totalMetricValue.value) * 100 : 0

const topSharePct = computed(() =>
  displayApiKeyStats.value.length ? keySharePct(displayApiKeyStats.value[0]).toFixed(1) : '0.0'
)

const chartData = computed(() => {
  if (!displayApiKeyStats.value.length) return null
  return {
    labels: displayApiKeyStats.value.map((key) => keyLabel(key)),
    datasets: [
      {
        data: displayApiKeyStats.value.map((key) => keyMetricValue(key)),
        backgroundColor: activePalette.value.slice(0, displayApiKeyStats.value.length),
        ...(skinId.value === '04'
          ? { borderWidth: 0, borderRadius: 6, spacing: 2, hoverOffset: 6 }
          : skinId.value === '02'
            ? { borderWidth: 0, borderRadius: 4, spacing: 2, hoverOffset: 5 }
            : skinId.value === '03'
              ? { borderColor: '#ffffff', borderWidth: 2, hoverOffset: 4 }
              : { borderWidth: 0 }),
      },
    ],
  }
})

const doughnutOptions = computed(() => ({
  responsive: true,
  maintainAspectRatio: false,
  ...(skinId.value === '04'
    ? { cutout: '72%' }
    : skinId.value === '02'
      ? { rotation: -90, circumference: 180, cutout: '68%' }
      : skinId.value === '03'
        ? { cutout: '0%' }
        : {}),
  plugins: {
    legend: { display: false },
    tooltip: {
      callbacks: {
        label: (context: { label?: string; parsed?: number }) => {
          const value = toFiniteNumber(context.parsed)
          if (props.metric === 'actual_cost') {
            return `${context.label}: $${formatCost(value)}`
          }
          return `${context.label}: ${formatTokens(value)}`
        },
      },
    },
  },
}))

const toFiniteNumber = (value: unknown): number => {
  const n = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(n) ? n : 0
}

const formatNumber = (value: number): string =>
  new Intl.NumberFormat().format(toFiniteNumber(value))

const formatCompactTokens = (value: number): string => {
  const safe = toFiniteNumber(value)
  if (safe >= 1_000_000_000) return `${(safe / 1_000_000_000).toFixed(2)}B`
  if (safe >= 1_000_000) return `${(safe / 1_000_000).toFixed(2)}M`
  if (safe >= 1_000) return `${(safe / 1_000).toFixed(2)}K`
  return safe.toLocaleString()
}

const formatTokens = (value: number): string => (skinId.value ? formatCompactTokens(value) : formatNumber(value))

const formatCost = (value: number): string =>
  skinId.value ? toFiniteNumber(value).toFixed(2) : toFiniteNumber(value).toFixed(4)
</script>
