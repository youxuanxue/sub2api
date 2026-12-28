<template>
  <!-- Compact single-band Quick Connect Bar tailored per Variant C brand -->
  <section
    class="tk-vc-qc flex flex-col gap-2.5 p-3 lg:flex-row lg:items-center lg:justify-between"
    :class="skinId === '03'
      ? 'rounded-lg border border-[#d7e3f6] bg-white shadow-[0_6px_18px_rgba(13,38,92,0.04)]'
      : skinId === '02'
        ? 'rounded-2xl border border-[#c7e3e8] bg-white'
        : 'rounded-2xl border border-[#e6e0f3] bg-white/95 shadow-sm'"
  >
    <div class="flex min-w-0 flex-wrap items-center gap-2">
      <span
        class="shrink-0 rounded-full px-2 py-0.5 font-mono text-[10px] font-bold uppercase tracking-wider"
        :style="skinId === '03' ? 'background:#e8f0fe;color:#1d4ed8;' : skinId === '04' ? 'background:#efeafe;color:#4a2cd9;' : 'background:#e6f6f7;color:#007076;'"
      >
        {{ skinId === '02' ? 'Quick Connect' : '快速接入' }}
      </span>
      <div
        class="flex min-w-0 items-center gap-2 rounded-full border px-2.5 py-1 text-xs"
        :class="skinId === '03' ? 'border-[#d7e3f6] bg-[#f4f7fd]' : 'border-[#e2e8f0] bg-[#fafbff]'"
      >
        <span class="truncate font-mono font-semibold" style="color: var(--tk-ink);">{{ baseUrl }}/v1</span>
        <button
          type="button"
          class="shrink-0 text-[11px] font-bold hover:underline"
          :style="`color: ${accentColor};`"
          @click="copyText(`${baseUrl}/v1`, 'url')"
        >
          {{ copied === 'url' ? (isEn ? 'Copied' : '已复制') : (isEn ? 'Copy' : '复制') }}
        </button>
      </div>
      <div class="flex shrink-0 items-center gap-1">
        <button
          v-for="tab in tabs"
          :key="tab.id"
          type="button"
          class="rounded-full border px-2 py-1 text-[11px] font-semibold transition-colors"
          :style="activeTab === tab.id
            ? `background-color:${accentColor};color:#fff;border-color:${accentColor};`
            : 'color:var(--tk-sub-ink);border-color:var(--tk-border);background:transparent;'"
          @click="activeTab = tab.id"
        >
          {{ tab.label }}
        </button>
      </div>
    </div>

    <div class="flex min-w-0 flex-1 items-center gap-2 lg:max-w-[520px]">
      <code
        class="min-w-0 flex-1 truncate rounded-xl border px-2.5 py-1.5 font-mono text-[11px]"
        :class="skinId === '03' ? 'border-[#d7e3f6] bg-[#f2f6ff] text-[#0c1b3a]' : 'border-[#e8e3f4] bg-[#f7f5fc] text-[#1f1b3a]'"
        :title="activeOneLiner"
      >{{ activeOneLiner }}</code>
      <button
        type="button"
        class="shrink-0 rounded-full px-2.5 py-1.5 text-[11px] font-semibold text-white"
        :style="skinId === '03' ? 'background:#0b2254;' : skinId === '02' ? 'background:#d94e14;' : 'background:#18152e;'"
        @click="copyText(activeOneLiner, 'cmd')"
      >
        {{ copied === 'cmd' ? (isEn ? 'Copied' : '已复制') : (isEn ? 'Copy Cmd' : '复制命令') }}
      </button>
      <router-link
        to="/keys"
        class="hidden shrink-0 text-xs font-semibold hover:underline xl:inline"
        :style="`color: ${accentColor};`"
      >
        {{ isEn ? 'Keys →' : '密钥 →' }}
      </router-link>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { UserDashboardStats } from '@/api/usage'
import { useAppStore } from '@/stores'
import { resolveFacadeApiBaseUrl, resolveFacadeSkinId } from '@/features/home/marketProfile.tk'

defineProps<{
  stats: UserDashboardStats | null
  balance: number
}>()

const { locale } = useI18n()
const appStore = useAppStore()
const isEn = computed(() => locale.value.toLowerCase().startsWith('en'))
const hostname = typeof window !== 'undefined' ? window.location.hostname : ''
const skinId = computed(() => resolveFacadeSkinId(hostname))
const accentColor = computed(() =>
  skinId.value === '03' ? '#1e40ff' : skinId.value === '02' ? '#00848b' : '#5b3df5',
)
const baseUrl = computed(() =>
  resolveFacadeApiBaseUrl(hostname, appStore.cachedPublicSettings?.api_base_url || appStore.apiBaseUrl).replace(/\/+$/, ''),
)

const tabs = [
  { id: 'claude', label: 'Claude Code' },
  { id: 'python', label: 'Python' },
  { id: 'curl', label: 'cURL' },
] as const
const activeTab = ref<'claude' | 'python' | 'curl'>('claude')
const copied = ref('')

const activeOneLiner = computed(() => {
  if (activeTab.value === 'python') {
    return `OpenAI(base_url="${baseUrl.value}/v1", api_key="YOUR_API_KEY")`
  }
  if (activeTab.value === 'curl') {
    return `curl ${baseUrl.value}/v1/chat/completions -H "Authorization: Bearer YOUR_API_KEY"`
  }
  return `ANTHROPIC_BASE_URL="${baseUrl.value}" ANTHROPIC_AUTH_TOKEN="YOUR_API_KEY" claude`
})

async function copyText(text: string, tag: string) {
  try {
    await navigator.clipboard.writeText(text)
    copied.value = tag
    setTimeout(() => { if (copied.value === tag) copied.value = '' }, 1600)
  } catch {
    // ignore headless clipboard errors
  }
}
</script>
