<template>
  <div class="space-y-6">
    <!-- Date Range Filter -->
    <div class="card p-4">
      <div class="flex flex-wrap items-center gap-4">
        <div class="flex items-center gap-2">
          <span class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('dashboard.timeRange') }}:</span>
          <DateRangePicker :start-date="startDate" :end-date="endDate" @update:startDate="$emit('update:startDate', $event)" @update:endDate="$emit('update:endDate', $event)" @change="$emit('dateRangeChange', $event)" />
        </div>
        <button @click="$emit('refresh')" :disabled="loading" class="btn btn-secondary">
          {{ t('common.refresh') }}
        </button>
        <div class="ml-auto flex items-center gap-2">
          <span class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('dashboard.granularity') }}:</span>
          <div class="w-28">
            <Select :model-value="granularity" :options="[{value:'day', label:t('dashboard.day')}, {value:'hour', label:t('dashboard.hour')}]" @update:model-value="$emit('update:granularity', $event)" @change="$emit('granularityChange')" />
          </div>
        </div>
      </div>
    </div>

    <!-- Charts Grid: 1C (4:8 上圈下字+Wave) / 2C (7:5 Histogram+SemiGauge) / 3C (Welded § 03 SolidPie+Stepped) -->
    <div
      v-if="skinId === '03'"
      class="tk-vc3-usage-sheet overflow-hidden rounded-[4px] border border-[#9fb6dc] border-t-[3px] border-t-[#0b2254] bg-white"
    >
      <div class="flex items-center gap-2 border-b border-[#c9d9f3] bg-[#0b2254] px-4 py-2 text-xs font-semibold text-white">
        <span class="font-mono text-[#f59e0b]">§ 03</span>
        <span>模型消耗结构与吞吐趋势台账</span>
      </div>
      <div class="grid grid-cols-1 divide-y divide-[#c9d9f3] lg:grid-cols-12 lg:divide-x lg:divide-y-0">
        <!-- Solid Sector Pie -->
        <div class="relative overflow-hidden p-4 lg:col-span-6">
          <div v-if="loading" class="absolute inset-0 z-10 flex items-center justify-center bg-white/50 backdrop-blur-sm">
            <LoadingSpinner size="md" />
          </div>
          <h3 class="mb-3 text-sm font-semibold text-[#0b2254]">{{ t('dashboard.modelDistribution') }}</h3>
          <div class="flex flex-col items-center gap-4 sm:flex-row sm:gap-5">
            <div class="flex w-full shrink-0 flex-col items-center gap-2 sm:w-40">
              <div class="relative h-36 w-36">
                <Doughnut v-if="modelData" :data="modelData" :options="doughnutOptions" />
                <div v-else class="flex h-full items-center justify-center text-sm text-gray-500">{{ t('dashboard.noDataAvailable') }}</div>
              </div>
              <div v-if="modelData" class="w-full rounded-[4px] border border-[#d5e0f2] bg-[#f4f7fd] px-2 py-1 text-center">
                <p class="font-mono text-[9.5px] font-bold uppercase text-[#475b7c]">总负荷 · TOP {{ topModelSharePct }}%</p>
                <p class="font-mono text-xs font-bold tabular-nums text-[#0b2254]">{{ formatTokens(totalModelTokens) }}</p>
              </div>
            </div>
            <div class="max-h-48 w-full min-w-0 flex-1 overflow-auto">
              <table class="w-full text-xs">
                <thead>
                  <tr>
                    <th class="pb-2 text-left">{{ t('dashboard.model') }}</th>
                    <th class="pb-2 text-right">{{ t('dashboard.requests') }}</th>
                    <th class="pb-2 text-right">{{ t('dashboard.tokens') }}</th>
                    <th class="pb-2 text-right">{{ t('dashboard.actual') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(model, idx) in models" :key="model.model" class="border-t border-gray-100">
                    <td class="max-w-[130px] truncate py-1.5 font-medium text-[#0b2254]" :title="model.model">
                      <span class="inline-flex items-center gap-1.5">
                        <span class="h-2 w-2 shrink-0 rounded-[2px]" :style="`background-color: ${activePalette[idx % activePalette.length]};`" />
                        <span class="truncate">{{ model.model }}</span>
                      </span>
                    </td>
                    <td class="py-1.5 text-right text-gray-600">{{ formatNumber(model.requests) }}</td>
                    <td class="py-1.5 text-right text-gray-600">{{ formatTokens(model.total_tokens) }}</td>
                    <td class="py-1.5 text-right text-green-600">${{ formatCost(model.actual_cost) }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>
        <div class="lg:col-span-6">
          <TokenUsageTrend :trend-data="trend" :loading="loading" />
        </div>
      </div>
    </div>

    <div
      v-else
      :class="
        skinId === '04'
          ? 'grid grid-cols-1 items-start gap-5 lg:grid-cols-12'
          : skinId === '02'
            ? 'grid grid-cols-1 items-start gap-5 lg:grid-cols-12'
            : 'grid grid-cols-1 gap-6 lg:grid-cols-2'
      "
    >
      <!-- Model Distribution Chart -->
      <div
        class="card relative overflow-hidden p-4"
        :class="
          skinId === '04'
            ? 'rounded-[24px] border border-[#e6defc] bg-gradient-to-b from-[#fcfbff] to-white shadow-[0_10px_26px_rgba(91,61,245,0.055)] lg:col-span-4'
            : skinId === '02'
              ? 'border-t-[3px] border-t-[#00848b] lg:order-2 lg:col-span-5'
              : ''
        "
      >
        <div v-if="loading" class="absolute inset-0 z-10 flex items-center justify-center bg-white/50 backdrop-blur-sm dark:bg-dark-800/50">
          <LoadingSpinner size="md" />
        </div>
        <h3 class="mb-3 text-sm font-semibold text-gray-900 dark:text-white">{{ t('dashboard.modelDistribution') }}</h3>
        <div
          :class="
            skinId === '04'
              ? 'flex flex-col items-center gap-3'
              : 'flex flex-col items-center gap-4 sm:flex-row sm:gap-5'
          "
        >
          <div
            :class="
              skinId === '02'
                ? 'relative h-32 w-44 shrink-0'
                : skinId === '04'
                  ? 'relative h-36 w-36 shrink-0'
                  : 'relative h-48 w-48 shrink-0'
            "
          >
            <Doughnut v-if="modelData" :data="modelData" :options="doughnutOptions" />
            <div v-else class="flex h-full items-center justify-center text-sm text-gray-500 dark:text-gray-400">{{ t('dashboard.noDataAvailable') }}</div>
            <div
              v-if="modelData && skinId === '04'"
              class="pointer-events-none absolute inset-0 flex flex-col items-center justify-center text-center"
            >
              <span class="font-mono text-[9px] font-bold uppercase tracking-[0.14em] text-[#6b6588]">TOTAL</span>
              <span class="font-mono text-sm font-bold tabular-nums text-[#18152e]">{{ formatTokens(totalModelTokens) }}</span>
            </div>
            <div
              v-else-if="modelData && skinId === '02'"
              class="pointer-events-none absolute inset-x-0 bottom-2 flex flex-col items-center text-center"
            >
              <span class="font-mono text-[9.5px] font-bold uppercase tracking-[0.12em] text-[#007076]">TOP #1 · {{ topModelSharePct }}%</span>
              <span class="font-mono text-sm font-extrabold tabular-nums text-[#0f1f26]">{{ formatTokens(totalModelTokens) }}</span>
            </div>
          </div>
          <div :class="skinId === '04' ? 'max-h-40 w-full min-w-0 overflow-y-auto pr-1' : 'max-h-56 w-full min-w-0 flex-1 overflow-auto'">
            <table class="w-full text-[11px] leading-tight">
              <thead class="sticky top-0 z-10 bg-white/95 text-[10.5px] backdrop-blur-sm dark:bg-dark-800/95">
                <tr class="text-gray-500 dark:text-gray-400">
                  <th class="pb-1.5 text-left font-semibold">{{ t('dashboard.model') }}</th>
                  <th v-if="skinId === '04'" class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">占比</th>
                  <th v-if="skinId !== '04'" class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('dashboard.requests') }}</th>
                  <th class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('dashboard.tokens') }}</th>
                  <th class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('dashboard.actual') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(model, idx) in models" :key="model.model" class="border-t border-gray-100 dark:border-dark-700">
                  <td :class="['truncate py-1 font-medium text-gray-900 dark:text-white', skinId === '04' ? 'max-w-[165px]' : 'max-w-[175px]']" :title="model.model">
                    <span class="inline-flex max-w-full items-center gap-1.5">
                      <span
                        v-if="skinId"
                        class="h-2 w-2 shrink-0"
                        :class="skinId === '03' ? 'rounded-[2px]' : 'rounded-full'"
                        :style="`background-color: ${activePalette[idx % activePalette.length]};`"
                      />
                      <span class="truncate">{{ model.model }}</span>
                    </span>
                    <div v-if="skinId === '02'" class="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-[#e3f3f5]">
                      <div
                        class="h-full rounded-full"
                        :style="`width: ${Math.max(4, modelSharePct(model))}%; background-color: ${activePalette[idx % activePalette.length]};`"
                      />
                    </div>
                  </td>
                  <td v-if="skinId === '04'" class="whitespace-nowrap py-1 pl-1.5 text-right font-mono text-[10.5px] tabular-nums">
                    <span class="rounded-full bg-[#f1ecfe] px-1.5 py-0.5 font-semibold text-[#5b3df5]">{{ modelSharePct(model).toFixed(0) }}%</span>
                  </td>
                  <td v-if="skinId !== '04'" class="whitespace-nowrap py-1 pl-1.5 text-right tabular-nums text-slate-600 dark:text-gray-400">{{ formatNumber(model.requests) }}</td>
                  <td class="whitespace-nowrap py-1 pl-1.5 text-right tabular-nums text-slate-600 dark:text-gray-400">{{ formatTokens(model.total_tokens) }}</td>
                  <td :class="['whitespace-nowrap py-1 pl-1.5 text-right tabular-nums', actualCostClass]">${{ formatCost(model.actual_cost) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <!-- Token Usage Trend Chart -->
      <div :class="skinId === '04' ? 'lg:col-span-8' : skinId === '02' ? 'lg:order-1 lg:col-span-7' : ''">
        <TokenUsageTrend :trend-data="trend" :loading="loading" />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import DateRangePicker from '@/components/common/DateRangePicker.vue'
import Select from '@/components/common/Select.vue'
import { Doughnut } from 'vue-chartjs'
import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import type { TrendDataPoint, ModelStat } from '@/types'
import { formatCostFixed, formatNumberLocaleString as formatNumber, formatTokensK as formatTokens } from '@/utils/format'
const formatCost = (value: number) => formatCostFixed(Number.isFinite(value) ? value : 0, 2)
import { Chart as ChartJS, CategoryScale, LinearScale, PointElement, LineElement, ArcElement, Title, Tooltip, Legend, Filler } from 'chart.js'
ChartJS.register(CategoryScale, LinearScale, PointElement, LineElement, ArcElement, Title, Tooltip, Legend, Filler)

const props = defineProps<{ loading: boolean, startDate: string, endDate: string, granularity: string, trend: TrendDataPoint[], models: ModelStat[] }>()
defineEmits(['update:startDate', 'update:endDate', 'update:granularity', 'dateRangeChange', 'granularityChange', 'refresh'])
const { t } = useI18n()

const skinId = computed(() =>
  typeof document !== 'undefined' ? (document.documentElement.dataset.tkSkin || '').trim() : ''
)

const activePalette = computed(() => {
  if (skinId.value === '04') {
    return ['#5b3df5', '#f43f5e', '#10b981', '#f59e0b', '#8b5cf6', '#06b6d4', '#ec4899', '#6366f1']
  }
  if (skinId.value === '02') {
    return ['#00848b', '#f96322', '#22c1d6', '#0ea5e9', '#14b8a6', '#fb923c', '#38bdf8', '#99f6e4']
  }
  if (skinId.value === '03') {
    return ['#0b2254', '#1e40af', '#2563eb', '#4f46e5', '#0284c7', '#6366f1', '#3b82f6', '#64748b']
  }
  return ['#3b82f6', '#10b981', '#f59e0b', '#ef4444', '#8b5cf6', '#ec4899', '#06b6d4', '#84cc16']
})

const actualCostClass = computed(() => {
  if (skinId.value === '03') return 'font-semibold text-[#1e3a8a]'
  if (skinId.value === '04') return 'font-semibold text-[#5b3df5]'
  if (skinId.value === '02') return 'font-semibold text-[#007076]'
  return 'font-medium text-indigo-700 dark:text-indigo-400'
})

const totalModelTokens = computed(() =>
  (props.models || []).reduce((sum, m) => sum + (m.total_tokens || 0), 0)
)

const modelSharePct = (m: ModelStat): number =>
  totalModelTokens.value > 0 ? ((m.total_tokens || 0) / totalModelTokens.value) * 100 : 0

const topModelSharePct = computed(() =>
  props.models?.length ? modelSharePct(props.models[0]).toFixed(1) : '0.0'
)

const modelData = computed(() => !props.models?.length ? null : {
  labels: props.models.map((m: ModelStat) => m.model),
  datasets: [{
    data: props.models.map((m: ModelStat) => m.total_tokens),
    backgroundColor: activePalette.value,
    ...(skinId.value === '04'
      ? { borderWidth: 0, borderRadius: 6, spacing: 2 }
      : skinId.value === '02'
        ? { borderWidth: 0, borderRadius: 4, spacing: 2 }
        : skinId.value === '03'
          ? { borderColor: '#ffffff', borderWidth: 2 }
          : { borderWidth: 0 })
  }]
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
        label: (context: any) => `${context.label}: ${formatTokens(context.parsed)} tokens`
      }
    }
  }
}))
</script>
