<template>
  <section class="card tk-quick-connect-card overflow-hidden p-4 sm:p-5" data-testid="user-quick-connect-card">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2">
          <span class="badge badge-primary text-xs">{{ isEn ? 'Quick Connect' : '快速接入' }}</span>
          <span class="text-xs text-gray-500 dark:text-dark-400">
            {{ isEn ? 'Signed-in endpoint & starter snippet' : '仅登录后可见 · 自动适配当前站点接入地址' }}
          </span>
        </div>
        <h2 class="mt-1.5 text-base font-semibold text-gray-900 dark:text-white">
          {{ isEn ? 'Route your first request in 10 seconds' : '10 秒完成首个模型调用接入' }}
        </h2>
      </div>
      <div class="flex shrink-0 flex-wrap items-center gap-2">
        <router-link to="/keys" class="btn btn-secondary btn-sm">
          <Icon name="key" size="sm" class="mr-1.5" />
          {{ isEn ? 'API Keys' : '管理密钥' }}
        </router-link>
        <router-link to="/quickstart" class="btn btn-primary btn-sm">
          <Icon name="terminal" size="sm" class="mr-1.5" />
          {{ isEn ? 'Full Guide' : '完整接入指南' }}
        </router-link>
      </div>
    </div>

    <div class="mt-4 flex flex-col gap-3 lg:flex-row lg:items-stretch">
      <div class="flex min-w-0 flex-col gap-2.5 lg:w-72 lg:shrink-0">
        <div class="rounded-lg border border-gray-200/80 bg-gray-50/70 p-3 dark:border-dark-700 dark:bg-dark-800/60">
          <div class="flex items-center justify-between gap-2">
            <span class="text-xs font-medium text-gray-500 dark:text-dark-400">Base URL</span>
            <button
              type="button"
              class="text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
              @click="copyValue(apiBaseV1, 'url')"
            >
              {{ copiedTarget === 'url' ? (isEn ? 'Copied' : '已复制') : (isEn ? 'Copy' : '复制') }}
            </button>
          </div>
          <p class="mt-1 break-all font-mono text-xs font-medium text-gray-900 dark:text-white">
            {{ apiBaseV1 }}
          </p>
        </div>

        <div class="flex flex-wrap gap-1.5">
          <button
            v-for="tab in tabs"
            :key="tab.id"
            type="button"
            class="rounded-md px-2.5 py-1.5 text-xs font-medium transition-colors"
            :class="
              activeTab === tab.id
                ? 'bg-gray-900 text-white dark:bg-white dark:text-gray-900'
                : 'border border-gray-200 bg-white text-gray-600 hover:bg-gray-50 dark:border-dark-700 dark:bg-dark-800 dark:text-dark-300'
            "
            @click="activeTab = tab.id"
          >
            {{ tab.label }}
          </button>
        </div>
      </div>

      <div class="code-block relative min-w-0 flex-1 overflow-x-auto rounded-lg p-3.5 font-mono text-xs leading-6">
        <button
          type="button"
          class="absolute right-2.5 top-2.5 rounded border border-gray-300/70 bg-white/90 px-2 py-1 text-xs font-medium text-gray-700 transition-colors hover:bg-white dark:border-dark-600 dark:bg-dark-800/90 dark:text-gray-200"
          @click="copyValue(activeSnippet, 'code')"
        >
          {{ copiedTarget === 'code' ? (isEn ? 'Copied' : '已复制') : (isEn ? 'Copy' : '复制代码') }}
        </button>
        <pre class="m-0 pr-16"><code>{{ activeSnippet }}</code></pre>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import {
  resolveFacadeApiBaseUrl,
  resolveFacadeThemeMeta,
} from '@/features/home/marketProfile.tk'

type TabId = 'claude' | 'openai' | 'curl'

const { locale } = useI18n()
const appStore = useAppStore()
const isEn = computed(() => locale.value !== 'zh')

const hostname = typeof window !== 'undefined' ? window.location.hostname : ''
const origin = typeof window !== 'undefined' ? window.location.origin : ''

const apiOrigin = computed(() =>
  resolveFacadeApiBaseUrl(hostname, appStore.cachedPublicSettings?.api_base_url, origin),
)
const apiBaseV1 = computed(() => `${apiOrigin.value}/v1`)
const keyPlaceholder = computed(() => {
  const prefix = resolveFacadeThemeMeta(hostname).keyPrefix
  return `${prefix}YOUR_API_KEY`
})

const activeTab = ref<TabId>('claude')
const copiedTarget = ref<'url' | 'code' | null>(null)

const tabs: { id: TabId; label: string }[] = [
  { id: 'claude', label: 'Claude Code' },
  { id: 'openai', label: 'Python SDK' },
  { id: 'curl', label: 'cURL' },
]

const activeSnippet = computed(() => {
  if (activeTab.value === 'claude') {
    return `export ANTHROPIC_BASE_URL="${apiOrigin.value}"\nexport ANTHROPIC_AUTH_TOKEN="${keyPlaceholder.value}"\nclaude`
  }
  if (activeTab.value === 'openai') {
    return `from openai import OpenAI\n\nclient = OpenAI(\n    base_url="${apiBaseV1.value}",\n    api_key="${keyPlaceholder.value}",\n)`
  }
  return `curl ${apiBaseV1.value}/models \\\n  -H "Authorization: Bearer ${keyPlaceholder.value}"`
})

async function copyValue(value: string, target: 'url' | 'code') {
  try {
    await navigator.clipboard.writeText(value)
    copiedTarget.value = target
    window.setTimeout(() => {
      if (copiedTarget.value === target) copiedTarget.value = null
    }, 1500)
  } catch {
    // Ignore clipboard rejection in restricted contexts.
  }
}
</script>
