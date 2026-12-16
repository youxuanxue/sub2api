<template>
  <BaseDialog
    :show="show"
    :title="t('admin.announcements.modelLaunchStudio.title')"
    width="full"
    @close="emit('close')"
  >
    <div class="space-y-4">
      <!-- Top Bar: Pre-seeded Presets + Save / New Draft -->
      <div class="rounded-xl border border-gray-200 bg-gray-50/80 p-3 dark:border-dark-700 dark:bg-dark-800/60">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="mr-1 text-xs font-semibold uppercase tracking-wider text-gray-500 dark:text-gray-400">
              {{ t('admin.announcements.modelLaunchStudio.presetsLabel') }}
            </span>
            <button
              v-for="item in drafts"
              :key="item.id"
              type="button"
              @click="selectDraft(item)"
              :class="[
                'inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs font-medium transition-all',
                activeDraft.id === item.id
                  ? 'border-primary-500 bg-primary-50 text-primary-700 shadow-sm dark:border-primary-400 dark:bg-primary-900/30 dark:text-primary-300'
                  : 'border-gray-200 bg-white text-gray-700 hover:border-gray-300 hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-200'
              ]"
            >
              <span
                class="h-2 w-2 rounded-full"
                :style="{ backgroundColor: skinPrimaryColor(item.skin_id) }"
              />
              <span>{{ item.name }}</span>
            </button>
            <button
              type="button"
              @click="createBlankDraft"
              class="inline-flex items-center gap-1 rounded-lg border border-dashed border-gray-300 bg-white px-2.5 py-1.5 text-xs font-medium text-gray-600 hover:border-primary-400 hover:text-primary-600 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300"
            >
              + {{ t('admin.announcements.modelLaunchStudio.newDraft') }}
            </button>
          </div>

          <div class="flex items-center gap-2">
            <span
              :class="[
                'inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-medium',
                smtpConfigured
                  ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                  : 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
              ]"
            >
              <span class="h-1.5 w-1.5 rounded-full" :class="smtpConfigured ? 'bg-emerald-500' : 'bg-amber-500'" />
              {{
                smtpConfigured
                  ? t('admin.announcements.modelLaunchStudio.smtpReady')
                  : t('admin.announcements.modelLaunchStudio.smtpMissing')
              }}
            </span>
            <button
              type="button"
              @click="handleSaveDraft"
              :disabled="savingDraft"
              class="btn btn-secondary text-xs"
            >
              {{ savingDraft ? t('common.saving') : t('admin.announcements.modelLaunchStudio.saveDraft') }}
            </button>
            <button
              v-if="activeDraft.id && !activeDraft.built_in"
              type="button"
              @click="handleDeleteDraft"
              class="btn btn-secondary text-xs text-red-600 hover:text-red-700"
            >
              {{ t('common.delete') }}
            </button>
          </div>
        </div>
      </div>

      <!-- 5-Color Visual Skin Switcher (All 5 Preserved!) -->
      <div class="rounded-xl border border-gray-200 bg-white p-3 dark:border-dark-700 dark:bg-dark-800">
        <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
          <span class="text-xs font-semibold text-gray-700 dark:text-gray-200">
            {{ t('admin.announcements.modelLaunchStudio.skinLabel') }}
          </span>
          <span class="text-xs text-gray-500 dark:text-gray-400">
            {{ currentSkin?.benchmark_note }}
          </span>
        </div>
        <div class="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-5">
          <button
            v-for="skin in skins"
            :key="skin.id"
            type="button"
            @click="activeDraft.skin_id = skin.id"
            :class="[
              'flex items-center gap-2.5 rounded-xl border p-2.5 text-left transition-all',
              activeDraft.skin_id === skin.id
                ? 'border-primary-500 ring-2 ring-primary-500/20 dark:border-primary-400'
                : 'border-gray-200 hover:border-gray-300 dark:border-dark-600'
            ]"
          >
            <span
              class="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg border text-[11px] font-bold"
              :style="{
                backgroundColor: skin.canvas_bg,
                borderColor: skin.border,
                color: skin.primary
              }"
            >
              {{ skin.id }}
            </span>
            <div class="min-w-0 flex-1">
              <div class="truncate text-xs font-semibold text-gray-900 dark:text-white">
                {{ locale === 'en' ? skin.name_en : skin.name_zh }}
              </div>
              <div class="mt-0.5 flex items-center gap-1">
                <span class="h-2.5 w-2.5 rounded-full" :style="{ backgroundColor: skin.primary }" />
                <span class="h-2.5 w-2.5 rounded-full" :style="{ backgroundColor: skin.accent }" />
                <span class="truncate text-[11px] text-gray-500">{{ skin.primary }}</span>
              </div>
            </div>
          </button>
        </div>
      </div>

      <!-- Main Split Workspace: Left Editor / Right Live Email Preview -->
      <div class="grid grid-cols-1 gap-4 xl:grid-cols-12">
        <!-- Left Column: Structured Content & Live Model Hydration (5 cols) -->
        <div class="space-y-4 xl:col-span-5">
          <div class="rounded-xl border border-gray-200 bg-white p-4 space-y-3 dark:border-dark-700 dark:bg-dark-800">
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <div class="sm:col-span-1">
                <label class="input-label text-xs">{{ t('admin.announcements.modelLaunchStudio.draftName') }}</label>
                <input v-model="activeDraft.name" type="text" class="input text-xs" />
              </div>
              <div>
                <label class="input-label text-xs">{{ t('admin.announcements.modelLaunchStudio.brand') }}</label>
                <select v-model="activeDraft.brand" class="input text-xs">
                  <option value="auto">{{ t('admin.announcements.modelLaunchStudio.brandAuto') }}</option>
                  <option value="tokenkey">TokenKey</option>
                  <option value="callmodel">CallModel</option>
                </select>
              </div>
              <div>
                <label class="input-label text-xs">{{ t('admin.announcements.modelLaunchStudio.mailLocale') }}</label>
                <select v-model="activeDraft.locale" class="input text-xs">
                  <option value="zh">简体中文</option>
                  <option value="en">English</option>
                </select>
              </div>
            </div>

            <div>
              <label class="input-label text-xs">{{ t('admin.announcements.modelLaunchStudio.subject') }}</label>
              <input v-model="activeDraft.subject" type="text" class="input text-xs" />
            </div>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="input-label text-xs">{{ t('admin.announcements.modelLaunchStudio.eyebrow') }}</label>
                <input v-model="activeDraft.eyebrow" type="text" class="input text-xs" />
              </div>
              <div>
                <label class="input-label text-xs">{{ t('admin.announcements.modelLaunchStudio.headline') }}</label>
                <input v-model="activeDraft.headline" type="text" class="input text-xs" />
              </div>
            </div>

            <div>
              <label class="input-label text-xs">{{ t('admin.announcements.modelLaunchStudio.intro') }}</label>
              <textarea v-model="activeDraft.intro" rows="3" class="input text-xs" />
            </div>

            <!-- 1-Click Hydrate from Live Public Pricing Catalog -->
            <div class="rounded-lg border border-primary-200 bg-primary-50/50 p-3 dark:border-primary-800/50 dark:bg-primary-900/10">
              <div class="mb-1.5 flex items-center justify-between">
                <span class="text-xs font-semibold text-primary-800 dark:text-primary-300">
                  {{ t('admin.announcements.modelLaunchStudio.catalogPickerLabel') }}
                </span>
                <span class="text-[11px] text-gray-500">
                  {{ catalogModels.length }} {{ t('admin.announcements.modelLaunchStudio.modelsLoaded') }}
                </span>
              </div>
              <div class="flex gap-2">
                <select v-model="selectedCatalogModelId" class="input flex-1 text-xs">
                  <option value="">{{ t('admin.announcements.modelLaunchStudio.selectCatalogModel') }}</option>
                  <option v-for="cm in catalogModels" :key="cm.model_id" :value="cm.model_id">
                    {{ cm.model_id }} ({{ formatUsdPer1M(cm.pricing?.input_per_1k_tokens) }} / {{ formatUsdPer1M(cm.pricing?.output_per_1k_tokens) }} per 1M)
                  </option>
                </select>
                <button
                  type="button"
                  :disabled="!selectedCatalogModelId"
                  @click="replaceWithCatalogModel"
                  class="btn btn-secondary whitespace-nowrap text-xs"
                >
                  {{ t('admin.announcements.modelLaunchStudio.replaceCard') }}
                </button>
                <button
                  type="button"
                  :disabled="!selectedCatalogModelId || activeDraft.models.length >= 3"
                  @click="appendCatalogModel"
                  class="btn btn-primary whitespace-nowrap text-xs"
                >
                  + {{ t('admin.announcements.modelLaunchStudio.appendCard') }}
                </button>
              </div>
            </div>

            <!-- Featured Model Cards Editor -->
            <div class="space-y-3">
              <div
                v-for="(m, idx) in activeDraft.models"
                :key="idx"
                class="rounded-lg border border-gray-200 bg-gray-50/70 p-3 space-y-2 dark:border-dark-600 dark:bg-dark-900/40"
              >
                <div class="flex items-center justify-between">
                  <span class="text-xs font-bold text-gray-800 dark:text-gray-200">
                    #{{ idx + 1 }} · {{ m.display_name || m.model_id }}
                  </span>
                  <button
                    v-if="activeDraft.models.length > 1"
                    type="button"
                    @click="activeDraft.models.splice(idx, 1)"
                    class="text-xs text-red-500 hover:text-red-600"
                  >
                    {{ t('common.delete') }}
                  </button>
                </div>
                <div class="grid grid-cols-2 gap-2 sm:grid-cols-3">
                  <input v-model="m.model_id" placeholder="model_id" class="input text-xs" />
                  <input v-model="m.display_name" placeholder="Display Name" class="input text-xs" />
                  <input v-model="m.badge" placeholder="Badge" class="input text-xs col-span-2 sm:col-span-1" />
                </div>
                <div class="grid grid-cols-3 gap-2">
                  <input v-model="m.input_per_1m" placeholder="Input/1M ($0.80)" class="input text-xs" />
                  <input v-model="m.output_per_1m" placeholder="Output/1M ($3.10)" class="input text-xs" />
                  <input v-model="m.cache_read_per_1m" placeholder="Cache/1M ($0.05)" class="input text-xs" />
                </div>
                <textarea v-model="m.summary" rows="2" placeholder="Model highlight..." class="input text-xs" />
              </div>
            </div>

            <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <div>
                <label class="input-label text-xs">{{ t('admin.announcements.modelLaunchStudio.ctaLabel') }}</label>
                <input v-model="activeDraft.cta_label" type="text" class="input text-xs" />
              </div>
              <div>
                <label class="input-label text-xs">{{ t('admin.announcements.modelLaunchStudio.ctaUrl') }}</label>
                <input v-model="activeDraft.cta_url" type="url" placeholder="https://tokenkey.dev/models" class="input text-xs" />
              </div>
            </div>
          </div>
        </div>

        <!-- Right Column: Live Email Preview + Anti-Bounce Audit & Send Console (7 cols) -->
        <div class="space-y-4 xl:col-span-7">
          <!-- Live Rendered Email Preview -->
          <div class="rounded-xl border border-gray-200 bg-white overflow-hidden dark:border-dark-700 dark:bg-dark-800">
            <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-200 bg-gray-50 px-4 py-2.5 dark:border-dark-700 dark:bg-dark-900/50">
              <div class="min-w-0 flex-1">
                <div class="truncate text-xs font-semibold text-gray-800 dark:text-gray-100">
                  {{ renderedPreview.subject }}
                </div>
                <div class="text-[11px] text-gray-500">
                  {{ (renderedPreview.byteLength / 1024).toFixed(1) }} KB / 30.0 KB · Gmail / Apple Mail / QQ / 163 兼容表格排版
                </div>
              </div>
              <div class="flex items-center gap-1.5">
                <button
                  type="button"
                  @click="previewDevice = 'desktop'"
                  :class="[
                    'rounded-lg px-2.5 py-1 text-xs font-medium',
                    previewDevice === 'desktop'
                      ? 'bg-primary-600 text-white'
                      : 'bg-gray-200/70 text-gray-700 dark:bg-dark-700 dark:text-gray-300'
                  ]"
                >
                  Desktop (600px)
                </button>
                <button
                  type="button"
                  @click="previewDevice = 'mobile'"
                  :class="[
                    'rounded-lg px-2.5 py-1 text-xs font-medium',
                    previewDevice === 'mobile'
                      ? 'bg-primary-600 text-white'
                      : 'bg-gray-200/70 text-gray-700 dark:bg-dark-700 dark:text-gray-300'
                  ]"
                >
                  Mobile (375px)
                </button>
                <button type="button" @click="copyEmailHtml" class="btn btn-secondary text-xs">
                  {{ t('admin.announcements.modelLaunchStudio.copyHtml') }}
                </button>
              </div>
            </div>

            <div class="flex justify-center bg-gray-100/80 p-3 dark:bg-dark-900/70">
              <iframe
                :srcdoc="renderedPreview.html"
                title="Model Launch Email Preview"
                sandbox=""
                :style="{ width: previewDevice === 'mobile' ? '375px' : '100%' }"
                class="h-[500px] rounded-xl border border-gray-200 bg-white shadow-sm transition-all"
              />
            </div>
          </div>

          <!-- 4-Layer Anti-Bounce Recipient Audit & Delivery Controls -->
          <div class="rounded-xl border border-gray-200 bg-white p-4 space-y-3 dark:border-dark-700 dark:bg-dark-800">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h4 class="text-sm font-bold text-gray-900 dark:text-white">
                  {{ t('admin.announcements.modelLaunchStudio.recipientAuditTitle') }}
                </h4>
                <p class="text-xs text-gray-500 dark:text-gray-400">
                  {{ t('admin.announcements.modelLaunchStudio.recipientAuditSubtitle') }}
                </p>
              </div>
              <button
                type="button"
                @click="refreshRecipientAudit"
                :disabled="loadingAudit"
                class="btn btn-secondary text-xs"
              >
                {{ loadingAudit ? t('common.loading') : t('admin.announcements.modelLaunchStudio.refreshAudit') }}
              </button>
            </div>

            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label class="input-label text-xs">{{ t('admin.announcements.modelLaunchStudio.audienceLabel') }}</label>
                <select v-model="recipientFilter.audience" @change="refreshRecipientAudit" class="input text-xs">
                  <option value="all_customers">
                    {{ t('admin.announcements.modelLaunchStudio.audienceAll') }}
                  </option>
                  <option value="recharged_or_paid">
                    {{ t('admin.announcements.modelLaunchStudio.audienceRecharged') }}
                  </option>
                  <option value="trust_whitelisted_only">
                    {{ t('admin.announcements.modelLaunchStudio.audienceWhitelisted') }}
                  </option>
                </select>
              </div>
              <div class="flex flex-col justify-end gap-1.5">
                <label class="inline-flex items-center gap-2 text-xs text-gray-700 dark:text-gray-300">
                  <input
                    v-model="recipientFilter.check_mx"
                    type="checkbox"
                    @change="refreshRecipientAudit"
                    class="rounded border-gray-300"
                  />
                  <span>{{ t('admin.announcements.modelLaunchStudio.checkMx') }}</span>
                </label>
                <label class="inline-flex items-center gap-2 text-xs text-gray-700 dark:text-gray-300">
                  <input v-model="syncAnnouncement" type="checkbox" class="rounded border-gray-300" />
                  <span>{{ t('admin.announcements.modelLaunchStudio.syncBellAnnouncement') }}</span>
                </label>
              </div>
            </div>

            <!-- Audit Metrics Strip -->
            <div
              v-if="recipientAudit"
              class="grid grid-cols-2 gap-2 rounded-lg border border-gray-200 bg-gray-50 p-3 text-xs sm:grid-cols-4 dark:border-dark-600 dark:bg-dark-900/40"
            >
              <div>
                <div class="text-gray-500">{{ t('admin.announcements.modelLaunchStudio.statEligible') }}</div>
                <div class="mt-0.5 text-base font-extrabold text-emerald-600 dark:text-emerald-400">
                  {{ recipientAudit.eligible_count }}
                </div>
              </div>
              <div>
                <div class="text-gray-500">{{ t('admin.announcements.modelLaunchStudio.statFilteredPlaceholder') }}</div>
                <div class="mt-0.5 text-base font-bold text-amber-600 dark:text-amber-400">
                  {{ recipientAudit.filtered_placeholder_count }}
                </div>
              </div>
              <div>
                <div class="text-gray-500">{{ t('admin.announcements.modelLaunchStudio.statUnsubscribed') }}</div>
                <div class="mt-0.5 text-base font-bold text-gray-700 dark:text-gray-200">
                  {{ recipientAudit.filtered_unsubscribed_count }}
                </div>
              </div>
              <div>
                <div class="text-gray-500">{{ t('admin.announcements.modelLaunchStudio.statConsoleOnly') }}</div>
                <div class="mt-0.5 text-base font-bold text-blue-600 dark:text-blue-400">
                  {{ recipientAudit.console_only_users_count }}
                </div>
              </div>
              <div v-if="recipientAudit.masked_samples?.length" class="col-span-2 sm:col-span-4 mt-1 flex flex-wrap gap-1">
                <span
                  v-for="sample in recipientAudit.masked_samples"
                  :key="sample"
                  class="rounded bg-white px-2 py-0.5 font-mono text-[11px] text-gray-600 border border-gray-200 dark:bg-dark-800 dark:border-dark-600 dark:text-gray-300"
                >
                  {{ sample }}
                </span>
              </div>
            </div>

            <!-- Self-Test Send + Confirmed Broadcast Row -->
            <div class="flex flex-wrap items-center justify-between gap-2 pt-1">
              <div class="flex flex-1 items-center gap-2 min-w-[260px]">
                <input
                  v-model="testEmailInput"
                  type="email"
                  :placeholder="t('admin.announcements.modelLaunchStudio.testEmailPlaceholder')"
                  class="input flex-1 text-xs"
                />
                <button
                  type="button"
                  :disabled="sendingTest || !testEmailInput.trim()"
                  @click="handleSendTest"
                  class="btn btn-secondary whitespace-nowrap text-xs"
                >
                  {{ sendingTest ? t('common.sending') : t('admin.announcements.modelLaunchStudio.sendTestBtn') }}
                </button>
              </div>

              <button
                type="button"
                :disabled="sendingBroadcast || (!smtpConfigured && !syncAnnouncement)"
                @click="showBroadcastConfirm = true"
                class="btn btn-primary whitespace-nowrap text-xs"
              >
                {{
                  sendingBroadcast
                    ? t('common.sending')
                    : t('admin.announcements.modelLaunchStudio.broadcastBtn', {
                        count: recipientAudit?.eligible_count ?? 0
                      })
                }}
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <ConfirmDialog
      :show="showBroadcastConfirm"
      :title="t('admin.announcements.modelLaunchStudio.confirmTitle')"
      :message="
        t('admin.announcements.modelLaunchStudio.confirmMessage', {
          count: recipientAudit?.eligible_count ?? 0,
          subject: renderedPreview.subject
        })
      "
      :confirm-text="t('admin.announcements.modelLaunchStudio.confirmSend')"
      :cancel-text="t('common.cancel')"
      @confirm="handleConfirmBroadcast"
      @cancel="showBroadcastConfirm = false"
    />
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import { getPublicPricing, type PublicCatalogModel } from '@/api/pricing'
import modelLaunchEmailsAPI, {
  type ModelLaunchEmailDraft,
  type ModelLaunchEmailSkin,
  type ModelLaunchRecipientAuditResult,
  type ModelLaunchRecipientFilterInput
} from '@/api/admin/tk/modelLaunchEmails'
import {
  DEFAULT_MODEL_LAUNCH_SKINS,
  formatUsdPer1M,
  hydrateModelCardFromCatalog,
  renderModelLaunchEmailPreviewClient
} from '@/utils/modelLaunchEmailRenderer.tk'

