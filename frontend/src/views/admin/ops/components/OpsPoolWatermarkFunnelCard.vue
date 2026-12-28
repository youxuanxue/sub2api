<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type {
  OpsCockpitFallbackFunnel,
  OpsCockpitPoolWatermarkItem,
  OpsPoolWatermarkVerdict
} from '@/api/admin/ops'
import { getPlatformLabel } from '@/composables/usePlatformOptions'
import { getActiveVcSkinId } from '@/utils/vcSkin.tk'
import { formatNumber } from '@/utils/format'
import OpsConcurrencyCard from './OpsConcurrencyCard.vue'

function displayPlatformLabel(platform: string): string {
  if (getActiveVcSkinId() === '03' && platform === 'newapi') return '国产扩展引擎'
  return getPlatformLabel(platform)
}

interface Props {
  poolWatermarks: OpsCockpitPoolWatermarkItem[]
  fallbackFunnel: OpsCockpitFallbackFunnel | null
  loading: boolean
  platformFilter?: string
  groupIdFilter?: number | null
  refreshToken: number
}

const props = withDefaults(defineProps<Props>(), {
  platformFilter: '',
  groupIdFilter: null
})

const emit = defineEmits<{
  (e: 'selectPlatform', platform: string): void
  (e: 'selectGroup', groupId: number): void
}>()

const { t } = useI18n()

type LeftTab = 'watermark' | 'concurrency'
const activeTab = ref<LeftTab>('watermark')

const tierMap = computed(() => {
  const map = new Map<string, { requests: number; share_pct: number; actual_cost: number }>()
  for (const tier of props.fallbackFunnel?.tiers ?? []) {
    map.set(tier.tier, tier)
  }
  return map
})

const tier1 = computed(() => tierMap.value.get('tier1_free_oauth') ?? { requests: 0, share_pct: 0, actual_cost: 0 })
const tier2 = computed(() => tierMap.value.get('tier2_direct_grant') ?? { requests: 0, share_pct: 0, actual_cost: 0 })
const tier3 = computed(() => tierMap.value.get('tier3_paid_fallback') ?? { requests: 0, share_pct: 0, actual_cost: 0 })

const hasFunnelTraffic = computed(() => (props.fallbackFunnel?.total_requests ?? 0) > 0)
const isPaidFallbackElevated = computed(() => (props.fallbackFunnel?.paid_fallback_share_pct ?? 0) >= 25)

function formatCost(v?: number | null): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '$0.00'
  if (v >= 100) return `$${v.toFixed(1)}`
  return `$${v.toFixed(2)}`
}

function getVerdictBadgeClass(verdict: OpsPoolWatermarkVerdict): string {
  switch (verdict) {
    case 'critical_restock':
      return 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300'
    case 'warn_restock':
      return 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300'
    case 'self_healing_watch':
      return 'bg-sky-100 text-sky-700 dark:bg-sky-900/40 dark:text-sky-300'
    default:
      return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
  }
}

function getVerdictBarClass(verdict: OpsPoolWatermarkVerdict): string {
  switch (verdict) {
    case 'critical_restock':
      return 'bg-red-500'
    case 'warn_restock':
      return 'bg-amber-500'
    case 'self_healing_watch':
      return 'bg-sky-500'
    default:
      return 'bg-emerald-500'
  }
}

function getVerdictLabel(item: OpsCockpitPoolWatermarkItem): string {
  switch (item.verdict) {
    case 'critical_restock':
      return t('admin.ops.cockpit.poolCriticalRestock', { count: Math.max(1, item.suggested_add_accounts) })
    case 'warn_restock':
      return t('admin.ops.cockpit.poolWarnRestock', { count: Math.max(1, item.suggested_add_accounts) })
    case 'self_healing_watch':
      return t('admin.ops.cockpit.poolSelfHealing')
    default:
      return t('admin.ops.cockpit.poolHealthy')
  }
}

function handlePoolClick(item: OpsCockpitPoolWatermarkItem) {
  if (item.platform) {
    emit('selectPlatform', item.platform)
  }
  if (item.group_id > 0) {
    emit('selectGroup', item.group_id)
  }
}
</script>

