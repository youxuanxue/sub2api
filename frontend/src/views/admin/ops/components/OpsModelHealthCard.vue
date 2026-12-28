<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { OpsCockpitModelHealthItem } from '@/api/admin/ops'
import { getPlatformLabel } from '@/composables/usePlatformOptions'
import { getActiveVcSkinId } from '@/utils/vcSkin.tk'
import { formatNumber } from '@/utils/format'

function displayPlatformLabel(platform: string): string {
  if (getActiveVcSkinId() === '03' && platform === 'newapi') return '国产扩展引擎'
  return getPlatformLabel(platform)
}

interface Props {
  items: OpsCockpitModelHealthItem[]
  loading: boolean
}

defineProps<Props>()

const emit = defineEmits<{
  (e: 'selectPlatform', platform: string): void
  (e: 'openErrorDetails', kind: 'request' | 'upstream'): void
}>()

const { t } = useI18n()

function getSlaBadgeClass(sla: number): string {
  if (sla >= 99.5) return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
  if (sla >= 98) return 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300'
  return 'bg-rose-100 text-rose-700 dark:bg-rose-900/40 dark:text-rose-300'
}

function formatMs(v?: number | null): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—'
  if (v >= 1000) return `${(v / 1000).toFixed(1)}s`
  return `${Math.round(v)}ms`
}

function formatTps(v?: number | null): string {
  if (typeof v !== 'number' || !Number.isFinite(v)) return '—'
  return `${v.toFixed(1)}`
}
</script>

<template>
  <div class="flex h-full flex-col rounded-3xl bg-white p-5 shadow-sm ring-1 ring-gray-900/5 dark:bg-dark-800 dark:ring-dark-700">
    <div class="mb-3 flex items-center justify-between gap-2">
      <div>
        <h3 class="text-sm font-bold text-gray-900 dark:text-white">
          {{ t('admin.ops.cockpit.modelHealthTitle') }}
        </h3>
        <p class="mt-0.5 text-[11px] text-gray-400 dark:text-gray-500">
          {{ t('admin.ops.cockpit.modelHealthSubtitle') }}
        </p>
      </div>
      <span class="rounded-full bg-gray-100 px-2.5 py-0.5 text-[11px] font-bold text-gray-600 dark:bg-dark-700 dark:text-gray-300">
        {{ items.length }}
      </span>
    </div>

    <div v-if="loading && items.length === 0" class="space-y-2">
      <div v-for="n in 6" :key="n" class="h-9 animate-pulse rounded-xl bg-gray-100 dark:bg-dark-900" />
    </div>

    <div
      v-else-if="items.length === 0"
      class="flex flex-1 items-center justify-center rounded-2xl bg-gray-50 p-8 text-xs text-gray-400 dark:bg-dark-900"
    >
      {{ t('admin.ops.cockpit.modelHealthEmpty') }}
    </div>

    <div v-else class="overflow-x-auto">
      <table class="w-full text-left text-xs">
        <thead>
          <tr class="border-b border-gray-100 text-[10px] font-bold uppercase tracking-wider text-gray-400 dark:border-dark-700">
            <th class="pb-2 pr-2">{{ t('admin.ops.cockpit.modelColModel') }}</th>
            <th class="pb-2 px-2 text-right">{{ t('admin.ops.cockpit.modelColRequests') }}</th>
            <th class="pb-2 px-2 text-right">{{ t('admin.ops.cockpit.modelColSla') }}</th>
            <th class="pb-2 px-2 text-right">{{ t('admin.ops.cockpit.modelColTtft') }}</th>
            <th class="pb-2 px-2 text-right">{{ t('admin.ops.cockpit.modelColTps') }}</th>
            <th class="pb-2 pl-2 text-right">{{ t('admin.ops.cockpit.modelColErrors') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-100 dark:divide-dark-700/70">
          <tr
            v-for="row in items"
            :key="`${row.platform}-${row.model}`"
            class="transition-colors hover:bg-gray-50/80 dark:hover:bg-dark-700/40"
          >
            <td class="py-2 pr-2">
              <div class="flex items-center gap-1.5">
                <button
                  v-if="row.platform"
                  type="button"
                  class="shrink-0 rounded bg-gray-100 px-1.5 py-0.5 text-[10px] font-bold uppercase text-gray-600 transition-colors hover:bg-blue-100 hover:text-blue-700 dark:bg-dark-700 dark:text-gray-300 dark:hover:bg-blue-900/40 dark:hover:text-blue-300"
                  @click="emit('selectPlatform', row.platform)"
                >
                  {{ displayPlatformLabel(row.platform) }}
                </button>
                <span class="max-w-[200px] truncate font-mono font-semibold text-gray-900 dark:text-white" :title="row.model">
                  {{ row.model }}
                </span>
              </div>
            </td>
            <td class="py-2 px-2 text-right font-mono font-semibold text-gray-900 dark:text-white">
              {{ formatNumber(row.total_requests) }}
            </td>
            <td class="py-2 px-2 text-right">
              <span
                class="inline-block rounded-full px-2 py-0.5 font-mono text-[11px] font-bold"
                :class="getSlaBadgeClass(row.sla_pct)"
              >
                {{ row.sla_pct.toFixed(1) }}%
              </span>
            </td>
            <td class="py-2 px-2 text-right font-mono text-gray-600 dark:text-gray-300">
              {{ formatMs(row.avg_ttft_ms) }}
            </td>
            <td class="py-2 px-2 text-right font-mono text-gray-600 dark:text-gray-300">
              {{ formatTps(row.avg_tokens_per_sec) }}
              <span v-if="row.avg_tokens_per_sec != null" class="text-[10px] text-gray-400">tok/s</span>
            </td>
            <td class="py-2 pl-2 text-right">
              <button
                v-if="row.platform_error_count > 0 || row.rate_limit_429_count > 0"
                type="button"
                class="inline-flex items-center gap-1 rounded-md px-1.5 py-0.5 font-mono text-[11px] font-bold transition-colors hover:bg-rose-50 dark:hover:bg-rose-900/30"
                @click="emit('openErrorDetails', row.rate_limit_429_count > 0 ? 'upstream' : 'request')"
              >
                <span :class="row.platform_error_count > 0 ? 'text-rose-600 dark:text-rose-400' : 'text-gray-400'">
                  {{ row.platform_error_count }}
                </span>
                <span class="text-gray-300 dark:text-dark-600">/</span>
                <span :class="row.rate_limit_429_count > 0 ? 'text-amber-600 dark:text-amber-400' : 'text-gray-400'">
                  {{ row.rate_limit_429_count }}
                </span>
              </button>
              <span v-else class="font-mono text-gray-300 dark:text-dark-600">0 / 0</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