const props = defineProps<{
  show: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'published'): void
}>()

const { t, locale } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()

const skins = ref<ModelLaunchEmailSkin[]>(DEFAULT_MODEL_LAUNCH_SKINS)
const drafts = ref<ModelLaunchEmailDraft[]>([])
const catalogModels = ref<PublicCatalogModel[]>([])
const selectedCatalogModelId = ref('')
const smtpConfigured = ref(false)
const siteName = ref('TokenKey')

const previewDevice = ref<'desktop' | 'mobile'>('desktop')
const savingDraft = ref(false)
const loadingAudit = ref(false)
const sendingTest = ref(false)
const sendingBroadcast = ref(false)
const showBroadcastConfirm = ref(false)
const syncAnnouncement = ref(true)
const testEmailInput = ref('')

const recipientFilter = reactive<ModelLaunchRecipientFilterInput>({
  audience: 'all_customers',
  exclude_admins: true,
  exclude_internal_domains: true,
  check_mx: false
})
const recipientAudit = ref<ModelLaunchRecipientAuditResult | null>(null)

function defaultBlankDraft(): ModelLaunchEmailDraft {
  return {
    id: '',
    name: '新旗舰模型上新草稿',
    skin_id: '02',
    brand: 'auto',
    locale: 'zh',
    eyebrow: 'NEW MODEL RELEASE · 新模型已上线',
    subject: '',
    preheader: '',
    headline: '',
    intro: '',
    metrics: [
      { value: '1M', label: '原生上下文', sub: '长程无压力' },
      { value: '1:1', label: '原厂满血直连', sub: '零量化零降智' },
      { value: '-90%', label: '缓存命中优惠', sub: '高频会话更省' }
    ],
    models: [
      {
        model_id: 'minimax-m4',
        display_name: 'MiniMax-M4',
        vendor: 'MiniMax',
        badge: 'NEW · 满血新上线',
        summary: '2.74T MoE（66B 激活）原生多模态与长程 Agent 旗舰，同一 API Key 零配置即刻调用。',
        input_per_1m: '$0.80',
        output_per_1m: '$3.10',
        cache_read_per_1m: '$0.05',
        cache_savings_label: '缓存省 94%',
        context_window_label: '1M Context',
        max_output_label: '131K Max Output',
        tags: ['1:1 原厂满血', '原生多模态']
      }
    ],
    quickstart_note: '保持现有 Base URL 与 API Key 不变，仅需替换请求中的 model 字段即可调用。',
    cta_label: '前往模型广场与工作台 →',
    cta_url: ''
  }
}

