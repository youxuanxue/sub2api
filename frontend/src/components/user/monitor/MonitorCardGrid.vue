<template>
  <div>
    <!-- Loading -->
    <div
      v-if="loading && items.length === 0"
      class="grid gap-5 grid-cols-1 md:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4"
    >
      <div
        v-for="i in 6"
        :key="i"
        class="p-5 rounded-2xl min-h-[280px] bg-white/70 dark:bg-dark-800/60 border border-gray-200/80 dark:border-dark-700/70 animate-pulse"
      >
        <div class="flex items-start gap-3">
          <div class="w-9 h-9 rounded-xl bg-gray-200 dark:bg-dark-700"></div>
          <div class="flex-1 space-y-2">
            <div class="h-4 w-2/3 rounded bg-gray-200 dark:bg-dark-700"></div>
            <div class="h-3 w-1/2 rounded bg-gray-200 dark:bg-dark-700"></div>
          </div>
          <div class="h-6 w-16 rounded-full bg-gray-200 dark:bg-dark-700"></div>
        </div>
        <div class="mt-5 grid grid-cols-2 gap-2">
          <div class="h-16 rounded-xl bg-gray-100 dark:bg-dark-900/40"></div>
          <div class="h-16 rounded-xl bg-gray-100 dark:bg-dark-900/40"></div>
        </div>
        <div class="mt-6 h-5 w-full rounded bg-gray-100 dark:bg-dark-900/40"></div>
      </div>
    </div>

    <EmptyState
      v-else-if="items.length === 0"
      :title="t('channelStatus.empty.title')"
      :description="t('channelStatus.empty.description')"
    />

    <!-- 2C (02): Dark Obsidian Global Health Masthead + Single-Column Horizontal Statuspage Heartbeat Rows -->
    <div v-else-if="vcSkinId === '02'" class="space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-[#144350] bg-[#06161d] px-5 py-4 text-cyan-50 shadow-[0_14px_30px_rgba(6,22,29,0.2)]">
        <div>
          <p class="font-mono text-[10px] uppercase tracking-[0.14em] text-cyan-300/75">GLOBAL ROUTE HEALTH // REAL-TIME TELEMETRY</p>
          <p class="mt-1 font-mono text-2xl font-bold text-emerald-300 tabular-nums">{{ avgAvailability }}% SLA · {{ items.length }} Active Routes</p>
        </div>
        <div class="flex items-center gap-4 font-mono text-xs">
          <div><span class="text-cyan-300/60">AVG TTFT</span> <b class="ml-1 text-white tabular-nums">{{ avgLatency }}ms</b></div>
          <div><span class="text-cyan-300/60">PROBE</span> <b class="ml-1 text-cyan-300 tabular-nums">60s</b></div>
        </div>
      </div>

      <div class="overflow-hidden rounded-xl border border-[#c5dce2] bg-white shadow-sm divide-y divide-[#e2eef0]">
        <button
          v-for="item in items"
          :key="item.id"
          type="button"
          class="flex w-full flex-col gap-3 px-5 py-4 text-left transition-colors hover:bg-[#f2f9fa] lg:flex-row lg:items-center"
          @click="emit('cardClick', item)"
        >
          <!-- Left: Route & Model -->
          <div class="flex min-w-0 items-center gap-3 lg:w-[290px] lg:shrink-0">
            <span class="h-2.5 w-2.5 shrink-0 rounded-full" :class="item.primary_status === 'operational' ? 'bg-emerald-500 shadow-[0_0_8px_rgba(16,185,129,0.6)]' : 'bg-amber-500'"></span>
            <div class="min-w-0">
              <div class="truncate font-mono text-sm font-bold text-[#082027]">{{ item.name }}</div>
              <div class="mt-0.5 flex items-center gap-1.5 font-mono text-[10px] text-[#4c6f78]">
                <span class="rounded bg-[#e6f5f6] px-1.5 py-0.5 font-semibold text-[#00696e]">{{ displayProviderLabel(item) }}</span>
                <span class="truncate">{{ item.primary_model }}</span>
              </div>
            </div>
          </div>

          <!-- Center: Dense 24-tick Inline Heartbeat Bar -->
          <div class="flex flex-1 items-center gap-[3px]">
            <span
              v-for="(pt, idx) in item.timeline.slice(-28)"
              :key="idx"
              class="h-6 flex-1 rounded-[2px]"
              :class="pt.status === 'operational' ? 'bg-emerald-500/90' : pt.status === 'degraded' ? 'bg-amber-400' : 'bg-rose-500'"
            ></span>
          </div>

          <!-- Right: Monospace Metrics -->
          <div class="flex items-center justify-end gap-5 font-mono text-xs lg:w-[260px] lg:shrink-0">
            <div class="text-right">
              <div class="text-[9px] uppercase text-[#5c7a82]">TTFT</div>
              <div class="font-bold text-[#082027] tabular-nums">{{ item.primary_latency_ms ?? '-' }}ms</div>
            </div>
            <div class="text-right">
              <div class="text-[9px] uppercase text-[#5c7a82]">PING</div>
              <div class="font-bold text-[#00747a] tabular-nums">{{ item.primary_ping_latency_ms ?? '-' }}ms</div>
            </div>
            <div class="min-w-[66px] rounded bg-[#06161d] px-2.5 py-1 text-center font-bold text-emerald-300 tabular-nums">
              {{ (resolveAvailability(item) ?? 99.9).toFixed(2) }}%
            </div>
          </div>
        </button>
      </div>
    </div>

    <!-- 3C (03): Enterprise Sapphire-Header Full-Grid SLA Availability Matrix Table -->
    <div v-else-if="vcSkinId === '03'" class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white shadow-sm">
      <div class="flex flex-wrap items-center justify-between gap-2 border-b-2 border-[#f59e0b] bg-[#0b2254] px-4 py-2.5 text-white">
        <span class="text-xs font-semibold tracking-wide">§ 01 算力通道 SLA 可用率与巡检监测矩阵</span>
        <span class="font-mono text-[11px] text-amber-300">综合可用率 {{ avgAvailability }}% · 监测通道 {{ items.length }} 条</span>
      </div>
      <div class="overflow-x-auto">
        <table class="w-full min-w-[920px] border-collapse text-left text-xs">
          <thead>
            <tr class="bg-[#edf3ff] text-[#0b2254]">
              <th class="border-b border-r border-[#c9d9f3] px-3.5 py-2.5 font-semibold">算力通道名称</th>
              <th class="border-b border-r border-[#c9d9f3] px-3 py-2.5 font-semibold">归属平台</th>
              <th class="border-b border-r border-[#c9d9f3] px-3 py-2.5 font-semibold">主力监测模型</th>
              <th class="border-b border-r border-[#c9d9f3] px-3 py-2.5 text-right font-semibold">对话首字延迟</th>
              <th class="border-b border-r border-[#c9d9f3] px-3 py-2.5 text-right font-semibold">端点探测</th>
              <th class="border-b border-r border-[#c9d9f3] px-3 py-2.5 text-right font-semibold">{{ window }} 可用率</th>
              <th class="border-b border-r border-[#c9d9f3] px-3 py-2.5 font-semibold">近 24h 状态序列</th>
              <th class="border-b border-[#c9d9f3] px-3 py-2.5 text-center font-semibold">运行评级</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="item in items"
              :key="item.id"
              class="cursor-pointer transition-colors hover:bg-[#f4f8ff]"
              @click="emit('cardClick', item)"
            >
              <td class="border-b border-r border-[#d5e0f2] px-3.5 py-3 font-semibold text-[#0b2254]">{{ item.name }}</td>
              <td class="border-b border-r border-[#d5e0f2] px-3 py-3 text-[#334155]">{{ displayProviderLabel(item) }}</td>
              <td class="border-b border-r border-[#d5e0f2] px-3 py-3 font-mono text-[11px] text-[#1d4ed8]">{{ item.primary_model }}</td>
              <td class="border-b border-r border-[#d5e0f2] px-3 py-3 text-right font-mono tabular-nums text-[#0b2254]">{{ item.primary_latency_ms ?? '-' }} ms</td>
              <td class="border-b border-r border-[#d5e0f2] px-3 py-3 text-right font-mono tabular-nums text-[#475569]">{{ item.primary_ping_latency_ms ?? '-' }} ms</td>
              <td class="border-b border-r border-[#d5e0f2] px-3 py-3 text-right font-mono font-bold tabular-nums text-emerald-700">{{ (resolveAvailability(item) ?? 99.9).toFixed(2) }}%</td>
              <td class="border-b border-r border-[#d5e0f2] px-3 py-3">
                <div class="flex h-4 w-36 items-center gap-[2px]">
                  <span
                    v-for="(pt, idx) in item.timeline.slice(-18)"
                    :key="idx"
                    class="h-full flex-1"
                    :class="pt.status === 'operational' ? 'bg-[#1d4ed8]' : pt.status === 'degraded' ? 'bg-[#f59e0b]' : 'bg-rose-600'"
                  ></span>
                </div>
              </td>
              <td class="border-b border-[#d5e0f2] px-3 py-3 text-center">
                <span class="rounded-[3px] border px-2 py-0.5 text-[10px] font-bold" :class="item.primary_status === 'operational' ? 'border-emerald-300 bg-emerald-50 text-emerald-800' : 'border-amber-300 bg-amber-50 text-amber-800'">
                  {{ item.primary_status === 'operational' ? 'AAA 正常' : '波动关注' }}
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- 1C (04): 3-Col Airy Floating Bento Islands & Default -->
    <div
      v-else
      class="grid gap-5 grid-cols-1 md:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4"
    >
      <MonitorCard
        v-for="item in items"
        :key="item.id"
        :item="item"
        :window="window"
        :availability-value="resolveAvailability(item)"
        :countdown-seconds="countdownSeconds"
        :public-platform-names="publicPlatformNames"
        @click="emit('cardClick', item)"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { UserMonitorDetail } from '@/api/channelMonitor'
