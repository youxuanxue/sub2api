<template>
  <div v-if="!props.embedded || opsEnabled" :class="isFullscreen ? 'flex min-h-screen flex-col justify-center bg-gray-50 dark:bg-dark-950' : ''">
    <div :class="[isFullscreen ? 'p-4 md:p-6' : '', 'space-y-6 pb-12']">
      <div
        v-if="errorMessage"
        class="rounded-2xl bg-red-50 p-4 text-sm text-red-600 dark:bg-red-900/20 dark:text-red-400"
      >
        {{ errorMessage }}
      </div>
      <div
        v-else-if="timeRangeHint"
        class="rounded-2xl bg-amber-50 p-4 text-sm text-amber-800 dark:bg-amber-900/20 dark:text-amber-200"
      >
        {{ timeRangeHint }}
      </div>

      <OpsDashboardSkeleton v-if="loading && !hasLoadedOnce" :fullscreen="isFullscreen" />

      <OpsDashboardHeader
        v-else-if="opsEnabled"
        :overview="overview"
        :platform="platform"
        :group-id="groupId"
        :time-range="timeRange"
        :query-mode="queryMode"
        :loading="loading"
        :last-updated="lastUpdated"
        :thresholds="metricThresholds"
        :auto-refresh-enabled="autoRefreshEnabled"
        :auto-refresh-countdown="autoRefreshCountdown"
        :fullscreen="isFullscreen"
        :custom-start-time="customStartTime"
        :custom-end-time="customEndTime"
        :active-alert-count="activeAlertCount"
        :pool-warning-count="poolWarningCount"
        :pool-critical-count="poolCriticalCount"
        :paid-fallback-share-pct="cockpitInsights?.fallback_funnel?.paid_fallback_share_pct ?? 0"
        :paid-fallback-cost="cockpitInsights?.fallback_funnel?.paid_fallback_cost ?? 0"
        @update:time-range="onTimeRangeChange"
        @update:platform="onPlatformChange"
        @update:group="onGroupChange"
        @update:query-mode="onQueryModeChange"
        @update:custom-time-range="onCustomTimeRangeChange"
        @refresh="fetchData"
        @open-request-details="handleOpenRequestDetails"
        @open-error-details="openErrorDetails"
        @open-settings="showSettingsDialog = true"
        @open-alert-rules="showAlertRulesCard = true"
        @enter-fullscreen="enterFullscreen"
        @exit-fullscreen="exitFullscreen"
        @jump-to-alerts="jumpToWorkbenchTab('alerts')"
        @jump-to-pools="scrollToPoolSection"
        @reset-filters="resetFilters"
      />

      <!-- Layer 2 + 3: Polymorphic Macro Composition per Variant C Brand -->
      <template v-if="opsEnabled && !(loading && !hasLoadedOnce)">
        <!-- 2C — CALLMODEL NOC ASYMMETRIC 8:4 COMMAND DECK (Trends + Diagnostics Left | Pools + Radar Rail Right) -->
        <div v-if="vcSkinId === '02'" ref="poolSectionRef" class="grid grid-cols-1 items-start gap-5 lg:grid-cols-12">
          <div class="space-y-5 lg:col-span-8">
            <OpsUnifiedTrendCard
              :throughput-points="throughputTrend?.points ?? []"
              :by-platform="throughputTrend?.by_platform ?? []"
              :top-groups="throughputTrend?.top_groups ?? []"
              :loading-trend="loadingTrend"
              :switch-points="switchTrend?.points ?? []"
              :loading-switch-trend="loadingSwitchTrend"
              :switch-time-range="switchTrendTimeRange"
              :error-points="errorTrend?.points ?? []"
              :loading-error-trend="loadingErrorTrend"
              :time-range="timeRange"
              :fullscreen="isFullscreen"
              @select-platform="handleThroughputSelectPlatform"
              @select-group="handleThroughputSelectGroup"
              @open-details="handleOpenRequestDetails"
              @open-request-errors="openErrorDetails('request')"
              @open-upstream-errors="openErrorDetails('upstream')"
            />
            <div v-if="!isFullscreen" class="grid grid-cols-1 gap-4 md:grid-cols-3">
              <OpsLatencyChart :latency-data="latencyHistogram" :loading="loadingLatency" />
              <OpsErrorDistributionChart
                :data="errorDistribution"
                :loading="loadingErrorDistribution"
                @open-details="openErrorDetails('request')"
              />
              <OpsErrorTrendChart
                :points="errorTrend?.points ?? []"
                :loading="loadingErrorTrend"
                :time-range="timeRange"
                @open-request-errors="openErrorDetails('request')"
                @open-upstream-errors="openErrorDetails('upstream')"
              />
            </div>
            <OpsModelHealthCard
              :items="cockpitInsights?.model_health ?? []"
              :loading="loadingCockpitInsights"
              @select-platform="handleThroughputSelectPlatform"
              @open-error-details="openErrorDetails"
            />
          </div>
          <div class="space-y-5 lg:col-span-4">
            <OpsPoolWatermarkFunnelCard
              :pool-watermarks="cockpitInsights?.pool_watermarks ?? []"
              :fallback-funnel="cockpitInsights?.fallback_funnel ?? null"
              :loading="loadingCockpitInsights"
              :platform-filter="platform"
              :group-id-filter="groupId"
              :refresh-token="dashboardRefreshToken"
              @select-platform="handleThroughputSelectPlatform"
              @select-group="handleThroughputSelectGroup"
            />
            <OpsCustomerRadarCard
              :error-users="cockpitInsights?.top_error_users ?? []"
              :loading="loadingCockpitInsights"
              :refresh-token="dashboardRefreshToken"
              @open-error-details="openErrorDetails"
            />
          </div>
        </div>

        <!-- 3C — GALAXYWAVE § 02 / § 03 SYMMETRICAL EXECUTIVE LEDGER PLATES -->
        <div v-else-if="vcSkinId === '03'" ref="poolSectionRef" class="space-y-4">
          <div class="flex items-center gap-2 border-l-4 border-[#1d4ed8] bg-[#edf3ff] px-3.5 py-2 text-xs font-bold text-[#0c1b3a]">
            <span class="font-mono text-[#b45309]">§ 02</span>
            <span>算力池水位与全局吞吐趋势核算</span>
          </div>
          <div class="grid grid-cols-1 items-stretch gap-4 lg:grid-cols-2">
            <OpsPoolWatermarkFunnelCard
              :pool-watermarks="cockpitInsights?.pool_watermarks ?? []"
              :fallback-funnel="cockpitInsights?.fallback_funnel ?? null"
              :loading="loadingCockpitInsights"
              :platform-filter="platform"
              :group-id-filter="groupId"
              :refresh-token="dashboardRefreshToken"
              @select-platform="handleThroughputSelectPlatform"
              @select-group="handleThroughputSelectGroup"
            />
            <OpsUnifiedTrendCard
              :throughput-points="throughputTrend?.points ?? []"
              :by-platform="throughputTrend?.by_platform ?? []"
              :top-groups="throughputTrend?.top_groups ?? []"
              :loading-trend="loadingTrend"
              :switch-points="switchTrend?.points ?? []"
              :loading-switch-trend="loadingSwitchTrend"
              :switch-time-range="switchTrendTimeRange"
              :error-points="errorTrend?.points ?? []"
              :loading-error-trend="loadingErrorTrend"
              :time-range="timeRange"
              :fullscreen="isFullscreen"
              @select-platform="handleThroughputSelectPlatform"
              @select-group="handleThroughputSelectGroup"
              @open-details="handleOpenRequestDetails"
              @open-request-errors="openErrorDetails('request')"
              @open-upstream-errors="openErrorDetails('upstream')"
            />
          </div>
          <div class="flex items-center gap-2 border-l-4 border-[#f59e0b] bg-[#edf3ff] px-3.5 py-2 text-xs font-bold text-[#0c1b3a]">
            <span class="font-mono text-[#1d4ed8]">§ 03</span>
            <span>准入模型服务质量与重点租户巡检</span>
          </div>
          <div class="grid grid-cols-1 items-stretch gap-4 lg:grid-cols-12">
            <div class="lg:col-span-8">
              <OpsModelHealthCard
                :items="cockpitInsights?.model_health ?? []"
                :loading="loadingCockpitInsights"
                @select-platform="handleThroughputSelectPlatform"
                @open-error-details="openErrorDetails"
              />
            </div>
            <div class="lg:col-span-4">
              <OpsCustomerRadarCard
                :error-users="cockpitInsights?.top_error_users ?? []"
                :loading="loadingCockpitInsights"
                :refresh-token="dashboardRefreshToken"
                @open-error-details="openErrorDetails"
              />
            </div>
          </div>
        </div>

        <!-- DEFAULT / 1C — ATELIER PULSE 5:7 + 7:5 FLOATING ISLANDS -->
        <template v-else>
          <div
            ref="poolSectionRef"
            class="grid grid-cols-1 items-stretch gap-5 lg:grid-cols-12"
          >
            <div class="lg:col-span-5">
              <OpsPoolWatermarkFunnelCard
                :pool-watermarks="cockpitInsights?.pool_watermarks ?? []"
                :fallback-funnel="cockpitInsights?.fallback_funnel ?? null"
                :loading="loadingCockpitInsights"
                :platform-filter="platform"
                :group-id-filter="groupId"
                :refresh-token="dashboardRefreshToken"
                @select-platform="handleThroughputSelectPlatform"
                @select-group="handleThroughputSelectGroup"
              />
            </div>
            <div class="lg:col-span-7">
              <OpsUnifiedTrendCard
                :throughput-points="throughputTrend?.points ?? []"
                :by-platform="throughputTrend?.by_platform ?? []"
                :top-groups="throughputTrend?.top_groups ?? []"
                :loading-trend="loadingTrend"
                :switch-points="switchTrend?.points ?? []"
                :loading-switch-trend="loadingSwitchTrend"
                :switch-time-range="switchTrendTimeRange"
                :error-points="errorTrend?.points ?? []"
                :loading-error-trend="loadingErrorTrend"
                :time-range="timeRange"
                :fullscreen="isFullscreen"
                @select-platform="handleThroughputSelectPlatform"
                @select-group="handleThroughputSelectGroup"
                @open-details="handleOpenRequestDetails"
                @open-request-errors="openErrorDetails('request')"
                @open-upstream-errors="openErrorDetails('upstream')"
              />
            </div>
          </div>

          <div class="grid grid-cols-1 items-stretch gap-5 lg:grid-cols-12">
            <div class="lg:col-span-7">
              <OpsModelHealthCard
                :items="cockpitInsights?.model_health ?? []"
                :loading="loadingCockpitInsights"
                @select-platform="handleThroughputSelectPlatform"
                @open-error-details="openErrorDetails"
              />
            </div>
            <div class="lg:col-span-5">
              <OpsCustomerRadarCard
                :error-users="cockpitInsights?.top_error_users ?? []"
                :loading="loadingCockpitInsights"
                :refresh-token="dashboardRefreshToken"
                @open-error-details="openErrorDetails"
              />
            </div>
          </div>
        </template>
      </template>

      <!-- Collapsible Diagnostics Strip (hidden on 2C where it is expanded inline in the left NOC column) -->
      <div
        v-if="opsEnabled && !(loading && !hasLoadedOnce) && !isFullscreen && vcSkinId !== '02'"
        class="rounded-3xl bg-white shadow-sm ring-1 ring-gray-900/5 dark:bg-dark-800 dark:ring-dark-700"
      >
        <div class="flex flex-wrap items-center justify-between gap-3 px-5 py-3">
          <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs">
            <span class="font-bold text-gray-900 dark:text-white">
              {{ t('admin.ops.cockpit.diagnosticsSummary') }}
            </span>
            <span class="font-mono text-gray-500 dark:text-gray-400">
              {{
                t('admin.ops.cockpit.diagnosticsLatencyHint', {
                  p50: overview?.duration?.p50_ms != null ? `${overview.duration.p50_ms}ms` : '-',
                  p95: overview?.duration?.p95_ms != null ? `${overview.duration.p95_ms}ms` : '-',
                  p99: overview?.duration?.p99_ms != null ? `${overview.duration.p99_ms}ms` : '-'
                })
              }}
            </span>
            <span
              class="rounded-full px-2 py-0.5 font-mono text-[11px] font-bold"
              :class="(overview?.error_count_sla ?? 0) > 0
                ? 'bg-rose-100 text-rose-700 dark:bg-rose-900/40 dark:text-rose-300'
                : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'"
            >
              {{ t('admin.ops.cockpit.diagnosticsErrorsHint', { count: overview?.error_count_sla ?? 0 }) }}
            </span>
          </div>

          <button
            type="button"
            class="rounded-xl bg-gray-100 px-3 py-1.5 text-xs font-bold text-gray-700 transition-colors hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-200 dark:hover:bg-dark-600"
            @click="showDiagnosticCharts = !showDiagnosticCharts"
          >
            {{ showDiagnosticCharts ? t('admin.ops.cockpit.diagnosticsCollapse') : t('admin.ops.cockpit.diagnosticsExpand') }}
          </button>
        </div>

        <div
          v-if="showDiagnosticCharts"
          class="grid grid-cols-1 gap-5 border-t border-gray-100 p-5 dark:border-dark-700 md:grid-cols-3"
        >
          <OpsLatencyChart :latency-data="latencyHistogram" :loading="loadingLatency" />
          <OpsErrorDistributionChart
            :data="errorDistribution"
            :loading="loadingErrorDistribution"
            @open-details="openErrorDetails('request')"
          />
          <OpsErrorTrendChart
            :points="errorTrend?.points ?? []"
            :loading="loadingErrorTrend"
            :time-range="timeRange"
            @open-request-errors="openErrorDetails('request')"
            @open-upstream-errors="openErrorDetails('upstream')"
          />
        </div>
      </div>

      <!-- Layer 4: Unified Tabbed Troubleshooting Workbench -->
      <div
        v-if="opsEnabled && !(loading && !hasLoadedOnce) && !isFullscreen"
        ref="workbenchSectionRef"
        class="rounded-3xl bg-white p-5 shadow-sm ring-1 ring-gray-900/5 dark:bg-dark-800 dark:ring-dark-700"
      >
        <div class="mb-4 flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 pb-3 dark:border-dark-700">
          <h2 class="text-sm font-bold text-gray-900 dark:text-white">
            {{ t('admin.ops.cockpit.workbenchTitle') }}
          </h2>
          <div class="inline-flex flex-wrap rounded-xl bg-gray-100 p-1 dark:bg-dark-900">
            <button
              type="button"
              class="rounded-lg px-3 py-1.5 text-xs font-bold transition-colors"
              :class="activeWorkbenchTab === 'failover'
                ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
              @click="activeWorkbenchTab = 'failover'"
            >
              {{ t('admin.ops.cockpit.workbenchTabFailover') }}
            </button>
            <button
              v-if="showAlertEvents"
              type="button"
              class="flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs font-bold transition-colors"
              :class="activeWorkbenchTab === 'alerts'
                ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
              @click="activeWorkbenchTab = 'alerts'"
            >
              <span>{{ t('admin.ops.cockpit.workbenchTabAlerts') }}</span>
              <span
                v-if="activeAlertCount > 0"
                class="rounded-full bg-rose-500 px-1.5 py-0.5 text-[10px] font-bold text-white"
              >
                {{ activeAlertCount }}
              </span>
            </button>
            <button
              type="button"
              class="rounded-lg px-3 py-1.5 text-xs font-bold transition-colors"
              :class="activeWorkbenchTab === 'tokenStats'
                ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
              @click="activeWorkbenchTab = 'tokenStats'"
            >
              {{ t('admin.ops.cockpit.workbenchTabTokenStats') }}
            </button>
            <button
              type="button"
              class="rounded-lg px-3 py-1.5 text-xs font-bold transition-colors"
              :class="activeWorkbenchTab === 'systemLogs'
                ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
                : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
              @click="activeWorkbenchTab = 'systemLogs'"
            >
              {{ t('admin.ops.cockpit.workbenchTabSystemLogs') }}
            </button>
          </div>
        </div>

        <div class="[&>div]:rounded-none [&>div]:bg-transparent [&>div]:p-0 [&>div]:shadow-none [&>div]:ring-0">
          <OpsFailoverHopStatsCard
            v-if="activeWorkbenchTab === 'failover'"
            :platform-filter="platform"
            :group-id-filter="groupId"
            :refresh-token="dashboardRefreshToken"
          />
          <OpsAlertEventsCard v-else-if="activeWorkbenchTab === 'alerts' && showAlertEvents" />
          <OpsOpenAITokenStatsCard
            v-else-if="activeWorkbenchTab === 'tokenStats'"
            :platform-filter="platform"
            :group-id-filter="groupId"
            :refresh-token="dashboardRefreshToken"
          />
          <OpsSystemLogTable
            v-else
            :platform-filter="platform"
            :refresh-token="dashboardRefreshToken"
          />
        </div>
      </div>

      <!-- Settings Dialog (hidden in fullscreen mode) -->
      <template v-if="!isFullscreen">
        <OpsSettingsDialog :show="showSettingsDialog" @close="showSettingsDialog = false" @saved="onSettingsSaved" />

        <BaseDialog :show="showAlertRulesCard" :title="t('admin.ops.alertRules.title')" width="extra-wide" @close="showAlertRulesCard = false">
          <OpsAlertRulesCard />
        </BaseDialog>

        <OpsErrorDetailsModal
          :show="showErrorDetails"
          :time-range="timeRange"
          :custom-start-time="customStartTime"
          :custom-end-time="customEndTime"
          :platform="platform"
          :group-id="groupId"
          :error-type="errorDetailsType"
          :resume-state="resumeListState"
          @update:show="showErrorDetails = $event"
          @openErrorDetail="openError"
        />

        <OpsErrorDetailModal v-model:show="showErrorModal" :error-id="selectedErrorId" :error-type="errorDetailsType" :back-to-list="detailReturnTarget !== null" @back="handleBackToList" />

        <OpsRequestDetailsModal
          v-model="showRequestDetails"
          :time-range="timeRange"
          :preset="requestDetailsPreset"
          :platform="platform"
          :group-id="groupId"
          :resume-state="resumeListState"
          @openErrorDetail="openError"
        />
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useDebounceFn, useIntervalFn } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import BaseDialog from '@/components/common/BaseDialog.vue'
import {
  opsAPI,
  type OpsCockpitInsightsResponse,
  type OpsDashboardOverview,
  type OpsErrorDistributionResponse,
  type OpsErrorTrendResponse,
  type OpsLatencyHistogramResponse,
  type OpsThroughputTrendResponse,
  type OpsMetricThresholds
} from '@/api/admin/ops'
import { useAdminSettingsStore, useAppStore } from '@/stores'
import { resolveOpsCustomTimeRange } from './utils/opsTimeRange'
import { shouldFillHeaderOverview } from './utils/opsSla'
import { getActiveFacadeVariant } from '@/utils/theme.tk'
import { resolveFacadeSkinId } from '@/features/home/marketProfile.tk'
import OpsDashboardHeader from './components/OpsDashboardHeader.vue'
import OpsDashboardSkeleton from './components/OpsDashboardSkeleton.vue'
import OpsPoolWatermarkFunnelCard from './components/OpsPoolWatermarkFunnelCard.vue'
import OpsUnifiedTrendCard from './components/OpsUnifiedTrendCard.vue'
import OpsModelHealthCard from './components/OpsModelHealthCard.vue'
import OpsCustomerRadarCard from './components/OpsCustomerRadarCard.vue'
import OpsErrorDetailModal from './components/OpsErrorDetailModal.vue'
import OpsErrorDistributionChart from './components/OpsErrorDistributionChart.vue'
import OpsErrorDetailsModal from './components/OpsErrorDetailsModal.vue'
import OpsErrorTrendChart from './components/OpsErrorTrendChart.vue'
import OpsLatencyChart from './components/OpsLatencyChart.vue'
import OpsAlertEventsCard from './components/OpsAlertEventsCard.vue'
import OpsOpenAITokenStatsCard from './components/OpsOpenAITokenStatsCard.vue'
import OpsFailoverHopStatsCard from './components/OpsFailoverHopStatsCard.vue'
import OpsSystemLogTable from './components/OpsSystemLogTable.vue'
import OpsRequestDetailsModal, { type OpsRequestDetailsPreset } from './components/OpsRequestDetailsModal.vue'
import OpsSettingsDialog from './components/OpsSettingsDialog.vue'
import OpsAlertRulesCard from './components/OpsAlertRulesCard.vue'

