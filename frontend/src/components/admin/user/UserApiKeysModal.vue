<template>
  <BaseDialog :show="show" :title="t('admin.users.userApiKeys')" width="wide" @close="handleClose">
    <div v-if="user" class="space-y-4">
      <div class="flex items-center gap-3 rounded-xl bg-gray-50 p-4 dark:bg-dark-700">
        <div class="flex h-10 w-10 items-center justify-center rounded-full bg-primary-100 dark:bg-primary-900/30">
          <span class="text-lg font-medium text-primary-700 dark:text-primary-300">{{ user.email.charAt(0).toUpperCase() }}</span>
        </div>
        <div><p class="font-medium text-gray-900 dark:text-white">{{ user.email }}</p><p class="text-sm text-gray-500 dark:text-dark-400">{{ user.username }}</p></div>
      </div>
      <div v-if="loading" class="flex justify-center py-8"><svg class="h-8 w-8 animate-spin text-primary-500" fill="none" viewBox="0 0 24 24"><circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle><path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path></svg></div>
      <div v-else-if="apiKeys.length === 0" class="py-8 text-center"><p class="text-sm text-gray-500">{{ t('admin.users.noApiKeys') }}</p></div>
      <div v-else ref="scrollContainerRef" class="max-h-96 space-y-3 overflow-y-auto" @scroll="closeGroupSelector">
        <div v-for="key in apiKeys" :key="key.id" class="rounded-xl border border-gray-200 bg-white p-4 dark:border-dark-600 dark:bg-dark-800">
          <div class="flex items-start justify-between">
            <div class="min-w-0 flex-1">
              <div class="mb-1 flex flex-wrap items-center gap-2">
                <span class="font-medium text-gray-900 dark:text-white">{{ key.name }}</span>
                <span :class="['badge text-xs', key.status === 'active' ? 'badge-success' : 'badge-danger']">{{ key.status }}</span>
                <span
                  v-if="key.model_allowlist?.enabled && key.model_allowlist.models?.length"
                  data-testid="admin-key-model-allowlist-badge"
                  class="inline-flex items-center rounded-md bg-amber-50 px-2 py-0.5 text-xs font-medium text-amber-700 ring-1 ring-inset ring-amber-200 dark:bg-amber-900/25 dark:text-amber-300 dark:ring-amber-800/60"
                  :title="key.model_allowlist.models.join(', ')"
                >
                  {{ t('keys.modelAllowlistBadge', { count: key.model_allowlist.models.length }) }}
                </span>
              </div>
              <p class="truncate font-mono text-sm text-gray-500">{{ key.key.substring(0, 20) }}...{{ key.key.substring(key.key.length - 8) }}</p>
            </div>
          </div>
          <div class="mt-3 flex flex-wrap gap-4 text-xs text-gray-500">
            <div class="flex items-center gap-1">
              <span>{{ t('admin.users.group') }}:</span>
              <UniversalKeyBadge v-if="key.routing_mode === 'universal'" />
              <button
                v-else
                :ref="(el) => setGroupButtonRef(key.id, el)"
                @click="openGroupSelector(key)"
                class="-mx-1 -my-0.5 flex cursor-pointer items-center gap-1 rounded-md px-1 py-0.5 transition-colors hover:bg-gray-100 dark:hover:bg-dark-700"
                :disabled="updatingKeyIds.has(key.id)"
              >
                <GroupBadge
                  v-if="key.group_id && key.group"
                  :name="key.group.name"
                  :platform="key.group.platform"
                  :subscription-type="key.group.subscription_type"
                  :rate-multiplier="key.group.rate_multiplier"
                  :peak-rate-enabled="key.group.peak_rate_enabled"
                  :peak-start="key.group.peak_start"
                  :peak-end="key.group.peak_end"
                  :peak-rate-multiplier="key.group.peak_rate_multiplier"
                />
                <span v-else class="text-gray-400 italic">{{ t('admin.users.none') }}</span>
                <svg v-if="updatingKeyIds.has(key.id)" class="h-3 w-3 animate-spin text-primary-500" fill="none" viewBox="0 0 24 24"><circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4"></circle><path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z"></path></svg>
                <svg v-else class="h-3 w-3 text-gray-400" fill="none" stroke="currentColor" viewBox="0 0 24 24" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M8.25 15L12 18.75 15.75 15m-7.5-6L12 5.25 15.75 9" /></svg>
              </button>
            </div>
            <div class="flex items-center gap-1"><span>{{ t('admin.users.columns.created') }}: {{ formatDateTime(key.created_at) }}</span></div>
            <div class="flex items-center gap-1">
              <span>{{ t('keys.autopilotBadge') }}:</span>
              <select
                :value="key.auto_route_mode || ''"
                :disabled="updatingKeyIds.has(key.id)"
                @change="changeAutoRouteMode(key, ($event.target as HTMLSelectElement).value)"
                class="rounded-md border border-gray-200 bg-white px-2 py-0.5 text-xs font-medium text-gray-700 focus:border-primary-500 focus:outline-none dark:border-dark-600 dark:bg-dark-700 dark:text-gray-200"
              >
                <option value="">{{ t('admin.users.none') }}</option>
                <option value="auto-code">auto-code</option>
                <option value="auto">auto</option>
                <option value="auto-quality">auto-quality</option>
                <option value="auto-eco">auto-eco</option>
              </select>
            </div>
            <div class="ml-auto flex items-center gap-3">
              <button
                type="button"
                data-testid="admin-toggle-model-allowlist-btn"
                @click="toggleModelAllowlistEditor(key)"
                class="text-xs font-medium text-primary-600 hover:text-primary-700 dark:text-primary-400"
              >
                {{ t('keys.modelAllowlistSection') }}: {{ key.model_allowlist?.enabled && key.model_allowlist.models?.length ? t('keys.modelAllowlistBadge', { count: key.model_allowlist.models.length }) : t('keys.modelAllowlistUnrestricted') }}
              </button>
              <button
                type="button"
                @click="toggleQuotaNotifyEditor(key)"
                class="text-xs font-medium text-primary-600 hover:text-primary-700 dark:text-primary-400"
              >
                {{ t('keys.quotaNotifySection') }}: {{ key.quota_notify_enabled ? `${key.quota_notify_threshold_pct || 80}%` : t('admin.users.none') }}
              </button>
            </div>
          </div>
          <div v-if="editingAllowlistKeyId === key.id" class="mt-3 space-y-2.5" data-testid="admin-model-allowlist-panel">
            <ApiKeyModelAllowlistEditor
              v-model="allowlistForm"
              :candidates="adminAllowlistCandidates(key)"
              compact
            />
            <div class="flex justify-end gap-2">
              <button type="button" @click="editingAllowlistKeyId = null" class="btn btn-secondary px-2.5 py-1 text-xs">{{ t('common.cancel') }}</button>
              <button type="button" data-testid="admin-save-model-allowlist-btn" @click="saveModelAllowlist(key)" :disabled="updatingKeyIds.has(key.id)" class="btn btn-primary px-2.5 py-1 text-xs">{{ t('common.save') }}</button>
            </div>
          </div>
          <div v-if="editingNotifyKeyId === key.id" class="mt-3 space-y-2.5 rounded-lg border border-gray-200 bg-gray-50 p-3 dark:border-dark-600 dark:bg-dark-700/60">
            <div class="flex items-center justify-between">
              <label class="text-xs font-medium text-gray-700 dark:text-gray-200">{{ t('keys.quotaNotifySection') }}</label>
              <button
                type="button"
                @click="notifyForm.enabled = !notifyForm.enabled"
                :class="[
                  'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
                  notifyForm.enabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
                ]"
              >
                <span
                  :class="[
                    'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                    notifyForm.enabled ? 'translate-x-4' : 'translate-x-0'
                  ]"
                />
              </button>
            </div>
            <div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
              <div>
                <label class="mb-1 block text-xs text-gray-500">{{ t('keys.quotaNotifyThreshold') }}</label>
                <input v-model.number="notifyForm.thresholdPct" type="number" min="1" max="99" step="1" class="input py-1.5 text-xs" placeholder="80" />
              </div>
              <div class="sm:col-span-2">
                <label class="mb-1 block text-xs text-gray-500">{{ t('keys.quotaNotifyEmail') }}</label>
                <input v-model.trim="notifyForm.email" type="email" maxlength="255" class="input py-1.5 text-xs" :placeholder="t('keys.quotaNotifyEmailPlaceholder')" />
              </div>
            </div>
            <div>
              <label class="mb-1 block text-xs text-gray-500">{{ t('keys.quotaNotifyWebhook') }}</label>
              <input v-model.trim="notifyForm.webhookUrl" type="url" maxlength="2048" class="input py-1.5 font-mono text-xs" :placeholder="t('keys.quotaNotifyWebhookPlaceholder')" />
            </div>
            <div class="flex justify-end gap-2 pt-1">
              <button type="button" @click="editingNotifyKeyId = null" class="btn btn-secondary px-2.5 py-1 text-xs">{{ t('common.cancel') }}</button>
              <button type="button" @click="saveQuotaNotify(key)" :disabled="updatingKeyIds.has(key.id)" class="btn btn-primary px-2.5 py-1 text-xs">{{ t('common.save') }}</button>
            </div>
          </div>
        </div>
      </div>
    </div>
  </BaseDialog>

  <!-- Group Selector Dropdown -->
  <Teleport to="body">
    <div
      v-if="groupSelectorKeyId !== null && dropdownPosition"
      ref="dropdownRef"
      class="animate-in fade-in slide-in-from-top-2 fixed z-[100000020] w-64 overflow-hidden rounded-xl bg-white shadow-lg ring-1 ring-black/5 duration-200 dark:bg-dark-800 dark:ring-white/10"
      :style="{ top: dropdownPosition.top + 'px', left: dropdownPosition.left + 'px' }"
    >
      <div class="max-h-64 overflow-y-auto p-1.5">
        <!-- Unbind option -->
        <button
          @click="changeGroup(selectedKeyForGroup!, null)"
          :class="[
            'flex w-full items-center rounded-lg px-3 py-2 text-sm transition-colors',
            !selectedKeyForGroup?.group_id
              ? 'bg-primary-50 dark:bg-primary-900/20'
              : 'hover:bg-gray-100 dark:hover:bg-dark-700'
          ]"
        >
          <span class="text-gray-500 italic">{{ t('admin.users.none') }}</span>
          <svg
            v-if="!selectedKeyForGroup?.group_id"
            class="ml-auto h-4 w-4 shrink-0 text-primary-600 dark:text-primary-400"
            fill="none" stroke="currentColor" viewBox="0 0 24 24" stroke-width="2"
          ><path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" /></svg>
        </button>
        <!-- Group options -->
        <button
          v-for="group in allGroups"
          :key="group.id"
          @click="changeGroup(selectedKeyForGroup!, group.id)"
          :class="[
            'flex w-full items-center justify-between rounded-lg px-3 py-2 text-sm transition-colors',
            selectedKeyForGroup?.group_id === group.id
              ? 'bg-primary-50 dark:bg-primary-900/20'
              : 'hover:bg-gray-100 dark:hover:bg-dark-700'
          ]"
        >
          <GroupOptionItem
            :name="group.name"
            :platform="group.platform"
            :subscription-type="group.subscription_type"
            :rate-multiplier="group.rate_multiplier"
            :peak-rate-enabled="group.peak_rate_enabled"
            :peak-start="group.peak_start"
            :peak-end="group.peak_end"
            :peak-rate-multiplier="group.peak_rate_multiplier"
            :description="group.description"
            :selected="selectedKeyForGroup?.group_id === group.id"
          />
        </button>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted, type ComponentPublicInstance } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import { formatDateTime } from '@/utils/format'
