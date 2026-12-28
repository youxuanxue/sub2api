<template>
  <!-- ===================================================================== -->
  <!-- 1C — TOKENKEY: 日光浮岛集 (Faithful to astra_04_daylight_bento.png)    -->
  <!-- ===================================================================== -->
  <div
    v-if="profile === 'current'"
    class="relative min-h-screen overflow-x-clip"
    data-home-profile="current"
    data-tk-home-variant="c"
    style="background-color: #fdfbf7; color: #18152e;"
  >
    <!-- Soft peach & lavender ambient washes -->
    <div class="pointer-events-none fixed inset-0 overflow-hidden" aria-hidden="true">
      <div class="absolute -left-24 -top-24 h-[460px] w-[460px] rounded-full opacity-70 blur-3xl" style="background: radial-gradient(circle, #ffe4cf 0%, rgba(255,228,207,0) 70%);"></div>
      <div class="absolute -right-24 top-20 h-[540px] w-[540px] rounded-full opacity-65 blur-3xl" style="background: radial-gradient(circle, #e2d8ff 0%, rgba(226,216,255,0) 70%);"></div>
      <div class="absolute bottom-10 left-1/3 h-[380px] w-[380px] rounded-full opacity-45 blur-3xl" style="background: radial-gradient(circle, #d4f7ea 0%, rgba(212,247,234,0) 70%);"></div>
    </div>

    <!-- Centered Floating White Pill Header -->
    <header class="relative z-20 mx-auto max-w-[1240px] px-4 pt-5 sm:px-6">
      <nav
        class="flex h-14 items-center justify-between gap-3 rounded-full border bg-white/92 px-4 backdrop-blur-md sm:px-5"
        style="border-color: #e8e2f4; box-shadow: 0 12px 34px rgba(91, 61, 245, 0.08);"
      >
        <div class="flex items-center gap-2.5">
          <div class="flex h-8 w-8 items-center justify-center overflow-hidden rounded-full border bg-white" style="border-color: #e5e0f2;">
            <img :src="siteLogo" :alt="siteName" class="h-full w-full object-contain" />
          </div>
          <span class="text-base font-bold tracking-tight" style="color: #18152e;">{{ siteName }}</span>
        </div>

        <div class="hidden items-center gap-1 md:flex">
          <span class="rounded-full px-3.5 py-1.5 text-xs font-semibold" style="background-color: #efeafe; color: #4a2cd9;">概览浮岛</span>
          <router-link to="/models" class="rounded-full px-3.5 py-1.5 text-xs font-medium text-[#524d70] transition hover:bg-violet-50">明星模型</router-link>
          <router-link to="/models?view=pricing" class="rounded-full px-3.5 py-1.5 text-xs font-medium text-[#524d70] transition hover:bg-violet-50">透明定价</router-link>
          <router-link to="/quickstart" class="rounded-full px-3.5 py-1.5 text-xs font-medium text-[#524d70] transition hover:bg-violet-50">接入指南</router-link>
        </div>

        <div class="flex items-center gap-2">
          <router-link
            v-if="isAuthenticated"
            :to="dashboardPath"
            class="inline-flex items-center gap-1.5 rounded-full px-4 py-1.5 text-xs font-semibold text-white transition"
            style="background: #18152e;"
          >
            进入工作台
          </router-link>
          <template v-else>
            <router-link to="/login" class="rounded-full px-3 py-1.5 text-xs font-medium text-[#524d70] hover:bg-violet-50">登录</router-link>
            <router-link
              to="/register"
              class="inline-flex items-center gap-1.5 rounded-full px-4 py-1.5 text-xs font-semibold text-white transition hover:opacity-95"
              style="background: #5b3df5; box-shadow: 0 4px 12px rgba(91,61,245,0.28);"
            >
              免费开启
            </router-link>
          </template>
        </div>
      </nav>
    </header>

    <main class="relative z-10 mx-auto max-w-[1240px] space-y-5 px-4 pb-16 pt-6 sm:px-6">
      <!-- 8:4 Hero Bento Row -->
      <div class="grid gap-5 lg:grid-cols-12">
        <section
          class="relative overflow-hidden rounded-[28px] border bg-white/95 p-7 sm:p-10 lg:col-span-8"
          style="border-color: #ece6f7; box-shadow: 0 18px 46px rgba(91, 61, 245, 0.06);"
        >
          <div class="pointer-events-none absolute -bottom-24 -right-24 h-72 w-72 rounded-full opacity-55" style="background: #efeafe;"></div>
          <!-- Animated Atelier Orbital Light-Beam Streaks -->
          <svg viewBox="0 0 700 340" preserveAspectRatio="xMidYMid slice" class="pointer-events-none absolute inset-0 h-full w-full opacity-80" aria-hidden="true">
            <defs>
              <filter id="home1cGlow" x="-30%" y="-30%" width="160%" height="160%">
                <feGaussianBlur stdDeviation="2.6" result="b" />
                <feMerge><feMergeNode in="b" /><feMergeNode in="SourceGraphic" /></feMerge>
              </filter>
            </defs>
            <path d="M 320 330 C 420 110, 560 270, 720 40" fill="none" stroke="rgba(91,61,245,0.14)" stroke-width="1.5" />
            <path d="M 320 330 C 420 110, 560 270, 720 40" fill="none" stroke="#7c3aed" stroke-width="2.8" stroke-linecap="round" filter="url(#home1cGlow)" class="tk-home-beam" style="animation-delay:-1.0s;" />
            <path d="M 410 30 C 510 210, 610 130, 720 265" fill="none" stroke="#10b981" stroke-width="2.2" stroke-linecap="round" filter="url(#home1cGlow)" class="tk-home-beam-slow" style="animation-delay:-2.7s;" />
          </svg>
          <div class="relative z-10">
            <p class="inline-flex items-center gap-2 text-xs font-semibold tracking-[0.12em] uppercase" style="color: #5b3df5;">
              <span class="h-2 w-2 rounded-full" style="background-color: #10b981;"></span>
              MODEL GATEWAY · 01
            </p>
            <h1 class="mt-5 text-4xl font-bold leading-[1.16] tracking-tight sm:text-5xl" style="color: #18152e;">
              把每一次推理，<br />
              <span class="italic font-medium" style="color: #5b3df5; font-family: Georgia, 'Songti SC', 'Noto Serif SC', serif;">
                交给真正满血的模型。
              </span>
            </h1>
            <p class="mt-4 max-w-xl text-sm leading-7 sm:text-[15px]" style="color: #524d70;">
              {{ siteName }} 将官方原生协议、透明计费与智能路由整理成一片轻盈的日光浮岛。选择你的创作或工程场景，即刻连接旗舰能力。
            </p>

            <!-- Interactive Scenario Pills -->
            <div class="mt-6 flex flex-wrap gap-2">
              <button
                v-for="sc in bentoScenarios"
                :key="sc.id"
                type="button"
                class="rounded-full px-4 py-2 text-xs font-semibold transition-all"
                :style="activeScenario === sc.id
                  ? 'background-color: #5b3df5; color: #ffffff; box-shadow: 0 6px 16px rgba(91,61,245,0.28);'
                  : 'background-color: #f4f1fb; color: #3f3a5c;'"
                @click="activeScenario = sc.id"
              >
                {{ sc.label }}
              </button>
            </div>

            <div class="mt-7 flex flex-wrap items-center gap-3">
              <router-link
                :to="isAuthenticated ? dashboardPath : '/register'"
                class="inline-flex items-center gap-2 rounded-full px-5 py-2.5 text-xs font-semibold text-white transition"
                style="background-color: #18152e;"
              >
                {{ isAuthenticated ? '进入我的浮岛工作台' : '创建账户并开始体验' }} →
              </router-link>
              <span class="text-xs" style="color: #6b6588;">
                推荐模型 <strong class="font-mono font-semibold" style="color: #18152e;">{{ activeScenarioObj.model }}</strong> · 原厂协议直连
              </span>
            </div>
          </div>
        </section>

        <!-- Right 4-col Mint Radial Efficiency Ring Card -->
        <aside
          class="flex flex-col justify-between rounded-[28px] border p-7 sm:p-8 lg:col-span-4"
          style="border-color: #d7f2e8; background: linear-gradient(160deg, #f3fcf8 0%, #ffffff 100%); box-shadow: 0 18px 46px rgba(16, 185, 129, 0.06);"
        >
          <div class="flex items-start justify-between gap-2">
            <div>
              <p class="text-sm font-bold" style="color: #18152e;">缓存效能回收</p>
              <p class="mt-0.5 text-xs" style="color: #527366;">比无缓存直连更聪明的预算</p>
            </div>
            <span class="rounded-full px-2.5 py-0.5 text-[11px] font-semibold" style="background-color: #d1fae5; color: #047857;">满血直通</span>
          </div>

          <div class="my-5 flex items-center justify-center">
            <svg viewBox="0 0 160 160" class="h-36 w-36" aria-hidden="true">
              <circle cx="80" cy="80" r="60" fill="#ffffff" stroke="#e2f3ec" stroke-width="10" />
              <circle cx="80" cy="80" r="60" fill="none" stroke="#10b981" stroke-width="10" stroke-linecap="round"
                stroke-dasharray="339 377" transform="rotate(-90 80 80)" />
              <line x1="80" y1="30" x2="80" y2="44" stroke="#cbd5e1" stroke-width="2" />
              <line x1="80" y1="116" x2="80" y2="130" stroke="#cbd5e1" stroke-width="2" />
              <line x1="30" y1="80" x2="44" y2="80" stroke="#cbd5e1" stroke-width="2" />
              <line x1="116" y1="80" x2="130" y2="80" stroke="#cbd5e1" stroke-width="2" />
              <circle cx="80" cy="80" r="14" fill="#5b3df5" />
              <circle cx="80" cy="80" r="5" fill="#ffffff" />
            </svg>
          </div>

          <div class="text-center">
            <p class="font-mono text-3xl font-bold tracking-tight" style="color: #065f46;">高达 90%</p>
            <p class="mt-1 text-xs" style="color: #527366;">Prompt Cache 命中 · 低延迟 · 零量化损耗</p>
          </div>
        </aside>
      </div>

      <!-- 3 Bespoke Atelier Persona Cards with Geometric SVGs -->
      <section class="grid gap-5 md:grid-cols-3">
        <router-link
          v-for="card in atelierPersonas"
          :key="card.model"
          to="/models"
          class="group flex flex-col justify-between rounded-[26px] border bg-white/95 p-6 transition-all hover:-translate-y-1"
          style="border-color: #ece6f7; box-shadow: 0 12px 30px rgba(24, 21, 46, 0.04);"
        >
          <div>
            <div class="flex items-start justify-between gap-2">
              <div class="flex h-14 w-14 items-center justify-center rounded-2xl" :style="`background: ${card.soft};`">
                <!-- Geometric Prism -->
                <svg v-if="card.art === 'prism'" viewBox="0 0 48 48" class="h-10 w-10" fill="none" stroke="#5b3df5" stroke-width="2">
                  <polygon points="24,4 42,14 42,34 24,44 6,34 6,14" />
                  <polyline points="24,4 24,44" stroke-opacity="0.5" />
                  <polyline points="6,14 42,34" stroke-opacity="0.5" />
                  <polyline points="42,14 6,34" stroke-opacity="0.5" />
                </svg>
                <!-- Orbital Star -->
                <svg v-else-if="card.art === 'orbit'" viewBox="0 0 48 48" class="h-10 w-10" fill="none">
                  <ellipse cx="24" cy="24" rx="19" ry="8" transform="rotate(-24 24 24)" stroke="#f59e0b" stroke-width="2" />
                  <path d="M24 10 L27.5 20.5 L38 24 L27.5 27.5 L24 38 L20.5 27.5 L10 24 L20.5 20.5 Z" fill="#e11d48" />
                </svg>
                <!-- Wave Horizon -->
                <svg v-else viewBox="0 0 48 48" class="h-10 w-10" fill="none" stroke="#e11d48" stroke-width="2.2" stroke-linecap="round">
                  <path d="M6 22 Q15 12 24 22 T42 22" />
                  <path d="M6 30 Q15 20 24 30 T42 30" stroke-opacity="0.6" />
                  <circle cx="34" cy="13" r="4" fill="#ffe4e6" />
                </svg>
              </div>
              <span class="inline-flex items-center gap-1 rounded-full border px-2.5 py-1 text-[11px] font-semibold" :style="`border-color: ${card.badgeBorder}; background: ${card.soft}; color: ${card.ink};`">
                {{ card.badge }}
              </span>
            </div>

            <p class="mt-5 font-mono text-[11px] font-semibold uppercase tracking-[0.12em]" :style="`color: ${card.ink};`">
              {{ card.role }}
            </p>
            <h2 class="mt-1 text-xl font-bold tracking-tight group-hover:underline" style="color: #18152e;">{{ card.model }}</h2>
            <p class="mt-2 text-xs leading-6" style="color: #5b5578;">{{ card.desc }}</p>
          </div>

          <div class="mt-6 flex items-end justify-between border-t pt-4" style="border-color: #f1edf8;">
            <div>
              <span class="font-mono text-xl font-bold" style="color: #e11d48;">{{ card.price }}</span>
              <span class="ml-1 text-[11px]" style="color: #7c7696;">/ 1M tokens</span>
            </div>
            <span class="rounded-full px-2.5 py-1 text-[11px] font-medium" :style="`background: ${card.soft}; color: ${card.ink};`">{{ card.vendor }}</span>
          </div>
        </router-link>
      </section>

      <!-- 12-col Horizontal Quick Connect Workflow Island (NO raw Base URL on public /home!) -->
      <section
        class="relative overflow-hidden rounded-[28px] border bg-white/95 p-7 sm:p-8"
        style="border-color: #ece6f7; box-shadow: 0 14px 36px rgba(91, 61, 245, 0.05);"
      >
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div>
            <p class="font-mono text-xs font-semibold uppercase tracking-[0.12em]" style="color: #5b3df5;">● QUICK CONNECT · 02</p>
            <h2 class="mt-1.5 text-2xl font-bold tracking-tight" style="color: #18152e;">你的工作台，下一秒就绪。</h2>
            <p class="mt-1 text-xs sm:text-sm" style="color: #524d70;">登录后获取专属 API Key，即可在任意兼容客户端中开启满血推理体验。</p>
          </div>
          <span class="rounded-full px-3 py-1 text-xs font-semibold" style="background-color: #d1fae5; color: #047857;">密钥安全托管</span>
        </div>

        <div class="mt-5 flex flex-wrap gap-2">
          <button
            v-for="tool in ['Claude Code', 'Cursor', 'Codex', 'Python SDK']"
            :key="tool"
            type="button"
            class="rounded-full px-3.5 py-1.5 text-xs font-semibold transition"
            :style="activeTool === tool ? 'background-color: #5b3df5; color: #fff;' : 'background-color: #f4f1fb; color: #4a4566;'"
            @click="activeTool = tool"
          >
            {{ tool }}
          </button>
        </div>

        <div class="mt-6 grid gap-4 border-t pt-6 md:grid-cols-3" style="border-color: #f1edf8;">
          <div class="flex items-start gap-3">
            <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-full font-mono text-xs font-bold" style="background-color: #efeafe; color: #4a2cd9;">01</span>
            <div>
              <p class="text-sm font-bold" style="color: #18152e;">登录签发专属 Key</p>
              <p class="mt-0.5 text-xs" style="color: #6b6588;">按团队分组与预算限额安全隔离，随时撤销</p>
            </div>
          </div>
          <div class="flex items-start gap-3">
            <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-full font-mono text-xs font-bold" style="background-color: #efeafe; color: #4a2cd9;">02</span>
            <div>
              <p class="text-sm font-bold" style="color: #18152e;">适配 {{ activeTool }}</p>
              <p class="mt-0.5 text-xs" style="color: #6b6588;">兼容主流 OpenAI / Anthropic / Gemini 协议语义</p>
            </div>
          </div>
          <div class="flex items-start gap-3">
            <span class="flex h-8 w-8 shrink-0 items-center justify-center rounded-full font-mono text-xs font-bold" style="background-color: #d1fae5; color: #047857;">03</span>
            <div>
              <p class="text-sm font-bold" style="color: #18152e;">开启满血原厂推理</p>
              <p class="mt-0.5 text-xs" style="color: #6b6588;">实时观测延迟、缓存命中率与逐请求明细</p>
            </div>
          </div>
        </div>
      </section>
    </main>

    <footer class="relative z-10 mx-auto flex max-w-[1240px] flex-wrap items-center justify-between gap-2 px-4 pb-8 text-xs sm:px-6" style="color: #6b6588;">
      <span>&copy; {{ currentYear }} {{ siteName }} · Full-Power Official Model Gateway</span>
      <div class="flex items-center gap-4">
        <router-link to="/models" class="hover:underline">模型市场</router-link>
        <router-link to="/quickstart" class="hover:underline">接入指南</router-link>
        <router-link to="/login" class="hover:underline">登录控制台</router-link>
      </div>
    </footer>
  </div>

  <!-- ===================================================================== -->
  <!-- 2C — CALLMODEL: 晴空领航台 (Faithful to astra_02_vivid_robin.png)      -->
  <!-- ===================================================================== -->
  <div
    v-else-if="profile === 'china-export'"
    class="relative min-h-screen overflow-x-clip"
    data-home-profile="china-export"
    data-tk-home-variant="c"
    style="background-color: #f6fafb; color: #0f1f26;"
  >
    <!-- Top Nav -->
    <header class="sticky top-0 z-30 border-b bg-white/88 backdrop-blur-md" style="border-color: #dcecef;">
      <nav class="mx-auto flex h-16 max-w-[1280px] items-center justify-between gap-3 px-4 sm:px-8">
        <div class="flex items-center gap-2.5">
          <div class="flex h-8 w-8 items-center justify-center overflow-hidden rounded-full border" style="border-color: #cfe7eb;">
            <img :src="siteLogo" :alt="siteName" class="h-full w-full object-contain" />
          </div>
          <span class="text-base font-bold tracking-tight" style="color: #0f1f26;">{{ siteName }}</span>
          <span class="hidden text-[11px] font-semibold uppercase tracking-[0.12em] sm:inline" style="color: #00848b;">GATEWAY</span>
        </div>

        <div class="hidden items-center gap-6 text-xs font-semibold md:flex" style="color: #36505c;">
          <router-link to="/models" class="hover:text-[#00848b]">Discover Models</router-link>
          <router-link to="/models?view=pricing" class="hover:text-[#00848b]">Live Pricing</router-link>
          <router-link to="/quickstart" class="hover:text-[#00848b]">Developer Docs</router-link>
        </div>

        <div class="flex items-center gap-2.5">
          <router-link v-if="isAuthenticated" :to="dashboardPath" class="rounded-full px-4 py-2 text-xs font-bold text-white" style="background-color: #00848b;">Open Console</router-link>
          <template v-else>
            <router-link to="/login" class="rounded-full px-3 py-1.5 text-xs font-semibold hover:bg-cyan-50" style="color: #0f1f26;">Sign in</router-link>
            <router-link to="/register" class="rounded-full px-4 py-2 text-xs font-bold text-white shadow-sm" style="background: linear-gradient(135deg, #00969e, #0284c7);">Get Started ↗</router-link>
          </template>
        </div>
      </nav>
    </header>

    <!-- Sky-Aqua Mesh Hero with Api·Go Fiber Light-Beams, Geometric Robin & Search Bar -->
    <section
      class="relative overflow-hidden border-b pb-12 pt-10 sm:pt-14"
      style="border-color: #dcecef; background: radial-gradient(circle at 80% 35%, #d6f4f7 0%, transparent 45%), linear-gradient(135deg, #edf9fb 0%, #f7fcfd 60%, #fef6f0 100%);"
    >
      <!-- Animated S-Curve Optical Light-Beam Streaks gliding across Sky Hero -->
      <svg
        viewBox="0 0 1440 420"
        preserveAspectRatio="xMidYMid slice"
        class="pointer-events-none absolute inset-0 h-full w-full opacity-85"
        aria-hidden="true"
      >
        <defs>
          <filter id="home2cGlow" x="-30%" y="-30%" width="160%" height="160%">
            <feGaussianBlur stdDeviation="2.8" result="b" />
            <feMerge><feMergeNode in="b" /><feMergeNode in="SourceGraphic" /></feMerge>
          </filter>
        </defs>
        <g fill="none" stroke="rgba(0,132,139,0.13)" stroke-width="1.4">
          <path d="M -20 340 C 320 60, 680 390, 1060 120 C 1220 20, 1340 160, 1460 95" />
          <path d="M -20 300 C 340 90, 700 350, 1080 150 C 1230 60, 1340 190, 1460 130" />
          <path d="M -20 260 C 360 120, 720 310, 1100 180 C 1240 100, 1340 220, 1460 165" />
        </g>
        <path d="M -20 340 C 320 60, 680 390, 1060 120 C 1220 20, 1340 160, 1460 95" fill="none" stroke="#06b6d4" stroke-width="3" stroke-linecap="round" opacity="0.7" filter="url(#home2cGlow)" class="tk-home-beam" style="animation-delay:-0.8s;" />
        <path d="M 480 280 C 760 320, 960 190, 1180 155 C 1300 135, 1390 195, 1460 165" fill="none" stroke="#f96322" stroke-width="2.4" stroke-linecap="round" opacity="0.78" filter="url(#home2cGlow)" class="tk-home-beam-slow" style="animation-delay:-2.5s;" />
      </svg>
      <div class="relative z-10 mx-auto max-w-[1280px] px-4 sm:px-8">
        <div class="grid items-center gap-8 lg:grid-cols-12">
          <div class="lg:col-span-7">
            <p class="inline-flex items-center gap-2 text-xs font-bold uppercase tracking-[0.14em]" style="color: #00787f;">
              <span class="h-2 w-2 rounded-full" style="background-color: #f96322;"></span>
              MODEL GATEWAY · GLOBAL FLAGSHIP
            </p>
            <h1 class="mt-4 text-4xl font-extrabold leading-[1.12] tracking-tight sm:text-5xl lg:text-[54px]" style="color: #0f1f26;">
              One unified key for<br />
              <span class="italic font-semibold" style="color: #00848b; font-family: Georgia, serif;">every full-power AI model.</span>
            </h1>
            <p class="mt-4 max-w-xl text-sm leading-7 sm:text-base" style="color: #425c68;">
              {{ siteName }} connects global teams to leading chat, reasoning, image, audio, and video models through native OpenAI &amp; Anthropic protocols with transparent pay-as-you-go pricing.
            </p>
          </div>

          <!-- Geometric Robin Bird Vector Artwork + Floating Glass Badges -->
          <div class="relative hidden h-56 lg:col-span-5 lg:block">
            <div class="absolute left-0 top-3 rounded-2xl border bg-white/92 px-4 py-2.5 shadow-sm backdrop-blur-sm" style="border-color: #d6eaee;">
              <p class="text-[11px] text-[#55707d]">Protocol Fidelity</p>
              <p class="text-sm font-bold" style="color: #00848b;">100% Native API</p>
            </div>
            <div class="absolute bottom-6 left-12 rounded-2xl border bg-white/92 px-4 py-2.5 shadow-sm backdrop-blur-sm" style="border-color: #d6eaee;">
              <p class="text-[11px] text-[#55707d]">Unified Catalog</p>
              <p class="text-sm font-bold" style="color: #0284c7;">Text · Vision · Video</p>
            </div>
            <div class="absolute right-0 top-0 z-10 rounded-2xl border bg-white/95 px-4 py-2.5 shadow-md" style="border-color: #f9d9c8;">
              <p class="text-[11px] text-[#55707d]">Prompt Caching</p>
              <p class="text-sm font-extrabold" style="color: #d94e14;">Up to 90% Saved</p>
            </div>
            <!-- Minimal Geometric Sky Robin SVG -->
            <svg viewBox="0 0 260 220" class="absolute right-10 top-6 h-48 w-56" aria-hidden="true">
              <circle cx="150" cy="110" r="82" fill="#e0f4f7" opacity="0.6" />
              <path d="M90 120 Q125 65 182 88 L208 82 L190 104 Q188 152 132 162 Q102 164 90 120 Z" fill="#0ea5b7" />
              <path d="M126 112 Q158 108 180 130 Q158 160 122 156 Q106 140 126 112 Z" fill="#ffffff" />
              <path d="M132 114 Q160 112 172 126 Q155 138 134 134 Z" fill="#f96322" />
              <path d="M92 120 L58 152 L106 142 Z" fill="#007076" />
              <circle cx="174" cy="96" r="4" fill="#0f1f26" />
              <circle cx="212" cy="70" r="4" fill="#f96322" />
            </svg>
          </div>
        </div>

        <!-- Integrated Full-Width Search & Quick-Filter Capsule -->
        <div class="mt-8 flex flex-col gap-3 rounded-2xl border bg-white p-2.5 shadow-lg shadow-cyan-900/5 md:flex-row md:items-center" style="border-color: #d4e8ec;">
          <div class="flex min-w-0 flex-1 items-center gap-2.5 px-3 py-1.5">
            <Icon name="search" size="sm" class="shrink-0 text-[#607b87]" />
            <input
              v-model="searchDraft"
              type="text"
              placeholder="Search models, capabilities, or your next idea..."
              class="w-full min-w-0 bg-transparent text-sm text-[#0f1f26] outline-none placeholder:text-[#7c96a2]"
              @keyup.enter="goSearchModels"
            />
          </div>
          <div class="flex flex-wrap items-center gap-1.5 px-2 md:px-0">
            <button
              v-for="chip in ['All Flagships', 'Low Latency', 'Deep Reasoning', '1M Context']"
              :key="chip"
              type="button"
              class="rounded-full px-3 py-1.5 text-xs font-semibold transition"
              :style="activeChip === chip ? 'background-color: #00848b; color: #fff;' : 'background-color: #eff7f9; color: #36505c;'"
              @click="activeChip = chip"
            >
              {{ chip }}
            </button>
            <button
              type="button"
              class="rounded-xl px-5 py-2 text-xs font-bold text-white shadow-sm transition hover:opacity-95"
              style="background: linear-gradient(135deg, #00848b, #0284c7);"
              @click="goSearchModels"
            >
              Explore →
            </button>
          </div>
        </div>
      </div>
    </section>

    <!-- 8:4 Asymmetric Curated Talent + Connection Passport -->
    <main class="mx-auto max-w-[1280px] px-4 py-12 sm:px-8">
      <div class="mb-6 flex flex-wrap items-end justify-between gap-2">
        <div>
          <p class="font-mono text-xs font-bold uppercase tracking-[0.14em]" style="color: #00848b;">CURATED TALENT · TOP MODELS</p>
          <h2 class="mt-1 text-2xl font-bold tracking-tight" style="color: #0f1f26;">Models you can trust / Clear live pricing</h2>
        </div>
        <router-link to="/models" class="inline-flex items-center gap-1 text-xs font-bold hover:underline" style="color: #00848b;">
          View full catalog →
        </router-link>
      </div>

      <div class="grid gap-5 lg:grid-cols-12">
        <!-- Left 8-col 2x2 Coral-Price Cards -->
        <div class="grid gap-4 sm:grid-cols-2 lg:col-span-8">
          <router-link
            v-for="m in robinModels"
            :key="m.id"
            to="/models"
            class="flex flex-col justify-between rounded-2xl border bg-white p-5 transition-all hover:-translate-y-0.5 hover:shadow-md"
            style="border-color: #dcecef;"
          >
            <div>
              <div class="flex items-start justify-between gap-3">
                <div class="min-w-0">
                  <p class="truncate text-base font-bold" style="color: #0f1f26;">{{ m.id }}</p>
                  <p class="text-xs" style="color: #5b7783;">{{ m.vendor }}</p>
                </div>
                <div class="shrink-0 text-right">
                  <p class="font-mono text-xl font-extrabold" style="color: #d94e14;">{{ m.price }}</p>
                  <p class="text-[10px]" style="color: #7b939e;">/ 1M tokens</p>
                </div>
              </div>
              <p class="mt-3 text-xs leading-5" style="color: #46606b;">{{ m.desc }}</p>
              <div class="mt-3 flex flex-wrap gap-1.5">
                <span v-for="tag in m.tags" :key="tag" class="rounded-md px-2 py-0.5 text-[11px] font-medium" style="background-color: #edf7f9; color: #006f75;">{{ tag }}</span>
              </div>
            </div>
            <div class="mt-4 flex items-center justify-between border-t pt-3 text-[11px]" style="border-color: #eff6f8; color: #5b7783;">
              <span class="font-semibold" style="color: #00848b;">● Official Endpoint</span>
              <span class="font-mono">{{ m.ctx }}</span>
            </div>
          </router-link>
        </div>

        <!-- Right 4-col Vertical Connection Passport (NO raw https://api. URL on public /home!) -->
        <aside
          class="flex flex-col justify-between rounded-2xl border bg-white p-6 lg:col-span-4"
          style="border-color: #cfe7eb; box-shadow: 0 12px 32px rgba(0, 132, 139, 0.08);"
        >
          <div>
            <div class="flex items-center justify-between gap-2">
              <p class="font-mono text-[11px] font-bold uppercase tracking-[0.12em]" style="color: #00848b;">MY WORKSPACE</p>
              <span class="rounded-full px-2.5 py-0.5 text-[11px] font-semibold" style="background-color: #fff1ea; color: #d94e14;">Creator Ready</span>
            </div>
            <h3 class="mt-1.5 text-xl font-bold" style="color: #0f1f26;">Connection Passport</h3>

            <div class="my-5 flex items-center gap-4">
              <svg viewBox="0 0 92 92" class="h-20 w-20 shrink-0" aria-hidden="true">
                <circle cx="46" cy="46" r="36" fill="none" stroke="#e4f2f4" stroke-width="8" />
                <circle cx="46" cy="46" r="36" fill="none" stroke="#00848b" stroke-width="8" stroke-linecap="round"
                  stroke-dasharray="198 226" transform="rotate(-90 46 46)" />
                <text x="46" y="51" text-anchor="middle" font-size="16" font-weight="800" fill="#0f1f26">99.9%</text>
              </svg>
              <div>
                <p class="text-sm font-bold" style="color: #0f1f26;">All routes healthy</p>
                <p class="mt-0.5 text-xs leading-5" style="color: #526e79;">Sign in to mint your private API key &amp; copy ready-to-run SDK snippets.</p>
              </div>
            </div>

            <div class="space-y-2 rounded-xl border p-3.5 text-xs" style="border-color: #dcecef; background-color: #f4fafb;">
              <div class="flex items-center justify-between">
                <span style="color: #526e79;">OpenAI SDK</span>
                <span class="font-semibold" style="color: #007076;">Native</span>
              </div>
              <div class="flex items-center justify-between">
                <span style="color: #526e79;">Anthropic SDK</span>
                <span class="font-semibold" style="color: #007076;">Native</span>
              </div>
              <div class="flex items-center justify-between">
                <span style="color: #526e79;">Claude Code / Cursor</span>
                <span class="font-semibold" style="color: #007076;">Supported</span>
              </div>
              <div class="flex items-center justify-between border-t pt-2" style="border-color: #dcecef;">
                <span style="color: #526e79;">Endpoint &amp; Key</span>
                <span class="font-semibold" style="color: #d94e14;">Inside Console</span>
              </div>
            </div>
          </div>

          <router-link
            :to="isAuthenticated ? dashboardPath : '/register'"
            class="mt-6 inline-flex w-full items-center justify-center rounded-xl px-4 py-2.5 text-xs font-bold text-white shadow-sm transition hover:opacity-95"
            style="background: linear-gradient(135deg, #00848b, #0284c7);"
          >
            {{ isAuthenticated ? 'Open Connection Passport →' : 'Start Free & Get Key ↗' }}
          </router-link>
        </aside>
      </div>
    </main>

    <footer class="border-t py-6 text-xs" style="border-color: #dcecef; color: #5b7783;">
      <div class="mx-auto flex max-w-[1280px] flex-wrap items-center justify-between gap-2 px-4 sm:px-8">
        <span>&copy; {{ currentYear }} {{ siteName }} · Global Unified Model Gateway</span>
        <div class="flex items-center gap-4">
          <router-link to="/models" class="hover:underline">Models</router-link>
          <router-link to="/quickstart" class="hover:underline">Docs</router-link>
          <router-link to="/login" class="hover:underline">Sign in</router-link>
        </div>
      </div>
    </footer>
  </div>

  <!-- ===================================================================== -->
  <!-- 3C — CN ENTERPRISE: 蔚蓝礼宾台 × 云智蔚蓝 (Cloudwise × Riviera 05)     -->
  <!-- Pure #ffffff cards on #f4f7fd ice-pearl + Deep Sapphire Hero Stage     -->
  <!-- ===================================================================== -->
  <div
    v-else
    class="min-h-screen overflow-x-clip"
    data-home-profile="cn-enterprise"
    data-tk-home-variant="c"
    style="background-color: #f4f7fd; color: #0c1b3a;"
  >
    <!-- Crisp Pure-White Executive Header -->
    <header class="sticky top-0 z-30 border-b bg-white/95 backdrop-blur-md" style="border-color: #d7e3f6; box-shadow: 0 4px 18px rgba(13, 38, 92, 0.04);">
      <div class="mx-auto flex h-16 max-w-[1280px] items-center justify-between gap-4 px-4 sm:px-8">
        <div class="flex min-w-0 items-center gap-3">
          <span class="flex h-8 w-8 shrink-0 items-center justify-center overflow-hidden rounded-lg border p-0.5" style="border-color: #c7d7f4; background: #eff5ff;">
            <img :src="siteLogo" :alt="cnBrand" class="h-full w-full object-contain" />
          </span>
          <div class="min-w-0">
            <span class="block truncate text-xs font-bold uppercase tracking-[0.14em]" style="color: #0c1b3a;">{{ cnBrand }}</span>
            <span class="hidden text-[10px] tracking-[0.1em] sm:block" style="color: #475b7c;">RIVIERA ENTERPRISE GATEWAY</span>
          </div>
        </div>

        <div class="flex shrink-0 items-center gap-3 sm:gap-5">
          <router-link to="/models" class="hidden text-xs font-semibold hover:text-[#1d4ed8] sm:inline" style="color: #334155;">模型名录</router-link>
          <router-link to="/quickstart" class="hidden text-xs font-semibold hover:text-[#1d4ed8] md:inline" style="color: #334155;">接入规范</router-link>
          <span class="hidden items-center gap-1.5 rounded-full border px-2.5 py-1 font-mono text-[11px] font-semibold sm:inline-flex" style="border-color: #bfdbfe; background-color: #eff6ff; color: #1d4ed8;">
            <span class="h-1.5 w-1.5 rounded-full bg-[#10b981]"></span>
            SLA 99.98%
          </span>
          <router-link
            :to="isAuthenticated ? dashboardPath : '/login'"
            class="inline-flex items-center rounded-lg px-4 py-2 text-xs font-bold text-white shadow-sm transition hover:opacity-95"
            style="background: linear-gradient(115deg, #0b2254 0%, #1d4ed8 100%);"
          >
            {{ isAuthenticated ? '进入控制台 →' : '登录控制台 →' }}
          </router-link>
        </div>
      </div>
    </header>

    <!-- Cloudwise-Inspired Deep Royal Sapphire Hero Stage + Animated Light Beams -->
    <section
      class="relative overflow-hidden py-12 text-white lg:py-16"
      style="background: linear-gradient(118deg, #07183c 0%, #0e2f73 54%, #1d4ed8 100%);"
    >
      <svg
        viewBox="0 0 1440 460"
        preserveAspectRatio="xMidYMid slice"
        class="pointer-events-none absolute inset-0 h-full w-full"
        aria-hidden="true"
      >
        <defs>
          <filter id="home3cGlow" x="-30%" y="-30%" width="160%" height="160%">
            <feGaussianBlur stdDeviation="3" result="b" />
            <feMerge><feMergeNode in="b" /><feMergeNode in="SourceGraphic" /></feMerge>
          </filter>
        </defs>
        <!-- Concentric Radar Rings -->
        <circle cx="1160" cy="230" r="240" fill="none" stroke="rgba(147,197,253,0.12)" stroke-width="1" />
        <circle cx="1160" cy="230" r="170" fill="none" stroke="rgba(147,197,253,0.18)" stroke-width="1" stroke-dasharray="4 7" />
        <circle cx="1160" cy="230" r="98" fill="none" stroke="rgba(251,191,36,0.22)" stroke-width="1.2" />
        <!-- Flowing S-Curve Light-Beam Streaks -->
        <path d="M -30 390 C 310 90, 680 430, 1080 140 C 1240 28, 1360 170, 1480 90" fill="none" stroke="rgba(56,189,248,0.22)" stroke-width="1.5" />
        <path d="M -30 390 C 310 90, 680 430, 1080 140 C 1240 28, 1360 170, 1480 90" fill="none" stroke="#38bdf8" stroke-width="3" stroke-linecap="round" filter="url(#home3cGlow)" class="tk-home-beam" style="animation-delay:-1.3s;" />
        <path d="M -30 140 C 360 410, 740 40, 1120 310 C 1280 410, 1380 240, 1480 280" fill="none" stroke="rgba(251,191,36,0.18)" stroke-width="1.4" />
        <path d="M -30 140 C 360 410, 740 40, 1120 310 C 1280 410, 1380 240, 1480 280" fill="none" stroke="#fbbf24" stroke-width="2.4" stroke-linecap="round" filter="url(#home3cGlow)" class="tk-home-beam-slow" style="animation-delay:-3.1s;" />
      </svg>

      <div class="relative z-10 mx-auto max-w-[1280px] px-4 sm:px-8">
        <div class="grid items-center gap-10 lg:grid-cols-12">
          <div class="lg:col-span-6">
            <span class="inline-flex items-center gap-2 rounded-full border border-amber-300/45 bg-amber-400/15 px-3 py-1 font-mono text-[10.5px] font-bold uppercase tracking-[0.14em] text-amber-200">
              <span class="h-1.5 w-1.5 rounded-full bg-emerald-400"></span>
              ENTERPRISE UNIFIED MODEL GATEWAY
            </span>
            <h1 class="mt-5 text-4xl font-extrabold leading-[1.16] tracking-tight text-white sm:text-5xl lg:text-[52px]">
              算力之美，<br />
              在于毫厘不差的<br />
              <span class="text-amber-300">真实。</span>
            </h1>
            <p class="mt-5 max-w-md text-sm leading-7 text-blue-100/90">
              统一调度主流国产与前沿大模型，通过零妥协的原厂协议语义、分级配额管控与实时可观测审计，让企业算力基础设施清晰可控。
            </p>

            <div class="mt-7 flex flex-wrap items-center gap-3">
              <router-link
                to="/models"
                class="inline-flex items-center rounded-lg px-5 py-2.5 text-xs font-bold shadow-lg transition hover:opacity-95"
                style="background-color: #f59e0b; color: #07183c;"
              >
                浏览模型名录 →
              </router-link>
              <router-link
                to="/quickstart"
                class="inline-flex items-center rounded-lg border border-white/35 bg-white/10 px-5 py-2.5 text-xs font-semibold text-white backdrop-blur-sm transition hover:bg-white/20"
              >
                接入协议说明
              </router-link>
            </div>

            <div class="mt-9 grid max-w-md grid-cols-3 border-t border-white/20 pt-5">
              <div>
                <p class="font-mono text-2xl font-bold tabular-nums text-amber-300">6 类</p>
                <p class="mt-0.5 text-[11px] text-blue-200/85">统一计费模态</p>
              </div>
              <div class="border-l border-white/20 pl-4">
                <p class="font-mono text-2xl font-bold tabular-nums text-white">逐请求</p>
                <p class="mt-0.5 text-[11px] text-blue-200/85">计量与审计粒度</p>
              </div>
              <div class="border-l border-white/20 pl-4">
                <p class="font-mono text-2xl font-bold tabular-nums text-sky-300">多池</p>
                <p class="mt-0.5 text-[11px] text-blue-200/85">自动兜底调度</p>
              </div>
            </div>
          </div>

          <!-- Cloudwise-Style Pure-White Floating Executive Telemetry Card -->
          <div class="lg:col-span-6">
            <div class="rounded-2xl border border-white/80 bg-white p-6 text-[#0c1b3a] shadow-[0_28px_70px_rgba(4,12,32,0.38)] sm:p-7">
              <div class="flex items-center justify-between border-b border-[#e2eaf8] pb-3 font-mono text-[11px] uppercase tracking-[0.12em] text-[#475b7c]">
                <span class="inline-flex items-center gap-1.5 font-bold text-[#0c1b3a]">
                  <span class="h-2 w-2 rounded-full bg-[#10b981]"></span>
                  COMPUTE TELEMETRY / LIVE
                </span>
                <span class="rounded bg-[#e8f0fe] px-2 py-0.5 font-bold text-[#1d4ed8]">SAPPHIRE SLA</span>
              </div>

              <!-- Dual-Ribbon Sapphire & Gold Wave Chart -->
              <div class="relative my-4 overflow-hidden rounded-xl border border-[#d7e3f6] bg-[#f6f9ff] p-4">
                <svg viewBox="0 0 560 180" class="h-auto w-full" aria-hidden="true">
                  <g stroke="#e2eaf8" stroke-width="1">
                    <line x1="0" y1="45" x2="560" y2="45" />
                    <line x1="0" y1="90" x2="560" y2="90" />
                    <line x1="0" y1="135" x2="560" y2="135" />
                  </g>
                  <path d="M 10 128 C 120 18, 195 22, 280 90 C 365 158, 440 160, 550 54"
                    fill="none" stroke="#1d4ed8" stroke-width="4.5" stroke-linecap="round" />
                  <path d="M 10 62 C 120 162, 195 160, 280 90 C 365 20, 440 22, 550 126"
                    fill="none" stroke="#f59e0b" stroke-width="4" stroke-linecap="round" />
                  <path d="M 10 128 C 120 18, 195 22, 280 90 C 365 158, 440 160, 550 54"
                    fill="none" stroke="#ffffff" stroke-width="2.5" stroke-linecap="round" class="tk-home-beam" style="animation-delay:-1.7s;" />
                  <circle cx="152" cy="54" r="5" fill="#1d4ed8" />
                  <circle cx="408" cy="126" r="5" fill="#f59e0b" />
                  <rect x="18" y="14" width="166" height="36" rx="6" fill="#ffffff" stroke="#d7e3f6" />
                  <text x="28" y="29" font-size="10" font-weight="700" fill="#0c1b3a">ENTERPRISE GATEWAY</text>
                  <text x="28" y="42" font-size="9" fill="#475b7c">NATIVE PROTOCOL SEMANTICS</text>
                  <rect x="376" y="128" width="166" height="36" rx="6" fill="#ffffff" stroke="#d7e3f6" />
                  <text x="386" y="143" font-size="10" font-weight="700" fill="#0c1b3a">PROMPT CACHE</text>
                  <text x="386" y="156" font-size="9" fill="#1d4ed8">OBSERVABLE TELEMETRY</text>
                </svg>
              </div>

              <!-- SandBase-style 24-cell Sapphire/Emerald Uptime Strip -->
              <div class="mb-3">
                <div class="mb-1.5 flex items-center justify-between text-[11px]">
                  <span class="font-semibold text-[#334155]">近 24 小时多池调度健康带</span>
                  <span class="font-mono font-bold text-[#059669]">24 / 24 正常</span>
                </div>
                <div class="grid gap-1" style="grid-template-columns: repeat(24, minmax(0, 1fr));">
                  <span v-for="n in 24" :key="n" class="h-2.5 rounded-[2px]" :style="n === 17 ? 'background:#f59e0b;' : 'background:#10b981;'" />
                </div>
              </div>

              <div class="flex items-center justify-between gap-2 border-t border-[#e2eaf8] pt-3">
                <div>
                  <p class="text-xs font-bold text-[#0c1b3a]">全链路协议语义与缓存命中可视化</p>
                  <p class="mt-0.5 font-mono text-[10.5px] text-[#475b7c]">OPENAI · ANTHROPIC · GEMINI</p>
                </div>
                <span class="rounded-full border border-[#bfdbfe] bg-[#eff6ff] px-2.5 py-1 font-mono text-[10.5px] font-bold text-[#1d4ed8]">● READY</span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </section>

    <!-- Pure-White Riviera Flagship Model Directory Rows -->
    <main class="mx-auto max-w-[1280px] px-4 pb-16 pt-12 sm:px-8">
      <section>
        <div class="mb-6 flex flex-wrap items-end justify-between gap-2">
          <div>
            <p class="font-mono text-[11px] font-bold uppercase tracking-[0.16em] text-[#d97706]">CURATED FLAGSHIP INDEX / 2026</p>
            <h2 class="mt-1 text-2xl font-bold tracking-tight text-[#0c1b3a] sm:text-3xl">
              主力旗舰模型，官方直连对齐。
            </h2>
          </div>
          <p class="text-xs text-[#475b7c]">按真实研发厂商与计费模态分类，登录控制台获取专属凭证。</p>
        </div>

        <div class="overflow-hidden rounded-xl border border-[#d7e3f6] bg-white shadow-[0_10px_28px_rgba(13,38,92,0.05)] divide-y divide-[#e2eaf8]">
          <router-link
            v-for="(item, idx) in exhibitionRows"
            :key="item.name"
            to="/models"
            class="group grid grid-cols-12 items-center gap-4 px-5 py-4 transition-colors hover:bg-[#f6f9ff]"
          >
            <span class="col-span-2 font-mono text-lg font-bold sm:col-span-1" style="color: #1d4ed8;">
              0{{ idx + 1 }}
            </span>
            <div class="col-span-10 sm:col-span-4">
              <p class="font-mono text-sm font-bold text-[#0c1b3a]">{{ item.name }}</p>
              <p class="mt-0.5 text-xs text-[#475b7c]">{{ item.note }}</p>
            </div>
            <div class="hidden sm:col-span-4 sm:block">
              <div class="mb-1 flex items-center justify-between text-[11px] text-[#475b7c]">
                <span>{{ item.capability }}</span>
                <span class="font-mono font-semibold text-[#1d4ed8]">{{ item.vendor }}</span>
              </div>
              <div class="h-1.5 w-full overflow-hidden rounded-full bg-[#e8f0fe]">
                <div class="h-full rounded-full" :style="`width: ${item.bar}%; background: ${idx % 2 === 0 ? 'linear-gradient(90deg, #1d4ed8, #0ea5e9)' : 'linear-gradient(90deg, #f59e0b, #fb923c)'};`"></div>
              </div>
            </div>
            <div class="col-span-9 sm:col-span-2 sm:text-right">
              <p class="font-mono text-base font-bold tabular-nums text-[#0c1b3a]">{{ item.price }}</p>
              <p class="font-mono text-[10px] uppercase text-[#64748b]">{{ item.unit }}</p>
            </div>
            <div class="col-span-3 flex justify-end sm:col-span-1">
              <span class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-[#c7d7f4] bg-[#eff5ff] text-xs font-bold text-[#1d4ed8] transition-colors group-hover:bg-[#1d4ed8] group-hover:text-white">
                →
              </span>
            </div>
          </router-link>
        </div>
      </section>
    </main>

    <footer class="border-t bg-white py-6 text-xs" style="border-color: #d7e3f6; color: #475b7c;">
      <div class="mx-auto flex max-w-[1280px] flex-wrap items-center justify-between gap-2 px-4 sm:px-8">
        <span>&copy; {{ currentYear }} {{ cnBrand }} · 企业级大模型统一网关</span>
        <div class="flex items-center gap-4">
          <router-link to="/models" class="hover:text-[#1d4ed8]">模型目录</router-link>
          <router-link to="/quickstart" class="hover:text-[#1d4ed8]">接入指南</router-link>
          <router-link to="/login" class="hover:text-[#1d4ed8]">登录控制台</router-link>
        </div>
      </div>
    </footer>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRouter } from 'vue-router'
import Icon from '@/components/icons/Icon.vue'
import { CN_GATEWAY_BRAND, type HomepageProfile } from '@/features/home/marketProfile.tk'
import { useHomeShell } from '@/features/home/useHomeShell.tk'

defineProps<{
  profile: HomepageProfile
}>()

const router = useRouter()
const { currentYear, dashboardPath, isAuthenticated, siteLogo, siteName } = useHomeShell()
const cnBrand = CN_GATEWAY_BRAND

// 1C interactive scenario state
const activeScenario = ref('arch')
const activeTool = ref('Claude Code')
const bentoScenarios = [
  { id: 'explore', label: '我想探索', model: 'claude-sonnet-4-5' },
  { id: 'arch', label: '我要写复杂后端架构 ↗', model: 'claude-opus-4-5' },
  { id: 'long', label: '长文本研究', model: 'gemini-2.5-pro' },
  { id: 'vision', label: '视觉创作', model: 'gpt-image-1' },
]
const activeScenarioObj = computed(
  () => bentoScenarios.find((s) => s.id === activeScenario.value) ?? bentoScenarios[1],
)

const atelierPersonas = [
  {
    art: 'prism',
    role: 'THE ARCHITECT · 旗舰推理',
    model: 'claude-opus-4-5',
    vendor: 'Anthropic',
    badge: '榜首推荐',
    price: '$15.00',
    desc: '复杂后端、系统架构设计与长周期重构，像一位冷静敏锐的首席架构师。',
    soft: '#efeafe',
    badgeBorder: '#d8cdf9',
    ink: '#4a2cd9',
  },
  {
    art: 'orbit',
    role: 'THE ORBITER · 全能协作',
    model: 'gpt-5',
    vendor: 'OpenAI',
    badge: '高并发稳定',
    price: '$1.25',
    desc: '代码、分析与日常智能体编排的平衡派，响应迅速且结构化输出稳定。',
    soft: '#fff7e6',
    badgeBorder: '#fde1ad',
    ink: '#b45309',
  },
  {
    art: 'wave',
    role: 'THE HORIZON · 百万长文',
    model: 'gemini-2.5-pro',
    vendor: 'Google',
    badge: '1M 上下文',
    price: '$1.25',
    desc: '整仓代码理解、多模态文档研读与深度表达，从容应对超长上下文任务。',
    soft: '#fff1f3',
    badgeBorder: '#fecdd3',
    ink: '#be123c',
  },
] as const

// 2C search & models
const searchDraft = ref('')
const activeChip = ref('All Flagships')
function goSearchModels() {
  void router.push({ path: '/models', query: searchDraft.value.trim() ? { q: searchDraft.value.trim() } : undefined })
}
const robinModels = [
  { id: 'claude-sonnet-4-5', vendor: 'Anthropic · Claude family', price: '$3.00', desc: 'Crisp coding, reliable tool calling, and high prompt cache reuse for daily workflows.', tags: ['Coding', 'Prompt Cache'], ctx: '200K ctx' },
  { id: 'gpt-5', vendor: 'OpenAI · Flagship reasoning', price: '$1.25', desc: 'Balanced speed and deep reasoning for agentic apps and structured extraction.', tags: ['Tools', 'Reasoning'], ctx: '400K ctx' },
  { id: 'qwen3-max', vendor: 'Qwen · Enterprise flagship', price: '$0.80', desc: 'Strong bilingual reasoning and tiered long-context cost control out of the box.', tags: ['Bilingual', 'Tiered Pricing'], ctx: '256K ctx' },
  { id: 'deepseek-r1', vendor: 'DeepSeek · Open reasoning', price: '$0.55', desc: 'High-efficiency chain-of-thought math, code verification, and analytical synthesis.', tags: ['Thinking', 'Cost Effective'], ctx: '128K ctx' },
] as const

// 3C exhibition rows (real vendors only)
const exhibitionRows = [
  { name: 'qwen3-max', note: '深思熟虑的双语多模态主力模型', capability: '对话 / 深度思考 / 工具调用', vendor: 'Qwen', bar: 96, price: '$0.80 / 1M', unit: 'INPUT TOKENS' },
  { name: 'deepseek-r1', note: '逻辑推演与复杂代码验证的冷静高手', capability: '深度推理 / 代码生成', vendor: 'DeepSeek', bar: 92, price: '$0.55 / 1M', unit: 'INPUT TOKENS' },
  { name: 'glm-4.6', note: '长文档协同与业务工作流稳健底座', capability: '工具调用 / 深度思考', vendor: 'Zhipu', bar: 89, price: '$0.60 / 1M', unit: 'INPUT TOKENS' },
  { name: 'kimi-k2', note: '超长上下文理解与资料研判拍档', capability: '长文检索 / 工具调用', vendor: 'Moonshot', bar: 86, price: '$0.60 / 1M', unit: 'INPUT TOKENS' },
  { name: 'minimax-m2', note: '轻快多模态与高性价比批量推理', capability: '对话 / 视觉 / 工具', vendor: 'MiniMax', bar: 83, price: '$0.30 / 1M', unit: 'INPUT TOKENS' },
  { name: 'seedance-video-pro', note: '面向创作团队的多档分辨率视频生成引擎', capability: '视频生成 / 720p · 1080p', vendor: 'VolcEngine', bar: 78, price: '$0.12 / s', unit: 'VIDEO OUTPUT' },
] as const
</script>

<style scoped>
@keyframes tkHomeBeamGlide {
  0% { stroke-dashoffset: 720; }
  100% { stroke-dashoffset: 0; }
}
.tk-home-beam {
  stroke-dasharray: 120 600;
  animation: tkHomeBeamGlide 5.2s linear infinite;
}
.tk-home-beam-slow {
  stroke-dasharray: 140 580;
  animation: tkHomeBeamGlide 7.0s linear infinite;
}
@media (prefers-reduced-motion: reduce) {
  .tk-home-beam,
  .tk-home-beam-slow {
    animation: none;
    stroke-dashoffset: 250;
  }
}
</style>
