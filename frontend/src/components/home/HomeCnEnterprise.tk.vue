<template>
  <div
    class="tk-cn-home relative flex min-h-screen flex-col overflow-x-clip"
    :class="isVariantB ? 'tk-cn-home-b' : 'tk-cn-home-a'"
    data-home-profile="cn-enterprise"
    data-testid="cn-enterprise-home"
  >
    <!-- Header -->
    <header class="tk-cn-header sticky top-0 z-30 border-b backdrop-blur-md">
      <nav class="mx-auto flex h-16 max-w-7xl items-center justify-between gap-3 px-4 sm:px-6 lg:px-10">
        <div class="flex min-w-0 items-center gap-3">
          <div class="h-9 w-9 shrink-0 overflow-hidden rounded-lg">
            <img :src="headerLogo" :alt="brandName" class="h-full w-full object-contain" />
          </div>
          <div class="min-w-0">
            <span class="block truncate text-sm font-bold tracking-tight sm:text-base" style="color: var(--tk-ink);">
              {{ brandName }}
            </span>
            <span class="hidden truncate text-xs sm:block" style="color: var(--tk-sub-ink);">
              企业级大模型统一网关平台
            </span>
          </div>
        </div>

        <div class="flex shrink-0 items-center gap-2 sm:gap-3">
          <router-link
            to="/models"
            class="hidden rounded-lg px-3 py-1.5 text-sm font-medium transition-colors hover:bg-black/5 sm:inline-flex"
            style="color: var(--tk-sub-ink);"
          >
            模型目录
          </router-link>
          <router-link
            to="/quickstart"
            class="hidden rounded-lg px-3 py-1.5 text-sm font-medium transition-colors hover:bg-black/5 md:inline-flex"
            style="color: var(--tk-sub-ink);"
          >
            接入文档
          </router-link>
          <router-link
            v-if="isAuthenticated"
            :to="dashboardPath"
            class="btn btn-primary btn-sm px-4"
          >
            进入控制台
          </router-link>
          <template v-else-if="registrationEnabled">
            <router-link to="/login" class="btn btn-secondary btn-sm px-3.5">
              登录
            </router-link>
            <router-link to="/register" class="btn btn-primary btn-sm px-3.5">
              注册账号
            </router-link>
          </template>
          <router-link v-else to="/login" class="btn btn-primary btn-sm px-4">
            登录控制台
          </router-link>
        </div>
      </nav>
    </header>

    <!-- Main -->
    <main class="relative z-10 flex-1">
      <!-- Variant 3A: Washi Enterprise Structured Landing -->
      <section v-if="!isVariantB" class="mx-auto max-w-7xl px-4 pb-16 pt-10 sm:px-6 lg:px-10 lg:pt-14">
        <div class="grid items-center gap-8 lg:grid-cols-12 lg:gap-12">
          <div class="min-w-0 lg:col-span-7">
            <div class="inline-flex items-center gap-2 rounded-md border px-3 py-1 text-xs font-medium" style="border-color: rgb(var(--tk-primary-rgb) / 0.25); background-color: var(--tk-primary-soft); color: var(--tk-primary-ink);">
              <span class="h-1.5 w-1.5 rounded-full" style="background-color: var(--tk-primary);"></span>
              统一协议适配 · 配额隔离治理 · 实时可观测
            </div>
            <h1 class="mt-5 text-3xl font-bold leading-tight tracking-tight sm:text-4xl lg:text-5xl" style="color: var(--tk-ink);">
              安全可控的<span style="color: var(--tk-primary);">企业级 AI 网关</span>，<br class="hidden sm:block" />
              一站式调度多厂商旗舰模型
            </h1>
            <p class="mt-4 max-w-2xl text-base leading-7 sm:text-lg" style="color: var(--tk-sub-ink);">
              面向研发团队与政企组织打造的大模型统一接入底座。兼容主流开放协议，内置子账号与分组配额管控、上下文缓存加速与完整调用审计日志；登录控制台即可获取专属接入凭证。
            </p>
            <div class="mt-7 flex flex-wrap items-center gap-3">
              <router-link :to="isAuthenticated ? dashboardPath : '/login'" class="btn btn-primary px-6 py-2.5 text-sm font-semibold">
                {{ isAuthenticated ? '打开管理控制台' : '登录企业控制台' }}
                <Icon name="arrowRight" size="sm" class="ml-1.5" />
              </router-link>
              <router-link to="/models" class="btn btn-secondary px-6 py-2.5 text-sm font-semibold">
                浏览模型与定价
              </router-link>
            </div>
          </div>

          <!-- Enterprise Governance Overview Card (NO raw Base URL / NO fake keys) -->
          <div class="min-w-0 lg:col-span-5">
            <div class="tk-cn-panel rounded-lg border bg-white p-6" style="border-color: var(--tk-border); border-top: 3px solid var(--tk-primary);">
              <div class="flex items-center justify-between gap-2 pb-4" style="border-bottom: 1px solid var(--tk-border);">
                <div>
                  <p class="text-xs font-medium" style="color: var(--tk-sub-ink);">平台核心治理能力</p>
                  <p class="mt-0.5 text-base font-semibold" style="color: var(--tk-ink);">企业级运行保障</p>
                </div>
                <span class="rounded border px-2 py-0.5 text-xs font-medium" style="border-color: #a7f3d0; background: #ecfdf5; color: #047857;">
                  运行正常
                </span>
              </div>
              <div class="mt-4 grid grid-cols-2 gap-3">
                <div v-for="item in enterpriseHighlights" :key="item.label" class="rounded-md border p-3" style="border-color: var(--tk-border); background-color: var(--tk-canvas);">
                  <p class="text-xs" style="color: var(--tk-sub-ink);">{{ item.label }}</p>
                  <p class="mt-1 font-mono text-lg font-bold tabular-nums" style="color: var(--tk-ink);">{{ item.value }}</p>
                </div>
              </div>
              <div class="mt-4 space-y-2 pt-3 text-xs" style="border-top: 1px solid var(--tk-border); color: var(--tk-sub-ink);">
                <div class="flex items-center justify-between gap-2">
                  <span>协议兼容性</span>
                  <span class="font-medium" style="color: var(--tk-ink);">OpenAI / Anthropic / Gemini</span>
                </div>
                <div class="flex items-center justify-between gap-2">
                  <span>多团队协作</span>
                  <span class="font-medium" style="color: var(--tk-ink);">子账号 + 分组配额 + 密钥限流</span>
                </div>
                <div class="flex items-center justify-between gap-2">
                  <span>接入凭证管理</span>
                  <span class="font-medium" style="color: var(--tk-primary-ink);">登录后在控制台签发</span>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Three Governance Pillars -->
        <div class="mt-12 grid gap-5 md:grid-cols-3">
          <article
            v-for="pillar in pillars"
            :key="pillar.no"
            class="rounded-lg border bg-white p-6 transition-colors"
            style="border-color: var(--tk-border); border-top: 2px solid var(--tk-primary);"
          >
            <div class="flex items-center gap-2.5">
              <span class="flex h-8 w-8 items-center justify-center rounded-md" style="background-color: var(--tk-primary-soft); color: var(--tk-primary-ink);">
                <Icon :name="pillar.icon" size="sm" />
              </span>
              <h2 class="text-base font-semibold" style="color: var(--tk-ink);">{{ pillar.title }}</h2>
            </div>
            <p class="mt-3 text-sm leading-6" style="color: var(--tk-sub-ink);">{{ pillar.desc }}</p>
          </article>
        </div>

        <!-- Domestic & Global Vendor Strip (Real AI model vendors only) -->
        <div class="mt-12 rounded-lg border bg-white p-6" style="border-color: var(--tk-border);">
          <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
            <div>
              <h2 class="text-lg font-semibold" style="color: var(--tk-ink);">主流模型研发厂商统一调度</h2>
              <p class="text-xs sm:text-sm" style="color: var(--tk-sub-ink);">按真实模型厂商与计费模态分类，支持文本、向量、音频、图像与视频模型</p>
            </div>
            <router-link to="/models" class="text-sm font-medium hover:underline" style="color: var(--tk-primary-ink);">
              查看全部定价 →
            </router-link>
          </div>
          <div class="mt-5 grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
            <div v-for="vendor in cnVendors" :key="vendor.name" class="rounded-md border px-3 py-3 text-center" style="border-color: var(--tk-border); background-color: var(--tk-canvas);">
              <p class="text-sm font-semibold" style="color: var(--tk-ink);">{{ vendor.name }}</p>
              <p class="mt-0.5 text-xs" style="color: var(--tk-sub-ink);">{{ vendor.tag }}</p>
            </div>
          </div>
        </div>
      </section>

      <!-- Variant 3B: Klein Blue Architectural Gallery Landing -->
      <section v-else class="mx-auto max-w-7xl px-4 pb-16 pt-8 sm:px-6 lg:px-10 lg:pt-12">
        <div class="grid border bg-white lg:grid-cols-12" style="border-color: #141926; border-width: 1.5px;">
          <div class="flex min-w-0 flex-col justify-between p-7 sm:p-10 lg:col-span-7">
            <div>
              <p class="font-mono text-xs font-semibold uppercase tracking-[0.16em]" style="color: var(--tk-primary);">
                ENTERPRISE AI GATEWAY · UNIFIED ARCHITECTURE
              </p>
              <h1 class="mt-5 text-4xl font-bold leading-[1.1] tracking-tight sm:text-5xl" style="color: #141926;">
                以建筑级秩序，<br />
                治理企业级大模型网关。
              </h1>
              <p class="mt-5 max-w-xl text-base leading-7" style="color: var(--tk-sub-ink);">
                统一接入主流国产与前沿模型，通过清晰的分级配额、缓存优化与全链路可观测监控，支撑大规模业务平稳运行。
              </p>
            </div>
            <div class="mt-8 flex flex-wrap items-center gap-3 pt-6" style="border-top: 1px solid #d6d1c4;">
              <router-link :to="isAuthenticated ? dashboardPath : '/login'" class="btn btn-primary px-6 py-2.5 text-sm font-semibold" style="border-radius: 2px;">
                {{ isAuthenticated ? '进入控制台' : '登录控制台' }} →
              </router-link>
              <router-link to="/models" class="inline-flex items-center border px-6 py-2.5 text-sm font-semibold transition-colors hover:bg-black/5" style="border-color: #141926; color: #141926; border-radius: 2px;">
                模型目录馆
              </router-link>
            </div>
          </div>

          <!-- Solid Klein Blue Architectural Poster Block (NO raw Base URL) -->
          <div class="relative flex min-w-0 flex-col justify-between overflow-hidden p-7 text-white sm:p-10 lg:col-span-5" style="background-color: #1e40ff;">
            <div class="pointer-events-none absolute inset-0 opacity-20" style="background-image: linear-gradient(rgba(255,255,255,0.45) 1px, transparent 1px), linear-gradient(90deg, rgba(255,255,255,0.45) 1px, transparent 1px); background-size: 32px 32px;"></div>
            <div class="relative z-10 flex items-center justify-between font-mono text-xs uppercase tracking-widest text-blue-100">
              <span>PLATFORM OVERVIEW</span>
              <span>MULTI-MODAL</span>
            </div>
            <div class="relative z-10 my-8">
              <p class="font-mono text-xs uppercase tracking-widest text-blue-100">标准协议统一兼容</p>
              <p class="mt-2 font-mono text-4xl font-bold tabular-nums sm:text-5xl">6 Modalities</p>
              <div class="mt-6 grid grid-cols-2 gap-4 border-t border-white/30 pt-5">
                <div>
                  <p class="text-xs text-blue-100">上下文加速</p>
                  <p class="mt-1 font-mono text-xl font-bold">Prompt Cache</p>
                </div>
                <div>
                  <p class="text-xs text-blue-100">组织治理</p>
                  <p class="mt-1 font-mono text-xl font-bold">配额与审计</p>
                </div>
              </div>
            </div>
            <div class="relative z-10 flex items-center justify-between border-t border-white/30 pt-4 font-mono text-xs text-blue-100">
              <span>OpenAI · Anthropic · Gemini</span>
              <span>全链路计量</span>
            </div>
          </div>
        </div>

        <!-- Numbered Exhibition Gallery -->
        <div class="mt-6 grid gap-4 md:grid-cols-3">
          <article
            v-for="pillar in pillars"
            :key="pillar.no"
            class="flex flex-col justify-between border bg-white p-6"
            style="border-color: #141926; border-radius: 2px;"
          >
            <div>
              <span class="font-mono text-2xl font-bold" style="color: #1e40ff;">{{ pillar.no }}</span>
              <h2 class="mt-3 text-lg font-bold" style="color: #141926;">{{ pillar.title }}</h2>
              <p class="mt-2 text-sm leading-6" style="color: var(--tk-sub-ink);">{{ pillar.desc }}</p>
            </div>
            <router-link to="/models" class="mt-5 inline-flex items-center border-t pt-3 font-mono text-xs font-semibold uppercase hover:underline" style="border-color: #d6d1c4; color: #1e40ff;">
              Explore →
            </router-link>
          </article>
        </div>

        <div class="mt-6 grid grid-cols-2 border bg-white sm:grid-cols-3 lg:grid-cols-6" style="border-color: #d6d1c4;">
          <div v-for="(vendor, idx) in cnVendors" :key="vendor.name" class="p-4" :style="idx > 0 ? 'border-left: 1px solid #d6d1c4;' : ''">
            <p class="font-mono text-xs" style="color: #1e40ff;">0{{ idx + 1 }}</p>
            <p class="mt-1 text-sm font-bold" style="color: #141926;">{{ vendor.name }}</p>
            <p class="mt-0.5 text-xs" style="color: var(--tk-sub-ink);">{{ vendor.tag }}</p>
          </div>
        </div>
      </section>
    </main>

    <!-- Footer -->
    <footer class="border-t py-6" style="border-color: var(--tk-border); background-color: var(--tk-canvas);">
      <div class="mx-auto flex max-w-7xl flex-col items-center justify-between gap-2 px-4 text-xs sm:flex-row sm:px-6 lg:px-10" style="color: var(--tk-sub-ink);">
        <p>&copy; {{ currentYear }} {{ brandName }}. 保留所有权利。</p>
        <div class="flex items-center gap-4">
          <router-link to="/models" class="hover:underline">模型与定价</router-link>
          <router-link to="/quickstart" class="hover:underline">接入指南</router-link>
          <router-link to="/login" class="hover:underline">登录控制台</router-link>
        </div>
      </div>
    </footer>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores'
