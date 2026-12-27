<template>
  <section
    v-if="!loading || summary"
    data-testid="autopilot-savings-card"
    class="card relative overflow-hidden border border-emerald-200/70 bg-gradient-to-br from-emerald-50/60 via-white to-indigo-50/40 p-5 dark:border-emerald-800/40 dark:from-emerald-950/25 dark:via-dark-800 dark:to-indigo-950/20"
  >
    <!-- Active Savings Receipt View -->
    <div v-if="hasRequests && summary" class="space-y-4">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <div class="flex flex-wrap items-center gap-2">
            <span class="inline-flex h-6 w-6 items-center justify-center rounded-lg bg-emerald-500/15 text-emerald-600 dark:bg-emerald-500/20 dark:text-emerald-400">
              <Icon name="sparkles" size="sm" />
            </span>
            <h2 class="text-base font-semibold text-gray-900 dark:text-white">
              {{ t('usage.autopilot.title') }}
            </h2>
            <span
              class="inline-flex items-center rounded-full bg-emerald-100 px-2.5 py-0.5 text-xs font-semibold text-emerald-700 ring-1 ring-inset ring-emerald-200 dark:bg-emerald-500/20 dark:text-emerald-300 dark:ring-emerald-500/30"
            >
              {{ t('usage.autopilot.zeroMarkupBadge') }}
            </span>
          </div>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('usage.autopilot.subtitle') }}
          </p>
        </div>

        <!-- Per-mode pills -->
        <div v-if="summary.by_mode && summary.by_mode.length > 0" class="flex flex-wrap items-center gap-1.5">
          <span
            v-for="m in summary.by_mode"
            :key="m.route_mode"
            class="inline-flex items-center gap-1.5 rounded-lg px-2.5 py-1 text-xs font-medium ring-1 ring-inset"
            :class="autopilotModeBadgeClass(m.route_mode)"
          >
            <span>{{ m.route_mode }}</span>
            <span class="opacity-70">· {{ m.request_count.toLocaleString() }}</span>
            <span v-if="m.savings_pct > 0" class="font-semibold">-{{ m.savings_pct.toFixed(0) }}%</span>
          </span>
        </div>
      </div>

      <!-- KPI Grid -->
      <div class="grid grid-cols-2 gap-3 sm:grid-cols-4 lg:grid-cols-6">
        <!-- Total Saved USD -->
        <div class="col-span-2 rounded-xl border border-emerald-200/80 bg-white/90 p-3.5 shadow-xs dark:border-emerald-800/50 dark:bg-dark-800/80">
          <div class="flex items-baseline justify-between gap-2">
            <span class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('usage.autopilot.totalSaved') }}</span>
            <span
              v-if="summary.savings_pct > 0"
              data-testid="autopilot-savings-pct"
              class="inline-flex items-center rounded-full bg-emerald-100 px-2 py-0.5 text-xs font-bold text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300"
            >
              -{{ summary.savings_pct.toFixed(1) }}%
            </span>
          </div>
          <div
            data-testid="autopilot-total-saved"
            class="mt-1 text-2xl font-bold tracking-tight text-emerald-600 tabular-nums dark:text-emerald-400"
          >
            ${{ formatUSD(summary.total_saved_cost) }}
          </div>
          <!-- Baseline vs Actual Progress Comparison -->
          <div class="mt-2.5 space-y-1">
            <div class="flex items-center justify-between text-[11px] text-gray-500 dark:text-gray-400 tabular-nums">
              <span>{{ t('usage.autopilot.actualSpend') }}: <strong class="text-gray-900 dark:text-white">${{ formatUSD(summary.total_actual_cost) }}</strong></span>
              <span>{{ t('usage.autopilot.baselineSpend') }}: <span class="line-through">${{ formatUSD(summary.total_baseline_cost) }}</span></span>
            </div>
            <div class="h-1.5 w-full overflow-hidden rounded-full bg-emerald-100 dark:bg-dark-600">
              <div
                class="h-full rounded-full bg-indigo-500 transition-all duration-300"
                :style="{ width: actualRatioPct + '%' }"
              />
            </div>
          </div>
        </div>

        <!-- Routed Requests -->
        <div class="rounded-xl border border-gray-200/70 bg-white/80 p-3.5 dark:border-dark-600 dark:bg-dark-800/70">
          <span class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('usage.autopilot.routedRequests') }}</span>
          <div class="mt-1.5 text-xl font-semibold text-gray-900 tabular-nums dark:text-white">
            {{ summary.total_requests.toLocaleString() }}
          </div>
        </div>

        <!-- Cache Sticky Locks -->
        <div
          class="rounded-xl border border-gray-200/70 bg-white/80 p-3.5 dark:border-dark-600 dark:bg-dark-800/70"
          :title="t('usage.autopilot.stickyLocksHint')"
        >
          <span class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('usage.autopilot.stickyLocks') }}</span>
          <div class="mt-1.5 text-xl font-semibold text-sky-600 tabular-nums dark:text-sky-400">
            {{ summary.sticky_protected_count.toLocaleString() }}
          </div>
        </div>

        <!-- Health Avoidances -->
        <div
          class="rounded-xl border border-gray-200/70 bg-white/80 p-3.5 dark:border-dark-600 dark:bg-dark-800/70"
          :title="t('usage.autopilot.healthAvoidedHint')"
        >
          <span class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('usage.autopilot.healthAvoided') }}</span>
          <div class="mt-1.5 text-xl font-semibold text-indigo-600 tabular-nums dark:text-indigo-400">
            {{ summary.health_avoided_count.toLocaleString() }}
          </div>
        </div>

        <!-- Auto-Escalations & Auto-Rescue Stop-Loss -->
        <div
          class="rounded-xl border border-gray-200/70 bg-white/80 p-3.5 dark:border-dark-600 dark:bg-dark-800/70"
          :title="t('usage.autopilot.autoEscalatedHint')"
        >
          <span class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('usage.autopilot.autoEscalated') }}</span>
          <div class="mt-1.5 text-xl font-semibold text-amber-600 tabular-nums dark:text-amber-400">
            {{ summary.escalated_count.toLocaleString() }}
          </div>
          <div
            v-if="(summary.auto_rescue_count ?? 0) > 0"
            data-testid="autopilot-auto-rescue-badge"
            :title="t('usage.autopilot.autoRescueHint')"
            class="mt-1.5 inline-flex items-center rounded-full bg-amber-100/90 px-2 py-0.5 text-[11px] font-semibold text-amber-800 dark:bg-amber-500/20 dark:text-amber-200"
          >
            {{
              t('usage.autopilot.autoRescueBadge', {
                count: summary.auto_rescue_count ?? 0,
                amount: formatUSD(summary.est_loop_stop_loss_usd),
              })
            }}
          </div>
        </div>
      </div>
    </div>

    <!-- Onboarding Quick-Start Strip when 0 Autopilot requests -->
    <div v-else-if="showOnboardingWhenEmpty" class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="space-y-1">
        <div class="flex flex-wrap items-center gap-2">
          <span class="inline-flex h-6 w-6 items-center justify-center rounded-lg bg-indigo-500/15 text-indigo-600 dark:bg-indigo-500/20 dark:text-indigo-400">
            <Icon name="sparkles" size="sm" />
          </span>
          <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('usage.autopilot.emptyTitle') }}
          </h3>
          <span
            class="inline-flex items-center rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-semibold text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300"
          >
            {{ t('usage.autopilot.zeroMarkupBadge') }}
          </span>
        </div>
        <p class="text-xs leading-5 text-gray-600 dark:text-gray-400">
          {{ t('usage.autopilot.emptyDesc') }}
        </p>
      </div>
      <router-link
        to="/keys"
        data-testid="autopilot-configure-key-cta"
        class="btn btn-primary btn-sm shrink-0 self-start sm:self-center"
      >
        {{ t('usage.autopilot.configureKeyCta') }}
      </router-link>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { AutopilotSavingsSummary } from '@/types'
import { autopilotModeBadgeClass } from '@/constants/autopilot.tk'

const props = withDefaults(
  defineProps<{
    summary: AutopilotSavingsSummary | null
    loading?: boolean
    showOnboardingWhenEmpty?: boolean
  }>(),
  {
    loading: false,
    showOnboardingWhenEmpty: true,
  }
)

const { t } = useI18n()

const hasRequests = computed(() => (props.summary?.total_requests ?? 0) > 0)

const actualRatioPct = computed(() => {
  const base = props.summary?.total_baseline_cost ?? 0
  const actual = props.summary?.total_actual_cost ?? 0
  if (base <= 0) return 0
  return Math.max(4, Math.min(100, (actual / base) * 100))
})

const formatUSD = (val?: number): string => {
  const n = Number(val || 0)
  if (n >= 10) return n.toFixed(2)
  return n.toFixed(4)
}
</script>
