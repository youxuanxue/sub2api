<template>
  <div class="space-y-6">
    <EmailVerificationGateBanner />
    <div v-if="loading && !stats" class="flex items-center justify-center py-12"><LoadingSpinner /></div>
    <VariantCDashboardPolymorph
      v-else-if="stats && isVariantC && skinId !== '04'"
      :stats="stats"
      :balance="user?.balance || 0"
      :trend="trendData"
      :models="modelStats"
      :recent-usage="recentUsage"
      :loading-charts="loadingCharts"
      :loading-usage="loadingUsage"
      @refresh="refreshAll"
    />
    <template v-else>
      <UserDashboardStats
        v-if="stats"
        :stats="stats"
        :balance="user?.balance || 0"
        :is-simple="authStore.isSimpleMode"
        :platform-quotas="platformQuotas"
      />
      <div
        v-else-if="statsError"
        data-testid="dashboard-stats-error"
        role="alert"
        class="card border border-amber-200 bg-amber-50/80 p-4 dark:border-amber-900/50 dark:bg-amber-950/30"
      >
        <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
          <div class="text-sm text-amber-800 dark:text-amber-200">
            <p class="font-medium">{{ t('dashboard.statsLoadFailed') }}</p>
            <p v-if="statsError !== t('dashboard.statsLoadFailed')" class="mt-0.5 text-xs text-amber-700/90 dark:text-amber-300/80">
              {{ statsError }}
            </p>
          </div>
          <button
            type="button"
            data-testid="dashboard-stats-retry"
            class="btn btn-secondary btn-sm self-start sm:self-auto"
            :disabled="loading"
            @click="loadStats"
          >
            {{ t('common.retry') }}
          </button>
        </div>
      </div>
      <VariantCDashboardSpotlight v-if="isVariantC" :stats="stats" :balance="user?.balance || 0" />
      <UserQuickConnectCard v-else />
      <UserDashboardCharts
        v-model:startDate="startDate"
        v-model:endDate="endDate"
        v-model:granularity="granularity"
        :loading="loadingCharts"
        :trend="trendData"
        :models="modelStats"
        @dateRangeChange="onDashboardDateRangeChange"
        @granularityChange="loadCharts"
        @refresh="refreshAll"
      />
      <AutopilotSavingsCard :summary="autopilotSavings" :loading="loadingAutopilot" />
      <div class="grid grid-cols-1 gap-6 lg:grid-cols-3">
        <div class="lg:col-span-2"><UserDashboardRecentUsage :data="recentUsage" :loading="loadingUsage" /></div>
        <div class="lg:col-span-1"><UserDashboardQuickActions /></div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onActivated } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { usageAPI, type UserDashboardStats as UserStatsType } from '@/api/usage'

defineOptions({ name: 'UserDashboardView' })
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import EmailVerificationGateBanner from '@/components/user/EmailVerificationGateBanner.vue'
import UserDashboardStats from '@/components/user/dashboard/UserDashboardStats.vue'
import UserDashboardCharts from '@/components/user/dashboard/UserDashboardCharts.vue'
import UserDashboardRecentUsage from '@/components/user/dashboard/UserDashboardRecentUsage.vue'
import UserDashboardQuickActions from '@/components/user/dashboard/UserDashboardQuickActions.vue'
import UserQuickConnectCard from '@/components/user/dashboard/UserQuickConnectCard.tk.vue'
import VariantCDashboardSpotlight from '@/components/user/dashboard/VariantCDashboardSpotlight.tk.vue'
import VariantCDashboardPolymorph from '@/components/user/dashboard/VariantCDashboardPolymorph.tk.vue'
import AutopilotSavingsCard from '@/components/user/AutopilotSavingsCard.tk.vue'
import type { UsageLog, TrendDataPoint, ModelStat, PlatformQuotaItem, AutopilotSavingsSummary } from '@/types'
import { getMyPlatformQuotas } from '@/api/user'
import { formatDateLocalInput } from '@/utils/format'
import { extractApiErrorMessage } from '@/utils/apiError'
import { getActiveFacadeVariant } from '@/utils/theme.tk'
import { resolveFacadeSkinId } from '@/features/home/marketProfile.tk'