const activeDraft = ref<ModelLaunchEmailDraft>(defaultBlankDraft())

const currentSkin = computed(() =>
  skins.value.find((s) => s.id === activeDraft.value.skin_id) || skins.value[0]
)

function skinPrimaryColor(skinId: string): string {
  return skins.value.find((s) => s.id === skinId)?.primary || '#0D9488'
}

const currentOrigin = computed(() =>
  typeof window !== 'undefined' && window.location?.origin
    ? window.location.origin
    : 'https://tokenkey.dev'
)

const renderedPreview = computed(() =>
  renderModelLaunchEmailPreviewClient(
    activeDraft.value,
    skins.value,
    siteName.value,
    currentOrigin.value
  )
)

function cloneDraft(d: ModelLaunchEmailDraft): ModelLaunchEmailDraft {
  return JSON.parse(JSON.stringify(d))
}

function selectDraft(d: ModelLaunchEmailDraft) {
  activeDraft.value = cloneDraft(d)
}

function createBlankDraft() {
  activeDraft.value = defaultBlankDraft()
}

function findSelectedCatalogModel(): PublicCatalogModel | undefined {
  return catalogModels.value.find((m) => m.model_id === selectedCatalogModelId.value)
}

function replaceWithCatalogModel() {
  const found = findSelectedCatalogModel()
  if (!found) return
  const card = hydrateModelCardFromCatalog(found, activeDraft.value.locale)
  activeDraft.value.models = [card]
  activeDraft.value.name = `${card.display_name} 上新预备稿`
  activeDraft.value.headline =
    activeDraft.value.locale === 'en'
      ? `${card.display_name} is now live.`
      : `${card.display_name} 满血登陆工作台。`
  activeDraft.value.subject = ''
}

