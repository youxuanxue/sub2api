<template>
  <div
    class="tk-vc-shell relative min-h-screen overflow-x-clip"
    :class="`tk-vc-skin-${skinId}`"
    :data-tk-shell="`variant-c-${skinId}`"
  >
    <!-- Ambient designer backgrounds per brand -->
    <div v-if="skinId === '04'" class="pointer-events-none fixed inset-0 overflow-hidden" aria-hidden="true">
      <div class="absolute -left-24 -top-20 h-[440px] w-[440px] rounded-full opacity-55 blur-3xl" style="background: radial-gradient(circle, #ffe4cf 0%, rgba(255,228,207,0) 70%);"></div>
      <div class="absolute -right-20 top-24 h-[520px] w-[520px] rounded-full opacity-50 blur-3xl" style="background: radial-gradient(circle, #e2d8ff 0%, rgba(226,216,255,0) 70%);"></div>
      <div class="absolute bottom-0 left-1/3 h-[360px] w-[360px] rounded-full opacity-35 blur-3xl" style="background: radial-gradient(circle, #d4f7ea 0%, rgba(212,247,234,0) 70%);"></div>
    </div>
    <div v-else-if="skinId === '02'" class="pointer-events-none fixed inset-x-0 top-0 h-44 opacity-75" aria-hidden="true" style="background: linear-gradient(125deg, #dff6f8 0%, #eef9fb 55%, #fff4ec 100%);"></div>

    <!-- ================================================================ -->
    <!-- 1C — TOKENKEY: ZERO SIDEBAR · 15 DIRECT PILLS + ☰ HAMBURGER      -->
    <!-- ================================================================ -->
    <template v-if="skinId === '04'">
      <header class="sticky top-0 z-30 px-2.5 pt-2.5 sm:px-4 lg:px-5">
        <div class="mx-auto max-w-[1540px]">
          <div
            ref="navBarRef"
            class="tk-vc-pill-bar relative flex h-[52px] items-center justify-between gap-2 rounded-full border bg-white/95 px-3 backdrop-blur-md sm:px-4"
            style="border-color: #e6e0f3; box-shadow: 0 8px 26px rgba(91, 61, 245, 0.08);"
          >
            <!-- Brand + Mobile Toggle (clean breathing gap before nav) -->
            <div class="flex min-w-0 shrink-0 items-center gap-2 pr-2 lg:pr-4">
              <button
                type="button"
                class="inline-flex h-8 w-8 items-center justify-center rounded-full border lg:hidden"
                style="border-color: var(--tk-border);"
                :aria-label="t('common.toggleMenu')"
                @click="mobileDrawerOpen = true"
              >
                <Icon name="menu" size="sm" />
              </button>
              <router-link :to="homePath" class="flex items-center gap-2">
                <span class="flex h-7 w-7 shrink-0 items-center justify-center overflow-hidden rounded-full border bg-white" style="border-color: #e6e0f3;">
                  <img v-if="settingsLoaded" :src="siteLogo" alt="Logo" class="h-full w-full object-contain" />
                </span>
                <span class="text-sm font-bold tracking-tight" style="color: #18152e;">{{ siteName }}</span>
              </router-link>
              <VersionBadge v-if="isAdmin" :version="siteVersion" data-testid="vc-admin-version-badge" />
            </div>

            <!-- 15 Direct 1-Click First-Level Links spanning cleanly to ☰ + 🔔 -->
            <nav class="scrollbar-hide hidden min-w-0 flex-1 items-center justify-start gap-0.5 overflow-x-auto lg:flex xl:justify-between" aria-label="Primary">
              <router-link
                v-for="item in activeTopBar.directItems"
                :key="item.path"
                :id="navTourId(item.path)"
                :data-tour="item.path === '/keys' ? 'sidebar-my-keys' : undefined"
                :to="item.path"
                :title="item.label"
                class="shrink-0 whitespace-nowrap rounded-full px-1.5 py-1 text-[11.5px] font-medium transition-all xl:px-2 xl:text-[12px]"
                :style="isRouteActive(item.path, item)
                  ? 'background-color: #5b3df5; color: #ffffff; font-weight: 600; box-shadow: 0 4px 12px rgba(91,61,245,0.26);'
                  : 'color: #464062;'"
                @click="handleNavClick(item.path)"
              >
                {{ navDisplayLabel(item) }}
              </router-link>
            </nav>

            <!-- Compact Icon-Only ☰ Hamburger Trigger (only on 1C Admin Console; User Console folds into DE avatar!) -->
            <template v-if="!fold1COverflowIntoAvatar">
              <button
                v-for="menu in activeTopBar.overflowMenus"
                :key="menu.id"
                type="button"
                :title="menu.label"
                :aria-label="menu.label"
                :data-testid="`vc-overflow-trigger-${menu.id}`"
                class="hidden h-8 w-8 shrink-0 items-center justify-center rounded-full border transition-all lg:inline-flex"
                :style="openMenuId === menu.id || isOverflowMenuActive(menu)
                  ? 'border-color: #5b3df5; background-color: #efeafe; color: #4a2cd9;'
                  : 'border-color: #e5e0f2; background-color: #faf8fe; color: #464062;'"
                @click.stop="toggleOverflowMenu(menu.id)"
              >
                <Icon name="menu" size="sm" />
              </button>

              <!-- Real Click-Open 2-Zone Visual Mega-Menu Popover (ToAPIs / SandBase style) -->
              <template v-for="menu in activeTopBar.overflowMenus" :key="'1c-pop-' + menu.id">
                <div
                  v-if="openMenuId === menu.id"
                  data-testid="vc-overflow-popover"
                  class="absolute right-4 top-[calc(100%+10px)] z-50 w-[490px] max-w-[92vw] overflow-hidden rounded-2xl border bg-white shadow-2xl"
                  style="border-color: #e2dbf2;"
                  @click.stop
                >
                  <div class="relative flex items-center justify-between gap-3 overflow-hidden px-4 py-3" style="background: linear-gradient(120deg, #f3eeff 0%, #fff6ef 60%, #ecfdf5 100%); border-bottom: 1px solid #ece6f7;">
                    <svg viewBox="0 0 280 56" class="pointer-events-none absolute right-0 top-0 h-full w-64 opacity-60" aria-hidden="true">
                      <path d="M0 44 C70 4, 150 54, 280 12" fill="none" stroke="#a78bfa" stroke-width="1.5" />
                      <path d="M0 44 C70 4, 150 54, 280 12" fill="none" stroke="#5b3df5" stroke-width="2.5" stroke-linecap="round" class="tk-beam-glide" style="animation-delay:-1.2s;" />
                    </svg>
                    <div class="relative z-10 min-w-0">
                      <p class="font-mono text-[10px] font-bold uppercase tracking-[0.14em]" style="color: #5b3df5;">EXTENDED MODULES</p>
                      <p class="text-xs font-bold" style="color: #18152e;">{{ menu.label }} · 全部 {{ menu.items.length }} 项模块</p>
                    </div>
                    <button type="button" class="relative z-10 shrink-0 rounded-full bg-white px-2.5 py-1 text-[11px] font-semibold shadow-sm hover:bg-violet-50" style="color: #5b3df5; border: 1px solid #e2dbf2;" @click="openAllModulesFromPopover">
                      全站总览 ({{ totalMappedCount }}) →
                    </button>
                  </div>
                  <div class="grid grid-cols-2 gap-1.5 p-3.5">
                    <router-link
                      v-for="sub in menu.items"
                      :key="sub.path"
                      :to="sub.path"
                      class="flex items-center gap-2.5 rounded-xl border border-transparent px-2.5 py-2 text-xs font-medium transition-all hover:border-[#dfd7f6] hover:bg-violet-50/70"
                      :style="isRouteActive(sub.path) ? 'background-color:#efeafe;color:#4a2cd9;font-weight:700;border-color:#d8cdf9;' : 'color:#2d2846;'"
                      @click="openMenuId = null"
                    >
                      <span class="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg" :style="isRouteActive(sub.path) ? 'background:#5b3df5;color:#fff;' : 'background:#f5f2fc;color:#5b3df5;'">
                        <span v-if="sub.iconSvg" class="h-3.5 w-3.5 [&>svg]:h-full [&>svg]:w-full" v-html="sanitizeSvg(sub.iconSvg)"></span>
                        <Icon v-else :name="toIconName(sub.iconKey)" size="xs" />
                      </span>
                      <span class="truncate">{{ sub.label }}</span>
                    </router-link>
                  </div>
                </div>
              </template>
            </template>

            <!-- Right Compact Utilities (starts directly with 🔔 AnnouncementBell!) -->
            <div class="flex shrink-0 items-center gap-1.5">
              <AnnouncementBell v-if="user" :compact="true" />
              <div class="hidden sm:block">
                <LocaleSwitcher :compact="true" />
              </div>
              <div
                v-if="user"
                :title="formatMoney(availableBalance)"
                class="hidden h-8 items-center rounded-full px-2.5 text-[11px] font-bold tabular-nums md:inline-flex"
                style="background-color: #ecfdf5; color: #047857; border: 1px solid #a7f3d0;"
              >
                {{ formatHeaderMoney(availableBalance) }}
              </div>
              <button
                v-if="isAdmin && !authStore.isSimpleMode"
                type="button"
                class="hidden h-8 items-center rounded-full border px-2.5 text-[11px] font-semibold hover:bg-violet-50 xl:inline-flex"
                style="border-color: #e5e0f2; color: #4a2cd9;"
                @click="toggleScopeMode"
              >
                {{ viewingAdmin ? '个人' : '管理' }}
              </button>
              <div v-if="user" class="relative" ref="dropdownRef">
                <button
                  type="button"
                  :data-testid="fold1COverflowIntoAvatar ? 'vc-overflow-trigger-more' : undefined"
                  :data-tour="viewingAdmin && !authStore.isSimpleMode ? 'sidebar-my-keys' : undefined"
                  class="flex h-8 items-center gap-1.5 rounded-full border bg-white pl-0.5 pr-1 transition-all hover:border-[#5b3df5] 2xl:pr-2"
                  :style="dropdownOpen ? 'border-color: #5b3df5; box-shadow: 0 0 0 3px rgba(91,61,245,0.14);' : 'border-color: #e5e0f2;'"
                  @click.stop="dropdownOpen = !dropdownOpen"
                >
                  <span class="flex h-6 w-6 items-center justify-center overflow-hidden rounded-full text-[11px] font-bold text-white" style="background: linear-gradient(135deg, #5b3df5, #8b5cf6);">
                    <img v-if="avatarUrl" :src="avatarUrl" :alt="displayName" class="h-full w-full object-cover" />
                    <span v-else>{{ userInitials }}</span>
                  </span>
                  <span class="hidden max-w-[78px] truncate text-xs font-semibold 2xl:inline" style="color: #18152e;">{{ displayName }}</span>
                </button>
                <div
                  v-if="dropdownOpen"
                  :data-testid="fold1COverflowIntoAvatar ? 'vc-overflow-popover' : undefined"
                  class="absolute right-0 top-[calc(100%+10px)] z-50 w-72 max-w-[90vw] overflow-hidden rounded-2xl border bg-white shadow-2xl"
                  style="border-color: #e2dbf2;"
                  @click.stop
                >
                  <div class="relative overflow-hidden px-4 py-3.5" style="background: linear-gradient(120deg, #f3eeff 0%, #fff6ef 60%, #ecfdf5 100%); border-bottom: 1px solid #ece6f7;">
                    <svg viewBox="0 0 260 54" class="pointer-events-none absolute right-0 top-0 h-full w-48 opacity-65" aria-hidden="true">
                      <path d="M0 44 C70 4, 150 52, 260 12" fill="none" stroke="#5b3df5" stroke-width="2" stroke-linecap="round" class="tk-beam-glide" style="animation-delay:-1.2s;" />
                    </svg>
                    <div class="relative z-10 flex items-center gap-2.5">
                      <span class="flex h-9 w-9 shrink-0 items-center justify-center overflow-hidden rounded-full text-xs font-bold text-white shadow-sm" style="background: linear-gradient(135deg, #5b3df5, #8b5cf6);">
                        <img v-if="avatarUrl" :src="avatarUrl" :alt="displayName" class="h-full w-full object-cover" />
                        <span v-else>{{ userInitials }}</span>
                      </span>
                      <div class="min-w-0 flex-1">
                        <p class="truncate text-xs font-bold" style="color: #18152e;">{{ displayName }}</p>
                        <p class="truncate text-[11px]" style="color: #5b5578;">{{ user.email }}</p>
                      </div>
                      <span class="shrink-0 rounded-full border border-[#a7f3d0] bg-[#ecfdf5] px-2 py-0.5 font-mono text-[10.5px] font-bold text-[#047857]">
                        {{ formatMoney(availableBalance) }}
                      </span>
                    </div>
                    <p v-if="frozenBalance > 0" class="relative z-10 mt-2 rounded-lg bg-amber-50 px-2.5 py-1 text-[10.5px] font-medium text-amber-800">
                      {{ frozenBalanceLabel }}: {{ formatMoney(frozenBalance) }}
                    </p>
                  </div>
                  <div class="p-2">
                    <p v-if="fold1COverflowIntoAvatar" class="px-2.5 pb-1 pt-0.5 font-mono text-[9.5px] font-bold uppercase tracking-[0.14em]" style="color: #7c7596;">
                      账户与扩展工作区
                    </p>
                    <router-link
                      v-for="item in avatar1CAccountItems"
                      :key="item.path"
                      :to="item.path"
                      class="flex items-center gap-2.5 rounded-xl px-2.5 py-2 text-xs font-medium transition-colors hover:bg-violet-50"
                      :style="isRouteActive(item.path) ? 'background-color:#efeafe;color:#4a2cd9;font-weight:700;' : 'color:#2d2846;'"
                      @click="dropdownOpen = false; handleNavClick(item.path)"
                    >
                      <span class="flex h-6 w-6 shrink-0 items-center justify-center rounded-lg" :style="isRouteActive(item.path) ? 'background:#5b3df5;color:#fff;' : 'background:#f5f2fc;color:#5b3df5;'">
                        <span v-if="item.iconSvg" class="h-3.5 w-3.5 [&>svg]:h-full [&>svg]:w-full" v-html="sanitizeSvg(item.iconSvg)"></span>
                        <Icon v-else :name="toIconName(item.iconKey)" size="xs" />
                      </span>
                      <span class="truncate">{{ item.label }}</span>
                    </router-link>
                    <router-link
                      v-if="modelPlazaEnabled"
                      :to="{ path: '/model-plaza', query: { embedded: '1' } }"
                      class="flex items-center gap-2.5 rounded-xl px-2.5 py-2 text-xs font-medium text-[#2d2846] transition-colors hover:bg-violet-50"
                      @click="dropdownOpen = false"
                    >
                      <span class="flex h-6 w-6 shrink-0 items-center justify-center rounded-lg bg-[#f5f2fc] text-[#5b3df5]">
                        <Icon name="grid" size="xs" />
                      </span>
                      <span class="truncate">{{ t('nav.modelPlaza') }}</span>
                    </router-link>
                    <a
                      v-if="docUrl"
                      :href="docUrl"
                      target="_blank"
                      rel="noopener noreferrer"
                      class="flex items-center gap-2.5 rounded-xl px-2.5 py-2 text-xs font-medium text-[#2d2846] transition-colors hover:bg-violet-50"
                      @click="dropdownOpen = false"
                    >
                      <span class="flex h-6 w-6 shrink-0 items-center justify-center rounded-lg bg-[#f5f2fc] text-[#5b3df5]">
                        <Icon name="book" size="xs" />
                      </span>
                      <span class="truncate">{{ t('nav.docs') }}</span>
                    </a>
                  </div>
                  <div v-if="contactInfo" class="border-t px-3.5 py-2 text-[11px] text-[#5b5578]" style="border-color: #f0ecf8;">
                    {{ t('common.contactSupport') }}: <span class="font-medium text-[#18152e]">{{ contactInfo }}</span>
                  </div>
                  <div class="border-t p-2" style="border-color: #f0ecf8; background-color: #fcfbfe;">
                    <button
                      v-if="fold1COverflowIntoAvatar"
                      type="button"
                      class="mb-1 flex w-full items-center justify-between rounded-xl px-2.5 py-1.5 text-[11px] font-semibold transition-colors hover:bg-violet-50"
                      style="color: #5b3df5;"
                      @click="openAllModulesFromAvatar"
                    >
                      <span>查看全站总览 ({{ totalMappedCount }})</span>
                      <span>→</span>
                    </button>
                    <div class="flex items-center gap-1">
                      <button
                        v-if="showOnboardingButton"
                        type="button"
                        class="flex flex-1 items-center justify-center gap-1.5 rounded-xl px-2 py-1.5 text-[11px] font-medium text-[#464062] hover:bg-violet-50"
                        @click="handleReplayGuide"
                      >
                        <Icon name="sparkles" size="xs" />{{ t('onboarding.restartTour') }}
                      </button>
                      <button type="button" class="flex flex-1 items-center justify-center gap-1.5 rounded-xl px-2 py-1.5 text-[11px] font-semibold text-rose-600 hover:bg-rose-50" @click="handleLogout">
                        <Icon name="arrowRight" size="xs" />{{ t('nav.logout') }}
                      </button>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </header>

      <main class="relative z-10 mx-auto max-w-[1540px] px-3 pb-10 pt-3 sm:px-4 lg:px-5">
        <div v-if="activeMergedParent" class="mb-2.5 flex flex-wrap items-center justify-between gap-2">
          <div class="inline-flex items-center gap-1 rounded-full border bg-white/95 p-1 shadow-xs" style="border-color: #e5e0f2;">
            <router-link
              :to="activeMergedParent.path"
              class="rounded-full px-3 py-1 text-xs font-semibold transition-all"
              :style="isRouteActive(activeMergedParent.path) ? 'background-color: #5b3df5; color: #ffffff;' : 'color: #464062;'"
            >
              数据概览
            </router-link>
            <router-link
              v-for="child in activeMergedParent.mergedChildren"
              :key="child.path"
              :to="child.path"
              class="rounded-full px-3 py-1 text-xs font-semibold transition-all"
              :style="isRouteActive(child.path) ? 'background-color: #5b3df5; color: #ffffff;' : 'color: #464062;'"
            >
              实时运维监控
            </router-link>
          </div>
          <button
            type="button"
            class="hidden rounded-full border bg-white/85 px-2.5 py-0.5 text-[11px] font-medium hover:bg-violet-50 sm:inline-flex"
            style="border-color: #e5e0f2; color: #4a2cd9;"
            @click="allModulesOpen = true"
          >
            全站 {{ totalMappedCount }} 项模块 · 零遗漏
          </button>
        </div>
        <VariantCModuleBanner
          v-else-if="showModuleBanner"
          skin-id="04"
          :title="pageTitle"
          :description="pageDescription"
          :groups="activeGroups"
          :direct-paths="activeTopBar.directItems.map((i) => i.path)"
        />
        <div v-else-if="!hideOuterTitle" class="mb-3 flex flex-wrap items-baseline justify-between gap-2">
          <div class="flex flex-wrap items-baseline gap-2.5">
            <h1 class="text-lg font-bold tracking-tight sm:text-xl" style="color: #18152e;">{{ pageTitle }}</h1>
            <p v-if="pageDescription" class="hidden text-xs sm:inline" style="color: #6b6588;">{{ pageDescription }}</p>
          </div>
          <button
            type="button"
            class="hidden rounded-full border bg-white/85 px-2.5 py-0.5 text-[11px] font-medium hover:bg-violet-50 sm:inline-flex"
            style="border-color: #e5e0f2; color: #4a2cd9;"
            @click="allModulesOpen = true"
          >
            全站 {{ totalMappedCount }} 项模块 · 零遗漏
          </button>
        </div>
        <slot />
      </main>
    </template>

    <!-- ========================================================================= -->
    <!-- 2C — CALLMODEL: 64px DIRECT ICON DOCK + SINGLE CLEAN SKY TOP BAR          -->
    <!-- ========================================================================= -->
    <template v-else-if="skinId === '02'">
      <!-- Desktop 64px Direct Icon Dock -->
      <aside
        class="fixed inset-y-0 left-0 z-30 hidden w-[64px] flex-col items-center border-r bg-white/95 py-2.5 backdrop-blur-md lg:flex"
        style="border-color: #d6eaee;"
      >
        <router-link :to="homePath" class="mb-3 flex h-9 w-9 items-center justify-center overflow-hidden rounded-xl border bg-white shadow-sm" style="border-color: #cfe7eb;">
          <img v-if="settingsLoaded" :src="siteLogo" alt="Logo" class="h-full w-full object-contain" />
        </router-link>

        <nav class="flex flex-1 flex-col items-center gap-1 overflow-y-auto scrollbar-hide px-1" aria-label="Quick dock">
          <router-link
            v-for="item in activeTopBar.directItems.slice(0, 8)"
            :key="item.path"
            :to="item.path"
            class="flex w-[52px] flex-col items-center gap-0.5 rounded-xl py-1.5 text-[9.5px] font-medium leading-tight transition-all"
            :style="isRouteActive(item.path, item)
              ? 'background: linear-gradient(145deg, #00848b 0%, #0ea5b7 100%); color: #ffffff; box-shadow: 0 5px 12px rgba(0,132,139,0.24);'
              : 'color: #4b637a;'"
            :title="item.label"
          >
            <Icon :name="toIconName(item.iconKey)" size="sm" />
            <span class="max-w-full truncate px-0.5">{{ shortDockLabel(item) }}</span>
          </router-link>
        </nav>

        <div class="mt-2 flex flex-col items-center gap-1.5 border-t pt-2.5" style="border-color: #e2f0f3;">
          <button
            type="button"
            class="flex h-9 w-9 items-center justify-center rounded-xl transition-colors hover:bg-cyan-50"
            style="color: #007076;"
            :title="isEn ? 'All Modules' : '全模块目录'"
            @click="allModulesOpen = true"
          >
            <Icon name="grid" size="sm" />
          </button>
          <button
            v-if="isAdmin && !authStore.isSimpleMode"
            type="button"
            class="flex h-8 w-8 items-center justify-center rounded-lg border text-[10px] font-bold hover:bg-orange-50"
            style="border-color: #d6eaee; color: #d94e14;"
            @click="toggleScopeMode"
          >
            {{ viewingAdmin ? 'MY' : 'AD' }}
          </button>
        </div>
      </aside>

      <div class="relative z-10 min-w-0 lg:ml-[64px]">
        <header class="sticky top-0 z-20 border-b bg-white/92 backdrop-blur-md" style="border-color: #cfe4e9;">
          <div ref="navBarRef" class="relative flex h-[54px] items-center justify-between gap-2 px-3 sm:px-5">
            <div class="flex min-w-0 shrink-0 items-center gap-2">
              <button
                type="button"
                class="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border lg:hidden"
                style="border-color: #d4e8ec;"
                :aria-label="t('common.toggleMenu')"
                @click="mobileDrawerOpen = true"
              >
                <Icon name="menu" size="sm" />
              </button>
              <span class="truncate text-sm font-bold" style="color: #0f1f26;">{{ siteName }}</span>
              <VersionBadge v-if="isAdmin" :version="siteVersion" data-testid="vc-admin-version-badge" />
            </div>

            <!-- Single Direct Horizontal Tab Strip (12 direct modules, zero redundant sub-ribbon!) -->
            <nav class="hidden min-w-0 flex-1 items-center gap-0 overflow-x-auto scrollbar-hide px-1 lg:flex" aria-label="Primary">
              <router-link
                v-for="item in activeTopBar.directItems"
                :key="item.path"
                :id="navTourId(item.path)"
                :data-tour="item.path === '/keys' ? 'sidebar-my-keys' : undefined"
                :to="item.path"
                :title="item.label"
                class="relative shrink-0 whitespace-nowrap px-2 py-3 text-[12px] font-medium transition-colors"
                :style="isRouteActive(item.path, item) ? 'color: #006f75; font-weight: 700;' : 'color: #46606b;'"
                @click="handleNavClick(item.path)"
              >
                {{ navDisplayLabel(item) }}
                <span v-if="isRouteActive(item.path, item)" class="absolute inset-x-1.5 bottom-0 h-[2.5px] rounded-full" style="background-color: #d94e14;"></span>
              </router-link>

              <div v-for="menu in activeTopBar.overflowMenus" :key="menu.id" class="relative ml-1 shrink-0">
                <button
                  type="button"
                  :data-testid="`vc-overflow-trigger-${menu.id}`"
                  class="inline-flex items-center gap-1 whitespace-nowrap rounded-full border px-2 py-1 text-[11.5px] font-semibold"
                  :style="openMenuId === menu.id || isOverflowMenuActive(menu)
                    ? 'border-color: #00848b; background-color: #e6f6f7; color: #006f75;'
                    : 'border-color: #d2e7ec; background-color: #f6fbfc; color: #36505c;'"
                  @click.stop="toggleOverflowMenu(menu.id)"
                >
                  <span>{{ menu.label }}</span>
                  <Icon name="chevronDown" size="xs" />
                </button>
              </div>
            </nav>

            <!-- 2-Zone Visual Mega-Menu Popover (ToAPIs / SandBase style) -->
            <template v-for="menu in activeTopBar.overflowMenus" :key="'pop-' + menu.id">
              <div
                v-if="openMenuId === menu.id"
                data-testid="vc-overflow-popover"
                class="absolute right-4 top-[calc(100%+6px)] z-50 w-[500px] max-w-[92vw] overflow-hidden rounded-2xl border bg-white shadow-2xl"
                style="border-color: #c7e3e8;"
                @click.stop
              >
                <div class="relative flex items-center justify-between gap-3 overflow-hidden px-4 py-3" style="background: linear-gradient(115deg, #0b2229 0%, #103a46 100%);">
                  <svg viewBox="0 0 280 56" class="pointer-events-none absolute right-0 top-0 h-full w-64 opacity-80" aria-hidden="true">
                    <path d="M0 42 C80 2, 160 52, 280 14" fill="none" stroke="rgba(103,232,249,0.28)" stroke-width="1.2" />
                    <path d="M0 42 C80 2, 160 52, 280 14" fill="none" stroke="#67e8f9" stroke-width="2.2" stroke-linecap="round" class="tk-beam-glide" style="animation-delay:-0.9s;" />
                    <path d="M0 24 C95 54, 175 4, 280 34" fill="none" stroke="#fb923c" stroke-width="1.8" stroke-linecap="round" class="tk-beam-glide-slow" style="animation-delay:-2.3s;" />
                  </svg>
                  <div class="relative z-10 min-w-0">
                    <p class="font-mono text-[10px] font-bold uppercase tracking-[0.14em] text-[#5ef0f6]">DEVELOPER WORKBENCH</p>
                    <p class="text-xs font-bold text-white">{{ menu.label }}</p>
                  </div>
                  <button type="button" class="relative z-10 shrink-0 rounded-lg bg-[#d94e14] px-2.5 py-1 text-[11px] font-bold text-white hover:bg-[#c2410c]" @click="openAllModulesFromPopover">
                    {{ isEn ? 'All Features' : '全部功能' }} →
                  </button>
                </div>
                <div class="grid grid-cols-2 gap-1.5 p-3.5">
                  <router-link
                    v-for="sub in menu.items"
                    :key="sub.path"
                    :to="sub.path"
                    class="flex items-center gap-2.5 rounded-xl border border-transparent px-2.5 py-2 text-xs font-medium transition-all hover:border-[#c7e3e8] hover:bg-cyan-50/70"
                    :style="isRouteActive(sub.path) ? 'background-color:#e6f6f7;color:#006f75;font-weight:700;border-color:#9dd6de;' : 'color:#18303b;'"
                    @click="openMenuId = null"
                  >
                    <span class="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg" :style="isRouteActive(sub.path) ? 'background:#00848b;color:#fff;' : 'background:#edf7f9;color:#00848b;'">
                      <span v-if="sub.iconSvg" class="h-3.5 w-3.5 [&>svg]:h-full [&>svg]:w-full" v-html="sanitizeSvg(sub.iconSvg)"></span>
                      <Icon v-else :name="toIconName(sub.iconKey)" size="xs" />
                    </span>
                    <span class="truncate">{{ sub.label }}</span>
                  </router-link>
                </div>
              </div>
            </template>

            <div class="flex shrink-0 items-center gap-1.5">
              <router-link
                to="/quickstart"
                class="hidden h-8 items-center gap-1 rounded-lg border px-2.5 text-[11px] font-semibold transition-colors hover:bg-cyan-50 xl:inline-flex"
                style="border-color: #cfe4e9; color: #006f75;"
              >
                <Icon name="terminal" size="xs" />
                <span>{{ isEn ? 'SDK Docs' : '开发文档' }}</span>
              </router-link>
              <div
                v-if="user"
                :title="formatMoney(availableBalance)"
                class="hidden h-8 items-center gap-1.5 rounded-lg px-2.5 font-mono text-[11px] font-bold tabular-nums text-white sm:inline-flex"
                style="background-color: #0b2229;"
              >
                <span class="text-[11px] font-medium uppercase tracking-wider text-cyan-200">{{ isEn ? 'Credit' : '额度' }}</span>
                <span>{{ formatHeaderMoney(availableBalance) }}</span>
              </div>
              <div class="hidden sm:block">
                <LocaleSwitcher :compact="true" />
              </div>
              <AnnouncementBell v-if="user" :compact="true" />
              <div v-if="user" class="relative" ref="dropdownRef">
                <button
                  type="button"
                  :data-tour="viewingAdmin && !authStore.isSimpleMode ? 'sidebar-my-keys' : undefined"
                  class="flex h-8 items-center gap-1.5 rounded-lg border bg-white p-0.5"
                  style="border-color: #d4e8ec;"
                  @click="dropdownOpen = !dropdownOpen"
                >
                  <span class="flex h-6 w-6 items-center justify-center overflow-hidden rounded-md text-[11px] font-bold text-white" style="background-color: #d94e14;">
                    <img v-if="avatarUrl" :src="avatarUrl" :alt="displayName" class="h-full w-full object-cover" />
                    <span v-else>{{ userInitials }}</span>
                  </span>
                </button>
                <div v-if="dropdownOpen" class="dropdown right-0 mt-2 w-56">
                  <div class="border-b border-gray-100 px-3 py-2 text-xs">
                    <p class="font-semibold text-gray-900">{{ displayName }}</p>
                    <p class="truncate text-gray-500">{{ user.email }}</p>
                    <p v-if="frozenBalance > 0" class="mt-1 text-[11px] font-medium text-amber-700">
                      {{ frozenBalanceLabel }}: {{ formatMoney(frozenBalance) }}
                    </p>
                  </div>
                  <router-link to="/profile" class="dropdown-item" @click="dropdownOpen = false"><Icon name="user" size="sm" />{{ t('nav.profile') }}</router-link>
                  <router-link to="/keys" class="dropdown-item" @click="dropdownOpen = false"><Icon name="key" size="sm" />{{ t('nav.apiKeys') }}</router-link>
                  <router-link v-if="modelPlazaEnabled" :to="{ path: '/model-plaza', query: { embedded: '1' } }" class="dropdown-item" @click="dropdownOpen = false"><Icon name="grid" size="sm" />{{ t('nav.modelPlaza') }}</router-link>
                  <a v-if="docUrl" :href="docUrl" target="_blank" rel="noopener noreferrer" class="dropdown-item" @click="dropdownOpen = false"><Icon name="book" size="sm" />{{ t('nav.docs') }}</a>
                  <div v-if="contactInfo" class="border-t border-gray-100 px-3 py-1.5 text-[11px] text-gray-500">
                    {{ t('common.contactSupport') }}: <span class="font-medium text-gray-700">{{ contactInfo }}</span>
                  </div>
                  <button v-if="showOnboardingButton" type="button" class="dropdown-item w-full" @click="handleReplayGuide"><Icon name="sparkles" size="sm" />{{ t('onboarding.restartTour') }}</button>
                  <button type="button" class="dropdown-item w-full text-red-600" @click="handleLogout"><Icon name="arrowRight" size="sm" />{{ t('nav.logout') }}</button>
                </div>
              </div>
            </div>
          </div>
        </header>

        <main class="mx-auto max-w-[1520px] px-4 pb-10 pt-3.5 sm:px-5 lg:px-6">
          <div v-if="activeMergedParent" class="mb-2.5 flex flex-wrap items-center gap-2">
            <div class="inline-flex items-center gap-1 rounded-xl border bg-white p-1" style="border-color: #c7e3e8;">
              <router-link
                :to="activeMergedParent.path"
                class="rounded-lg px-3 py-1 text-xs font-semibold transition-all"
                :style="isRouteActive(activeMergedParent.path) ? 'background-color: #00848b; color: #ffffff;' : 'color: #36505c;'"
              >
                Overview
              </router-link>
              <router-link
                v-for="child in activeMergedParent.mergedChildren"
                :key="child.path"
                :to="child.path"
                class="rounded-lg px-3 py-1 text-xs font-semibold transition-all"
                :style="isRouteActive(child.path) ? 'background-color: #00848b; color: #ffffff;' : 'color: #36505c;'"
              >
                Live Telemetry
              </router-link>
            </div>
          </div>
          <VariantCModuleBanner
            v-else-if="showModuleBanner"
            skin-id="02"
            :title="pageTitle"
            :description="pageDescription"
            :groups="activeGroups"
            :direct-paths="activeTopBar.directItems.map((i) => i.path)"
          />
          <div v-else-if="!hideOuterTitle" class="mb-3 flex flex-wrap items-baseline justify-between gap-2">
            <div class="flex flex-wrap items-baseline gap-2.5">
              <h1 class="text-lg font-bold tracking-tight sm:text-xl" style="color: #0f1f26;">{{ pageTitle }}</h1>
              <p v-if="pageDescription" class="hidden text-xs sm:inline" style="color: #4b637a;">{{ pageDescription }}</p>
            </div>
          </div>
          <slot />
        </main>
      </div>
    </template>

    <!-- ========================================================================= -->
    <!-- 3C — CN ENTERPRISE: RIVIERA SAPPHIRE MASTHEAD + PURE WHITE TAB STRIP      -->
    <!-- ========================================================================= -->
    <template v-else>
      <header class="sticky top-0 z-30 shadow-sm">
        <!-- Row 1: Deep Royal Sapphire Gradient Masthead with Animated Light-Beam Arc -->
        <div
          data-testid="vc3-masthead-row"
          class="relative z-20"
          style="background: linear-gradient(112deg, #07193f 0%, #0e2d6d 52%, #1d4ed8 100%);"
        >
          <div class="pointer-events-none absolute inset-0 overflow-hidden" aria-hidden="true">
            <svg
              viewBox="0 0 1440 52"
              preserveAspectRatio="none"
              class="h-full w-full opacity-55"
            >
              <path d="M-40 44 C280 -8, 620 62, 980 14 C1180 -10, 1340 28, 1480 8" fill="none" stroke="rgba(147,197,253,0.18)" stroke-width="1.2" />
              <path d="M-40 44 C280 -8, 620 62, 980 14 C1180 -10, 1340 28, 1480 8" fill="none" stroke="#38bdf8" stroke-width="2" stroke-linecap="round" class="tk-beam-glide" style="animation-delay:-1.4s;" />
              <path d="M-40 16 C320 56, 740 -6, 1120 38 C1280 54, 1380 22, 1480 28" fill="none" stroke="#fbbf24" stroke-width="1.5" stroke-linecap="round" opacity="0.85" class="tk-beam-glide-slow" style="animation-delay:-3.1s;" />
            </svg>
          </div>

          <div class="relative z-10 mx-auto flex h-12 max-w-[1520px] items-center justify-between gap-3 px-4 sm:px-6">
            <div class="flex min-w-0 items-center gap-2.5">
              <button
                type="button"
                class="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-md border border-white/25 bg-white/10 text-white lg:hidden"
                :aria-label="t('common.toggleMenu')"
                @click="mobileDrawerOpen = true"
              >
                <Icon name="menu" size="sm" />
              </button>
              <router-link :to="homePath" class="flex min-w-0 items-center gap-2.5">
                <span class="flex h-7 w-7 shrink-0 items-center justify-center overflow-hidden rounded-lg border border-amber-300/60 bg-white/95 p-0.5 shadow-sm">
                  <img v-if="settingsLoaded" :src="siteLogo" alt="Logo" class="h-full w-full object-contain" />
                </span>
                <span class="truncate text-xs font-bold uppercase tracking-[0.12em] text-white">{{ siteName }}</span>
                <span class="hidden text-[10px] tracking-[0.1em] text-blue-200/90 md:inline">· RIVIERA ENTERPRISE COMPUTE</span>
              </router-link>
              <VersionBadge v-if="isAdmin" :version="siteVersion" tone="dark" data-testid="vc-admin-version-badge" />
            </div>

            <div class="flex shrink-0 items-center gap-1.5">
              <span class="hidden h-7 items-center gap-1.5 rounded-md border border-emerald-400/40 bg-[#07193f]/70 px-2.5 text-[11px] font-medium text-emerald-200 backdrop-blur-sm xl:inline-flex">
                <span class="h-1.5 w-1.5 rounded-full bg-emerald-400"></span>
                节点状态：在线
              </span>
              <button
                v-if="isAdmin && !authStore.isSimpleMode"
                type="button"
                class="hidden h-7 items-center rounded-md border border-white/25 bg-[#07193f]/70 px-2.5 text-[11px] font-medium text-blue-100 backdrop-blur-sm transition-colors hover:bg-white/20 hover:text-white md:inline-flex"
                @click="toggleScopeMode"
              >
                {{ viewingAdmin ? '租户端' : '管理端' }}
              </button>
              <button
                type="button"
                class="hidden h-7 items-center rounded-md border border-amber-300/45 bg-[#07193f]/70 px-2.5 text-[11px] font-medium text-amber-200 backdrop-blur-sm transition-colors hover:bg-amber-400/20 sm:inline-flex"
                @click="allModulesOpen = true"
              >
                功能索引
              </button>
              <span
                v-if="user"
                :title="formatMoney(availableBalance)"
                class="hidden h-7 items-center rounded-md border border-amber-300/35 bg-[#07193f]/70 px-2.5 font-mono text-[11px] font-semibold tabular-nums text-amber-200 backdrop-blur-sm md:inline-flex"
              >
                账户额度：{{ formatHeaderMoney(availableBalance) }}
              </span>
              <AnnouncementBell v-if="user" tone="dark" :compact="true" />
              <div class="hidden sm:block">
                <LocaleSwitcher tone="dark" :compact="true" />
              </div>
              <div v-if="user" class="relative" ref="dropdownRef">
                <button
                  type="button"
                  :data-tour="viewingAdmin && !authStore.isSimpleMode ? 'sidebar-my-keys' : undefined"
                  class="flex h-7 items-center gap-1.5 rounded-md border border-white/25 bg-[#07193f]/70 px-1.5 text-white backdrop-blur-sm transition-colors hover:bg-white/20"
                  @click="dropdownOpen = !dropdownOpen"
                >
                  <span class="flex h-5 w-5 items-center justify-center overflow-hidden rounded text-[11px] font-bold text-[#07193f]" style="background-color: #fbbf24;">
                    <img v-if="avatarUrl" :src="avatarUrl" :alt="displayName" class="h-full w-full object-cover" />
                    <span v-else>{{ userInitials }}</span>
                  </span>
                  <span class="hidden max-w-[84px] truncate text-[11px] font-medium text-white md:inline">{{ displayName }}</span>
                </button>
                <div v-if="dropdownOpen" class="dropdown right-0 mt-2 w-56">
                  <div class="border-b border-gray-100 px-3 py-2 text-xs">
                    <p class="font-semibold text-gray-900">{{ displayName }}</p>
                    <p class="truncate text-gray-500">{{ user.email }}</p>
                    <p v-if="frozenBalance > 0" class="mt-1 text-[11px] font-medium text-amber-700">
                      {{ frozenBalanceLabel }}: {{ formatMoney(frozenBalance) }}
                    </p>
                  </div>
                  <router-link to="/profile" class="dropdown-item" @click="dropdownOpen = false"><Icon name="user" size="sm" />{{ t('nav.profile') }}</router-link>
                  <router-link to="/keys" class="dropdown-item" @click="dropdownOpen = false"><Icon name="key" size="sm" />{{ t('nav.apiKeys') }}</router-link>
                  <router-link v-if="modelPlazaEnabled" :to="{ path: '/model-plaza', query: { embedded: '1' } }" class="dropdown-item" @click="dropdownOpen = false"><Icon name="grid" size="sm" />{{ t('nav.modelPlaza') }}</router-link>
                  <a v-if="docUrl" :href="docUrl" target="_blank" rel="noopener noreferrer" class="dropdown-item" @click="dropdownOpen = false"><Icon name="book" size="sm" />{{ t('nav.docs') }}</a>
                  <div v-if="contactInfo" class="border-t border-gray-100 px-3 py-1.5 text-[11px] text-gray-500">
                    {{ t('common.contactSupport') }}: <span class="font-medium text-gray-700">{{ contactInfo }}</span>
                  </div>
                  <button v-if="showOnboardingButton" type="button" class="dropdown-item w-full" @click="handleReplayGuide"><Icon name="sparkles" size="sm" />{{ t('onboarding.restartTour') }}</button>
                  <button type="button" class="dropdown-item w-full text-red-600" @click="handleLogout"><Icon name="arrowRight" size="sm" />{{ t('nav.logout') }}</button>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Row 2: Crisp Pure-White Numbered Direct Strip -->
        <div ref="navBarRef" class="relative border-b bg-white" style="border-color: #d7e3f6; box-shadow: 0 4px 14px rgba(13, 38, 92, 0.04);">
          <div class="mx-auto flex max-w-[1520px] items-center justify-between gap-2 px-4 sm:px-6">
            <nav class="scrollbar-hide flex min-w-0 flex-1 items-center gap-0 overflow-x-auto" aria-label="Primary">
              <router-link
                v-for="(item, idx) in activeTopBar.directItems"
                :key="item.path"
                :id="navTourId(item.path)"
                :data-tour="item.path === '/keys' ? 'sidebar-my-keys' : undefined"
                :to="item.path"
                :title="item.label"
                class="relative flex shrink-0 items-center gap-1 whitespace-nowrap px-2 py-2.5 text-[11.5px] transition-colors xl:px-2.5 xl:text-[12px]"
                :style="isRouteActive(item.path, item) ? 'color: #1d4ed8; font-weight: 700; background-color: #eff5ff;' : 'color: #334155;'"
                @click="handleNavClick(item.path)"
              >
                <span class="font-mono text-[10px] font-semibold" :style="isRouteActive(item.path, item) ? 'color: #1d4ed8;' : 'color: #94a3b8;'">{{ String(idx + 1).padStart(2, '0') }}</span>
                <span>{{ navDisplayLabel(item) }}</span>
                <span v-if="isRouteActive(item.path, item)" class="absolute inset-x-0 bottom-0 h-[2.5px]" style="background: linear-gradient(90deg, #1d4ed8 0%, #f59e0b 100%);"></span>
              </router-link>

              <button
                v-for="(menu, mIdx) in activeTopBar.overflowMenus"
                :key="menu.id"
                type="button"
                :data-testid="`vc-overflow-trigger-${menu.id}`"
                class="flex shrink-0 items-center gap-1 whitespace-nowrap border-l px-2.5 py-2.5 text-[11.5px] font-semibold transition-colors xl:text-[12px]"
                style="border-color: #e2eaf8;"
                :class="openMenuId === menu.id || isOverflowMenuActive(menu) ? 'bg-[#1d4ed8] text-white' : 'text-[#0c1b3a] hover:bg-[#eff5ff]'"
                @click.stop="toggleOverflowMenu(menu.id)"
              >
                <span class="font-mono text-[10px] opacity-75">{{ String(activeTopBar.directItems.length + mIdx + 1).padStart(2, '0') }}</span>
                <span>{{ menu.label }}</span>
                <Icon name="chevronDown" size="xs" />
              </button>
            </nav>
          </div>

          <!-- 2-Zone Sapphire Visual Mega-Menu Popover -->
          <template v-for="menu in activeTopBar.overflowMenus" :key="'wpop-' + menu.id">
            <div
              v-if="openMenuId === menu.id"
              data-testid="vc-overflow-popover"
              class="absolute right-6 top-full z-50 w-[500px] max-w-[92vw] overflow-hidden rounded-b-xl border border-t-0 bg-white shadow-2xl"
              style="border-color: #c7d7f4;"
              @click.stop
            >
              <div class="relative flex items-center justify-between gap-3 overflow-hidden px-4 py-3" style="background: linear-gradient(112deg, #07193f 0%, #163d8f 100%);">
                <svg viewBox="0 0 280 56" class="pointer-events-none absolute right-0 top-0 h-full w-60 opacity-75" aria-hidden="true">
                  <path d="M0 44 C80 4, 160 52, 280 12" fill="none" stroke="#38bdf8" stroke-width="2" stroke-linecap="round" class="tk-beam-glide" style="animation-delay:-1.5s;" />
                  <path d="M0 18 C90 48, 175 4, 280 30" fill="none" stroke="#fbbf24" stroke-width="1.6" stroke-linecap="round" class="tk-beam-glide-slow" style="animation-delay:-2.9s;" />
                </svg>
                <div class="relative z-10">
                  <p class="font-mono text-[10px] font-bold uppercase tracking-[0.14em] text-amber-300">ENTERPRISE DIRECTORY</p>
                  <p class="text-xs font-bold text-white">{{ menu.label }}</p>
                </div>
                <button type="button" class="relative z-10 rounded-md bg-amber-400 px-2.5 py-1 text-[11px] font-bold text-[#07193f] hover:bg-amber-300" @click="openAllModulesFromPopover">
                  打开功能索引 →
                </button>
              </div>
              <div class="grid grid-cols-2 gap-1.5 p-3.5">
                <router-link
                  v-for="(sub, si) in menu.items"
                  :key="sub.path"
                  :to="sub.path"
                  class="flex items-center gap-2 rounded-lg border px-2.5 py-2 text-xs font-medium transition-colors hover:border-[#93b4f5] hover:bg-[#f2f6ff]"
                  :style="isRouteActive(sub.path)
                    ? 'border-color: #1d4ed8; background-color: #1d4ed8; color: #ffffff;'
                    : 'border-color: #e2eaf8; background-color: #f8faff; color: #0c1b3a;'"
                  @click="openMenuId = null"
                >
                  <span class="font-mono text-[10px] font-bold opacity-75">{{ String(si + 1).padStart(2, '0') }}</span>
                  <span class="truncate">{{ sub.label }}</span>
                </router-link>
              </div>
            </div>
          </template>
        </div>
      </header>

      <main class="mx-auto max-w-[1520px] px-4 pb-10 pt-3.5 sm:px-6">
        <div v-if="activeMergedParent" class="mb-2.5 flex flex-wrap items-center justify-between gap-2 border-b pb-2" style="border-color: #d7e3f6;">
          <div class="inline-flex items-center overflow-hidden rounded-lg border bg-white p-0.5 shadow-sm" style="border-color: #d7e3f6;">
            <router-link
              :to="activeMergedParent.path"
              class="rounded-md px-3 py-1 text-xs font-semibold transition-colors"
              :style="isRouteActive(activeMergedParent.path) ? 'background-color: #1d4ed8; color: #ffffff;' : 'color: #334155;'"
            >
              01.A 运行总览
            </router-link>
            <router-link
              v-for="child in activeMergedParent.mergedChildren"
              :key="child.path"
              :to="child.path"
              class="rounded-md px-3 py-1 text-xs font-semibold transition-colors"
              :style="isRouteActive(child.path) ? 'background-color: #1d4ed8; color: #ffffff;' : 'color: #334155;'"
            >
              01.B 调度态势监控
            </router-link>
          </div>
          <span class="inline-flex items-center gap-1.5 rounded-full border border-[#d7e3f6] bg-white px-2.5 py-0.5 font-mono text-[10px] font-semibold uppercase tracking-[0.12em] text-[#1d4ed8]">
            <span class="h-1.5 w-1.5 rounded-full bg-[#f59e0b]"></span>
            管理台账
          </span>
        </div>
        <VariantCModuleBanner
          v-else-if="showModuleBanner"
          skin-id="03"
          :title="pageTitle"
          :description="pageDescription"
          :groups="activeGroups"
          :direct-paths="activeTopBar.directItems.map((i) => i.path)"
        />
        <div v-else-if="!hideOuterTitle" class="mb-3 flex flex-wrap items-baseline justify-between gap-2 border-b pb-2" style="border-color: #d7e3f6;">
          <div class="flex items-baseline gap-3">
            <h1 class="text-xl font-bold tracking-tight" style="color: #0c1b3a;">
              {{ pageTitle }}
            </h1>
            <p v-if="pageDescription" class="hidden text-xs sm:inline" style="color: #475b7c;">{{ pageDescription }}</p>
          </div>
          <span class="inline-flex items-center gap-1.5 rounded-full border border-[#d7e3f6] bg-white px-2.5 py-0.5 font-mono text-[10px] font-semibold uppercase tracking-[0.12em] text-[#1d4ed8]">
            <span class="h-1.5 w-1.5 rounded-full bg-[#f59e0b]"></span>
            {{ viewingAdmin ? '管理台账' : '工作台台账' }}
          </span>
        </div>
        <slot />
      </main>
    </template>

    <!-- ========================================================================= -->
    <!-- SHARED MOBILE DRAWER (< 1024px)                                           -->
    <!-- ========================================================================= -->
    <div v-if="mobileDrawerOpen" class="fixed inset-0 z-50 lg:hidden">
      <div class="absolute inset-0 bg-black/40" @click="mobileDrawerOpen = false"></div>
      <div class="relative flex h-full w-80 max-w-[85vw] flex-col bg-white p-4 shadow-2xl">
        <div class="mb-4 flex items-center justify-between border-b pb-3">
          <div class="flex min-w-0 items-center gap-2">
            <span class="truncate text-sm font-bold" style="color: var(--tk-ink);">{{ siteName }}</span>
            <VersionBadge v-if="isAdmin" :version="siteVersion" />
          </div>
          <button type="button" class="rounded-md p-1 hover:bg-gray-100" @click="mobileDrawerOpen = false">
            <Icon name="x" size="sm" />
          </button>
        </div>
        <div class="flex-1 space-y-4 overflow-y-auto">
          <div>
            <p class="mb-1.5 px-2 text-xs font-semibold uppercase tracking-wider text-gray-400">
              {{ isEn ? 'Primary' : '一级核心' }}
            </p>
            <div class="space-y-0.5">
              <router-link
                v-for="item in activeTopBar.directItems"
                :key="item.path"
                :to="item.path"
                class="block rounded-lg px-3 py-2 text-sm"
                :class="isRouteActive(item.path) ? 'font-semibold text-white' : 'text-gray-700 hover:bg-gray-100'"
                :style="isRouteActive(item.path) ? 'background-color: var(--tk-primary);' : ''"
                @click="mobileDrawerOpen = false"
              >
                {{ item.label }}
              </router-link>
            </div>
          </div>
          <div v-for="menu in activeTopBar.overflowMenus" :key="menu.id">
            <p class="mb-1.5 px-2 text-xs font-semibold uppercase tracking-wider text-gray-400">{{ menu.label }}</p>
            <div class="space-y-0.5">
              <router-link
                v-for="item in menu.items"
                :key="item.path"
                :to="item.path"
                class="block rounded-lg px-3 py-2 text-sm"
                :class="isRouteActive(item.path) ? 'font-semibold text-white' : 'text-gray-700 hover:bg-gray-100'"
                :style="isRouteActive(item.path) ? 'background-color: var(--tk-primary);' : ''"
                @click="mobileDrawerOpen = false"
              >
                {{ item.label }}
              </router-link>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- ========================================================================= -->
    <!-- SHARED "全模块总览 / Directory" MODAL                                      -->
    <!-- ========================================================================= -->
    <div v-if="allModulesOpen" class="fixed inset-0 z-50 flex items-center justify-center p-4">
      <div class="absolute inset-0 bg-black/45 backdrop-blur-xs" @click="allModulesOpen = false"></div>
      <div class="relative max-h-[85vh] w-full max-w-5xl overflow-y-auto rounded-2xl border bg-white p-6 shadow-2xl" style="border-color: var(--tk-border);">
        <div class="mb-5 flex items-center justify-between border-b pb-3" style="border-color: var(--tk-border);">
          <div>
            <h2 class="text-lg font-bold" style="color: var(--tk-ink);">
              {{ isEn ? 'Complete Module Directory' : '全部功能模块索引' }}
            </h2>
            <p class="text-xs" style="color: var(--tk-sub-ink);">
              {{ isEn ? 'All routes mapped 1:1 with zero feature loss.' : '一级高频直达 + 次级收敛抽屉，上游未来新增模块自动入账。' }}
            </p>
          </div>
          <button type="button" class="rounded-lg border p-1.5 hover:bg-gray-50" @click="allModulesOpen = false">
            <Icon name="x" size="sm" />
          </button>
        </div>

        <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <div v-for="grp in activeGroups" :key="grp.id" class="rounded-xl border p-4" style="border-color: var(--tk-border); background-color: var(--tk-canvas);">
            <p class="mb-2 flex items-center gap-2 text-xs font-bold uppercase tracking-wider" style="color: var(--tk-primary-ink);">
              <span class="font-mono">{{ grp.indexLabel }}</span>
              <span>{{ grp.label }}</span>
            </p>
            <div class="space-y-1">
              <router-link
                v-for="item in grp.items"
                :key="item.path"
                :to="item.path"
                class="flex items-center justify-between rounded-md px-2 py-1.5 text-sm transition-colors hover:bg-white"
                :style="isRouteActive(item.path) ? 'color: var(--tk-primary-ink); font-weight: 600;' : 'color: var(--tk-ink);'"
                @click="allModulesOpen = false"
              >
                <span class="truncate">{{ item.label }}</span>
                <Icon name="chevronRight" size="xs" class="opacity-50" />
              </router-link>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAdminSettingsStore, useAppStore, useAuthStore, useOnboardingStore } from '@/stores'
