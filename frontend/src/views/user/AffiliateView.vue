<template>
    <div v-if="hasAffiliateAccess" class="space-y-6">
      <div v-if="loading" class="flex justify-center py-12">
        <div
          class="h-8 w-8 animate-spin rounded-full border-2 border-primary-500 border-t-transparent"
        ></div>
      </div>

      <template v-else-if="detail">
        <!-- 2C (02): Dark Obsidian Rebate HUD Strip + Asymmetric 5:7 Split Workbench -->
        <template v-if="vcSkinId === '02'">
          <div class="grid grid-cols-2 divide-x divide-cyan-500/20 overflow-hidden rounded-xl border border-[#144350] bg-[#06161d] text-cyan-50 shadow-[0_14px_30px_rgba(6,22,29,0.2)] lg:grid-cols-4">
            <div class="px-5 py-4"><p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('affiliate.stats.rebateRate') }}</p><p class="mt-1 font-mono text-2xl font-bold text-cyan-300 tabular-nums">{{ formattedRebateRate }}%</p></div>
            <div class="px-5 py-4"><p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('affiliate.stats.invitedUsers') }}</p><p class="mt-1 font-mono text-2xl font-bold text-white tabular-nums">{{ formatCount(detail.aff_count) }}</p></div>
            <div class="px-5 py-4"><p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('affiliate.stats.availableQuota') }}</p><p class="mt-1 font-mono text-2xl font-bold text-emerald-300 tabular-nums">{{ formatCurrency(detail.aff_quota) }}</p></div>
            <div class="px-5 py-4"><p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('affiliate.stats.totalQuota') }}</p><p class="mt-1 font-mono text-2xl font-bold text-amber-300 tabular-nums">{{ formatCurrency(detail.aff_history_quota) }}</p></div>
          </div>

          <div class="grid grid-cols-1 items-start gap-5 lg:grid-cols-12">
            <!-- Left 5: Referral Kit + Transfer -->
            <div class="space-y-4 lg:col-span-5">
              <div class="overflow-hidden rounded-xl border border-[#c5dce2] bg-white shadow-sm">
                <div class="border-b border-cyan-500/20 bg-[#0b2229] px-4 py-2.5 font-mono text-[11px] font-semibold uppercase tracking-wider text-cyan-200">REFERRAL CREDENTIALS</div>
                <div class="space-y-4 p-4">
                  <div>
                    <p class="mb-1.5 font-mono text-[10px] uppercase text-[#4d6f77]">{{ t('affiliate.yourCode') }}</p>
                    <div class="flex items-center gap-2 rounded-lg border border-[#0b3946] bg-[#06161d] px-3 py-2">
                      <code class="flex-1 truncate font-mono text-sm font-bold text-cyan-300">{{ detail.aff_code }}</code>
                      <button class="rounded bg-[#00848b] px-2.5 py-1 font-mono text-[11px] font-semibold text-white hover:bg-[#006e73]" @click="copyCode">{{ t('affiliate.copyCode') }}</button>
                    </div>
                  </div>
                  <div>
                    <p class="mb-1.5 font-mono text-[10px] uppercase text-[#4d6f77]">{{ t('affiliate.inviteLink') }}</p>
                    <div class="flex items-center gap-2 rounded-lg border border-[#c5dce2] bg-[#f1f8f9] px-3 py-2">
                      <code class="flex-1 truncate font-mono text-xs text-[#0b2229]">{{ inviteLink }}</code>
                      <button class="rounded bg-[#0b2229] px-2.5 py-1 font-mono text-[11px] font-semibold text-cyan-50 hover:bg-[#00848b]" @click="copyInviteLink">{{ t('affiliate.copyLink') }}</button>
                    </div>
                  </div>
                  <button
                    class="w-full rounded-lg bg-[#d94e14] py-2.5 font-mono text-xs font-bold uppercase tracking-wider text-white hover:bg-[#c0420e] disabled:opacity-50"
                    :disabled="transferring || detail.aff_quota <= 0"
                    @click="transferQuota"
                  >
                    {{ transferring ? t('affiliate.transfer.transferring') : `${t('affiliate.transfer.button')} (${formatCurrency(detail.aff_quota)})` }}
                  </button>
                </div>
              </div>
            </div>

            <!-- Right 7: Invited Developers Dark-Thead Grid -->
            <div class="overflow-hidden rounded-xl border border-[#c5dce2] bg-white shadow-sm lg:col-span-7 tk-vc-order-table">
              <div class="flex items-center justify-between border-b border-cyan-500/20 bg-[#0b2229] px-4 py-2.5 text-cyan-50">
                <span class="font-mono text-[11px] font-semibold uppercase tracking-wider">{{ t('affiliate.invitees.title') }}</span>
                <span class="font-mono text-[10px] text-cyan-300">{{ detail.invitees.length }} records</span>
              </div>
              <div v-if="detail.invitees.length === 0" class="p-8 text-center font-mono text-xs text-slate-500">{{ t('affiliate.invitees.empty') }}</div>
              <div v-else class="overflow-x-auto">
                <table class="w-full text-left text-xs">
                  <thead>
                    <tr>
                      <th class="px-4 py-2.5">{{ t('affiliate.invitees.columns.email') }}</th>
                      <th class="px-3 py-2.5">{{ t('affiliate.invitees.columns.username') }}</th>
                      <th class="px-3 py-2.5 text-right">{{ t('affiliate.invitees.columns.rebate') }}</th>
                      <th class="px-4 py-2.5">{{ t('affiliate.invitees.columns.joinedAt') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="item in detail.invitees" :key="item.user_id" class="border-t border-[#e4eff2]">
                      <td class="px-4 py-3 font-mono text-[#082027]">{{ item.email || '-' }}</td>
                      <td class="px-3 py-3 text-[#3c6069]">{{ item.username || '-' }}</td>
                      <td class="px-3 py-3 text-right font-mono font-bold text-[#00747a]">{{ formatCurrency(item.total_rebate) }}</td>
                      <td class="px-4 py-3 font-mono text-[11px] text-[#5c7a82]">{{ formatDateTime(item.created_at) || '-' }}</td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </div>
        </template>

        <!-- 3C (03): Enterprise § 01 Partner Rebate Accounting + § 02 Voucher & Transfer + § 03 Tenant Ledger -->
        <template v-else-if="vcSkinId === '03'">
          <div class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white shadow-sm">
            <div class="border-b-2 border-[#f59e0b] bg-[#0b2254] px-4 py-2 text-xs font-semibold text-white">§ 01 生态合作伙伴返利核算总表</div>
            <div class="grid grid-cols-2 divide-x divide-y divide-[#d5e0f2] lg:grid-cols-4 lg:divide-y-0">
              <div class="px-4 py-3.5"><p class="text-[11px] text-[#5b6f94]">{{ t('affiliate.stats.rebateRate') }}</p><p class="mt-1 font-mono text-2xl font-bold text-[#1d4ed8]">{{ formattedRebateRate }}%</p></div>
              <div class="px-4 py-3.5"><p class="text-[11px] text-[#5b6f94]">{{ t('affiliate.stats.invitedUsers') }}</p><p class="mt-1 font-mono text-2xl font-bold text-[#0b2254]">{{ formatCount(detail.aff_count) }} 户</p></div>
              <div class="px-4 py-3.5"><p class="text-[11px] text-[#5b6f94]">{{ t('affiliate.stats.availableQuota') }}</p><p class="mt-1 font-mono text-2xl font-bold text-emerald-700">{{ formatCurrency(detail.aff_quota) }}</p></div>
              <div class="px-4 py-3.5"><p class="text-[11px] text-[#5b6f94]">{{ t('affiliate.stats.totalQuota') }}</p><p class="mt-1 font-mono text-2xl font-bold text-[#0b2254]">{{ formatCurrency(detail.aff_history_quota) }}</p></div>
            </div>
          </div>

          <div class="grid grid-cols-1 gap-5 lg:grid-cols-12">
            <div class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white lg:col-span-8">
              <div class="border-b border-[#d5e0f2] bg-[#f4f7fd] px-4 py-2 text-xs font-semibold text-[#0b2254]">§ 02 专属推广凭证与邀请规范</div>
              <div class="grid gap-4 p-4 md:grid-cols-2">
                <div class="border border-[#d5e0f2] bg-[#f8fbff] p-3">
                  <p class="text-[11px] font-semibold text-[#475b7c]">{{ t('affiliate.yourCode') }}</p>
                  <div class="mt-2 flex items-center gap-2">
                    <code class="flex-1 truncate font-mono text-sm font-bold text-[#0b2254]">{{ detail.aff_code }}</code>
                    <button class="rounded-[3px] border border-[#1d4ed8] px-2.5 py-1 text-[11px] font-semibold text-[#1d4ed8] hover:bg-[#edf3ff]" @click="copyCode">{{ t('affiliate.copyCode') }}</button>
                  </div>
                </div>
                <div class="border border-[#d5e0f2] bg-[#f8fbff] p-3">
                  <p class="text-[11px] font-semibold text-[#475b7c]">{{ t('affiliate.inviteLink') }}</p>
                  <div class="mt-2 flex items-center gap-2">
                    <code class="flex-1 truncate font-mono text-xs text-[#334155]">{{ inviteLink }}</code>
                    <button class="rounded-[3px] border border-[#0b2254] px-2.5 py-1 text-[11px] font-semibold text-[#0b2254] hover:bg-[#edf3ff]" @click="copyInviteLink">{{ t('affiliate.copyLink') }}</button>
                  </div>
                </div>
              </div>
            </div>
            <div class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white lg:col-span-4">
              <div class="border-b border-[#d5e0f2] bg-[#f4f7fd] px-4 py-2 text-xs font-semibold text-[#0b2254]">§ 03 返利额度划转核销</div>
              <div class="flex flex-col justify-between gap-3 p-4">
                <p class="text-xs text-[#475b7c]">可将已结算返利额度直接划入企业预付账户余额，用于算力抵扣。</p>
                <button class="w-full rounded-[4px] bg-[#1d4ed8] py-2 text-xs font-semibold text-white hover:bg-[#1e40af] disabled:opacity-50" :disabled="transferring || detail.aff_quota <= 0" @click="transferQuota">
                  {{ transferring ? t('affiliate.transfer.transferring') : t('affiliate.transfer.button') }}
                </button>
              </div>
            </div>
          </div>

          <div class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white">
            <div class="border-b-2 border-[#f59e0b] bg-[#0b2254] px-4 py-2 text-xs font-semibold text-white">§ 04 关联签约租户明细台账</div>
            <div v-if="detail.invitees.length === 0" class="p-6 text-center text-xs text-[#64748b]">{{ t('affiliate.invitees.empty') }}</div>
            <div v-else class="overflow-x-auto">
              <table class="w-full border-collapse text-left text-xs">
                <thead>
                  <tr class="bg-[#edf3ff] text-[#0b2254]">
                    <th class="border-b border-r border-[#c9d9f3] px-3.5 py-2.5">{{ t('affiliate.invitees.columns.email') }}</th>
                    <th class="border-b border-r border-[#c9d9f3] px-3 py-2.5">{{ t('affiliate.invitees.columns.username') }}</th>
                    <th class="border-b border-r border-[#c9d9f3] px-3 py-2.5 text-right">{{ t('affiliate.invitees.columns.rebate') }}</th>
                    <th class="border-b border-[#c9d9f3] px-3.5 py-2.5">{{ t('affiliate.invitees.columns.joinedAt') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="item in detail.invitees" :key="item.user_id" class="hover:bg-[#f4f8ff]">
                    <td class="border-b border-r border-[#d5e0f2] px-3.5 py-2.5 font-medium text-[#0b2254]">{{ item.email || '-' }}</td>
                    <td class="border-b border-r border-[#d5e0f2] px-3 py-2.5 text-[#334155]">{{ item.username || '-' }}</td>
                    <td class="border-b border-r border-[#d5e0f2] px-3 py-2.5 text-right font-mono font-bold text-emerald-700">{{ formatCurrency(item.total_rebate) }}</td>
                    <td class="border-b border-[#d5e0f2] px-3.5 py-2.5 font-mono text-[11px] text-[#475b7c]">{{ formatDateTime(item.created_at) || '-' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </template>

        <!-- 1C (04) & Default -->
        <template v-else>
          <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            <div :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-gradient-to-br from-[#f5f0ff] to-white p-5 shadow-[0_10px_24px_rgba(91,61,245,0.06)]' : 'card p-5'">
              <p class="flex items-center gap-1.5 text-sm text-gray-500 dark:text-dark-400">
                <Icon name="dollar" size="sm" class="text-primary-500" />
                {{ t('affiliate.stats.rebateRate') }}
              </p>
              <p class="mt-2 text-2xl font-semibold text-primary-600 dark:text-primary-400">
                {{ formattedRebateRate }}<span class="ml-0.5 text-base font-medium">%</span>
              </p>
              <p class="mt-1 text-xs text-gray-400 dark:text-dark-500">{{ t('affiliate.stats.rebateRateHint') }}</p>
            </div>
            <div :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-gradient-to-br from-[#f0f5ff] to-white p-5 shadow-[0_10px_24px_rgba(91,61,245,0.06)]' : 'card p-5'">
              <p class="text-sm text-gray-500 dark:text-dark-400">{{ t('affiliate.stats.invitedUsers') }}</p>
              <p class="mt-2 text-2xl font-semibold text-gray-900 dark:text-white">{{ formatCount(detail.aff_count) }}</p>
            </div>
            <div :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-gradient-to-br from-[#effdf5] to-white p-5 shadow-[0_10px_24px_rgba(91,61,245,0.06)]' : 'card p-5'">
              <p class="text-sm text-gray-500 dark:text-dark-400">{{ t('affiliate.stats.availableQuota') }}</p>
              <p class="mt-2 text-2xl font-semibold text-emerald-600 dark:text-emerald-400">{{ formatCurrency(detail.aff_quota) }}</p>
            </div>
            <div :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-gradient-to-br from-[#fff5ef] to-white p-5 shadow-[0_10px_24px_rgba(91,61,245,0.06)]' : 'card p-5'">
              <p class="text-sm text-gray-500 dark:text-dark-400">{{ t('affiliate.stats.totalQuota') }}</p>
              <p class="mt-2 text-2xl font-semibold text-gray-900 dark:text-white">{{ formatCurrency(detail.aff_history_quota) }}</p>
              <p v-if="detail.aff_frozen_quota > 0" class="mt-1 text-xs text-amber-600 dark:text-amber-400">{{ t('affiliate.stats.frozenQuota') }}: {{ formatCurrency(detail.aff_frozen_quota) }}</p>
            </div>
          </div>

          <div :class="vcSkinId === '04' ? 'rounded-[24px] border border-[#e6defc] bg-white p-6 shadow-[0_12px_28px_rgba(91,61,245,0.06)]' : 'card p-6'">
            <h3 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('affiliate.title') }}</h3>
            <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('affiliate.description') }}</p>
            <div class="mt-5 grid gap-4 md:grid-cols-2">
              <div class="space-y-2">
                <p class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('affiliate.yourCode') }}</p>
                <div class="flex flex-col items-stretch gap-2 rounded-xl border border-gray-200 bg-gray-50 px-3 py-2 dark:border-dark-700 dark:bg-dark-900 sm:flex-row sm:items-center">
                  <code class="min-w-0 break-all text-sm font-semibold text-gray-900 dark:text-white sm:flex-1 sm:truncate">{{ detail.aff_code }}</code>
                  <button class="btn btn-secondary btn-sm w-full sm:w-auto sm:shrink-0" @click="copyCode"><Icon name="copy" size="sm" /><span>{{ t('affiliate.copyCode') }}</span></button>
                </div>
              </div>
              <div class="space-y-2">
                <p class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('affiliate.inviteLink') }}</p>
                <div class="flex flex-col items-stretch gap-2 rounded-xl border border-gray-200 bg-gray-50 px-3 py-2 dark:border-dark-700 dark:bg-dark-900 sm:flex-row sm:items-center">
                  <code class="min-w-0 break-all text-sm text-gray-700 dark:text-gray-300 sm:flex-1 sm:truncate">{{ inviteLink }}</code>
                  <button class="btn btn-secondary btn-sm w-full sm:w-auto sm:shrink-0" @click="copyInviteLink"><Icon name="copy" size="sm" /><span>{{ t('affiliate.copyLink') }}</span></button>
                </div>
              </div>
            </div>
            <div class="mt-5 rounded-xl border border-primary-200 bg-primary-50 p-4 dark:border-primary-900/40 dark:bg-primary-900/20">
              <p class="text-sm font-medium text-primary-800 dark:text-primary-200">{{ t('affiliate.tips.title') }}</p>
              <ul class="mt-2 space-y-1 text-sm text-primary-700 dark:text-primary-300">
                <li>1. {{ t('affiliate.tips.line1') }}</li>
                <li>2. {{ t('affiliate.tips.line2', { rate: `${formattedRebateRate}%` }) }}</li>
                <li>3. {{ t('affiliate.tips.line3') }}</li>
                <li v-if="detail.aff_frozen_quota > 0">4. {{ t('affiliate.tips.line4') }}</li>
              </ul>
            </div>
          </div>

          <div :class="vcSkinId === '04' ? 'rounded-[24px] border border-[#e6defc] bg-white p-6 shadow-[0_12px_28px_rgba(91,61,245,0.06)]' : 'card p-6'">
            <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
              <div>
                <h3 class="text-base font-semibold text-gray-900 dark:text-white">{{ t('affiliate.transfer.title') }}</h3>
                <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('affiliate.transfer.description') }}</p>
              </div>
              <button class="btn btn-primary" :disabled="transferring || detail.aff_quota <= 0" @click="transferQuota">
                <Icon v-if="transferring" name="refresh" size="sm" class="animate-spin" />
                <Icon v-else name="dollar" size="sm" />
                <span>{{ transferring ? t('affiliate.transfer.transferring') : t('affiliate.transfer.button') }}</span>
              </button>
            </div>
            <p v-if="detail.aff_quota <= 0" class="mt-3 text-sm text-amber-600 dark:text-amber-400">{{ t('affiliate.transfer.empty') }}</p>
          </div>

          <div :class="vcSkinId === '04' ? 'tk-vc4-float-table' : 'card p-6'">
            <h3 :class="vcSkinId === '04' ? 'px-3 pt-2 text-base font-semibold text-[#251b4d]' : 'text-base font-semibold text-gray-900 dark:text-white'">{{ t('affiliate.invitees.title') }}</h3>
            <div v-if="detail.invitees.length === 0" class="mt-4 rounded-xl border border-dashed border-gray-300 p-6 text-center text-sm text-gray-500 dark:border-dark-700 dark:text-dark-400">{{ t('affiliate.invitees.empty') }}</div>
            <div v-else class="mt-4 overflow-x-auto">
              <table class="w-full min-w-[560px] text-left text-sm">
                <thead>
                  <tr class="border-b border-gray-200 text-gray-500 dark:border-dark-700 dark:text-dark-400">
                    <th class="px-3 py-2 font-medium">{{ t('affiliate.invitees.columns.email') }}</th>
                    <th class="px-3 py-2 font-medium">{{ t('affiliate.invitees.columns.username') }}</th>
                    <th class="px-3 py-2 font-medium text-right">{{ t('affiliate.invitees.columns.rebate') }}</th>
                    <th class="px-3 py-2 font-medium">{{ t('affiliate.invitees.columns.joinedAt') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="item in detail.invitees" :key="item.user_id" class="border-b border-gray-100 last:border-b-0 dark:border-dark-800">
                    <td class="px-3 py-3 text-gray-900 dark:text-white">{{ item.email || '-' }}</td>
                    <td class="px-3 py-3 text-gray-700 dark:text-gray-300">{{ item.username || '-' }}</td>
                    <td class="px-3 py-3 text-right font-medium text-emerald-600 dark:text-emerald-400">{{ formatCurrency(item.total_rebate) }}</td>
                    <td class="px-3 py-3 text-gray-700 dark:text-gray-300">{{ formatDateTime(item.created_at) || '-' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </template>
      </template>
    </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import userAPI from '@/api/user'
import type { UserAffiliateDetail } from '@/types'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import { useClipboard } from '@/composables/useClipboard'
import { formatCurrency, formatDateTime } from '@/utils/format'
import { extractApiErrorMessage } from '@/utils/apiError'

import { useVcSkinId } from '@/utils/vcSkin.tk'

const vcSkinId = useVcSkinId()
const { t } = useI18n()
const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()
const { copyToClipboard } = useClipboard()

const loading = ref(true)
const transferring = ref(false)
const detail = ref<UserAffiliateDetail | null>(null)

const hasAffiliateAccess = computed(() => {
  if (!authStore.isAdmin && authStore.user?.affiliate_enabled === false) {
    return false
  }
  if (appStore.publicSettingsLoaded && appStore.cachedPublicSettings?.affiliate_enabled === false) {
    return false
  }
  return true
})

const inviteLink = computed(() => {
  if (!detail.value) return ''
  if (typeof window === 'undefined') return `/register?aff=${encodeURIComponent(detail.value.aff_code)}`
  return `${window.location.origin}/register?aff=${encodeURIComponent(detail.value.aff_code)}`
})

// Rebate rate is a percentage in the range [0, 100]; backend already clamps it.
// We trim trailing zeros (e.g. 20.00 → "20", 12.50 → "12.5") for a cleaner UI.
const formattedRebateRate = computed(() => {
  const v = detail.value?.effective_rebate_rate_percent ?? 0
  const rounded = Math.round(v * 100) / 100
  return Number.isInteger(rounded) ? String(rounded) : rounded.toString()
})

function formatCount(value: number): string {
  return value.toLocaleString()
}

async function loadAffiliateDetail(silent = false): Promise<void> {
  if (!hasAffiliateAccess.value) {
    void router?.replace('/dashboard')
    return
  }
  if (!silent) {
    loading.value = true
  }
  try {
    detail.value = await userAPI.getAffiliateDetail()
  } catch (error: any) {
    const status = error?.response?.status ?? error?.status
    if (status === 401 || status === 403) {
      void router?.replace('/dashboard')
      return
    }
    appStore.showError(extractApiErrorMessage(error, t('affiliate.loadFailed')))
  } finally {
    if (!silent) {
      loading.value = false
    }
  }
}

async function copyCode(): Promise<void> {
  if (!detail.value?.aff_code) return
  await copyToClipboard(detail.value.aff_code, t('affiliate.codeCopied'))
}

async function copyInviteLink(): Promise<void> {
  if (!inviteLink.value) return
  await copyToClipboard(inviteLink.value, t('affiliate.linkCopied'))
}

async function transferQuota(): Promise<void> {
  if (!detail.value || detail.value.aff_quota <= 0 || transferring.value) return
  transferring.value = true
  try {
    const resp = await userAPI.transferAffiliateQuota()
    appStore.showSuccess(t('affiliate.transfer.success', { amount: formatCurrency(resp.transferred_quota) }))
    await Promise.all([
      loadAffiliateDetail(true),
      authStore.refreshUser().catch(() => undefined),
    ])
  } catch (error) {
    appStore.showError(extractApiErrorMessage(error, t('affiliate.transferFailed')))
  } finally {
    transferring.value = false
  }
}

watch(
  () => [authStore.isAdmin, authStore.user?.affiliate_enabled, appStore.publicSettingsLoaded, appStore.cachedPublicSettings?.affiliate_enabled] as const,
  () => {
    if (!hasAffiliateAccess.value) {
      void router?.replace('/dashboard')
    }
  },
  { immediate: true },
)

onMounted(() => {
  if (!hasAffiliateAccess.value) {
    void router?.replace('/dashboard')
    return
  }
  void loadAffiliateDetail()
})
</script>
