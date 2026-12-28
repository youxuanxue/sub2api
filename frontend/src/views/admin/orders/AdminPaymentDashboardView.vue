<template>
    <div class="space-y-6">
      <!-- Header with Day Switcher -->
      <div class="flex items-center justify-end">
        <div class="flex items-center gap-2">
          <div class="flex rounded-lg border border-gray-200 dark:border-dark-600">
            <button
              v-for="d in DAYS_OPTIONS"
              :key="d"
              type="button"
              class="px-3 py-1.5 text-xs font-medium transition-colors first:rounded-l-lg last:rounded-r-lg"
              :class="days === d
                ? 'bg-primary-600 text-white'
                : 'text-gray-600 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700'"
              @click="days = d"
            >
              {{ d }}{{ t('payment.admin.daySuffix') }}
            </button>
          </div>
          <button @click="loadDashboard" :disabled="loading" class="btn btn-secondary" :title="t('common.refresh')">
            <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
          </button>
        </div>
      </div>

      <!-- Dashboard Content -->
      <div v-if="loading" class="flex items-center justify-center py-12">
        <LoadingSpinner />
      </div>
      <template v-else-if="stats">
        <OrderStatsCards :stats="stats" />

        <!-- 2C (02): Asymmetric 8:4 Split (Revenue Chart LEFT | Stacked Dark-Header Rails & Top Users RIGHT) -->
        <div v-if="vcSkinId === '02'" class="grid grid-cols-1 items-start gap-5 lg:grid-cols-12">
          <div class="lg:col-span-8">
            <DailyRevenueChart :data="stats.daily_series || []" :loading="loading" />
          </div>
          <div class="space-y-4 lg:col-span-4">
            <div class="overflow-hidden rounded-xl border border-[#c5dce2] bg-white shadow-sm">
              <div class="border-b border-cyan-500/20 bg-[#0b2229] px-4 py-2.5 font-mono text-[11px] font-semibold uppercase tracking-wider text-cyan-200">
                {{ t('payment.admin.paymentDistribution') }}
              </div>
              <div v-if="!stats.payment_methods?.length" class="flex h-24 items-center justify-center text-xs text-gray-500">{{ t('payment.admin.noData') }}</div>
              <div v-else class="divide-y divide-[#e4eff2] p-3">
                <div v-for="method in stats.payment_methods" :key="method.type" class="flex items-center justify-between py-2.5">
                  <div class="flex items-center gap-2">
                    <span :class="['inline-block h-2.5 w-2.5 rounded-sm', methodColor(method.type)]"></span>
                    <span class="font-mono text-xs font-semibold text-[#0b2229]">{{ t('payment.methods.' + method.type, method.type) }}</span>
                  </div>
                  <div class="text-right font-mono text-xs">
                    <span v-for="[currency, amount] in sortedAmounts(method.amount)" :key="currency" class="block font-bold text-[#006e73] tabular-nums">{{ formatMoney(currency, amount) }}</span>
                    <span class="text-[10px] text-[#5c7a82]">{{ method.count }} txns</span>
                  </div>
                </div>
              </div>
            </div>

            <div class="overflow-hidden rounded-xl border border-[#c5dce2] bg-white shadow-sm">
              <div class="border-b border-cyan-500/20 bg-[#0b2229] px-4 py-2.5 font-mono text-[11px] font-semibold uppercase tracking-wider text-cyan-200">
                {{ t('payment.admin.topUsers') }}
              </div>
              <div v-if="!hasTopUsers(stats.top_users)" class="flex h-24 items-center justify-center text-xs text-gray-500">{{ t('payment.admin.noData') }}</div>
              <div v-else class="p-3 space-y-2">
                <div v-for="[currency, users] in sortedTopUsers(stats.top_users)" :key="currency" class="space-y-1.5">
                  <p class="font-mono text-[10px] font-bold uppercase text-[#4d6f77]">{{ currency }}</p>
                  <div v-for="(user, idx) in users" :key="user.user_id" class="flex items-center justify-between rounded-md border border-[#e3eef0] px-2.5 py-2">
                    <div class="flex items-center gap-2 min-w-0">
                      <span class="flex h-5 w-5 shrink-0 items-center justify-center rounded bg-[#06161d] font-mono text-[10px] font-bold text-cyan-300">{{ idx + 1 }}</span>
                      <span class="truncate font-mono text-[11px] text-[#0b2229]">{{ user.email }}</span>
                    </div>
                    <span class="shrink-0 font-mono text-xs font-bold text-[#d94e14] tabular-nums">{{ formatMoney(currency, user.amount) }}</span>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- 3C (03): Enterprise § 02 Top 2-Col Tables FIRST -> Bottom Full-Width Revenue Chart -->
        <div v-else-if="vcSkinId === '03'" class="space-y-4">
          <div class="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <div class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white">
              <div class="border-b-2 border-[#f59e0b] bg-[#0b2254] px-4 py-2 text-xs font-semibold text-white">§ 02 支付结算通道占比表</div>
              <table class="w-full border-collapse text-xs">
                <thead>
                  <tr class="bg-[#edf3ff] text-[#0b2254]">
                    <th class="border-b border-r border-[#d5e0f2] px-3 py-2 text-left">结算通道</th>
                    <th class="border-b border-r border-[#d5e0f2] px-3 py-2 text-right">笔数</th>
                    <th class="border-b border-[#d5e0f2] px-3 py-2 text-right">核算金额</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="method in stats.payment_methods" :key="method.type">
                    <td class="border-b border-r border-[#d5e0f2] px-3 py-2 font-medium text-[#0b2254]">{{ t('payment.methods.' + method.type, method.type) }}</td>
                    <td class="border-b border-r border-[#d5e0f2] px-3 py-2 text-right font-mono">{{ method.count }}</td>
                    <td class="border-b border-[#d5e0f2] px-3 py-2 text-right font-mono font-bold text-[#1d4ed8]">
                      <span v-for="[currency, amount] in sortedAmounts(method.amount)" :key="currency" class="block">{{ formatMoney(currency, amount) }}</span>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white">
              <div class="border-b-2 border-[#f59e0b] bg-[#0b2254] px-4 py-2 text-xs font-semibold text-white">§ 03 头部签约租户贡献榜</div>
              <table class="w-full border-collapse text-xs">
                <thead>
                  <tr class="bg-[#edf3ff] text-[#0b2254]">
                    <th class="border-b border-r border-[#d5e0f2] px-3 py-2 text-center">排名</th>
                    <th class="border-b border-r border-[#d5e0f2] px-3 py-2 text-left">租户账号</th>
                    <th class="border-b border-[#d5e0f2] px-3 py-2 text-right">累计结算</th>
                  </tr>
                </thead>
                <tbody v-for="[currency, users] in sortedTopUsers(stats.top_users)" :key="currency">
                  <tr v-for="(user, idx) in users" :key="user.user_id">
                    <td class="border-b border-r border-[#d5e0f2] px-3 py-2 text-center font-mono font-bold text-[#0b2254]">#{{ idx + 1 }}</td>
                    <td class="border-b border-r border-[#d5e0f2] px-3 py-2 text-[#1e293b]">{{ user.email }}</td>
                    <td class="border-b border-[#d5e0f2] px-3 py-2 text-right font-mono font-bold text-[#1d4ed8]">{{ formatMoney(currency, user.amount) }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
          <div class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white">
            <div class="border-b border-[#d5e0f2] bg-[#f4f7fd] px-4 py-2 text-xs font-semibold text-[#0b2254]">§ 04 每日结算趋势曲线</div>
            <div class="p-3"><DailyRevenueChart :data="stats.daily_series || []" :loading="loading" /></div>
          </div>
        </div>

        <!-- 1C (04) & Default -->
        <template v-else>
          <DailyRevenueChart :data="stats.daily_series || []" :loading="loading" />
          <div class="grid grid-cols-1 gap-6 lg:grid-cols-2">
            <div :class="vcSkinId === '04' ? 'rounded-[24px] border border-[#e6defc] bg-white p-5 shadow-[0_12px_28px_rgba(91,61,245,0.06)]' : 'card p-4'">
              <h3 class="mb-4 text-sm font-semibold text-gray-900 dark:text-white">{{ t('payment.admin.paymentDistribution') }}</h3>
              <div v-if="!stats.payment_methods?.length" class="flex h-32 items-center justify-center text-sm text-gray-500 dark:text-gray-400">{{ t('payment.admin.noData') }}</div>
              <div v-else class="space-y-3">
                <div v-for="method in stats.payment_methods" :key="method.type" class="flex items-center justify-between">
                  <div class="flex items-center gap-2">
                    <span :class="['inline-block h-3 w-3 rounded-full', methodColor(method.type)]"></span>
                    <span class="text-sm text-gray-700 dark:text-gray-300">{{ t('payment.methods.' + method.type, method.type) }}</span>
                  </div>
                  <div class="space-y-1 text-right">
                    <span v-for="[currency, amount] in sortedAmounts(method.amount)" :key="currency" class="block text-sm font-medium text-gray-900 dark:text-white">{{ formatMoney(currency, amount) }}</span>
                    <span class="ml-2 text-xs text-gray-500 dark:text-gray-400">({{ method.count }})</span>
                  </div>
                </div>
              </div>
            </div>
            <div :class="vcSkinId === '04' ? 'rounded-[24px] border border-[#e6defc] bg-white p-5 shadow-[0_12px_28px_rgba(91,61,245,0.06)]' : 'card p-4'">
              <h3 class="mb-4 text-sm font-semibold text-gray-900 dark:text-white">{{ t('payment.admin.topUsers') }}</h3>
              <div v-if="!hasTopUsers(stats.top_users)" class="flex h-32 items-center justify-center text-sm text-gray-500 dark:text-gray-400">{{ t('payment.admin.noData') }}</div>
              <div v-else class="space-y-2">
                <div v-for="[currency, users] in sortedTopUsers(stats.top_users)" :key="currency" class="space-y-2">
                  <p class="text-xs font-semibold text-gray-500 dark:text-gray-400">{{ currency }}</p>
                  <div v-for="(user, idx) in users" :key="user.user_id" class="flex items-center justify-between rounded-lg px-3 py-2 hover:bg-gray-50 dark:hover:bg-dark-700">
                    <div class="flex items-center gap-3">
                      <span :class="['flex h-6 w-6 items-center justify-center rounded-full text-xs font-bold', rankClass(idx)]">{{ idx + 1 }}</span>
                      <span class="text-sm text-gray-700 dark:text-gray-300">{{ user.email }}</span>
                    </div>
                    <span class="text-sm font-medium text-gray-900 dark:text-white">{{ formatMoney(currency, user.amount) }}</span>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </template>
      </template>
    </div>
  </template>

<script setup lang="ts">
import { ref, watch, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminPaymentAPI } from '@/api/admin/payment'
import { extractI18nErrorMessage } from '@/utils/apiError'
import type { CurrencyAmounts, DashboardStats, TopUserPaymentStats } from '@/types/payment'
import LoadingSpinner from '@/components/common/LoadingSpinner.vue'
import Icon from '@/components/icons/Icon.vue'
import OrderStatsCards from '@/components/admin/payment/OrderStatsCards.vue'
import DailyRevenueChart from '@/components/admin/payment/DailyRevenueChart.vue'

import { useVcSkinId } from '@/utils/vcSkin.tk'

const vcSkinId = useVcSkinId()
const { t } = useI18n()
const appStore = useAppStore()

const DAYS_OPTIONS = [7, 30, 90] as const
const days = ref<number>(30)
const loading = ref(false)
const stats = ref<DashboardStats | null>(null)

function methodColor(type: string): string {
  const c: Record<string, string> = {
    alipay: 'bg-blue-500', wxpay: 'bg-green-500',
    alipay_direct: 'bg-blue-400', wxpay_direct: 'bg-green-400',
    stripe: 'bg-purple-500',
  }
  return c[type] || 'bg-gray-400'
}

function rankClass(idx: number): string {
  if (idx === 0) return 'bg-yellow-100 text-yellow-700 dark:bg-yellow-900/30 dark:text-yellow-400'
  if (idx === 1) return 'bg-gray-200 text-gray-600 dark:bg-gray-700 dark:text-gray-300'
  if (idx === 2) return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-400'
  return 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
}

function sortedAmounts(amounts: CurrencyAmounts): [string, number][] {
  return Object.entries(amounts).sort(([left], [right]) => left.localeCompare(right))
}

function sortedTopUsers(usersByCurrency: Record<string, TopUserPaymentStats[]>): [string, TopUserPaymentStats[]][] {
  return Object.entries(usersByCurrency).sort(([left], [right]) => left.localeCompare(right))
}

function hasTopUsers(usersByCurrency: Record<string, TopUserPaymentStats[]>): boolean {
  return Object.values(usersByCurrency).some(users => users.length > 0)
}

function formatMoney(currency: string, amount: number): string {
  return new Intl.NumberFormat(undefined, { style: 'currency', currency }).format(amount)
}

async function loadDashboard() {
  loading.value = true
  try {
    const res = await adminPaymentAPI.getDashboard(days.value)
    stats.value = res.data
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    loading.value = false
  }
}

watch(days, () => loadDashboard())
onMounted(() => loadDashboard())
</script>