import AnnouncementBell from '@/components/common/AnnouncementBell.vue'
import LocaleSwitcher from '@/components/common/LocaleSwitcher.vue'
import VersionBadge from '@/components/common/VersionBadge.vue'
import VariantCModuleBanner from './VariantCModuleBanner.tk.vue'
import Icon from '@/components/icons/Icon.vue'
import {
  useConsoleNavigation,
  type ConsoleNavLeaf,
  type ConsoleOverflowMenu,
} from '@/composables/useConsoleNavigation.tk'
import { useBatchImageAccess } from '@/composables/useBatchImageAccess'
import { resolveChromeBrand, resolveFacadeSkinId } from '@/features/home/marketProfile.tk'
import { resolveSiteLogo } from '@/utils/branding'
import { sanitizeSvg } from '@/utils/sanitize'
import { sanitizeUrl } from '@/utils/url'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'
import { resolveRouteMetaKeys } from '@/router/title'
import { applyStoredTheme } from '@/utils/theme.tk'

const route = useRoute()
const router = useRouter()
const { t, locale } = useI18n()
const appStore = useAppStore()
const authStore = useAuthStore()
const adminSettingsStore = useAdminSettingsStore()
const onboardingStore = useOnboardingStore()
const { refreshBatchImageAccess } = useBatchImageAccess()

