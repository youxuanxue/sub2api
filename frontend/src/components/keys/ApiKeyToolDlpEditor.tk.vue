<template>
  <div
    data-testid="api-key-tool-dlp-editor"
    class="rounded-xl border border-gray-200 bg-gray-50/70 p-4 dark:border-dark-600 dark:bg-dark-800/40"
  >
    <div class="flex items-start justify-between gap-3">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2">
          <span class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('keys.toolDlp.sectionTitle') }}
          </span>
          <span
            class="inline-flex items-center rounded-full bg-indigo-50 px-2 py-0.5 text-[11px] font-medium text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-300"
          >
            {{ t('keys.toolDlp.enterpriseBadge') }}
          </span>
        </div>
        <p class="mt-1 text-xs leading-5 text-gray-500 dark:text-gray-400">
          {{ t('keys.toolDlp.sectionHint') }}
        </p>
      </div>
      <button
        type="button"
        role="switch"
        data-testid="tool-dlp-enable-toggle"
        :aria-checked="policy.enabled"
        :class="[
          'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
          policy.enabled ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
        ]"
        @click="toggleEnabled"
      >
        <span
          :class="[
            'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
            policy.enabled ? 'translate-x-4' : 'translate-x-0'
          ]"
        />
      </button>
    </div>

    <div v-if="policy.enabled" class="mt-4 space-y-4 border-t border-gray-200 pt-4 dark:border-dark-600">
      <div>
        <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
          {{ t('keys.toolDlp.modeLabel') }}
        </label>
        <div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
          <button
            v-for="m in modeOptions"
            :key="m.value"
            type="button"
            :data-testid="`tool-dlp-mode-${m.value}`"
            :class="[
              'rounded-lg border px-3 py-2 text-left transition-colors',
              policy.mode === m.value
                ? 'border-primary-500 bg-primary-50/70 text-primary-900 dark:border-primary-400 dark:bg-primary-900/25 dark:text-primary-100'
                : 'border-gray-200 bg-white text-gray-700 hover:border-gray-300 dark:border-dark-600 dark:bg-dark-900 dark:text-gray-300'
            ]"
            @click="setMode(m.value)"
          >
            <div class="text-xs font-semibold">{{ t(m.labelKey) }}</div>
            <div class="mt-0.5 text-[11px] leading-4 opacity-80">{{ t(m.descKey) }}</div>
          </button>
        </div>
      </div>

      <div>
        <span class="mb-2 block text-xs font-medium text-gray-700 dark:text-gray-300">
          {{ t('keys.toolDlp.rulesLabel') }}
        </span>
        <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <label
            v-for="rule in ruleToggles"
            :key="rule.field"
            class="flex cursor-pointer items-start gap-2 rounded-lg border border-gray-200 bg-white px-3 py-2 text-xs dark:border-dark-600 dark:bg-dark-900"
          >
            <input
              type="checkbox"
              :data-testid="`tool-dlp-rule-${rule.field}`"
              :checked="Boolean(policy[rule.field])"
              class="mt-0.5 rounded border-gray-300 text-primary-600 focus:ring-primary-500"
              @change="toggleRule(rule.field)"
            />
            <span class="min-w-0">
              <span class="block font-medium text-gray-800 dark:text-gray-200">{{ t(rule.labelKey) }}</span>
              <span class="block text-[11px] text-gray-500 dark:text-gray-400">{{ t(rule.hintKey) }}</span>
            </span>
          </label>
        </div>
      </div>

      <div>
        <label class="mb-1.5 block text-xs font-medium text-gray-700 dark:text-gray-300">
          {{ t('keys.toolDlp.customPatternsLabel') }}
        </label>
        <div class="flex gap-2">
          <input
            v-model="patternInput"
            type="text"
            data-testid="tool-dlp-custom-pattern-input"
            :placeholder="t('keys.toolDlp.customPatternsPlaceholder')"
            class="input flex-1 text-xs"
            @keydown.enter.prevent="addPattern"
          />
          <button
            type="button"
            data-testid="tool-dlp-add-pattern"
            class="btn btn-secondary shrink-0 px-3 py-1.5 text-xs"
            @click="addPattern"
          >
            {{ t('keys.toolDlp.addPattern') }}
          </button>
        </div>
        <div v-if="(policy.custom_blocked_patterns || []).length > 0" class="mt-2 flex flex-wrap gap-1.5">
          <span
            v-for="pat in policy.custom_blocked_patterns"
            :key="pat"
            class="inline-flex items-center gap-1 rounded-md bg-white px-2 py-0.5 font-mono text-[11px] text-gray-700 ring-1 ring-gray-200 dark:bg-dark-900 dark:text-gray-200 dark:ring-dark-600"
          >
            <span>{{ pat }}</span>
            <button
              type="button"
              class="text-gray-400 hover:text-red-500"
              :aria-label="t('common.delete')"
              @click="removePattern(pat)"
            >
              ×
            </button>
          </span>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ApiKeyToolDLPPolicy, ToolDLPMode } from '@/types'

