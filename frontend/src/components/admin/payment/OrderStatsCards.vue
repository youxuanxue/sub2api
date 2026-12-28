<template>
  <!-- 2C (02): Single Dark Obsidian-Teal 4-Cell Revenue HUD Strip -->
  <div
    v-if="vcSkinId === '02'"
    class="grid grid-cols-2 divide-x divide-cyan-500/20 overflow-hidden rounded-xl border border-[#144350] bg-[#06161d] text-cyan-50 shadow-[0_14px_30px_rgba(6,22,29,0.2)] lg:grid-cols-4"
  >
    <div class="px-5 py-4">
      <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('payment.admin.todayRevenue') }}</p>
      <p v-for="[currency, amount] in sortedAmounts(stats.today_amount)" :key="currency" class="mt-1 font-mono text-2xl font-bold text-emerald-300 tabular-nums">{{ formatMoney(currency, amount) }}</p>
      <p class="mt-0.5 font-mono text-[11px] text-cyan-200/60">{{ stats.today_count }} {{ t('payment.admin.orders') }}</p>
    </div>
    <div class="px-5 py-4">
      <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('payment.admin.totalRevenue') }}</p>
      <p v-for="[currency, amount] in sortedAmounts(stats.total_amount)" :key="currency" class="mt-1 font-mono text-2xl font-bold text-white tabular-nums">{{ formatMoney(currency, amount) }}</p>
      <p class="mt-0.5 font-mono text-[11px] text-cyan-200/60">{{ stats.total_count }} {{ t('payment.admin.orders') }}</p>
    </div>
    <div class="px-5 py-4">
      <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('payment.admin.todayOrders') }}</p>
      <p class="mt-1 font-mono text-2xl font-bold text-cyan-300 tabular-nums">{{ stats.today_count }}</p>
      <p class="mt-0.5 font-mono text-[11px] text-cyan-200/60">24h settled volume</p>
    </div>
    <div class="px-5 py-4">
      <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('payment.admin.avgAmount') }}</p>
      <p v-for="[currency, amount] in sortedAmounts(stats.avg_amount)" :key="currency" class="mt-1 font-mono text-2xl font-bold text-amber-300 tabular-nums">{{ formatMoney(currency, amount) }}</p>
      <p class="mt-0.5 font-mono text-[11px] text-cyan-200/60">mean ticket size</p>
    </div>
  </div>

  <!-- 3C (03): Enterprise § 01 Sapphire-Header 4-Cell Full-Grid Accounting Strip -->
  <div
    v-else-if="vcSkinId === '03'"
    class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white shadow-sm"
  >
    <div class="border-b-2 border-[#f59e0b] bg-[#0b2254] px-4 py-2 text-xs font-semibold text-white">
      § 01 平台营收核算总表
    </div>
    <div class="grid grid-cols-2 divide-x divide-y divide-[#d5e0f2] lg:grid-cols-4 lg:divide-y-0">
      <div class="px-4 py-3.5">
        <p class="text-[11px] text-[#5b6f94]">{{ t('payment.admin.todayRevenue') }}</p>
        <p v-for="[currency, amount] in sortedAmounts(stats.today_amount)" :key="currency" class="mt-1 font-mono text-xl font-bold text-[#1d4ed8] tabular-nums">{{ formatMoney(currency, amount) }}</p>
        <p class="text-[11px] text-[#64748b]">{{ stats.today_count }} {{ t('payment.admin.orders') }}</p>
      </div>
      <div class="px-4 py-3.5">
        <p class="text-[11px] text-[#5b6f94]">{{ t('payment.admin.totalRevenue') }}</p>
        <p v-for="[currency, amount] in sortedAmounts(stats.total_amount)" :key="currency" class="mt-1 font-mono text-xl font-bold text-[#0b2254] tabular-nums">{{ formatMoney(currency, amount) }}</p>
        <p class="text-[11px] text-[#64748b]">{{ stats.total_count }} {{ t('payment.admin.orders') }}</p>
      </div>
      <div class="px-4 py-3.5">
        <p class="text-[11px] text-[#5b6f94]">{{ t('payment.admin.todayOrders') }}</p>
        <p class="mt-1 font-mono text-xl font-bold text-[#0b2254] tabular-nums">{{ stats.today_count }}</p>
        <p class="text-[11px] text-[#64748b]">日结笔数</p>
      </div>
      <div class="px-4 py-3.5">
        <p class="text-[11px] text-[#5b6f94]">{{ t('payment.admin.avgAmount') }}</p>
        <p v-for="[currency, amount] in sortedAmounts(stats.avg_amount)" :key="currency" class="mt-1 font-mono text-xl font-bold text-amber-700 tabular-nums">{{ formatMoney(currency, amount) }}</p>
        <p class="text-[11px] text-[#64748b]">客单均值</p>
      </div>
    </div>
  </div>

  <!-- 1C (04): Pastel Floating Bento Islands & Default Upstream -->
  <div v-else class="grid grid-cols-2 gap-4 lg:grid-cols-4">
    <div :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-gradient-to-br from-[#f6f1ff] to-white p-5 shadow-[0_10px_24px_rgba(91,61,245,0.06)]' : 'card p-4'">
      <div class="flex items-center gap-3">
        <div class="rounded-lg bg-green-100 p-2 dark:bg-green-900/30">
          <Icon name="dollar" size="md" class="text-green-600 dark:text-green-400" :stroke-width="2" />
        </div>
        <div>
          <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('payment.admin.todayRevenue') }}</p>
          <p v-for="[currency, amount] in sortedAmounts(stats.today_amount)" :key="currency" class="text-xl font-bold text-gray-900 dark:text-white">{{ formatMoney(currency, amount) }}</p>
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ stats.today_count }} {{ t('payment.admin.orders') }}</p>
        </div>
      </div>
    </div>
    <div :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-gradient-to-br from-[#f0f5ff] to-white p-5 shadow-[0_10px_24px_rgba(91,61,245,0.06)]' : 'card p-4'">
      <div class="flex items-center gap-3">
        <div class="rounded-lg bg-blue-100 p-2 dark:bg-blue-900/30">
          <Icon name="creditCard" size="md" class="text-blue-600 dark:text-blue-400" :stroke-width="2" />
        </div>
        <div>
          <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('payment.admin.totalRevenue') }}</p>
          <p v-for="[currency, amount] in sortedAmounts(stats.total_amount)" :key="currency" class="text-xl font-bold text-gray-900 dark:text-white">{{ formatMoney(currency, amount) }}</p>
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ stats.total_count }} {{ t('payment.admin.orders') }}</p>
        </div>
      </div>
    </div>
    <div :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-gradient-to-br from-[#faf0ff] to-white p-5 shadow-[0_10px_24px_rgba(91,61,245,0.06)]' : 'card p-4'">
      <div class="flex items-center gap-3">
        <div class="rounded-lg bg-purple-100 p-2 dark:bg-purple-900/30">
          <Icon name="chart" size="md" class="text-purple-600 dark:text-purple-400" :stroke-width="2" />
        </div>
        <div>
          <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('payment.admin.todayOrders') }}</p>
          <p class="text-xl font-bold text-gray-900 dark:text-white">{{ stats.today_count }}</p>
        </div>
      </div>
    </div>
    <div :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-gradient-to-br from-[#fff5ef] to-white p-5 shadow-[0_10px_24px_rgba(91,61,245,0.06)]' : 'card p-4'">
      <div class="flex items-center gap-3">
        <div class="rounded-lg bg-amber-100 p-2 dark:bg-amber-900/30">
          <Icon name="chart" size="md" class="text-amber-600 dark:text-amber-400" :stroke-width="2" />
        </div>
        <div>
          <p class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('payment.admin.avgAmount') }}</p>
          <p v-for="[currency, amount] in sortedAmounts(stats.avg_amount)" :key="currency" class="text-xl font-bold text-gray-900 dark:text-white">{{ formatMoney(currency, amount) }}</p>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useVcSkinId } from '@/utils/vcSkin.tk'
import type { CurrencyAmounts, DashboardStats } from '@/types/payment'

const vcSkinId = useVcSkinId()
const { t } = useI18n()

defineProps<{
  stats: DashboardStats
}>()

function sortedAmounts(amounts: CurrencyAmounts): [string, number][] {
  return Object.entries(amounts).sort(([left], [right]) => left.localeCompare(right))
}

function formatMoney(currency: string, amount: number): string {
  return new Intl.NumberFormat(undefined, { style: 'currency', currency }).format(amount)
}
</script>
