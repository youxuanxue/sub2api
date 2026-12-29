<template>
  <!-- 1C — TokenKey Daylight Bento: Soft Pastel Streaming Pill Banner -->
  <div
    v-if="skinId === '04'"
    data-testid="vc-module-banner-1c"
    class="tk-vc-module-banner relative mb-3 overflow-hidden rounded-[22px] border px-5 py-3.5"
    style="border-color: #e6e0f3; background: linear-gradient(118deg, #f6f1ff 0%, #ffffff 56%, #fff5eb 100%); box-shadow: 0 10px 26px rgba(91,61,245,0.06);"
  >
    <svg viewBox="0 0 920 96" preserveAspectRatio="none" class="pointer-events-none absolute right-0 top-0 h-full w-[520px] opacity-65" aria-hidden="true">
      <path d="M40 82 C240 6, 480 96, 920 18" fill="none" stroke="rgba(167,139,250,0.28)" stroke-width="1.4" />
      <path d="M40 82 C240 6, 480 96, 920 18" fill="none" stroke="#5b3df5" stroke-width="2.2" stroke-linecap="round" class="tk-beam-glide" />
      <path d="M120 20 C360 88, 620 8, 920 64" fill="none" stroke="#fb923c" stroke-width="1.5" stroke-linecap="round" opacity="0.65" class="tk-beam-glide-slow" />
    </svg>
    <div class="relative z-10 flex flex-wrap items-center justify-between gap-3">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2">
          <span class="rounded-full bg-[#efeafe] px-2.5 py-0.5 font-mono text-[11px] font-bold uppercase tracking-[0.12em] text-[#5b3df5]">
            {{ groupLabel }}
          </span>
          <h1 class="text-base font-bold tracking-tight sm:text-[17px]" style="color: #18152e;">{{ title }}</h1>
        </div>
        <p v-if="description" class="mt-0.5 text-xs" style="color: #5b5578;">{{ description }}</p>
      </div>
      <div v-if="siblings.length > 1" class="flex flex-wrap items-center gap-1 rounded-full border border-[#e5e0f2] bg-white/90 p-1 shadow-xs">
        <router-link
          v-for="sib in siblings"
          :key="sib.path"
          :to="sib.path"
          class="whitespace-nowrap rounded-full px-2.5 py-1 text-[11px] font-semibold transition-all"
          :style="isActivePath(sib.path)
            ? 'background-color: #5b3df5; color: #ffffff; box-shadow: 0 3px 10px rgba(91,61,245,0.24);'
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
    class="tk-vc-module-banner relative mb-3.5 overflow-hidden rounded-xl border border-[#16424f] px-5 py-3 text-white shadow-md"
    style="background: linear-gradient(118deg, #06161d 0%, #0b2630 62%, #113a47 100%);"
  >
    <svg viewBox="0 0 920 80" preserveAspectRatio="none" class="pointer-events-none absolute inset-0 h-full w-full opacity-55" aria-hidden="true">
      <path d="M-20 68 C220 4, 520 76, 940 16" fill="none" stroke="rgba(94,240,246,0.22)" stroke-width="1.2" />
      <path d="M-20 68 C220 4, 520 76, 940 16" fill="none" stroke="#5ef0f6" stroke-width="2" stroke-linecap="round" class="tk-beam-glide" />
      <path d="M-20 22 C280 74, 620 8, 940 52" fill="none" stroke="#fb923c" stroke-width="1.6" stroke-linecap="round" opacity="0.78" class="tk-beam-glide-slow" />
    </svg>
    <div class="relative z-10 flex flex-wrap items-center justify-between gap-3">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2">
          <span class="inline-flex items-center gap-1 rounded border border-cyan-400/35 bg-cyan-500/15 px-2 py-0.5 font-mono text-[11px] font-bold uppercase tracking-[0.12em] text-[#5ef0f6]">
            <span class="h-1.5 w-1.5 rounded-full bg-emerald-400"></span>
            CONSOLE // {{ routeSlug }}
          </span>
          <h1 class="text-base font-bold tracking-tight text-white sm:text-[17px]" style="color: #ffffff;">{{ title }}</h1>
        </div>
        <p v-if="description" class="mt-0.5 font-mono text-[11px] text-cyan-100/75">{{ description }}</p>
      </div>
      <div v-if="siblings.length > 1" class="flex flex-wrap items-center gap-1 rounded-lg border border-white/15 bg-[#051218]/80 p-1">
        <router-link
          v-for="sib in siblings"
          :key="sib.path"
          :to="sib.path"
          class="whitespace-nowrap rounded-md px-2.5 py-1 font-mono text-[11px] font-semibold transition-colors"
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
    class="tk-vc-module-banner mb-3 overflow-hidden rounded-lg border border-[#c9d9f3] bg-white shadow-xs"
    style="border-top: 3px solid #f59e0b;"
  >
    <div class="flex flex-wrap items-center justify-between gap-3 px-4 py-2.5" style="background: linear-gradient(90deg, #eff5ff 0%, #ffffff 70%);">
      <div class="flex min-w-0 items-center gap-3">
        <span
          class="flex h-9 shrink-0 items-center justify-center rounded-md px-2.5 font-mono text-xs font-bold tracking-wider text-amber-300 shadow-xs"
          style="background: linear-gradient(135deg, #07193f 0%, #1d4ed8 100%);"
        >
          § {{ sectionIndex }}
        </span>
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-2">
            <h1 class="truncate text-base font-bold tracking-tight sm:text-[17px]" style="color: #0c1b3a;">{{ title }}</h1>
            <span class="hidden rounded border border-[#bfd3f4] bg-[#e8f0fe] px-2 py-0.5 text-[11px] font-bold text-[#1e3a8a] sm:inline">
              {{ groupLabel }}
            </span>
          </div>
          <p v-if="description" class="truncate text-[11px]" style="color: #475b7c;">{{ description }}</p>
        </div>
      </div>
      <div v-if="siblings.length > 1" class="flex flex-wrap items-center gap-0 overflow-hidden rounded-md border border-[#d7e3f6] bg-white">
        <router-link
          v-for="(sib, idx) in siblings"
          :key="sib.path"
          :to="sib.path"
          class="flex items-center gap-1 whitespace-nowrap border-r border-[#d7e3f6] px-2.5 py-1.5 text-[11px] font-semibold transition-colors last:border-r-0"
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

const siblings = computed<ConsoleNavLeaf[]>(() => {
  const items = (activeGroup.value?.items || []).slice(0, 6)
  if (!props.directPaths?.length || items.length <= 1) return items
  const directSet = new Set(props.directPaths)
  const hasNonDirectSibling = items.some((it) => !directSet.has(it.path))
  return hasNonDirectSibling ? items : []
})

const routeSlug = computed(() => {
  if (route.query.view === 'pricing') return 'PRICING'
  const raw = route.path.replace(/^\/+/, '').replace(/^admin\//, '')
  return (raw || 'DASHBOARD').toUpperCase().replace(/[^A-Z0-9]+/g, ' / ')
})
</script>