const props = withDefaults(defineProps<{ embedded?: boolean }>(), { embedded: false })
const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const adminSettingsStore = useAdminSettingsStore()
const { t } = useI18n()

const opsEnabled = computed(() => adminSettingsStore.opsMonitoringEnabled)
const vcSkinId = computed(() => (getActiveFacadeVariant() === 'c' ? resolveFacadeSkinId(typeof window !== 'undefined' ? window.location.hostname : '') : null))

type TimeRange = '5m' | '30m' | '1h' | '6h' | '24h' | '7d' | '14d' | '30d' | 'this_month' | 'custom'
const allowedTimeRanges = new Set<TimeRange>(['5m', '30m', '1h', '6h', '24h', '7d', '14d', '30d', 'this_month', 'custom'])
const longWindowTimeRanges = new Set<TimeRange>(['7d', '14d', '30d', 'this_month'])

type QueryMode = 'auto' | 'raw' | 'preagg'
const allowedQueryModes = new Set<QueryMode>(['auto', 'raw', 'preagg'])

const loading = ref(true)
const hasLoadedOnce = ref(false)
const errorMessage = ref('')
const timeRangeHint = ref('')
const lastUpdated = ref<Date | null>(new Date())

const timeRange = ref<TimeRange>('1h')
const platform = ref<string>('')
const groupId = ref<number | null>(null)
const queryMode = ref<QueryMode>('auto')
const customStartTime = ref<string | null>(null)
const customEndTime = ref<string | null>(null)
const switchTrendWindowHours = 5
const switchTrendTimeRange = `${switchTrendWindowHours}h`
const switchTrendWindowMs = switchTrendWindowHours * 60 * 60 * 1000

