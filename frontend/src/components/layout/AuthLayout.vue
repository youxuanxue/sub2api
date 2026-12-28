<template>
  <div
    class="tk-auth-bg relative w-full overflow-x-clip"
    :class="[
      `tk-auth-skin-${skinId}`,
      `tk-auth-var-${variant}`,
      variant === 'c' && (skinId === '02' || skinId === '03')
        ? 'min-h-screen p-0'
        : variant === 'c'
          ? 'min-h-screen p-0'
          : 'flex min-h-screen items-center justify-center px-4 py-8 sm:px-6 lg:p-0',
    ]"
  >
    <!-- Background Decoration (hidden on full-bleed Variant C 02/03) -->
    <div v-if="!(variant === 'c' && (skinId === '02' || skinId === '03'))" class="pointer-events-none absolute inset-0 overflow-hidden">
      <div class="tk-auth-orb absolute -right-40 -top-40 h-80 w-80 rounded-full bg-primary-400/20 blur-3xl"></div>
      <div class="tk-auth-orb absolute -bottom-40 -left-40 h-80 w-80 rounded-full bg-primary-500/15 blur-3xl"></div>
      <div class="tk-auth-grid absolute inset-0 bg-[size:64px_64px]"></div>
    </div>

    <!-- Variant C: 3 Completely Non-Mirrored, Orthogonal Auth Architectures -->
    <template v-if="variant === 'c'">
      <!-- 3C · GalaxyWave (03): Top-Down Full-Width Royal Sapphire Constellation Banner + Overlapping Gold-Ruled § 01 Credential Desk (ZERO left-right split!) -->
      <div v-if="skinId === '03'" class="tk-auth-vc-03 relative z-10 flex min-h-screen w-full flex-col" style="background-color: #f4f7fd;">
        <header
          class="relative w-full overflow-hidden pb-24 pt-4 text-white"
          style="background: radial-gradient(circle at 50% 25%, #1a49a8 0%, #091d4a 62%, #05102b 100%);"
        >
          <!-- Animated Full-Width Cloudwise Neural Constellation Mesh -->
          <svg viewBox="0 0 1440 300" preserveAspectRatio="xMidYMid slice" class="pointer-events-none absolute inset-0 h-full w-full opacity-85" aria-hidden="true">
            <defs>
              <filter id="cwGlowTop" x="-40%" y="-40%" width="180%" height="180%">
                <feGaussianBlur stdDeviation="3" result="blur" />
                <feMerge><feMergeNode in="blur" /><feMergeNode in="SourceGraphic" /></feMerge>
              </filter>
            </defs>
            <g stroke="rgba(125,211,252,0.16)" stroke-width="1" fill="none">
              <polyline points="0,190 180,110 390,155 590,65 840,120 1070,60 1280,145 1440,95" />
              <polyline points="60,260 280,210 510,255 760,185 980,245 1210,190 1440,235" />
              <line x1="180" y1="110" x2="280" y2="210" />
              <line x1="390" y1="155" x2="510" y2="255" />
              <line x1="590" y1="65" x2="760" y2="185" />
              <line x1="840" y1="120" x2="980" y2="245" />
              <line x1="1070" y1="60" x2="1210" y2="190" />
            </g>
            <path d="M 0 195 Q 320 85 720 145 T 1440 105" fill="none" stroke="rgba(56,189,248,0.22)" stroke-width="1.5" />
            <path d="M 0 195 Q 320 85 720 145 T 1440 105" fill="none" stroke="#38bdf8" stroke-width="2.4" stroke-linecap="round" filter="url(#cwGlowTop)" class="tk-beam-glide" style="animation-delay:-1.2s;" />
            <path d="M 0 245 Q 420 155 880 215 T 1440 175" fill="none" stroke="rgba(251,191,36,0.2)" stroke-width="1.4" />
            <path d="M 0 245 Q 420 155 880 215 T 1440 175" fill="none" stroke="#fbbf24" stroke-width="2.2" stroke-linecap="round" filter="url(#cwGlowTop)" class="tk-beam-glide-slow" style="animation-delay:-2.5s;" />
            <g fill="#7dd3fc" filter="url(#cwGlowTop)">
              <circle cx="180" cy="110" r="3" />
              <circle cx="390" cy="155" r="3.5" fill="#fbbf24" />
              <circle cx="590" cy="65" r="3" />
              <circle cx="840" cy="120" r="4" fill="#38bdf8" />
              <circle cx="1070" cy="60" r="3.5" fill="#fbbf24" />
              <circle cx="1280" cy="145" r="3" />
              <circle cx="280" cy="210" r="2.5" />
              <circle cx="760" cy="185" r="3.5" />
              <circle cx="1210" cy="190" r="2.5" fill="#fbbf24" />
            </g>
          </svg>

          <!-- Top Enterprise Navigation Bar -->
          <div class="relative z-10 mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 px-6">
            <router-link to="/home" class="flex items-center gap-3">
              <span class="flex h-9 w-9 items-center justify-center rounded-md border border-amber-300/60 bg-white/95 p-1 shadow">
                <img v-if="settingsLoaded" :src="siteLogo" alt="Logo" class="h-full w-full object-contain" />
              </span>
              <div class="leading-tight">
                <p class="text-sm font-bold tracking-wide text-white">{{ siteName }}</p>
                <p class="text-[10.5px] tracking-[0.08em] text-sky-200/85">企业级大模型统一算力底座</p>
              </div>
            </router-link>
            <nav class="flex flex-wrap items-center gap-2 text-xs">
              <span class="inline-flex items-center gap-1.5 rounded-[3px] border border-emerald-400/35 bg-emerald-500/15 px-2.5 py-1 font-mono text-[11px] text-emerald-200">
                <span class="h-1.5 w-1.5 rounded-full bg-emerald-400"></span>
                节点状态：99.98% 在线
              </span>
              <router-link to="/models" class="rounded-[3px] border border-white/20 bg-white/10 px-3 py-1 text-blue-50 transition hover:bg-white/20">模型目录</router-link>
              <router-link to="/quickstart" class="rounded-[3px] border border-white/20 bg-white/10 px-3 py-1 text-blue-50 transition hover:bg-white/20">接入规范</router-link>
              <router-link to="/home" class="rounded-[3px] border border-amber-300/45 bg-amber-400/15 px-3 py-1 font-medium text-amber-200 transition hover:bg-amber-400/25">返回首页</router-link>
            </nav>
          </div>

          <!-- Centered Hero Title -->
          <div class="relative z-10 mx-auto mt-6 max-w-3xl px-6 text-center">
            <span class="inline-flex items-center gap-1.5 rounded-[3px] border border-amber-300/45 bg-amber-400/15 px-3 py-1 text-[11px] font-semibold tracking-wider text-amber-200">
              § 统一身份认证与访问控制中心
            </span>
            <h2 class="mt-3 text-2xl font-bold tracking-tight text-white sm:text-3xl">
              算力之美，在于毫厘不差的<span class="text-amber-300">真实。</span>
            </h2>
            <p class="mt-2 text-xs tracking-wide text-blue-100/85 sm:text-[13px]">
              境内合规直连 · 组织级配额隔离 · 逐请求计费审计台账
            </p>
          </div>
        </header>

        <!-- Overlapping Gold-Ruled § 01 Enterprise Credential Desk -->
        <main class="relative z-10 mx-auto -mt-12 w-full max-w-[490px] px-4">
          <div
            class="overflow-hidden rounded-[6px] border border-[#9fb6dc] border-t-[4px] border-t-[#f59e0b] bg-white"
            style="box-shadow: 0 22px 52px rgba(7, 25, 63, 0.14);"
          >
            <div class="flex items-center justify-between border-b border-[#c9d9f3] bg-[#eef3fc] px-7 py-2.5 text-xs">
              <span class="font-bold text-[#0b2254]">
                <span class="mr-1.5 font-mono text-[#b45309]">§ 01</span>授权账户登录核验
              </span>
              <span class="inline-flex items-center gap-1.5 font-mono text-[11px] text-emerald-700">
                <span class="h-1.5 w-1.5 rounded-full bg-emerald-600"></span>国密/TLS 加密会话
              </span>
            </div>
            <div class="px-7 py-6">
              <div class="w-full"><slot /></div>
              <div class="mt-5 border-t border-[#e1ebfa] pt-4 text-sm"><slot name="footer" /></div>
            </div>
          </div>
        </main>

        <!-- Bottom 3-Cell Bordered Enterprise Compliance Strip -->
        <div class="mx-auto mb-5 mt-5 w-full max-w-[760px] px-4">
          <div class="grid grid-cols-1 divide-y divide-[#c9d9f3] rounded-[4px] border border-[#b9cbe8] bg-white text-center text-[11.5px] font-medium text-[#0b2254] sm:grid-cols-3 sm:divide-x sm:divide-y-0">
            <div class="px-4 py-2.5"><span class="mr-1 font-mono text-[#b45309]">01 ·</span>组织级子账号与预算隔离</div>
            <div class="px-4 py-2.5"><span class="mr-1 font-mono text-[#b45309]">02 ·</span>国产旗舰模型官方直连</div>
            <div class="px-4 py-2.5"><span class="mr-1 font-mono text-[#b45309]">03 ·</span>对公结算与增值税电子专票</div>
          </div>
          <p class="mt-3 text-center font-mono text-[11px] text-[#5b6f94]">
            &copy; {{ currentYear }} {{ siteName }} · 企业级智能算力基础设施
          </p>
        </div>
      </div>

      <!-- 2C · CallModel (02): 100vh Edge-to-Edge Dark Obsidian CLI Wall + Unboxed Open-Canvas Form -->
      <div v-else-if="skinId === '02'" class="tk-auth-vc-02 relative z-10 grid min-h-screen w-full lg:grid-cols-12">
        <aside
          class="relative hidden flex-col justify-between overflow-hidden p-10 text-cyan-50 lg:col-span-5 lg:flex xl:p-12"
          style="background: linear-gradient(165deg, #041117 0%, #082029 58%, #0b2b35 100%); border-right: 1px solid #16424f;"
        >
          <!-- Subtle cyan engineering grid + animated telemetry beam -->
          <div
            class="pointer-events-none absolute inset-0 opacity-20"
            style="background-image: linear-gradient(rgba(38,212,220,0.22) 1px, transparent 1px), linear-gradient(90deg, rgba(38,212,220,0.22) 1px, transparent 1px); background-size: 42px 42px;"
          ></div>
          <svg viewBox="0 0 600 80" preserveAspectRatio="none" class="pointer-events-none absolute inset-x-0 bottom-20 h-20 w-full opacity-70" aria-hidden="true">
            <path d="M 0 42 Q 160 8 320 42 T 600 32" fill="none" stroke="rgba(38,212,220,0.2)" stroke-width="1.5" />
            <path d="M 0 42 Q 160 8 320 42 T 600 32" fill="none" stroke="#26d4dc" stroke-width="2.2" stroke-linecap="round" class="tk-beam-glide" />
          </svg>

          <!-- Top Brand + Uptime -->
          <div class="relative z-10 flex items-center justify-between gap-3">
            <router-link to="/home" class="flex items-center gap-3">
              <span class="flex h-9 w-9 items-center justify-center rounded-lg border border-cyan-400/40 bg-white/95 p-1">
                <img v-if="settingsLoaded" :src="siteLogo" alt="Logo" class="h-full w-full object-contain" />
              </span>
              <div class="leading-tight">
                <p class="text-sm font-bold text-white">{{ siteName }}</p>
                <p class="font-mono text-[10px] tracking-[0.12em] text-cyan-300">// AUTH_PASSPORT</p>
              </div>
            </router-link>
            <span class="inline-flex items-center gap-1.5 rounded-full border border-emerald-400/35 bg-emerald-500/15 px-2.5 py-0.5 font-mono text-[10px] font-bold text-emerald-300">
              <span class="h-1.5 w-1.5 rounded-full bg-emerald-400"></span>
              99.94% UPTIME
            </span>
          </div>

          <!-- Middle Headline + Live curl Terminal -->
          <div class="relative z-10 my-auto space-y-6 py-8">
            <div class="space-y-2.5">
              <h2 class="text-3xl font-extrabold leading-tight tracking-tight text-white xl:text-4xl">
                One unified key.<br />
                <span class="text-cyan-300">Every frontier model.</span>
              </h2>
              <p class="max-w-sm text-xs leading-6 text-cyan-100/75">
                Native OpenAI &amp; Anthropic endpoints with predictable pay-as-you-go routing and real-time latency telemetry.
              </p>
            </div>

            <!-- Dark API Terminal Block -->
            <div class="overflow-hidden rounded-xl border border-[#1a5261] bg-[#030c10] shadow-[0_20px_48px_rgba(0,0,0,0.45)]">
              <div class="flex items-center justify-between border-b border-[#143d49] bg-[#071921] px-4 py-2">
                <div class="flex items-center gap-1.5">
                  <span class="h-2.5 w-2.5 rounded-full bg-rose-500/80"></span>
                  <span class="h-2.5 w-2.5 rounded-full bg-amber-400/80"></span>
                  <span class="h-2.5 w-2.5 rounded-full bg-emerald-400/80"></span>
                </div>
                <span class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/75">POST /v1/chat/completions</span>
              </div>
              <pre class="overflow-x-auto px-4 py-3.5 font-mono text-[11.5px] leading-relaxed text-cyan-100"><code><span class="text-cyan-400">curl</span> {{ apiBaseUrl }}/v1/chat/completions \
  <span class="text-amber-300">-H</span> <span class="text-emerald-300">"Authorization: Bearer $API_KEY"</span> \
  <span class="text-amber-300">-H</span> <span class="text-emerald-300">"Content-Type: application/json"</span> \
  <span class="text-amber-300">-d</span> '{
    <span class="text-sky-300">"model"</span>: <span class="text-orange-300">"claude-sonnet-4-6"</span>,
    <span class="text-sky-300">"messages"</span>: [{<span class="text-sky-300">"role"</span>: <span class="text-emerald-300">"user"</span>, <span class="text-sky-300">"content"</span>: <span class="text-emerald-300">"ping"</span>}]
  }'</code></pre>
              <div class="flex items-center justify-between border-t border-[#143d49] bg-[#05151c] px-4 py-2 font-mono text-[10.5px]">
                <span class="font-semibold text-emerald-400">HTTP/2 200 OK</span>
                <span class="text-cyan-200/75">24ms edge transit · 0% top-up markup</span>
              </div>
            </div>

            <div class="flex flex-wrap items-center gap-2 font-mono text-[10.5px] font-semibold">
              <span class="rounded border border-cyan-500/30 bg-cyan-500/10 px-2.5 py-1 text-cyan-200">35+ FRONTIER MODELS</span>
              <span class="rounded border border-orange-400/30 bg-orange-500/10 px-2.5 py-1 text-orange-200">0% MARKUP</span>
              <span class="rounded border border-emerald-400/30 bg-emerald-500/10 px-2.5 py-1 text-emerald-200">NATIVE SDKs</span>
            </div>
          </div>

          <p class="relative z-10 font-mono text-[11px] text-cyan-300/60">
            &copy; {{ currentYear }} {{ siteName }} · Global Developer Cloud
          </p>
        </aside>

        <!-- Right Open-Canvas Unboxed Developer Form -->
        <section class="flex min-h-screen flex-col justify-between px-6 py-6 sm:px-12 lg:col-span-7" style="background-color: #f6fafb;">
          <div class="flex items-center justify-between gap-3">
            <router-link to="/home" class="flex items-center gap-2 lg:hidden">
              <img v-if="settingsLoaded" :src="siteLogo" alt="Logo" class="h-8 w-8 rounded-full border border-[#c7e3e8] bg-white object-contain" />
              <span class="text-sm font-bold text-[#0f1f26]">{{ siteName }}</span>
            </router-link>
            <span class="hidden font-mono text-[11px] uppercase tracking-[0.12em] text-[#42707b] lg:inline">{{ isRegisterRoute ? 'CONSOLE // CREATE ACCOUNT' : 'CONSOLE // SIGN IN' }}</span>
            <nav class="flex items-center gap-2 font-mono text-[11px] font-semibold">
              <router-link to="/home" class="rounded-md border border-[#c5e0e5] bg-white px-2.5 py-1 text-[#0d3b46] transition hover:border-[#00848b]">Home</router-link>
              <router-link to="/models" class="rounded-md border border-[#c5e0e5] bg-white px-2.5 py-1 text-[#0d3b46] transition hover:border-[#00848b]">Catalog</router-link>
              <router-link to="/quickstart" class="rounded-md border border-[#0b2229] bg-[#0b2229] px-2.5 py-1 text-cyan-100 transition hover:bg-[#123742]">SDK Docs</router-link>
            </nav>
          </div>

          <div class="mx-auto my-auto w-full max-w-[400px] py-8">
            <div class="w-full"><slot /></div>
            <div class="mt-6 border-t border-[#d6eaee] pt-5 text-sm"><slot name="footer" /></div>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-2 font-mono text-[10.5px] text-[#5c818a]">
            <span>&copy; {{ currentYear }} {{ siteName }}</span>
            <span>TLS 1.3 · Passkey &amp; WebAuthn Ready</span>
          </div>
        </section>
      </div>

      <!-- 1C · TokenKey (04): Pure Single-Column Centered Daylight Glass Island (Linear / Raycast style) -->
      <div
        v-else
        class="tk-auth-vc-04 relative z-10 flex min-h-screen w-full flex-col justify-between px-4 py-5 sm:px-8"
        style="background: radial-gradient(ellipse at 18% 12%, rgba(91,61,245,0.11) 0%, transparent 45%), radial-gradient(ellipse at 85% 88%, rgba(251,113,133,0.10) 0%, transparent 42%), radial-gradient(ellipse at 70% 15%, rgba(16,185,129,0.08) 0%, transparent 38%), #fdfbf7;"
      >
        <!-- Top Floating Minimalist Nav Bar -->
        <header class="mx-auto flex w-full max-w-5xl items-center justify-between gap-3">
          <router-link
            to="/home"
            class="inline-flex items-center gap-2.5 rounded-full border border-[#e6defc] bg-white/85 px-3.5 py-1.5 shadow-sm backdrop-blur-md transition hover:border-[#c8b8fa]"
          >
            <img v-if="settingsLoaded" :src="siteLogo" alt="Logo" class="h-6 w-6 rounded-full object-contain" />
            <span class="text-sm font-bold text-[#18152e]">{{ siteName }}</span>
            <span class="rounded-full bg-[#efeafe] px-2 py-0.5 font-mono text-[9.5px] font-bold uppercase tracking-[0.1em] text-[#5b3df5]">ATELIER</span>
          </router-link>
          <nav class="flex items-center gap-2 text-xs font-medium">
            <router-link to="/models" class="rounded-full border border-[#e6defc] bg-white/80 px-3.5 py-1.5 text-[#4b436e] backdrop-blur-md transition hover:bg-white hover:text-[#5b3df5]">模型市场</router-link>
            <router-link to="/quickstart" class="rounded-full border border-[#e6defc] bg-white/80 px-3.5 py-1.5 text-[#4b436e] backdrop-blur-md transition hover:bg-white hover:text-[#5b3df5]">工具接入</router-link>
          </nav>
        </header>

        <!-- Single-Column Centered Daylight Glass Island -->
        <main class="mx-auto my-auto w-full max-w-[436px] py-6">
          <div
            class="rounded-[32px] border border-[#e6defc] bg-white/95 p-7 backdrop-blur-md sm:p-8"
            style="box-shadow: 0 24px 64px rgba(91, 61, 245, 0.10);"
          >
            <div class="mb-4 flex flex-col items-center gap-2 text-center">
              <div class="flex h-12 w-12 items-center justify-center rounded-2xl border border-[#dfd5fb] bg-gradient-to-br from-[#f6f2ff] to-white p-1.5 shadow-sm">
                <img v-if="settingsLoaded" :src="siteLogo" alt="Logo" class="h-full w-full object-contain" />
              </div>
              <span class="rounded-full bg-[#f3efff] px-3 py-0.5 font-mono text-[10px] font-bold uppercase tracking-[0.12em] text-[#5b3df5]">
                ✦ ATELIER MODEL GATEWAY
              </span>
            </div>
            <div class="w-full"><slot /></div>
            <div class="mt-5 border-t border-[#efeaf8] pt-4 text-sm"><slot name="footer" /></div>
          </div>
        </main>

        <!-- Bottom Bento Trust Pill Strip -->
        <footer class="mx-auto flex w-full max-w-5xl flex-col items-center gap-2.5 text-center">
          <div class="flex flex-wrap items-center justify-center gap-2 text-xs font-medium text-[#464062]">
            <span class="rounded-full border border-[#e6defc] bg-white/85 px-3.5 py-1 shadow-sm">✦ 原生满血直连</span>
            <span class="rounded-full border border-[#e6defc] bg-white/85 px-3.5 py-1 shadow-sm">⚡ 上下文缓存省 90%</span>
            <span class="rounded-full border border-[#e6defc] bg-white/85 px-3.5 py-1 shadow-sm">🔐 Passkey 硬件鉴权</span>
          </div>
          <p class="text-[11px] text-[#6b6588]">&copy; {{ currentYear }} {{ siteName }} · 日光浮岛控制台</p>
        </footer>
      </div>
    </template>

    <!-- Layout B for CallModel (02 + b): Centered high-velocity workbench card + 3 trust cards below -->
    <div
      v-else-if="skinId === '02' && variant === 'b'"
      class="relative z-10 mx-auto flex w-full max-w-4xl flex-col items-center py-6 sm:py-10"
    >
      <div class="w-full max-w-md">
        <div class="mb-6 flex items-center justify-center gap-3">
          <template v-if="settingsLoaded">
            <div class="tk-auth-logo flex h-11 w-11 shrink-0 items-center justify-center overflow-hidden rounded-xl">
              <img :src="siteLogo" alt="Logo" class="h-full w-full object-contain" />
            </div>
            <div>
              <h1 class="text-xl font-bold tracking-tight" style="color: var(--tk-ink);">{{ siteName }}</h1>
              <p class="text-xs" style="color: var(--tk-sub-ink);">{{ siteSubtitle }}</p>
            </div>
          </template>
        </div>

        <div class="card-glass w-full rounded-xl p-6 sm:p-8" style="border-top: 3px solid #d94e14;">
          <slot />
        </div>

        <div class="mt-5 text-center text-sm">
          <slot name="footer" />
        </div>
      </div>

      <div class="mt-8 grid w-full gap-3 sm:grid-cols-3">
        <div
          v-for="item in authHighlights"
          :key="item.title"
          class="rounded-lg border bg-white/95 p-4 dark:border-dark-700 dark:bg-dark-900/90"
          style="border-color: var(--tk-border); border-left: 3px solid var(--tk-primary);"
        >
          <p class="text-xs font-semibold" style="color: var(--tk-ink);">{{ item.title }}</p>
          <p class="mt-1 text-xs leading-5" style="color: var(--tk-sub-ink);">{{ item.desc }}</p>
        </div>
      </div>

      <div class="mt-6 text-center text-xs text-gray-400 dark:text-dark-500">
        &copy; {{ currentYear }} {{ siteName }}. All rights reserved.
      </div>
    </div>

    <!-- Split-Screen Architectural / Bento Layouts for 1A, 1B, 2A, 3A, 3B -->
    <div
      v-else
      class="relative z-10 w-full"
      :class="isFullBleedSplit ? 'grid min-h-screen lg:grid-cols-12' : 'mx-auto max-w-5xl lg:px-6'"
    >
      <!-- Full-bleed poster split (1B deep ink indigo & 3B solid Klein Blue) -->
      <template v-if="isFullBleedSplit">
        <aside
          class="tk-auth-poster relative hidden flex-col justify-between overflow-hidden p-10 text-white lg:col-span-6 lg:flex xl:col-span-5 xl:p-14"
          :style="skinId === '03' ? 'background-color: #1e40ff;' : 'background-color: #16132b;'"
        >
          <div class="pointer-events-none absolute inset-0 opacity-15" style="background-image: linear-gradient(rgba(255,255,255,0.4) 1px, transparent 1px), linear-gradient(90deg, rgba(255,255,255,0.4) 1px, transparent 1px); background-size: 36px 36px;"></div>
          <div class="relative z-10 flex items-center gap-3">
            <template v-if="settingsLoaded">
              <div class="flex h-10 w-10 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-white/10 ring-1 ring-white/25">
                <img :src="siteLogo" alt="Logo" class="h-full w-full object-contain" />
              </div>
              <span class="text-base font-bold tracking-tight text-white">{{ siteName }}</span>
            </template>
          </div>

          <div class="relative z-10 max-w-md space-y-5">
            <p class="font-mono text-xs uppercase tracking-[0.18em] text-white/75">
              {{ skinId === '03' ? 'ENTERPRISE UNIFIED GATEWAY' : 'CURATED MODEL GATEWAY' }}
            </p>
            <h2 class="text-3xl font-semibold leading-snug tracking-tight text-white xl:text-4xl" :class="skinId === '04' ? 'font-serif' : ''">
              {{ posterHeadline }}
            </h2>
            <p class="text-sm leading-6 text-white/80">
              {{ posterSubtitle }}
            </p>
            <div class="grid gap-3 border-t border-white/20 pt-5 sm:grid-cols-2">
              <div v-for="item in authHighlights.slice(0, 2)" :key="item.title">
                <p class="text-xs font-semibold text-white">{{ item.title }}</p>
                <p class="mt-0.5 text-xs text-white/70">{{ item.desc }}</p>
              </div>
            </div>
          </div>

          <p class="relative z-10 font-mono text-xs text-white/60">
            &copy; {{ currentYear }} {{ siteName }}
          </p>
        </aside>

        <section class="flex min-h-screen flex-col items-center justify-center px-4 py-10 sm:px-8 lg:col-span-6 xl:col-span-7" style="background-color: var(--tk-canvas);">
          <div class="w-full max-w-md">
            <div class="mb-7 text-center lg:text-left">
              <template v-if="settingsLoaded">
                <div class="mb-4 inline-flex h-12 w-12 items-center justify-center overflow-hidden rounded-xl lg:hidden">
                  <img :src="siteLogo" alt="Logo" class="h-full w-full object-contain" />
                </div>
                <h1 class="text-2xl font-bold tracking-tight" :class="skinId === '04' ? 'font-serif text-3xl' : ''" style="color: var(--tk-ink);">
                  {{ siteName }}
                </h1>
                <p class="mt-1 text-sm" style="color: var(--tk-sub-ink);">
                  {{ siteSubtitle }}
                </p>
              </template>
            </div>

            <div class="card-glass w-full p-6 sm:p-8" :class="skinId === '03' ? 'rounded-[2px]' : 'rounded-lg'">
              <slot />
            </div>

            <div class="mt-6 text-center text-sm lg:text-left">
              <slot name="footer" />
            </div>
          </div>
        </section>
      </template>

      <!-- Centered Framed Split Bento Card (1A, 2A, 3A) -->
      <template v-else>
        <div
          class="tk-auth-split-shell mx-auto grid w-full overflow-hidden border bg-white dark:border-dark-700 dark:bg-dark-900 lg:grid-cols-12"
          :class="skinId === '03' ? 'rounded-xl' : 'rounded-3xl'"
          style="border-color: var(--tk-border); box-shadow: 0 18px 50px rgba(15, 23, 42, 0.06);"
        >
          <aside
            class="hidden flex-col justify-between p-8 lg:col-span-5 lg:flex xl:p-10"
            style="background: linear-gradient(155deg, var(--tk-primary-soft) 0%, var(--tk-canvas) 100%); border-right: 1px solid var(--tk-border);"
          >
            <div class="flex items-center gap-3">
              <template v-if="settingsLoaded">
                <div class="tk-auth-logo flex h-11 w-11 shrink-0 items-center justify-center overflow-hidden rounded-xl">
                  <img :src="siteLogo" alt="Logo" class="h-full w-full object-contain" />
                </div>
                <div class="min-w-0">
                  <p class="truncate text-base font-bold" style="color: var(--tk-ink);">{{ siteName }}</p>
                  <p class="truncate text-xs" style="color: var(--tk-sub-ink);">{{ siteSubtitle }}</p>
                </div>
              </template>
            </div>

            <div class="my-8 space-y-4">
              <h2 class="text-2xl font-bold leading-snug tracking-tight" style="color: var(--tk-ink);">
                {{ posterHeadline }}
              </h2>
              <p class="text-sm leading-6" style="color: var(--tk-sub-ink);">
                {{ posterSubtitle }}
              </p>
              <div class="space-y-2.5 pt-2">
                <div
                  v-for="item in authHighlights"
                  :key="item.title"
                  class="rounded-xl border bg-white/85 px-4 py-3"
                  style="border-color: var(--tk-border);"
                >
                  <p class="text-xs font-semibold" style="color: var(--tk-ink);">{{ item.title }}</p>
                  <p class="mt-0.5 text-xs" style="color: var(--tk-sub-ink);">{{ item.desc }}</p>
                </div>
              </div>
            </div>

            <p class="text-xs" style="color: var(--tk-sub-ink);">
              &copy; {{ currentYear }} {{ siteName }}. All rights reserved.
            </p>
          </aside>

          <section class="flex flex-col justify-center p-6 sm:p-10 lg:col-span-7 xl:p-12">
            <div class="mx-auto w-full max-w-md">
              <div class="mb-7 text-center lg:hidden">
                <template v-if="settingsLoaded">
                  <div class="tk-auth-logo mb-3 inline-flex h-12 w-12 items-center justify-center overflow-hidden rounded-2xl">
                    <img :src="siteLogo" alt="Logo" class="h-full w-full object-contain" />
                  </div>
                  <h1 class="text-gradient text-2xl font-bold">{{ siteName }}</h1>
                  <p class="mt-1 text-xs text-gray-500 dark:text-dark-400">{{ siteSubtitle }}</p>
                </template>
              </div>

              <div class="w-full">
                <slot />
              </div>

              <div class="mt-6 text-center text-sm">
                <slot name="footer" />
              </div>
            </div>
          </section>
        </div>
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import { useAppStore } from '@/stores'
import { resolveChromeBrand, resolveFacadeApiBaseUrl, resolveFacadeSkinId } from '@/features/home/marketProfile.tk'
import { resolveSiteLogo } from '@/utils/branding'
import { getActiveFacadeVariant } from '@/utils/theme.tk'

const appStore = useAppStore()
const route = useRoute()
const isRegisterRoute = computed(() => route.path.startsWith('/register'))

const hostname = typeof window !== 'undefined' ? window.location.hostname : ''
const skinId = computed(() => resolveFacadeSkinId(hostname))
const apiBaseUrl = computed(() =>
  resolveFacadeApiBaseUrl(hostname, appStore.cachedPublicSettings?.api_base_url, hostname ? `https://${hostname}` : 'https://api.example.com'),
)
const variant = computed(() => getActiveFacadeVariant())
const isFullBleedSplit = computed(
  () => (skinId.value === '04' || skinId.value === '03') && variant.value === 'b',
)

const siteName = computed(() => resolveChromeBrand(hostname, appStore.siteName))
const siteLogo = computed(() => resolveSiteLogo(appStore.siteLogo))
const siteSubtitle = computed(() => appStore.cachedPublicSettings?.site_subtitle || 'AI API Gateway Platform')
const settingsLoaded = computed(() => appStore.publicSettingsLoaded)
const currentYear = computed(() => new Date().getFullYear())

const posterHeadline = computed(() => {
  if (skinId.value === '02') return 'Ship faster with one unified AI API.'
  if (skinId.value === '03') return '企业级统一模型底座与配额治理'
  return variant.value === 'b' ? '一个账户，直连全球前沿模型。' : '统一、透明、可观测的模型网关'
})

const posterSubtitle = computed(() => {
  if (skinId.value === '02') {
    return 'Access leading text, image, and video models with zero deposit markup and native SDK compatibility.'
  }
  if (skinId.value === '03') {
    return '登录后可在控制台统一签发 API 密钥、管理子账号配额并查看全链路调用明细。'
  }
  return '兼容主流开放协议，提供密钥限额管理、上下文缓存统计与实时请求监控。'
})

const authHighlights = computed(() => {
  if (skinId.value === '02') {
    return [
      { title: '0% Top-Up Fee', desc: 'Predictable pay-as-you-go credit balance.' },
      { title: 'Stripe & Airwallex', desc: 'Secure checkout across cards & supported rails.' },
      { title: 'Native SDK Compatibility', desc: 'Works with OpenAI, Anthropic & coding CLIs.' },
    ]
  }
  if (skinId.value === '03') {
    return [
      { title: '子账号与分组配额', desc: '按团队与项目独立管控预算与并发上限。' },
      { title: '多模态标准协议', desc: '覆盖文本、向量、音频、图像与视频模型。' },
      { title: '调用日志与审计', desc: '实时监控延迟、错误与 Token 消耗明细。' },
    ]
  }
  return [
    { title: '多厂商统一调度', desc: '按真实研发厂商与计费模态清晰检索定价。' },
    { title: '专属密钥安全签发', desc: '登录后生成并按分组、额度灵活控制。' },
    { title: '全链路实时观测', desc: '监控吞吐、延迟、缓存命中与逐请求成本。' },
  ]
})

onMounted(() => {
  appStore.fetchPublicSettings()
})
</script>

<style scoped>
.text-gradient {
  @apply bg-gradient-to-r from-primary-600 to-primary-500 bg-clip-text text-transparent;
}

/* 1C · TokenKey (04): Centered Daylight Glass Island Form Styling */
.tk-auth-vc-04 :deep(.input) {
  border-radius: 1rem;
  border-color: #e3dbfa;
  background-color: #faf8ff;
}
.tk-auth-vc-04 :deep(.input:focus) {
  background-color: #ffffff;
  border-color: #5b3df5;
  box-shadow: 0 0 0 3px rgba(91, 61, 245, 0.12);
}
.tk-auth-vc-04 :deep(button[type="submit"].btn-primary) {
  border-radius: 1rem;
  background: linear-gradient(95deg, #5b3df5 0%, #7c5cfc 100%);
  border: 0;
  box-shadow: 0 10px 24px rgba(91, 61, 245, 0.25);
}
.tk-auth-vc-04 :deep(.btn-secondary) {
  border-radius: 1rem;
  border-color: #e3dbfa;
}
.tk-auth-vc-04 :deep([data-tk="registration-primary"]) {
  border-radius: 9999px !important;
  border: 1px solid #d8cdfb !important;
  background: #f5f1ff !important;
  color: #5b3df5 !important;
  box-shadow: none !important;
  font-size: 0.78rem !important;
  padding: 0.45rem 0.95rem !important;
}
.tk-auth-vc-04 :deep([data-tk="registration-primary"]:hover) {
  background: #ece5ff !important;
}

/* 2C · CallModel (02): Unboxed Left-Aligned Developer Form Styling */
.tk-auth-vc-02 :deep(.space-y-6 > .text-center) {
  text-align: left;
}
.tk-auth-vc-02 :deep(.space-y-6 > .text-center h2) {
  font-size: 1.6rem;
  letter-spacing: -0.02em;
  color: #092028;
}
.tk-auth-vc-02 :deep(.input-label) {
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 0.7rem;
  font-weight: 700;
  text-transform: uppercase;
  letter-spacing: 0.08em;
  color: #1c434e;
}
.tk-auth-vc-02 :deep(.input) {
  border-radius: 0.5rem;
  border-color: #bddde3;
  background-color: #ffffff;
}
.tk-auth-vc-02 :deep(.input:focus) {
  border-color: #00848b;
  box-shadow: 0 0 0 3px rgba(0, 132, 139, 0.14);
}
.tk-auth-vc-02 :deep(button[type="submit"].btn-primary) {
  border-radius: 0.5rem;
  background-color: #d94e14;
  border-color: #d94e14;
  font-weight: 600;
  box-shadow: 0 6px 16px rgba(217, 78, 20, 0.2);
}
.tk-auth-vc-02 :deep(button[type="submit"].btn-primary:hover) {
  background-color: #c0410d;
}
.tk-auth-vc-02 :deep(.btn-secondary) {
  border-radius: 0.5rem;
  border-color: #bddde3;
  background-color: #ffffff;
}
.tk-auth-vc-02 :deep([data-tk="registration-primary"]) {
  border-radius: 0.5rem !important;
  border: 1px solid #00848b !important;
  background: #ffffff !important;
  color: #007076 !important;
  box-shadow: none !important;
  font-size: 0.78rem !important;
  padding: 0.4rem 0.9rem !important;
}
.tk-auth-vc-02 :deep([data-tk="registration-primary"]:hover) {
  background: #e6f6f7 !important;
}

/* 3C · GalaxyWave (03): Overlapping Enterprise Credential Ledger Form Styling */
.tk-auth-vc-03 :deep(.input) {
  border-radius: 4px;
  border-color: #b9cbe8;
  background-color: #f8faff;
}
.tk-auth-vc-03 :deep(.input:focus) {
  background-color: #ffffff;
  border-color: #1d4ed8;
  box-shadow: 0 0 0 3px rgba(29, 78, 216, 0.12);
}
.tk-auth-vc-03 :deep(button[type="submit"].btn-primary) {
  border-radius: 4px;
  background: linear-gradient(90deg, #0b2254 0%, #1d4ed8 100%);
  border: 0;
  font-weight: 600;
  box-shadow: 0 8px 18px rgba(11, 34, 84, 0.18);
}
.tk-auth-vc-03 :deep(.btn-secondary) {
  border-radius: 4px;
  border-color: #b9cbe8;
  background-color: #f8faff;
}
.tk-auth-vc-03 :deep([data-tk="registration-primary"]) {
  border-radius: 4px !important;
  border: 1px solid #1d4ed8 !important;
  background: #eff5ff !important;
  color: #1d4ed8 !important;
  box-shadow: none !important;
  font-size: 0.78rem !important;
  padding: 0.4rem 0.9rem !important;
}
.tk-auth-vc-03 :deep([data-tk="registration-primary"]:hover) {
  background: #e0ecff !important;
}
</style>