const { userNavGroups, adminNavGroups, userTopBar, adminTopBar } = useConsoleNavigation()

const hostname = typeof window !== 'undefined' ? window.location.hostname : ''
const skinId = computed(() => resolveFacadeSkinId(hostname))
const isEn = computed(() => locale.value.toLowerCase().startsWith('en'))
const isAdmin = computed(() => authStore.isAdmin)
const user = computed(() => authStore.user)
const settingsLoaded = computed(() => appStore.publicSettingsLoaded)
const siteName = computed(() => resolveChromeBrand(hostname, appStore.siteName))
const siteLogo = computed(() => resolveSiteLogo(appStore.siteLogo))
const siteVersion = computed(() => appStore.siteVersion)
const contactInfo = computed(() => appStore.contactInfo)
const docUrl = computed(() => sanitizeUrl(appStore.docUrl))
const modelPlazaEnabled = computed(() => isFeatureFlagEnabled(FeatureFlags.modelPlaza))
const showOnboardingButton = computed(() => !authStore.isSimpleMode && user.value?.role === 'admin')
const avatarUrl = computed(() =>
  sanitizeUrl(user.value?.avatar_url?.trim() || '', { allowRelative: true, allowDataUrl: true }),
)
const dropdownOpen = ref(false)
const dropdownRef = ref<HTMLElement | null>(null)
const navBarRef = ref<HTMLElement | null>(null)
const openMenuId = ref<string | null>(null)
const mobileDrawerOpen = ref(false)
const allModulesOpen = ref(false)

