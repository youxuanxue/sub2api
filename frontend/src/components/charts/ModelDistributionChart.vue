<template>
  <div
    class="card p-4"
    :class="[
      fillHeight ? 'flex h-full flex-col' : '',
      skinId === '02'
        ? 'border-t-[3px] border-t-[#00848b]'
        : skinId === '03'
          ? 'tk-vc3-chart-cell'
          : skinId === '04'
            ? 'rounded-[24px] border border-[#e6defc] bg-gradient-to-b from-[#fcfbff] to-white shadow-[0_10px_26px_rgba(91,61,245,0.055)]'
            : ''
    ]"
  >
    <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
      <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
        {{ !enableRankingView || activeView === 'model_distribution'
          ? t('admin.dashboard.modelDistribution')
          : t('admin.dashboard.spendingRankingTitle') }}
      </h3>
      <div class="flex flex-wrap items-center justify-end gap-2">
        <div
          v-if="showSourceToggle"
          class="inline-flex rounded-lg border border-gray-200 bg-gray-50 p-0.5 dark:border-dark-700 dark:bg-dark-800"
        >
          <button
            type="button"
            class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors"
            :class="source === 'requested'
              ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
              : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'"
            @click="emit('update:source', 'requested')"
          >
            {{ t('usage.requestedModel') }}
          </button>
          <button
            type="button"
            class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors"
            :class="source === 'upstream'
              ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
              : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'"
            @click="emit('update:source', 'upstream')"
          >
            {{ t('usage.upstreamModel') }}
          </button>
          <button
            type="button"
            class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors"
            :class="source === 'mapping'
              ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
              : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'"
            @click="emit('update:source', 'mapping')"
          >
            {{ t('usage.mapping') }}
          </button>
        </div>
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
        <slot name="header-actions" />
        <div v-if="enableRankingView" class="inline-flex rounded-lg bg-gray-100 p-1 dark:bg-dark-800">
          <button
            type="button"
            class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors"
            :class="
              activeView === 'model_distribution'
                ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'
            "
            @click="activeView = 'model_distribution'"
          >
            {{ t('admin.dashboard.viewModelDistribution') }}
          </button>
          <button
            type="button"
            class="rounded-md px-2.5 py-1 text-xs font-medium transition-colors"
            :class="
              activeView === 'spending_ranking'
                ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                : 'text-gray-500 hover:text-gray-700 dark:text-gray-400 dark:hover:text-gray-200'
            "
            @click="activeView = 'spending_ranking'"
          >
            {{ t('admin.dashboard.viewSpendingRanking') }}
          </button>
        </div>
      </div>
    </div>

    <div v-if="activeView === 'model_distribution' && loading" class="flex h-48 items-center justify-center">
      <LoadingSpinner />
    </div>
    <div
      v-else-if="activeView === 'model_distribution' && displayModelStats.length > 0 && chartData"
      :class="[
        skinId === '04'
          ? 'flex flex-col items-center gap-3'
          : 'flex flex-col items-center gap-4 sm:flex-row sm:gap-5',
        fillHeight ? 'min-h-0 flex-1' : '',
      ]"
    >
      <!-- 3C: Unified Solid Sector Pie (cutout 0%) + Caption Below Pie -->
      <div
        v-if="skinId === '03'"
        data-testid="chart-solid-pie"
        class="flex w-full shrink-0 flex-col items-center gap-2 sm:w-40"
      >
        <div class="relative h-36 w-36">
          <Doughnut :data="chartData" :options="doughnutOptions" />
        </div>
        <div class="w-full rounded-[4px] border border-[#d5e0f2] bg-[#f4f7fd] px-2 py-1 text-center">
          <p class="font-mono text-[9.5px] font-bold uppercase tracking-[0.08em] text-[#475b7c]">总负荷 · TOP {{ distributionTopSharePct }}%</p>
          <p class="font-mono text-xs font-bold tabular-nums text-[#0b2254]">{{ formattedDistributionTotal }}</p>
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
            TOP #1 · {{ distributionTopSharePct }}%
          </span>
          <span class="font-mono text-xs font-extrabold tabular-nums text-[#0f1f26]">
            {{ formattedDistributionTotal }}
          </span>
        </div>
      </div>

      <!-- 1C: Thin Rounded Jewel Ring + Centered Total (Top of Vertical Stack) / Default Doughnut -->
      <div v-else :class="skinId === '04' ? 'relative h-36 w-36 shrink-0' : 'relative h-48 w-48 shrink-0'">
        <Doughnut :data="chartData" :options="doughnutOptions" />
        <div
          v-if="skinId === '04'"
          data-testid="chart-jewel-ring-total"
          class="pointer-events-none absolute inset-0 flex flex-col items-center justify-center text-center"
        >
          <span class="font-mono text-[9px] font-bold uppercase tracking-[0.14em] text-[#6b6588]">TOTAL</span>
          <span class="font-mono text-sm font-bold tabular-nums text-[#18152e]">{{ formattedDistributionTotal }}</span>
        </div>
      </div>

      <div
        :class="
          fillHeight
            ? 'max-h-80 min-h-0 w-full flex-1 overflow-y-auto pr-1 lg:max-h-none'
            : skinId === '04'
              ? 'max-h-56 w-full min-w-0 overflow-y-auto pr-1'
              : 'max-h-56 w-full min-w-0 flex-1 overflow-auto'
        "
      >
        <table class="w-full text-[11px] leading-tight">
          <thead class="sticky top-0 z-10 bg-white/95 text-[10.5px] backdrop-blur-sm dark:bg-dark-800/95">
            <tr class="text-gray-500 dark:text-gray-400">
              <th class="pb-1.5 text-left font-semibold">{{ t('admin.dashboard.model') }}</th>
              <th v-if="skinId === '04'" class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">占比</th>
              <th v-if="skinId !== '04'" class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('admin.dashboard.requests') }}</th>
              <th class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('admin.dashboard.tokens') }}</th>
              <th class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ costColumnLabel }}</th>
              <th v-if="showAccountCost && skinId !== '04' && skinId !== '02'" class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('admin.dashboard.accountCost') }}</th>
              <th v-if="showStandardCost && skinId !== '04' && skinId !== '02'" class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('admin.dashboard.standard') }}</th>
            </tr>
          </thead>
          <tbody>
            <template v-for="(model, idx) in displayModelStats" :key="model.model">
              <tr
                class="border-t border-gray-100 transition-colors dark:border-dark-700"
                :class="enableBreakdown ? 'cursor-pointer hover:bg-slate-50/90 dark:hover:bg-dark-700/40' : ''"
                @click="enableBreakdown && toggleBreakdown('model', model.model)"
              >
                <td
                  :class="[
                    'truncate py-1 font-medium',
                    skinId === '04' ? 'max-w-[175px]' : 'max-w-[175px] xl:max-w-[210px]',
                    enableBreakdown ? nameLinkClass : 'text-gray-900 dark:text-white',
                  ]"
                  :title="model.model"
                >
                  <span class="inline-flex max-w-full items-center gap-1.5">
                    <span
                      v-if="skinId"
                      class="h-2 w-2 shrink-0"
                      :class="skinId === '03' ? 'rounded-[2px]' : 'rounded-full'"
                      :style="`background-color: ${activePalette[idx % activePalette.length]};`"
                    />
                    <svg v-if="enableBreakdown && expandedKey === `model-${model.model}`" class="h-3 w-3 shrink-0 opacity-70" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 9l-7 7-7-7"/></svg>
                    <svg v-else-if="enableBreakdown" class="h-3 w-3 shrink-0 opacity-70" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 5l7 7-7 7"/></svg>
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
                <td v-if="skinId !== '04'" class="whitespace-nowrap py-1 pl-1.5 text-right tabular-nums text-slate-600 dark:text-gray-400">
                  {{ formatNumber(model.requests) }}
                </td>
                <td class="whitespace-nowrap py-1 pl-1.5 text-right tabular-nums text-slate-600 dark:text-gray-400">
                  {{ formatTokens(model.total_tokens) }}
                </td>
                <td :class="['whitespace-nowrap py-1 pl-1.5 text-right tabular-nums', actualCostClass]">
                  ${{ formatCost(model.actual_cost) }}
                </td>
                <td v-if="showAccountCost && skinId !== '04' && skinId !== '02'" :class="['whitespace-nowrap py-1 pl-1.5 text-right tabular-nums', accountCostClass]">
                  ${{ formatCost(model.account_cost) }}
                </td>
                <td v-if="showStandardCost && skinId !== '04' && skinId !== '02'" class="whitespace-nowrap py-1 pl-1.5 text-right tabular-nums text-slate-400 dark:text-gray-500">
                  ${{ formatCost(model.cost) }}
                </td>
              </tr>
              <tr v-if="expandedKey === `model-${model.model}`">
                <td :colspan="distributionColspan" class="p-0">
                  <UserBreakdownSubTable
                    :items="breakdownItems"
                    :loading="breakdownLoading"
                    :show-account-cost="showAccountCost"
                    :show-standard-cost="showStandardCost"
                    :breakdown-cost-field="breakdownCostField"
                  />
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>
    <div
      v-else-if="activeView === 'model_distribution'"
      class="flex h-48 items-center justify-center text-sm text-gray-500 dark:text-gray-400"
    >
      {{ t('admin.dashboard.noDataAvailable') }}
    </div>

    <div v-else-if="rankingLoading" class="flex h-48 items-center justify-center">
      <LoadingSpinner />
    </div>
    <div
      v-else-if="rankingError"
      class="flex h-48 items-center justify-center text-sm text-gray-500 dark:text-gray-400"
    >
      {{ t('admin.dashboard.failedToLoad') }}
    </div>
    <div
      v-else-if="rankingDisplayItems.length > 0 && rankingChartData"
      :class="[
        skinId === '04'
          ? 'flex flex-col items-center gap-3'
          : 'flex flex-col items-center gap-4 sm:flex-row sm:gap-5',
        fillHeight ? 'min-h-0 flex-1' : '',
      ]"
    >
      <div
        v-if="skinId === '03'"
        data-testid="ranking-solid-pie"
        class="flex w-full shrink-0 flex-col items-center gap-2 sm:w-40"
      >
        <div class="relative h-36 w-36">
          <Doughnut :data="rankingChartData" :options="rankingDoughnutOptions" />
        </div>
        <div class="w-full rounded-[4px] border border-[#d5e0f2] bg-[#f4f7fd] px-2 py-1 text-center">
          <p class="font-mono text-[9.5px] font-bold uppercase tracking-[0.08em] text-[#475b7c]">总计消耗</p>
          <p class="font-mono text-xs font-bold tabular-nums text-[#0b2254]">${{ formatCost(rankingTotalValue) }}</p>
        </div>
      </div>
      <div v-else-if="skinId === '02'" class="relative h-32 w-44 shrink-0">
        <Doughnut :data="rankingChartData" :options="rankingDoughnutOptions" />
        <div class="pointer-events-none absolute inset-x-0 bottom-2 flex flex-col items-center text-center">
          <span class="font-mono text-[9.5px] font-bold uppercase tracking-[0.12em] text-[#007076]">TOP SPENDER</span>
          <span class="font-mono text-sm font-extrabold tabular-nums text-[#0f1f26]">${{ formatCost(rankingTotalValue) }}</span>
        </div>
      </div>
      <div v-else :class="skinId === '04' ? 'relative h-36 w-36 shrink-0' : 'relative h-48 w-48 shrink-0'">
        <Doughnut :data="rankingChartData" :options="rankingDoughnutOptions" />
        <div
          v-if="skinId === '04'"
          class="pointer-events-none absolute inset-0 flex flex-col items-center justify-center text-center"
        >
          <span class="font-mono text-[9px] font-bold uppercase tracking-[0.14em] text-[#6b6588]">TOTAL</span>
          <span class="font-mono text-sm font-bold tabular-nums text-[#18152e]">${{ formatCost(rankingTotalValue) }}</span>
        </div>
      </div>
      <div
        :class="
          fillHeight
            ? 'max-h-80 min-h-0 w-full flex-1 overflow-y-auto pr-1 lg:max-h-none'
            : skinId === '04'
              ? 'max-h-56 w-full min-w-0 overflow-y-auto pr-1'
              : 'max-h-56 w-full min-w-0 flex-1 overflow-auto'
        "
      >
        <table class="w-full text-[11px] leading-tight">
          <thead class="sticky top-0 z-10 bg-white/95 text-[10.5px] backdrop-blur-sm dark:bg-dark-800/95">
            <tr class="text-gray-500 dark:text-gray-400">
              <th class="pb-1.5 text-left font-semibold">{{ t('admin.dashboard.spendingRankingUser') }}</th>
              <th class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('admin.dashboard.spendingRankingRequests') }}</th>
              <th class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('admin.dashboard.spendingRankingTokens') }}</th>
              <th class="pb-1.5 pl-1.5 text-right font-semibold whitespace-nowrap">{{ t('admin.dashboard.spendingRankingSpend') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="(item, index) in rankingDisplayItems"
              :key="item.isOther ? 'others' : `${item.user_id}-${index}`"
              class="border-t border-gray-100 transition-colors dark:border-dark-700"
              :class="item.isOther
                ? 'bg-gray-50/70 dark:bg-dark-700/20'
                : 'cursor-pointer hover:bg-gray-50 dark:hover:bg-dark-700/40'"
              @click="item.isOther ? undefined : emit('ranking-click', item)"
            >
              <td class="py-1.5">
                <div class="flex min-w-0 items-center gap-2">
                  <span class="shrink-0 text-[11px] font-semibold text-gray-500 dark:text-gray-400">
                    {{ item.isOther ? 'Σ' : `#${index + 1}` }}
                  </span>
                  <span
                    class="block max-w-[140px] truncate font-medium text-gray-900 dark:text-white"
                    :title="getRankingRowLabel(item)"
                  >
                    {{ getRankingRowLabel(item) }}
                  </span>
                </div>
              </td>
              <td class="whitespace-nowrap py-1 pl-1.5 text-right tabular-nums text-slate-600 dark:text-gray-400">
                {{ formatNumber(item.requests) }}
              </td>
              <td class="whitespace-nowrap py-1 pl-1.5 text-right tabular-nums text-slate-600 dark:text-gray-400">
                {{ formatTokens(item.tokens) }}
              </td>
              <td :class="['whitespace-nowrap py-1 pl-1.5 text-right tabular-nums', actualCostClass]">
                ${{ formatCost(item.actual_cost) }}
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
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Chart as ChartJS, ArcElement, Tooltip, Legend } from 'chart.js'
import { Doughnut } from 'vue-chartjs'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import UserBreakdownSubTable from './UserBreakdownSubTable.vue'
import type { ModelStat, UserSpendingRankingItem, UserBreakdownItem } from '@/types'
import { getUserBreakdown } from '@/api/admin/dashboard'

ChartJS.register(ArcElement, Tooltip, Legend)

const { t } = useI18n()

type DistributionMetric = 'tokens' | 'actual_cost'
type ModelSource = 'requested' | 'upstream' | 'mapping'
type RankingDisplayItem = UserSpendingRankingItem & { isOther?: boolean }
const props = withDefaults(defineProps<{
  modelStats: ModelStat[]
  upstreamModelStats?: ModelStat[]
  mappingModelStats?: ModelStat[]
  source?: ModelSource
  enableRankingView?: boolean
  fillHeight?: boolean
  rankingItems?: UserSpendingRankingItem[]
  rankingTotalActualCost?: number
  rankingTotalRequests?: number
  rankingTotalTokens?: number
  loading?: boolean
  metric?: DistributionMetric
  showSourceToggle?: boolean
  showMetricToggle?: boolean
  enableBreakdown?: boolean
  showAccountCost?: boolean
  showStandardCost?: boolean
  rankingLoading?: boolean
  rankingError?: boolean
  startDate?: string
  endDate?: string
  startTs?: number
  endTs?: number
  filters?: Record<string, any>
  breakdownCostField?: 'actual_cost' | 'account_cost'
}>(), {
  upstreamModelStats: () => [],
  mappingModelStats: () => [],
  source: 'requested',
  enableRankingView: false,
  fillHeight: false,
  rankingItems: () => [],
  rankingTotalActualCost: 0,
  rankingTotalRequests: 0,
  rankingTotalTokens: 0,
  loading: false,
  metric: 'tokens',
  showSourceToggle: false,
  showMetricToggle: false,
  enableBreakdown: true,
  showAccountCost: true,
  showStandardCost: true,
  breakdownCostField: 'actual_cost',
  rankingLoading: false,
  rankingError: false
})

const expandedKey = ref<string | null>(null)
const breakdownItems = ref<UserBreakdownItem[]>([])
const breakdownLoading = ref(false)

const toggleBreakdown = async (type: string, id: string) => {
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
      model: id,
      model_source: props.source,
    })
    breakdownItems.value = res.users || []
  } catch {
    breakdownItems.value = []
  } finally {
    breakdownLoading.value = false
  }
}

