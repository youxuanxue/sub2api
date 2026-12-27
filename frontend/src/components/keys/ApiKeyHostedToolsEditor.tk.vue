<template>
  <div
    class="space-y-3 rounded-xl border border-teal-200/70 bg-teal-50/35 p-3.5 dark:border-teal-800/40 dark:bg-teal-950/20"
    data-testid="api-key-hosted-tools-editor"
  >
    <div class="flex items-center justify-between gap-2">
      <div class="flex items-center gap-1.5">
        <span class="text-sm">🧰</span>
        <span class="input-label mb-0">{{ t('keys.hostedToolsSection') }}</span>
        <span class="rounded-full bg-teal-100 px-2 py-0.5 text-[10px] font-semibold text-teal-700 dark:bg-teal-500/20 dark:text-teal-300">
          Beta
        </span>
      </div>
      <button
        type="button"
        data-testid="hosted-tools-toggle"
        :aria-pressed="modelValue.enabled"
        :class="[
          'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
          modelValue.enabled ? 'bg-teal-600' : 'bg-gray-200 dark:bg-dark-600'
        ]"
        @click="toggleEnabled"
      >
        <span
          :class="[
            'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
            modelValue.enabled ? 'translate-x-4' : 'translate-x-0'
          ]"
        />
      </button>
    </div>

    <p class="text-xs leading-5 text-gray-600 dark:text-gray-400">
      {{ t('keys.hostedToolsHint') }}
    </p>

    <div v-if="modelValue.enabled" class="space-y-3 pt-1">
      <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
        <label
          v-for="item in toolOptions"
          :key="item.name"
          class="flex cursor-pointer items-start gap-2.5 rounded-lg border px-3 py-2 text-xs transition-colors"
          :class="isSelected(item.name)
            ? 'border-teal-400 bg-white dark:border-teal-500/60 dark:bg-dark-800'
            : 'border-gray-200/80 bg-white/60 hover:border-teal-300 dark:border-dark-700 dark:bg-dark-800/50'"
        >
          <input
            type="checkbox"
            class="mt-0.5 rounded border-gray-300 text-teal-600 focus:ring-teal-500"
            :checked="isSelected(item.name)"
            @change="toggleTool(item.name)"
          />
          <div class="min-w-0 flex-1">
            <div class="flex items-center justify-between gap-1.5">
              <span class="font-medium text-gray-900 dark:text-white">{{ t(item.labelKey) }}</span>
              <span class="shrink-0 font-mono text-[11px] text-teal-700 dark:text-teal-300">{{ item.price }}</span>
            </div>
            <p class="mt-0.5 font-mono text-[11px] text-gray-400">{{ item.name }}</p>
          </div>
        </label>
      </div>

      <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
        <div>
          <label class="mb-1 block text-[11px] font-medium text-gray-600 dark:text-gray-400">
            {{ t('keys.hostedToolsMaxSteps') }}
          </label>
          <input
            type="number"
            min="1"
            max="6"
            class="input py-1.5 text-xs"
            :value="modelValue.max_steps ?? 4"
            @input="updateNumberField('max_steps', ($event.target as HTMLInputElement).value, 1, 6, 4)"
          />
        </div>
        <div>
          <label class="mb-1 block text-[11px] font-medium text-gray-600 dark:text-gray-400">
            {{ t('keys.hostedToolsMaxCost') }}
          </label>
          <input
            type="number"
            min="0"
            max="5"
            step="0.05"
            class="input py-1.5 text-xs"
            :value="modelValue.max_tool_cost_per_req ?? 0.25"
            @input="updateFloatField('max_tool_cost_per_req', ($event.target as HTMLInputElement).value, 0, 5, 0.25)"
          />
        </div>
        <div class="flex items-end pb-1">
          <label class="flex cursor-pointer items-center gap-2 text-xs text-gray-700 dark:text-gray-300">
            <input
              type="checkbox"
              class="rounded border-gray-300 text-teal-600 focus:ring-teal-500"
              :checked="!!modelValue.include_trace"
              @change="updateTrace(($event.target as HTMLInputElement).checked)"
            />
            <span>{{ t('keys.hostedToolsIncludeTrace') }}</span>
          </label>
        </div>
      </div>

      <p class="text-[11px] leading-4 text-gray-500 dark:text-gray-400">
        {{ t('keys.hostedToolsCanaryNote') }}
      </p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import type { HostedToolName, HostedToolsConfig } from '@/types'

const props = defineProps<{
  modelValue: HostedToolsConfig
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: HostedToolsConfig): void
}>()

const { t } = useI18n()

const toolOptions: Array<{ name: HostedToolName; labelKey: string; price: string }> = [
  { name: 'tk_web_search', labelKey: 'keys.hostedToolsCatalog.webSearch', price: '$0.003' },
  { name: 'tk_url_reader', labelKey: 'keys.hostedToolsCatalog.urlReader', price: '$0.004' },
  { name: 'tk_safe_calc', labelKey: 'keys.hostedToolsCatalog.safeCalc', price: '$0.005' },
  { name: 'tk_regulation_lookup', labelKey: 'keys.hostedToolsCatalog.regulationLookup', price: '$0.020' }
]

const defaultTools: HostedToolName[] = ['tk_web_search', 'tk_url_reader', 'tk_safe_calc']

function isSelected(name: HostedToolName): boolean {
  return (props.modelValue.tools || []).includes(name)
}

function toggleEnabled(): void {
  const nextEnabled = !props.modelValue.enabled
  const existing = props.modelValue.tools || []
  emit('update:modelValue', {
    ...props.modelValue,
    enabled: nextEnabled,
    tools: nextEnabled && existing.length === 0 ? [...defaultTools] : [...existing],
    max_steps: props.modelValue.max_steps || 4,
    billing_mode: props.modelValue.billing_mode || 'per_call',
    max_tool_cost_per_req: props.modelValue.max_tool_cost_per_req ?? 0.25
  })
}

function toggleTool(name: HostedToolName): void {
  const current = new Set<HostedToolName>(props.modelValue.tools || [])
  if (current.has(name)) {
    current.delete(name)
  } else {
    current.add(name)
  }
  emit('update:modelValue', {
    ...props.modelValue,
    tools: Array.from(current)
  })
}

function updateNumberField(key: 'max_steps', raw: string, min: number, max: number, fallback: number): void {
  const parsed = Number.parseInt(raw, 10)
  const clamped = Number.isFinite(parsed) ? Math.min(max, Math.max(min, parsed)) : fallback
  emit('update:modelValue', { ...props.modelValue, [key]: clamped })
}

function updateFloatField(key: 'max_tool_cost_per_req', raw: string, min: number, max: number, fallback: number): void {
  const parsed = Number.parseFloat(raw)
  const clamped = Number.isFinite(parsed) ? Math.min(max, Math.max(min, parsed)) : fallback
  emit('update:modelValue', { ...props.modelValue, [key]: clamped })
}

function updateTrace(checked: boolean): void {
  emit('update:modelValue', { ...props.modelValue, include_trace: checked })
}
</script>