function appendCatalogModel() {
  const found = findSelectedCatalogModel()
  if (!found || activeDraft.value.models.length >= 3) return
  const card = hydrateModelCardFromCatalog(found, activeDraft.value.locale)
  activeDraft.value.models.push(card)
  activeDraft.value.subject = ''
}

async function loadStudioData() {
  try {
    const [stateRes, pricingRes] = await Promise.all([
      modelLaunchEmailsAPI.getState(),
      getPublicPricing().catch(() => ({ data: [] as PublicCatalogModel[] }))
    ])
    if (stateRes.skins?.length) {
      skins.value = stateRes.skins
    }
    drafts.value = stateRes.drafts || []
    smtpConfigured.value = Boolean(stateRes.smtp_configured)
    if (stateRes.site_name) {
      siteName.value = stateRes.site_name
    }
    if (drafts.value.length > 0) {
      selectDraft(drafts.value[0])
    }
    catalogModels.value = (pricingRes.data || []).slice().sort((a, b) =>
      a.model_id.localeCompare(b.model_id)
    )
  } catch (err: any) {
    appStore.showError(err?.message || t('admin.announcements.failedToLoad'))
  }
}

async function refreshRecipientAudit() {
  loadingAudit.value = true
  try {
    recipientAudit.value = await modelLaunchEmailsAPI.previewRecipients(recipientFilter)
  } catch (err: any) {
    appStore.showError(err?.message || 'Failed to preview recipients')
  } finally {
    loadingAudit.value = false
  }
}

