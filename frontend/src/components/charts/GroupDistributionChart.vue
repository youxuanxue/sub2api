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
        {{ t('admin.dashboard.groupDistribution') }}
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
      v-else-if="displayGroupStats.length > 0 && chartData"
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
        class="relative h-28 w-36 shrink-0"
      >
        <Doughnut :data="chartData" :options="doughnutOptions" />
        <div class="pointer-events-none absolute inset-x-0 bottom-1.5 flex flex-col items-center text-center">
          <span class="font-mono text-[9px] font-bold uppercase tracking-[0.1em] text-[#007076]">
            TOP #1 · {{ topSharePct }}%
          </span>
          <span class="font-mono text-xs font-extrabold tabular-nums text-[#0f1f26]">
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
              <th class="pb-1.5 text-left font-semibold">{{ t('admin.dashboard.group') }}</th>
              <th v-if="skinId === '04'" class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">占比</th>
              <th v-if="skinId !== '04'" class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('admin.dashboard.requests') }}</th>
              <th class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('admin.dashboard.tokens') }}</th>
              <th class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ costColumnLabel }}</th>
              <th v-if="showAccountCost && skinId !== '04' && skinId !== '02'" class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('admin.dashboard.accountCost') }}</th>
              <th v-if="showStandardCost && skinId !== '04' && skinId !== '02'" class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('admin.dashboard.standard') }}</th>
            </tr>
          </thead>
          <tbody>
            <template v-for="(group, idx) in displayGroupStats" :key="group.group_id">
              <tr
                class="border-t border-gray-100 transition-colors dark:border-dark-700"
                :class="enableBreakdown && group.group_id > 0 ? 'cursor-pointer hover:bg-slate-50/90 dark:hover:bg-dark-700/40' : ''"
                @click="enableBreakdown && group.group_id > 0 && toggleBreakdown('group', group.group_id)"
              >
                <td
                  :class="[
                    'truncate py-1 font-medium',
                    skinId === '04' ? 'max-w-[165px]' : 'max-w-[175px] xl:max-w-[205px]',
                    enableBreakdown && group.group_id > 0 ? nameLinkClass : 'text-gray-900 dark:text-white',
                  ]"
                  :title="group.group_name || String(group.group_id)"
                >
                  <span class="inline-flex max-w-full items-center gap-1.5">
                    <span
                      v-if="skinId"
                      class="h-2 w-2 shrink-0"
                      :class="skinId === '03' ? 'rounded-[2px]' : 'rounded-full'"
                      :style="`background-color: ${activePalette[idx % activePalette.length]};`"
                    />
                    <svg v-if="enableBreakdown && group.group_id > 0 && expandedKey === `group-${group.group_id}`" class="h-3 w-3 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 9l-7 7-7-7"/></svg>
                    <svg v-else-if="enableBreakdown && group.group_id > 0" class="h-3 w-3 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 5l7 7-7 7"/></svg>
                    <span class="truncate">{{ group.group_name || t('admin.dashboard.noGroup') }}</span>
                  </span>
                  <div v-if="skinId === '02'" class="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-[#e3f3f5]">
                    <div
                      class="h-full rounded-full"
                      :style="`width: ${Math.max(4, groupSharePct(group))}%; background-color: ${activePalette[idx % activePalette.length]};`"
                    />
                  </div>
                </td>
                <td v-if="skinId === '04'" class="whitespace-nowrap py-1 pl-1.5 text-right font-mono text-[10.5px] tabular-nums">
                  <span class="rounded-full bg-[#f1ecfe] px-1.5 py-0.5 font-semibold text-[#5b3df5]">{{ groupSharePct(group).toFixed(0) }}%</span>
                </td>
                <td v-if="skinId !== '04'" class="whitespace-nowrap py-1 pl-1.5 text-right tabular-nums text-slate-600 dark:text-gray-400">
                  {{ formatNumber(group.requests) }}
                </td>
                <td class="whitespace-nowrap py-1 pl-1.5 text-right tabular-nums text-slate-600 dark:text-gray-400">
                  {{ formatTokens(group.total_tokens) }}
                </td>
                <td :class="['whitespace-nowrap py-1 pl-1.5 text-right tabular-nums', actualCostClass]">
                  ${{ formatCost(group.actual_cost) }}
                </td>
                <td v-if="showAccountCost && skinId !== '04' && skinId !== '02'" :class="['whitespace-nowrap py-1 pl-1.5 text-right tabular-nums', accountCostClass]">
                  ${{ formatCost(group.account_cost) }}
                </td>
                <td v-if="showStandardCost && skinId !== '04' && skinId !== '02'" class="whitespace-nowrap py-1 pl-1.5 text-right tabular-nums text-slate-400 dark:text-gray-500">
                  ${{ formatCost(group.cost) }}
                </td>
              </tr>
              <!-- User breakdown sub-rows -->
              <tr v-if="expandedKey === `group-${group.group_id}`">
                <td :colspan="distributionColspan" class="p-0">
                  <UserBreakdownSubTable
                    :items="breakdownItems"
                    :loading="breakdownLoading"
                    :show-account-cost="showAccountCost"
                    :show-standard-cost="showStandardCost"
                  />
                </td>
              </tr>
            </template>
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
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Chart as ChartJS, ArcElement, Tooltip, Legend } from 'chart.js'
import { Doughnut } from 'vue-chartjs'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import UserBreakdownSubTable from './UserBreakdownSubTable.vue'
import type { GroupStat, UserBreakdownItem } from '@/types'
import { getUserBreakdown } from '@/api/admin/dashboard'

