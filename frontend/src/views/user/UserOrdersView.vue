<template>
    <div :class="vcSkinId === '02' || vcSkinId === '03' ? 'mx-auto max-w-[1360px] space-y-5' : 'space-y-4'">
      <!-- 1C (04): Floating lavender pill summary strip + capsule actions -->
      <div
        v-if="vcSkinId === '04'"
        class="flex flex-wrap items-center justify-between gap-4 rounded-[24px] border border-[#e6defc] bg-gradient-to-r from-[#f6f1ff] via-white to-[#fff5f0] px-6 py-4 shadow-[0_10px_28px_rgba(91,61,245,0.06)]"
      >
        <div class="flex flex-wrap items-center gap-6">
          <div>
            <p class="text-[11px] font-medium text-[#706496]">累计订单</p>
            <p class="text-2xl font-bold text-[#251b4d] tabular-nums">{{ pagination.total }}</p>
          </div>
          <div class="h-8 w-px bg-[#e4dcfa]" />
          <div>
            <p class="text-[11px] font-medium text-[#706496]">本页已结算</p>
            <p class="text-2xl font-bold text-[#5b3df5] tabular-nums">${{ settledSum.toFixed(2) }}</p>
          </div>
          <div class="h-8 w-px bg-[#e4dcfa]" />
          <div>
            <p class="text-[11px] font-medium text-[#706496]">待支付单据</p>
            <p class="text-2xl font-bold text-amber-600 tabular-nums">{{ pendingCount }}</p>
          </div>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <div class="flex flex-wrap gap-1 rounded-full bg-[#f1ecff] p-1">
            <button
              v-for="opt in statusFilters"
              :key="opt.value"
              type="button"
              class="rounded-full px-3 py-1 text-xs font-medium transition-all"
              :class="currentFilter === opt.value ? 'bg-[#5b3df5] text-white shadow-sm' : 'text-[#5b4f82] hover:text-[#3b25a8]'"
              @click="currentFilter = opt.value; handlePageChange(1)"
            >
              {{ opt.label }}
            </button>
          </div>
          <button @click="fetchOrders" :disabled="loading" class="rounded-full border border-[#dfd7fb] bg-white p-2 text-[#5b3df5] hover:bg-[#f5f0ff]" :title="t('common.refresh')">
            <Icon name="refresh" size="sm" :class="loading ? 'animate-spin' : ''" />
          </button>
          <button class="rounded-full bg-gradient-to-r from-[#5b3df5] to-[#7c5cfc] px-4 py-2 text-xs font-semibold text-white shadow-sm" @click="router.push('/purchase')">
            {{ t('payment.result.backToRecharge') }}
          </button>
        </div>
      </div>

      <!-- 3C (03): Enterprise § 01 Settlement Summary + Square Sapphire Filter Strip -->
      <template v-else-if="vcSkinId === '03'">
        <div class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white shadow-sm">
          <div class="border-b-2 border-[#f59e0b] bg-[#0b2254] px-4 py-2.5 text-xs font-semibold text-white">
            § 01 结算单据与资金核销汇总
          </div>
          <div class="grid grid-cols-2 divide-x divide-y divide-[#d5e0f2] text-xs lg:grid-cols-4 lg:divide-y-0">
            <div class="px-4 py-3"><p class="text-[11px] text-[#5b6f94]">订单记录总数</p><p class="mt-1 font-mono text-xl font-bold text-[#0b2254] tabular-nums">{{ pagination.total }} 笔</p></div>
            <div class="px-4 py-3"><p class="text-[11px] text-[#5b6f94]">已核销实付总额</p><p class="mt-1 font-mono text-xl font-bold text-[#1d4ed8] tabular-nums">${{ settledSum.toFixed(2) }}</p></div>
            <div class="px-4 py-3"><p class="text-[11px] text-[#5b6f94]">待支付挂账单</p><p class="mt-1 font-mono text-xl font-bold text-amber-700 tabular-nums">{{ pendingCount }} 笔</p></div>
            <div class="px-4 py-3"><p class="text-[11px] text-[#5b6f94]">退款冲正单据</p><p class="mt-1 font-mono text-xl font-bold text-[#0b2254] tabular-nums">{{ refundedCount }} 笔</p></div>
          </div>
        </div>
        <div class="flex flex-wrap items-center justify-between gap-3 rounded-[6px] border border-[#b9cbe8] border-l-4 border-l-[#1d4ed8] bg-white px-4 py-3">
          <div class="flex items-center gap-3">
            <span class="text-xs font-semibold text-[#0b2254]">§ 02 交易状态检索</span>
            <Select v-model="currentFilter" :options="statusFilters" class="w-40" @change="handlePageChange(1)" />
          </div>
          <div class="flex items-center gap-2">
            <button @click="fetchOrders" :disabled="loading" class="btn btn-secondary rounded-[4px]" :title="t('common.refresh')">
              <Icon name="refresh" size="sm" :class="loading ? 'animate-spin' : ''" />
            </button>
            <button class="rounded-[4px] bg-[#1d4ed8] px-4 py-2 text-xs font-semibold text-white hover:bg-[#1e40af]" @click="router.push('/purchase')">
              {{ t('payment.result.backToRecharge') }}
            </button>
          </div>
        </div>
      </template>

      <!-- 2C (02): Asymmetric Left Vertical Invoice Facet Rail + Right Dark-Thead Grid -->
      <div v-if="vcSkinId === '02'" class="grid grid-cols-1 items-start gap-5 lg:grid-cols-[248px_minmax(0,1fr)]">
        <aside class="overflow-hidden rounded-xl border border-[#c5dce2] bg-white shadow-sm">
          <div class="border-b border-cyan-500/20 bg-[#06161d] p-4 text-cyan-50">
            <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/75">INVOICE LEDGER</p>
            <p class="mt-1 font-mono text-2xl font-bold text-white tabular-nums">${{ settledSum.toFixed(2) }}</p>
            <p class="mt-0.5 font-mono text-[11px] text-emerald-300">{{ pagination.total }} orders · {{ pendingCount }} pending</p>
          </div>
          <div class="space-y-3 p-3.5">
            <p class="font-mono text-[10px] font-semibold uppercase tracking-wider text-[#4d6f77]">Status Facets</p>
            <div class="space-y-1">
              <button
                v-for="opt in statusFilters"
                :key="opt.value"
                type="button"
                class="flex w-full items-center justify-between rounded-md px-3 py-2 text-left font-mono text-xs transition-colors"
                :class="currentFilter === opt.value ? 'bg-[#0b2229] font-bold text-cyan-50' : 'text-[#28535d] hover:bg-[#eef7f8]'"
                @click="currentFilter = opt.value; handlePageChange(1)"
              >
                <span>{{ opt.label }}</span>
                <span v-if="currentFilter === opt.value" class="h-1.5 w-1.5 rounded-full bg-cyan-300"></span>
              </button>
            </div>
            <div class="border-t border-[#e1eef0] pt-3 space-y-2">
              <button class="w-full rounded-lg bg-[#d94e14] py-2 font-mono text-xs font-bold uppercase tracking-wider text-white hover:bg-[#c0420e]" @click="router.push('/purchase')">
                + Top Up Credits
              </button>
              <button @click="fetchOrders" :disabled="loading" class="w-full rounded-lg border border-[#c5dce2] py-1.5 font-mono text-xs text-[#0b4b52] hover:bg-[#f0f8f9]">
                {{ t('common.refresh') }}
              </button>
            </div>
          </div>
        </aside>

        <div class="min-w-0 space-y-4">
          <div class="overflow-hidden rounded-xl border border-[#c5dce2] bg-white shadow-sm tk-vc-order-table">
            <OrderTable :orders="orders" :loading="loading">
              <template #actions="{ row }">
                <div class="flex items-center gap-2">
                  <button v-if="row.status === 'PENDING'" @click="handleCancel(row.id)" class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-yellow-600 hover:bg-yellow-50 dark:text-yellow-400 dark:hover:bg-yellow-900/20">
                    <Icon name="x" size="sm" />
                    <span>{{ t('payment.orders.cancel') }}</span>
                  </button>
                  <button v-if="canRequestRefund(row)" @click="openRefundDialog(row)" class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-purple-600 hover:bg-purple-50 dark:text-purple-400 dark:hover:bg-purple-900/20">
                    <Icon name="dollar" size="sm" />
                    <span>{{ t('payment.orders.requestRefund') }}</span>
                  </button>
                </div>
              </template>
            </OrderTable>
          </div>
          <Pagination
            v-if="pagination.total > 0"
            :page="pagination.page"
            :total="pagination.total"
            :page-size="pagination.page_size"
            @update:page="handlePageChange"
            @update:pageSize="handlePageSizeChange"
          />
        </div>
      </div>

      <!-- 1C / 3C / Default Table Stack -->
      <template v-else>
        <div v-if="!vcSkinId" class="card p-4">
          <div class="flex flex-wrap items-center gap-3">
            <Select v-model="currentFilter" :options="statusFilters" class="w-36" @change="handlePageChange(1)" />
            <div class="flex flex-1 items-center justify-end gap-2">
              <button @click="fetchOrders" :disabled="loading" class="btn btn-secondary" :title="t('common.refresh')">
                <Icon name="refresh" size="md" :class="loading ? 'animate-spin' : ''" />
              </button>
              <button class="btn btn-primary" @click="router.push('/purchase')">{{ t('payment.result.backToRecharge') }}</button>
            </div>
          </div>
        </div>

        <div :class="vcSkinId === '04' ? 'tk-vc-order-table tk-vc4-float-table' : vcSkinId === '03' ? 'tk-vc-order-table tk-vc3-ledger-table overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white' : ''">
          <OrderTable :orders="orders" :loading="loading">
            <template #actions="{ row }">
              <div class="flex items-center gap-2">
                <button v-if="row.status === 'PENDING'" @click="handleCancel(row.id)" class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-yellow-600 hover:bg-yellow-50 dark:text-yellow-400 dark:hover:bg-yellow-900/20">
                  <Icon name="x" size="sm" />
                  <span>{{ t('payment.orders.cancel') }}</span>
                </button>
                <button v-if="canRequestRefund(row)" @click="openRefundDialog(row)" class="inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium text-purple-600 hover:bg-purple-50 dark:text-purple-400 dark:hover:bg-purple-900/20">
                  <Icon name="dollar" size="sm" />
                  <span>{{ t('payment.orders.requestRefund') }}</span>
                </button>
              </div>
            </template>
          </OrderTable>
        </div>

        <Pagination
          v-if="pagination.total > 0"
          :page="pagination.page"
          :total="pagination.total"
          :page-size="pagination.page_size"
          @update:page="handlePageChange"
          @update:pageSize="handlePageSizeChange"
        />
      </template>
    </div>

    <!-- Cancel Confirm Dialog -->
    <BaseDialog :show="!!cancelTargetId" :title="t('payment.orders.cancel')" width="narrow" @close="cancelTargetId = null">
      <p class="text-sm text-gray-600 dark:text-gray-300">{{ t('payment.confirmCancel') }}</p>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button class="btn btn-secondary" @click="cancelTargetId = null">{{ t('common.cancel') }}</button>
          <button class="btn btn-danger" :disabled="actionLoading" @click="confirmCancel">{{ actionLoading ? t('common.processing') : t('payment.orders.cancel') }}</button>
        </div>
      </template>
    </BaseDialog>

    <!-- Refund Dialog -->
    <BaseDialog :show="!!refundTarget" :title="t('payment.orders.requestRefund')" @close="refundTarget = null">
      <div v-if="refundTarget" class="space-y-4">
        <div class="rounded-xl bg-gray-50 p-4 dark:bg-dark-800">
          <div class="flex justify-between text-sm">
            <span class="text-gray-500 dark:text-gray-400">{{ t('payment.orders.orderId') }}</span>
            <span class="font-mono text-gray-900 dark:text-white">#{{ refundTarget.id }}</span>
          </div>
          <div class="mt-2 flex justify-between text-sm">
            <span class="text-gray-500 dark:text-gray-400">{{ t('payment.orders.amount') }}</span>
            <span class="text-gray-900 dark:text-white">${{ refundTarget.amount.toFixed(2) }}</span>
          </div>
        </div>
        <div>
          <label class="input-label">{{ t('payment.refundReason') }}</label>
          <textarea v-model="refundReason" rows="3" class="input mt-1 w-full" :placeholder="t('payment.refundReasonPlaceholder')" />
        </div>
      </div>
      <template #footer>
        <div class="flex justify-end gap-3">
          <button class="btn btn-secondary" @click="refundTarget = null">{{ t('common.cancel') }}</button>
          <button class="btn btn-primary" :disabled="actionLoading || !refundReason.trim()" @click="confirmRefund">{{ actionLoading ? t('common.processing') : t('payment.orders.requestRefund') }}</button>
        </div>
      </template>
    </BaseDialog>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAppStore } from '@/stores'