async function handleSaveDraft() {
  savingDraft.value = true
  try {
    const res = await modelLaunchEmailsAPI.saveDraft(activeDraft.value)
    drafts.value = res.drafts
    activeDraft.value = cloneDraft(res.saved)
    appStore.showSuccess(t('admin.announcements.modelLaunchStudio.draftSaved'))
  } catch (err: any) {
    appStore.showError(err?.message || 'Failed to save draft')
  } finally {
    savingDraft.value = false
  }
}

async function handleDeleteDraft() {
  if (!activeDraft.value.id) return
  try {
    const res = await modelLaunchEmailsAPI.deleteDraft(activeDraft.value.id)
    drafts.value = res.drafts
    if (drafts.value.length > 0) {
      selectDraft(drafts.value[0])
    } else {
      createBlankDraft()
    }
    appStore.showSuccess(t('admin.announcements.modelLaunchStudio.draftDeleted'))
  } catch (err: any) {
    appStore.showError(err?.message || 'Failed to delete draft')
  }
}

async function handleSendTest() {
  const email = testEmailInput.value.trim()
  if (!email) return
  sendingTest.value = true
  try {
    const res = await modelLaunchEmailsAPI.sendTestEmail(email, activeDraft.value)
    appStore.showSuccess(
      t('admin.announcements.modelLaunchStudio.testSentSuccess', { email: res.sent_to })
    )
  } catch (err: any) {
    appStore.showError(err?.message || 'Failed to send test email')
  } finally {
    sendingTest.value = false
  }
}