ChartJS.register(ArcElement, Tooltip, Legend)

const { t } = useI18n()

type DistributionMetric = 'tokens' | 'actual_cost'

const props = withDefaults(defineProps<{
  groupStats: GroupStat[]
  loading?: boolean
  metric?: DistributionMetric
  showMetricToggle?: boolean
  enableBreakdown?: boolean
  showAccountCost?: boolean
  showStandardCost?: boolean
  startDate?: string
  endDate?: string
  startTs?: number
  endTs?: number
  filters?: Record<string, any>
}>(), {
  loading: false,
  metric: 'tokens',
  showMetricToggle: false,
  enableBreakdown: true,
  showAccountCost: true,
  showStandardCost: true,
})

const emit = defineEmits<{
  'update:metric': [value: DistributionMetric]
}>()

const expandedKey = ref<string | null>(null)
const breakdownItems = ref<UserBreakdownItem[]>([])
const breakdownLoading = ref(false)
const showAccountCost = computed(() => props.showAccountCost)
const showStandardCost = computed(() => props.showStandardCost)
const costColumnLabel = computed(() =>
  showStandardCost.value ? t('admin.dashboard.actual') : t('usage.cost')
)
const distributionColspan = computed(() =>
  4 + (showAccountCost.value ? 1 : 0) + (showStandardCost.value ? 1 : 0)
)

const toggleBreakdown = async (type: string, id: number | string) => {
  const key = `${type}-${id}`
  if (expandedKey.value === key) {
    expandedKey.value = null
    return
  }
  expandedKey.value = key
  breakdownLoading.value = true
  breakdownItems.value = []
  try {
    const res = await getUserBreakdown({
      ...props.filters,
      start_date: props.startDate,
      end_date: props.endDate,
      start_ts: props.startTs,
      end_ts: props.endTs,
      group_id: Number(id),
    })
    breakdownItems.value = res.users || []
  } catch {
    breakdownItems.value = []
  } finally {
    breakdownLoading.value = false
  }
}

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
  '#84cc16'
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
const nameLinkClass = computed(() => {
  if (skinId.value === '03') return 'text-[#0f295c] hover:text-[#1d4ed8]'
  if (skinId.value === '04') return 'text-[#1e1838] hover:text-[#5b3df5]'
  if (skinId.value === '02') return 'text-[#0f2933] hover:text-[#007076]'
  return 'text-slate-800 hover:text-indigo-700 dark:text-blue-400 dark:hover:text-blue-300'
})
const actualCostClass = computed(() => {
  if (skinId.value === '03') return 'font-semibold text-[#1e3a8a]'
  if (skinId.value === '04') return 'font-semibold text-[#5b3df5]'
  if (skinId.value === '02') return 'font-semibold text-[#007076]'
  return 'font-medium text-indigo-700 dark:text-indigo-400'
})
const accountCostClass = computed(() => {
  if (skinId.value === '03') return 'font-medium text-[#475569]'
  return 'text-slate-600 dark:text-slate-400'
})