<template>
  <div class="flex h-full flex-col rounded-3xl bg-white p-5 shadow-sm ring-1 ring-gray-900/5 dark:bg-dark-800 dark:ring-dark-700">
    <!-- Segmented Header Tabs -->
    <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
      <div class="inline-flex rounded-xl bg-gray-100 p-1 dark:bg-dark-900">
        <button
          type="button"
          class="rounded-lg px-3 py-1.5 text-xs font-bold transition-colors"
          :class="activeTab === 'watermark'
            ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
            : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
          @click="activeTab = 'watermark'"
        >
          {{ t('admin.ops.cockpit.poolTabWatermark') }}
        </button>
        <button
          type="button"
          class="rounded-lg px-3 py-1.5 text-xs font-bold transition-colors"
          :class="activeTab === 'concurrency'
            ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
            : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
          @click="activeTab = 'concurrency'"
        >
          {{ t('admin.ops.cockpit.poolTabConcurrency') }}
        </button>
      </div>

      <span
        v-if="activeTab === 'watermark' && poolWatermarks.length > 0"
        class="text-[11px] font-semibold text-gray-400 dark:text-gray-500"
      >
        {{ poolWatermarks.length }} pools
      </span>
    </div>

    <!-- Tab 1: Pool Watermarks + 3-Tier Cost Funnel -->
    <div v-if="activeTab === 'watermark'" class="flex min-h-0 flex-1 flex-col gap-4">
      <!-- 3-Tier Cost Funnel Strip -->
      <div class="rounded-2xl bg-gray-50 p-3.5 dark:bg-dark-900">
        <div class="mb-2 flex items-center justify-between gap-2">
          <span class="text-[11px] font-bold uppercase tracking-wider text-gray-500 dark:text-gray-400">
            {{ t('admin.ops.cockpit.fallbackFunnelTitle') }}
          </span>
          <span
            v-if="hasFunnelTraffic"
            class="rounded-full px-2 py-0.5 text-[11px] font-bold"
            :class="isPaidFallbackElevated
              ? 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300'
              : 'bg-gray-200/80 text-gray-700 dark:bg-dark-700 dark:text-gray-300'"
          >
            {{ t('admin.ops.cockpit.fallbackPaidShare') }} {{ (fallbackFunnel?.paid_fallback_share_pct ?? 0).toFixed(1) }}% · {{ formatCost(fallbackFunnel?.paid_fallback_cost) }}
          </span>
        </div>

        <template v-if="hasFunnelTraffic">
          <!-- Stacked Progress Bar -->
          <div class="flex h-2.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700">
            <div
              v-if="tier1.share_pct > 0"
              class="h-full bg-emerald-500 transition-all"
              :style="{ width: `${tier1.share_pct}%` }"
              :title="`${t('admin.ops.cockpit.fallbackTier1')}: ${tier1.share_pct.toFixed(1)}%`"
            />
            <div
              v-if="tier2.share_pct > 0"
              class="h-full bg-blue-500 transition-all"
              :style="{ width: `${tier2.share_pct}%` }"
              :title="`${t('admin.ops.cockpit.fallbackTier2')}: ${tier2.share_pct.toFixed(1)}%`"
            />
            <div
              v-if="tier3.share_pct > 0"
              class="h-full bg-amber-500 transition-all"
              :style="{ width: `${tier3.share_pct}%` }"
              :title="`${t('admin.ops.cockpit.fallbackTier3')}: ${tier3.share_pct.toFixed(1)}%`"
            />
          </div>

          <div class="mt-2.5 grid grid-cols-3 gap-2 text-[11px]">
            <div class="flex items-center gap-1.5 truncate">
              <span class="h-2 w-2 shrink-0 rounded-full bg-emerald-500" />
              <span class="truncate text-gray-500 dark:text-gray-400">{{ t('admin.ops.cockpit.fallbackTier1') }}</span>
              <span class="font-bold text-gray-900 dark:text-white">{{ tier1.share_pct.toFixed(0) }}%</span>
            </div>
            <div class="flex items-center gap-1.5 truncate">
              <span class="h-2 w-2 shrink-0 rounded-full bg-blue-500" />
              <span class="truncate text-gray-500 dark:text-gray-400">{{ t('admin.ops.cockpit.fallbackTier2') }}</span>
              <span class="font-bold text-gray-900 dark:text-white">{{ tier2.share_pct.toFixed(0) }}%</span>
            </div>
            <div class="flex items-center gap-1.5 truncate">
              <span class="h-2 w-2 shrink-0 rounded-full bg-amber-500" />
              <span class="truncate text-gray-500 dark:text-gray-400">{{ t('admin.ops.cockpit.fallbackTier3') }}</span>
              <span class="font-bold text-gray-900 dark:text-white">{{ tier3.share_pct.toFixed(0) }}%</span>
            </div>
          </div>
        </template>
        <div v-else class="text-xs text-gray-400 dark:text-gray-500">
          {{ t('admin.ops.cockpit.fallbackNoTraffic') }}
        </div>
      </div>

      <!-- Pool Watermarks List -->
      <div class="flex min-h-0 flex-1 flex-col">
        <div class="mb-2 flex items-center justify-between">
          <span class="text-[11px] font-bold uppercase tracking-wider text-gray-500 dark:text-gray-400">
            {{ t('admin.ops.cockpit.poolWatermarkTitle') }}
          </span>
        </div>

        <div v-if="loading && poolWatermarks.length === 0" class="space-y-2.5">
          <div v-for="n in 4" :key="n" class="h-14 animate-pulse rounded-xl bg-gray-100 dark:bg-dark-900" />
        </div>

        <div v-else-if="poolWatermarks.length === 0" class="flex flex-1 items-center justify-center rounded-2xl bg-gray-50 p-6 text-xs text-gray-400 dark:bg-dark-900">
          {{ t('admin.ops.cockpit.poolEmpty') }}
        </div>

        <div v-else class="max-h-[260px] space-y-2 overflow-y-auto pr-1">
          <button
            v-for="item in poolWatermarks"
            :key="`${item.platform}-${item.group_id}`"
            type="button"
            class="w-full rounded-xl bg-gray-50 p-2.5 text-left transition-colors hover:bg-gray-100 dark:bg-dark-900 dark:hover:bg-dark-700/70"
            :title="item.summary_cn"
            @click="handlePoolClick(item)"
          >
            <div class="flex items-center justify-between gap-2">
              <div class="flex min-w-0 items-center gap-1.5">
                <span class="shrink-0 whitespace-nowrap rounded bg-gray-200 px-1.5 py-0.5 text-[10px] font-bold uppercase text-gray-700 dark:bg-dark-700 dark:text-gray-300">
                  {{ displayPlatformLabel(item.platform) }}
                </span>
                <span class="truncate text-xs font-bold text-gray-900 dark:text-white">
                  {{ item.group_name }}
                </span>
              </div>
              <span
                class="shrink-0 rounded-full px-2 py-0.5 text-[10px] font-bold"
                :class="getVerdictBadgeClass(item.verdict)"
              >
                {{ getVerdictLabel(item) }}
              </span>
            </div>

            <div class="mt-2 flex items-center gap-2">
              <div class="h-1.5 flex-1 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700">
                <div
                  class="h-full rounded-full transition-all"
                  :class="getVerdictBarClass(item.verdict)"
                  :style="{ width: `${Math.min(100, Math.max(0, item.healthy_ratio))}%` }"
                />
              </div>
              <span class="shrink-0 font-mono text-[11px] font-bold text-gray-700 dark:text-gray-200">
                {{ formatNumber(item.healthy_schedulable) }}/{{ formatNumber(item.total_accounts) }}
              </span>
            </div>

            <div class="mt-1.5 flex flex-wrap items-center gap-x-2.5 gap-y-1 text-[10px] text-gray-500 dark:text-gray-400">
              <span v-if="item.recovering_within_60m > 0" class="font-semibold text-sky-600 dark:text-sky-400">
                {{ t('admin.ops.cockpit.poolRecovering60m', { count: item.recovering_within_60m }) }}
              </span>
              <span v-if="item.hard_unavailable > 0" class="font-semibold text-rose-600 dark:text-rose-400">
                {{ t('admin.ops.cockpit.poolHardUnavail', { count: item.hard_unavailable }) }}
              </span>
              <span v-if="item.seats > 0">
                {{ t('admin.ops.cockpit.poolLoad', { pct: item.load_rate_pct.toFixed(0) }) }}
                ({{ item.in_flight }}/{{ item.seats }})
              </span>
            </div>
          </button>
        </div>
      </div>
    </div>

    <!-- Tab 2: Live Concurrency & Queue (existing OpsConcurrencyCard) -->
    <div v-else class="min-h-0 flex-1 overflow-y-auto [&>div]:p-0 [&>div]:shadow-none [&>div]:ring-0">
      <OpsConcurrencyCard
        :platform-filter="platformFilter"
        :group-id-filter="groupIdFilter"
        :refresh-token="refreshToken"
      />
    </div>
  </div>
</template>