import { paymentAPI } from '@/api/payment'
import { extractI18nErrorMessage } from '@/utils/apiError'
import type { PaymentOrder } from '@/types/payment'
import Pagination from '@/components/common/Pagination.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import OrderTable from '@/components/payment/OrderTable.vue'

import { useVcSkinId } from '@/utils/vcSkin.tk'

const vcSkinId = useVcSkinId()
const { t } = useI18n()
const router = useRouter()
const appStore = useAppStore()

const loading = ref(false)
const actionLoading = ref(false)
const orders = ref<PaymentOrder[]>([])
const refundEligibleProviders = ref<Set<string>>(new Set())
const currentFilter = ref('')
const cancelTargetId = ref<number | null>(null)
const refundTarget = ref<PaymentOrder | null>(null)
const refundReason = ref('')
const pagination = reactive({ page: 1, page_size: 20, total: 0 })

const settledSum = computed(() => orders.value.filter((o) => o.status === 'COMPLETED' || o.status === 'PAID').reduce((acc, o) => acc + (o.pay_amount || 0), 0))
const pendingCount = computed(() => orders.value.filter((o) => o.status === 'PENDING').length)
const refundedCount = computed(() => orders.value.filter((o) => o.status === 'REFUNDED').length)

const statusFilters = computed(() => [
  { value: '', label: t('common.all') },
  { value: 'PENDING', label: t('payment.status.pending') },
  { value: 'COMPLETED', label: t('payment.status.completed') },
  { value: 'FAILED', label: t('payment.status.failed') },
  { value: 'REFUNDED', label: t('payment.status.refunded') },
])

