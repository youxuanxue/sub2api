<template>
    <div :class="vcSkinId === '02' ? 'mx-auto max-w-[1360px] space-y-5' : vcSkinId === '03' ? 'mx-auto max-w-[1360px] space-y-5' : 'space-y-6'">
      <!-- Loading State -->
      <div v-if="loading" class="flex justify-center py-12">
        <div
          class="h-8 w-8 animate-spin rounded-full border-2 border-primary-500 border-t-transparent"
        ></div>
      </div>

      <!-- Empty State -->
      <div v-else-if="subscriptions.length === 0" class="card p-12 text-center">
        <div
          class="mx-auto mb-4 flex h-16 w-16 items-center justify-center rounded-full bg-gray-100 dark:bg-dark-700"
        >
          <Icon name="creditCard" size="xl" class="text-gray-400" />
        </div>
        <h3 class="mb-2 text-lg font-semibold text-gray-900 dark:text-white">
          {{ t('userSubscriptions.noActiveSubscriptions') }}
        </h3>
        <p class="text-gray-500 dark:text-dark-400">
          {{ t('userSubscriptions.noActiveSubscriptionsDesc') }}
        </p>
      </div>

      <!-- 2C (02): Dark Obsidian Entitlement Telemetry HUD + Full-Width Horizontal Plan Strips -->
      <template v-else-if="vcSkinId === '02'">
        <div class="grid grid-cols-2 divide-x divide-cyan-500/20 overflow-hidden rounded-xl border border-[#144350] bg-[#06161d] text-cyan-50 shadow-[0_14px_34px_rgba(6,22,29,0.2)] lg:grid-cols-4">
          <div class="px-5 py-4">
            <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">Active Entitlements</p>
            <p class="mt-1 font-mono text-2xl font-bold text-white tabular-nums">{{ activeCount }}</p>
            <p class="mt-0.5 font-mono text-[11px] text-emerald-300">{{ subscriptions.length }} total routes</p>
          </div>
          <div class="px-5 py-4">
            <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">24H Quota Used</p>
            <p class="mt-1 font-mono text-2xl font-bold text-cyan-300 tabular-nums">${{ totalDailyUsed.toFixed(2) }}</p>
            <p class="mt-0.5 font-mono text-[11px] text-cyan-200/60">of ${{ totalDailyLimit.toFixed(2) }} cap</p>
          </div>
          <div class="px-5 py-4">
            <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">30D Committed Usage</p>
            <p class="mt-1 font-mono text-2xl font-bold text-white tabular-nums">${{ totalMonthlyUsed.toFixed(2) }}</p>
            <p class="mt-0.5 font-mono text-[11px] text-cyan-200/60">auto-rolling windows</p>
          </div>
          <div class="flex items-center justify-between gap-3 px-5 py-4">
            <div>
              <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">Capacity Action</p>
              <p class="mt-1 font-mono text-xs text-cyan-100/80">Add seat or renew</p>
            </div>
            <button
              type="button"
              class="shrink-0 rounded-lg bg-[#d94e14] px-3.5 py-2 font-mono text-xs font-bold uppercase tracking-wider text-white transition-colors hover:bg-[#c0420e]"
              @click="router.push({ path: '/purchase', query: { tab: 'subscription' } })"
            >
              + Upgrade
            </button>
          </div>
        </div>

        <div class="space-y-3">
          <div
            v-for="subscription in subscriptions"
            :key="subscription.id"
            class="flex flex-col gap-4 rounded-xl border border-[#c5dce2] border-l-4 bg-white p-4 shadow-sm transition-colors hover:border-[#00848b] lg:flex-row lg:items-center"
            :class="subscription.status === 'active' ? 'border-l-[#00848b]' : 'border-l-slate-300'"
          >
            <!-- Left: Route & Rate -->
            <div class="min-w-0 lg:w-[270px] lg:shrink-0">
              <div class="flex items-center gap-2">
                <span :class="['h-2 w-2 shrink-0 rounded-full', platformAccentDotClass(subscription.group?.platform || '')]" />
                <h3 class="truncate font-mono text-sm font-bold text-[#082027]">
                  {{ subscription.group?.name || `Group #${subscription.group_id}` }}
                </h3>
                <span :class="['shrink-0 rounded border px-1.5 py-0.5 font-mono text-[10px] font-semibold', platformBadgeClass(getPublicPlatformStyleKey(subscription.group?.platform))]">
                  {{ getPublicPlatformLabel(subscription.group?.platform) }}
                </span>
              </div>
              <p v-if="subscription.group?.description" class="mt-1 truncate text-xs text-[#4f6d75]">
                {{ subscription.group.description }}
              </p>
              <div class="mt-1.5 flex flex-wrap items-center gap-2 font-mono text-[10px] text-[#3f646d]">
                <span class="rounded bg-[#eaf5f6] px-1.5 py-0.5 font-semibold text-[#00696e]">×{{ subscription.group?.rate_multiplier ?? 1 }}</span>
                <span v-if="subscription.expires_at" :class="getExpirationClass(subscription.expires_at)">
                  EXP {{ formatExpirationDate(subscription.expires_at) }}
                </span>
                <span v-else class="text-slate-500">{{ t('userSubscriptions.noExpiration') }}</span>
              </div>
            </div>

            <!-- Center: 3-column horizontal monospace 24H / 7D / 30D gauges -->
            <div class="grid flex-1 grid-cols-1 gap-3 border-y border-[#e3eef0] py-3 sm:grid-cols-3 lg:border-x lg:border-y-0 lg:px-5 lg:py-0">
              <div v-if="subscription.group?.daily_limit_usd" class="space-y-1.5">
                <div class="flex items-center justify-between font-mono text-[10px]">
                  <span class="uppercase tracking-wider text-[#4d6f77]">24H Window</span>
                  <span class="font-bold text-[#082027] tabular-nums">${{ (subscription.daily_usage_usd || 0).toFixed(2) }} / ${{ subscription.group.daily_limit_usd.toFixed(0) }}</span>
                </div>
                <div class="h-2 overflow-hidden rounded-sm bg-[#e4eff2]">
                  <div class="h-full rounded-sm transition-all" :class="getProgressBarClass(subscription.daily_usage_usd, subscription.group.daily_limit_usd)" :style="{ width: getProgressWidth(subscription.daily_usage_usd, subscription.group.daily_limit_usd) }"></div>
                </div>
              </div>
              <div v-else class="flex items-center font-mono text-[10px] text-[#5c7a82]">24H // UNLIMITED</div>

              <div v-if="subscription.group?.weekly_limit_usd" class="space-y-1.5">
                <div class="flex items-center justify-between font-mono text-[10px]">
                  <span class="uppercase tracking-wider text-[#4d6f77]">7D Window</span>
                  <span class="font-bold text-[#082027] tabular-nums">${{ (subscription.weekly_usage_usd || 0).toFixed(2) }} / ${{ subscription.group.weekly_limit_usd.toFixed(0) }}</span>
                </div>
                <div class="h-2 overflow-hidden rounded-sm bg-[#e4eff2]">
                  <div class="h-full rounded-sm transition-all" :class="getProgressBarClass(subscription.weekly_usage_usd, subscription.group.weekly_limit_usd)" :style="{ width: getProgressWidth(subscription.weekly_usage_usd, subscription.group.weekly_limit_usd) }"></div>
                </div>
              </div>
              <div v-else class="flex items-center font-mono text-[10px] text-[#5c7a82]">7D // UNLIMITED</div>

              <div v-if="subscription.group?.monthly_limit_usd" class="space-y-1.5">
                <div class="flex items-center justify-between font-mono text-[10px]">
                  <span class="uppercase tracking-wider text-[#4d6f77]">30D Window</span>
                  <span class="font-bold text-[#082027] tabular-nums">${{ (subscription.monthly_usage_usd || 0).toFixed(2) }} / ${{ subscription.group.monthly_limit_usd.toFixed(0) }}</span>
                </div>
                <div class="h-2 overflow-hidden rounded-sm bg-[#e4eff2]">
                  <div class="h-full rounded-sm transition-all" :class="getProgressBarClass(subscription.monthly_usage_usd, subscription.group.monthly_limit_usd)" :style="{ width: getProgressWidth(subscription.monthly_usage_usd, subscription.group.monthly_limit_usd) }"></div>
                </div>
              </div>
              <div v-else class="flex items-center font-mono text-[10px] text-[#00747a]">30D // UNLIMITED BURST</div>
            </div>

            <!-- Right: Status & Renew -->
            <div class="flex items-center justify-end gap-2.5 lg:w-[156px] lg:shrink-0">
              <span
                class="rounded px-2 py-1 font-mono text-[10px] font-bold uppercase"
                :class="subscription.status === 'active' ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200' : 'bg-slate-100 text-slate-600'"
              >
                {{ t(`userSubscriptions.status.${subscription.status}`) }}
              </span>
              <button
                v-if="subscription.status === 'active'"
                class="rounded-md bg-[#0b2229] px-3 py-1.5 font-mono text-[11px] font-semibold text-cyan-50 transition-colors hover:bg-[#00848b]"
                @click="router.push({ path: '/purchase', query: { tab: 'subscription', group: String(subscription.group_id) } })"
              >
                {{ t('payment.renewNow') }}
              </button>
            </div>
          </div>
        </div>
      </template>

      <!-- 3C (03): Enterprise § 01 Summary + Full-Grid Sapphire Contract Ledger Table -->
      <template v-else-if="vcSkinId === '03'">
        <div class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white shadow-sm">
          <div class="flex flex-wrap items-center justify-between gap-2 border-b-2 border-[#f59e0b] bg-[#0b2254] px-4 py-2.5 text-white">
            <span class="text-xs font-semibold tracking-wide">§ 01 已签约算力资源包汇总台账</span>
            <button
              type="button"
              class="rounded-[3px] border border-[#f59e0b] bg-[#f59e0b] px-3 py-1 text-xs font-bold text-[#07193f] hover:bg-amber-400"
              @click="router.push({ path: '/purchase', query: { tab: 'subscription' } })"
            >
              申购新资源包
            </button>
          </div>
          <div class="grid grid-cols-2 divide-x divide-y divide-[#d5e0f2] text-xs lg:grid-cols-4 lg:divide-y-0">
            <div class="px-4 py-3">
              <p class="text-[11px] text-[#5b6f94]">在效资源包数量</p>
              <p class="mt-1 font-mono text-xl font-bold text-[#0b2254] tabular-nums">{{ activeCount }} 份</p>
            </div>
            <div class="px-4 py-3">
              <p class="text-[11px] text-[#5b6f94]">当日累计消耗 / 配额</p>
              <p class="mt-1 font-mono text-lg font-bold text-[#1d4ed8] tabular-nums">${{ totalDailyUsed.toFixed(2) }} / ${{ totalDailyLimit.toFixed(0) }}</p>
            </div>
            <div class="px-4 py-3">
              <p class="text-[11px] text-[#5b6f94]">当月累计消耗</p>
              <p class="mt-1 font-mono text-lg font-bold text-[#0b2254] tabular-nums">${{ totalMonthlyUsed.toFixed(2) }}</p>
            </div>
            <div class="px-4 py-3">
              <p class="text-[11px] text-[#5b6f94]">SLA 服务等级</p>
              <p class="mt-1 font-semibold text-emerald-700">政企专享 · 99.98% 保障</p>
            </div>
          </div>
        </div>

        <div class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white shadow-sm">
          <div class="border-b border-[#d5e0f2] bg-[#f4f7fd] px-4 py-2 text-xs font-semibold text-[#0b2254]">
            § 02 资源包履约与配额监控明细表
          </div>
          <div class="overflow-x-auto">
            <table class="w-full min-w-[920px] border-collapse text-left text-xs">
              <thead>
                <tr class="bg-[#0b2254] text-white">
                  <th class="border-b-2 border-r border-[#1f3b7d] border-b-[#f59e0b] px-3.5 py-2.5 font-semibold">合同 / 资源包名称</th>
                  <th class="border-b-2 border-r border-[#1f3b7d] border-b-[#f59e0b] px-3 py-2.5 font-semibold">算力平台</th>
                  <th class="border-b-2 border-r border-[#1f3b7d] border-b-[#f59e0b] px-3 py-2.5 text-center font-semibold">倍率</th>
                  <th class="border-b-2 border-r border-[#1f3b7d] border-b-[#f59e0b] px-3 py-2.5 font-semibold">日度配额使用</th>
                  <th class="border-b-2 border-r border-[#1f3b7d] border-b-[#f59e0b] px-3 py-2.5 font-semibold">周度配额使用</th>
                  <th class="border-b-2 border-r border-[#1f3b7d] border-b-[#f59e0b] px-3 py-2.5 font-semibold">月度配额使用</th>
                  <th class="border-b-2 border-r border-[#1f3b7d] border-b-[#f59e0b] px-3 py-2.5 font-semibold">履约有效期</th>
                  <th class="border-b-2 border-r border-[#1f3b7d] border-b-[#f59e0b] px-3 py-2.5 text-center font-semibold">状态</th>
                  <th class="border-b-2 border-b-[#f59e0b] px-3 py-2.5 text-center font-semibold">续签操作</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="subscription in subscriptions" :key="subscription.id" class="hover:bg-[#f4f8ff]">
                  <td class="border-b border-r border-[#d5e0f2] px-3.5 py-3">
                    <div class="font-semibold text-[#0b2254]">{{ subscription.group?.name || `Group #${subscription.group_id}` }}</div>
                    <div v-if="subscription.group?.description" class="mt-0.5 text-[11px] text-[#5b6f94]">{{ subscription.group.description }}</div>
                  </td>
                  <td class="border-b border-r border-[#d5e0f2] px-3 py-3">
                    <span :class="['rounded-[3px] border px-2 py-0.5 text-[10px] font-semibold', platformBadgeClass(getPublicPlatformStyleKey(subscription.group?.platform))]">
                      {{ getPublicPlatformLabel(subscription.group?.platform) }}
                    </span>
                  </td>
                  <td class="border-b border-r border-[#d5e0f2] px-3 py-3 text-center font-mono font-bold text-[#1d4ed8]">
                    ×{{ subscription.group?.rate_multiplier ?? 1 }}
                  </td>
                  <td class="border-b border-r border-[#d5e0f2] px-3 py-3">
                    <template v-if="subscription.group?.daily_limit_usd">
                      <div class="mb-1 font-mono text-[11px] tabular-nums text-[#0b2254]">${{ (subscription.daily_usage_usd || 0).toFixed(2) }} / ${{ subscription.group.daily_limit_usd.toFixed(2) }}</div>
                      <div class="h-1.5 w-28 overflow-hidden bg-[#e2eaf6]"><div class="h-full bg-[#1d4ed8]" :style="{ width: getProgressWidth(subscription.daily_usage_usd, subscription.group.daily_limit_usd) }"></div></div>
                    </template>
                    <span v-else class="text-[#64748b]">不限额</span>
                  </td>
                  <td class="border-b border-r border-[#d5e0f2] px-3 py-3">
                    <template v-if="subscription.group?.weekly_limit_usd">
                      <div class="mb-1 font-mono text-[11px] tabular-nums text-[#0b2254]">${{ (subscription.weekly_usage_usd || 0).toFixed(2) }} / ${{ subscription.group.weekly_limit_usd.toFixed(2) }}</div>
                      <div class="h-1.5 w-28 overflow-hidden bg-[#e2eaf6]"><div class="h-full bg-[#0b2254]" :style="{ width: getProgressWidth(subscription.weekly_usage_usd, subscription.group.weekly_limit_usd) }"></div></div>
                    </template>
                    <span v-else class="text-[#64748b]">不限额</span>
                  </td>
                  <td class="border-b border-r border-[#d5e0f2] px-3 py-3">
                    <template v-if="subscription.group?.monthly_limit_usd">
                      <div class="mb-1 font-mono text-[11px] tabular-nums text-[#0b2254]">${{ (subscription.monthly_usage_usd || 0).toFixed(2) }} / ${{ subscription.group.monthly_limit_usd.toFixed(2) }}</div>
                      <div class="h-1.5 w-28 overflow-hidden bg-[#e2eaf6]"><div class="h-full bg-[#f59e0b]" :style="{ width: getProgressWidth(subscription.monthly_usage_usd, subscription.group.monthly_limit_usd) }"></div></div>
                    </template>
                    <span v-else class="text-[#64748b]">不限额</span>
                  </td>
                  <td class="border-b border-r border-[#d5e0f2] px-3 py-3 font-mono text-[11px]">
                    <span v-if="subscription.expires_at" :class="getExpirationClass(subscription.expires_at)">{{ formatExpirationDate(subscription.expires_at) }}</span>
                    <span v-else class="text-[#64748b]">长期有效</span>
                  </td>
                  <td class="border-b border-r border-[#d5e0f2] px-3 py-3 text-center">
                    <span class="rounded-[3px] border px-2 py-0.5 text-[10px] font-semibold" :class="subscription.status === 'active' ? 'border-emerald-300 bg-emerald-50 text-emerald-800' : 'border-slate-300 bg-slate-50 text-slate-600'">
                      {{ t(`userSubscriptions.status.${subscription.status}`) }}
                    </span>
                  </td>
                  <td class="border-b border-[#d5e0f2] px-3 py-3 text-center">
                    <button
                      v-if="subscription.status === 'active'"
                      class="rounded-[3px] bg-[#1d4ed8] px-2.5 py-1 text-[11px] font-semibold text-white hover:bg-[#1e40af]"
                      @click="router.push({ path: '/purchase', query: { tab: 'subscription', group: String(subscription.group_id) } })"
                    >
                      {{ t('payment.renewNow') }}
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </template>

      <!-- 1C (04): Pastel Bento Overview Pills + 3-Col Floating Pass Cards -->
      <template v-else-if="vcSkinId === '04'">
        <div class="flex flex-wrap items-center justify-between gap-4 rounded-[24px] border border-[#e5ddfa] bg-gradient-to-r from-[#f5f0ff] via-white to-[#fff5f0] px-6 py-4 shadow-[0_10px_28px_rgba(91,61,245,0.06)]">
          <div class="flex flex-wrap items-center gap-6">
            <div>
              <p class="text-[11px] font-medium text-[#706496]">生效通行证</p>
              <p class="text-2xl font-bold text-[#2b1f57] tabular-nums">{{ activeCount }} <span class="text-xs font-medium text-[#7b6fa2]">张</span></p>
            </div>
            <div class="h-8 w-px bg-[#e4dcfa]" />
            <div>
              <p class="text-[11px] font-medium text-[#706496]">今日已用配额</p>
              <p class="text-2xl font-bold text-[#5b3df5] tabular-nums">${{ totalDailyUsed.toFixed(2) }} <span class="text-xs font-medium text-[#7b6fa2]">/ ${{ totalDailyLimit.toFixed(0) }}</span></p>
            </div>
            <div class="h-8 w-px bg-[#e4dcfa]" />
            <div>
              <p class="text-[11px] font-medium text-[#706496]">本月累计消耗</p>
              <p class="text-2xl font-bold text-[#2b1f57] tabular-nums">${{ totalMonthlyUsed.toFixed(2) }}</p>
            </div>
          </div>
          <button
            type="button"
            class="rounded-full bg-gradient-to-r from-[#5b3df5] to-[#7c5cfc] px-5 py-2 text-xs font-semibold text-white shadow-[0_8px_20px_rgba(91,61,245,0.24)] hover:opacity-95"
            @click="router.push({ path: '/purchase', query: { tab: 'subscription' } })"
          >
            + 选购新订阅
          </button>
        </div>

        <div class="grid gap-5 md:grid-cols-2 xl:grid-cols-3">
          <div
            v-for="subscription in subscriptions"
            :key="subscription.id"
            class="flex flex-col overflow-hidden rounded-[24px] border border-[#e6defc] bg-white shadow-[0_12px_30px_rgba(91,61,245,0.06)] transition-transform hover:-translate-y-0.5"
          >
            <div class="bg-gradient-to-br from-[#f6f2ff] to-[#ffffff] p-5">
              <div class="flex items-start justify-between gap-2">
                <div>
                  <span :class="['inline-flex rounded-full px-2.5 py-0.5 text-[10px] font-semibold', platformBadgeClass(getPublicPlatformStyleKey(subscription.group?.platform))]">
                    {{ getPublicPlatformLabel(subscription.group?.platform) }}
                  </span>
                  <h3 class="mt-2 text-base font-bold text-[#1f1640]">
                    {{ subscription.group?.name || `Group #${subscription.group_id}` }}
                  </h3>
                  <p v-if="subscription.group?.description" class="mt-0.5 text-xs text-[#6d6291]">{{ subscription.group.description }}</p>
                </div>
                <span class="rounded-full bg-emerald-100 px-2.5 py-0.5 text-[10px] font-semibold text-emerald-700">
                  {{ t(`userSubscriptions.status.${subscription.status}`) }}
                </span>
              </div>
              <div class="mt-3 flex items-center justify-between text-[11px] text-[#6d6291]">
                <span class="font-semibold text-[#5b3df5]">倍率 ×{{ subscription.group?.rate_multiplier ?? 1 }}</span>
                <span v-if="subscription.expires_at" :class="getExpirationClass(subscription.expires_at)">{{ formatExpirationDate(subscription.expires_at) }}</span>
                <span v-else>{{ t('userSubscriptions.noExpiration') }}</span>
              </div>
            </div>

            <div class="flex flex-1 flex-col justify-between space-y-4 p-5">
              <div v-if="subscription.group?.daily_limit_usd || subscription.group?.weekly_limit_usd || subscription.group?.monthly_limit_usd" class="space-y-3">
                <div v-if="subscription.group?.daily_limit_usd" class="space-y-1.5">
                  <div class="flex justify-between text-xs"><span class="text-[#5e5285]">{{ t('userSubscriptions.daily') }}</span><span class="font-semibold tabular-nums text-[#2b1f57]">${{ (subscription.daily_usage_usd || 0).toFixed(2) }} / ${{ subscription.group.daily_limit_usd.toFixed(0) }}</span></div>
                  <div class="h-2.5 overflow-hidden rounded-full bg-[#efeafe]"><div class="h-full rounded-full bg-gradient-to-r from-[#5b3df5] to-[#8b5cf6]" :style="{ width: getProgressWidth(subscription.daily_usage_usd, subscription.group.daily_limit_usd) }"></div></div>
                </div>
                <div v-if="subscription.group?.weekly_limit_usd" class="space-y-1.5">
                  <div class="flex justify-between text-xs"><span class="text-[#5e5285]">{{ t('userSubscriptions.weekly') }}</span><span class="font-semibold tabular-nums text-[#2b1f57]">${{ (subscription.weekly_usage_usd || 0).toFixed(2) }} / ${{ subscription.group.weekly_limit_usd.toFixed(0) }}</span></div>
                  <div class="h-2.5 overflow-hidden rounded-full bg-[#efeafe]"><div class="h-full rounded-full bg-gradient-to-r from-[#7c3aed] to-[#ec4899]" :style="{ width: getProgressWidth(subscription.weekly_usage_usd, subscription.group.weekly_limit_usd) }"></div></div>
                </div>
                <div v-if="subscription.group?.monthly_limit_usd" class="space-y-1.5">
                  <div class="flex justify-between text-xs"><span class="text-[#5e5285]">{{ t('userSubscriptions.monthly') }}</span><span class="font-semibold tabular-nums text-[#2b1f57]">${{ (subscription.monthly_usage_usd || 0).toFixed(2) }} / ${{ subscription.group.monthly_limit_usd.toFixed(0) }}</span></div>
                  <div class="h-2.5 overflow-hidden rounded-full bg-[#efeafe]"><div class="h-full rounded-full bg-gradient-to-r from-[#10b981] to-[#34d399]" :style="{ width: getProgressWidth(subscription.monthly_usage_usd, subscription.group.monthly_limit_usd) }"></div></div>
                </div>
              </div>
              <div v-else class="flex items-center justify-center rounded-2xl bg-[#f5f2ff] py-5 text-sm font-semibold text-[#5b3df5]">
                ∞ {{ t('userSubscriptions.unlimited') }}
              </div>
              <button
                v-if="subscription.status === 'active'"
                class="w-full rounded-full bg-[#5b3df5] py-2 text-xs font-semibold text-white transition-colors hover:bg-[#4a2cd9]"
                @click="router.push({ path: '/purchase', query: { tab: 'subscription', group: String(subscription.group_id) } })"
              >
                {{ t('payment.renewNow') }}
              </button>
            </div>
          </div>
        </div>
      </template>

      <!-- Default Upstream Subscriptions Grid -->
      <div v-else class="grid gap-6 lg:grid-cols-2">
        <div
          v-for="subscription in subscriptions"
          :key="subscription.id"
          class="overflow-hidden rounded-2xl border bg-white dark:bg-dark-800"
          :class="platformBorderClass(getPublicPlatformStyleKey(subscription.group?.platform))"
        >
          <div class="flex items-center justify-between border-b border-gray-100 p-4 dark:border-dark-700">
            <div class="flex items-center gap-3">
              <div :class="['h-1.5 w-1.5 shrink-0 rounded-full', platformAccentDotClass(subscription.group?.platform || '')]" />
              <div>
                <div class="flex items-center gap-2">
                  <h3 class="font-semibold text-gray-900 dark:text-white">{{ subscription.group?.name || `Group #${subscription.group_id}` }}</h3>
                  <span :class="['rounded-md border px-2 py-0.5 text-[11px] font-medium', platformBadgeClass(getPublicPlatformStyleKey(subscription.group?.platform))]">{{ getPublicPlatformLabel(subscription.group?.platform) }}</span>
                </div>
                <p v-if="subscription.group?.description" class="mt-0.5 text-xs text-gray-500 dark:text-dark-400">{{ subscription.group.description }}</p>
                <div class="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-[11px] text-gray-400 dark:text-gray-500">
                  <span>{{ t('payment.planCard.rate') }}: ×{{ subscription.group?.rate_multiplier ?? 1 }}</span>
                  <span v-if="subscriptionHasPeakRate(subscription)" class="text-amber-700 dark:text-amber-300">{{ t('payment.planCard.peakRate') }}: {{ subscriptionPeakRateLabel(subscription) }}</span>
                </div>
              </div>
            </div>
            <div class="flex items-center gap-2">
              <span :class="['rounded-full px-2 py-0.5 text-xs font-medium', subscription.status === 'active' ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300' : subscription.status === 'expired' ? 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-400' : 'bg-red-100 text-red-700 dark:bg-red-900/40 dark:text-red-300']">
                {{ t(`userSubscriptions.status.${subscription.status}`) }}
              </span>
              <button v-if="subscription.status === 'active'" :class="['rounded-lg px-3 py-1.5 text-xs font-semibold text-white transition-colors', platformButtonClass(getPublicPlatformStyleKey(subscription.group?.platform))]" @click="router.push({ path: '/purchase', query: { tab: 'subscription', group: String(subscription.group_id) } })">
                {{ t('payment.renewNow') }}
              </button>
            </div>
          </div>
          <div class="space-y-4 p-4">
            <div v-if="subscription.expires_at" class="flex items-center justify-between text-sm">
              <span class="text-gray-500 dark:text-dark-400">{{ t('userSubscriptions.expires') }}</span>
              <span :class="getExpirationClass(subscription.expires_at)">{{ formatExpirationDate(subscription.expires_at) }}</span>
            </div>
            <div v-else class="flex items-center justify-between text-sm">
              <span class="text-gray-500 dark:text-dark-400">{{ t('userSubscriptions.expires') }}</span>
              <span class="text-gray-700 dark:text-gray-300">{{ t('userSubscriptions.noExpiration') }}</span>
            </div>
            <div v-if="subscription.group?.daily_limit_usd" class="space-y-2">
              <div class="flex items-center justify-between">
                <span class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('userSubscriptions.daily') }}</span>
                <span class="text-sm text-gray-500 dark:text-dark-400">${{ (subscription.daily_usage_usd || 0).toFixed(2) }} / ${{ subscription.group.daily_limit_usd.toFixed(2) }}</span>
              </div>
              <div class="relative h-2 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
                <div class="absolute inset-y-0 left-0 rounded-full transition-all duration-300" :class="getProgressBarClass(subscription.daily_usage_usd, subscription.group.daily_limit_usd)" :style="{ width: getProgressWidth(subscription.daily_usage_usd, subscription.group.daily_limit_usd) }"></div>
              </div>
              <p v-if="subscription.daily_window_start" class="text-xs text-gray-500 dark:text-dark-400">{{ formatDailyUsageWindow(subscription) }}</p>
            </div>
            <div v-if="subscription.group?.weekly_limit_usd" class="space-y-2">
              <div class="flex items-center justify-between">
                <span class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('userSubscriptions.weekly') }}</span>
                <span class="text-sm text-gray-500 dark:text-dark-400">${{ (subscription.weekly_usage_usd || 0).toFixed(2) }} / ${{ subscription.group.weekly_limit_usd.toFixed(2) }}</span>
              </div>
              <div class="relative h-2 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
                <div class="absolute inset-y-0 left-0 rounded-full transition-all duration-300" :class="getProgressBarClass(subscription.weekly_usage_usd, subscription.group.weekly_limit_usd)" :style="{ width: getProgressWidth(subscription.weekly_usage_usd, subscription.group.weekly_limit_usd) }"></div>
              </div>
              <p v-if="subscription.weekly_window_start" class="text-xs text-gray-500 dark:text-dark-400">{{ t('userSubscriptions.resetIn', { time: formatResetTime(subscription.weekly_window_start, 168) }) }}</p>
            </div>
            <div v-if="subscription.group?.monthly_limit_usd" class="space-y-2">
              <div class="flex items-center justify-between">
                <span class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('userSubscriptions.monthly') }}</span>
                <span class="text-sm text-gray-500 dark:text-dark-400">${{ (subscription.monthly_usage_usd || 0).toFixed(2) }} / ${{ subscription.group.monthly_limit_usd.toFixed(2) }}</span>
              </div>
              <div class="relative h-2 overflow-hidden rounded-full bg-gray-200 dark:bg-dark-600">
                <div class="absolute inset-y-0 left-0 rounded-full transition-all duration-300" :class="getProgressBarClass(subscription.monthly_usage_usd, subscription.group.monthly_limit_usd)" :style="{ width: getProgressWidth(subscription.monthly_usage_usd, subscription.group.monthly_limit_usd) }"></div>
              </div>
              <p v-if="subscription.monthly_window_start" class="text-xs text-gray-500 dark:text-dark-400">{{ t('userSubscriptions.resetIn', { time: formatResetTime(subscription.monthly_window_start, 720) }) }}</p>
            </div>
            <div v-if="!subscription.group?.daily_limit_usd && !subscription.group?.weekly_limit_usd && !subscription.group?.monthly_limit_usd" class="flex items-center justify-center rounded-xl bg-gradient-to-r from-emerald-50 to-teal-50 py-6 dark:from-emerald-900/20 dark:to-teal-900/20">
              <div class="flex items-center gap-3">
                <span class="text-4xl text-emerald-600 dark:text-emerald-400">∞</span>
                <div>
                  <p class="text-sm font-medium text-emerald-700 dark:text-emerald-300">{{ t('userSubscriptions.unlimited') }}</p>
                  <p class="text-xs text-emerald-600/70 dark:text-emerald-400/70">{{ t('userSubscriptions.unlimitedDesc') }}</p>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