type BoolRuleField = 'redact_secrets' | 'redact_pii' | 'block_destructive_shell' | 'block_destructive_sql'

const props = defineProps<{
  modelValue: ApiKeyToolDLPPolicy
}>()

const emit = defineEmits<{
  'update:modelValue': [value: ApiKeyToolDLPPolicy]
}>()

const { t } = useI18n()
const patternInput = ref('')

const policy = computed<ApiKeyToolDLPPolicy>(() => ({
  enabled: Boolean(props.modelValue?.enabled),
  mode: props.modelValue?.mode || 'redact',
  redact_secrets: props.modelValue?.redact_secrets ?? true,
  redact_pii: props.modelValue?.redact_pii ?? true,
  block_destructive_shell: props.modelValue?.block_destructive_shell ?? true,
  block_destructive_sql: props.modelValue?.block_destructive_sql ?? true,
  custom_blocked_patterns: [...(props.modelValue?.custom_blocked_patterns || [])],
}))

const modeOptions: Array<{ value: ToolDLPMode; labelKey: string; descKey: string }> = [
  {
    value: 'redact',
    labelKey: 'keys.toolDlp.modes.redact',
    descKey: 'keys.toolDlp.modes.redactDesc',
  },
  {
    value: 'block',
    labelKey: 'keys.toolDlp.modes.block',
    descKey: 'keys.toolDlp.modes.blockDesc',
  },
  {
    value: 'audit',
    labelKey: 'keys.toolDlp.modes.audit',
    descKey: 'keys.toolDlp.modes.auditDesc',
  },
]

const ruleToggles: Array<{ field: BoolRuleField; labelKey: string; hintKey: string }> = [
  {
    field: 'redact_secrets',
    labelKey: 'keys.toolDlp.rules.secrets',
    hintKey: 'keys.toolDlp.rules.secretsHint',
  },
  {
    field: 'redact_pii',
    labelKey: 'keys.toolDlp.rules.pii',
    hintKey: 'keys.toolDlp.rules.piiHint',
  },
  {
    field: 'block_destructive_shell',
    labelKey: 'keys.toolDlp.rules.shell',
    hintKey: 'keys.toolDlp.rules.shellHint',
  },
  {
    field: 'block_destructive_sql',
    labelKey: 'keys.toolDlp.rules.sql',
    hintKey: 'keys.toolDlp.rules.sqlHint',
  },
]

function update(patch: Partial<ApiKeyToolDLPPolicy>) {
  emit('update:modelValue', {
    ...policy.value,
    ...patch,
  })
}

function toggleEnabled() {
  const nextEnabled = !policy.value.enabled
  if (nextEnabled) {
    update({
      enabled: true,
      mode: policy.value.mode || 'redact',
      redact_secrets: policy.value.redact_secrets ?? true,
      redact_pii: policy.value.redact_pii ?? true,
      block_destructive_shell: policy.value.block_destructive_shell ?? true,
      block_destructive_sql: policy.value.block_destructive_sql ?? true,
    })
  } else {
    update({ enabled: false })
  }
}

function setMode(mode: ToolDLPMode) {
  update({ mode })
}

function toggleRule(field: BoolRuleField) {
  update({ [field]: !policy.value[field] })
}

function addPattern() {
  const cleaned = patternInput.value.trim()
  if (!cleaned) return
  const existing = policy.value.custom_blocked_patterns || []
  if (existing.length >= 20) return
  if (existing.some((p) => p.toLowerCase() === cleaned.toLowerCase())) {
    patternInput.value = ''
    return
  }
  update({ custom_blocked_patterns: [...existing, cleaned] })
  patternInput.value = ''
}

function removePattern(target: string) {
  const existing = policy.value.custom_blocked_patterns || []
  update({ custom_blocked_patterns: existing.filter((p) => p !== target) })
}
</script>