const QUERY_KEYS = {
  timeRange: 'tr',
  platform: 'platform',
  groupId: 'group_id',
  queryMode: 'mode',
  fullscreen: 'fullscreen',

  // Deep links
  openErrorDetails: 'open_error_details',
  errorType: 'error_type',
  alertRuleId: 'alert_rule_id',
  openAlertRules: 'open_alert_rules'
} as const

const isApplyingRouteQuery = ref(false)
const isSyncingRouteQuery = ref(false)

// Fullscreen mode
const isFullscreen = computed(() => {
  const val = route.query[QUERY_KEYS.fullscreen]
  return val === '1' || val === 'true'
})

function exitFullscreen() {
  const nextQuery = { ...route.query }
  delete nextQuery[QUERY_KEYS.fullscreen]
  router.replace({ query: nextQuery })
}

function enterFullscreen() {
  if (props.embedded) {
    router.push({ path: '/admin/ops', query: { [QUERY_KEYS.fullscreen]: '1' } })
    return
  }
  const nextQuery = { ...route.query, [QUERY_KEYS.fullscreen]: '1' }
  router.replace({ query: nextQuery })
}

function handleKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && isFullscreen.value) {
    exitFullscreen()
  }
}

let dashboardFetchController: AbortController | null = null
let dashboardFetchSeq = 0