const emit = defineEmits<{
  'update:metric': [value: DistributionMetric]
  'update:source': [value: ModelSource]
  'ranking-click': [item: UserSpendingRankingItem]
}>()

const enableRankingView = computed(() => props.enableRankingView)
const showAccountCost = computed(() => props.showAccountCost)
const showStandardCost = computed(() => props.showStandardCost)
const breakdownCostField = computed(() => props.breakdownCostField)
const costColumnLabel = computed(() =>
  showStandardCost.value ? t('admin.dashboard.actual') : t('usage.cost')
)
const distributionColspan = computed(() =>
  4 + (showAccountCost.value ? 1 : 0) + (showStandardCost.value ? 1 : 0)
)
const activeView = ref<'model_distribution' | 'spending_ranking'>('model_distribution')

const skinId = computed(() =>
  typeof document !== 'undefined' ? (document.documentElement.dataset.tkSkin || '').trim() : ''
)

const defaultChartColors = [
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
  '#06b6d4',
  '#a855f7'
]

const paletteBySkin: Record<string, string[]> = {
  // 1C — Atelier Thin Jewel Ring
  '04': ['#5b3df5', '#f43f5e', '#10b981', '#f59e0b', '#8b5cf6', '#06b6d4', '#ec4899', '#6366f1', '#14b8a6', '#a855f7', '#fb7185', '#34d399'],
  // 2C — 180° Semi-Circle Launch-Track Gauge (Teal & Coral)
  '02': ['#00848b', '#f96322', '#22c1d6', '#0ea5e9', '#14b8a6', '#fb923c', '#38bdf8', '#99f6e4', '#0e7490', '#67e8f9', '#7dd3fc', '#fdba74'],
  // 3C — Riviera Sapphire Executive Spectrum (zero garish yellow/green clash)
  '03': ['#0b2254', '#1e40af', '#2563eb', '#4f46e5', '#0284c7', '#6366f1', '#3b82f6', '#64748b', '#7c3aed', '#38bdf8', '#475569', '#93c5fd'],
}

