<template>
  <div class="mx-auto space-y-6" :class="vcSkinId === '02' ? 'tk-vc2-dual-grid max-w-[1360px]' : vcSkinId === '03' ? 'grid max-w-[1360px] grid-cols-1 items-start gap-5 space-y-0 lg:grid-cols-12' : 'max-w-5xl'">
    <div v-if="!vcSkinId">
      <h1 class="text-2xl font-bold text-gray-900 dark:text-white">{{ t('feedback.title') }}</h1>
      <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('feedback.description') }}</p>
    </div>

    <form
      :class="vcSkinId === '03' ? 'overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white lg:col-span-5' : vcSkinId === '04' ? 'space-y-4 rounded-[24px] border border-[#e6defc] bg-white p-6 shadow-[0_12px_28px_rgba(91,61,245,0.06)]' : 'card space-y-4 p-6'"
      @submit.prevent="submit"
    >
      <div v-if="vcSkinId === '03'" class="border-b-2 border-[#f59e0b] bg-[#0b2254] px-4 py-2.5 text-xs font-semibold text-white">§ 01 技术支持工单申报单</div>
      <div :class="vcSkinId === '03' ? 'space-y-4 p-5' : 'space-y-4'">
        <div class="grid gap-4 sm:grid-cols-2">
          <label class="block">
            <span class="input-label">{{ t('feedback.category') }}</span>
            <select v-model="form.category" class="input mt-1" required>
              <option v-for="category in categories" :key="category" :value="category">
                {{ t(`feedback.categories.${category}`) }}
              </option>
            </select>
          </label>
          <label class="block">
            <span class="input-label">{{ t('feedback.subject') }}</span>
            <input v-model="form.subject" class="input mt-1" maxlength="120" required />
          </label>
        </div>
        <label class="block">
          <span class="input-label">{{ t('feedback.content') }}</span>
          <textarea v-model="form.content" class="input mt-1 min-h-32" maxlength="4000" required />
        </label>
        <div class="flex justify-end">
          <button :class="vcSkinId === '03' ? 'rounded-[4px] bg-[#1d4ed8] px-5 py-2 text-xs font-semibold text-white hover:bg-[#1e40af]' : vcSkinId === '04' ? 'rounded-full bg-gradient-to-r from-[#5b3df5] to-[#7c5cfc] px-6 py-2 text-xs font-semibold text-white shadow-sm' : 'btn btn-primary'" type="submit" :disabled="submitting">
            {{ submitting ? '…' : t('feedback.submit') }}
          </button>
        </div>
      </div>
    </form>

    <div v-if="vcSkinId === '03'" class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white lg:col-span-7">
      <div class="border-b-2 border-[#f59e0b] bg-[#0b2254] px-4 py-2.5 text-xs font-semibold text-white">§ 02 历史工单受理台账</div>
      <div v-if="!loading && tickets.length === 0" class="p-8 text-center text-xs text-[#64748b]">{{ t('feedback.empty') }}</div>
      <table v-else class="w-full border-collapse text-left text-xs">
        <thead>
          <tr class="bg-[#edf3ff] text-[#0b2254]">
            <th class="border-b border-r border-[#c9d9f3] px-3 py-2">工单号</th>
            <th class="border-b border-r border-[#c9d9f3] px-3 py-2">主题与内容</th>
            <th class="border-b border-[#c9d9f3] px-3 py-2 text-center">状态</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="ticket in tickets" :key="ticket.id">
            <td class="border-b border-r border-[#d5e0f2] px-3 py-3 font-mono font-semibold text-[#1d4ed8]">{{ ticket.ticket_no }}</td>
            <td class="border-b border-r border-[#d5e0f2] px-3 py-3"><p class="font-semibold text-[#0b2254]">{{ ticket.subject }}</p><p class="mt-0.5 text-[11px] text-[#5b6f94]">{{ ticket.content }}</p></td>
            <td class="border-b border-[#d5e0f2] px-3 py-3 text-center"><span class="rounded-[3px] border border-[#c9d9f3] bg-[#edf3ff] px-2 py-0.5 text-[10px] font-semibold text-[#0b2254]">{{ t(`feedback.statuses.${ticket.status}`) }}</span></td>
          </tr>
        </tbody>
      </table>
    </div>

    <div v-else class="space-y-3">
      <div v-if="!loading && tickets.length === 0" class="card p-6 text-sm text-gray-500">{{ t('feedback.empty') }}</div>
      <article v-for="ticket in tickets" :key="ticket.id" :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-white p-5 shadow-[0_8px_22px_rgba(91,61,245,0.05)]' : 'card p-5'">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 class="font-semibold text-gray-900 dark:text-white">{{ ticket.subject }}</h2>
          <span class="badge badge-gray">{{ t(`feedback.statuses.${ticket.status}`) }}</span>
        </div>
        <p class="mt-2 whitespace-pre-wrap text-sm text-gray-600 dark:text-dark-300">{{ ticket.content }}</p>
        <p class="mt-3 text-xs text-gray-400">{{ t('feedback.ticketNo') }} {{ ticket.ticket_no }} · {{ formatDate(ticket.created_at) }}</p>
      </article>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { getActiveFacadeVariant } from '@/utils/theme.tk'
import { resolveFacadeSkinId } from '@/features/home/marketProfile.tk'
import feedbackAPI, { type FeedbackCategory, type FeedbackTicket } from '@/api/feedback'
import { useAppStore } from '@/stores/app'

defineOptions({ name: 'UserFeedbackView' })
const { t } = useI18n()
const appStore = useAppStore()
const vcSkinId = computed(() => (getActiveFacadeVariant() === 'c' ? resolveFacadeSkinId(typeof window !== 'undefined' ? window.location.hostname : '') : null))
const categories: FeedbackCategory[] = ['api', 'billing', 'technical', 'other']
const tickets = ref<FeedbackTicket[]>([])
const loading = ref(false)
const submitting = ref(false)
const form = reactive({ category: 'technical' as FeedbackCategory, subject: '', content: '' })

function formatDate(value: string) {
  return new Date(value).toLocaleString()
}
async function load() {
  loading.value = true
  try { tickets.value = await feedbackAPI.list() } finally { loading.value = false }
}
async function submit() {
  submitting.value = true
  try {
    await feedbackAPI.create(form)
    form.subject = ''
    form.content = ''
    appStore.showSuccess(t('feedback.submitted'))
    await load()
  } catch (error: any) {
    appStore.showError(error?.response?.data?.message || error?.message || 'Request failed')
  } finally { submitting.value = false }
}
onMounted(load)
</script>
