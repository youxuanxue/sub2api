<template>
  <div :class="vcSkinId === '02' || vcSkinId === '03' ? 'mx-auto max-w-[1380px] space-y-5' : 'space-y-6'">
    <!-- 2C (02): Dark Obsidian Ticket Triage Telemetry Bar + 2-Col Compact Developer Queue -->
    <template v-if="vcSkinId === '02'">
      <div class="grid grid-cols-2 divide-x divide-cyan-500/20 overflow-hidden rounded-xl border border-[#144350] bg-[#06161d] text-cyan-50 shadow-[0_12px_28px_rgba(6,22,29,0.2)] lg:grid-cols-4">
        <div class="px-5 py-3.5"><p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">Total Tickets</p><p class="mt-1 font-mono text-2xl font-bold text-white tabular-nums">{{ tickets.length }}</p></div>
        <div class="px-5 py-3.5"><p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">Open</p><p class="mt-1 font-mono text-2xl font-bold text-amber-300 tabular-nums">{{ countBy('open') }}</p></div>
        <div class="px-5 py-3.5"><p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">Processing</p><p class="mt-1 font-mono text-2xl font-bold text-cyan-300 tabular-nums">{{ countBy('processing') }}</p></div>
        <div class="px-5 py-3.5"><p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">Resolved</p><p class="mt-1 font-mono text-2xl font-bold text-emerald-300 tabular-nums">{{ countBy('resolved') + countBy('closed') }}</p></div>
      </div>

      <div v-if="tickets.length === 0" class="rounded-xl border border-[#c5dce2] bg-white p-8 text-center text-sm text-gray-500">{{ t('feedback.empty') }}</div>
      <div v-else class="grid gap-3.5 md:grid-cols-2">
        <article
          v-for="ticket in tickets"
          :key="ticket.id"
          class="rounded-xl border border-[#c5dce2] border-l-4 bg-white p-4 shadow-sm"
          :class="ticket.status === 'open' ? 'border-l-[#d94e14]' : ticket.status === 'processing' ? 'border-l-[#00848b]' : 'border-l-emerald-500'"
        >
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0">
              <p class="font-mono text-[10px] font-semibold uppercase text-[#4d6f77]">{{ ticket.ticket_no }} · UID #{{ ticket.user_id }}</p>
              <h2 class="mt-1 truncate font-mono text-sm font-bold text-[#082027]">{{ ticket.subject }}</h2>
            </div>
            <select :value="ticket.status" class="input w-32 shrink-0 py-1 font-mono text-xs" @change="handleStatusChange(ticket, $event)">
              <option v-for="status in statuses" :key="status" :value="status">{{ t(`feedback.statuses.${status}`) }}</option>
            </select>
          </div>
          <p class="mt-2.5 whitespace-pre-wrap text-xs leading-relaxed text-[#46636b]">{{ ticket.content }}</p>
        </article>
      </div>
    </template>

    <!-- 3C (03): Enterprise § 01 Summary + Full-Grid Sapphire Work-Order Table -->
    <template v-else-if="vcSkinId === '03'">
      <div class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white shadow-sm">
        <div class="border-b-2 border-[#f59e0b] bg-[#0b2254] px-4 py-2 text-xs font-semibold text-white">§ 01 客户工单督办汇总</div>
        <div class="grid grid-cols-2 divide-x divide-[#d5e0f2] text-xs lg:grid-cols-4">
          <div class="px-4 py-3"><p class="text-[11px] text-[#5b6f94]">累计工单数</p><p class="mt-1 font-mono text-xl font-bold text-[#0b2254]">{{ tickets.length }} 单</p></div>
          <div class="px-4 py-3"><p class="text-[11px] text-[#5b6f94]">待受理</p><p class="mt-1 font-mono text-xl font-bold text-amber-700">{{ countBy('open') }} 单</p></div>
          <div class="px-4 py-3"><p class="text-[11px] text-[#5b6f94]">处理中</p><p class="mt-1 font-mono text-xl font-bold text-[#1d4ed8]">{{ countBy('processing') }} 单</p></div>
          <div class="px-4 py-3"><p class="text-[11px] text-[#5b6f94]">已办结</p><p class="mt-1 font-mono text-xl font-bold text-emerald-700">{{ countBy('resolved') + countBy('closed') }} 单</p></div>
        </div>
      </div>

      <div class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white shadow-sm">
        <div class="border-b border-[#d5e0f2] bg-[#f4f7fd] px-4 py-2 text-xs font-semibold text-[#0b2254]">§ 02 政企客户工单受理与流转台账</div>
        <div v-if="tickets.length === 0" class="p-8 text-center text-xs text-[#64748b]">{{ t('feedback.empty') }}</div>
        <div v-else class="overflow-x-auto">
          <table class="w-full min-w-[820px] border-collapse text-left text-xs">
            <thead>
              <tr class="bg-[#0b2254] text-white">
                <th class="border-b-2 border-r border-[#1f3b7d] border-b-[#f59e0b] px-3.5 py-2.5">工单编号</th>
                <th class="border-b-2 border-r border-[#1f3b7d] border-b-[#f59e0b] px-3 py-2.5">申报租户</th>
                <th class="border-b-2 border-r border-[#1f3b7d] border-b-[#f59e0b] px-3.5 py-2.5">主题与诉求摘要</th>
                <th class="border-b-2 border-r border-[#1f3b7d] border-b-[#f59e0b] px-3 py-2.5 text-center">当前状态</th>
                <th class="border-b-2 border-b-[#f59e0b] px-3 py-2.5 text-center">状态流转操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="ticket in tickets" :key="ticket.id" class="hover:bg-[#f4f8ff]">
                <td class="border-b border-r border-[#d5e0f2] px-3.5 py-3 font-mono font-semibold text-[#1d4ed8]">{{ ticket.ticket_no }}</td>
                <td class="border-b border-r border-[#d5e0f2] px-3 py-3 font-mono text-[#0b2254]">租户 #{{ ticket.user_id }}</td>
                <td class="border-b border-r border-[#d5e0f2] px-3.5 py-3">
                  <p class="font-semibold text-[#0b2254]">{{ ticket.subject }}</p>
                  <p class="mt-0.5 text-[11px] text-[#5b6f94]">{{ ticket.content }}</p>
                </td>
                <td class="border-b border-r border-[#d5e0f2] px-3 py-3 text-center">
                  <span class="rounded-[3px] border border-[#c9d9f3] bg-[#edf3ff] px-2 py-0.5 text-[10px] font-semibold text-[#0b2254]">{{ t(`feedback.statuses.${ticket.status}`) }}</span>
                </td>
                <td class="border-b border-[#d5e0f2] px-3 py-3 text-center">
                  <select :value="ticket.status" class="input mx-auto w-28 py-1 text-xs" @change="handleStatusChange(ticket, $event)">
                    <option v-for="status in statuses" :key="status" :value="status">{{ t(`feedback.statuses.${status}`) }}</option>
                  </select>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </template>

    <!-- 1C (04): Pastel Status Pills + Floating Lavender Ticket Cards & Default -->
    <template v-else>
      <div v-if="!vcSkinId">
        <h1 class="text-2xl font-bold text-gray-900 dark:text-white">{{ t('feedback.adminTitle') }}</h1>
        <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('feedback.adminDescription') }}</p>
      </div>
      <div v-if="vcSkinId === '04'" class="flex flex-wrap items-center gap-3">
        <span class="rounded-full bg-[#efeafe] px-4 py-1.5 text-xs font-semibold text-[#5b3df5]">全部工单 {{ tickets.length }}</span>
        <span class="rounded-full bg-amber-50 px-4 py-1.5 text-xs font-semibold text-amber-700">待处理 {{ countBy('open') }}</span>
        <span class="rounded-full bg-sky-50 px-4 py-1.5 text-xs font-semibold text-sky-700">处理中 {{ countBy('processing') }}</span>
        <span class="rounded-full bg-emerald-50 px-4 py-1.5 text-xs font-semibold text-emerald-700">已解决 {{ countBy('resolved') + countBy('closed') }}</span>
      </div>
      <div class="space-y-3">
        <div v-if="tickets.length === 0" class="card p-6 text-sm text-gray-500">{{ t('feedback.empty') }}</div>
        <article
          v-for="ticket in tickets"
          :key="ticket.id"
          :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-white p-5 shadow-[0_8px_22px_rgba(91,61,245,0.05)]' : 'card p-5'"
        >
          <div class="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 class="font-semibold text-gray-900 dark:text-white">{{ ticket.subject }}</h2>
              <p class="text-xs text-gray-400">{{ ticket.ticket_no }} · user #{{ ticket.user_id }}</p>
            </div>
            <select :value="ticket.status" class="input w-36" @change="handleStatusChange(ticket, $event)">
              <option v-for="status in statuses" :key="status" :value="status">{{ t(`feedback.statuses.${status}`) }}</option>
            </select>
          </div>
          <p class="mt-3 whitespace-pre-wrap text-sm text-gray-600 dark:text-dark-300">{{ ticket.content }}</p>
        </article>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useVcSkinId } from '@/utils/vcSkin.tk'
import feedbackAPI, { type FeedbackStatus, type FeedbackTicket } from '@/api/feedback'
import { useAppStore } from '@/stores/app'

defineOptions({ name: 'AdminFeedbackView' })
const { t } = useI18n()
const appStore = useAppStore()
const vcSkinId = useVcSkinId()
const tickets = ref<FeedbackTicket[]>([])
const statuses: FeedbackStatus[] = ['open', 'processing', 'resolved', 'closed']
function countBy(status: FeedbackStatus) {
  return tickets.value.filter((tk) => tk.status === status).length
}
async function load() { tickets.value = await feedbackAPI.adminList() }
async function update(ticket: FeedbackTicket, status: FeedbackStatus) {
  try { ticket.status = (await feedbackAPI.adminUpdateStatus(ticket.id, status)).status }
  catch (error: any) { appStore.showError(error?.response?.data?.message || t('feedback.updateFailed')); await load() }
}
function handleStatusChange(ticket: FeedbackTicket, event: Event) {
  update(ticket, (event.target as HTMLSelectElement).value as FeedbackStatus)
}
onMounted(load)
</script>