const { t } = useI18n()
const authStore = useAuthStore()
const isVariantC = computed(() => getActiveFacadeVariant() === 'c')
const skinId = computed(() => resolveFacadeSkinId(typeof window !== 'undefined' ? window.location.hostname : ''))
const user = computed(() => authStore.user)
const stats = ref<UserStatsType | null>(null)
const statsError = ref<string | null>(null)
const loading = ref(false)
const loadingUsage = ref(false)
const loadingCharts = ref(false)
const trendData = ref<TrendDataPoint[]>([])
const modelStats = ref<ModelStat[]>([])
const recentUsage = ref<UsageLog[]>([])
const platformQuotas = ref<PlatformQuotaItem[] | null>(null)
const autopilotSavings = ref<AutopilotSavingsSummary | null>(null)
const loadingAutopilot = ref(false)
let autopilotReqSeq = 0
const browserTimezone = Intl.DateTimeFormat().resolvedOptions().timeZone || undefined

const startDate = ref(formatDateLocalInput(new Date(Date.now() - 6 * 86400000)))
const endDate = ref(formatDateLocalInput(new Date()))
const granularity = ref('day')

const loadStats = async () => {
  loading.value = true
  statsError.value = null
  try {
    await authStore.refreshUser().catch((err) => {
      console.warn('Failed to refresh user profile before dashboard stats:', err)
    })
    stats.value = await usageAPI.getDashboardStats()
  } catch (error) {
    console.error('Failed to load dashboard stats:', error)
    statsError.value = extractApiErrorMessage(error, t('dashboard.statsLoadFailed'))
  } finally {
    loading.value = false
  }
}

const loadCharts = async () => {
  loadingCharts.value = true
  try {
    const res = await Promise.all([
      usageAPI.getDashboardTrend({ start_date: startDate.value, end_date: endDate.value, granularity: granularity.value as any }),
      usageAPI.getDashboardModels({ start_date: startDate.value, end_date: endDate.value })
    ])
    trendData.value = res[0].trend || []
    modelStats.value = res[1].models || []
  } catch (error) {
    console.error('Failed to load charts:', error)
  } finally {
    loadingCharts.value = false
  }
}

const loadRecent = async () => {
  loadingUsage.value = true
  try {
    const res = await usageAPI.getByDateRange(startDate.value, endDate.value)
    recentUsage.value = res.items.slice(0, 5)
  } catch (error) {
    console.error('Failed to load recent usage:', error)
  } finally {
    loadingUsage.value = false
  }
}

const loadPlatformQuotas = async () => {
  try {
    const data = await getMyPlatformQuotas()
    platformQuotas.value = data.platform_quotas ?? []
  } catch (error) {
    console.warn('Failed to load platform quotas:', error)
    platformQuotas.value = []
  }
}

const loadAutopilotSavings = async () => {
  const seq = ++autopilotReqSeq
  loadingAutopilot.value = true
  try {
    const res = await usageAPI.getAutopilotSavings({
      start_date: startDate.value,
      end_date: endDate.value,
      timezone: browserTimezone,
    })
    if (seq !== autopilotReqSeq) return
    autopilotSavings.value = res.summary || null
  } catch (error) {
    if (seq !== autopilotReqSeq) return
    console.warn('Failed to load autopilot savings:', error)
    autopilotSavings.value = null
  } finally {
    if (seq === autopilotReqSeq) loadingAutopilot.value = false
  }
}

const onDashboardDateRangeChange = () => {
  void loadCharts()
  void loadAutopilotSavings()
}

const refreshAll = () => {
  void loadStats()
  void loadCharts()
  void loadRecent()
  void loadPlatformQuotas()
  void loadAutopilotSavings()
}

let lastFetchedAt = 0
const STALE_THRESHOLD_MS = 30_000

onMounted(() => {
  refreshAll()
  lastFetchedAt = Date.now()
})

onActivated(() => {
  if (Date.now() - lastFetchedAt > STALE_THRESHOLD_MS) {
    refreshAll()
    lastFetchedAt = Date.now()
  }
})
</script>
