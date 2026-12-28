<template>
  <!--
    TokenKey-only landing page. Fully isolated from the upstream HomeView.vue
    (which is now a thin wrapper) so upstream merges never touch TK marketing
    markup (CLAUDE.md §5 convergence). All copy is i18n-driven; the TK-only home
    strings live in i18n/tk/home.tk.ts and are merged over the upstream locale.
  -->
  <div
    class="tk-home-shell relative flex min-h-screen flex-col overflow-x-clip bg-gradient-to-br from-gray-50 via-primary-50/30 to-gray-100 dark:from-dark-950 dark:via-dark-900 dark:to-dark-950"
    :class="isVariantB ? 'tk-home-variant-b' : 'tk-home-variant-a'"
    :data-home-profile="profile"
    :data-tk-variant="uiVariant"
  >
    <!-- Background Decorations -->
    <div v-if="!isChinaExport" class="pointer-events-none absolute inset-0 overflow-hidden">
      <div
        class="tk-auth-orb absolute -right-40 -top-40 h-96 w-96 rounded-full bg-primary-400/20 blur-3xl"
      ></div>
      <div
        class="tk-auth-orb absolute -bottom-40 -left-40 h-96 w-96 rounded-full bg-primary-500/15 blur-3xl"
      ></div>
      <div
        class="tk-auth-orb absolute left-1/3 top-1/4 h-72 w-72 rounded-full bg-primary-300/10 blur-3xl"
      ></div>
      <div
        class="tk-auth-orb absolute bottom-1/4 right-1/4 h-64 w-64 rounded-full bg-primary-400/10 blur-3xl"
      ></div>
      <div
        class="tk-auth-grid absolute inset-0 bg-[linear-gradient(rgba(20,184,166,0.03)_1px,transparent_1px),linear-gradient(90deg,rgba(20,184,166,0.03)_1px,transparent_1px)] bg-[size:64px_64px]"
      ></div>
    </div>

    <!-- Header -->
    <header class="relative z-20 px-6 py-4">
      <nav class="mx-auto flex max-w-6xl items-center justify-between">
        <!-- Logo -->
        <div class="flex items-center gap-3">
          <div class="h-10 w-10 overflow-hidden rounded-xl shadow-md">
            <img :src="headerLogo" :alt="brandName" class="h-full w-full object-contain" />
          </div>
          <span v-if="isChinaExport" class="text-base font-semibold text-gray-950 dark:text-white">
            {{ brandName }}
          </span>
        </div>

        <!-- Nav Actions -->
        <div class="flex items-center gap-3">
          <!-- Language Switcher -->
          <LocaleSwitcher />

          <router-link to="/quickstart" class="text-sm font-medium text-primary-600 dark:text-primary-400">{{ t('onboarding.guide') }}</router-link>
          <!-- Doc Link -->
          <a
            v-if="docUrl"
            :href="docUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="rounded-lg p-2 text-gray-500 transition-colors hover:bg-gray-100 hover:text-gray-700 dark:text-dark-400 dark:hover:bg-dark-800 dark:hover:text-white"
            :title="t('home.viewDocs')"
          >
            <Icon name="book" size="md" />
          </a>

          <router-link
            v-if="!isChinaExport && showModelPlazaEntry"
            to="/model-plaza"
            class="inline-flex items-center gap-1.5 rounded-lg p-2 text-sm text-gray-500 transition-colors hover:bg-gray-100 hover:text-gray-700 dark:text-dark-400 dark:hover:bg-dark-800 dark:hover:text-white"
            :title="t('nav.modelPlaza')"
          >
            <Icon name="grid" size="md" />
            <span class="hidden sm:inline">{{ t('nav.modelPlaza') }}</span>
          </router-link>

          <!-- Theme Toggle -->
          <button
            @click="toggleTheme"
            class="rounded-lg p-2 text-gray-500 transition-colors hover:bg-gray-100 hover:text-gray-700 dark:text-dark-400 dark:hover:bg-dark-800 dark:hover:text-white"
            :title="isDark ? t('home.switchToLight') : t('home.switchToDark')"
          >
            <Icon v-if="isDark" name="sun" size="md" />
            <Icon v-else name="moon" size="md" />
          </button>

          <!-- Login / Dashboard Button -->
          <a
            v-if="isChinaExport && isAuthenticated"
            :href="dashboardPath"
            class="inline-flex items-center gap-1.5 rounded-full bg-gray-900 py-1 pl-1 pr-2.5 transition-colors hover:bg-gray-800 dark:bg-gray-800 dark:hover:bg-gray-700"
          >
            <span
              class="flex h-5 w-5 items-center justify-center rounded-full bg-primary-600 text-[10px] font-semibold text-white"
            >
              {{ userInitial }}
            </span>
            <span class="text-xs font-medium text-white">{{ t('home.dashboard') }}</span>
            <Icon name="arrowRight" size="xs" class="text-gray-400" />
          </a>
          <a
            v-else-if="isChinaExport"
            href="/login"
            class="inline-flex items-center rounded-full bg-gray-900 px-3 py-1 text-xs font-medium text-white transition-colors hover:bg-gray-800 dark:bg-gray-800 dark:hover:bg-gray-700"
          >
            {{ t('home.login') }}
          </a>
          <router-link
            v-else-if="isAuthenticated"
            :to="dashboardPath"
            class="inline-flex items-center gap-1.5 rounded-full bg-gray-900 py-1 pl-1 pr-2.5 transition-colors hover:bg-gray-800 dark:bg-gray-800 dark:hover:bg-gray-700"
          >
            <span
              class="flex h-5 w-5 items-center justify-center rounded-full bg-gradient-to-br from-primary-400 to-primary-600 text-[10px] font-semibold text-white"
            >
              {{ userInitial }}
            </span>
            <span class="text-xs font-medium text-white">{{ t('home.dashboard') }}</span>
            <svg
              class="h-3 w-3 text-gray-400"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="2"
            >
              <path
                stroke-linecap="round"
                stroke-linejoin="round"
                d="M4.5 19.5l15-15m0 0H8.25m11.25 0v11.25"
              />
            </svg>
          </router-link>
          <router-link
            v-else
            to="/login"
            class="inline-flex items-center rounded-full bg-gray-900 px-3 py-1 text-xs font-medium text-white transition-colors hover:bg-gray-800 dark:bg-gray-800 dark:hover:bg-gray-700"
          >
            {{ t('home.login') }}
          </router-link>
        </div>
      </nav>
    </header>

    <!-- Main Content -->
    <main v-if="!isChinaExport" class="relative z-10 flex-1 px-6 pb-16 pt-6">
      <div class="mx-auto max-w-6xl">
        <!-- Hero Section - Left/Right Layout -->
        <div class="mb-12 flex flex-col items-center justify-between gap-12 lg:flex-row lg:gap-16">
          <!-- Left: Text Content -->
          <div class="min-w-0 flex-1 text-center lg:text-left">
            <router-link
              to="/models"
              data-testid="home-whats-new-pill"
              class="mb-5 inline-flex max-w-full items-center gap-2 rounded-full border border-primary-200/80 bg-white/80 px-3.5 py-1.5 text-xs font-medium text-gray-700 shadow-sm backdrop-blur-sm transition-colors hover:border-primary-300 hover:bg-primary-50/70 dark:border-primary-800/70 dark:bg-dark-800/80 dark:text-dark-200 dark:hover:border-primary-700"
            >
              <span class="shrink-0 rounded-full bg-primary-600 px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-white">
                {{ t('home.hero.whatsNewBadge') }}
              </span>
              <span class="truncate">{{ t('home.hero.whatsNewText') }}</span>
            </router-link>
            <h1
              class="mb-5 text-[2.75rem] font-semibold leading-[1.05] tracking-normal text-gray-950 dark:text-white sm:text-5xl lg:text-[4.5rem]"
            >
              <span
                v-for="line in heroTitleLines"
                :key="line"
                class="block [overflow-wrap:anywhere]"
              >
                {{ line }}
              </span>
            </h1>
            <p class="mx-auto mb-8 max-w-2xl text-lg leading-8 text-gray-600 dark:text-dark-300 md:text-xl lg:mx-0">
              <span
                v-for="line in heroSubtitleLines"
                :key="line"
                class="block"
              >
                {{ line }}
              </span>
            </p>

            <!-- CTA Buttons -->
            <div class="flex flex-wrap items-center justify-center gap-3 lg:justify-start">
              <RegistrationActionTk />
              <router-link
                to="/models"
                class="btn btn-secondary px-6 py-3 text-base"
                data-tk="cold-start-models-hub-hero"
              >
                {{ t('models.title') }}
              </router-link>
            </div>
          </div>

          <!-- Right: Live Multi-Model Capability Matrix (NO raw Base URL / NO fake demo key on public home) -->
          <div class="min-w-0 w-full flex-1 lg:max-w-[540px]" data-testid="home-capability-showcase">
            <div class="tk-home-showcase-card w-full overflow-hidden rounded-2xl border bg-white p-5 sm:p-6 dark:border-dark-700 dark:bg-dark-900">
              <div class="flex items-center justify-between gap-3 border-b border-gray-100 pb-4 dark:border-dark-800">
                <div class="min-w-0">
                  <p class="text-xs font-semibold uppercase tracking-wider" style="color: var(--tk-primary-ink);">
                    {{ locale === 'zh' ? '统一模型路由目录' : 'Unified Model Catalog' }}
                  </p>
                  <p class="mt-0.5 text-base font-semibold text-gray-900 dark:text-white">
                    {{ locale === 'zh' ? '主流研发厂商 · 一站式调度' : 'Leading AI labs · Single account' }}
                  </p>
                </div>
                <span class="shrink-0 rounded-full px-2.5 py-1 text-xs font-medium" style="background-color: var(--tk-primary-soft); color: var(--tk-primary-ink);">
                  {{ locale === 'zh' ? '6 大模态' : '6 Modalities' }}
                </span>
              </div>

              <div class="mt-4 divide-y divide-gray-100 dark:divide-dark-800">
                <div
                  v-for="row in showcaseModels"
                  :key="row.vendor"
                  class="flex items-center justify-between gap-3 py-3"
                >
                  <div class="min-w-0">
                    <div class="flex flex-wrap items-center gap-2">
                      <span class="text-sm font-semibold text-gray-900 dark:text-white">{{ row.vendor }}</span>
                      <span class="rounded border border-gray-200 px-1.5 py-0.5 text-xs text-gray-600 dark:border-dark-700 dark:text-dark-300">
                        {{ row.mode }}
                      </span>
                    </div>
                    <p class="mt-0.5 truncate text-xs text-gray-500 dark:text-dark-400">
                      {{ row.desc }}
                    </p>
                  </div>
                  <span class="shrink-0 rounded-md px-2 py-1 text-xs font-medium" style="background-color: var(--tk-surface-soft); color: var(--tk-ink);">
                    {{ row.capability }}
                  </span>
                </div>
              </div>

              <div class="mt-4 flex flex-wrap items-center justify-between gap-3 border-t border-gray-100 pt-4 text-xs text-gray-500 dark:border-dark-800 dark:text-dark-400">
                <span>{{ locale === 'zh' ? '登录后在控制台获取专属接入密钥' : 'Issue keys securely after sign in' }}</span>
                <router-link to="/models" class="font-semibold hover:underline" style="color: var(--tk-primary-ink);">
                  {{ locale === 'zh' ? '查看公开价格表 →' : 'View pricing →' }}
                </router-link>
              </div>
            </div>
          </div>
        </div>

        <!-- Advantage Cloud: enlarged tags scan the breadth of capabilities -->
        <div class="mb-12 flex flex-wrap items-center justify-center gap-3 md:gap-4">
          <div
            v-for="tag in heroTags"
            :key="tag.key"
            class="inline-flex min-w-[160px] items-center justify-center gap-2.5 rounded-full border border-gray-200/60 bg-white/80 px-6 py-3 shadow-sm backdrop-blur-sm transition-all hover:-translate-y-0.5 hover:border-primary-300 hover:shadow-md dark:border-dark-700/60 dark:bg-dark-800/80 dark:hover:border-primary-700"
          >
            <Icon :name="tag.icon" size="md" class="text-primary-500" />
            <span class="text-base font-semibold text-gray-800 dark:text-dark-100">{{
              t(tag.label)
            }}</span>
          </div>
        </div>

        <!-- Moat Cards: the three differentiators that need proof, not just a label -->
        <div class="mb-16 grid gap-6 md:grid-cols-3">
          <div
            v-for="card in heroCards"
            :key="card.key"
            class="group rounded-2xl border border-gray-200/50 bg-white/60 p-6 backdrop-blur-sm transition-all duration-300 hover:shadow-xl hover:shadow-primary-500/10 dark:border-dark-700/50 dark:bg-dark-800/60"
          >
            <div
              class="mb-4 flex h-12 w-12 items-center justify-center rounded-xl bg-gradient-to-br shadow-lg transition-transform group-hover:scale-110"
              :class="card.gradient"
            >
              <Icon :name="card.icon" size="lg" class="text-white" />
            </div>
            <h3 class="mb-2 text-lg font-semibold text-gray-900 dark:text-white">
              {{ t(card.title) }}
            </h3>
            <p class="text-sm leading-relaxed text-gray-600 dark:text-dark-400">
              {{ t(card.desc) }}
            </p>
          </div>
        </div>

        <!-- Supported Providers -->
        <div class="mb-8 text-center">
          <h2 class="mb-3 text-2xl font-bold text-gray-900 dark:text-white">
            {{ t('home.providers.title') }}
          </h2>
          <p class="text-sm text-gray-600 dark:text-dark-400">
            {{ t('home.providers.description') }}
          </p>
        </div>

        <div class="mb-16 flex flex-wrap items-center justify-center gap-4">
          <div
            v-for="card in HOME_PROVIDER_CARDS"
            :key="card.id"
            class="flex items-center gap-2 rounded-xl border px-5 py-3 backdrop-blur-sm"
            :class="homeProviderCardClass(card.badge)"
          >
            <div
              class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-gradient-to-br"
              :class="card.gradient"
            >
              <span class="text-xs font-bold text-white">{{ card.glyph }}</span>
            </div>
            <div class="flex min-w-0 flex-col gap-1">
              <div class="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                <span class="text-sm font-medium text-gray-700 dark:text-dark-200">{{
                  t(card.labelKey)
                }}</span>
                <span
                  v-if="card.taglineKey"
                  class="text-xs font-semibold tracking-wide text-primary-600 dark:text-primary-400"
                >
                  {{ t(card.taglineKey) }}
                </span>
                <span
                  v-if="card.badge !== 'compatible'"
                  class="rounded px-1.5 py-0.5 text-[10px] font-medium"
                  :class="homeProviderBadgeClass(card.badge)"
                  >{{ t(homeProviderBadgeKey(card.badge)) }}</span
                >
                <span
                  v-for="mod in card.modalities || []"
                  :key="mod"
                  class="rounded px-1.5 py-0.5 text-[10px] font-medium"
                  :class="homeProviderModalityClass(mod)"
                  >{{ homeProviderModalityLabel(mod) }}</span
                >
              </div>
              <p
                v-if="card.modelsKey"
                class="text-xs leading-snug text-gray-500 dark:text-dark-400"
              >
                {{ t(card.modelsKey) }}
              </p>
              <div v-if="card.protocolTagKeys?.length" class="flex flex-wrap gap-1">
                <span
                  v-for="tagKey in card.protocolTagKeys"
                  :key="tagKey"
                  class="rounded border border-primary-200/80 bg-primary-50/80 px-1.5 py-0.5 font-mono text-[10px] font-medium text-primary-700 dark:border-primary-800/60 dark:bg-primary-950/40 dark:text-primary-300"
                >
                  {{ t(tagKey) }}
                </span>
              </div>
            </div>
          </div>
        </div>

        <!-- Model marketplace CTA (below providers) -->
        <div class="mb-16 text-center">
          <router-link
            to="/models"
            class="inline-flex items-center gap-2 rounded-full border border-primary-200 bg-primary-50 px-5 py-2.5 text-sm font-medium text-primary-700 transition-all hover:bg-primary-100 hover:shadow-md dark:border-primary-800 dark:bg-primary-900/30 dark:text-primary-300 dark:hover:bg-primary-900/50"
            data-tk="cold-start-models-hub-link"
          >
            {{ t('models.title') }}
            <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M13.5 4.5L21 12m0 0l-7.5 7.5M21 12H3" />
            </svg>
          </router-link>
        </div>

        <!-- Use Cases -->
        <div class="mb-8 text-center">
          <h2 class="mb-3 text-2xl font-bold text-gray-900 dark:text-white">
            {{ t('home.useCases.title') }}
          </h2>
          <p class="text-sm text-gray-600 dark:text-dark-400">
            {{ t('home.useCases.subtitle') }}
          </p>
        </div>
        <div class="mb-16 grid gap-6 md:grid-cols-3">
          <div
            v-for="uc in useCaseCards"
            :key="uc.key"
            class="group rounded-2xl border border-gray-200/50 bg-white/60 p-6 backdrop-blur-sm transition-all duration-300 hover:shadow-xl hover:shadow-primary-500/10 dark:border-dark-700/50 dark:bg-dark-800/60"
          >
            <div
              class="mb-4 flex h-12 w-12 items-center justify-center rounded-xl bg-gradient-to-br shadow-lg transition-transform group-hover:scale-110"
              :class="uc.gradient"
            >
              <Icon :name="uc.icon" size="lg" class="text-white" />
            </div>
            <h3 class="mb-2 text-lg font-semibold text-gray-900 dark:text-white">
              {{ t(uc.title) }}
            </h3>
            <p class="text-sm leading-relaxed text-gray-600 dark:text-dark-400">
              {{ t(uc.desc) }}
            </p>
          </div>
        </div>

        <!-- Problems → Why us (integrated section): pain points lead into the comparison -->
        <div class="mb-8 text-center">
          <h2 class="text-2xl font-bold text-gray-900 dark:text-white">
            {{ t('home.painPoints.title') }}
          </h2>
        </div>
        <div class="mb-12 grid gap-6 sm:grid-cols-2 lg:grid-cols-4">
          <div
            v-for="key in painPointKeys"
            :key="key"
            class="rounded-2xl border border-gray-200/50 bg-white/60 p-6 backdrop-blur-sm dark:border-dark-700/50 dark:bg-dark-800/60"
          >
            <h3 class="mb-2 text-base font-semibold text-gray-900 dark:text-white">
              {{ t(`home.painPoints.items.${key}.title`) }}
            </h3>
            <p class="text-sm leading-relaxed text-gray-600 dark:text-dark-400">
              {{ t(`home.painPoints.items.${key}.desc`) }}
            </p>
          </div>
        </div>

        <!-- Why Choose Us: official subscription vs us -->
        <div class="mb-8 text-center">
          <h2 class="text-2xl font-bold text-gray-900 dark:text-white">
            {{ t('home.comparison.title') }}
          </h2>
        </div>
        <div
          class="mb-16 overflow-x-auto rounded-2xl border border-gray-200/50 bg-white/60 backdrop-blur-sm dark:border-dark-700/50 dark:bg-dark-800/60"
        >
          <table class="w-full min-w-[600px] text-left text-sm">
            <thead>
              <tr class="border-b border-gray-200/50 dark:border-dark-700/50">
                <th class="px-5 py-4 font-medium text-gray-500 dark:text-dark-400">
                  {{ t('home.comparison.headers.feature') }}
                </th>
                <th class="px-5 py-4 font-medium text-gray-500 dark:text-dark-400">
                  {{ t('home.comparison.headers.official') }}
                </th>
                <th class="px-5 py-4 font-medium text-gray-500 dark:text-dark-400">
                  {{ t('home.comparison.headers.thirdParty') }}
                </th>
                <th class="px-5 py-4 font-semibold text-primary-600 dark:text-primary-400">
                  {{ t('home.comparison.headers.us') }}
                </th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="(key, i) in comparisonRows"
                :key="key"
                :class="i < comparisonRows.length - 1 ? 'border-b border-gray-200/50 dark:border-dark-700/50' : ''"
              >
                <td class="px-5 py-4 font-medium text-gray-900 dark:text-white">
                  {{ t(`home.comparison.items.${key}.feature`) }}
                </td>
                <td class="px-5 py-4 text-center text-gray-500 dark:text-dark-400">
                  {{ t(`home.comparison.items.${key}.official`) }}
                </td>
                <td class="px-5 py-4 text-center text-gray-500 dark:text-dark-400">
                  {{ t(`home.comparison.items.${key}.thirdParty`) }}
                </td>
                <td class="px-5 py-4 text-center font-medium text-primary-600 dark:text-primary-400">
                  {{ t(`home.comparison.items.${key}.us`) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <!-- FAQ Accordion -->
        <div class="mb-8 text-center">
          <h2 class="text-2xl font-bold text-gray-900 dark:text-white">
            {{ t('home.faq.title') }}
          </h2>
        </div>
        <div class="mb-16 space-y-3">
          <div
            v-for="key in faqKeys"
            :key="key"
            class="overflow-hidden rounded-xl border border-gray-200/50 bg-white/60 backdrop-blur-sm dark:border-dark-700/50 dark:bg-dark-800/60"
          >
            <button
              class="flex w-full items-center justify-between px-6 py-4 text-left transition-colors hover:bg-gray-50/80 dark:hover:bg-dark-700/40"
              @click="toggleFaq(key)"
            >
              <span class="text-sm font-medium text-gray-900 dark:text-white">
                {{ t(`home.faq.items.${key}.q`) }}
              </span>
              <Icon
                name="chevronDown"
                size="sm"
                class="flex-shrink-0 text-gray-400 transition-transform duration-200 dark:text-dark-500"
                :class="{ 'rotate-180': openFaqItems[key] }"
              />
            </button>
            <div
              v-show="openFaqItems[key]"
              class="border-t border-gray-200/50 px-6 py-4 dark:border-dark-700/50"
            >
              <p class="text-sm leading-relaxed text-gray-600 dark:text-dark-400">
                {{ t(`home.faq.items.${key}.a`) }}
              </p>
            </div>
          </div>
        </div>

        <!-- CTA band -->
        <div
          class="rounded-2xl border border-primary-200/60 bg-gradient-to-br from-primary-50 to-white p-10 text-center backdrop-blur-sm dark:border-primary-800/60 dark:from-dark-800/80 dark:to-dark-900/60"
        >
          <div class="mb-4">
            <RegistrationActionTk class="justify-center" />
          </div>
          <p class="text-base text-gray-600 dark:text-dark-300">
            {{ t('onboarding.subtitle') }}
          </p>
        </div>
      </div>
    </main>

    <main v-else class="relative z-10 flex-1" data-testid="china-export-home">
      <section class="border-b border-gray-200/50 px-5 pb-5 pt-6 dark:border-dark-800/50 sm:px-8 sm:pb-14 sm:pt-8 lg:px-12 lg:pb-20 lg:pt-12">
        <div class="mx-auto grid max-w-7xl items-center gap-4 sm:gap-10 lg:grid-cols-[minmax(0,0.88fr)_minmax(0,1.12fr)] lg:gap-14">
          <div class="max-w-2xl">
            <p class="mb-3 text-sm font-semibold uppercase text-primary-600 dark:text-primary-400 sm:mb-5">
              {{ t('home.chinaExport.eyebrow') }}
            </p>
            <h1
              class="break-keep text-4xl font-semibold leading-[1.05] tracking-normal text-gray-950 dark:text-white sm:text-5xl"
              :class="locale === 'zh' ? 'lg:text-6xl' : 'lg:text-7xl'"
            >
              {{ t('home.chinaExport.heroTitle') }}
            </h1>
            <p class="mt-4 max-w-xl text-lg leading-8 text-gray-600 dark:text-gray-300 sm:mt-6 sm:text-xl">
              {{ t('home.chinaExport.heroSubtitle') }}
            </p>
            <div class="mt-5 flex flex-wrap items-center gap-3 sm:mt-8">
              <a
                :href="primaryCtaUrl"
                class="btn btn-primary px-6 py-3 text-base shadow-lg shadow-primary-500/30"
                data-testid="china-export-primary-cta"
              >
                {{ t('home.chinaExport.startFree') }}
                <Icon name="arrowRight" size="md" class="ml-2" :stroke-width="2" />
              </a>
              <a
                href="/models"
                class="btn btn-secondary px-6 py-3 text-base"
              >
                {{ t('home.chinaExport.browseModels') }}
              </a>
            </div>
            <p class="mt-3 text-sm text-gray-500 dark:text-gray-400 sm:mt-4">
              {{ t('home.chinaExport.noCard') }}
            </p>
          </div>

          <figure class="overflow-hidden rounded-lg bg-dark-950 shadow-2xl shadow-primary-950/20" data-testid="seedance-proof">
            <div class="relative aspect-video overflow-hidden">
              <video
                ref="seedanceVideo"
                class="h-full w-full object-cover motion-reduce:hidden"
                :src="seedanceProof.videoUrl"
                :poster="seedanceProof.posterUrl"
                autoplay
                muted
                loop
                playsinline
                controls
                preload="metadata"
                data-testid="seedance-proof-video"
              ></video>
              <img
                :src="seedanceProof.posterUrl"
                :alt="t('home.chinaExport.proofAlt')"
                class="hidden h-full w-full object-cover motion-reduce:block"
                data-testid="seedance-proof-poster"
              />
              <div class="pointer-events-none absolute left-4 top-4 rounded bg-black/75 px-2.5 py-1 text-xs font-medium text-white backdrop-blur-sm">
                {{ t('home.chinaExport.proofBadge') }}
              </div>
            </div>
            <figcaption class="flex flex-col gap-1 px-4 py-2 text-sm text-white/80 sm:flex-row sm:items-center sm:justify-between sm:py-3">
              <span>{{ t('home.chinaExport.proofCaption') }}</span>
              <a
                :href="seedanceProof.sourceUrl"
                target="_blank"
                rel="noopener noreferrer"
                class="pointer-events-auto text-white underline decoration-white/40 underline-offset-4 hover:decoration-white"
              >
                {{ t('home.chinaExport.proofSource') }}
              </a>
            </figcaption>
          </figure>
        </div>
      </section>

      <section class="px-5 pb-16 pt-6 sm:px-8 sm:pt-12 lg:px-12 lg:py-20" aria-labelledby="china-models-title">
        <div class="mx-auto max-w-7xl">
          <div class="max-w-2xl">
            <p class="text-sm font-semibold uppercase text-primary-600 dark:text-primary-400" data-testid="china-models-eyebrow">{{ t('home.chinaExport.modelsEyebrow') }}</p>
            <h2 id="china-models-title" class="mt-3 text-3xl font-semibold tracking-normal text-gray-950 dark:text-white sm:text-4xl">
              {{ t('home.chinaExport.modelsTitle') }}
            </h2>
            <p class="mt-4 text-base leading-7 text-gray-600 dark:text-gray-300">
              {{ t('home.chinaExport.modelsSubtitle') }}
            </p>
          </div>

          <div class="mt-10 grid gap-3 md:grid-cols-2 lg:grid-cols-4" data-testid="china-model-list">
            <div
              v-for="(model, index) in chinaModelCards"
              :key="model.name"
              class="flex min-h-[132px] items-start gap-4 rounded-lg border border-gray-200/50 bg-white/60 p-5 backdrop-blur-sm dark:border-dark-700/50 dark:bg-dark-800/60"
              :data-model-order="index + 1"
            >
              <span class="flex h-10 w-10 shrink-0 items-center justify-center rounded-md text-sm font-bold text-white" :class="model.color">
                {{ model.glyph }}
              </span>
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                  <h3 class="text-base font-semibold text-gray-950 dark:text-white">{{ model.name }}</h3>
                  <span v-if="index < 2" class="rounded bg-primary-50 px-2 py-0.5 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300">
                    {{ t('home.chinaExport.featured') }}
                  </span>
                </div>
                <p class="mt-2 text-sm leading-6 text-gray-600 dark:text-gray-300">{{ t(model.descriptionKey) }}</p>
              </div>
            </div>
          </div>
        </div>
      </section>

      <section class="border-y border-gray-200/50 bg-white/60 px-5 py-16 backdrop-blur-sm dark:border-dark-800/50 dark:bg-dark-800/60 sm:px-8 lg:px-12 lg:py-20" aria-labelledby="verify-key-title">
        <div class="mx-auto grid max-w-7xl gap-10 lg:grid-cols-[minmax(0,0.72fr)_minmax(0,1.28fr)] lg:gap-16">
          <div class="min-w-0">
            <p class="text-sm font-semibold uppercase text-primary-600 dark:text-primary-400">{{ t('home.chinaExport.verifyEyebrow') }}</p>
            <h2 id="verify-key-title" class="mt-3 text-3xl font-semibold tracking-normal text-gray-950 dark:text-white sm:text-4xl">
              {{ t('home.chinaExport.verifyTitle') }}
            </h2>
            <p class="mt-4 text-base leading-7 text-gray-600 dark:text-gray-300">
              {{ t('home.chinaExport.verifyDescription') }}
            </p>
            <a :href="primaryCtaUrl" class="mt-7 inline-flex items-center font-semibold text-primary-600 hover:underline dark:text-primary-400">
              {{ t('home.chinaExport.verifyCta') }}
              <Icon name="arrowRight" size="sm" class="ml-2" />
            </a>
          </div>

          <div class="tk-cm-compat-panel min-w-0 w-full max-w-[540px] rounded-xl border bg-white p-6 lg:justify-self-end dark:border-dark-700 dark:bg-dark-900" data-testid="china-export-sdk-matrix">
            <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-100 pb-4 dark:border-dark-800">
              <p class="text-sm font-semibold text-gray-900 dark:text-white">
                {{ locale === 'zh' ? '原生 SDK 与主流支付方式' : 'Native SDKs & Real Payment Rails' }}
              </p>
              <span class="rounded-full px-2.5 py-0.5 text-xs font-semibold" style="background-color: #fff1eb; color: #c2410c;">
                {{ locale === 'zh' ? '0% 充值手续费' : '0% Top-Up Fee' }}
              </span>
            </div>
            <div class="mt-4 grid gap-3 sm:grid-cols-2">
              <div class="rounded-lg border border-gray-200/80 bg-gray-50/70 p-3.5 dark:border-dark-700 dark:bg-dark-800/60">
                <p class="text-xs font-semibold text-gray-900 dark:text-white">OpenAI &amp; Anthropic SDK</p>
                <p class="mt-1 text-xs leading-5 text-gray-600 dark:text-dark-400">
                  {{ locale === 'zh' ? '标准接口语义，适配主流 CLI 与 IDE 编程助手' : 'Drop-in compatibility for Python, Node.js, Cursor & Claude Code' }}
                </p>
              </div>
              <div class="rounded-lg border border-gray-200/80 bg-gray-50/70 p-3.5 dark:border-dark-700 dark:bg-dark-800/60">
                <p class="text-xs font-semibold text-gray-900 dark:text-white">Stripe · Airwallex</p>
                <p class="mt-1 text-xs leading-5 text-gray-600 dark:text-dark-400">
                  {{ locale === 'zh' ? '支持国际信用卡与主流电子钱包安全结算' : 'Cards & supported local rails — credits never expire' }}
                </p>
              </div>
            </div>
            <div class="mt-4 rounded-lg border border-dashed border-gray-200 px-4 py-3 text-xs text-gray-600 dark:border-dark-700 dark:text-dark-300">
              {{ locale === 'zh' ? '专属接入地址与 API 密钥仅在登录后于控制台签发与复制。' : 'Your private endpoint URL and API keys are issued inside the console after sign in.' }}
            </div>
          </div>
        </div>
      </section>

      <section class="px-5 py-16 sm:px-8 lg:px-12 lg:py-20" aria-labelledby="china-faq-title">
        <div class="mx-auto grid max-w-7xl gap-10 lg:grid-cols-[minmax(0,0.65fr)_minmax(0,1.35fr)] lg:gap-16">
          <div>
            <p class="text-sm font-semibold uppercase text-primary-600 dark:text-primary-400">{{ t('home.chinaExport.faqEyebrow') }}</p>
            <h2 id="china-faq-title" class="mt-3 text-3xl font-semibold tracking-normal text-gray-950 dark:text-white sm:text-4xl">
              {{ t('home.chinaExport.faqTitle') }}
            </h2>
            <a :href="primaryCtaUrl" class="mt-7 inline-flex items-center font-semibold text-primary-600 hover:underline dark:text-primary-400">
              {{ t('home.chinaExport.startFree') }}
              <Icon name="arrowRight" size="sm" class="ml-2" />
            </a>
            <p class="mt-3 max-w-sm text-sm leading-6 text-gray-500 dark:text-gray-400">
              {{ t('home.chinaExport.noCard') }}
            </p>
          </div>

          <div class="divide-y divide-gray-200/50 border-y border-gray-200/50 dark:divide-dark-700/50 dark:border-dark-700/50">
            <div v-for="key in chinaFaqKeys" :key="key">
              <button
                type="button"
                class="flex min-h-[64px] w-full items-center justify-between gap-4 py-4 text-left"
                :aria-expanded="Boolean(openChinaFaqItems[key])"
                @click="toggleChinaFaq(key)"
              >
                <span class="font-medium text-gray-950 dark:text-white">{{ t(`home.chinaExport.faq.${key}.q`) }}</span>
                <Icon
                  name="chevronDown"
                  size="sm"
                  class="shrink-0 transition-transform"
                  :class="{ 'rotate-180': openChinaFaqItems[key] }"
                />
              </button>
              <p v-show="openChinaFaqItems[key]" class="max-w-3xl pb-5 pr-10 text-sm leading-6 text-gray-600 dark:text-gray-300">
                {{ t(`home.chinaExport.faq.${key}.a`) }}
              </p>
            </div>
          </div>
        </div>
      </section>
    </main>

    <!-- Footer -->
    <footer class="relative z-10 border-t border-gray-200/50 px-6 py-8 dark:border-dark-800/50">
      <div
        class="mx-auto flex max-w-6xl flex-col items-center justify-center gap-4 text-center sm:flex-row sm:text-left"
      >
        <p class="text-sm text-gray-500 dark:text-dark-400">
          &copy; {{ currentYear }} {{ brandName }}. {{ t('home.footer.allRightsReserved') }}
        </p>
        <div class="flex items-center gap-4">
          <a
            v-if="docUrl"
            :href="docUrl"
            target="_blank"
            rel="noopener noreferrer"
            class="text-sm text-gray-500 transition-colors hover:text-gray-700 dark:text-dark-400 dark:hover:text-white"
          >
            {{ t('home.docs') }}
          </a>
        </div>
      </div>
    </footer>
  </div>
</template>

<script setup lang="ts">
import RegistrationActionTk from '@/components/auth/RegistrationActionTk.vue'
import { reactive, computed } from 'vue'
import { useI18n } from 'vue-i18n'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import Icon from '@/components/icons/Icon.vue'
import {
  HOME_PROVIDER_CARDS,
  homeProviderCardClass,
  homeProviderBadgeClass,
  homeProviderBadgeKey,
  homeProviderModalityLabel,
  homeProviderModalityClass,
} from '@/constants/homeProviders.tk'
import {
  CHINA_EXPORT_BRAND,
  type HomepageProfile,
} from '@/features/home/marketProfile.tk'
import { useHomeShell } from '@/features/home/useHomeShell.tk'
import { getActiveFacadeVariant } from '@/utils/theme.tk'

const uiVariant = computed(() => getActiveFacadeVariant())
const isVariantB = computed(() => uiVariant.value === 'b')

const props = withDefaults(defineProps<{
  profile?: HomepageProfile
}>(), {
  profile: 'current',
})

const { t, locale } = useI18n()

const showcaseModels = computed(() =>
  locale?.value === 'zh'
    ? [
        { vendor: 'Anthropic', mode: '对话 / 推理', capability: 'Prompt Cache', desc: '长程代码工程与深度分析主力家族' },
        { vendor: 'OpenAI', mode: '文本 / 图像', capability: 'Tools / Vision', desc: '高并发智能体编排与结构化输出' },
        { vendor: 'Google', mode: '多模态长文', capability: '1M+ Context', desc: '文档、音视频理解与高速推理' },
        { vendor: 'Qwen · DeepSeek', mode: '文本 / 向量', capability: '高性价比', desc: '中文工程与批量工作流主力模型' },
      ]
    : [
        { vendor: 'Anthropic', mode: 'Chat / Thinking', capability: 'Prompt Cache', desc: 'Long-horizon coding & architectural reasoning' },
        { vendor: 'OpenAI', mode: 'Text / Image', capability: 'Tools / Vision', desc: 'High-concurrency agent workflows & JSON output' },
        { vendor: 'Google', mode: 'Multimodal', capability: '1M+ Context', desc: 'Large docs, audio/video analysis & fast turns' },
        { vendor: 'Qwen · DeepSeek', mode: 'Text / Embed', capability: 'Cost-Efficient', desc: 'High-throughput engineering & batch workloads' },
      ],
)
const isChinaExport = computed(() => props.profile === 'china-export')
const brandName = computed(() =>
  isChinaExport.value && siteName.value === 'TokenKey' ? CHINA_EXPORT_BRAND : siteName.value,
)

const CHINA_EXPORT_QUICKSTART = '/quickstart?model=deepseek-flash&protocol=openai'

const primaryCtaUrl = computed(() =>
  isAuthenticated.value
    ? CHINA_EXPORT_QUICKSTART
    : `/register?redirect=${encodeURIComponent(CHINA_EXPORT_QUICKSTART)}`,
)

const seedanceProof = {
  videoUrl: '/seedance-2-5-official-showcase-8b37bc3e.mp4',
  posterUrl: '/seedance-2-5-official-poster-db3ff793.jpg',
  sourceUrl: 'https://seed.bytedance.com/en/seedance2_5',
} as const

const chinaModelCards = [
  { name: 'Qwen & Wan', glyph: 'Q', color: 'bg-amber-600', descriptionKey: 'home.chinaExport.models.qwen' },
  { name: 'HappyHorse', glyph: 'HH', color: 'bg-primary-600', descriptionKey: 'home.chinaExport.models.happyhorse' },
  { name: 'DeepSeek', glyph: 'D', color: 'bg-indigo-600', descriptionKey: 'home.chinaExport.models.deepseek' },
  { name: 'MiniMax', glyph: 'M', color: 'bg-rose-600', descriptionKey: 'home.chinaExport.models.minimax' },
  { name: 'Kimi', glyph: 'K', color: 'bg-violet-600', descriptionKey: 'home.chinaExport.models.kimi' },
  { name: 'GLM', glyph: 'G', color: 'bg-cyan-700', descriptionKey: 'home.chinaExport.models.glm' },
  { name: 'Seedream', glyph: 'SR', color: 'bg-blue-600', descriptionKey: 'home.chinaExport.models.seedream' },
  { name: 'Seedance', glyph: 'SD', color: 'bg-teal-700', descriptionKey: 'home.chinaExport.models.seedance' },
] as const

const chinaFaqKeys = ['models', 'credit', 'data', 'payments'] as const
const openChinaFaqItems = reactive<Record<string, boolean>>({})
function toggleChinaFaq(key: string) {
  openChinaFaqItems[key] = !openChinaFaqItems[key]
}

const heroTitleLines = computed(() => {
  const title = t('home.hero.title')
  if (title === '每一次调用，都是官方品质。') {
    return ['每一次调用，', '都是官方品质。']
  }
  return [title]
})

const heroSubtitleLines = computed(() => {
  const subtitle = t('home.hero.subtitle')
  if (subtitle === '一个 API Key，所有主流 AI 模型。文本、图像、视频。订阅配额，费用可预测。') {
    return ['一个 API Key，所有主流 AI 模型。', '文本、图像、视频。订阅配额，费用可预测。']
  }
  return [subtitle]
})

// Enlarged advantage tags — these carry the core advantages now that the
// three feature cards are gone. Each maps to a home.tags.* i18n key.
const heroTags = [
  { key: 'native-cc', icon: 'terminal', label: 'home.tags.subscriptionToApi' },
  { key: 'fidelity', icon: 'checkCircle', label: 'home.tags.nativeFidelity' },
  { key: 'failover', icon: 'arrowsUpDown', label: 'home.tags.failover' },
  { key: 'multi-platform', icon: 'grid', label: 'home.tags.multiPlatform' },
  { key: 'sticky', icon: 'link', label: 'home.tags.stickySession' },
  { key: 'quota', icon: 'shield', label: 'home.tags.quotaControl' },
] as const

// Moat cards — the three differentiators that need a proof sentence, not a tag.
const heroCards = [
  {
    key: 'native',
    icon: 'terminal',
    gradient: 'from-primary-500 to-primary-600 shadow-primary-500/30',
    title: 'home.cards.native.title',
    desc: 'home.cards.native.desc',
  },
  {
    key: 'stability',
    icon: 'server',
    gradient: 'from-blue-500 to-blue-600 shadow-blue-500/30',
    title: 'home.cards.stability.title',
    desc: 'home.cards.stability.desc',
  },
  {
    key: 'billing',
    icon: 'creditCard',
    gradient: 'from-purple-500 to-purple-600 shadow-purple-500/30',
    title: 'home.cards.billing.title',
    desc: 'home.cards.billing.desc',
  },
] as const

// Static iteration keys for the pain-point / comparison i18n blocks.
const painPointKeys = ['expensive', 'complex', 'unstable', 'noControl'] as const
const comparisonRows = ['unified', 'quota', 'quality', 'multimodal', 'monitoring'] as const

// Use-case cards
const useCaseCards = [
  {
    key: 'aiCoding',
    icon: 'terminal',
    gradient: 'from-primary-500 to-primary-600 shadow-primary-500/30',
    title: 'home.useCases.aiCoding.title',
    desc: 'home.useCases.aiCoding.desc',
  },
  {
    key: 'creativeStudio',
    icon: 'sparkles',
    gradient: 'from-pink-500 to-rose-600 shadow-pink-500/30',
    title: 'home.useCases.creativeStudio.title',
    desc: 'home.useCases.creativeStudio.desc',
  },
  {
    key: 'teamSharing',
    icon: 'users',
    gradient: 'from-blue-500 to-indigo-600 shadow-blue-500/30',
    title: 'home.useCases.teamSharing.title',
    desc: 'home.useCases.teamSharing.desc',
  },
] as const

// FAQ accordion
const faqKeys = ['differ', 'models', 'billing', 'tools', 'trial', 'quotaUp'] as const
const openFaqItems = reactive<Record<string, boolean>>({})
function toggleFaq(key: string) {
  openFaqItems[key] = !openFaqItems[key]
}

const {
  currentYear,
  dashboardPath,
  docUrl,
  isAuthenticated,
  isDark,
  showModelPlazaEntry,
  siteLogo,
  siteName,
  toggleTheme,
  userInitial,
} = useHomeShell()
const headerLogo = computed(() => siteLogo.value)
</script>

<style scoped>
/* Terminal Container */
.terminal-container {
  position: relative;
  display: inline-block;
}

/* Terminal Window */
.terminal-window {
  width: 540px;
  max-width: 100%;
  background: linear-gradient(145deg, #1e293b 0%, #0f172a 100%);
  border-radius: 14px;
  box-shadow:
    0 25px 50px -12px rgba(0, 0, 0, 0.4),
    0 0 0 1px rgba(255, 255, 255, 0.1),
    inset 0 1px 0 rgba(255, 255, 255, 0.1);
  overflow: hidden;
  transform: perspective(1000px) rotateX(2deg) rotateY(-2deg);
  transition: transform 0.3s ease;
}

.terminal-window:hover {
  transform: perspective(1000px) rotateX(0deg) rotateY(0deg) translateY(-4px);
}

/* Terminal Header */
.terminal-header {
  display: grid;
  grid-template-columns: 52px minmax(0, 1fr) 52px;
  align-items: center;
  padding: 12px 16px;
  background: rgba(30, 41, 59, 0.8);
  border-bottom: 1px solid rgba(255, 255, 255, 0.05);
}

.terminal-buttons {
  display: flex;
  gap: 8px;
}

.terminal-buttons span {
  width: 12px;
  height: 12px;
  border-radius: 50%;
}

.btn-close {
  background: #ef4444;
}
.btn-minimize {
  background: #eab308;
}
.btn-maximize {
  background: #22c55e;
}

.terminal-title {
  text-align: center;
  font-size: 12px;
  font-family: ui-monospace, monospace;
  color: #64748b;
}

.terminal-copy-button {
  display: flex;
  width: 32px;
  height: 32px;
  align-items: center;
  justify-content: center;
  justify-self: end;
  border-radius: 6px;
  color: #94a3b8;
  transition: color 0.15s ease, background-color 0.15s ease;
}

.terminal-copy-button:hover {
  color: #fff;
  background: rgba(255, 255, 255, 0.1);
}

/* Terminal Body */
.terminal-body {
  padding: 20px 24px;
  font-family: ui-monospace, 'Fira Code', monospace;
  font-size: 14px;
  line-height: 2;
}

.terminal-command-body {
  margin: 0;
  color: #cbd5e1;
  white-space: pre;
}

.code-line {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  opacity: 0;
  animation: line-appear 0.5s ease forwards;
}

.line-1 {
  animation-delay: 0.3s;
}
.line-2 {
  animation-delay: 0.9s;
}
.line-3 {
  animation-delay: 1.6s;
}
.line-4 {
  animation-delay: 2.3s;
}
.line-5 {
  animation-delay: 3s;
}

@keyframes line-appear {
  from {
    opacity: 0;
    transform: translateY(5px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}

.code-prompt {
  color: #22c55e;
  font-weight: bold;
}
.code-cmd {
  color: #38bdf8;
}
.code-flag {
  color: #a78bfa;
}
.code-url {
  color: #14b8a6;
}
.code-comment {
  color: #64748b;
  font-style: italic;
}
.code-success {
  color: #22c55e;
  background: rgba(34, 197, 94, 0.15);
  padding: 2px 8px;
  border-radius: 4px;
  font-weight: 600;
}
.code-response {
  color: #fbbf24;
}

/* Blinking Cursor */
.cursor {
  display: inline-block;
  width: 8px;
  height: 16px;
  background: #22c55e;
  animation: blink 1s step-end infinite;
}

@keyframes blink {
  0%,
  50% {
    opacity: 1;
  }
  51%,
  100% {
    opacity: 0;
  }
}

/* Dark mode adjustments */
:deep(.dark) .terminal-window {
  box-shadow:
    0 25px 50px -12px rgba(0, 0, 0, 0.6),
    0 0 0 1px rgba(20, 184, 166, 0.2),
    0 0 40px rgba(20, 184, 166, 0.1),
    inset 0 1px 0 rgba(255, 255, 255, 0.1);
}
</style>