import type { AdminUser, AdminGroup, ApiKey, ApiKeyAutoRouteMode, ModelAllowlist } from '@/types'
import { normalizeAutopilotMode } from '@/constants/autopilot.tk'
import { allModels, getModelsByPlatform } from '@/composables/useModelWhitelist'
import BaseDialog from '@/components/common/BaseDialog.vue'
import GroupBadge from '@/components/common/GroupBadge.vue'
import UniversalKeyBadge from '@/components/keys/UniversalKeyBadge.vue'
import ApiKeyModelAllowlistEditor from '@/components/keys/ApiKeyModelAllowlistEditor.vue'
import GroupOptionItem from '@/components/common/GroupOptionItem.vue'
import { getFixedViewport, normalizeFixedRect } from '@/utils/floatingPanel'

const props = defineProps<{ show: boolean; user: AdminUser | null }>()
const emit = defineEmits(['close'])
const { t } = useI18n()
const appStore = useAppStore()

const apiKeys = ref<ApiKey[]>([])
const allGroups = ref<AdminGroup[]>([])
const loading = ref(false)
let requestVersion = 0
const updatingKeyIds = ref(new Set<number>())
const editingNotifyKeyId = ref<number | null>(null)
const editingAllowlistKeyId = ref<number | null>(null)
const allowlistForm = ref<ModelAllowlist>({
  enabled: false,
  models: []
})
const notifyForm = ref({
  enabled: false,
  email: '',
  webhookUrl: '',
  thresholdPct: 80
})
const groupSelectorKeyId = ref<number | null>(null)
const dropdownPosition = ref<{ top: number; left: number } | null>(null)
const dropdownRef = ref<HTMLElement | null>(null)
const scrollContainerRef = ref<HTMLElement | null>(null)
const groupButtonRefs = ref<Map<number, HTMLElement>>(new Map())