async function fetchOrders() {
  loading.value = true
  try {
    const res = await paymentAPI.getMyOrders({
      page: pagination.page,
      page_size: pagination.page_size,
      status: currentFilter.value || undefined,
    })
    orders.value = res.data.items || []
    pagination.total = res.data.total || 0
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    loading.value = false
  }
}

function handlePageChange(page: number) { pagination.page = page; fetchOrders() }
function handlePageSizeChange(size: number) { pagination.page_size = size; pagination.page = 1; fetchOrders() }

function handleCancel(orderId: number) { cancelTargetId.value = orderId }

async function confirmCancel() {
  if (!cancelTargetId.value) return
  actionLoading.value = true
  try {
    await paymentAPI.cancelOrder(cancelTargetId.value)
    appStore.showSuccess(t('common.success'))
    cancelTargetId.value = null
    await fetchOrders()
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    actionLoading.value = false
  }
}

function openRefundDialog(order: PaymentOrder) { refundTarget.value = order; refundReason.value = '' }

async function confirmRefund() {
  if (!refundTarget.value || !refundReason.value.trim()) return
  actionLoading.value = true
  try {
    await paymentAPI.requestRefund(refundTarget.value.id, { reason: refundReason.value.trim() })
    appStore.showSuccess(t('common.success'))
    refundTarget.value = null
    refundReason.value = ''
    await fetchOrders()
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  } finally {
    actionLoading.value = false
  }
}

function canRequestRefund(order: PaymentOrder): boolean {
  if (order.status !== 'COMPLETED') return false
  if (!order.provider_instance_id) return false
  return refundEligibleProviders.value.has(order.provider_instance_id)
}

async function loadRefundEligibility() {
  try {
    const res = await paymentAPI.getRefundEligibleProviders()
    refundEligibleProviders.value = new Set(res.data.provider_instance_ids || [])
  } catch { /* ignore — default to hiding refund button */ }
}

onMounted(() => { fetchOrders(); loadRefundEligibility() })
</script>
