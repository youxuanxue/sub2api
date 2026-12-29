<template>
  <!-- 1C — TokenKey Daylight Bento: Soft Pastel Streaming Pill Banner -->
  <div
    v-if="skinId === '04'"
    data-testid="vc-module-banner-1c"
    class="tk-vc-module-banner relative mb-2.5 overflow-hidden rounded-2xl border px-3.5 py-2"
    style="border-color: #e6e0f3; background: linear-gradient(118deg, #f6f1ff 0%, #ffffff 56%, #fff5eb 100%); box-shadow: 0 4px 14px rgba(91,61,245,0.045);"
  >
    <svg viewBox="0 0 920 60" preserveAspectRatio="none" class="pointer-events-none absolute right-0 top-0 h-full w-[420px] opacity-55" aria-hidden="true">
      <path d="M40 52 C240 4, 480 60, 920 12" fill="none" stroke="rgba(167,139,250,0.28)" stroke-width="1.3" />
      <path d="M40 52 C240 4, 480 60, 920 12" fill="none" stroke="#5b3df5" stroke-width="2" stroke-linecap="round" class="tk-beam-glide" />
    </svg>
    <div class="relative z-10 flex flex-wrap items-center justify-between gap-2.5">
      <div class="flex min-w-0 flex-wrap items-baseline gap-2">
        <span class="shrink-0 rounded-full bg-[#efeafe] px-2 py-0.5 font-mono text-[11px] font-semibold uppercase tracking-[0.08em] text-[#5b3df5]">
          {{ groupLabel }}
        </span>
        <h1 class="text-sm font-bold tracking-tight" style="color: #18152e;">{{ title }}</h1>
        <p v-if="description" class="truncate text-[11.5px]" style="color: #5b5578;">{{ description }}</p>
      </div>
      <div v-if="siblings.length > 1" class="flex flex-wrap items-center gap-1 rounded-full border border-[#e5e0f2] bg-white/90 p-0.5 shadow-xs">
        <router-link
          v-for="sib in siblings"
          :key="sib.path"
          :to="sib.path"
          class="whitespace-nowrap rounded-full px-2.5 py-0.5 text-[11px] font-semibold transition-all"
          :style="isActivePath(sib.path)
            ? 'background-color: #5b3df5; color: #ffffff; box-shadow: 0 2px 8px rgba(91,61,245,0.22);'
            : 'color: #464062;'"
        >
          {{ sib.label }}
        </router-link>
      </div>
    </div>
  </div>

  <!-- 2C — CallModel Sky Robin: Dark Obsidian-Teal Developer Console Strip -->
  <div
    v-else-if="skinId === '02'"
    data-testid="vc-module-banner-2c"
    class="tk-vc-module-banner relative mb-2.5 overflow-hidden rounded-xl border border-[#16424f] px-3.5 py-2 text-white shadow-sm"
    style="background: linear-gradient(118deg, #06161d 0%, #0b2630 62%, #113a47 100%);"
  >
    <svg viewBox="0 0 920 56" preserveAspectRatio="none" class="pointer-events-none absolute inset-0 h-full w-full opacity-50" aria-hidden="true">
      <path d="M-20 48 C220 4, 520 52, 940 12" fill="none" stroke="rgba(94,240,246,0.22)" stroke-width="1.2" />
      <path d="M-20 48 C220 4, 520 52, 940 12" fill="none" stroke="#5ef0f6" stroke-width="2" stroke-linecap="round" class="tk-beam-glide" />
    </svg>
    <div class="relative z-10 flex flex-wrap items-center justify-between gap-2.5">
      <div class="flex min-w-0 flex-wrap items-baseline gap-2">
        <span class="inline-flex shrink-0 items-center gap-1 rounded border border-cyan-400/35 bg-cyan-500/15 px-2 py-0.5 font-mono text-[11px] font-semibold uppercase tracking-[0.08em] text-[#5ef0f6]">
          <span class="h-1.5 w-1.5 rounded-full bg-emerald-400"></span>
          {{ routeSlug }}
        </span>
        <h1 class="text-sm font-bold tracking-tight text-white" style="color: #ffffff;">{{ title }}</h1>
        <p v-if="description" class="truncate font-mono text-[11.5px] text-cyan-100/75">{{ description }}</p>
      </div>
      <div v-if="siblings.length > 1" class="flex flex-wrap items-center gap-1 rounded-lg border border-white/15 bg-[#051218]/80 p-0.5">
        <router-link
          v-for="sib in siblings"
          :key="sib.path"
          :to="sib.path"
          class="whitespace-nowrap rounded-md px-2 py-0.5 font-mono text-[11px] font-semibold transition-colors"
          :style="isActivePath(sib.path)
            ? 'background-color: #d94e14; color: #ffffff;'
            : 'color: #a5d8de;'"
        >
          {{ sib.label }}
        </router-link>
      </div>
    </div>
  </div>

  <!-- 3C — GalaxyWave Riviera Sapphire: Executive § Numbered Ledger Header -->
  <div
    v-else
    data-testid="vc-module-banner-3c"
    class="tk-vc-module-banner mb-2.5 overflow-hidden rounded-lg border border-[#c9d9f3] bg-white shadow-xs"
    style="border-top: 2.5px solid #f59e0b;"
  >
    <div class="flex flex-wrap items-center justify-between gap-2.5 px-3.5 py-2" style="background: linear-gradient(90deg, #eff5ff 0%, #ffffff 70%);">
      <div class="flex min-w-0 flex-wrap items-center gap-2">
        <span
          class="flex h-6 shrink-0 items-center justify-center rounded px-2 font-mono text-[11px] font-bold tracking-wider text-amber-300 shadow-xs"
          style="background: linear-gradient(135deg, #07193f 0%, #1d4ed8 100%);"
        >
          § {{ sectionIndex }}
        </span>
        <h1 class="truncate text-sm font-bold tracking-tight" style="color: #0c1b3a;">{{ title }}</h1>
        <span class="hidden shrink-0 rounded border border-[#bfd3f4] bg-[#e8f0fe] px-1.5 py-0.5 text-[11px] font-semibold text-[#1e3a8a] sm:inline">
          {{ groupLabel }}
        </span>
        <p v-if="description" class="truncate text-[11.5px]" style="color: #475b7c;">{{ description }}</p>
      </div>
      <div v-if="siblings.length > 1" class="flex flex-wrap items-center gap-0 overflow-hidden rounded-md border border-[#d7e3f6] bg-white">
        <router-link
          v-for="(sib, idx) in siblings"
          :key="sib.path"
          :to="sib.path"
          class="flex items-center gap-1 whitespace-nowrap border-r border-[#d7e3f6] px-2.5 py-1 text-[11px] font-semibold transition-colors last:border-r-0"
          :style="isActivePath(sib.path)
            ? 'background-color: #0b2254; color: #ffffff;'
            : 'color: #1e3a8a;'"
        >
          <span class="font-mono text-[11px] opacity-75">{{ String(idx + 1).padStart(2, '0') }}</span>
          <span>{{ sib.label }}</span>
        </router-link>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import type { ConsoleNavGroup, ConsoleNavLeaf } from '@/composables/useConsoleNavigation.tk'