function isCanceledRequest(err: unknown): boolean {
  return (
    !!err &&
    typeof err === 'object' &&
    'code' in err &&
    (err as Record<string, unknown>).code === 'ERR_CANCELED'
  )
}

function abortDashboardFetch() {
  if (dashboardFetchController) {
    dashboardFetchController.abort()
    dashboardFetchController = null
  }
}

const readQueryString = (key: string): string => {
  const value = route.query[key]
  if (typeof value === 'string') return value
  if (Array.isArray(value) && typeof value[0] === 'string') return value[0]
  return ''
}

const readQueryNumber = (key: string): number | null => {
  const raw = readQueryString(key)
  if (!raw) return null
  const n = Number.parseInt(raw, 10)
  return Number.isFinite(n) ? n : null
}

const applyRouteQueryToState = () => {
  const nextTimeRange = readQueryString(QUERY_KEYS.timeRange)
  if (nextTimeRange && allowedTimeRanges.has(nextTimeRange as TimeRange)) {
    timeRange.value = nextTimeRange as TimeRange
  }

  platform.value = readQueryString(QUERY_KEYS.platform) || ''

  const groupIdRaw = readQueryNumber(QUERY_KEYS.groupId)
  groupId.value = typeof groupIdRaw === 'number' && groupIdRaw > 0 ? groupIdRaw : null

  const nextMode = readQueryString(QUERY_KEYS.queryMode)
  if (nextMode && allowedQueryModes.has(nextMode as QueryMode)) {
    queryMode.value = nextMode as QueryMode
  } else {
    const fallback = adminSettingsStore.opsQueryModeDefault || 'auto'
    queryMode.value = allowedQueryModes.has(fallback as QueryMode) ? (fallback as QueryMode) : 'auto'
  }

  // Deep links
  const openRules = readQueryString(QUERY_KEYS.openAlertRules)
  if (openRules === '1' || openRules === 'true') {
    showAlertRulesCard.value = true
  }

  const ruleID = readQueryNumber(QUERY_KEYS.alertRuleId)
  if (typeof ruleID === 'number' && ruleID > 0) {
    showAlertRulesCard.value = true
  }

  const openErr = readQueryString(QUERY_KEYS.openErrorDetails)
  if (openErr === '1' || openErr === 'true') {
    const typ = readQueryString(QUERY_KEYS.errorType)
    errorDetailsType.value = typ === 'upstream' ? 'upstream' : 'request'
    showErrorDetails.value = true
  }
}

