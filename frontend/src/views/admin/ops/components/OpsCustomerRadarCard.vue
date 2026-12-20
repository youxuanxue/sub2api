<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { opsAPI, type OpsCockpitErrorUserItem, type OpsUserConcurrencyStatsResponse } from '@/api/admin/ops'

interface Props {
  errorUsers: OpsCockpitErrorUserItem[]
  loading: boolean
  refreshToken: number
}

const props = defineProps<Props>()

const emit = defineEmits<{
  (e: 'openErrorDetails', kind: 'request' | 'upstream'): void
}>()

const { t } = useI18n()

type CustomerTab = 'errors' | 'concurrency'
const activeTab = ref<CustomerTab>('errors')
const concurrencyLoading = ref(false)
const userConcurrency = ref<OpsUserConcurrencyStatsResponse | null>(null)

const platformErrorUsersCount = computed(() =>
  props.errorUsers.filter((u) => u.platform_error_count > 0).length
)

const activeUserConcurrencyRows = computed(() => {
  const raw = userConcurrency.value?.user ?? {}
  return Object.values(raw)
    .filter((u) => (u.current_in_use ?? 0) > 0 || (u.waiting_in_queue ?? 0) > 0)
    .sort((a, b) => (b.current_in_use + b.waiting_in_queue) - (a.current_in_use + a.waiting_in_queue))
    .slice(0, 10)
})

async function loadUserConcurrency() {
  concurrencyLoading.value = true
  try {
    userConcurrency.value = await opsAPI.getUserConcurrencyStats()
  } catch (err) {
    console.error('[OpsCustomerRadarCard] Failed to load user concurrency', err)
  } finally {
    concurrencyLoading.value = false
  }
}

watch(
  () => [activeTab.value, props.refreshToken] as const,
  ([tab]) => {
    if (tab === 'concurrency') {
      void loadUserConcurrency()
    }
  },
  { immediate: false }
)

function displayUserLabel(u: { username?: string; user_email?: string; user_id: number }): string {
  if (u.username && u.username.trim()) return u.username.trim()
  if (u.user_email && u.user_email.trim()) return u.user_email.trim()
  return `User #${u.user_id}`
}

function formatShortTime(ts?: string): string {
  if (!ts) return '-'
  const d = new Date(ts)
  if (Number.isNaN(d.getTime())) return '-'
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })
}
</script>