const viewingAdmin = computed(() => isAdmin.value && route.path.startsWith('/admin'))
const homePath = computed(() => (isAdmin.value ? '/admin/dashboard' : '/dashboard'))
const activeGroups = computed(() => (viewingAdmin.value ? adminNavGroups.value : userNavGroups.value))
const activeTopBar = computed(() => (viewingAdmin.value ? adminTopBar.value : userTopBar.value))
const totalMappedCount = computed(() => activeTopBar.value.totalLeaves)
const fold1COverflowIntoAvatar = computed(() => skinId.value === '04' && !viewingAdmin.value)
const avatar1CAccountItems = computed<ConsoleNavLeaf[]>(() => {
  const list: ConsoleNavLeaf[] = []
  const seen = new Set<string>()
  const push = (leaf: ConsoleNavLeaf) => {
    if (seen.has(leaf.path)) return
    seen.add(leaf.path)
    list.push(leaf)
  }
  push({ path: '/profile', label: t('nav.profile'), iconKey: 'user' })
  if (fold1COverflowIntoAvatar.value) {
    for (const menu of activeTopBar.value.overflowMenus) {
      for (const item of menu.items) {
        push(item)
      }
    }
  }
  push({ path: '/keys', label: t('nav.apiKeys'), iconKey: 'key' })
  return list
})

