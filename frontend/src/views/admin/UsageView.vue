<template>
    <div class="space-y-6">
      <HistoricalUsageBilling admin :user-id="filters.user_id" />
      <UsageStatsCards :stats="usageStats" />
      <!-- Charts Section: 1C (3-up 上圈下字 + Wave) / 2C (7:5 Histogram + Semi-Gauges) / 3C (Welded § 02 Ledger Sheet) -->
      <div v-if="vcSkinId === '03'" class="tk-vc3-usage-sheet overflow-hidden rounded-[4px] border border-[#9fb6dc] border-t-[3px] border-t-[#0b2254] bg-white">
        <div class="flex flex-wrap items-center justify-between gap-3 border-b border-[#c9d9f3] bg-[#0b2254] px-4 py-2 text-xs font-semibold text-white">
          <div class="flex items-center gap-2">
            <span class="font-mono text-[#f59e0b]">§ 02</span>
            <span>多维算力消耗结构与趋势核算总表</span>
          </div>
          <span class="font-mono text-[10.5px] text-blue-200">全站对账 · 审计对齐</span>
        </div>
        <div class="flex flex-wrap items-center gap-4 border-b border-[#c9d9f3] bg-[#eef3fc] px-4 py-2.5">
          <div class="flex items-center gap-2">
            <span class="text-xs font-semibold text-[#0b2254]">{{ t('admin.dashboard.timeRange') }}:</span>
            <DateRangePicker
              v-model:start-date="startDate"
              v-model:end-date="endDate"
              @change="onDateRangeChange"
            />
          </div>
          <div class="ml-auto flex items-center gap-2">
            <span class="text-xs font-semibold text-[#0b2254]">{{ t('admin.dashboard.granularity') }}:</span>
            <div class="w-28">
              <Select v-model="granularity" :options="granularityOptions" @change="loadChartData" />
            </div>
          </div>
        </div>
        <div class="border-b border-[#c9d9f3]">
          <TokenUsageTrend :trend-data="trendData" :loading="chartsLoading" />
        </div>
        <div class="border-b border-[#c9d9f3]">
          <ModelDistributionChart
            v-model:source="modelDistributionSource"
            v-model:metric="modelDistributionMetric"
            :model-stats="requestedModelStats"
            :upstream-model-stats="upstreamModelStats"
            :mapping-model-stats="mappingModelStats"
            :loading="modelStatsLoading"
            :show-source-toggle="true"
            :show-metric-toggle="true"
            :start-date="startDate"
            :end-date="endDate"
            :start-ts="getTimeWindowParams()?.start_ts"
            :end-ts="getTimeWindowParams()?.end_ts"
            :filters="breakdownFilters"
          >
            <template #header-actions>
              <button type="button" class="btn btn-secondary px-2.5 py-1 text-xs" data-testid="model-summary-export" @click="openModelExport">
                <Icon name="download" size="sm" class="mr-1" />
                {{ t('usage.exportModelSummary') }}
              </button>
            </template>
          </ModelDistributionChart>
        </div>
        <div class="grid grid-cols-1 divide-y divide-[#c9d9f3] lg:grid-cols-2 lg:divide-x lg:divide-y-0">
          <GroupDistributionChart
            v-model:metric="groupDistributionMetric"
            :group-stats="groupStats"
            :loading="groupStatsLoading"
            :show-metric-toggle="true"
            :start-date="startDate"
            :end-date="endDate"
            :start-ts="getTimeWindowParams()?.start_ts"
            :end-ts="getTimeWindowParams()?.end_ts"
            :filters="breakdownFilters"
          />
          <div ref="endpointChartRef" class="min-w-0">
            <EndpointDistributionChart
              v-model:source="endpointDistributionSource"
              v-model:metric="endpointDistributionMetric"
              :endpoint-stats="inboundEndpointStats"
              :upstream-endpoint-stats="upstreamEndpointStats"
              :endpoint-path-stats="endpointPathStats"
              :loading="endpointStatsLoading"
              :show-source-toggle="true"
              :show-metric-toggle="true"
              :title="t('usage.endpointDistribution')"
              :start-date="startDate"
              :end-date="endDate"
              :start-ts="getTimeWindowParams()?.start_ts"
              :end-ts="getTimeWindowParams()?.end_ts"
              :filters="breakdownFilters"
            />
          </div>
        </div>
      </div>

      <div v-else-if="vcSkinId === '04'" class="space-y-5">
        <div class="rounded-[22px] border border-[#e6defc] bg-gradient-to-r from-[#f8f5ff] to-white p-3.5 shadow-[0_8px_22px_rgba(91,61,245,0.05)]">
          <div class="flex flex-wrap items-center gap-4">
            <div class="flex items-center gap-2">
              <span class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('admin.dashboard.timeRange') }}:</span>
              <DateRangePicker
                v-model:start-date="startDate"
                v-model:end-date="endDate"
                @change="onDateRangeChange"
              />
            </div>
            <div class="ml-auto flex items-center gap-2">
              <span class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('admin.dashboard.granularity') }}:</span>
              <div class="w-28">
                <Select v-model="granularity" :options="granularityOptions" @change="loadChartData" />
              </div>
            </div>
          </div>
        </div>
        <!-- 1C Row 1: 3-up Side-by-Side 上圈下字 Ring Cards -->
        <div class="grid grid-cols-1 items-stretch gap-5 lg:grid-cols-3">
          <ModelDistributionChart
            v-model:source="modelDistributionSource"
            v-model:metric="modelDistributionMetric"
            :model-stats="requestedModelStats"
            :upstream-model-stats="upstreamModelStats"
            :mapping-model-stats="mappingModelStats"
            :loading="modelStatsLoading"
            :show-source-toggle="true"
            :show-metric-toggle="true"
            :start-date="startDate"
            :end-date="endDate"
            :start-ts="getTimeWindowParams()?.start_ts"
            :end-ts="getTimeWindowParams()?.end_ts"
            :filters="breakdownFilters"
          >
            <template #header-actions>
              <button type="button" class="btn btn-secondary px-2 py-1 text-xs" data-testid="model-summary-export" @click="openModelExport">
                <Icon name="download" size="sm" class="mr-1" />
                {{ t('usage.exportModelSummary') }}
              </button>
            </template>
          </ModelDistributionChart>
          <GroupDistributionChart
            v-model:metric="groupDistributionMetric"
            :group-stats="groupStats"
            :loading="groupStatsLoading"
            :show-metric-toggle="true"
            :start-date="startDate"
            :end-date="endDate"
            :start-ts="getTimeWindowParams()?.start_ts"
            :end-ts="getTimeWindowParams()?.end_ts"
            :filters="breakdownFilters"
          />
          <div ref="endpointChartRef" class="flex min-w-0 flex-col [&>*]:flex-1">
            <EndpointDistributionChart
              v-model:source="endpointDistributionSource"
              v-model:metric="endpointDistributionMetric"
              :endpoint-stats="inboundEndpointStats"
              :upstream-endpoint-stats="upstreamEndpointStats"
              :endpoint-path-stats="endpointPathStats"
              :loading="endpointStatsLoading"
              :show-source-toggle="true"
              :show-metric-toggle="true"
              :title="t('usage.endpointDistribution')"
              :start-date="startDate"
              :end-date="endDate"
              :start-ts="getTimeWindowParams()?.start_ts"
              :end-ts="getTimeWindowParams()?.end_ts"
              :filters="breakdownFilters"
            />
          </div>
        </div>
        <!-- 1C Row 2: Full-Width Smooth Area Wave -->
        <TokenUsageTrend :trend-data="trendData" :loading="chartsLoading" />
      </div>

      <div v-else-if="vcSkinId === '02'" class="space-y-4">
        <div class="rounded-xl border border-[#144350] bg-[#0b2229] p-3 text-cyan-50">
          <div class="flex flex-wrap items-center gap-4">
            <div class="flex items-center gap-2">
              <span class="font-mono text-xs uppercase text-cyan-200">{{ t('admin.dashboard.timeRange') }}:</span>
              <DateRangePicker
                v-model:start-date="startDate"
                v-model:end-date="endDate"
                @change="onDateRangeChange"
              />
            </div>
            <div class="ml-auto flex items-center gap-2">
              <span class="font-mono text-xs uppercase text-cyan-200">{{ t('admin.dashboard.granularity') }}:</span>
              <div class="w-28">
                <Select v-model="granularity" :options="granularityOptions" @change="loadChartData" />
              </div>
            </div>
          </div>
        </div>
        <!-- 2C Asymmetric 7:5 Telemetry Workbench -->
        <div class="grid grid-cols-1 items-start gap-5 lg:grid-cols-12">
          <div class="space-y-5 lg:col-span-7">
            <TokenUsageTrend :trend-data="trendData" :loading="chartsLoading" />
            <div ref="endpointChartRef" class="min-w-0">
              <EndpointDistributionChart
                v-model:source="endpointDistributionSource"
                v-model:metric="endpointDistributionMetric"
                :endpoint-stats="inboundEndpointStats"
                :upstream-endpoint-stats="upstreamEndpointStats"
                :endpoint-path-stats="endpointPathStats"
                :loading="endpointStatsLoading"
                :show-source-toggle="true"
                :show-metric-toggle="true"
                :title="t('usage.endpointDistribution')"
                :start-date="startDate"
                :end-date="endDate"
                :start-ts="getTimeWindowParams()?.start_ts"
                :end-ts="getTimeWindowParams()?.end_ts"
                :filters="breakdownFilters"
              />
            </div>
          </div>
          <div class="space-y-5 lg:col-span-5">
            <ModelDistributionChart
              v-model:source="modelDistributionSource"
              v-model:metric="modelDistributionMetric"
              :model-stats="requestedModelStats"
              :upstream-model-stats="upstreamModelStats"
              :mapping-model-stats="mappingModelStats"
              :loading="modelStatsLoading"
              :show-source-toggle="true"
              :show-metric-toggle="true"
              :start-date="startDate"
              :end-date="endDate"
              :start-ts="getTimeWindowParams()?.start_ts"
              :end-ts="getTimeWindowParams()?.end_ts"
              :filters="breakdownFilters"
            >
              <template #header-actions>
                <button type="button" class="btn btn-secondary px-2.5 py-1 text-xs" data-testid="model-summary-export" @click="openModelExport">
                  <Icon name="download" size="sm" class="mr-1" />
                  {{ t('usage.exportModelSummary') }}
                </button>
              </template>
            </ModelDistributionChart>
            <GroupDistributionChart
              v-model:metric="groupDistributionMetric"
              :group-stats="groupStats"
              :loading="groupStatsLoading"
              :show-metric-toggle="true"
              :start-date="startDate"
              :end-date="endDate"
              :start-ts="getTimeWindowParams()?.start_ts"
              :end-ts="getTimeWindowParams()?.end_ts"
              :filters="breakdownFilters"
            />
          </div>
        </div>
      </div>

      <div v-else class="space-y-4">
        <div class="card p-4">
          <div class="flex flex-wrap items-center gap-4">
            <div class="flex items-center gap-2">
              <span class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('admin.dashboard.timeRange') }}:</span>
              <DateRangePicker
                v-model:start-date="startDate"
                v-model:end-date="endDate"
                @change="onDateRangeChange"
              />
            </div>
            <div class="ml-auto flex items-center gap-2">
              <span class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('admin.dashboard.granularity') }}:</span>
              <div class="w-28">
                <Select v-model="granularity" :options="granularityOptions" @change="loadChartData" />
              </div>
            </div>
          </div>
        </div>
        <div class="grid grid-cols-1 gap-6 lg:grid-cols-2">
          <ModelDistributionChart
            v-model:source="modelDistributionSource"
            v-model:metric="modelDistributionMetric"
            :model-stats="requestedModelStats"
            :upstream-model-stats="upstreamModelStats"
            :mapping-model-stats="mappingModelStats"
            :loading="modelStatsLoading"
            :show-source-toggle="true"
            :show-metric-toggle="true"
            :start-date="startDate"
            :end-date="endDate"
            :start-ts="getTimeWindowParams()?.start_ts"
            :end-ts="getTimeWindowParams()?.end_ts"
            :filters="breakdownFilters"
          >
            <template #header-actions>
              <button type="button" class="btn btn-secondary px-2.5 py-1 text-xs" data-testid="model-summary-export" @click="openModelExport">
                <Icon name="download" size="sm" class="mr-1" />
                {{ t('usage.exportModelSummary') }}
              </button>
            </template>
          </ModelDistributionChart>
          <GroupDistributionChart
            v-model:metric="groupDistributionMetric"
            :group-stats="groupStats"
            :loading="groupStatsLoading"
            :show-metric-toggle="true"
            :start-date="startDate"
            :end-date="endDate"
            :start-ts="getTimeWindowParams()?.start_ts"
            :end-ts="getTimeWindowParams()?.end_ts"
            :filters="breakdownFilters"
          />
        </div>
        <div class="grid grid-cols-1 gap-6 lg:grid-cols-2">
          <div ref="endpointChartRef" class="min-h-[360px]">
            <EndpointDistributionChart
              v-model:source="endpointDistributionSource"
              v-model:metric="endpointDistributionMetric"
              :endpoint-stats="inboundEndpointStats"
              :upstream-endpoint-stats="upstreamEndpointStats"
              :endpoint-path-stats="endpointPathStats"
              :loading="endpointStatsLoading"
              :show-source-toggle="true"
              :show-metric-toggle="true"
              :title="t('usage.endpointDistribution')"
              :start-date="startDate"
              :end-date="endDate"
              :start-ts="getTimeWindowParams()?.start_ts"
              :end-ts="getTimeWindowParams()?.end_ts"
              :filters="breakdownFilters"
            />
          </div>
          <TokenUsageTrend :trend-data="trendData" :loading="chartsLoading" />
        </div>
      </div>
      <!-- 明细区：tab 栏 + 筛选 + 内容收进同一张卡片，消除割裂感 -->
      <div class="card">
        <div class="flex flex-wrap items-center border-b border-gray-200 px-2 dark:border-dark-700 sm:px-4">
          <button
            v-for="tab in detailTabs"
            :key="tab.key"
            type="button"
            data-testid="usage-detail-tab"
            class="-mb-px inline-flex items-center gap-1.5 border-b-2 px-3 py-3 text-sm font-medium transition-colors sm:px-4"
            :class="activeTab === tab.key
              ? 'border-primary-500 text-primary-600 dark:text-primary-400'
              : 'border-transparent text-gray-500 hover:border-gray-300 hover:text-gray-700 dark:text-gray-400 dark:hover:border-dark-500 dark:hover:text-gray-200'"
            @click="switchTab(tab.key)"
          >
            <Icon :name="tab.icon" size="sm" />
            {{ tab.label }}
          </button>
        </div>

        <UsageFilters v-model="filters" ref="usageFiltersRef" flat :mode="activeTab" class="border-b border-gray-100 dark:border-dark-700/50" :start-date="startDate" :end-date="endDate" :exporting="exporting" :model-options="modelNameOptions" @change="applyFilters" @refresh="refreshData" @reset="resetFilters" @cleanup="openCleanupDialog" @export="exportToExcel">
          <template #after-reset>
            <div v-if="activeTab !== 'ranking'" class="relative" ref="columnDropdownRef">
              <button
                data-testid="usage-column-settings"
                @click="showColumnDropdown = !showColumnDropdown"
                class="btn btn-secondary px-2 md:px-3"
                :title="t('admin.users.columnSettings')"
              >
                <svg class="h-4 w-4 md:mr-1.5" fill="none" stroke="currentColor" viewBox="0 0 24 24" stroke-width="1.5">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M9 4.5v15m6-15v15m-10.875 0h15.75c.621 0 1.125-.504 1.125-1.125V5.625c0-.621-.504-1.125-1.125-1.125H4.125C3.504 4.5 3 5.004 3 5.625v12.75c0 .621.504 1.125 1.125 1.125z" />
                </svg>
                <span class="hidden md:inline">{{ t('admin.users.columnSettings') }}</span>
              </button>
              <div
                v-if="showColumnDropdown"
                class="absolute right-0 top-full z-50 mt-1 max-h-80 w-48 overflow-y-auto rounded-lg border border-gray-200 bg-white py-1 shadow-lg dark:border-dark-600 dark:bg-dark-800"
              >
                <button
                  v-for="col in currentToggleableColumns"
                  :key="col.key"
                  :data-testid="`usage-column-toggle-${col.key}`"
                  @click="toggleCurrentColumn(col.key)"
                  class="flex w-full items-center justify-between px-4 py-2 text-left text-sm text-gray-700 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700"
                >
                  <span>{{ col.label }}</span>
                  <Icon
                    v-if="isCurrentColumnVisible(col.key)"
                    name="check"
                    size="sm"
                    class="text-primary-500"
                    :stroke-width="2"
                  />
                </button>
              </div>
            </div>
          </template>
        </UsageFilters>

        <div v-show="activeTab === 'usage'" class="overflow-hidden rounded-b-2xl">
          <UsageTable
            flat
            :data="usageLogs"
            :loading="loading"
            :columns="visibleColumns"
            :server-side-sort="true"
            :default-sort-key="'created_at'"
            :default-sort-order="'desc'"
            @sort="handleSort"
            @userClick="handleUserClick"
            @ipGeoBatchFailed="handleIpGeoBatchFailed"
          />
          <Pagination v-if="pagination.total > 0" :page="pagination.page" :total="pagination.total" :page-size="pagination.page_size" @update:page="handlePageChange" @update:pageSize="handlePageSizeChange" />
        </div>
        <div v-show="activeTab === 'errors'" class="overflow-hidden rounded-b-2xl">
          <OpsErrorLogTable
            flat
            :rows="errRows" :total="errTotal" :loading="errLoading"
            :page="errPage" :page-size="errPageSize"
            :visible-column-keys="errVisibleColumnKeys"
            user-clickable
            @userClick="handleUserClick"
            @openErrorDetail="openError"
            @sort="onErrSort"
            @update:page="onErrPage"
            @update:pageSize="onErrPageSize"
            @ipGeoBatchFailed="handleIpGeoBatchFailed" />
        </div>
        <!-- 懒挂载：首次切到该 tab 才请求排行数据，之后随筛选自动刷新 -->
        <div v-if="rankingMounted" v-show="activeTab === 'ranking'" class="overflow-hidden rounded-b-2xl">
          <UserTokenRanking
            ref="rankingRef"
            :start-date="startDate"
            :end-date="endDate"
            :filters="breakdownFilters"
            :model="filters.model"
            @select-user="handleRankingSelectUser"
          />
        </div>
      </div>
      <OpsErrorDetailModal v-model:show="showErrorModal" :error-id="selectedErrorId" :error-type="'request'" />
    </div>
  <ModelUsageExportDialog v-if="modelExportParams" :params="modelExportParams" @close="modelExportParams = null" />
  <UsageExportProgress :show="exportProgress.show" :progress="exportProgress.progress" :current="exportProgress.current" :total="exportProgress.total" :estimated-time="exportProgress.estimatedTime" @cancel="cancelExport" />
  <UsageCleanupDialog
    :show="cleanupDialogVisible"
    :filters="filters"
    :start-date="startDate"
    :end-date="endDate"
    @close="cleanupDialogVisible = false"
  />
  <!-- Balance history modal triggered from usage table user click -->
  <UserBalanceHistoryModal
    :show="showBalanceHistoryModal"
    :user="balanceHistoryUser"
    :hide-actions="true"
    @close="showBalanceHistoryModal = false; balanceHistoryUser = null"
  />