<template>
  <div class="flex h-full flex-col rounded-3xl bg-white p-5 shadow-sm ring-1 ring-gray-900/5 dark:bg-dark-800 dark:ring-dark-700">
    <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
      <h3 class="text-sm font-bold text-gray-900 dark:text-white">
        {{ t('admin.ops.cockpit.customerRadarTitle') }}
      </h3>

      <div class="inline-flex rounded-xl bg-gray-100 p-1 dark:bg-dark-900">
        <button
          type="button"
          class="flex items-center gap-1 rounded-lg px-2.5 py-1 text-[11px] font-bold transition-colors"
          :class="activeTab === 'errors'
            ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
            : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
          @click="activeTab = 'errors'"
        >
          <span>{{ t('admin.ops.cockpit.customerTabErrors') }}</span>
          <span
            v-if="platformErrorUsersCount > 0"
            class="rounded-full bg-rose-100 px-1.5 text-[10px] text-rose-700 dark:bg-rose-900/40 dark:text-rose-300"
          >
            {{ platformErrorUsersCount }}
          </span>
        </button>
        <button
          type="button"
          class="rounded-lg px-2.5 py-1 text-[11px] font-bold transition-colors"
          :class="activeTab === 'concurrency'
            ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-700 dark:text-white'
            : 'text-gray-500 hover:text-gray-800 dark:text-gray-400 dark:hover:text-gray-200'"
          @click="activeTab = 'concurrency'"
        >
          {{ t('admin.ops.cockpit.customerTabConcurrency') }}
        </button>
      </div>
    </div>

    <!-- Tab 1: Top Error Users -->
    <template v-if="activeTab === 'errors'">
      <div v-if="loading && errorUsers.length === 0" class="space-y-2">
        <div v-for="n in 5" :key="n" class="h-12 animate-pulse rounded-xl bg-gray-100 dark:bg-dark-900" />
      </div>

      <div
        v-else-if="errorUsers.length === 0"
        class="flex flex-1 items-center justify-center rounded-2xl bg-gray-50 p-8 text-xs text-gray-400 dark:bg-dark-900"
      >
        {{ t('admin.ops.cockpit.customerNoErrors') }}
      </div>

      <div v-else class="max-h-[340px] space-y-2 overflow-y-auto pr-1">
        <button
          v-for="u in errorUsers"
          :key="u.user_id"
          type="button"
          class="w-full rounded-xl bg-gray-50 p-2.5 text-left transition-colors hover:bg-gray-100 dark:bg-dark-900 dark:hover:bg-dark-700/70"
          @click="emit('openErrorDetails', 'request')"
        >
          <div class="flex items-center justify-between gap-2">
            <div class="min-w-0">
              <div class="truncate text-xs font-bold text-gray-900 dark:text-white">
                {{ displayUserLabel(u) }}
              </div>
              <div v-if="u.username && u.user_email" class="truncate text-[10px] text-gray-400">
                {{ u.user_email }}
              </div>
            </div>

            <div class="flex shrink-0 items-center gap-1">
              <span
                v-if="u.platform_error_count > 0"
                class="rounded-full bg-rose-100 px-2 py-0.5 text-[10px] font-bold text-rose-700 dark:bg-rose-900/40 dark:text-rose-300"
              >
                {{ t('admin.ops.cockpit.customerPlatformErr', { count: u.platform_error_count }) }}
              </span>
              <span
                v-if="u.client_error_count > 0"
                class="rounded-full bg-gray-200 px-2 py-0.5 text-[10px] font-bold text-gray-600 dark:bg-dark-700 dark:text-gray-300"
              >
                {{ t('admin.ops.cockpit.customerClientErr', { count: u.client_error_count }) }}
              </span>
            </div>
          </div>

          <div class="mt-1.5 flex items-center justify-between gap-2 text-[10px] text-gray-500 dark:text-gray-400">
            <div class="flex min-w-0 items-center gap-1.5">
              <span
                v-if="u.latest_status_code > 0"
                class="rounded bg-gray-200/80 px-1 py-0.5 font-mono font-bold text-gray-700 dark:bg-dark-700 dark:text-gray-300"
              >
                HTTP {{ u.latest_status_code }}
              </span>
              <span v-if="u.top_model" class="truncate font-mono">{{ u.top_model }}</span>
            </div>
            <span class="shrink-0 font-mono">{{ formatShortTime(u.last_error_at) }}</span>
          </div>
        </button>
      </div>
    </template>

    <!-- Tab 2: Live User Concurrency -->
    <template v-else>
      <div v-if="concurrencyLoading && activeUserConcurrencyRows.length === 0" class="space-y-2">
        <div v-for="n in 5" :key="n" class="h-12 animate-pulse rounded-xl bg-gray-100 dark:bg-dark-900" />
      </div>

      <div
        v-else-if="activeUserConcurrencyRows.length === 0"
        class="flex flex-1 items-center justify-center rounded-2xl bg-gray-50 p-8 text-xs text-gray-400 dark:bg-dark-900"
      >
        {{ t('admin.ops.cockpit.customerNoConcurrency') }}
      </div>

      <div v-else class="max-h-[340px] space-y-2 overflow-y-auto pr-1">
        <div
          v-for="row in activeUserConcurrencyRows"
          :key="row.user_id"
          class="rounded-xl bg-gray-50 p-2.5 dark:bg-dark-900"
        >
          <div class="flex items-center justify-between gap-2">
            <span class="truncate text-xs font-bold text-gray-900 dark:text-white">
              {{ displayUserLabel(row) }}
            </span>
            <div class="flex shrink-0 items-center gap-1.5 text-[10px] font-bold">
              <span class="font-mono text-gray-700 dark:text-gray-200">
                {{ t('admin.ops.cockpit.customerSlots', { used: row.current_in_use, max: row.max_capacity }) }}
              </span>
              <span
                v-if="row.waiting_in_queue > 0"
                class="rounded-full bg-amber-100 px-1.5 py-0.5 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300"
              >
                {{ t('admin.ops.cockpit.customerQueue', { count: row.waiting_in_queue }) }}
              </span>
            </div>
          </div>
          <div class="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-gray-200 dark:bg-dark-700">
            <div
              class="h-full rounded-full transition-all"
              :class="row.load_percentage >= 90 ? 'bg-rose-500' : row.load_percentage >= 70 ? 'bg-amber-500' : 'bg-blue-500'"
              :style="{ width: `${Math.min(100, Math.max(4, row.load_percentage))}%` }"
            />
          </div>
        </div>
      </div>
    </template>
  </div>
</template>