// Suppress duplicate outer H1 on pages that already ship their own prominent header/toolbar
const hideOuterTitle = computed(() =>
  ['/admin/ops', '/models', '/trust-center', '/admin/trust-report'].some(
    (p) => route.path === p || route.path.startsWith(p + '/'),
  ),
)
// Mount route-aware signature module banner on all inner modules (including /models?view=pricing)
const showModuleBanner = computed(() => {
  if (route.path === '/models') return route.query.view === 'pricing'
  if (['/dashboard', '/admin/dashboard', '/admin/ops', '/trust-center', '/admin/trust-report'].includes(route.path)) {
    return false
  }
  return true
})

function isRouteActive(targetPath: string, item?: ConsoleNavLeaf): boolean {
  const selfActive =
    route.path === targetPath ||
    (targetPath !== '/admin/orders' && route.path.startsWith(targetPath + '/'))
  if (selfActive) return true
  if (item?.mergedChildren?.length) {
    return item.mergedChildren.some((child) => isRouteActive(child.path))
  }
  return false
}

const activeMergedParent = computed(
  () =>
    activeTopBar.value.directItems.find(
      (item) => item.mergedChildren?.length && isRouteActive(item.path, item),
    ) || null,
)

function isOverflowMenuActive(menu: ConsoleOverflowMenu): boolean {
  return menu.items.some((item) => isRouteActive(item.path))
}