</template>

<script setup lang="ts">
import HistoricalUsageBilling from '@/components/usage/HistoricalUsageBilling.vue'
import { ref, reactive, computed, onMounted, onUnmounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { saveAs } from 'file-saver'
import { useRoute } from 'vue-router'
import { useAppStore } from '@/stores/app'; import { adminAPI } from '@/api/admin'; import { adminUsageAPI } from '@/api/admin/usage'
import { getPersistedPageSize } from '@/composables/usePersistedPageSize'
import { formatReasoningEffort } from '@/utils/format'
import { resolveUsageRequestType, requestTypeToLegacyStream } from '@/utils/usageRequestType'
import Pagination from '@/components/common/Pagination.vue'; import Select from '@/components/common/Select.vue'; import DateRangePicker from '@/components/common/DateRangePicker.vue'
import UsageStatsCards from '@/components/admin/usage/UsageStatsCards.vue'; import UsageFilters from '@/components/admin/usage/UsageFilters.vue'
import UsageTable from '@/components/admin/usage/UsageTable.vue'; import UsageExportProgress from '@/components/admin/usage/UsageExportProgress.vue'
import UserTokenRanking from '@/components/admin/usage/UserTokenRanking.vue'
import ModelUsageExportDialog from '@/components/admin/usage/ModelUsageExportDialog.vue'
import UsageCleanupDialog from '@/components/admin/usage/UsageCleanupDialog.vue'
import UserBalanceHistoryModal from '@/components/admin/user/UserBalanceHistoryModal.vue'
import OpsErrorLogTable from '@/views/admin/ops/components/OpsErrorLogTable.vue'
import OpsErrorDetailModal from '@/views/admin/ops/components/OpsErrorDetailModal.vue'
import { listErrorLogs } from '@/api/admin/ops'
import type { OpsErrorLog } from '@/api/admin/ops'
import ModelDistributionChart from '@/components/charts/ModelDistributionChart.vue'; import GroupDistributionChart from '@/components/charts/GroupDistributionChart.vue'; import TokenUsageTrend from '@/components/charts/TokenUsageTrend.vue'
import EndpointDistributionChart from '@/components/charts/EndpointDistributionChart.vue'
import Icon from '@/components/icons/Icon.vue'
import type { AdminUsageLog, TrendDataPoint, ModelStat, GroupStat, EndpointStat, AdminUser } from '@/types'; import type { AdminUsageStatsResponse, AdminUsageQueryParams } from '@/api/admin/usage'
import type { ModelStatsParams } from '@/api/admin/dashboard'
import { rollingWindowTs } from '@/utils/dashboardWindow.tk'
import { getActiveFacadeVariant } from '@/utils/theme.tk'
import { resolveFacadeSkinId } from '@/features/home/marketProfile.tk'

const vcSkinId = computed(() => (getActiveFacadeVariant() === 'c' ? resolveFacadeSkinId(typeof window !== 'undefined' ? window.location.hostname : '') : null))

const { t } = useI18n()
const appStore = useAppStore()
type DistributionMetric = 'tokens' | 'actual_cost'
type EndpointSource = 'inbound' | 'upstream' | 'path'
type ModelDistributionSource = 'requested' | 'upstream' | 'mapping'
const route = useRoute()
const usageStats = ref<AdminUsageStatsResponse | null>(null); const usageLogs = ref<AdminUsageLog[]>([]); const loading = ref(false); const exporting = ref(false)
const trendData = ref<TrendDataPoint[]>([]); const requestedModelStats = ref<ModelStat[]>([]); const upstreamModelStats = ref<ModelStat[]>([]); const mappingModelStats = ref<ModelStat[]>([]); const groupStats = ref<GroupStat[]>([]); const chartsLoading = ref(false); const groupStatsLoading = ref(false); const modelStatsLoading = ref(false); const granularity = ref<'day' | 'hour'>('hour')
const modelDistributionMetric = ref<DistributionMetric>('tokens')
const modelDistributionSource = ref<ModelDistributionSource>('requested')
const loadedModelSources = reactive<Record<ModelDistributionSource, boolean>>({
  requested: false,
  upstream: false,
  mapping: false,
})
const groupDistributionMetric = ref<DistributionMetric>('tokens')
const endpointDistributionMetric = ref<DistributionMetric>('tokens')
const endpointDistributionSource = ref<EndpointSource>('inbound')
const inboundEndpointStats = ref<EndpointStat[]>([])
const upstreamEndpointStats = ref<EndpointStat[]>([])
const endpointPathStats = ref<EndpointStat[]>([])
const loadedEndpointSources = reactive<Record<EndpointSource, boolean>>({
  inbound: false,
  upstream: false,
  path: false,
})
const endpointStatsLoading = ref(false)
const endpointChartRef = ref<HTMLElement | null>(null)
const endpointStatsActivated = ref(false)
let abortController: AbortController | null = null; let exportAbortController: AbortController | null = null
let endpointObserver: IntersectionObserver | null = null
let chartReqSeq = 0
let statsReqSeq = 0
let endpointStatsReqSeq = 0
let modelStatsReqSeq = 0
let initialChartTimer: number | null = null
const exportProgress = reactive({ show: false, progress: 0, current: 0, total: 0, estimatedTime: '' })
const cleanupDialogVisible = ref(false)
const activePreset = ref<string | null>('last24Hours')
// Set only when another page passes a precise window in the route; rolling
// presets are recalculated per request so refresh keeps meaning "last N hours".
const selectedAbsoluteWindow = ref<{ start_ts: number; end_ts: number } | null>(null)
// Balance history modal state
const showBalanceHistoryModal = ref(false)
const balanceHistoryUser = ref<AdminUser | null>(null)

const getTimeWindowParams = () => selectedAbsoluteWindow.value ?? rollingWindowTs(activePreset.value)

const breakdownFilters = computed(() => {
  const f: Record<string, any> = {}
  if (filters.value.user_id) f.user_id = filters.value.user_id
  if (filters.value.api_key_id) f.api_key_id = filters.value.api_key_id
  if (filters.value.account_id) f.account_id = filters.value.account_id
  if (filters.value.group_id) f.group_id = filters.value.group_id
  if (filters.value.request_type != null) f.request_type = filters.value.request_type
  if (filters.value.native_compaction_v2 != null) f.native_compaction_v2 = filters.value.native_compaction_v2
  if (filters.value.billing_type != null) f.billing_type = filters.value.billing_type
  return f
})

const modelNameOptions = computed(() =>
  Array.from(new Set(requestedModelStats.value.map((m) => m.model).filter(Boolean))).sort()
)

const handleUserClick = async (userId: number) => {
  try {
    const user = await adminAPI.users.getById(userId, true)
    balanceHistoryUser.value = user
    showBalanceHistoryModal.value = true
  } catch {
    appStore.showError(t('admin.usage.failedToLoadUser'))
  }
}

// Drill down from the per-user token ranking: scope the whole usage view to
// that user and jump to the usage-detail tab so the drill-down is visible.
const handleRankingSelectUser = (userId: number, email: string) => {
  filters.value = { ...filters.value, user_id: userId }
  usageFiltersRef.value?.setUserKeyword?.(email || '')
  activeTab.value = 'usage'
  applyFilters()
}

const granularityOptions = computed(() => [{ value: 'day', label: t('admin.dashboard.day') }, { value: 'hour', label: t('admin.dashboard.hour') }])
// Use local timezone to avoid UTC timezone issues
const formatLD = (d: Date) => {
  const year = d.getFullYear()
  const month = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}
const getLast24HoursRangeDates = (): { start: string; end: string } => {
  const end = new Date()
  const start = new Date(end.getTime() - 24 * 60 * 60 * 1000)
  return {
    start: formatLD(start),
    end: formatLD(end)
  }
}
const getGranularityForRange = (start: string, end: string): 'day' | 'hour' => {
  const startTime = new Date(`${start}T00:00:00`).getTime()
  const endTime = new Date(`${end}T00:00:00`).getTime()
  const daysDiff = Math.ceil((endTime - startTime) / (1000 * 60 * 60 * 24))
  return daysDiff <= 1 ? 'hour' : 'day'
}
const defaultRange = getLast24HoursRangeDates()
const startDate = ref(defaultRange.start); const endDate = ref(defaultRange.end)
const filters = ref<AdminUsageQueryParams>({ user_id: undefined, model: undefined, group_id: undefined, request_type: undefined, native_compaction_v2: null, billing_type: null, start_date: startDate.value, end_date: endDate.value })
const pagination = reactive({ page: 1, page_size: getPersistedPageSize(), total: 0 })
const sortState = reactive({
  sort_by: 'created_at',
  sort_order: 'desc' as 'asc' | 'desc'
})

const getSingleQueryValue = (value: string | null | Array<string | null> | undefined): string | undefined => {
  if (Array.isArray(value)) return value.find((item): item is string => typeof item === 'string' && item.length > 0)
  return typeof value === 'string' && value.length > 0 ? value : undefined
}

const getNumericQueryValue = (value: string | null | Array<string | null> | undefined): number | undefined => {
  const raw = getSingleQueryValue(value)
  if (!raw) return undefined
  const parsed = Number(raw)
  return Number.isFinite(parsed) ? parsed : undefined
}

const detectPresetForDateRange = (start: string, end: string): string | null => {
  const presets = [
    'today',
    'yesterday',
    'last24Hours',
    '7days',
    '14days',
    '30days',
    'thisMonth',
    'lastMonth'
  ] as const

  for (const preset of presets) {
    const pickerRange = (() => {
      switch (preset) {
        case 'today': {
          const t = formatLD(new Date())
          return { start: t, end: t }
        }
        case 'yesterday': {
          const d = new Date()
          d.setDate(d.getDate() - 1)
          const yesterday = formatLD(d)
          return { start: yesterday, end: yesterday }
        }
        case 'last24Hours':
          return getLast24HoursRangeDates()
        case '7days': {
          const endDate = formatLD(new Date())
          const d = new Date()
          d.setDate(d.getDate() - 6)
          return { start: formatLD(d), end: endDate }
        }
        case '14days': {
          const endDate = formatLD(new Date())
          const d = new Date()
          d.setDate(d.getDate() - 13)
          return { start: formatLD(d), end: endDate }
        }
        case '30days': {
          const endDate = formatLD(new Date())
          const d = new Date()
          d.setDate(d.getDate() - 29)
          return { start: formatLD(d), end: endDate }
        }
        case 'thisMonth': {
          const now = new Date()
          return { start: formatLD(new Date(now.getFullYear(), now.getMonth(), 1)), end: formatLD(now) }
        }
        case 'lastMonth': {
          const now = new Date()
          return {
            start: formatLD(new Date(now.getFullYear(), now.getMonth() - 1, 1)),
            end: formatLD(new Date(now.getFullYear(), now.getMonth(), 0))
          }
        }
      }
    })()
    if (pickerRange.start === start && pickerRange.end === end) {
      return preset
    }
  }

  return null
}

const applyRouteQueryFilters = () => {
  const queryStartDate = getSingleQueryValue(route.query.start_date)
  const queryEndDate = getSingleQueryValue(route.query.end_date)
  const queryUserId = getNumericQueryValue(route.query.user_id)
  const queryGroupId = getNumericQueryValue(route.query.group_id)
  const queryStartTs = getNumericQueryValue(route.query.start_ts)
  const queryEndTs = getNumericQueryValue(route.query.end_ts)

  if (queryStartTs != null && queryEndTs != null) {
    selectedAbsoluteWindow.value = { start_ts: queryStartTs, end_ts: queryEndTs }
    if (!queryStartDate) {
      startDate.value = formatLD(new Date(queryStartTs))
    }
    if (!queryEndDate) {
      endDate.value = formatLD(new Date(queryEndTs))
    }
  } else {
    selectedAbsoluteWindow.value = null
  }
  if (queryStartDate) {
    startDate.value = queryStartDate
  }
  if (queryEndDate) {
    endDate.value = queryEndDate
  }

  filters.value = {
    ...filters.value,
    user_id: queryUserId,
    group_id: queryGroupId,
    start_date: startDate.value,
    end_date: endDate.value
  }
  activePreset.value = detectPresetForDateRange(startDate.value, endDate.value)
  granularity.value = getGranularityForRange(startDate.value, endDate.value)
}

const loadRouteUserFilterLabel = async () => {
  const requestedUserId = filters.value.user_id
  if (!requestedUserId) return
  const userSearchRevision = usageFiltersRef.value?.getUserSearchRevision?.()

  const routeUserFilterIsCurrent = () => (
    filters.value.user_id === requestedUserId
    && usageFiltersRef.value?.getUserSearchRevision?.() === userSearchRevision
  )

  try {
    const user = await adminAPI.users.getById(requestedUserId, true)
    if (!routeUserFilterIsCurrent()) return
    usageFiltersRef.value?.setUserKeyword?.(user.email || String(requestedUserId))
  } catch {
    if (!routeUserFilterIsCurrent()) return
    usageFiltersRef.value?.setUserKeyword?.(String(requestedUserId))
  }
}

const onDateRangeChange = (range: { startDate: string; endDate: string; preset: string | null }) => {
  startDate.value = range.startDate
  endDate.value = range.endDate
  activePreset.value = range.preset
  selectedAbsoluteWindow.value = null
  filters.value = {
    ...filters.value,
    start_date: range.startDate,
    end_date: range.endDate
  }
  granularity.value = getGranularityForRange(range.startDate, range.endDate)
  applyFilters()
}

const buildUsageListParams = (
  page: number,
  pageSize: number,
  exactTotal: boolean
): AdminUsageQueryParams => {
  const requestType = filters.value.request_type
  const legacyStream = requestType ? requestTypeToLegacyStream(requestType) : filters.value.stream
  return {
    page,
    page_size: pageSize,
    exact_total: exactTotal,
    ...filters.value,
    ...(getTimeWindowParams() ?? {}),
    stream: legacyStream === null ? undefined : legacyStream,
    sort_by: sortState.sort_by,
    sort_order: sortState.sort_order
  }
}

const loadLogs = async () => {
  abortController?.abort(); const c = new AbortController(); abortController = c; loading.value = true
  try {
    const res = await adminAPI.usage.list(
      buildUsageListParams(pagination.page, pagination.page_size, false),
      { signal: c.signal }
    )
    if(!c.signal.aborted) { usageLogs.value = res.items; pagination.total = res.total }
  } catch (error: any) { if(error?.name !== 'AbortError') console.error('Failed to load usage logs:', error) } finally { if(abortController === c) loading.value = false }
}
const loadStats = async (force = false) => {
  const seq = ++statsReqSeq
  try {
    const requestType = filters.value.request_type
    const legacyStream = requestType ? requestTypeToLegacyStream(requestType) : filters.value.stream
    const s = await adminAPI.usage.getStats({
      ...filters.value,
      ...(getTimeWindowParams() ?? {}),
      stream: legacyStream === null ? undefined : legacyStream,
      include_endpoints: 0,
      ...(force ? { nocache: 1 } : {}),
    })
    if (seq !== statsReqSeq) return
    usageStats.value = s
  } catch (error) {
    if (seq !== statsReqSeq) return
    console.error('Failed to load usage stats:', error)
  }
}

const loadEndpointStats = async (force = false) => {
  if (!force && !endpointStatsActivated.value) {
    return
  }
  const source = endpointDistributionSource.value
  if (!force && loadedEndpointSources[source]) {
    return
  }
  const seq = ++endpointStatsReqSeq
  endpointStatsLoading.value = true
  try {
    const requestType = filters.value.request_type
    const legacyStream = requestType ? requestTypeToLegacyStream(requestType) : filters.value.stream
    const s = await adminAPI.usage.getStats({
      ...filters.value,
      ...(getTimeWindowParams() ?? {}),
      stream: legacyStream === null ? undefined : legacyStream,
      include_summary: 0,
      include_endpoints: 1,
      endpoint_source: source,
      ...(force ? { nocache: 1 } : {}),
    })
    if (seq !== endpointStatsReqSeq) return
    if (source === 'inbound') {
      inboundEndpointStats.value = s.endpoints || []
    } else if (source === 'upstream') {
      upstreamEndpointStats.value = s.upstream_endpoints || []
    } else {
      endpointPathStats.value = s.endpoint_paths || []
    }
    loadedEndpointSources[source] = true
  } catch (error) {
    if (seq !== endpointStatsReqSeq) return
    console.error('Failed to load endpoint stats:', error)
    if (source === 'inbound') {
      inboundEndpointStats.value = []
    } else if (source === 'upstream') {
      upstreamEndpointStats.value = []
    } else {
      endpointPathStats.value = []
    }
    loadedEndpointSources[source] = false
  } finally {
    if (seq === endpointStatsReqSeq) endpointStatsLoading.value = false
  }
}

const activateEndpointStats = () => {
  if (endpointStatsActivated.value) return
  endpointStatsActivated.value = true
  void loadEndpointStats(true)
  endpointObserver?.disconnect()
  endpointObserver = null
}

// 失效模型统计缓存:仅标记需要重取,保留旧数据直到新数据到达(避免刷新时图表闪空)。
const invalidateModelStatsCache = () => {
  loadedModelSources.requested = false
  loadedModelSources.upstream = false
  loadedModelSources.mapping = false
}

const invalidateEndpointStatsCache = () => {
  loadedEndpointSources.inbound = false
  loadedEndpointSources.upstream = false
  loadedEndpointSources.path = false
}

const buildModelStatsParams = (source: ModelDistributionSource): ModelStatsParams => {
  const requestType = filters.value.request_type
  const legacyStream = requestType ? requestTypeToLegacyStream(requestType) : filters.value.stream
  return {
    start_date: filters.value.start_date || startDate.value,
    end_date: filters.value.end_date || endDate.value,
    ...(getTimeWindowParams() ?? {}),
    user_id: filters.value.user_id,
    model: filters.value.model || undefined,
    billing_mode: filters.value.billing_mode,
    model_source: source,
    api_key_id: filters.value.api_key_id,
    account_id: filters.value.account_id,
    group_id: filters.value.group_id,
    request_type: requestType,
    stream: legacyStream === null ? undefined : legacyStream,
    native_compaction_v2: filters.value.native_compaction_v2,
    billing_type: filters.value.billing_type,
    upstream_model_mismatch: filters.value.upstream_model_mismatch,
  }
}

const loadModelStats = async (source: ModelDistributionSource, force = false) => {
  if (!force && loadedModelSources[source]) {
    return
  }

  const seq = ++modelStatsReqSeq
  modelStatsLoading.value = true
  try {
    const response = await adminAPI.dashboard.getModelStats(buildModelStatsParams(source))

    if (seq !== modelStatsReqSeq) return

    const models = response.models || []
    if (source === 'requested') {
      requestedModelStats.value = models
    } else if (source === 'upstream') {
      upstreamModelStats.value = models
    } else {
      mappingModelStats.value = models
    }
    loadedModelSources[source] = true
  } catch (error) {
    if (seq !== modelStatsReqSeq) return
    console.error('Failed to load model stats:', error)
    if (source === 'requested') {
      requestedModelStats.value = []
    } else if (source === 'upstream') {
      upstreamModelStats.value = []
    } else {
      mappingModelStats.value = []
    }
    loadedModelSources[source] = false
  } finally {
    if (seq === modelStatsReqSeq) modelStatsLoading.value = false
  }
}

const buildChartSnapshotParams = () => {
  const requestType = filters.value.request_type
  const legacyStream = requestType ? requestTypeToLegacyStream(requestType) : filters.value.stream
  return {
    start_date: filters.value.start_date || startDate.value,
    end_date: filters.value.end_date || endDate.value,
    ...(getTimeWindowParams() ?? {}),
    granularity: granularity.value,
    native_compaction_v2: filters.value.native_compaction_v2,
    user_id: filters.value.user_id,
    model: filters.value.model,
    api_key_id: filters.value.api_key_id,
    account_id: filters.value.account_id,
    group_id: filters.value.group_id,
    request_type: requestType,
    stream: legacyStream === null ? undefined : legacyStream,
    billing_type: filters.value.billing_type,
  }
}

const loadTrendData = async (seq: number) => {
  chartsLoading.value = true
  try {
    const snapshot = await adminAPI.dashboard.getSnapshotV2({
      ...buildChartSnapshotParams(),
      include_stats: false,
      include_trend: true,
      include_model_stats: false,
      include_group_stats: false,
      include_users_trend: false
    })
    if (seq !== chartReqSeq) return
    trendData.value = snapshot.trend || []
  } catch (error) { console.error('Failed to load usage trend data:', error) } finally { if (seq === chartReqSeq) chartsLoading.value = false }
}

const loadGroupStats = async (seq: number) => {
  groupStatsLoading.value = true
  try {
    const snapshot = await adminAPI.dashboard.getSnapshotV2({
      ...buildChartSnapshotParams(),
      include_stats: false,
      include_trend: false,
      include_model_stats: false,
      include_group_stats: true,
      include_users_trend: false
    })
    if (seq !== chartReqSeq) return
    groupStats.value = snapshot.groups || []
  } catch (error) { console.error('Failed to load group distribution data:', error) } finally { if (seq === chartReqSeq) groupStatsLoading.value = false }
}

const loadChartData = async () => {
  const seq = ++chartReqSeq
  await Promise.allSettled([
    loadTrendData(seq),
    loadGroupStats(seq),
  ])
}
const applyFilters = () => {
  pagination.page = 1
  invalidateModelStatsCache()
  invalidateEndpointStatsCache()
  loadLogs()
  loadStats()
  if (endpointStatsActivated.value) loadEndpointStats()
  loadModelStats(modelDistributionSource.value, true)
  loadChartData()
  errPage.value = 1
  if (activeTab.value === 'errors') {
    loadAdminErrors()
  } else {
    errRows.value = []
  }
}
const refreshData = () => {
  invalidateModelStatsCache()
  invalidateEndpointStatsCache()
  loadLogs()
  loadStats(true)
  if (endpointStatsActivated.value) loadEndpointStats(true)
  loadModelStats(modelDistributionSource.value, true)
  loadChartData()
  if (activeTab.value === 'errors') loadAdminErrors()
  if (rankingMounted.value) rankingRef.value?.reload()
}
const resetFilters = () => {
  const range = getLast24HoursRangeDates()
  startDate.value = range.start
  endDate.value = range.end
  activePreset.value = 'last24Hours'
  selectedAbsoluteWindow.value = null
  filters.value = { start_date: startDate.value, end_date: endDate.value, request_type: undefined, native_compaction_v2: null, billing_type: null, billing_mode: undefined }
  granularity.value = getGranularityForRange(startDate.value, endDate.value)
  applyFilters()
}
const handlePageChange = (p: number) => { pagination.page = p; loadLogs() }
const handlePageSizeChange = (s: number) => { pagination.page_size = s; pagination.page = 1; loadLogs() }
const handleSort = (key: string, order: 'asc' | 'desc') => {
  sortState.sort_by = key
  sortState.sort_order = order
  pagination.page = 1
  loadLogs()
}

const handleIpGeoBatchFailed = () => {
  appStore.showError(t('usage.ipGeo.batchFailed'))
}
const modelExportParams = ref<ModelStatsParams | null>(null)
const openModelExport = () => {
  // The chart and report share filters; freeze rolling time windows at opening.
  modelExportParams.value = buildModelStatsParams('requested')
}
const cancelExport = () => exportAbortController?.abort()
const openCleanupDialog = () => { cleanupDialogVisible.value = true }
const getRequestTypeLabel = (log: AdminUsageLog): string => {
  const requestType = resolveUsageRequestType(log)
  if (requestType === 'cyber') return t('usage.cyber')
  if (requestType === 'live') return t('usage.live')
  if (requestType === 'ws_v2') return t('usage.ws')
  if (requestType === 'stream') return t('usage.stream')
  if (requestType === 'sync') return t('usage.sync')
  return t('usage.unknown')
}

const exportToExcel = async () => {
  if (exporting.value) return; exporting.value = true; exportProgress.show = true
  const c = new AbortController(); exportAbortController = c
  try {
    let p = 1; let total = pagination.total; let exportedCount = 0
    const { Workbook } = await import('exceljs')
    const headers = [
      t('usage.time'), t('admin.usage.user'), t('admin.usage.username'), t('usage.apiKeyFilter'),
      t('admin.usage.account'), t('usage.requestedModel'), t('usage.sentUpstreamModel'), t('usage.upstreamResponseModel'), t('usage.upstreamModelMismatch'), t('usage.requestedReasoningEffort'), t('usage.reasoningEffort'), t('admin.usage.group'),
      t('usage.inboundEndpoint'), t('usage.upstreamEndpoint'),
      t('usage.type'),
      t('admin.usage.inputTokens'), t('admin.usage.outputTokens'),
      t('admin.usage.cacheReadTokens'), t('admin.usage.cacheCreationTokens'),
      t('admin.usage.inputCost'), t('admin.usage.outputCost'),
      t('usage.imageInputCost'), t('usage.imageOutputCost'),
      t('admin.usage.cacheReadCost'), t('admin.usage.cacheCreationCost'),
      t('usage.rate'), t('usage.accountMultiplier'), t('usage.original'), t('usage.userBilled'), t('usage.accountBilled'),
      t('usage.firstToken'), t('usage.duration'),
      t('admin.usage.requestId'), t('admin.usage.upstreamRequestId'), t('usage.userAgent'), t('admin.usage.ipAddress')
    ]
    const wb = new Workbook()
    const ws = wb.addWorksheet('Usage')
    ws.addRow(headers)
    while (true) {
      const res = await adminUsageAPI.list(
        buildUsageListParams(p, 100, true),
        { signal: c.signal }
      )
      if (c.signal.aborted) break; if (p === 1) { total = res.total; exportProgress.total = total }
      const rows = (res.items || []).map((log: AdminUsageLog) => [
        log.created_at, log.user?.email || '', log.user?.username?.trim() || '', log.api_key?.name || '', log.account?.name || '', log.model,
        log.upstream_model || log.model, log.upstream_response_model || '', log.upstream_model_mismatch == null ? '' : t(log.upstream_model_mismatch ? 'common.yes' : 'common.no'), formatReasoningEffort(log.reasoning_effort), formatReasoningEffort(log.upstream_reasoning_effort || log.reasoning_effort), log.group?.name || '',
        log.inbound_endpoint || '', log.upstream_endpoint || '', getRequestTypeLabel(log),
        log.input_tokens, log.output_tokens, log.cache_read_tokens, log.cache_creation_tokens,
        log.input_cost ?? 0, log.output_cost ?? 0,
        log.image_input_cost ?? 0, log.image_output_cost ?? 0,
        log.cache_read_cost ?? 0, log.cache_creation_cost ?? 0,
        log.rate_multiplier?.toPrecision(4) || '1.00', (log.account_rate_multiplier ?? 1).toPrecision(4),
        log.total_cost?.toFixed(6) || '0.000000', log.actual_cost?.toFixed(6) || '0.000000',
        ((log.account_stats_cost ?? log.total_cost) * (log.account_rate_multiplier ?? 1)).toFixed(6), log.first_token_ms ?? '', log.duration_ms,
        log.request_id || '', log.upstream_request_id || '', log.user_agent || '', log.ip_address || ''
      ])
      if (rows.length) {
        ws.addRows(rows)
      }
      exportedCount += rows.length
      exportProgress.current = exportedCount
      exportProgress.progress = total > 0 ? Math.min(100, Math.round(exportedCount / total * 100)) : 0
      if (exportedCount >= total || res.items.length < 100) break; p++
    }
    if(!c.signal.aborted) {
      const buffer = await wb.xlsx.writeBuffer()
      if (c.signal.aborted) return
      saveAs(new Blob([new Uint8Array(buffer)], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' }), `usage_${filters.value.start_date}_to_${filters.value.end_date}.xlsx`)
      appStore.showSuccess(t('usage.exportSuccess'))
    }
  } catch (error) { console.error('Failed to export:', error); appStore.showError('Export Failed') }
  finally { if(exportAbortController === c) { exportAbortController = null; exporting.value = false; exportProgress.show = false } }
}

// Column visibility
const ALWAYS_VISIBLE = ['user', 'created_at']
const DEFAULT_HIDDEN_COLUMNS = ['reasoning_effort', 'request_id', 'upstream_request_id', 'user_agent']
const HIDDEN_COLUMNS_KEY = 'usage-hidden-columns'
const HIDDEN_COLUMNS_VERSION_KEY = 'usage-hidden-columns-version'
// 隐藏列版本链：每级只把当级新增列加入隐藏集，不重置用户已显式打开的列。
const HIDDEN_COLUMNS_PREV_VERSION = 'request-id-hidden-by-default'
const HIDDEN_COLUMNS_CURRENT_VERSION = 'upstream-request-id-hidden-by-default'

const allColumns = computed(() => [
  { key: 'user', label: t('admin.usage.user'), sortable: false },
  { key: 'username', label: t('admin.usage.username'), sortable: false },
  { key: 'api_key', label: t('usage.apiKeyFilter'), sortable: false },
  { key: 'account', label: t('admin.usage.account'), sortable: false },
  { key: 'model', label: t('usage.model'), sortable: true },
  { key: 'reasoning_effort', label: t('usage.reasoningEffort'), sortable: false },
  { key: 'endpoint', label: t('usage.endpoint'), sortable: false },
  { key: 'group', label: t('admin.usage.group'), sortable: false },
  { key: 'stream', label: t('usage.type'), sortable: false },
  { key: 'billing_mode', label: t('admin.usage.billingMode'), sortable: false },
  { key: 'tokens', label: t('usage.tokens'), sortable: false },
  { key: 'cost', label: t('usage.cost'), sortable: false },
  { key: 'latency', label: t('usage.latency'), sortable: false },
  { key: 'created_at', label: t('usage.time'), sortable: true },
  { key: 'request_id', label: t('admin.usage.requestId'), sortable: false },
  { key: 'upstream_request_id', label: t('admin.usage.upstreamRequestId'), sortable: false },
  { key: 'user_agent', label: t('usage.userAgent'), sortable: false },
  { key: 'ip_address', label: t('admin.usage.ipAddress'), sortable: false }
])

const hiddenColumns = reactive<Set<string>>(new Set())

const toggleableColumns = computed(() =>
  allColumns.value.filter(col => !ALWAYS_VISIBLE.includes(col.key))
)

const visibleColumns = computed(() =>
  allColumns.value.filter(col =>
    ALWAYS_VISIBLE.includes(col.key) || !hiddenColumns.has(col.key)
  )
)

const isColumnVisible = (key: string) => !hiddenColumns.has(key)

const toggleColumn = (key: string) => {
  if (hiddenColumns.has(key)) {
    hiddenColumns.delete(key)
  } else {
    hiddenColumns.add(key)
  }
  try {
    localStorage.setItem(HIDDEN_COLUMNS_KEY, JSON.stringify([...hiddenColumns]))
    localStorage.setItem(HIDDEN_COLUMNS_VERSION_KEY, HIDDEN_COLUMNS_CURRENT_VERSION)
  } catch (e) {
    console.error('Failed to save columns:', e)
  }
}

// ---- 错误请求 tab 列设置(与用量明细同机制,独立存储) ----
const ERR_ALWAYS_VISIBLE = ['user', 'status', 'created_at', 'actions']
const ERR_DEFAULT_HIDDEN_COLUMNS = ['user_agent']
const ERR_HIDDEN_COLUMNS_KEY = 'usage-error-hidden-columns'

// key 集合须与 OpsErrorLogTable 内部 allColumns 一致
const errAllColumns = computed(() => [
  { key: 'user', label: t('admin.ops.errorLog.user') },
  { key: 'api_key', label: t('admin.ops.errorLog.apiKey') },
  { key: 'account', label: t('admin.ops.errorLog.account') },
  { key: 'platform', label: t('admin.ops.errorLog.platform') },
  { key: 'model', label: t('admin.ops.errorLog.model') },
  { key: 'endpoint', label: t('admin.ops.errorLog.endpoint') },
  { key: 'group', label: t('admin.ops.errorLog.group') },
  { key: 'type', label: t('admin.ops.errorLog.type') },
  { key: 'category', label: t('usage.errors.category') },
  { key: 'status', label: t('admin.ops.errorLog.status') },
  { key: 'message', label: t('admin.ops.errorLog.message') },
  { key: 'created_at', label: t('admin.ops.errorLog.time') },
  { key: 'user_agent', label: t('usage.userAgent') },
  { key: 'client_ip', label: t('admin.ops.errorLog.ip') },
  { key: 'actions', label: t('admin.ops.errorLog.action') },
])

const errHiddenColumns = reactive<Set<string>>(new Set())

const errToggleableColumns = computed(() =>
  errAllColumns.value.filter(col => !ERR_ALWAYS_VISIBLE.includes(col.key))
)

const errVisibleColumnKeys = computed(() =>
  errAllColumns.value
    .filter(col => ERR_ALWAYS_VISIBLE.includes(col.key) || !errHiddenColumns.has(col.key))
    .map(col => col.key)
)

const toggleErrColumn = (key: string) => {
  if (errHiddenColumns.has(key)) {
    errHiddenColumns.delete(key)
  } else {
    errHiddenColumns.add(key)
  }
  try {
    localStorage.setItem(ERR_HIDDEN_COLUMNS_KEY, JSON.stringify([...errHiddenColumns]))
  } catch (e) {
    console.error('Failed to save error columns:', e)
  }
}

const loadSavedErrColumns = () => {
  try {
    const saved = localStorage.getItem(ERR_HIDDEN_COLUMNS_KEY)
    const keys = saved ? (JSON.parse(saved) as string[]) : ERR_DEFAULT_HIDDEN_COLUMNS
    keys.forEach((key) => errHiddenColumns.add(key))
  } catch {
    ERR_DEFAULT_HIDDEN_COLUMNS.forEach((key) => errHiddenColumns.add(key))
  }
}

// 列设置下拉按当前 tab 分发
const currentToggleableColumns = computed(() =>
  activeTab.value === 'errors' ? errToggleableColumns.value : toggleableColumns.value
)
const isCurrentColumnVisible = (key: string) =>
  activeTab.value === 'errors' ? !errHiddenColumns.has(key) : isColumnVisible(key)
const toggleCurrentColumn = (key: string) =>
  activeTab.value === 'errors' ? toggleErrColumn(key) : toggleColumn(key)

const loadSavedColumns = () => {
  try {
    const saved = localStorage.getItem(HIDDEN_COLUMNS_KEY)
    if (saved) {
      (JSON.parse(saved) as string[]).forEach((key) => {
        hiddenColumns.add(key)
      })
      const savedVersion = localStorage.getItem(HIDDEN_COLUMNS_VERSION_KEY)
      if (savedVersion !== HIDDEN_COLUMNS_CURRENT_VERSION) {
        if (savedVersion !== HIDDEN_COLUMNS_PREV_VERSION) {
          hiddenColumns.add('request_id')
        }
        hiddenColumns.add('upstream_request_id')
        localStorage.setItem(HIDDEN_COLUMNS_KEY, JSON.stringify([...hiddenColumns]))
        localStorage.setItem(HIDDEN_COLUMNS_VERSION_KEY, HIDDEN_COLUMNS_CURRENT_VERSION)
      }
    } else {
      DEFAULT_HIDDEN_COLUMNS.forEach((key) => {
        hiddenColumns.add(key)
      })
      localStorage.setItem(HIDDEN_COLUMNS_VERSION_KEY, HIDDEN_COLUMNS_CURRENT_VERSION)
    }
  } catch {
    DEFAULT_HIDDEN_COLUMNS.forEach((key) => {
      hiddenColumns.add(key)
    })
  }
}

// Detail tabs
type DetailTab = 'usage' | 'errors' | 'ranking'
const activeTab = ref<DetailTab>('usage')
const detailTabs = computed(() => [
  { key: 'usage' as const, label: t('usage.tabs.usage'), icon: 'document' as const },
  { key: 'errors' as const, label: t('usage.tabs.errors'), icon: 'exclamationTriangle' as const },
  { key: 'ranking' as const, label: t('usage.tabs.ranking'), icon: 'chart' as const },
])
const usageFiltersRef = ref<InstanceType<typeof UsageFilters> | null>(null)
const rankingMounted = ref(false)
const rankingRef = ref<InstanceType<typeof UserTokenRanking> | null>(null)

const switchTab = (tab: DetailTab) => {
  activeTab.value = tab
  if (tab === 'errors' && errRows.value.length === 0) loadAdminErrors()
  if (tab === 'ranking') rankingMounted.value = true
}

// Error tab state
const errRows = ref<OpsErrorLog[]>([])
const errLoading = ref(false)
const errPage = ref(1)
const errPageSize = ref(20)
const errTotal = ref(0)
const errSortBy = ref('created_at')
const errSortOrder = ref<'asc' | 'desc'>('desc')
const showErrorModal = ref(false)
const selectedErrorId = ref<number | null>(null)

// 注意：'YYYY-MM-DDT00:00:00' 无时区后缀，按本地时区解析后再转 UTC——与页面其它日期处理语义一致，刻意如此，勿改成 'T00:00:00Z'
const toRFC3339 = (d: string | undefined, endOfDay = false): string | undefined =>
  d ? new Date(d + (endOfDay ? 'T23:59:59.999' : 'T00:00:00')).toISOString() : undefined

const loadAdminErrors = async () => {
  errLoading.value = true
  try {
    const timeWindow = getTimeWindowParams()
    const resp = await listErrorLogs({
      page: errPage.value,
      page_size: errPageSize.value,
      view: 'all',
      start_time: timeWindow ? new Date(timeWindow.start_ts).toISOString() : toRFC3339(filters.value.start_date),
      end_time: timeWindow ? new Date(timeWindow.end_ts).toISOString() : toRFC3339(filters.value.end_date, true),
      user_id: filters.value.user_id ?? undefined,
      api_key_id: filters.value.api_key_id ?? undefined,
      account_id: filters.value.account_id ?? undefined,
      group_id: filters.value.group_id ?? undefined,
      model: filters.value.model || undefined,
      phase: filters.value.error_phase || undefined,
      category: filters.value.error_category || undefined,
      status_codes: filters.value.status_code != null ? String(filters.value.status_code) : undefined,
      sort_by: errSortBy.value,
      sort_order: errSortOrder.value,
    })
    errRows.value = resp.items
    errTotal.value = resp.total
  } catch (error) {
    console.error('Failed to load admin errors:', error)
    appStore.showError(t('usage.errors.failedToLoad'))
  } finally {
    errLoading.value = false
  }
}

const onErrSort = (sortBy: string, sortOrder: 'asc' | 'desc') => {
  errSortBy.value = sortBy
  errSortOrder.value = sortOrder
  errPage.value = 1
  loadAdminErrors()
}
const onErrPage = (p: number) => { errPage.value = p; loadAdminErrors() }
const onErrPageSize = (s: number) => { errPageSize.value = s; errPage.value = 1; loadAdminErrors() }
const openError = (id: number) => { selectedErrorId.value = id; showErrorModal.value = true }

const showColumnDropdown = ref(false)
const columnDropdownRef = ref<HTMLElement | null>(null)

const handleColumnClickOutside = (event: MouseEvent) => {
  if (columnDropdownRef.value && !columnDropdownRef.value.contains(event.target as HTMLElement)) {
    showColumnDropdown.value = false
  }
}

onMounted(() => {
  applyRouteQueryFilters()
  void loadRouteUserFilterLabel()
  loadLogs()
  loadStats()
  initialChartTimer = window.setTimeout(() => {
    void loadModelStats(modelDistributionSource.value, true)
    void loadChartData()
    initialChartTimer = null
  }, 120)
  if ('IntersectionObserver' in window) {
    endpointObserver = new IntersectionObserver((entries) => {
      if (entries.some((entry) => entry.isIntersecting)) {
        activateEndpointStats()
      }
    }, { rootMargin: '200px 0px' })
    if (endpointChartRef.value) {
      endpointObserver.observe(endpointChartRef.value)
    }
  } else {
    activateEndpointStats()
  }
  loadSavedColumns()
  loadSavedErrColumns()
  document.addEventListener('click', handleColumnClickOutside)
})
onUnmounted(() => { if (initialChartTimer !== null) window.clearTimeout(initialChartTimer); endpointObserver?.disconnect(); abortController?.abort(); exportAbortController?.abort(); document.removeEventListener('click', handleColumnClickOutside) })

watch(modelDistributionSource, (source) => {
  void loadModelStats(source)
})

watch(endpointDistributionSource, () => {
  if (endpointStatsActivated.value) {
    void loadEndpointStats()
  }
})

defineExpose({ requestedModelStats, refreshData, activateEndpointStats })
</script>
