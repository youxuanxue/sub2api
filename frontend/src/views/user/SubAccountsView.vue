<template>
  <div v-if="canManageSubAccounts" :class="vcSkinId === '02' || vcSkinId === '03' ? 'mx-auto max-w-[1380px] space-y-5' : 'space-y-6'">
    <!-- Summary KPI Cards: 2C Dark Obsidian HUD / 3C Sapphire § 01 / 1C Pastel Bento -->
    <div
      v-if="vcSkinId === '02'"
      class="grid grid-cols-2 divide-x divide-cyan-500/20 overflow-hidden rounded-xl border border-[#144350] bg-[#06161d] text-cyan-50 shadow-[0_14px_30px_rgba(6,22,29,0.2)] lg:grid-cols-4"
    >
      <div class="px-5 py-4" data-testid="sub-accounts-kpi-parent-balance">
        <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('subAccounts.stats.parentBalance') }}</p>
        <p class="mt-1 font-mono text-2xl font-bold text-cyan-300 tabular-nums">{{ formatCurrency(effectiveParentBalance) }}</p>
      </div>
      <div class="px-5 py-4" data-testid="sub-accounts-kpi-count">
        <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('subAccounts.stats.totalSubAccounts') }}</p>
        <p class="mt-1 font-mono text-2xl font-bold text-white tabular-nums">{{ summaryData.total_count }}</p>
      </div>
      <div class="px-5 py-4" data-testid="sub-accounts-kpi-child-balance">
        <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('subAccounts.stats.allocatedBalance') }}</p>
        <p class="mt-1 font-mono text-2xl font-bold text-emerald-300 tabular-nums">{{ formatCurrency(summaryData.total_child_balance) }}</p>
      </div>
      <div class="px-5 py-4" data-testid="sub-accounts-kpi-spend">
        <p class="font-mono text-[10px] uppercase tracking-[0.12em] text-cyan-300/70">{{ t('subAccounts.stats.periodSpend') }}</p>
        <p class="mt-1 font-mono text-2xl font-bold text-amber-300 tabular-nums">{{ formatCurrency(summaryData.total_actual_cost) }}</p>
      </div>
    </div>

    <div v-else-if="vcSkinId === '03'" class="overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white shadow-sm">
      <div class="border-b-2 border-[#f59e0b] bg-[#0b2254] px-4 py-2 text-xs font-semibold text-white">§ 01 组织子账号授信与消耗核算总表</div>
      <div class="grid grid-cols-2 divide-x divide-[#d5e0f2] lg:grid-cols-4">
        <div class="px-4 py-3.5" data-testid="sub-accounts-kpi-parent-balance"><p class="text-[11px] text-[#5b6f94]">{{ t('subAccounts.stats.parentBalance') }}</p><p class="mt-1 font-mono text-xl font-bold text-[#1d4ed8] tabular-nums">{{ formatCurrency(effectiveParentBalance) }}</p></div>
        <div class="px-4 py-3.5" data-testid="sub-accounts-kpi-count"><p class="text-[11px] text-[#5b6f94]">{{ t('subAccounts.stats.totalSubAccounts') }}</p><p class="mt-1 font-mono text-xl font-bold text-[#0b2254] tabular-nums">{{ summaryData.total_count }} 个</p></div>
        <div class="px-4 py-3.5" data-testid="sub-accounts-kpi-child-balance"><p class="text-[11px] text-[#5b6f94]">{{ t('subAccounts.stats.allocatedBalance') }}</p><p class="mt-1 font-mono text-xl font-bold text-emerald-700 tabular-nums">{{ formatCurrency(summaryData.total_child_balance) }}</p></div>
        <div class="px-4 py-3.5" data-testid="sub-accounts-kpi-spend"><p class="text-[11px] text-[#5b6f94]">{{ t('subAccounts.stats.periodSpend') }}</p><p class="mt-1 font-mono text-xl font-bold text-[#0b2254] tabular-nums">{{ formatCurrency(summaryData.total_actual_cost) }}</p></div>
      </div>
    </div>

    <div v-else class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
      <div :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-gradient-to-br from-[#f5f0ff] to-white p-5 shadow-[0_10px_24px_rgba(91,61,245,0.06)]' : 'card p-5'" data-testid="sub-accounts-kpi-parent-balance">
        <p class="flex items-center gap-1.5 text-sm text-gray-500 dark:text-dark-400">
          <Icon name="dollar" size="sm" class="text-primary-500" />
          {{ t('subAccounts.stats.parentBalance') }}
        </p>
        <p class="mt-2 text-2xl font-semibold tabular-nums text-primary-600 dark:text-primary-400">{{ formatCurrency(effectiveParentBalance) }}</p>
        <p class="mt-1 text-xs text-gray-400 dark:text-dark-500">{{ t('subAccounts.stats.parentBalanceHint') }}</p>
      </div>
      <div :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-gradient-to-br from-[#f0f5ff] to-white p-5 shadow-[0_10px_24px_rgba(91,61,245,0.06)]' : 'card p-5'" data-testid="sub-accounts-kpi-count">
        <p class="text-sm text-gray-500 dark:text-dark-400">{{ t('subAccounts.stats.totalSubAccounts') }}</p>
        <p class="mt-2 text-2xl font-semibold tabular-nums text-gray-900 dark:text-white">{{ summaryData.total_count }}</p>
        <p class="mt-1 text-xs text-gray-400 dark:text-dark-500">{{ t('subAccounts.stats.activeCountLabel', { active: summaryData.active_count, disabled: summaryData.disabled_count }) }}</p>
      </div>
      <div :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-gradient-to-br from-[#effdf5] to-white p-5 shadow-[0_10px_24px_rgba(91,61,245,0.06)]' : 'card p-5'" data-testid="sub-accounts-kpi-child-balance">
        <p class="text-sm text-gray-500 dark:text-dark-400">{{ t('subAccounts.stats.allocatedBalance') }}</p>
        <p class="mt-2 text-2xl font-semibold tabular-nums text-emerald-600 dark:text-emerald-400">{{ formatCurrency(summaryData.total_child_balance) }}</p>
        <p class="mt-1 text-xs text-gray-400 dark:text-dark-500">{{ t('subAccounts.stats.activeKeysHint', { count: summaryData.total_active_api_keys }) }}</p>
      </div>
      <div :class="vcSkinId === '04' ? 'rounded-[22px] border border-[#e6defc] bg-gradient-to-br from-[#fff5ef] to-white p-5 shadow-[0_10px_24px_rgba(91,61,245,0.06)]' : 'card p-5'" data-testid="sub-accounts-kpi-spend">
        <p class="text-sm text-gray-500 dark:text-dark-400">{{ t('subAccounts.stats.periodSpend') }}</p>
        <p class="mt-2 text-2xl font-semibold tabular-nums text-gray-900 dark:text-white">{{ formatCurrency(summaryData.total_actual_cost) }}</p>
        <p class="mt-1 text-xs text-gray-400 dark:text-dark-500">{{ t('subAccounts.stats.usageHint', { requests: formatCompact(summaryData.total_requests), tokens: formatCompact(summaryData.total_tokens) }) }}</p>
      </div>
    </div>

    <!-- Main Table Card: 2C Left Rail Split / 3C Sapphire Full-Grid / 1C Floating Rows -->
    <div :class="vcSkinId === '02' ? 'grid grid-cols-1 items-start gap-5 lg:grid-cols-[248px_minmax(0,1fr)]' : ''">
      <!-- 2C Left Filter Rail -->
      <aside v-if="vcSkinId === '02'" class="overflow-hidden rounded-xl border border-[#c5dce2] bg-white shadow-sm">
        <div class="border-b border-cyan-500/20 bg-[#0b2229] px-4 py-2.5 font-mono text-[11px] font-semibold uppercase tracking-wider text-cyan-200">TEAM FILTERS</div>
        <div class="space-y-3 p-3.5">
          <div>
            <p class="mb-1.5 font-mono text-[10px] font-semibold uppercase tracking-wider text-[#4d6f77]">Usage Window</p>
            <div class="space-y-1">
              <button
                v-for="opt in periodOptions"
                :key="opt.value"
                type="button"
                @click="changePeriod(opt.value)"
                class="flex w-full items-center justify-between rounded-md px-3 py-1.5 text-left font-mono text-xs transition-colors"
                :class="period === opt.value ? 'bg-[#0b2229] font-bold text-cyan-50' : 'text-[#28535d] hover:bg-[#eef7f8]'"
              >
                <span>{{ opt.label }}</span>
                <span v-if="period === opt.value" class="h-1.5 w-1.5 rounded-full bg-cyan-300"></span>
              </button>
            </div>
          </div>
          <div class="relative">
            <Icon name="search" size="sm" class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-400" />
            <input v-model="searchQuery" type="text" class="input w-full pl-9 text-xs" :placeholder="t('subAccounts.searchPlaceholder')" data-testid="sub-accounts-search" />
          </div>
          <button type="button" class="w-full rounded-lg bg-[#d94e14] py-2 font-mono text-xs font-bold uppercase tracking-wider text-white hover:bg-[#c0420e]" data-testid="create-sub-account-btn" @click="openCreateModal">
            + {{ t('subAccounts.createButton') }}
          </button>
          <button type="button" class="w-full rounded-lg border border-[#c5dce2] py-1.5 font-mono text-xs text-[#0b4b52] hover:bg-[#f0f8f9]" :disabled="loading" @click="loadSubAccounts">
            {{ t('common.refresh') }}
          </button>
        </div>
      </aside>

      <div :class="vcSkinId === '02' ? 'min-w-0 overflow-hidden rounded-xl border border-[#c5dce2] bg-white p-0 shadow-sm tk-vc-order-table' : vcSkinId === '03' ? 'overflow-hidden rounded-[6px] border border-[#b9cbe8] bg-white p-4 tk-vc3-ledger-table' : vcSkinId === '04' ? 'tk-vc4-float-table p-4' : 'card p-6'">
      <div v-if="vcSkinId !== '02'" class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <!-- Period tabs + Search -->
        <div class="flex flex-1 flex-wrap items-center gap-3">
          <div
            role="tablist"
            class="inline-flex items-center gap-1 rounded-xl border border-gray-200 bg-gray-100/80 p-1 dark:border-dark-700 dark:bg-dark-800/80"
          >
            <button
              v-for="opt in periodOptions"
              :key="opt.value"
              type="button"
              role="tab"
              :aria-selected="period === opt.value"
              :data-testid="`sub-accounts-period-${opt.value}`"
              @click="changePeriod(opt.value)"
              :class="[
                'rounded-lg px-3 py-1.5 text-xs font-medium transition-all',
                period === opt.value
                  ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-700 dark:text-primary-400'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-200',
              ]"
            >
              {{ opt.label }}
            </button>
          </div>

          <div class="relative w-full sm:w-64">
            <Icon
              name="search"
              size="sm"
              class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-400"
            />
            <input
              v-model="searchQuery"
              type="text"
              class="input pl-9 text-sm"
              :placeholder="t('subAccounts.searchPlaceholder')"
              data-testid="sub-accounts-search"
            />
          </div>
        </div>

        <!-- Refresh & Create -->
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="btn btn-secondary px-3"
            :disabled="loading"
            :title="t('common.refresh')"
            @click="loadSubAccounts"
          >
            <Icon name="refresh" size="sm" :class="loading ? 'animate-spin' : ''" />
          </button>
          <button
            type="button"
            class="btn btn-primary"
            data-testid="create-sub-account-btn"
            @click="openCreateModal"
          >
            <Icon name="plus" size="sm" />
            <span>{{ t('subAccounts.createButton') }}</span>
          </button>
        </div>
      </div>

      <!-- Loading -->
      <div v-if="loading && items.length === 0" class="flex justify-center py-12">
        <div
          class="h-8 w-8 animate-spin rounded-full border-2 border-primary-500 border-t-transparent"
        ></div>
      </div>

      <!-- Empty State -->
      <div
        v-else-if="items.length === 0"
        class="mt-6 rounded-xl border border-dashed border-gray-300 px-6 py-12 text-center dark:border-dark-700"
        data-testid="sub-accounts-empty"
      >
        <p class="text-base font-medium text-gray-900 dark:text-white">
          {{ t('subAccounts.emptyTitle') }}
        </p>
        <p class="mx-auto mt-1 max-w-md text-sm text-gray-500 dark:text-dark-400">
          {{ t('subAccounts.emptyDescription') }}
        </p>
        <button type="button" class="btn btn-primary mt-4" @click="openCreateModal">
          <Icon name="plus" size="sm" />
          <span>{{ t('subAccounts.createButton') }}</span>
        </button>
      </div>

      <!-- Empty Search State -->
      <div
        v-else-if="filteredItems.length === 0"
        class="mt-6 rounded-xl border border-dashed border-gray-300 px-6 py-10 text-center text-sm text-gray-500 dark:border-dark-700 dark:text-dark-400"
      >
        {{ t('subAccounts.noMatchingRows') }}
      </div>

      <!-- Data Table -->
      <div v-else class="mt-5 overflow-x-auto">
        <table class="w-full min-w-[860px] text-left text-sm" data-testid="sub-accounts-table">
          <thead>
            <tr class="border-b border-gray-200 text-xs uppercase tracking-wider text-gray-500 dark:border-dark-700 dark:text-dark-400">
              <th class="px-3 py-3 font-medium">{{ t('subAccounts.columns.account') }}</th>
              <th class="px-3 py-3 font-medium">{{ t('subAccounts.columns.status') }}</th>
              <th class="px-3 py-3 text-right font-medium">{{ t('subAccounts.columns.balance') }}</th>
              <th class="px-3 py-3 font-medium">{{ t('subAccounts.columns.groups') }}</th>
              <th class="px-3 py-3 font-medium">{{ t('subAccounts.columns.limits') }}</th>
              <th class="px-3 py-3 text-right font-medium">
                {{ t('subAccounts.columns.usage', { period: currentPeriodLabel }) }}
              </th>
              <th class="px-3 py-3 text-right font-medium">{{ t('subAccounts.columns.actions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-800">
            <tr
              v-for="item in filteredItems"
              :key="item.id"
              :data-testid="`sub-account-row-${item.id}`"
              class="transition-colors hover:bg-gray-50/70 dark:hover:bg-dark-800/50"
            >
              <!-- Account -->
              <td class="px-3 py-3.5 align-top">
                <div class="font-medium text-gray-900 dark:text-white">
                  {{ item.username || item.email }}
                </div>
                <div class="text-xs text-gray-500 dark:text-dark-400">{{ item.email }}</div>
                <div
                  v-if="item.notes"
                  class="mt-0.5 max-w-[240px] truncate text-xs text-gray-400 dark:text-dark-500"
                  :title="item.notes"
                >
                  {{ item.notes }}
                </div>
              </td>

              <!-- Status -->
              <td class="px-3 py-3.5 align-top">
                <span
                  :class="[
                    'inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium',
                    item.status === 'active'
                      ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                      : 'bg-red-100 text-red-700 dark:bg-red-900/30 dark:text-red-300',
                  ]"
                >
                  {{
                    item.status === 'active'
                      ? t('subAccounts.status.active')
                      : t('subAccounts.status.disabled')
                  }}
                </span>
              </td>

              <!-- Balance -->
              <td class="px-3 py-3.5 text-right align-top tabular-nums">
                <div class="font-semibold text-gray-900 dark:text-white">
                  {{ formatCurrency(item.balance) }}
                </div>
                <div
                  v-if="item.frozen_balance > 0"
                  class="text-xs text-amber-600 dark:text-amber-400"
                >
                  {{ t('subAccounts.usageCell.frozen', { amount: formatCurrency(item.frozen_balance) }) }}
                </div>
              </td>

              <!-- Groups -->
              <td class="px-3 py-3.5 align-top">
                <div v-if="item.allowed_groups.length > 0" class="flex max-w-[220px] flex-wrap gap-1">
                  <span
                    v-for="gid in item.allowed_groups"
                    :key="gid"
                    class="inline-flex items-center rounded-md bg-primary-50 px-2 py-0.5 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
                  >
                    {{ groupNameById(gid) }}
                  </span>
                </div>
                <span v-else-if="item.restrict_public_groups" class="text-xs text-amber-600 dark:text-amber-400">
                  {{ t('subAccounts.groups.noneSelected') }}
                </span>
                <span v-else class="text-xs text-gray-500 dark:text-dark-400">
                  {{ t('subAccounts.groups.allPublic') }}
                </span>
              </td>

              <!-- Limits -->
              <td class="px-3 py-3.5 align-top text-xs text-gray-600 dark:text-dark-300 tabular-nums">
                <div>
                  {{ t('subAccounts.limits.concurrency') }}:
                  <span class="font-medium text-gray-900 dark:text-white">
                    {{ item.concurrency > 0 ? item.concurrency : t('subAccounts.limits.unlimited') }}
                  </span>
                </div>
                <div>
                  {{ t('subAccounts.limits.rpm') }}:
                  <span class="font-medium text-gray-900 dark:text-white">
                    {{ item.rpm_limit > 0 ? item.rpm_limit : t('subAccounts.limits.unlimited') }}
                  </span>
                </div>
              </td>

              <!-- Usage -->
              <td class="px-3 py-3.5 text-right align-top tabular-nums">
                <div class="font-medium text-gray-900 dark:text-white">
                  {{ formatCurrency(item.usage?.actual_cost ?? 0) }}
                </div>
                <div class="text-xs text-gray-500 dark:text-dark-400">
                  {{ t('subAccounts.usageCell.requests', { count: formatCompact(item.usage?.request_count ?? 0) }) }}
                  ·
                  {{ t('subAccounts.usageCell.tokens', { count: formatCompact(item.usage?.total_tokens ?? 0) }) }}
                </div>
                <div class="text-xs text-gray-400 dark:text-dark-500">
                  {{ t('subAccounts.usageCell.keys', { count: item.usage?.active_api_keys ?? 0 }) }}
                </div>
              </td>

              <!-- Actions -->
              <td class="px-3 py-3.5 text-right align-top">
                <div class="flex flex-wrap justify-end gap-1.5">
                  <button
                    type="button"
                    class="btn btn-secondary btn-sm px-2 py-1 text-xs"
                    :data-testid="`action-transfer-${item.id}`"
                    @click="openBalanceModal(item, 'transfer')"
                  >
                    {{ t('subAccounts.actions.transfer') }}
                  </button>
                  <button
                    type="button"
                    class="btn btn-secondary btn-sm px-2 py-1 text-xs"
                    :disabled="item.balance <= 0"
                    :data-testid="`action-reclaim-${item.id}`"
                    @click="openBalanceModal(item, 'reclaim')"
                  >
                    {{ t('subAccounts.actions.reclaim') }}
                  </button>
                  <button
                    type="button"
                    class="btn btn-secondary btn-sm px-2 py-1 text-xs"
                    :data-testid="`action-edit-${item.id}`"
                    @click="openEditModal(item)"
                  >
                    {{ t('subAccounts.actions.edit') }}
                  </button>
                  <button
                    type="button"
                    class="btn btn-secondary btn-sm px-2 py-1 text-xs"
                    :data-testid="`action-reset-password-${item.id}`"
                    @click="openResetPasswordModal(item)"
                  >
                    {{ t('subAccounts.actions.resetPassword') }}
                  </button>
                  <button
                    type="button"
                    :disabled="togglingStatusId === item.id"
                    :data-testid="`action-toggle-status-${item.id}`"
                    :class="[
                      'btn btn-sm px-2 py-1 text-xs',
                      item.status === 'active'
                        ? 'border border-red-200 bg-red-50 text-red-700 hover:bg-red-100 dark:border-red-900/40 dark:bg-red-900/20 dark:text-red-300'
                        : 'border border-emerald-200 bg-emerald-50 text-emerald-700 hover:bg-emerald-100 dark:border-emerald-900/40 dark:bg-emerald-900/20 dark:text-emerald-300',
                    ]"
                    @click="toggleStatus(item)"
                  >
                    {{
                      item.status === 'active'
                        ? t('subAccounts.actions.disable')
                        : t('subAccounts.actions.enable')
                    }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      </div>
    </div>

    <!-- Create Sub-Account Modal -->
    <BaseDialog
      :show="showCreateModal"
      :title="t('subAccounts.modals.createTitle')"
      width="normal"
      @close="showCreateModal = false"
    >
      <form id="create-sub-account-form" class="space-y-4" @submit.prevent="submitCreate">
        <div>
          <label class="input-label">{{ t('subAccounts.modals.email') }} *</label>
          <input
            v-model="createForm.email"
            type="email"
            required
            class="input"
            :placeholder="t('subAccounts.modals.emailPlaceholder')"
            data-testid="create-email-input"
          />
        </div>

        <div>
          <label class="input-label">{{ t('subAccounts.modals.password') }} *</label>
          <div class="flex gap-2">
            <input
              v-model="createForm.password"
              type="text"
              required
              minlength="6"
              class="input flex-1"
              :placeholder="t('subAccounts.modals.passwordPlaceholder')"
              data-testid="create-password-input"
            />
            <button
              type="button"
              class="btn btn-secondary px-3 text-xs"
              @click="createForm.password = generateRandomPassword()"
            >
              {{ t('subAccounts.modals.generatePassword') }}
            </button>
            <button
              v-if="createForm.password"
              type="button"
              class="btn btn-secondary px-3 text-xs"
              @click="copyPasswordText(createForm.password)"
            >
              {{ t('subAccounts.modals.copyPassword') }}
            </button>
          </div>
        </div>

        <div class="grid gap-4 sm:grid-cols-2">
          <div>
            <label class="input-label">{{ t('subAccounts.modals.username') }}</label>
            <input
              v-model="createForm.username"
              type="text"
              class="input"
              :placeholder="t('subAccounts.modals.usernamePlaceholder')"
              data-testid="create-username-input"
            />
          </div>
          <div>
            <label class="input-label">{{ t('subAccounts.modals.initialBalance') }}</label>
            <input
              v-model.number="createForm.initial_balance"
              type="number"
              min="0"
              step="0.01"
              class="input"
              data-testid="create-initial-balance-input"
            />
            <p class="input-hint">
              {{
                t('subAccounts.modals.initialBalanceHint', {
                  balance: formatCurrency(effectiveParentBalance),
                })
              }}
            </p>
          </div>
        </div>

        <div class="grid gap-4 sm:grid-cols-2">
          <div>
            <label class="input-label">{{ t('subAccounts.limits.concurrency') }}</label>
            <input
              v-model.number="createForm.concurrency"
              type="number"
              :min="parentConcurrencyCap > 0 ? 1 : 0"
              :max="parentConcurrencyCap > 0 ? parentConcurrencyCap : undefined"
              step="1"
              class="input"
              data-testid="create-concurrency-input"
            />
            <p v-if="parentConcurrencyCap > 0" class="input-hint">
              {{ t('subAccounts.limits.parentCapHint', { limit: parentConcurrencyCap }) }}
            </p>
          </div>
          <div>
            <label class="input-label">{{ t('subAccounts.limits.rpm') }}</label>
            <input
              v-model.number="createForm.rpm_limit"
              type="number"
              :min="parentRpmCap > 0 ? 1 : 0"
              :max="parentRpmCap > 0 ? parentRpmCap : undefined"
              step="1"
              class="input"
              data-testid="create-rpm-input"
            />
            <p v-if="parentRpmCap > 0" class="input-hint">
              {{ t('subAccounts.limits.parentCapHint', { limit: parentRpmCap }) }}
            </p>
          </div>
        </div>

        <div>
          <label class="input-label">{{ t('subAccounts.modals.notes') }}</label>
          <input
            v-model="createForm.notes"
            type="text"
            class="input"
            :placeholder="t('subAccounts.modals.notesPlaceholder')"
            data-testid="create-notes-input"
          />
        </div>

        <!-- Allowed Groups Picker -->
        <div>
          <label class="input-label">{{ t('subAccounts.columns.groups') }}</label>
          <p class="input-hint mb-2">
            {{ t('subAccounts.groups.restrictHint') }}
            {{ t('subAccounts.groups.inheritDefaultHint') }}
          </p>
          <div
            v-if="loadingGroups"
            class="rounded-xl border border-gray-200 p-3 text-xs text-gray-500 dark:border-dark-700"
          >
            {{ t('subAccounts.groups.loading') }}
          </div>
          <div
            v-else-if="availableGroups.length === 0"
            class="rounded-xl border border-gray-200 p-3 text-xs text-gray-500 dark:border-dark-700"
          >
            {{ t('subAccounts.groups.empty') }}
          </div>
          <div
            v-else
            class="grid max-h-40 grid-cols-1 gap-2 overflow-y-auto rounded-xl border border-gray-200 p-3 dark:border-dark-700 sm:grid-cols-2"
          >
            <label
              v-for="g in availableGroups"
              :key="g.id"
              class="flex cursor-pointer items-center gap-2 text-sm text-gray-700 dark:text-gray-300"
            >
              <input
                v-model="createForm.allowed_groups"
                type="checkbox"
                :value="g.id"
                class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
              />
              <span class="truncate">{{ g.name }}</span>
            </label>
          </div>
        </div>
      </form>

      <template #footer>
        <div class="flex justify-end gap-3">
          <button type="button" class="btn btn-secondary" @click="showCreateModal = false">
            {{ t('common.cancel') }}
          </button>
          <button
            type="submit"
            form="create-sub-account-form"
            class="btn btn-primary"
            :disabled="submitting"
            data-testid="create-submit-btn"
          >
            {{ submitting ? t('subAccounts.modals.creating') : t('subAccounts.createButton') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Edit Sub-Account Modal -->
    <BaseDialog
      :show="showEditModal"
      :title="t('subAccounts.modals.editTitle')"
      width="normal"
      @close="showEditModal = false"
    >
      <form v-if="selectedItem" id="edit-sub-account-form" class="space-y-4" @submit.prevent="submitEdit">
        <div class="rounded-xl bg-gray-50 px-3 py-2 text-sm text-gray-600 dark:bg-dark-800 dark:text-gray-300">
          {{ selectedItem.email }}
        </div>

        <div>
          <label class="input-label">{{ t('subAccounts.modals.username') }}</label>
          <input
            v-model="editForm.username"
            type="text"
            class="input"
            data-testid="edit-username-input"
          />
        </div>

        <div>
          <label class="input-label">{{ t('subAccounts.modals.notes') }}</label>
          <input
            v-model="editForm.notes"
            type="text"
            class="input"
            data-testid="edit-notes-input"
          />
        </div>

        <div class="grid gap-4 sm:grid-cols-2">
          <div>
            <label class="input-label">{{ t('subAccounts.limits.concurrency') }}</label>
            <input
              v-model.number="editForm.concurrency"
              type="number"
              :min="parentConcurrencyCap > 0 ? 1 : 0"
              :max="parentConcurrencyCap > 0 ? parentConcurrencyCap : undefined"
              step="1"
              class="input"
              data-testid="edit-concurrency-input"
            />
            <p v-if="parentConcurrencyCap > 0" class="input-hint">
              {{ t('subAccounts.limits.parentCapHint', { limit: parentConcurrencyCap }) }}
            </p>
          </div>
          <div>
            <label class="input-label">{{ t('subAccounts.limits.rpm') }}</label>
            <input
              v-model.number="editForm.rpm_limit"
              type="number"
              :min="parentRpmCap > 0 ? 1 : 0"
              :max="parentRpmCap > 0 ? parentRpmCap : undefined"
              step="1"
              class="input"
              data-testid="edit-rpm-input"
            />
            <p v-if="parentRpmCap > 0" class="input-hint">
              {{ t('subAccounts.limits.parentCapHint', { limit: parentRpmCap }) }}
            </p>
          </div>
        </div>

        <div>
          <label class="input-label">{{ t('subAccounts.columns.groups') }}</label>
          <p class="input-hint mb-2">{{ t('subAccounts.groups.restrictHint') }}</p>
          <div
            v-if="availableGroups.length > 0"
            class="grid max-h-40 grid-cols-1 gap-2 overflow-y-auto rounded-xl border border-gray-200 p-3 dark:border-dark-700 sm:grid-cols-2"
          >
            <label
              v-for="g in availableGroups"
              :key="g.id"
              class="flex cursor-pointer items-center gap-2 text-sm text-gray-700 dark:text-gray-300"
            >
              <input
                v-model="editForm.allowed_groups"
                type="checkbox"
                :value="g.id"
                class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
              />
              <span class="truncate">{{ g.name }}</span>
            </label>
          </div>
        </div>
      </form>

      <template #footer>
        <div class="flex justify-end gap-3">
          <button type="button" class="btn btn-secondary" @click="showEditModal = false">
            {{ t('common.cancel') }}
          </button>
          <button
            type="submit"
            form="edit-sub-account-form"
            class="btn btn-primary"
            :disabled="submitting"
            data-testid="edit-submit-btn"
          >
            {{ submitting ? t('subAccounts.modals.saving') : t('common.save') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Atomic Balance Transfer / Reclaim Modal -->
    <BaseDialog
      :show="showBalanceModal"
      :title="
        balanceMode === 'transfer'
          ? t('subAccounts.modals.transferTitle')
          : t('subAccounts.modals.reclaimTitle')
      "
      width="normal"
      @close="showBalanceModal = false"
    >
      <form
        v-if="selectedItem"
        id="balance-sub-account-form"
        class="space-y-4"
        @submit.prevent="submitBalanceAction"
      >
        <div class="rounded-xl border border-gray-200 bg-gray-50 p-3 text-sm dark:border-dark-700 dark:bg-dark-800">
          <div class="font-medium text-gray-900 dark:text-white">
            {{ selectedItem.username || selectedItem.email }}
            <span class="text-xs font-normal text-gray-500">({{ selectedItem.email }})</span>
          </div>
          <div class="mt-2 grid grid-cols-2 gap-3 text-xs tabular-nums">
            <div>
              <span class="text-gray-500 dark:text-dark-400">
                {{ t('subAccounts.modals.masterBalanceLabel') }}:
              </span>
              <span class="ml-1 font-semibold text-primary-600 dark:text-primary-400">
                {{ formatCurrency(effectiveParentBalance) }}
              </span>
            </div>
            <div>
              <span class="text-gray-500 dark:text-dark-400">
                {{ t('subAccounts.modals.childBalanceLabel') }}:
              </span>
              <span class="ml-1 font-semibold text-emerald-600 dark:text-emerald-400">
                {{ formatCurrency(selectedItem.balance) }}
              </span>
            </div>
          </div>
        </div>

        <div v-if="balanceMode === 'reclaim'">
          <label class="flex cursor-pointer items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
            <input
              v-model="balanceForm.reclaim_all"
              type="checkbox"
              class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
              data-testid="reclaim-all-checkbox"
            />
            <span>
              {{
                t('subAccounts.modals.reclaimAll', {
                  balance: formatCurrency(selectedItem.balance),
                })
              }}
            </span>
          </label>
        </div>

        <div v-if="balanceMode === 'transfer' || !balanceForm.reclaim_all">
          <label class="input-label">{{ t('subAccounts.modals.amount') }} *</label>
          <input
            v-model.number="balanceForm.amount"
            type="number"
            min="0.000001"
            step="0.01"
            required
            class="input"
            :placeholder="t('subAccounts.modals.amountPlaceholder')"
            data-testid="balance-amount-input"
          />
        </div>

        <div>
          <label class="input-label">{{ t('subAccounts.modals.transferNotes') }}</label>
          <input
            v-model="balanceForm.notes"
            type="text"
            class="input"
            :placeholder="t('subAccounts.modals.transferNotesPlaceholder')"
            data-testid="balance-notes-input"
          />
        </div>
      </form>

      <template #footer>
        <div class="flex justify-end gap-3">
          <button type="button" class="btn btn-secondary" @click="showBalanceModal = false">
            {{ t('common.cancel') }}
          </button>
          <button
            type="submit"
            form="balance-sub-account-form"
            class="btn btn-primary"
            :disabled="submitting"
            data-testid="balance-submit-btn"
          >
            {{
              submitting
                ? t('subAccounts.modals.submitting')
                : balanceMode === 'transfer'
                  ? t('subAccounts.actions.transfer')
                  : t('subAccounts.actions.reclaim')
            }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Reset Password Modal -->
    <BaseDialog
      :show="showResetPasswordModal"
      :title="t('subAccounts.modals.resetPasswordTitle')"
      width="normal"
      @close="showResetPasswordModal = false"
    >
      <form
        v-if="selectedItem"
        id="reset-password-sub-account-form"
        class="space-y-4"
        @submit.prevent="submitResetPassword"
      >
        <div class="rounded-xl bg-gray-50 px-3 py-2 text-sm text-gray-600 dark:bg-dark-800 dark:text-gray-300">
          {{ selectedItem.email }}
        </div>

        <p class="rounded-xl border border-amber-200 bg-amber-50 p-3 text-xs text-amber-800 dark:border-amber-900/40 dark:bg-amber-900/20 dark:text-amber-200">
          {{ t('subAccounts.modals.resetPasswordWarning') }}
        </p>

        <div>
          <label class="input-label">{{ t('subAccounts.modals.newPassword') }} *</label>
          <div class="flex gap-2">
            <input
              v-model="resetPasswordValue"
              type="text"
              required
              minlength="6"
              class="input flex-1"
              :placeholder="t('subAccounts.modals.passwordPlaceholder')"
              data-testid="reset-password-input"
            />
            <button
              type="button"
              class="btn btn-secondary px-3 text-xs"
              @click="resetPasswordValue = generateRandomPassword()"
            >
              {{ t('subAccounts.modals.generatePassword') }}
            </button>
            <button
              v-if="resetPasswordValue"
              type="button"
              class="btn btn-secondary px-3 text-xs"
              @click="copyPasswordText(resetPasswordValue)"
            >
              {{ t('subAccounts.modals.copyPassword') }}
            </button>
          </div>
        </div>
      </form>

      <template #footer>
        <div class="flex justify-end gap-3">
          <button type="button" class="btn btn-secondary" @click="showResetPasswordModal = false">
            {{ t('common.cancel') }}
          </button>
          <button
            type="submit"
            form="reset-password-sub-account-form"
            class="btn btn-primary"
            :disabled="submitting"
            data-testid="reset-password-submit-btn"
          >
            {{
              submitting
                ? t('subAccounts.modals.submitting')
                : t('subAccounts.actions.resetPassword')
            }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { useClipboard } from '@/composables/useClipboard'
import {
  subAccountsAPI,
  type SubAccountItem,
  type SubAccountListSummary,
  type SubAccountPeriod,
} from '@/api/subAccounts'
import { userGroupsAPI } from '@/api/groups'
import type { Group } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'

import { useVcSkinId } from '@/utils/vcSkin.tk'

const vcSkinId = useVcSkinId()
const { t } = useI18n()
const router = useRouter()
const authStore = useAuthStore()
const appStore = useAppStore()
const { copyToClipboard } = useClipboard()

const canManageSubAccounts = computed(
  () => authStore.user?.sub_account_management_enabled === true && !authStore.user?.parent_user_id
)

const period = ref<SubAccountPeriod>('month')
const searchQuery = ref('')
const loading = ref(false)
const loadingGroups = ref(false)
const submitting = ref(false)
const togglingStatusId = ref<number | null>(null)

const items = ref<SubAccountItem[]>([])
const availableGroups = ref<Group[]>([])
const summaryData = ref<SubAccountListSummary>({
  period: 'month',
  total_count: 0,
  active_count: 0,
  disabled_count: 0,
  parent_balance: authStore.user?.balance ?? 0,
  total_child_balance: 0,
  total_requests: 0,
  total_tokens: 0,
  total_cost: 0,
  total_actual_cost: 0,
  total_active_api_keys: 0,
})

const effectiveParentBalance = computed(() => summaryData.value.parent_balance ?? authStore.user?.balance ?? 0)
const parentConcurrencyCap = computed(() => Math.max(0, authStore.user?.concurrency ?? 0))
const parentRpmCap = computed(() => Math.max(0, authStore.user?.rpm_limit ?? 0))

const periodOptions = computed<Array<{ value: SubAccountPeriod; label: string }>>(() => [
  { value: 'today', label: t('subAccounts.periods.today') },
  { value: 'week', label: t('subAccounts.periods.week') },
  { value: 'month', label: t('subAccounts.periods.month') },
  { value: 'all', label: t('subAccounts.periods.all') },
])

const currentPeriodLabel = computed(
  () => periodOptions.value.find((opt) => opt.value === period.value)?.label ?? period.value
)

const groupNameMap = computed(() => {
  const map = new Map<number, string>()
  for (const g of availableGroups.value) {
    map.set(g.id, g.name)
  }
  return map
})

function groupNameById(gid: number): string {
  return groupNameMap.value.get(gid) || `#${gid}`
}

const filteredItems = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return items.value
  return items.value.filter(
    (item) =>
      item.email.toLowerCase().includes(q) ||
      (item.username || '').toLowerCase().includes(q) ||
      (item.notes || '').toLowerCase().includes(q)
  )
})

function formatCurrency(val: number): string {
  const safe = Number.isFinite(val) ? val : 0
  return `$${safe.toFixed(2)}`
}

function formatCompact(val: number): string {
  const safe = Number.isFinite(val) ? val : 0
  if (safe >= 1_000_000) return `${(safe / 1_000_000).toFixed(2)}M`
  if (safe >= 1_000) return `${(safe / 1_000).toFixed(1)}K`
  return String(Math.round(safe))
}

function generateRandomPassword(): string {
  const chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghjkmnpqrstuvwxyz23456789!@#$%^&*'
  let out = ''
  for (let i = 0; i < 16; i++) {
    out += chars.charAt(Math.floor(Math.random() * chars.length))
  }
  return out
}

async function copyPasswordText(val: string) {
  if (!val) return
  await copyToClipboard(val, t('subAccounts.messages.passwordCopied'))
}

async function refreshMasterProfileSafely() {
  try {
    if (typeof authStore.refreshUser === 'function') {
      await authStore.refreshUser()
    }
  } catch {
    // Non-blocking: list summary already returns the authoritative parent_balance.
  }
}

async function loadSubAccounts() {
  if (!canManageSubAccounts.value) return
  loading.value = true
  try {
    const res = await subAccountsAPI.list(period.value)
    items.value = res.items ?? []
    if (res.summary) {
      summaryData.value = res.summary
    }
  } catch (e: any) {
    appStore.showError(e?.message || t('subAccounts.messages.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function loadAvailableGroups() {
  if (!canManageSubAccounts.value) return
  loadingGroups.value = true
  try {
    availableGroups.value = (await userGroupsAPI.getAvailable()) ?? []
  } catch {
    availableGroups.value = []
  } finally {
    loadingGroups.value = false
  }
}

function changePeriod(next: SubAccountPeriod) {
  if (period.value === next) return
  period.value = next
  loadSubAccounts()
}

// ==================== Create Modal ====================
const showCreateModal = ref(false)
const createForm = reactive({
  email: '',
  password: '',
  username: '',
  notes: '',
  initial_balance: 0,
  concurrency: 5,
  rpm_limit: 0,
  allowed_groups: [] as number[],
})

function openCreateModal() {
  const defaultConc =
    parentConcurrencyCap.value > 0 ? Math.min(5, parentConcurrencyCap.value) : 5
  const defaultRpm = parentRpmCap.value > 0 ? parentRpmCap.value : 0
  Object.assign(createForm, {
    email: '',
    password: '',
    username: '',
    notes: '',
    initial_balance: 0,
    concurrency: defaultConc,
    rpm_limit: defaultRpm,
    allowed_groups: [],
  })
  showCreateModal.value = true
}

async function submitCreate() {
  const email = createForm.email.trim()
  if (!email || !email.includes('@')) {
    appStore.showError(t('subAccounts.messages.emailRequired'))
    return
  }
  if (createForm.password.length < 6) {
    appStore.showError(t('subAccounts.messages.passwordMinLength'))
    return
  }
  const initialBalance = Number(createForm.initial_balance) || 0
  if (initialBalance < 0) {
    appStore.showError(t('subAccounts.messages.invalidAmount'))
    return
  }
  if (initialBalance > effectiveParentBalance.value) {
    appStore.showError(t('subAccounts.messages.insufficientMasterBalance'))
    return
  }

  submitting.value = true
  try {
    await subAccountsAPI.create({
      email,
      password: createForm.password,
      username: createForm.username.trim() || undefined,
      notes: createForm.notes.trim() || undefined,
      initial_balance: initialBalance,
      concurrency: Number(createForm.concurrency),
      rpm_limit: Number(createForm.rpm_limit),
      allowed_groups: createForm.allowed_groups.length > 0 ? [...createForm.allowed_groups] : undefined,
    })
    appStore.showSuccess(t('subAccounts.messages.created'))
    showCreateModal.value = false
    await Promise.all([loadSubAccounts(), refreshMasterProfileSafely()])
  } catch (e: any) {
    appStore.showError(e?.message || t('subAccounts.messages.actionFailed'))
  } finally {
    submitting.value = false
  }
}

// ==================== Edit Modal ====================
const showEditModal = ref(false)
const selectedItem = ref<SubAccountItem | null>(null)
const editForm = reactive({
  username: '',
  notes: '',
  concurrency: 5,
  rpm_limit: 0,
  allowed_groups: [] as number[],
})

function openEditModal(item: SubAccountItem) {
  selectedItem.value = item
  Object.assign(editForm, {
    username: item.username || '',
    notes: item.notes || '',
    concurrency: item.concurrency,
    rpm_limit: item.rpm_limit,
    allowed_groups: [...(item.allowed_groups || [])],
  })
  showEditModal.value = true
}

async function submitEdit() {
  if (!selectedItem.value) return
  submitting.value = true
  try {
    await subAccountsAPI.update(selectedItem.value.id, {
      username: editForm.username.trim(),
      notes: editForm.notes.trim(),
      concurrency: Number(editForm.concurrency),
      rpm_limit: Number(editForm.rpm_limit),
      allowed_groups: [...editForm.allowed_groups],
    })
    appStore.showSuccess(t('subAccounts.messages.updated'))
    showEditModal.value = false
    await loadSubAccounts()
  } catch (e: any) {
    appStore.showError(e?.message || t('subAccounts.messages.actionFailed'))
  } finally {
    submitting.value = false
  }
}

// ==================== Balance Transfer / Reclaim Modal ====================
const showBalanceModal = ref(false)
const balanceMode = ref<'transfer' | 'reclaim'>('transfer')
const balanceForm = reactive({
  amount: 0,
  reclaim_all: false,
  notes: '',
})

function openBalanceModal(item: SubAccountItem, mode: 'transfer' | 'reclaim') {
  selectedItem.value = item
  balanceMode.value = mode
  Object.assign(balanceForm, {
    amount: 0,
    reclaim_all: false,
    notes: '',
  })
  showBalanceModal.value = true
}

async function submitBalanceAction() {
  if (!selectedItem.value) return
  const target = selectedItem.value

  if (balanceMode.value === 'transfer') {
    const amount = Number(balanceForm.amount)
    if (!Number.isFinite(amount) || amount <= 0) {
      appStore.showError(t('subAccounts.messages.invalidAmount'))
      return
    }
    if (amount > effectiveParentBalance.value) {
      appStore.showError(t('subAccounts.messages.insufficientMasterBalance'))
      return
    }
    submitting.value = true
    try {
      const res = await subAccountsAPI.transfer(target.id, {
        amount,
        notes: balanceForm.notes.trim() || undefined,
      })
      appStore.showSuccess(
        t('subAccounts.messages.transferred', { amount: formatCurrency(res.amount) })
      )
      showBalanceModal.value = false
      await Promise.all([loadSubAccounts(), refreshMasterProfileSafely()])
    } catch (e: any) {
      appStore.showError(e?.message || t('subAccounts.messages.actionFailed'))
    } finally {
      submitting.value = false
    }
    return
  }

  // Reclaim mode
  if (!balanceForm.reclaim_all) {
    const amount = Number(balanceForm.amount)
    if (!Number.isFinite(amount) || amount <= 0) {
      appStore.showError(t('subAccounts.messages.invalidAmount'))
      return
    }
    if (amount > target.balance) {
      appStore.showError(t('subAccounts.messages.insufficientChildBalance'))
      return
    }
  }
  submitting.value = true
  try {
    const res = await subAccountsAPI.reclaim(target.id, {
      amount: balanceForm.reclaim_all ? undefined : Number(balanceForm.amount),
      reclaim_all: balanceForm.reclaim_all,
      notes: balanceForm.notes.trim() || undefined,
    })
    appStore.showSuccess(
      t('subAccounts.messages.reclaimed', { amount: formatCurrency(res.amount) })
    )
    showBalanceModal.value = false
    await Promise.all([loadSubAccounts(), refreshMasterProfileSafely()])
  } catch (e: any) {
    appStore.showError(e?.message || t('subAccounts.messages.actionFailed'))
  } finally {
    submitting.value = false
  }
}

// ==================== Toggle Status ====================
async function toggleStatus(item: SubAccountItem) {
  const nextStatus: 'active' | 'disabled' = item.status === 'active' ? 'disabled' : 'active'
  togglingStatusId.value = item.id
  try {
    await subAccountsAPI.updateStatus(item.id, nextStatus)
    appStore.showSuccess(
      nextStatus === 'active'
        ? t('subAccounts.messages.enabled')
        : t('subAccounts.messages.disabled')
    )
    await loadSubAccounts()
  } catch (e: any) {
    appStore.showError(e?.message || t('subAccounts.messages.actionFailed'))
  } finally {
    togglingStatusId.value = null
  }
}

// ==================== Reset Password Modal ====================
const showResetPasswordModal = ref(false)
const resetPasswordValue = ref('')

function openResetPasswordModal(item: SubAccountItem) {
  selectedItem.value = item
  resetPasswordValue.value = ''
  showResetPasswordModal.value = true
}

async function submitResetPassword() {
  if (!selectedItem.value) return
  if (resetPasswordValue.value.length < 6) {
    appStore.showError(t('subAccounts.messages.passwordMinLength'))
    return
  }
  submitting.value = true
  try {
    await subAccountsAPI.resetPassword(selectedItem.value.id, resetPasswordValue.value)
    appStore.showSuccess(t('subAccounts.messages.passwordReset'))
    showResetPasswordModal.value = false
  } catch (e: any) {
    appStore.showError(e?.message || t('subAccounts.messages.actionFailed'))
  } finally {
    submitting.value = false
  }
}

watch(
  canManageSubAccounts,
  (allowed) => {
    if (!allowed) {
      router.replace('/dashboard')
    }
  },
  { immediate: true }
)

onMounted(() => {
  if (!canManageSubAccounts.value) return
  void Promise.all([loadSubAccounts(), loadAvailableGroups()])
})
</script>