function toggleOverflowMenu(id: string) {
  openMenuId.value = openMenuId.value === id ? null : id
}

function openAllModulesFromPopover() {
  openMenuId.value = null
  allModulesOpen.value = true
}

function openAllModulesFromAvatar() {
  dropdownOpen.value = false
  allModulesOpen.value = true
}

function navDisplayLabel(item: ConsoleNavLeaf): string {
  // Preserve persona-specific labels on 2C (devcloud) and 3C (govcompute)
  if (skinId.value !== '04' || !isEn.value) return item.label
  const enCompact: Record<string, string> = {
    '/dashboard': 'Dashboard',
    '/models': 'Models',
    '/studio': 'Studio',
    '/trust-center': 'Trust & Eval',
    '/keys': 'API Keys',
    '/quickstart': 'Quickstart',
    '/usage': 'Usage',
    '/available-channels': 'Channels',
    '/monitor': 'Status',
    '/purchase': 'Top-Up',
    '/subscriptions': 'Plans',
    '/orders': 'Orders',
    '/admin/dashboard': 'Dashboard',
    '/admin/ops': 'Ops',
    '/admin/trust-report': 'Trust & Eval',
    '/admin/accounts': 'Accounts',
    '/admin/supplier-sources': 'Suppliers',
    '/admin/channels/pricing': 'Pricing',
    '/admin/channels/monitor': 'Monitor',
    '/admin/groups': 'Groups',
    '/admin/users': 'Users',
    '/admin/usage': 'Usage',
    '/admin/orders': 'Orders',
    '/admin/settings': 'Settings',
  }
  return enCompact[item.path] || item.label
}