const buildQueryFromState = () => {
  const next: Record<string, any> = { ...route.query }

  Object.values(QUERY_KEYS).forEach((k) => {
    delete next[k]
  })

  if (timeRange.value !== '1h') next[QUERY_KEYS.timeRange] = timeRange.value
  if (platform.value) next[QUERY_KEYS.platform] = platform.value
  if (typeof groupId.value === 'number' && groupId.value > 0) next[QUERY_KEYS.groupId] = String(groupId.value)
  if (queryMode.value !== 'auto') next[QUERY_KEYS.queryMode] = queryMode.value

  return next
}

const syncQueryToRoute = useDebounceFn(async () => {
  if (props.embedded || isApplyingRouteQuery.value) return
  const nextQuery = buildQueryFromState()

  const curr = route.query as Record<string, any>
  const nextKeys = Object.keys(nextQuery)
  const currKeys = Object.keys(curr)
  const sameLength = nextKeys.length === currKeys.length
  const sameValues = sameLength && nextKeys.every((k) => String(curr[k] ?? '') === String(nextQuery[k] ?? ''))
  if (sameValues) return

  try {
    isSyncingRouteQuery.value = true
    await router.replace({ query: nextQuery })
  } finally {
    isSyncingRouteQuery.value = false
  }
}, 250)

const overview = ref<OpsDashboardOverview | null>(null)
const metricThresholds = ref<OpsMetricThresholds | null>(null)

const throughputTrend = ref<OpsThroughputTrendResponse | null>(null)
const loadingTrend = ref(false)

const switchTrend = ref<OpsThroughputTrendResponse | null>(null)
const loadingSwitchTrend = ref(false)

const latencyHistogram = ref<OpsLatencyHistogramResponse | null>(null)
const loadingLatency = ref(false)

const errorTrend = ref<OpsErrorTrendResponse | null>(null)
const loadingErrorTrend = ref(false)

const errorDistribution = ref<OpsErrorDistributionResponse | null>(null)
const loadingErrorDistribution = ref(false)

const cockpitInsights = ref<OpsCockpitInsightsResponse | null>(null)
const loadingCockpitInsights = ref(false)

type WorkbenchTab = 'failover' | 'alerts' | 'tokenStats' | 'systemLogs'
const activeWorkbenchTab = ref<WorkbenchTab>('failover')
const showDiagnosticCharts = ref(false)
const poolSectionRef = ref<HTMLElement | null>(null)
const workbenchSectionRef = ref<HTMLElement | null>(null)

const activeAlertCount = computed(() => cockpitInsights.value?.active_alert_count ?? 0)
const poolCriticalCount = computed(
  () => (cockpitInsights.value?.pool_watermarks ?? []).filter((p) => p.verdict === 'critical_restock').length
)
const poolWarningCount = computed(
  () => (cockpitInsights.value?.pool_watermarks ?? []).filter((p) => p.verdict === 'warn_restock').length
)

function resetFilters() {
  platform.value = ''
  groupId.value = null
}