const props = defineProps<{
  skinId: '02' | '03' | '04'
  title: string
  description: string
  groups: ConsoleNavGroup[]
  directPaths?: string[]
}>()

const route = useRoute()

function isActivePath(target: string): boolean {
  const cleanTarget = target.split('?')[0]
  if (route.path === cleanTarget) {
    if (target.includes('?')) {
      return route.fullPath === target || route.query.view === 'pricing'
    }
    return true
  }
  return false
}

const activeGroup = computed<ConsoleNavGroup | null>(() => {
  for (const grp of props.groups) {
    if (grp.items.some((it) => isActivePath(it.path))) return grp
  }
  return props.groups[0] || null
})

const groupLabel = computed(() => activeGroup.value?.label || (props.skinId === '02' ? 'WORKSPACE' : '业务模块'))

const sectionIndex = computed(() => {
  if (!activeGroup.value) return '01'
  const idx = props.groups.findIndex((g) => g.id === activeGroup.value?.id)
  return String(Math.max(1, idx + 1)).padStart(2, '0')
})

const NESTED_SUBDOMAIN_PREFIXES = [
  '/admin/orders',
  '/admin/risk-control',
  '/admin/prompt-audit',
  '/admin/affiliates',
]

const siblings = computed<ConsoleNavLeaf[]>(() => {
  const items = (activeGroup.value?.items || []).slice(0, 6)
  if (items.length <= 1) return []
  const isNestedDomain = NESTED_SUBDOMAIN_PREFIXES.some((prefix) => route.path.startsWith(prefix))
  if (isNestedDomain) return items
  // Never surface unrelated folded overflow pages (e.g. 订阅/公告/工单) as a fake
  // secondary tab strip on Level-1 direct pages like 用户管理.
  if (props.directPaths?.length && props.directPaths.includes(route.path)) {
    return []
  }
  return items
})

const routeSlug = computed(() => {
  if (route.query.view === 'pricing') return 'PRICING'
  const raw = route.path.replace(/^\/+/, '').replace(/^admin\//, '')
  return (raw || 'DASHBOARD').toUpperCase().replace(/[^A-Z0-9]+/g, ' / ')
})
</script>