const activePalette = computed(() => paletteBySkin[skinId.value] || defaultChartColors)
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
const othersColor = computed(() => (skinId.value ? '#cbd5e1' : '#94a3b8'))

const displayModelStats = computed(() => {
  const sourceStats = props.source === 'upstream'
    ? props.upstreamModelStats
    : props.source === 'mapping'
      ? props.mappingModelStats
      : props.modelStats
  if (!sourceStats?.length) return []

  const metricKey = props.metric === 'actual_cost' ? 'actual_cost' : 'total_tokens'
  return [...sourceStats].sort((a, b) => toFiniteNumber(b[metricKey]) - toFiniteNumber(a[metricKey]))
})

const distributionMetricValue = (m: ModelStat): number =>
  toFiniteNumber(props.metric === 'actual_cost' ? m.actual_cost : m.total_tokens)

const distributionTotalValue = computed(() =>
  displayModelStats.value.reduce((sum, m) => sum + distributionMetricValue(m), 0)
)

const formattedDistributionTotal = computed(() =>
  props.metric === 'actual_cost'
    ? `$${formatCost(distributionTotalValue.value)}`
    : formatTokens(distributionTotalValue.value)
)

const modelSharePct = (m: ModelStat): number => {
  if (distributionTotalValue.value <= 0) return 0
  return (distributionMetricValue(m) / distributionTotalValue.value) * 100
}

