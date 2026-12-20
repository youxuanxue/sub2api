<template>
  <div
    :class="[
      'rounded-xl border transition-colors',
      compact
        ? 'border-gray-200 bg-gray-50 p-3 dark:border-dark-600 dark:bg-dark-700/60'
        : 'border-gray-200 bg-gray-50/50 p-3.5 dark:border-dark-600 dark:bg-dark-800/40'
    ]"
    data-testid="api-key-model-allowlist-editor"
  >
    <!-- Header & Toggle (collapsed by default when disabled) -->
    <div class="flex items-center justify-between gap-2">
      <div class="flex items-center gap-2 min-w-0">
        <label class="input-label mb-0 truncate" :class="compact ? 'text-xs font-medium text-gray-700 dark:text-gray-200' : ''">
          {{ t('keys.modelAllowlistSection') }}
        </label>
        <span
          v-if="modelValue.enabled && normalizedSelected.length > 0"
          data-testid="allowlist-count-badge"
          class="inline-flex items-center rounded-full bg-amber-100 px-2 py-0.5 text-[11px] font-semibold text-amber-800 dark:bg-amber-900/40 dark:text-amber-300"
        >
          {{ t('keys.modelAllowlistBadge', { count: normalizedSelected.length }) }}
        </span>
      </div>
      <button
        type="button"
        role="switch"
        :aria-checked="modelValue.enabled"
        data-testid="model-allowlist-toggle"
        @click="toggleEnabled"
        :class="[
          'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
          modelValue.enabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
        ]"
      >
        <span
          :class="[
            'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
            modelValue.enabled ? 'translate-x-4' : 'translate-x-0'
          ]"
        />
      </button>
    </div>

    <!-- Expanded Body -->
    <div v-if="modelValue.enabled" class="mt-3 space-y-3" data-testid="model-allowlist-body">
      <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">
        {{ t('keys.modelAllowlistHint') }}
      </p>

      <!-- Manual / Wildcard Entry Input -->
      <div>
        <div class="flex gap-2">
          <input
            v-model="customInput"
            type="text"
            data-testid="model-allowlist-custom-input"
            :placeholder="t('keys.modelAllowlistInputPlaceholder')"
            class="input flex-1 font-mono text-xs"
            :class="compact ? 'py-1.5' : 'py-2'"
            @keydown.enter.prevent="handleAddCustom"
          />
          <button
            type="button"
            data-testid="model-allowlist-add-btn"
            @click="handleAddCustom"
            class="btn btn-secondary shrink-0 px-3 text-xs"
            :class="compact ? 'py-1.5' : 'py-2'"
          >
            {{ t('keys.modelAllowlistAdd') }}
          </button>
        </div>
        <p v-if="addErrorMsg" data-testid="model-allowlist-add-error" class="mt-1 text-xs text-red-500">
          {{ addErrorMsg }}
        </p>
      </div>

      <!-- Selected Models Tags -->
      <div>
        <div class="mb-1.5 flex items-center justify-between">
          <span class="text-xs font-medium text-gray-600 dark:text-gray-300">
            {{ t('keys.modelAllowlistSelectedLabel', { count: normalizedSelected.length }) }}
          </span>
          <button
            v-if="normalizedSelected.length > 0"
            type="button"
            data-testid="model-allowlist-clear-btn"
            @click="clearAll"
            class="text-xs text-gray-400 hover:text-red-500 dark:text-gray-500 dark:hover:text-red-400"
          >
            {{ t('keys.modelAllowlistClearAll') }}
          </button>
        </div>

        <div
          v-if="normalizedSelected.length > 0"
          class="flex flex-wrap gap-1.5 rounded-lg border border-gray-200 bg-white p-2 dark:border-dark-600 dark:bg-dark-900/60"
          data-testid="model-allowlist-selected-tags"
        >
          <span
            v-for="model in normalizedSelected"
            :key="model"
            data-testid="model-allowlist-tag"
            :class="[
              'inline-flex items-center gap-1 rounded-md px-2 py-0.5 font-mono text-xs ring-1 ring-inset',
              model.includes('*')
                ? 'bg-indigo-50 text-indigo-700 ring-indigo-200 dark:bg-indigo-900/30 dark:text-indigo-300 dark:ring-indigo-800'
                : 'bg-primary-50 text-primary-700 ring-primary-200 dark:bg-primary-900/30 dark:text-primary-300 dark:ring-primary-800'
            ]"
          >
            <span>{{ model }}</span>
            <button
              type="button"
              :aria-label="`Remove ${model}`"
              @click="removeModel(model)"
              class="ml-0.5 rounded hover:bg-black/10 dark:hover:bg-white/10"
            >
              ×
            </button>
          </span>
        </div>

        <p
          v-else
          data-testid="model-allowlist-empty-warning"
          class="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-700 dark:border-amber-800/50 dark:bg-amber-900/20 dark:text-amber-300"
        >
          {{ t('keys.modelAllowlistEmptyError') }}
        </p>
      </div>

      <!-- Candidate Quick-Select Pills -->
      <div v-if="loadingCandidates || uniqueCandidates.length > 0" class="space-y-1.5">
        <div class="flex items-center justify-between gap-2">
          <span class="text-xs font-medium text-gray-600 dark:text-gray-300">
            {{ t('keys.modelAllowlistCandidatesLabel') }}
          </span>
          <input
            v-if="uniqueCandidates.length > 8"
            v-model.trim="candidateQuery"
            type="text"
            data-testid="model-allowlist-candidate-search"
            :placeholder="t('keys.modelAllowlistSearchPlaceholder')"
            class="w-44 rounded-md border border-gray-200 bg-white px-2 py-0.5 text-xs text-gray-700 focus:border-primary-500 focus:outline-none dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200"
          />
        </div>

        <div v-if="loadingCandidates" class="py-2 text-xs text-gray-400">
          {{ t('common.loading') }}...
        </div>

        <div
          v-else
          class="flex max-h-36 flex-wrap gap-1.5 overflow-y-auto rounded-lg border border-gray-200/80 bg-white/70 p-2 dark:border-dark-600/80 dark:bg-dark-900/40"
          data-testid="model-allowlist-candidates"
        >
          <button
            v-for="candidate in filteredCandidates"
            :key="candidate"
            type="button"
            data-testid="model-allowlist-candidate-pill"
            @click="toggleCandidate(candidate)"
            :class="[
              'inline-flex items-center gap-1 rounded-md px-2 py-0.5 font-mono text-[11px] transition-colors',
              isSelected(candidate)
                ? 'bg-primary-600 text-white shadow-sm'
                : 'bg-gray-100 text-gray-700 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-300 dark:hover:bg-dark-600'
            ]"
          >
            <span v-if="isSelected(candidate)">✓</span>
            <span>{{ candidate }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ModelAllowlist } from '@/types'