</template>

<script setup lang="ts">
import { computed, ref, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { useAppStore } from '@/stores/app'
import { useVcSkinId } from '@/utils/vcSkin.tk'
import subscriptionsAPI from '@/api/subscriptions'
import type { UserSubscription } from '@/types'
import Icon from '@/components/icons/Icon.vue'
import { formatDateTimeToMinute } from '@/utils/format'
import { hasPeakRate, formatPeakRateWindow, serverTimezoneLabel } from '@/utils/peak-rate'
import { platformBorderClass, platformBadgeClass, platformButtonClass } from '@/utils/platformColors'
import { getPublicPlatformLabel, getPublicPlatformStyleKey, normalizePublicPlatform } from '@/utils/publicPlatforms'
import {
  getExpirationDateRelation,
  getRemainingDurationParts,
  isOneTimeDailyQuota,
  type RemainingDurationParts
} from '@/utils/subscriptionQuota'

function platformAccentDotClass(p: string): string {
  switch (normalizePublicPlatform(p)) {
    case 'anthropic': return 'bg-orange-500'
    case 'openai': return 'bg-emerald-500'
    case 'google': return 'bg-blue-500'
    case 'newapi': return 'bg-cyan-500'
    default: return 'bg-gray-400'
  }
}

const vcSkinId = useVcSkinId()
const { t } = useI18n()
const router = useRouter()
const appStore = useAppStore()

const subscriptions = ref<UserSubscription[]>([])
const loading = ref(true)

const activeCount = computed(() => subscriptions.value.filter((s) => s.status === 'active').length)
const totalDailyUsed = computed(() => subscriptions.value.reduce((acc, s) => acc + (s.daily_usage_usd || 0), 0))
const totalDailyLimit = computed(() => subscriptions.value.reduce((acc, s) => acc + (s.group?.daily_limit_usd || 0), 0))
const totalMonthlyUsed = computed(() => subscriptions.value.reduce((acc, s) => acc + (s.monthly_usage_usd || 0), 0))

function subscriptionHasPeakRate(sub: UserSubscription): boolean {
  return hasPeakRate(sub.group)
}

function subscriptionPeakRateLabel(sub: UserSubscription): string {
  return formatPeakRateWindow(sub.group, serverTimezoneLabel(appStore.cachedPublicSettings?.server_utc_offset))
}

async function loadSubscriptions() {
  try {
    loading.value = true
    subscriptions.value = await subscriptionsAPI.getMySubscriptions()
  } catch (error) {
    console.error('Failed to load subscriptions:', error)
    appStore.showError(t('userSubscriptions.failedToLoad'))
  } finally {
    loading.value = false
  }
}

function formatExpirationDate(expiresAt: string): string {
  const now = new Date()
  const expires = new Date(expiresAt)
  const diff = expires.getTime() - now.getTime()
  const days = Math.ceil(diff / (1000 * 60 * 60 * 24))
  const relation = getExpirationDateRelation(expires, now)
  if (relation === null) return ''
  if (diff <= 0) return t('userSubscriptions.status.expired')
  const dateStr = formatDateTimeToMinute(expires)
  if (relation === 'today') return `${dateStr} (${t('common.today')})`
  if (relation === 'tomorrow') return `${dateStr} (${t('common.tomorrow')})`
  return t('userSubscriptions.daysRemaining', { days }) + ` (${dateStr})`
}

function getExpirationClass(expiresAt: string): string {
  const now = new Date()
  const expires = new Date(expiresAt)
  const diff = expires.getTime() - now.getTime()
  const days = Math.ceil(diff / (1000 * 60 * 60 * 24))
  if (diff <= 0) return 'text-red-600 dark:text-red-400 font-medium'
  if (days <= 3) return 'text-red-600 dark:text-red-400'
  if (days <= 7) return 'text-orange-600 dark:text-orange-400'
  return 'text-gray-700 dark:text-gray-300'
}

function getProgressWidth(used?: number, limit?: number | null): string {
  if (!limit || limit <= 0) return '0%'
  return `${Math.min(((used || 0) / limit) * 100, 100)}%`
}

function getProgressBarClass(used?: number, limit?: number | null): string {
  if (!limit || limit <= 0) return 'bg-gray-400'
  const ratio = (used || 0) / limit
  if (ratio >= 0.9) return 'bg-red-500'
  if (ratio >= 0.7) return 'bg-amber-500'
  return 'bg-emerald-500'
}

function formatRemainingDuration(parts: RemainingDurationParts): string {
  if (parts.days > 0) return `${parts.days}d ${parts.hours}h`
  if (parts.hours > 0) return `${parts.hours}h ${parts.minutes}m`
  return `${parts.minutes}m`
}

function formatResetTime(windowStart: string, windowHours: number): string {
  const end = new Date(windowStart).getTime() + windowHours * 3600 * 1000
  const parts = getRemainingDurationParts(new Date(end).toISOString())
  if (!parts) return t('userSubscriptions.soon')
  return formatRemainingDuration(parts)
}

function formatDailyUsageWindow(subscription: UserSubscription): string {
  if (isOneTimeDailyQuota(subscription)) {
    return t('userSubscriptions.oneTimeQuota')
  }
  return t('userSubscriptions.resetIn', {
    time: formatResetTime(subscription.daily_window_start!, 24)
  })
}

onMounted(() => {
  void loadSubscriptions()
})
</script>