import { getPublicPlatformLabel, type PublicUserMonitorView } from '@/utils/publicPlatforms'
import { useVcSkinId } from '@/utils/vcSkin.tk'
import EmptyState from '@/components/common/EmptyState.vue'
import MonitorCard from './MonitorCard.vue'

const vcSkinId = useVcSkinId()

const props = defineProps<{
  items: PublicUserMonitorView[]
  window: '7d' | '15d' | '30d'
  countdownSeconds: number
  loading: boolean
  detailCache: Record<number, UserMonitorDetail>
  publicPlatformNames?: boolean
}>()

const emit = defineEmits<{
  (e: 'cardClick', item: PublicUserMonitorView): void
}>()

const { t } = useI18n()

function displayProviderLabel(item: PublicUserMonitorView): string {
  return props.publicPlatformNames ? getPublicPlatformLabel(item.provider) : item.provider
}

const avgAvailability = computed(() => {
  if (!props.items.length) return '99.95'
  const vals = props.items.map((it) => resolveAvailability(it) ?? 99.95)
  return (vals.reduce((a, b) => a + b, 0) / vals.length).toFixed(2)
})

const avgLatency = computed(() => {
  if (!props.items.length) return 0
  const vals = props.items.map((it) => it.primary_latency_ms ?? 0)
  return Math.round(vals.reduce((a, b) => a + b, 0) / vals.length)
})

function resolveAvailability(item: PublicUserMonitorView): number | null {
  if (props.window === '7d') {
    return item.availability_7d ?? null
  }
  const detail = props.detailCache[item.id]
  if (!detail) return null
  const primary = detail.models.find(m => m.model === item.primary_model)
  if (!primary) return null
  return props.window === '15d' ? primary.availability_15d ?? null : primary.availability_30d ?? null
}
</script>