import {
  addCustomModelAllowlistItem,
  buildModelAllowlistConfig,
  createModelAllowlistState
} from '@/views/admin/groupModelAllowlist'

const props = withDefaults(
  defineProps<{
    modelValue: ModelAllowlist
    candidates?: string[]
    loadingCandidates?: boolean
    compact?: boolean
  }>(),
  {
    candidates: () => [],
    loadingCandidates: false,
    compact: false
  }
)

const emit = defineEmits<{
  (e: 'update:modelValue', value: ModelAllowlist): void
}>()

const { t } = useI18n()

const customInput = ref('')
const addErrorMsg = ref('')
const candidateQuery = ref('')

const normalizedSelected = computed(() => {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of props.modelValue.models || []) {
    const trimmed = raw.trim()
    const key = trimmed.toLowerCase()
    if (!trimmed || seen.has(key)) continue
    seen.add(key)
    out.push(trimmed)
  }
  return out
})

const selectedLowerSet = computed(() => new Set(normalizedSelected.value.map((m) => m.toLowerCase())))

const uniqueCandidates = computed(() => {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of props.candidates || []) {
    const trimmed = raw.trim()
    const key = trimmed.toLowerCase()
    if (!trimmed || seen.has(key)) continue
    seen.add(key)
    out.push(trimmed)
  }
  return out
})

const filteredCandidates = computed(() => {
  const q = candidateQuery.value.trim().toLowerCase()
  if (!q) return uniqueCandidates.value
  return uniqueCandidates.value.filter((c) => c.toLowerCase().includes(q))
})

const isSelected = (model: string): boolean => selectedLowerSet.value.has(model.trim().toLowerCase())

const emitChange = (enabled: boolean, models: string[]) => {
  emit('update:modelValue', { enabled, models })
}

const toggleEnabled = () => {
  addErrorMsg.value = ''
  emitChange(!props.modelValue.enabled, [...normalizedSelected.value])
}

const handleAddCustom = () => {
  addErrorMsg.value = ''
  const parts = customInput.value
    .split(/[\n,]+/)
    .map((s) => s.trim())
    .filter(Boolean)

  if (parts.length === 0) {
    return
  }

  const state = createModelAllowlistState({
    enabled: props.modelValue.enabled,
    models: normalizedSelected.value
  })
  state.items = normalizedSelected.value.map((id) => ({ id, selected: true }))

  let addedAny = false
  let lastError: 'empty' | 'duplicate' | null = null
  for (const part of parts) {
    const err = addCustomModelAllowlistItem(state, part)
    if (err === null) {
      addedAny = true
    } else {
      lastError = err
    }
  }

  if (addedAny) {
    const next = buildModelAllowlistConfig(state)
    emitChange(props.modelValue.enabled, next.models)
    customInput.value = ''
  }
  if (!addedAny && lastError === 'duplicate') {
    addErrorMsg.value = t('keys.modelAllowlistDuplicateError')
  }
}

const toggleCandidate = (candidate: string) => {
  addErrorMsg.value = ''
  const key = candidate.trim().toLowerCase()
  if (selectedLowerSet.value.has(key)) {
    emitChange(
      props.modelValue.enabled,
      normalizedSelected.value.filter((m) => m.toLowerCase() !== key)
    )
  } else {
    emitChange(props.modelValue.enabled, [...normalizedSelected.value, candidate.trim()])
  }
}

const removeModel = (model: string) => {
  const key = model.trim().toLowerCase()
  emitChange(
    props.modelValue.enabled,
    normalizedSelected.value.filter((m) => m.toLowerCase() !== key)
  )
}

const clearAll = () => {
  addErrorMsg.value = ''
  emitChange(props.modelValue.enabled, [])
}
</script>