import { CN_GATEWAY_BRAND } from '@/features/home/marketProfile.tk'
import { useHomeShell } from '@/features/home/useHomeShell.tk'
import { getActiveFacadeVariant } from '@/utils/theme.tk'

const appStore = useAppStore()
const isVariantB = computed(() => getActiveFacadeVariant() === 'b')
const registrationEnabled = computed(() => Boolean(appStore.cachedPublicSettings?.registration_enabled))

const {
  currentYear,
  dashboardPath,
  isAuthenticated,
  siteLogo,
} = useHomeShell()

const brandName = CN_GATEWAY_BRAND
const headerLogo = computed(() => siteLogo.value)

const enterpriseHighlights = [
  { label: '计费模态覆盖', value: '6 类' },
  { label: '调用审计粒度', value: '逐请求' },
  { label: '异常自动切换', value: '多池兜底' },
  { label: '上下文缓存', value: '自动加速' },
] as const

const pillars = [
  {
    no: '01',
    icon: 'terminal',
    title: '标准协议无缝兼容',
    desc: '统一封装 OpenAI、Anthropic 与 Gemini 标准接口语义，支持文本对话、向量、音频、图像与视频多模态调用，既有应用几乎零改造接入。',
  },
  {
    no: '02',
    icon: 'shield',
    title: '细粒度配额与安全治理',
    desc: '基于子账号与分组绑定实现密钥隔离、日/周/月预算限额及访问频次控制，配合操作日志与安全审计开关满足团队治理要求。',
  },
  {
    no: '03',
    icon: 'chart',
    title: '实时可观测与计量对账',
    desc: '提供吞吐趋势、首字延迟、模型健康度、报错雷达及逐请求 Token 明细导出，让成本核算与线上排障一目了然。',
  },
] as const

const cnVendors = [
  { name: 'Qwen', tag: '通义千问' },
  { name: 'DeepSeek', tag: '深度求索' },
  { name: 'Zhipu', tag: '智谱 GLM' },
  { name: 'Moonshot', tag: 'Kimi 长文' },
  { name: 'MiniMax', tag: '多模态' },
  { name: 'VolcEngine', tag: '豆包 / 视觉' },
] as const
</script>

<style scoped>
.tk-cn-home {
  background-color: var(--tk-canvas);
  color: var(--tk-ink);
}
.tk-cn-header {
  background-color: rgba(251, 249, 244, 0.92);
  border-color: var(--tk-border);
}
.tk-cn-home-a .tk-cn-header {
  border-top: 3px solid var(--tk-primary);
}
.tk-cn-home-b .tk-cn-header {
  border-bottom: 1.5px solid #141926;
}
</style>