function shortDockLabel(item: ConsoleNavLeaf): string {
  const map: Record<string, string> = {
    '/dashboard': isEn.value ? 'Home' : '总览',
    '/models': isEn.value ? 'Models' : '模型',
    '/studio': isEn.value ? 'Play' : '沙盒',
    '/trust-center': isEn.value ? 'Bench' : '跑分',
    '/keys': isEn.value ? 'Keys' : '密钥',
    '/quickstart': isEn.value ? 'Docs' : '文档',
    '/usage': isEn.value ? 'Logs' : '日志',
    '/available-channels': isEn.value ? 'Nodes' : '节点',
    '/monitor': isEn.value ? 'Health' : '健康',
    '/purchase': isEn.value ? 'Credit' : '额度',
    '/admin/dashboard': isEn.value ? 'Home' : '总览',
    '/admin/ops': isEn.value ? 'Ops' : '运维',
    '/admin/trust-report': isEn.value ? 'Bench' : '跑分',
    '/admin/accounts': isEn.value ? 'Upst' : '上游',
    '/admin/supplier-sources': isEn.value ? 'Prov' : '供应',
    '/admin/channels/pricing': isEn.value ? 'Rates' : '费率',
    '/admin/channels/monitor': isEn.value ? 'Probe' : '巡检',
    '/admin/groups': isEn.value ? 'Pools' : '分组',
    '/admin/users': isEn.value ? 'Users' : '客户',
    '/admin/usage': isEn.value ? 'Logs' : '日志',
  }
  return map[item.path] || item.label.slice(0, 4)
}

