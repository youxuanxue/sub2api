<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type {
  OpsErrorTrendPoint,
  OpsThroughputGroupBreakdownItem,
  OpsThroughputPlatformBreakdownItem,
  OpsThroughputTrendPoint
} from '@/api/admin/ops'
import { sumNumbers } from '../utils/opsFormatters'
import OpsThroughputTrendChart from './OpsThroughputTrendChart.vue'
import OpsSwitchRateTrendChart from './OpsSwitchRateTrendChart.vue'
import OpsErrorTrendChart from './OpsErrorTrendChart.vue'

interface Props {
  throughputPoints: OpsThroughputTrendPoint[]
  byPlatform?: OpsThroughputPlatformBreakdownItem[]
  topGroups?: OpsThroughputGroupBreakdownItem[]
  loadingTrend: boolean
  switchPoints: OpsThroughputTrendPoint[]
  loadingSwitchTrend: boolean
  switchTimeRange: string
  errorPoints: OpsErrorTrendPoint[]
  loadingErrorTrend: boolean
  timeRange: string
  fullscreen?: boolean
}

const props = defineProps<Props>()
const emit = defineEmits<{
  (e: 'selectPlatform', platform: string): void
  (e: 'selectGroup', groupId: number): void
  (e: 'openDetails'): void
  (e: 'openRequestErrors'): void
  (e: 'openUpstreamErrors'): void
}>()

const { t } = useI18n()

type TrendTab = 'throughput' | 'switch' | 'errors'
const activeTab = ref<TrendTab>('throughput')

const totalErrors = computed(() =>
  sumNumbers(props.errorPoints.map((p) => (p.error_count_sla ?? 0) + (p.upstream_error_count_excl_429_529 ?? 0)))
)
</script>

<template>
  <div class="flex h-full flex-col rounded-3xl bg-white p-5 shadow-sm ring-1 ring-gray-900/5 dark:bg-dark-800 dark:ring-dark-700">
    <!-- Tab Switch Header -->
    <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
      <div class="inline-flex rounded-xl bg-gray-100 p-1 dark:bg-dark-900">
        <button
          type="button"
          class="rounded-lg px-3 py-1.5 text-xs font-bold transition-colors"
          :class="activeTab === 'throughput'
            ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
            : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
          @click="activeTab = 'throughput'"
        >
          {{ t('admin.ops.cockpit.trendTabThroughput') }}
        </button>
        <button
          type="button"
          class="rounded-lg px-3 py-1.5 text-xs font-bold transition-colors"
          :class="activeTab === 'switch'
            ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
            : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
          @click="activeTab = 'switch'"
        >
          {{ t('admin.ops.cockpit.trendTabSwitchRate') }}
        </button>
        <button
          type="button"
          class="flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-bold transition-colors"
          :class="activeTab === 'errors'
            ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
            : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
          @click="activeTab = 'errors'"
        >
          <span>{{ t('admin.ops.cockpit.trendTabErrors') }}</span>
          <span
            v-if="totalErrors > 0"
            class="rounded-full bg-rose-100 px-1.5 py-0.5 text-[10px] font-bold text-rose-700 dark:bg-rose-900/40 dark:text-rose-300"
          >
            {{ totalErrors }}
          </span>
        </button>
      </div>
    </div>

    <!-- Active Chart Body -->
    <div class="h-[340px] flex-1 [&>div]:h-full [&>div]:rounded-none [&>div]:bg-transparent [&>div]:p-0 [&>div]:shadow-none [&>div]:ring-0">
      <OpsThroughputTrendChart
        v-if="activeTab === 'throughput'"
        :points="throughputPoints"
        :by-platform="byPlatform"
        :top-groups="topGroups"
        :loading="loadingTrend"
        :time-range="timeRange"
        :fullscreen="fullscreen"
        @select-platform="emit('selectPlatform', $event)"
        @select-group="emit('selectGroup', $event)"
        @open-details="emit('openDetails')"
      />
      <OpsSwitchRateTrendChart
        v-else-if="activeTab === 'switch'"
        :points="switchPoints"
        :loading="loadingSwitchTrend"
        :time-range="switchTimeRange"
        :fullscreen="fullscreen"
      />
      <OpsErrorTrendChart
        v-else
        :points="errorPoints"
        :loading="loadingErrorTrend"
        :time-range="timeRange"
        @open-request-errors="emit('openRequestErrors')"
        @open-upstream-errors="emit('openUpstreamErrors')"
      />
    </div>
  </div>
</template>