async function handleConfirmBroadcast() {
  showBroadcastConfirm.value = false
  sendingBroadcast.value = true
  try {
    const res = await modelLaunchEmailsAPI.sendBroadcast({
      confirm: true,
      sync_announcement: syncAnnouncement.value,
      announcement_notify_mode: 'silent',
      filter: recipientFilter,
      draft: activeDraft.value
    })
    appStore.showSuccess(
      t('admin.announcements.modelLaunchStudio.broadcastStarted', {
        count: res.campaign.total_eligible
      })
    )
    if (syncAnnouncement.value) {
      emit('published')
    }
  } catch (err: any) {
    appStore.showError(err?.message || 'Failed to start broadcast')
  } finally {
    sendingBroadcast.value = false
  }
}

async function copyEmailHtml() {
  try {
    await navigator.clipboard.writeText(renderedPreview.value.html)
    appStore.showSuccess(t('admin.announcements.modelLaunchStudio.htmlCopied'))
  } catch {
    appStore.showError('Clipboard unavailable')
  }
}

watch(
  () => props.show,
  (visible) => {
    if (visible) {
      if (!testEmailInput.value && authStore.user?.email && !authStore.user.email.endsWith('@tk.com')) {
        testEmailInput.value = authStore.user.email
      }
      loadStudioData()
      refreshRecipientAudit()
    }
  },
  { immediate: true }
)
</script>