const distributionTopSharePct = computed(() => {
  if (!displayModelStats.value.length) return '0.0'
  return modelSharePct(displayModelStats.value[0]).toFixed(1)
})

const chartData = computed(() => {
  if (!displayModelStats.value.length) return null

  return {
    labels: displayModelStats.value.map((m) => m.model),
    datasets: [
      {
        data: displayModelStats.value.map((m) => distributionMetricValue(m)),
        backgroundColor: activePalette.value.slice(0, displayModelStats.value.length),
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

const rankingChartData = computed(() => {
  if (!props.rankingItems?.length) return null

  const labels = props.rankingItems.map((item, index) => `#${index + 1} ${getRankingUserLabel(item)}`)
  const data = props.rankingItems.map((item) => toFiniteNumber(item.actual_cost))
  const backgroundColor = activePalette.value.slice(0, props.rankingItems.length)

  if (otherRankingItem.value) {
    labels.push(t('admin.dashboard.spendingRankingOther'))
    data.push(otherRankingItem.value.actual_cost)
    backgroundColor.push(othersColor.value)
  }

  return {
    labels,
    datasets: [
      {
        data,
        backgroundColor,
        ...(skinId.value === '04'
          ? { borderWidth: 0, borderRadius: 6, spacing: 2 }
          : skinId.value === '02'
            ? { borderWidth: 0, borderRadius: 4, spacing: 2 }
            : skinId.value === '03'
              ? { borderColor: '#ffffff', borderWidth: 2 }
              : { borderWidth: 0 }),
      }
    ]
  }
})

const rankingTotalValue = computed(() =>
  rankingDisplayItems.value.reduce((sum, item) => sum + toFiniteNumber(item.actual_cost), 0)
)

const otherRankingItem = computed<RankingDisplayItem | null>(() => {
  if (!props.rankingItems?.length) return null

  const rankedActualCost = props.rankingItems.reduce((sum, item) => sum + toFiniteNumber(item.actual_cost), 0)
  const rankedRequests = props.rankingItems.reduce((sum, item) => sum + toFiniteNumber(item.requests), 0)
  const rankedTokens = props.rankingItems.reduce((sum, item) => sum + toFiniteNumber(item.tokens), 0)

  const otherActualCost = Math.max((props.rankingTotalActualCost || 0) - rankedActualCost, 0)
  const otherRequests = Math.max((props.rankingTotalRequests || 0) - rankedRequests, 0)
  const otherTokens = Math.max((props.rankingTotalTokens || 0) - rankedTokens, 0)

  if (otherActualCost <= 0.000001 && otherRequests <= 0 && otherTokens <= 0) return null

  return {
    user_id: 0,
    email: '',
    username: '',
    actual_cost: otherActualCost,
    requests: otherRequests,
    tokens: otherTokens,
    isOther: true
  }
})

const rankingDisplayItems = computed<RankingDisplayItem[]>(() => {
  if (!props.rankingItems?.length) return []
  return otherRankingItem.value
    ? [...props.rankingItems, otherRankingItem.value]
    : [...props.rankingItems]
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

const rankingDoughnutOptions = computed(() => ({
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
          return `${context.label}: $${formatCost(value)} (${percentage}%)`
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

const getRankingUserLabel = (item: UserSpendingRankingItem): string => {
  if (item.username?.trim()) return item.username.trim()
  if (item.email?.trim()) return item.email.trim()
  return t('admin.redeem.userPrefix', { id: item.user_id })
}

const getRankingRowLabel = (item: RankingDisplayItem): string => {
  if (item.isOther) return t('admin.dashboard.spendingRankingOther')
  return getRankingUserLabel(item)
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
  return safeValue.toFixed(2)
}
</script>