const selectedKeyForGroup = computed(() => {
  if (groupSelectorKeyId.value === null) return null
  return apiKeys.value.find((k) => k.id === groupSelectorKeyId.value) || null
})

const setGroupButtonRef = (keyId: number, el: Element | ComponentPublicInstance | null) => {
  if (el instanceof HTMLElement) {
    groupButtonRefs.value.set(keyId, el)
  } else {
    groupButtonRefs.value.delete(keyId)
  }
}

watch(() => [props.show, props.user?.id] as const, ([show], _, onCleanup) => {
  onCleanup(() => { requestVersion++ })
  closeGroupSelector()
  if (show && props.user) {
    onShown()
  }
})

const load = async () => {
  if (!props.user) return
  const version = ++requestVersion
  apiKeys.value = []
  loading.value = true
  groupButtonRefs.value.clear()
  try {
    const res = await adminAPI.users.getUserApiKeys(props.user.id)
    if (version === requestVersion) apiKeys.value = res.items || []
  } catch (error) {
    if (version !== requestVersion) return
    console.error('Failed to load API keys:', error)
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

const loadGroups = async () => {
  try {
    const groups = await adminAPI.groups.getAll()
    allGroups.value = groups
  } catch (error) {
    console.error('Failed to load groups:', error)
  }
}

const onShown = () => {
  load()
  loadGroups()
}

// PR #900 lazy-mount: the modal can be CREATED with show already true, so the
// show-watch (not { immediate: true } to avoid TDZ on the const loaders) never
// fires on first open. Mirror the watch's true-branch on mount so data loads.
onMounted(() => {
  if (props.show && props.user) {
    onShown()
  }
})

const DROPDOWN_HEIGHT = 272 // max-h-64 = 16rem = 256px + padding
const DROPDOWN_GAP = 4

const openGroupSelector = (key: ApiKey) => {
  if (groupSelectorKeyId.value === key.id) {
    closeGroupSelector()
  } else {
    const buttonEl = groupButtonRefs.value.get(key.id)
    if (buttonEl) {
      const rect = normalizeFixedRect(buttonEl.getBoundingClientRect())
      const { height: viewportHeight } = getFixedViewport()
      const spaceBelow = viewportHeight - rect.bottom
      const openUpward = spaceBelow < DROPDOWN_HEIGHT && rect.top > spaceBelow
      dropdownPosition.value = {
        top: openUpward ? rect.top - DROPDOWN_HEIGHT - DROPDOWN_GAP : rect.bottom + DROPDOWN_GAP,
        left: rect.left
      }
    }
    groupSelectorKeyId.value = key.id
  }
}

const closeGroupSelector = () => {
  groupSelectorKeyId.value = null
  dropdownPosition.value = null
}

const changeAutoRouteMode = async (key: ApiKey, rawMode: string) => {
  const mode: ApiKeyAutoRouteMode = normalizeAutopilotMode(rawMode)
  updatingKeyIds.value.add(key.id)
  try {
    const result = await adminAPI.apiKeys.updateApiKey(key.id, {
      auto_route_mode: mode
    })
    const idx = apiKeys.value.findIndex((k) => k.id === key.id)
    if (idx !== -1 && result.api_key) {
      apiKeys.value[idx] = result.api_key
    }
    appStore.showSuccess(t('keys.autopilotSaved'))
  } catch (error: any) {
    appStore.showError(error?.response?.data?.detail || t('keys.failedToSave'))
  } finally {
    updatingKeyIds.value.delete(key.id)
  }
}

const toggleQuotaNotifyEditor = (key: ApiKey) => {
  if (editingNotifyKeyId.value === key.id) {
    editingNotifyKeyId.value = null
    return
  }
  editingAllowlistKeyId.value = null
  editingNotifyKeyId.value = key.id
  notifyForm.value = {
    enabled: !!key.quota_notify_enabled,
    email: key.quota_notify_email || '',
    webhookUrl: key.quota_notify_webhook_url || '',
    thresholdPct: key.quota_notify_threshold_pct && key.quota_notify_threshold_pct >= 1 && key.quota_notify_threshold_pct <= 99 ? key.quota_notify_threshold_pct : 80
  }
}

const adminAllowlistCandidates = (key: ApiKey): string[] => {
  const out: string[] = []
  const group = key.group || allGroups.value.find((g) => g.id === key.group_id) || null
  if (group?.model_allowlist?.enabled && group.model_allowlist.models?.length) {
    out.push(...group.model_allowlist.models)
  }
  if (group?.platform) {
    out.push(...getModelsByPlatform(group.platform))
  } else {
    out.push(...allModels.map((m) => m.value))
  }
  return out
}

const toggleModelAllowlistEditor = (key: ApiKey) => {
  if (editingAllowlistKeyId.value === key.id) {
    editingAllowlistKeyId.value = null
    return
  }
  editingNotifyKeyId.value = null
  editingAllowlistKeyId.value = key.id
  allowlistForm.value = {
    enabled: !!key.model_allowlist?.enabled,
    models: [...(key.model_allowlist?.models || [])]
  }
}

const saveModelAllowlist = async (key: ApiKey) => {
  const models = (allowlistForm.value.models || []).map((m) => m.trim()).filter(Boolean)
  if (allowlistForm.value.enabled && models.length === 0) {
    appStore.showError(t('keys.modelAllowlistEmptyError'))
    return
  }
  updatingKeyIds.value.add(key.id)
  try {
    const result = await adminAPI.apiKeys.updateApiKey(key.id, {
      model_allowlist: {
        enabled: allowlistForm.value.enabled,
        models
      }
    })
    const idx = apiKeys.value.findIndex((k) => k.id === key.id)
    if (idx !== -1 && result.api_key) {
      apiKeys.value[idx] = result.api_key
    }
    editingAllowlistKeyId.value = null
    appStore.showSuccess(t('keys.modelAllowlistSaved'))
  } catch (error: any) {
    appStore.showError(error?.response?.data?.detail || error?.message || t('keys.failedToSave'))
  } finally {
    updatingKeyIds.value.delete(key.id)
  }
}

const saveQuotaNotify = async (key: ApiKey) => {
  const rawPct = Number(notifyForm.value.thresholdPct)
  const thresholdPct = Number.isFinite(rawPct) && rawPct >= 1 && rawPct <= 99 ? Math.round(rawPct) : 80
  updatingKeyIds.value.add(key.id)
  try {
    const result = await adminAPI.apiKeys.updateApiKey(key.id, {
      quota_notify_enabled: notifyForm.value.enabled,
      quota_notify_email: notifyForm.value.email.trim(),
      quota_notify_webhook_url: notifyForm.value.webhookUrl.trim(),
      quota_notify_threshold_pct: thresholdPct
    })
    const idx = apiKeys.value.findIndex((k) => k.id === key.id)
    if (idx !== -1 && result.api_key) {
      apiKeys.value[idx] = result.api_key
    }
    editingNotifyKeyId.value = null
    appStore.showSuccess(t('keys.quotaNotifySaved'))
  } catch (error: any) {
    appStore.showError(error?.message || t('keys.failedToSave'))
  } finally {
    updatingKeyIds.value.delete(key.id)
  }
}

const changeGroup = async (key: ApiKey, newGroupId: number | null) => {
  closeGroupSelector()
  if (key.group_id === newGroupId || (!key.group_id && newGroupId === null)) return

  updatingKeyIds.value.add(key.id)
  try {
    const result = await adminAPI.apiKeys.updateApiKeyGroup(key.id, newGroupId)
    // Update local data
    const idx = apiKeys.value.findIndex((k) => k.id === key.id)
    if (idx !== -1) {
      apiKeys.value[idx] = result.api_key
    }
    if (result.auto_granted_group_access && result.granted_group_name) {
      appStore.showSuccess(t('admin.users.groupChangedWithGrant', { group: result.granted_group_name }))
    } else {
      appStore.showSuccess(t('admin.users.groupChangedSuccess'))
    }
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.users.groupChangeFailed'))
  } finally {
    updatingKeyIds.value.delete(key.id)
  }
}

const handleKeyDown = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && groupSelectorKeyId.value !== null) {
    event.stopPropagation()
    closeGroupSelector()
  }
}

const handleClickOutside = (event: MouseEvent) => {
  const target = event.target as HTMLElement
  if (dropdownRef.value && !dropdownRef.value.contains(target)) {
    // Check if the click is on one of the group trigger buttons
    for (const el of groupButtonRefs.value.values()) {
      if (el.contains(target)) return
    }
    closeGroupSelector()
  }
}

const handleClose = () => {
  closeGroupSelector()
  emit('close')
}

onMounted(() => {
  document.addEventListener('click', handleClickOutside)
  document.addEventListener('keydown', handleKeyDown, true)
})

onUnmounted(() => {
  document.removeEventListener('click', handleClickOutside)
  document.removeEventListener('keydown', handleKeyDown, true)
})
</script>