function jumpToWorkbenchTab(tab: WorkbenchTab) {
  activeWorkbenchTab.value = tab
  workbenchSectionRef.value?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

function scrollToPoolSection() {
  poolSectionRef.value?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

const selectedErrorId = ref<number | null>(null)
const showErrorModal = ref(false)

const showErrorDetails = ref(false)
const errorDetailsType = ref<'request' | 'upstream'>('request')

const showRequestDetails = ref(false)
const requestDetailsPreset = ref<OpsRequestDetailsPreset>({
  title: '',
  kind: 'all',
  sort: 'created_at_desc'
})

// 记录单条错误详情来自哪个列表，便于"返回列表"时重新打开对应弹窗并保留状态。
type DetailReturnTarget = 'errorList' | 'requestList' | null
const detailReturnTarget = ref<DetailReturnTarget>(null)

// 从详情返回时，列表弹窗应保留上一次的筛选/分页状态而非重置。
const resumeListState = ref(false)

const showSettingsDialog = ref(false)
const showAlertRulesCard = ref(false)

applyRouteQueryToState()

// Auto refresh settings
const showAlertEvents = ref(true)
const showOpenAITokenStats = ref(false)
const autoRefreshEnabled = ref(false)
const autoRefreshIntervalMs = ref(30000) // default 30 seconds
const autoRefreshCountdown = ref(0)

// Used to trigger child component refreshes in a single shared cadence.
const dashboardRefreshToken = ref(0)

// Countdown timer (drives auto refresh; updates every second)
const { pause: pauseCountdown, resume: resumeCountdown } = useIntervalFn(
  () => {
    if (!autoRefreshEnabled.value) return
    if (!opsEnabled.value) return
    if (loading.value) return
    // Don't auto-fetch while the tab is hidden — visibilitychange pauses the
    // countdown, but guard the tick too in case one races the pause.
    if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return

    if (autoRefreshCountdown.value <= 0) {
      // Fetch immediately when the countdown reaches 0.
      // fetchData() will reset the countdown to the full interval.
      fetchData()
      return
    }

    autoRefreshCountdown.value -= 1
  },
  1000,
  { immediate: false }
)

// Load ops dashboard presentation settings from backend.
async function loadDashboardAdvancedSettings() {
  try {
    const settings = await opsAPI.getAdvancedSettings()
    showAlertEvents.value = settings.display_alert_events
    showOpenAITokenStats.value = settings.display_openai_token_stats
    autoRefreshEnabled.value = settings.auto_refresh_enabled
    autoRefreshIntervalMs.value = settings.auto_refresh_interval_seconds * 1000
    autoRefreshCountdown.value = settings.auto_refresh_interval_seconds
  } catch (err) {
    console.error('[OpsDashboard] Failed to load dashboard advanced settings', err)
    showAlertEvents.value = true
    showOpenAITokenStats.value = false
    autoRefreshEnabled.value = false
    autoRefreshIntervalMs.value = 30000
    autoRefreshCountdown.value = 0
  }
}

function handleThroughputSelectPlatform(nextPlatform: string) {
  platform.value = nextPlatform || ''
  groupId.value = null
}

function handleThroughputSelectGroup(nextGroupId: number) {
  const id = Number.isFinite(nextGroupId) && nextGroupId > 0 ? nextGroupId : null
  groupId.value = id
}

function handleOpenRequestDetails(preset?: OpsRequestDetailsPreset) {
  const basePreset: OpsRequestDetailsPreset = {
    title: t('admin.ops.requestDetails.title'),
    kind: 'all',
    sort: 'created_at_desc'
  }

  requestDetailsPreset.value = { ...basePreset, ...(preset ?? {}) }
  if (!requestDetailsPreset.value.title) requestDetailsPreset.value.title = basePreset.title
  // Ensure only one modal visible at a time.
  showErrorDetails.value = false
  showErrorModal.value = false
  showRequestDetails.value = true
}

function openErrorDetails(kind: 'request' | 'upstream') {
  errorDetailsType.value = kind
  // Ensure only one modal visible at a time.
  showRequestDetails.value = false
  showErrorModal.value = false
  showErrorDetails.value = true
}

function onTimeRangeChange(v: string | number | boolean | null) {
  if (typeof v !== 'string') return
  if (!allowedTimeRanges.has(v as TimeRange)) return
  timeRange.value = v as TimeRange
  if (v !== 'custom') timeRangeHint.value = ''
}

function onCustomTimeRangeChange(startTime: string, endTime: string, clamped = false) {
  customStartTime.value = startTime
  customEndTime.value = endTime
  timeRangeHint.value = clamped ? t('admin.ops.customTimeRange.clamped') : ''
  if (clamped) {
    appStore.showInfo(t('admin.ops.customTimeRange.clamped'))
  }
}

async function onSettingsSaved() {
  await loadDashboardAdvancedSettings()
  loadThresholds()
  fetchData()
}

function onPlatformChange(v: string | number | boolean | null) {
  platform.value = typeof v === 'string' ? v : ''
}

function onGroupChange(v: string | number | boolean | null) {
  if (v === null) {
    groupId.value = null
    return
  }
  if (typeof v === 'number') {
    groupId.value = v > 0 ? v : null
    return
  }
  if (typeof v === 'string') {
    const n = Number.parseInt(v, 10)
    groupId.value = Number.isFinite(n) && n > 0 ? n : null
  }
}

function onQueryModeChange(v: string | number | boolean | null) {
  if (typeof v !== 'string') return
  if (!allowedQueryModes.has(v as QueryMode)) return
  queryMode.value = v as QueryMode
}

function openError(id: number) {
  selectedErrorId.value = id
  // 记录来源列表，便于详情页"返回列表"。
  detailReturnTarget.value = showRequestDetails.value ? 'requestList' : showErrorDetails.value ? 'errorList' : null
  // Ensure only one modal visible at a time.
  showErrorDetails.value = false
  showRequestDetails.value = false
  showErrorModal.value = true
}

// 从单条错误详情返回其来源列表，重新打开关联弹窗（保留筛选/分页状态）。
function handleBackToList() {
  const target = detailReturnTarget.value
  resumeListState.value = true
  if (target === 'requestList') {
    showErrorModal.value = false
    showErrorDetails.value = false
    showRequestDetails.value = true
  } else if (target === 'errorList') {
    showErrorModal.value = false
    showRequestDetails.value = false
    showErrorDetails.value = true
  }
  detailReturnTarget.value = null
  // 子组件 watch 在本次 show 变化中消费 resumeState 后复位，保证下次手动打开仍会重置筛选。
  window.setTimeout(() => {
    resumeListState.value = false
  }, 0)
}

function buildApiParams() {
  const params: any = {
    platform: platform.value || undefined,
    group_id: groupId.value ?? undefined,
    mode: queryMode.value
  }

  if (timeRange.value === 'custom') {
    if (customStartTime.value && customEndTime.value) {
      const resolved = resolveOpsCustomTimeRange(customStartTime.value, customEndTime.value)
      if (resolved.ok) {
        params.start_time = resolved.startISO
        params.end_time = resolved.endISO
      } else {
        params.time_range = '1h'
      }
    } else {
      // Safety fallback: avoid sending time_range=custom (backend may not support it)
      params.time_range = '1h'
    }
  } else {
    params.time_range = timeRange.value
  }

  return params
}

function buildSwitchTrendParams() {
  const params: any = {
    platform: platform.value || undefined,
    group_id: groupId.value ?? undefined,
    mode: queryMode.value
  }
  const endTime = new Date()
  const startTime = new Date(endTime.getTime() - switchTrendWindowMs)
  params.start_time = startTime.toISOString()
  params.end_time = endTime.toISOString()
  return params
}

const OPS_HEADER_FILL_MS = 800

async function refreshOverviewWithCancel(
  fetchSeq: number,
  signal: AbortSignal,
  onApplied?: () => void
) {
  if (!opsEnabled.value) return
  try {
    const data = await opsAPI.getDashboardOverview(buildApiParams(), { signal })
    if (fetchSeq !== dashboardFetchSeq) return
    overview.value = data
    onApplied?.()
  } catch (err: any) {
    if (fetchSeq !== dashboardFetchSeq || isCanceledRequest(err)) return
    appStore.showError(err?.message || t('admin.ops.failedToLoadOverview'))
  }
}

async function refreshSwitchTrendWithCancel(fetchSeq: number, signal: AbortSignal) {
  if (!opsEnabled.value) return
  loadingSwitchTrend.value = true
  try {
    const data = await opsAPI.getThroughputTrend(buildSwitchTrendParams(), { signal })
    if (fetchSeq !== dashboardFetchSeq) return
    switchTrend.value = data
  } catch (err: any) {
    if (fetchSeq !== dashboardFetchSeq || isCanceledRequest(err)) return
    switchTrend.value = null
    appStore.showError(err?.message || t('admin.ops.failedToLoadSwitchTrend'))
  } finally {
    if (fetchSeq === dashboardFetchSeq) {
      loadingSwitchTrend.value = false
    }
  }
}

async function refreshThroughputTrendWithCancel(fetchSeq: number, signal: AbortSignal) {
  if (!opsEnabled.value) return
  loadingTrend.value = true
  try {
    const data = await opsAPI.getThroughputTrend(buildApiParams(), { signal })
    if (fetchSeq !== dashboardFetchSeq) return
    throughputTrend.value = data
  } catch (err: any) {
    if (fetchSeq !== dashboardFetchSeq || isCanceledRequest(err)) return
    throughputTrend.value = null
    appStore.showError(err?.message || t('admin.ops.failedToLoadThroughputTrend'))
  } finally {
    if (fetchSeq === dashboardFetchSeq) {
      loadingTrend.value = false
    }
  }
}

async function refreshCoreSnapshotWithCancel(
  fetchSeq: number,
  signal: AbortSignal,
  onOverviewApplied?: () => void
) {
  if (!opsEnabled.value) return
  loadingTrend.value = true
  loadingErrorTrend.value = true
  try {
    const data = await opsAPI.getDashboardSnapshotV2(buildApiParams(), { signal })
    if (fetchSeq !== dashboardFetchSeq) return
    overview.value = data.overview
    onOverviewApplied?.()
    throughputTrend.value = data.throughput_trend
    errorTrend.value = data.error_trend
  } catch (err: any) {
    if (fetchSeq !== dashboardFetchSeq || isCanceledRequest(err)) return
    await Promise.all([
      refreshOverviewWithCancel(fetchSeq, signal, onOverviewApplied),
      refreshThroughputTrendWithCancel(fetchSeq, signal),
      refreshErrorTrendWithCancel(fetchSeq, signal)
    ])
  } finally {
    if (fetchSeq === dashboardFetchSeq) {
      loadingTrend.value = false
      loadingErrorTrend.value = false
    }
  }
}

async function refreshLatencyHistogramWithCancel(fetchSeq: number, signal: AbortSignal) {
  if (!opsEnabled.value) return
  loadingLatency.value = true
  try {
    const data = await opsAPI.getLatencyHistogram(buildApiParams(), { signal })
    if (fetchSeq !== dashboardFetchSeq) return
    latencyHistogram.value = data
  } catch (err: any) {
    if (fetchSeq !== dashboardFetchSeq || isCanceledRequest(err)) return
    latencyHistogram.value = null
    appStore.showError(err?.message || t('admin.ops.failedToLoadLatencyHistogram'))
  } finally {
    if (fetchSeq === dashboardFetchSeq) {
      loadingLatency.value = false
    }
  }
}

async function refreshErrorTrendWithCancel(fetchSeq: number, signal: AbortSignal) {
  if (!opsEnabled.value) return
  loadingErrorTrend.value = true
  try {
    const data = await opsAPI.getErrorTrend(buildApiParams(), { signal })
    if (fetchSeq !== dashboardFetchSeq) return
    errorTrend.value = data
  } catch (err: any) {
    if (fetchSeq !== dashboardFetchSeq || isCanceledRequest(err)) return
    errorTrend.value = null
    appStore.showError(err?.message || t('admin.ops.failedToLoadErrorTrend'))
  } finally {
    if (fetchSeq === dashboardFetchSeq) {
      loadingErrorTrend.value = false
    }
  }
}

async function refreshErrorDistributionWithCancel(fetchSeq: number, signal: AbortSignal) {
  if (!opsEnabled.value) return
  loadingErrorDistribution.value = true
  try {
    const data = await opsAPI.getErrorDistribution(buildApiParams(), { signal })
    if (fetchSeq !== dashboardFetchSeq) return
    errorDistribution.value = data
  } catch (err: any) {
    if (fetchSeq !== dashboardFetchSeq || isCanceledRequest(err)) return
    errorDistribution.value = null
    appStore.showError(err?.message || t('admin.ops.failedToLoadErrorDistribution'))
  } finally {
    if (fetchSeq === dashboardFetchSeq) {
      loadingErrorDistribution.value = false
    }
  }
}

async function refreshCockpitInsightsWithCancel(fetchSeq: number, signal: AbortSignal) {
  if (!opsEnabled.value) return
  loadingCockpitInsights.value = true
  try {
    const data = await opsAPI.getCockpitInsights(buildApiParams(), { signal })
    if (fetchSeq !== dashboardFetchSeq) return
    cockpitInsights.value = data
    if (data.active_alert_count > 0 && showAlertEvents.value && activeWorkbenchTab.value === 'failover') {
      activeWorkbenchTab.value = 'alerts'
    }
  } catch (err: any) {
    if (fetchSeq !== dashboardFetchSeq || isCanceledRequest(err)) return
    console.warn('[OpsDashboard] Failed to load cockpit insights', err)
  } finally {
    if (fetchSeq === dashboardFetchSeq) {
      loadingCockpitInsights.value = false
    }
  }
}

async function refreshDeferredPanels(fetchSeq: number, signal: AbortSignal) {
  if (!opsEnabled.value) return
  await Promise.all([
    refreshLatencyHistogramWithCancel(fetchSeq, signal),
    refreshErrorDistributionWithCancel(fetchSeq, signal)
  ])
}

function isOpsDisabledError(err: unknown): boolean {
  return (
    !!err &&
    typeof err === 'object' &&
    'code' in err &&
    typeof (err as Record<string, unknown>).code === 'string' &&
    (err as Record<string, unknown>).code === 'OPS_DISABLED'
  )
}

async function fetchData() {
  if (!opsEnabled.value) return

  if (timeRange.value === 'custom' && customStartTime.value && customEndTime.value) {
    const resolved = resolveOpsCustomTimeRange(customStartTime.value, customEndTime.value)
    if (!resolved.ok) {
      abortDashboardFetch()
      errorMessage.value = t(`admin.ops.customTimeRange.${resolved.error}`)
      timeRangeHint.value = ''
      loading.value = false
      hasLoadedOnce.value = true
      return
    }
    if (resolved.clamped) {
      timeRangeHint.value = t('admin.ops.customTimeRange.clamped')
    }
  }

  abortDashboardFetch()
  dashboardFetchSeq += 1
  const fetchSeq = dashboardFetchSeq
  dashboardFetchController = new AbortController()

  loading.value = true
  errorMessage.value = ''
  try {
    const signal = dashboardFetchController.signal
    let snapshotDone = false
    let overviewApplied = false
    const markOverviewApplied = () => {
      overviewApplied = true
    }
    const snapshotP = refreshCoreSnapshotWithCancel(fetchSeq, signal, markOverviewApplied).finally(() => {
      snapshotDone = true
    })
    const isLongWindow = longWindowTimeRanges.has(timeRange.value)
    const headerFillP = isLongWindow
      ? Promise.resolve()
      : (async () => {
          await new Promise((resolve) => window.setTimeout(resolve, OPS_HEADER_FILL_MS))
          if (fetchSeq !== dashboardFetchSeq) return
          if (!shouldFillHeaderOverview(snapshotDone, overviewApplied)) return
          await refreshOverviewWithCancel(fetchSeq, signal, markOverviewApplied)
        })()

    if (isLongWindow) {
      await snapshotP
    } else {
      await Promise.race([snapshotP, headerFillP])
    }
    if (fetchSeq !== dashboardFetchSeq) return
    if (overview.value != null || snapshotDone) {
      loading.value = false
      hasLoadedOnce.value = true
      lastUpdated.value = new Date()
    }

    await Promise.all([
      snapshotP,
      headerFillP,
      refreshSwitchTrendWithCancel(fetchSeq, signal),
      refreshCockpitInsightsWithCancel(fetchSeq, signal)
    ])
    if (fetchSeq !== dashboardFetchSeq) return

    lastUpdated.value = new Date()

    // Trigger child component refreshes using the same cadence as the header.
    dashboardRefreshToken.value += 1

    // Reset auto refresh countdown after successful fetch
    if (autoRefreshEnabled.value) {
      autoRefreshCountdown.value = Math.floor(autoRefreshIntervalMs.value / 1000)
    }

    // Defer non-core visual panels to reduce initial blocking.
    void refreshDeferredPanels(fetchSeq, signal)
  } catch (err) {
    if (!isOpsDisabledError(err)) {
      console.error('[ops] failed to fetch dashboard data', err)
      errorMessage.value = t('admin.ops.failedToLoadData')
    }
  } finally {
    if (fetchSeq === dashboardFetchSeq) {
      loading.value = false
      hasLoadedOnce.value = true
    }
  }
}

watch(
  () => [timeRange.value, platform.value, groupId.value, queryMode.value, customStartTime.value, customEndTime.value] as const,
  () => {
    if (isApplyingRouteQuery.value) return
    if (opsEnabled.value) {
      fetchData()
    }
    syncQueryToRoute()
  }
)

watch(
  () => route.query,
  () => {
    if (isSyncingRouteQuery.value) return

    const prevTimeRange = timeRange.value
    const prevPlatform = platform.value
    const prevGroupId = groupId.value

    isApplyingRouteQuery.value = true
    applyRouteQueryToState()
    isApplyingRouteQuery.value = false

    const changed =
      prevTimeRange !== timeRange.value || prevPlatform !== platform.value || prevGroupId !== groupId.value
    if (changed) {
      if (opsEnabled.value) {
        fetchData()
      }
    }
  }
)

onMounted(async () => {
  // Fullscreen mode: listen for ESC key
  window.addEventListener('keydown', handleKeydown)
  // Pause/resume auto-refresh with tab visibility.
  if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', handleOpsVisibility)
  }

  await adminSettingsStore.fetch()
  if (!adminSettingsStore.opsMonitoringEnabled) {
    if (!props.embedded) {
      await router.replace('/admin/settings')
    }
    return
  }

  // Load thresholds configuration
  loadThresholds()

  // Perf: kick off the core dashboard data fetch in parallel with the
  // advanced-settings load instead of serializing behind it. snapshot-v2 does
  // not depend on advanced settings — those only feed display toggles + the
  // auto-refresh countdown applied below — so awaiting them first just burned
  // ~1 RTT of dead time before the first dashboard byte on a cold tab.
  const dataPromise = opsEnabled.value ? fetchData() : null

  // Load auto refresh settings
  await loadDashboardAdvancedSettings()

  if (dataPromise) {
    await dataPromise
  }

  // Start auto refresh if enabled (and the tab is visible)
  if (autoRefreshEnabled.value && (typeof document === 'undefined' || document.visibilityState !== 'hidden')) {
    resumeCountdown()
  }
})

async function loadThresholds() {
  try {
    const thresholds = await opsAPI.getMetricThresholds()
    metricThresholds.value = thresholds || null
  } catch (err) {
    console.warn('[OpsDashboard] Failed to load thresholds', err)
    metricThresholds.value = null
  }
}

// Pause auto-refresh while the tab is hidden; on return, do one catch-up fetch
// and resume the cadence. A backgrounded ops dashboard no longer fans out to
// ~12-15 endpoints every 30s (and no longer re-pays cold aggregation cost each
// minute boundary).
function handleOpsVisibility(): void {
  if (typeof document === 'undefined') return
  if (document.visibilityState === 'hidden') {
    pauseCountdown()
    return
  }
  if (autoRefreshEnabled.value && opsEnabled.value) {
    void fetchData()
    resumeCountdown()
  }
}

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown)
  if (typeof document !== 'undefined') {
    document.removeEventListener('visibilitychange', handleOpsVisibility)
  }
  abortDashboardFetch()
  pauseCountdown()
})

// Watch auto refresh settings changes
watch(autoRefreshEnabled, (enabled) => {
  if (enabled) {
    autoRefreshCountdown.value = Math.floor(autoRefreshIntervalMs.value / 1000)
    // Only start ticking if the tab is currently visible.
    if (typeof document === 'undefined' || document.visibilityState !== 'hidden') {
      resumeCountdown()
    }
  } else {
    pauseCountdown()
    autoRefreshCountdown.value = 0
  }
})

// Reload auto refresh settings after settings dialog is closed
watch(showSettingsDialog, async (show) => {
  if (!show) {
    await loadDashboardAdvancedSettings()
  }
})
</script>