const displayGroupStats = computed(() => {
  if (!props.groupStats?.length) return []

  const metricKey = props.metric === 'actual_cost' ? 'actual_cost' : 'total_tokens'
  return [...props.groupStats].sort((a, b) => toFiniteNumber(b[metricKey]) - toFiniteNumber(a[metricKey]))
})

const groupMetricValue = (g: GroupStat): number =>
  toFiniteNumber(props.metric === 'actual_cost' ? g.actual_cost : g.total_tokens)

const totalMetricValue = computed(() =>
  displayGroupStats.value.reduce((sum, g) => sum + groupMetricValue(g), 0)
)

const formattedTotal = computed(() =>
  props.metric === 'actual_cost'
    ? `$${formatCost(totalMetricValue.value)}`
    : formatTokens(totalMetricValue.value)
)

const groupSharePct = (g: GroupStat): number =>
  totalMetricValue.value > 0 ? (groupMetricValue(g) / totalMetricValue.value) * 100 : 0

const topSharePct = computed(() =>
  displayGroupStats.value.length ? groupSharePct(displayGroupStats.value[0]).toFixed(1) : '0.0'
)

const chartData = computed(() => {
  if (!props.groupStats?.length) return null

  return {
    labels: displayGroupStats.value.map((g) => g.group_name || String(g.group_id)),
    datasets: [
      {
        data: displayGroupStats.value.map((g) => groupMetricValue(g)),
        backgroundColor: activePalette.value.slice(0, displayGroupStats.value.length),
        ...(skinId.value === '04'
          ? { borderWidth: 0, borderRadius: 6, spacing: 2, hoverOffset: 6 }
          : skinId.value === '02'
            ? { borderWidth: 0, borderRadius: 4, spacing: 2, hoverOffset: 5 }
            : skinId.value === '03'
              ? { borderColor: '#ffffff', borderWidth: 2, hoverOffset: 4 }
              : { borderWidth: 0 }),
      }
    ]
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
    legend: {
      display: false
    },
    tooltip: {
      callbacks: {
        label: (context: any) => {
          const value = context.raw as number
          const total = context.dataset.data.reduce((a: number, b: number) => a + b, 0)
          const percentage = total > 0 ? ((value / total) * 100).toFixed(1) : '0.0'
          const formattedValue = props.metric === 'actual_cost'
            ? `$${formatCost(value)}`
            : formatTokens(value)
          return `${context.label}: ${formattedValue} (${percentage}%)`
        }
      }
    }
  }
}))

const formatTokens = (value: number): string => {
  if (value >= 1_000_000_000) {
    return `${(value / 1_000_000_000).toFixed(2)}B`
  } else if (value >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(2)}M`
  } else if (value >= 1_000) {
    return `${(value / 1_000).toFixed(2)}K`
  }
  return value.toLocaleString()
}

const formatNumber = (value: number): string => {
  return toFiniteNumber(value).toLocaleString()
}

const toFiniteNumber = (value: unknown): number => {
  const numberValue = Number(value)
  return Number.isFinite(numberValue) ? numberValue : 0
}

const formatCost = (value: number | null | undefined): string => {
  const safeValue = toFiniteNumber(value)
  if (safeValue >= 1000) {
    return (safeValue / 1000).toFixed(2) + 'K'
  }
  if (skinId.value) {
    return safeValue.toFixed(2)
  }
  if (safeValue >= 1) {
    return safeValue.toFixed(2)
  } else if (safeValue >= 0.01) {
    return safeValue.toFixed(3)
  }
  return safeValue.toFixed(4)
}
</script>