const displayName = computed(() => user.value?.username || user.value?.email?.split('@')[0] || 'User')
const userInitials = computed(() => (displayName.value.slice(0, 2) || 'U').toUpperCase())
const availableBalance = computed(() => Number(user.value?.balance || 0))
const frozenBalance = computed(() => Number(user.value?.frozen_balance || 0))
const frozenBalanceLabel = computed(() =>
  t('common.frozenBalance') === 'common.frozenBalance' ? '冻结金额' : t('common.frozenBalance'),
)

const routeMetaKeys = computed(() =>
  resolveRouteMetaKeys(route, {
    billingMode: resolveSiteBillingMode(appStore.cachedPublicSettings),
  }),
)
const pageTitle = computed(() => {
  if (route.name === 'CustomPage') {
    const id = route.params.id as string
    const publicItems = appStore.cachedPublicSettings?.custom_menu_items ?? []
    const menuItem =
      publicItems.find((item) => item.id === id) ??
      (authStore.isAdmin
        ? adminSettingsStore.customMenuItems.find((item) => item.id === id)
        : undefined)
    if (menuItem?.label) return menuItem.label
  }
  const key = routeMetaKeys.value.titleKey
  if (key) return t(key)
  return (route.meta.title as string) || siteName.value
})
const pageDescription = computed(() => {
  const key = routeMetaKeys.value.descriptionKey
  return key ? t(key) : (route.meta.description as string) || ''
})

function navTourId(path: string): string | undefined {
  if (path === '/admin/accounts') return 'sidebar-channel-manage'
  if (path === '/admin/groups') return 'sidebar-group-manage'
  if (path === '/admin/redeem') return 'sidebar-wallet'
  return undefined
}

function handleNavClick(path: string) {
  const pathToSelector: Record<string, string> = {
    '/admin/groups': '#sidebar-group-manage',
    '/admin/accounts': '#sidebar-channel-manage',
    '/keys': '[data-tour="sidebar-my-keys"]',
  }
  const selector = pathToSelector[path]
  if (selector && onboardingStore.isCurrentStep(selector)) {
    onboardingStore.nextStep(500)
  }
}

function handleReplayGuide() {
  dropdownOpen.value = false
  onboardingStore.replay()
}

function formatMoney(v: number): string {
  return `$${v.toFixed(2)}`
}

function formatHeaderMoney(v: number): string {
  return `$${Math.trunc(v)}`
}

function toggleScopeMode() {
  openMenuId.value = null
  void router.push(viewingAdmin.value ? '/dashboard' : '/admin/dashboard')
}

async function handleLogout() {
  dropdownOpen.value = false
  await authStore.logout()
  void router.push('/login')
}

function toIconName(key: string): 'grid' | 'sparkles' | 'key' | 'users' | 'chart' | 'creditCard' | 'user' | 'database' | 'shield' | 'cog' | 'cube' | 'globe' | 'bell' | 'chat' | 'gift' | 'terminal' {
  switch (key) {
    case 'sparkles': return 'sparkles'
    case 'key': return 'key'
    case 'users': return 'users'
    case 'chart': return 'chart'
    case 'creditCard': return 'creditCard'
    case 'user': return 'user'
    case 'server': return 'database'
    case 'shield': return 'shield'
    case 'cog': return 'cog'
    case 'cube': return 'cube'
    case 'globe': return 'globe'
    case 'bell': return 'bell'
    case 'chat': return 'chat'
    case 'gift': return 'gift'
    case 'terminal': return 'terminal'
    default: return 'grid'
  }
}

function onOutsideClick(e: MouseEvent) {
  if (dropdownRef.value && !dropdownRef.value.contains(e.target as Node)) {
    dropdownOpen.value = false
  }
  if (navBarRef.value && !navBarRef.value.contains(e.target as Node)) {
    openMenuId.value = null
  }
}

watch(
  isAdmin,
  (v) => {
    if (v) {
      adminSettingsStore.fetch()
    }
  },
  { immediate: true },
)

onMounted(() => {
  document.documentElement.classList.remove('dark')
  applyStoredTheme()
  void refreshBatchImageAccess()
  document.addEventListener('click', onOutsideClick)
})

onBeforeUnmount(() => {
  document.removeEventListener('click', onOutsideClick)
})
</script>
