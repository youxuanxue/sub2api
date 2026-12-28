<template>
  <!-- ===================================================================== -->
  <!-- 1C — ToAPIs-Inspired Luminous Pastel Crystal & Wave Showcase Banner   -->
  <!-- ===================================================================== -->
  <section
    v-if="skinId === '04'"
    data-testid="catalog-banner-1c"
    class="relative overflow-hidden rounded-[24px] border p-5 sm:p-6"
    style="border-color: #e4ddf6; background: linear-gradient(122deg, #f5f0ff 0%, #fff7f0 50%, #ecfcf5 100%); box-shadow: 0 14px 36px rgba(91, 61, 245, 0.06);"
  >
    <!-- Animated Orbital Light-Beam Waves -->
    <svg
      viewBox="0 0 920 200"
      preserveAspectRatio="xMidYMid slice"
      class="pointer-events-none absolute inset-0 h-full w-full"
      aria-hidden="true"
    >
      <defs>
        <filter id="b1cGlow" x="-30%" y="-30%" width="160%" height="160%">
          <feGaussianBlur stdDeviation="2.8" result="b" />
          <feMerge><feMergeNode in="b" /><feMergeNode in="SourceGraphic" /></feMerge>
        </filter>
        <linearGradient id="crystalGradA" x1="0%" y1="0%" x2="100%" y2="100%">
          <stop offset="0%" stop-color="#8b5cf6" stop-opacity="0.72" />
          <stop offset="55%" stop-color="#ec4899" stop-opacity="0.48" />
          <stop offset="100%" stop-color="#38bdf8" stop-opacity="0.62" />
        </linearGradient>
        <linearGradient id="crystalGradB" x1="0%" y1="100%" x2="100%" y2="0%">
          <stop offset="0%" stop-color="#10b981" stop-opacity="0.58" />
          <stop offset="100%" stop-color="#5b3df5" stop-opacity="0.42" />
        </linearGradient>
      </defs>
      <path d="M 300 175 C 460 15, 670 190, 920 35" fill="none" stroke="rgba(91,61,245,0.16)" stroke-width="1.6" />
      <path d="M 300 175 C 460 15, 670 190, 920 35" fill="none" stroke="#7c3aed" stroke-width="3" stroke-linecap="round" filter="url(#b1cGlow)" class="tk-fiber-beam" style="animation-delay:-1.2s;" />
      <path d="M 340 40 C 520 185, 720 5, 920 148" fill="none" stroke="rgba(16,185,129,0.16)" stroke-width="1.6" />
      <path d="M 340 40 C 520 185, 720 5, 920 148" fill="none" stroke="#10b981" stroke-width="2.6" stroke-linecap="round" filter="url(#b1cGlow)" class="tk-fiber-beam-slow" style="animation-delay:-2.9s;" />
      <!-- Faceted Floating Crystal Artwork -->
      <g transform="translate(745, 98)">
        <polygon points="0,-68 58,-28 46,42 -42,50 -62,-18" fill="url(#crystalGradA)" />
        <polygon points="0,-68 58,-28 6,6" fill="rgba(255,255,255,0.52)" />
        <polygon points="0,-68 -62,-18 6,6" fill="rgba(255,255,255,0.28)" />
        <polygon points="46,42 -42,50 6,6" fill="url(#crystalGradB)" />
        <ellipse cx="-10" cy="4" rx="88" ry="26" fill="none" stroke="#5b3df5" stroke-width="1.4" opacity="0.45" transform="rotate(-18)" />
        <circle cx="-86" cy="24" r="5" fill="#f43f5e" filter="url(#b1cGlow)" />
        <circle cx="72" cy="-36" r="4.5" fill="#10b981" filter="url(#b1cGlow)" />
      </g>
    </svg>

    <div class="relative z-10 flex flex-col gap-4 lg:flex-row lg:items-end lg:justify-between">
      <div class="max-w-xl">
        <span class="inline-flex items-center gap-1.5 rounded-full border border-[#d9cef8] bg-white/85 px-2.5 py-0.5 font-mono text-[10px] font-bold uppercase tracking-[0.14em] text-[#5b3df5]">
          <span class="h-1.5 w-1.5 rounded-full bg-[#10b981]"></span>
          CURATED MODEL ATELIER · {{ models.length }} MODELS
        </span>
        <h2 class="mt-2.5 text-xl font-bold tracking-tight text-[#18152e] sm:text-2xl">
          精选旗舰模型画廊，一键对齐原厂能力与透明价目
        </h2>
        <p class="mt-1 text-xs leading-relaxed text-[#524d70]">
          涵盖文本推理、代码生成、多模态视觉、向量检索与音视频生成，支持上下文缓存直省高达 90%。
        </p>
      </div>

      <!-- ToAPIs-style bottom modality pills -->
      <div class="flex flex-wrap items-center gap-1.5 rounded-full border border-[#e2dbf2] bg-white/92 p-1 shadow-sm backdrop-blur-sm">
        <button
          v-for="pill in atelierPills"
          :key="pill.id"
          type="button"
          class="rounded-full px-3 py-1.5 text-xs font-semibold transition-all"
          :class="activeAtelierPill === pill.id
            ? 'bg-[#18152e] text-white shadow-sm'
            : 'text-[#4a4566] hover:bg-violet-50'"
          @click="selectAtelierPill(pill)"
        >
          {{ pill.label }}
        </button>
      </div>
    </div>
  </section>

  <!-- ===================================================================== -->
  <!-- 2C — SandBase Flagship Carousel + Api·Go Animated Light-Beam Fibers   -->
  <!-- Direct homage to user's red-boxed Image 9 + Images 10–11              -->
  <!-- ===================================================================== -->
  <section
    v-else-if="skinId === '02'"
    data-testid="catalog-banner-2c"
    class="relative overflow-hidden rounded-2xl border border-[#173f4d] text-white shadow-[0_18px_46px_rgba(6,19,26,0.24)]"
    style="background: linear-gradient(115deg, #06131a 0%, #0a222d 54%, #103242 100%);"
  >
    <!-- Full-Span Api·Go Sweeping S-Curve Fiber-Optic Wave Bundle with Glowing Light Streaks -->
    <svg
      viewBox="0 0 1160 250"
      preserveAspectRatio="xMidYMid slice"
      class="pointer-events-none absolute inset-0 h-full w-full"
      aria-hidden="true"
    >
      <defs>
        <filter id="fiberGlow" x="-40%" y="-40%" width="180%" height="180%">
          <feGaussianBlur stdDeviation="3.4" result="blur" />
          <feMerge><feMergeNode in="blur" /><feMergeNode in="SourceGraphic" /></feMerge>
        </filter>
        <linearGradient id="prismFaceA" x1="0%" y1="0%" x2="100%" y2="100%">
          <stop offset="0%" stop-color="#1e293b" />
          <stop offset="55%" stop-color="#0f2f3f" />
          <stop offset="100%" stop-color="#041016" />
        </linearGradient>
        <linearGradient id="prismCore" x1="0%" y1="100%" x2="100%" y2="0%">
          <stop offset="0%" stop-color="#f96322" />
          <stop offset="52%" stop-color="#fbbf24" />
          <stop offset="100%" stop-color="#67e8f9" />
        </linearGradient>
      </defs>

      <!-- Subtle Dark Mesh Grid -->
      <g stroke="rgba(103,232,249,0.06)" stroke-width="1">
        <line x1="0" y1="50" x2="1160" y2="50" />
        <line x1="0" y1="100" x2="1160" y2="100" />
        <line x1="0" y1="150" x2="1160" y2="150" />
        <line x1="0" y1="200" x2="1160" y2="200" />
      </g>

      <!-- 7 Parallel S-Wave Fiber Lines -->
      <g fill="none" stroke="rgba(103,232,249,0.16)" stroke-width="1.2">
        <path d="M -20 198 C 240 20, 480 235, 760 72 C 940 -22, 1060 95, 1180 42" />
        <path d="M -20 182 C 250 38, 495 220, 770 86 C 945 0, 1065 112, 1180 60" />
        <path d="M -20 166 C 260 56, 510 205, 780 100 C 950 22, 1070 128, 1180 78" />
        <path d="M -20 150 C 270 74, 525 190, 790 114 C 955 44, 1075 144, 1180 96" />
        <path d="M -20 134 C 280 92, 540 175, 800 128 C 960 66, 1080 160, 1180 114" />
        <path d="M -20 118 C 290 110, 555 160, 810 142 C 965 88, 1085 176, 1180 132" />
        <path d="M -20 102 C 300 128, 570 145, 820 156 C 970 110, 1090 192, 1180 150" />
      </g>

      <!-- Glowing Animated Light-Pulse Comets (visible mid-glide in static PNGs!) -->
      <path d="M -20 198 C 240 20, 480 235, 760 72 C 940 -22, 1060 95, 1180 42" fill="none" stroke="#ffffff" stroke-width="2.6" stroke-linecap="round" filter="url(#fiberGlow)" class="tk-fiber-beam" style="animation-delay:-0.6s;" />
      <path d="M -20 166 C 260 56, 510 205, 780 100 C 950 22, 1070 128, 1180 78" fill="none" stroke="#67e8f9" stroke-width="3" stroke-linecap="round" filter="url(#fiberGlow)" class="tk-fiber-beam-slow" style="animation-delay:-1.9s;" />
      <path d="M -20 134 C 280 92, 540 175, 800 128 C 960 66, 1080 160, 1180 114" fill="none" stroke="#fb923c" stroke-width="2.8" stroke-linecap="round" filter="url(#fiberGlow)" class="tk-fiber-beam" style="animation-delay:-3.2s;" />
      <path d="M -20 102 C 300 128, 570 145, 820 156 C 970 110, 1090 192, 1180 150" fill="none" stroke="#5ef0f6" stroke-width="2.2" stroke-linecap="round" filter="url(#fiberGlow)" class="tk-fiber-beam-slow" style="animation-delay:-4.4s;" />

      <!-- SandBase-Inspired 3D Obsidian Glass Cube Artwork on Layered Plinth -->
      <g transform="translate(880, 14)">
        <!-- Layered Architectural Plinth -->
        <rect x="18" y="138" width="210" height="8" rx="2" fill="rgba(226,232,240,0.88)" />
        <rect x="24" y="147" width="198" height="7" rx="2" fill="rgba(203,213,225,0.72)" />
        <rect x="30" y="155" width="186" height="7" rx="2" fill="rgba(148,163,184,0.52)" />
        <!-- Ambient Radial Bloom -->
        <circle cx="122" cy="86" r="68" fill="#0ea5b7" opacity="0.24" filter="url(#fiberGlow)" />
        <!-- Glass Cube Body -->
        <rect x="64" y="28" width="118" height="112" rx="14" fill="url(#prismFaceA)" stroke="rgba(103,232,249,0.55)" stroke-width="1.5" />
        <!-- Internal Glowing Neural Starburst -->
        <path d="M123 118 L123 50 M123 84 L92 64 M123 84 L154 62 M123 92 L88 94 M123 92 L158 92 M123 76 L104 48 M123 76 L142 48" stroke="url(#prismCore)" stroke-width="5" stroke-linecap="round" filter="url(#fiberGlow)" />
        <circle cx="123" cy="84" r="10" fill="#ffffff" filter="url(#fiberGlow)" />
        <!-- Specular Reflection Edge -->
        <path d="M74 40 L170 40" stroke="rgba(255,255,255,0.55)" stroke-width="1.5" stroke-linecap="round" />
      </g>
    </svg>

    <div class="relative z-10 px-6 pb-4 pt-5 sm:px-7">
      <div class="max-w-xl space-y-2.5">
        <div class="flex flex-wrap items-center gap-1.5">
          <span class="rounded bg-[#bef264] px-2 py-0.5 font-mono text-[10px] font-extrabold uppercase tracking-wider text-[#06131a]">NEW</span>
          <span class="rounded bg-[#00848b]/70 px-2 py-0.5 font-mono text-[10px] font-semibold uppercase tracking-wider text-[#d7f9fc]">{{ activeSlide.family }}</span>
          <span
            v-for="tag in activeSlide.tags"
            :key="tag"
            class="rounded border border-white/15 bg-white/8 px-2 py-0.5 font-mono text-[10px] text-cyan-100/90"
          >
            {{ tag }}
          </span>
        </div>

        <h2 class="text-2xl font-extrabold tracking-tight text-white sm:text-3xl">
          {{ activeSlide.name }}
        </h2>
        <p class="max-w-lg text-xs leading-relaxed text-[#b9d6de]">
          {{ activeSlide.desc }}
        </p>

        <div class="flex flex-wrap items-center gap-3 pt-1">
          <div class="font-mono text-xs tabular-nums text-[#e6f7f8]">
            <span class="text-[#8cb6c2]">In</span> <strong class="text-white">{{ activeSlide.input }}</strong>
            <span class="mx-2 text-[#477280]">·</span>
            <span class="text-[#8cb6c2]">Out</span> <strong class="text-white">{{ activeSlide.output }}</strong>
            <span class="ml-1 text-[#8cb6c2]">/ 1M tokens</span>
          </div>
          <span class="rounded bg-[#bef264] px-1.5 py-0.5 font-mono text-[10px] font-extrabold text-[#06131a]">
            {{ activeSlide.discount }}
          </span>
        </div>

        <div class="pt-1.5">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-lg bg-white px-4 py-1.5 text-xs font-bold text-[#06131a] transition hover:bg-[#bef264]"
            @click="emit('select-model', activeSlide.query)"
          >
            Filter {{ activeSlide.short }} →
          </button>
        </div>
      </div>

      <!-- Bottom 4-Slot Numbered Carousel Selector Strip (exact homage to inner red box!) -->
      <div class="mt-5 grid grid-cols-2 gap-2 border-t border-white/10 pt-3 sm:grid-cols-4">
        <button
          v-for="(slide, idx) in flagshipSlides"
          :key="slide.id"
          type="button"
          class="group relative overflow-hidden rounded-lg border px-3 py-2 text-left transition-all"
          :class="activeSlideIdx === idx
            ? 'border-[#67e8f9]/55 bg-white/12'
            : 'border-white/10 bg-black/20 hover:bg-white/8'"
          @click="activeSlideIdx = idx"
        >
          <!-- Active glowing top progress bar -->
          <span
            class="absolute inset-x-0 top-0 h-[2.5px] transition-all"
            :style="activeSlideIdx === idx
              ? 'background: linear-gradient(90deg, #67e8f9 0%, #bef264 60%, #fb923c 100%);'
              : 'background: transparent;'"
          />
          <div class="flex items-center justify-between gap-2">
            <div class="min-w-0 truncate text-[11px]">
              <span class="mr-1 font-mono text-[10px] font-bold" :class="activeSlideIdx === idx ? 'text-[#67e8f9]' : 'text-[#6f97a3]'">
                0{{ idx + 1 }}
              </span>
              <span class="font-semibold" :class="activeSlideIdx === idx ? 'text-white' : 'text-[#9ec0ca]'">
                {{ slide.name }}
              </span>
            </div>
            <span
              class="shrink-0 rounded px-1.5 py-0.5 font-mono text-[9.5px] font-bold"
              :class="activeSlideIdx === idx ? 'bg-[#bef264] text-[#06131a]' : 'bg-white/10 text-[#bef264]'"
            >
              {{ slide.discount }}
            </span>
          </div>
        </button>
      </div>
    </div>
  </section>

  <!-- ===================================================================== -->
  <!-- 3C — Cloudwise × 蔚蓝礼宾台 Deep Sapphire & Gold Enterprise Banner     -->
  <!-- ===================================================================== -->
  <section
    v-else
    data-testid="catalog-banner-3c"
    class="relative overflow-hidden rounded-xl border border-[#1e3a8a] border-t-[3px] border-t-[#f59e0b] p-5 text-white shadow-[0_14px_34px_rgba(13,38,92,0.16)] sm:p-6"
    style="background: linear-gradient(115deg, #07193f 0%, #103178 56%, #1d4ed8 100%);"
  >
    <svg
      viewBox="0 0 1100 180"
      preserveAspectRatio="xMidYMid slice"
      class="pointer-events-none absolute inset-0 h-full w-full"
      aria-hidden="true"
    >
      <defs>
        <filter id="b3cGlow" x="-30%" y="-30%" width="160%" height="160%">
          <feGaussianBlur stdDeviation="2.6" result="b" />
          <feMerge><feMergeNode in="b" /><feMergeNode in="SourceGraphic" /></feMerge>
        </filter>
      </defs>
      <circle cx="940" cy="90" r="120" fill="none" stroke="rgba(147,197,253,0.14)" stroke-width="1" />
      <circle cx="940" cy="90" r="82" fill="none" stroke="rgba(251,191,36,0.18)" stroke-width="1" stroke-dasharray="4 6" />
      <path d="M 320 155 C 520 10, 760 170, 1100 32" fill="none" stroke="rgba(56,189,248,0.22)" stroke-width="1.4" />
      <path d="M 320 155 C 520 10, 760 170, 1100 32" fill="none" stroke="#38bdf8" stroke-width="2.6" stroke-linecap="round" filter="url(#b3cGlow)" class="tk-fiber-beam" style="animation-delay:-1.4s;" />
      <path d="M 380 28 C 600 175, 820 8, 1100 124" fill="none" stroke="#fbbf24" stroke-width="2.2" stroke-linecap="round" filter="url(#b3cGlow)" class="tk-fiber-beam-slow" style="animation-delay:-3.0s;" />
    </svg>

    <div class="relative z-10 flex flex-col gap-4 lg:flex-row lg:items-center lg:justify-between">
      <div class="max-w-xl">
        <span class="inline-flex items-center gap-1.5 rounded-full border border-amber-300/45 bg-amber-400/15 px-2.5 py-0.5 font-mono text-[10px] font-bold uppercase tracking-[0.14em] text-amber-200">
          <span class="h-1.5 w-1.5 rounded-full bg-emerald-400"></span>
          ENTERPRISE MODEL REGISTRY · 2026
        </span>
        <h2 class="mt-2 text-xl font-bold tracking-tight text-white sm:text-2xl" style="color: #ffffff;">
          官方直连对齐的企业级大模型目录
        </h2>
        <p class="mt-1 text-xs leading-relaxed text-blue-100/85">
          按真实研发厂商与计费模态规范编目，提供分档成本透明核算与多池自动容灾保障。
        </p>
        <div class="mt-3 flex flex-wrap items-center gap-1.5">
          <button
            v-for="m in cnQuickFilters"
            :key="m.id"
            type="button"
            class="rounded-md border border-white/25 bg-white/10 px-2.5 py-1 font-mono text-[11px] font-semibold text-white transition hover:border-amber-300 hover:bg-amber-400 hover:text-[#07193f]"
            @click="emit('select-model', m.query)"
          >
            {{ m.label }}
          </button>
        </div>
      </div>

      <!-- Crisp Frosted White Enterprise Telemetry Card -->
      <div class="grid shrink-0 grid-cols-3 divide-x divide-[#e2eaf8] rounded-xl border border-white/80 bg-white/95 px-4 py-3 text-[#0c1b3a] shadow-xl">
        <div class="pr-4">
          <p class="text-[10px] font-medium text-[#475b7c]">可用性 SLA</p>
          <p class="font-mono text-lg font-bold tabular-nums text-[#1d4ed8]">99.98%</p>
        </div>
        <div class="px-4">
          <p class="text-[10px] font-medium text-[#475b7c]">鉴权时延</p>
          <p class="font-mono text-lg font-bold tabular-nums text-[#0c1b3a]">19ms</p>
        </div>
        <div class="pl-4">
          <p class="text-[10px] font-medium text-[#475b7c]">计费模态</p>
          <p class="font-mono text-lg font-bold tabular-nums text-[#d97706]">6 类</p>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import type { PublicCatalogModel } from '@/api/pricing'

defineProps<{
  skinId: string
  models: PublicCatalogModel[]
}>()

const emit = defineEmits<{
  'select-model': [query: string]
  'select-category': [category: string]
}>()

// 1C modality pills
const atelierPills = [
  { id: 'all', label: '全部精选', category: 'all' },
  { id: 'text', label: '对话推理', category: 'text' },
  { id: 'image', label: '原厂生图', category: 'image' },
  { id: 'video', label: '视频引擎', category: 'video' },
] as const
const activeAtelierPill = ref<string>('all')
function selectAtelierPill(pill: (typeof atelierPills)[number]) {
  activeAtelierPill.value = pill.id
  emit('select-category', pill.category)
}

// 2C SandBase-inspired 4-slot flagship carousel
const flagshipSlides = [
  {
    id: 'claude-sonnet-4-5',
    name: 'Claude Sonnet 4.5',
    short: 'Claude',
    family: 'ANTHROPIC',
    tags: ['reasoning', 'coding', 'vision', '200K ctx'],
    desc: 'Balanced flagship for agentic engineering, high prompt-cache hit ratios, and crisp structured tool calling.',
    input: '$3.00',
    output: '$15.00',
    discount: '-90% cache',
    query: 'claude-sonnet-4-5',
  },
  {
    id: 'gpt-5',
    name: 'GPT-5',
    short: 'GPT-5',
    family: 'OPENAI',
    tags: ['reasoning', 'tools', 'vision', '400K ctx'],
    desc: 'Unified high-throughput reasoning and coding endpoint with predictable native OpenAI Responses semantics.',
    input: '$1.25',
    output: '$10.00',
    discount: '400K ctx',
    query: 'gpt-5',
  },
  {
    id: 'gemini-2.5-pro',
    name: 'Gemini 2.5 Pro',
    short: 'Gemini',
    family: 'GOOGLE',
    tags: ['1M context', 'multimodal', 'reasoning'],
    desc: 'Repository-scale code analysis and long-document synthesis with 1M context window and low cache-read tariffs.',
    input: '$1.25',
    output: '$10.00',
    discount: '1M ctx',
    query: 'gemini-2.5-pro',
  },
  {
    id: 'deepseek-r1',
    name: 'DeepSeek R1',
    short: 'DeepSeek',
    family: 'DEEPSEEK',
    tags: ['thinking', 'math', 'cost-efficient'],
    desc: 'Open-weight frontier chain-of-thought reasoning delivering high accuracy per dollar on technical benchmarks.',
    input: '$0.55',
    output: '$2.19',
    discount: '-60% cost',
    query: 'deepseek-r1',
  },
] as const

const activeSlideIdx = ref(0)
const activeSlide = computed(() => flagshipSlides[activeSlideIdx.value] ?? flagshipSlides[0])

// 3C enterprise quick filters
const cnQuickFilters = [
  { id: 'all', label: '全部目录', query: '' },
  { id: 'qwen', label: 'qwen3-max', query: 'qwen3-max' },
  { id: 'ds', label: 'deepseek-r1', query: 'deepseek-r1' },
  { id: 'glm', label: 'glm-4.6', query: 'glm-4.6' },
  { id: 'video', label: 'seedance-video-pro', query: 'seedance-video-pro' },
] as const
</script>

<style scoped>
@keyframes tkFiberGlide {
  0% { stroke-dashoffset: 680; }
  100% { stroke-dashoffset: 0; }
}
.tk-fiber-beam {
  stroke-dasharray: 120 560;
  animation: tkFiberGlide 4.8s linear infinite;
}
.tk-fiber-beam-slow {
  stroke-dasharray: 145 535;
  animation: tkFiberGlide 6.6s linear infinite;
}
@media (prefers-reduced-motion: reduce) {
  .tk-fiber-beam,
  .tk-fiber-beam-slow {
    animation: none;
    stroke-dashoffset: 260;
  }
}
</style>
