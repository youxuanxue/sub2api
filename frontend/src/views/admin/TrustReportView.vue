<template>
  <div
    data-testid="trust-report-admin-page"
    class="trust-report-page flex flex-1 flex-col gap-4"
  >
    <!-- Top Control Bar -->
    <div
      class="card px-4 py-3"
      :class="vcSkinId === '02' ? '!border-[#16424f] !text-white' : vcSkinId === '03' ? '!border-t-[3px] !border-t-[#f59e0b]' : ''"
      :style="vcSkinId === '02' ? 'background: linear-gradient(118deg, #06161d 0%, #0d2e3a 100%) !important;' : vcSkinId === '03' ? 'background: linear-gradient(112deg, #07193f 0%, #163d8f 100%) !important; color: #ffffff;' : ''"
    >
      <div class="flex flex-col gap-2.5">
        <!-- Band 1: Compact Title, Status Badges & Metadata -->
        <div class="flex flex-col gap-1">
          <div class="flex flex-wrap items-center gap-2">
            <h1
              class="text-[15px] font-semibold leading-snug"
              :class="vcSkinId === '02' || vcSkinId === '03' ? '!text-white' : 'text-gray-900 dark:text-white'"
              :style="vcSkinId === '02' || vcSkinId === '03' ? 'color: #ffffff;' : ''"
            >
              {{ vcSkinId === '02' ? 'Live Routing & Benchmark Control Console' : vcSkinId === '03' ? '§ 企业级服务质量与安全合规公报签发台' : (reportTitle || t('trustReport.title')) }}
            </h1>
            <span
              v-if="customerEnabled"
              data-testid="trust-report-customer-status-badge"
              class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ring-1 ring-inset"
              :class="statusBadgeClass('customer', true)"
            >
              <span class="h-1.5 w-1.5 rounded-full" :class="vcSkinId === '02' ? 'bg-cyan-300' : vcSkinId === '03' ? 'bg-blue-300' : 'bg-blue-500'"></span>
              {{ t('trustReport.statusCustomerEnabled') }}
            </span>
            <span
              v-else
              data-testid="trust-report-customer-status-badge"
              class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ring-1 ring-inset"
              :class="statusBadgeClass('customer', false)"
            >
              <span class="h-1.5 w-1.5 rounded-full" :class="vcSkinId === '02' || vcSkinId === '03' ? 'bg-white/45' : 'bg-gray-400'"></span>
              {{ t('trustReport.statusCustomerHidden') }}
            </span>
            <span
              v-if="publicEnabled"
              data-testid="trust-report-status-badge"
              class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ring-1 ring-inset"
              :class="statusBadgeClass('public', true)"
            >
              <span class="h-1.5 w-1.5 rounded-full" :class="vcSkinId === '02' || vcSkinId === '03' ? 'bg-emerald-300' : 'bg-emerald-500'"></span>
              {{ t('trustReport.statusPublic') }}
            </span>
            <span
              v-else
              data-testid="trust-report-status-badge"
              class="inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ring-1 ring-inset"
              :class="statusBadgeClass('public', false)"
            >
              <span class="h-1.5 w-1.5 rounded-full" :class="vcSkinId === '02' || vcSkinId === '03' ? 'bg-amber-300' : 'bg-amber-500'"></span>
              {{ t('trustReport.statusHidden') }}
            </span>

            <div
              v-if="configured && (formattedUpdatedAt || reportBytes > 0)"
              class="flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[11px] xl:ml-auto"
              :class="vcSkinId === '02' ? 'text-cyan-100/70' : vcSkinId === '03' ? 'text-blue-100/75' : 'text-gray-500 dark:text-gray-400'"
            >
              <span v-if="formattedUpdatedAt">
                {{ t('trustReport.updatedAt') }}: {{ formattedUpdatedAt }}
              </span>
              <span v-if="reportBytes > 0">
                {{ t('trustReport.size') }}: {{ formattedBytes }}
              </span>
            </div>
          </div>
          <p
            class="text-[11.5px] leading-snug"
            :class="vcSkinId === '02' ? 'text-cyan-100/75' : vcSkinId === '03' ? 'text-blue-100/80' : 'text-gray-500 dark:text-gray-400'"
          >
            {{ t('trustReport.adminSubtitle') }}
          </p>
        </div>

        <!-- Band 2: Unified Single-Row Sleek Pill Toolbar -->
        <div
          data-testid="trust-report-toolbar"
          class="tk-trust-toolbar flex flex-wrap items-center gap-1.5 border-t pt-2.5"
          :class="vcSkinId === '02' || vcSkinId === '03' ? 'border-white/15' : 'border-gray-100 dark:border-dark-700/80'"
        >
          <!-- Customer Console Switch Pill -->
          <div
            class="tk-trust-toggle-pill inline-flex h-7 items-center gap-1.5 whitespace-nowrap px-2.5 text-[11.5px] font-medium transition-colors"
            :class="[togglePillClass('customer'), { 'pointer-events-none opacity-60': togglingCustomer }]"
          >
            <span>{{ t('trustReport.showInCustomerConsole') }}</span>
            <Toggle
              :model-value="customerEnabled"
              data-testid="trust-report-customer-toggle"
              @update:model-value="handleToggleCustomer"
            />
          </div>

          <!-- Public Link Switch Pill -->
          <div
            class="tk-trust-toggle-pill inline-flex h-7 items-center gap-1.5 whitespace-nowrap px-2.5 text-[11.5px] font-medium transition-colors"
            :class="[togglePillClass('public'), { 'pointer-events-none opacity-60': toggling }]"
          >
            <span>{{ t('trustReport.showToCustomers') }}</span>
            <Toggle
              :model-value="publicEnabled"
              data-testid="trust-report-public-toggle"
              @update:model-value="handleTogglePublic"
            />
          </div>

          <span
            class="mx-0.5 hidden h-4 w-px sm:inline-block"
            :class="vcSkinId === '02' || vcSkinId === '03' ? 'bg-white/20' : 'bg-gray-200 dark:bg-dark-700'"
            aria-hidden="true"
          ></span>

          <a
            v-if="publicEnabled"
            href="/trust"
            target="_blank"
            rel="noopener noreferrer"
            data-testid="trust-report-open-public"
            class="tk-trust-action-pill inline-flex h-7 items-center gap-1 whitespace-nowrap px-2.5 text-[11.5px] font-medium transition-colors"
            :class="actionPillClass('neutral')"
          >
            <svg class="h-3.5 w-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.6">
              <path stroke-linecap="round" stroke-linejoin="round" d="M13.5 6H5.25A2.25 2.25 0 003 8.25v10.5A2.25 2.25 0 005.25 21h10.5A2.25 2.25 0 0018 18.75V10.5m-10.5 6L21 3m0 0h-5.25M21 3v5.25" />
            </svg>
            {{ t('trustReport.openPublicPage') }}
          </a>

          <button
            v-if="configured"
            type="button"
            data-testid="trust-report-export-pdf"
            class="tk-trust-action-pill inline-flex h-7 items-center gap-1 whitespace-nowrap px-2.5 text-[11.5px] font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50"
            :class="actionPillClass('neutral')"
            :disabled="downloadingPdf"
            @click="handleDownloadFormalPdf"
          >
            <svg
              class="h-3.5 w-3.5 shrink-0"
              :class="{ 'animate-pulse': downloadingPdf }"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="1.6"
            >
              <path stroke-linecap="round" stroke-linejoin="round" d="M19.5 14.25v-2.625a3.375 3.375 0 00-3.375-3.375h-1.5A1.125 1.125 0 0113.5 7.125v-1.5a3.375 3.375 0 00-3.375-3.375H8.25m.75 12l3 3m0 0l3-3m-3 3v-6m-1.5-9H5.625c-.621 0-1.125.504-1.125 1.125v17.25c0 .621.504 1.125 1.125 1.125h12.75c.621 0 1.125-.504 1.125-1.125V11.25a9 9 0 00-9-9z" />
            </svg>
            {{ downloadingPdf ? t('trustReport.exportingFormalPdf') : t('trustReport.exportFormalPdf') }}
          </button>

          <button
            v-if="configured && vcSkinId !== '02'"
            type="button"
            data-testid="trust-report-export-long-image"
            class="tk-trust-action-pill inline-flex h-7 items-center gap-1 whitespace-nowrap px-2.5 text-[11.5px] font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50"
            :class="actionPillClass('emerald')"
            :disabled="downloadingLongImage"
            @click="handleDownloadWechatLong"
          >
            <svg
              class="h-3.5 w-3.5 shrink-0"
              :class="{ 'animate-pulse': downloadingLongImage }"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="1.6"
            >
              <path stroke-linecap="round" stroke-linejoin="round" d="M3 16.5v2.25A2.25 2.25 0 005.25 21h13.5A2.25 2.25 0 0021 18.75V16.5M16.5 12L12 16.5m0 0L7.5 12m4.5 4.5V3" />
            </svg>
            {{ downloadingLongImage ? t('trustReport.exportingWechatLong') : t('trustReport.exportWechatLong') }}
          </button>

          <button
            v-if="configured && vcSkinId !== '02'"
            type="button"
            data-testid="trust-report-export-table-image"
            class="tk-trust-action-pill inline-flex h-7 items-center gap-1 whitespace-nowrap px-2.5 text-[11.5px] font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50"
            :class="actionPillClass('sky')"
            :disabled="downloadingTableImage"
            @click="handleDownloadWechatTable"
          >
            <svg
              class="h-3.5 w-3.5 shrink-0"
              :class="{ 'animate-pulse': downloadingTableImage }"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="1.6"
            >
              <path stroke-linecap="round" stroke-linejoin="round" d="M3.375 19.5h17.25m-17.25 0a1.125 1.125 0 01-1.125-1.125M3.375 19.5h7.5c.621 0 1.125-.504 1.125-1.125m-9.75 0V5.625m0 12.75v-1.5c0-.621.504-1.125 1.125-1.125m18.375 2.625V5.625m0 12.75c0 .621-.504 1.125-1.125 1.125m1.125-1.125v-1.5c0-.621-.504-1.125-1.125-1.125m0 3.75h-7.5A1.125 1.125 0 0112 18.375m9.75-12.75c0-.621-.504-1.125-1.125-1.125H3.375c-.621 0-1.125.504-1.125 1.125m19.5 0v1.5c0 .621-.504 1.125-1.125 1.125M2.25 5.625v1.5c0 .621.504 1.125 1.125 1.125m0 0h17.25m-17.25 0h7.5c.621 0 1.125.504 1.125 1.125M3.375 8.25c-.621 0-1.125.504-1.125 1.125v1.5c0 .621.504 1.125 1.125 1.125m17.25-3.75h-7.5c-.621 0-1.125.504-1.125 1.125m8.625-1.125c.621 0 1.125.504 1.125 1.125v1.5c0 .621-.504 1.125-1.125 1.125m-17.25 0h7.5m-7.5 0c-.621 0-1.125.504-1.125 1.125v1.5c0 .621.504 1.125 1.125 1.125M12 10.875v-1.5m0 1.5c0 .621-.504 1.125-1.125 1.125M12 10.875c0 .621.504 1.125 1.125 1.125m-2.25 0c.621 0 1.125.504 1.125 1.125M13.125 12h7.5m-7.5 0c-.621 0-1.125.504-1.125 1.125M20.625 12c.621 0 1.125.504 1.125 1.125v1.5c0 .621-.504 1.125-1.125 1.125m-17.25 0h7.5M12 14.625v-1.5m0 1.5c0 .621-.504 1.125-1.125 1.125M12 14.625c0 .621.504 1.125 1.125 1.125m-2.25 0c.621 0 1.125.504 1.125 1.125m0 1.5v-1.5m0 0c0-.621.504-1.125 1.125-1.125m0 0h7.5" />
            </svg>
            {{ downloadingTableImage ? t('trustReport.exportingWechatTable') : t('trustReport.exportWechatTable') }}
          </button>

          <button
            v-if="configured && vcSkinId !== '02' && vcSkinId !== '03'"
            type="button"
            data-testid="trust-report-open-moments"
            class="tk-trust-action-pill inline-flex h-7 items-center gap-1 whitespace-nowrap px-2.5 text-[11.5px] font-medium transition-colors"
            :class="actionPillClass('indigo')"
            @click="handleOpenMomentsModal"
          >
            <svg class="h-3.5 w-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.6">
              <path stroke-linecap="round" stroke-linejoin="round" d="M2.25 15.75l5.159-5.159a2.25 2.25 0 013.182 0l5.159 5.159m-1.5-1.5l1.409-1.409a2.25 2.25 0 013.182 0l2.909 2.909m-18 3.75h16.5a1.5 1.5 0 001.5-1.5V6a1.5 1.5 0 00-1.5-1.5H3.75A1.5 1.5 0 002.25 6v12a1.5 1.5 0 001.5 1.5zm10.5-11.25h.008v.008h-.008V8.25zm.375 0a.375.375 0 11-.75 0 .375.375 0 01.75 0z" />
            </svg>
            {{ t('trustReport.openMomentsPack') }}
          </button>

          <button
            type="button"
            data-testid="trust-report-refresh"
            class="tk-trust-action-pill inline-flex h-7 items-center gap-1 whitespace-nowrap px-2.5 text-[11.5px] font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50"
            :class="actionPillClass('neutral')"
            :disabled="loading"
            @click="fetchReport"
          >
            <svg
              class="h-3.5 w-3.5 shrink-0"
              :class="{ 'animate-spin': loading }"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="1.6"
            >
              <path stroke-linecap="round" stroke-linejoin="round" d="M16.023 9.348h4.992v-.001M2.985 19.644v-4.992m0 0h4.992m-4.993 0l3.181 3.183a8.25 8.25 0 0013.803-3.7M4.031 9.865a8.25 8.25 0 0113.803-3.7l3.181 3.182m0-4.991v4.99" />
            </svg>
            {{ t('trustReport.refreshPreview') }}
          </button>
        </div>
      </div>
    </div>

    <!-- Report Preview Body -->
    <div
      data-testid="trust-report-admin-card"
      class="card flex flex-1 flex-col overflow-hidden p-0"
    >
      <div v-if="loading && !reportHtml" class="flex flex-1 items-center justify-center py-24">
        <div class="h-8 w-8 animate-spin rounded-full border-2 border-primary-500 border-t-transparent"></div>
      </div>

      <iframe
        v-else-if="configured && reportHtml"
        :key="previewVersion"
        ref="iframeRef"
        :srcdoc="iframeSrcdoc"
        :title="reportTitle || t('trustReport.title')"
        data-testid="trust-report-admin-iframe"
        class="trust-report-iframe block w-full flex-1 border-0 rounded-xl bg-slate-50 dark:bg-slate-950"
        :style="iframeStyle"
        @load="handleIframeLoad"
      />

      <div
        v-else
        data-testid="trust-report-empty-state"
        class="flex flex-1 flex-col items-center justify-center px-6 py-24 text-center"
      >
        <div class="mb-4 flex h-12 w-12 items-center justify-center rounded-full bg-gray-100 text-gray-500 dark:bg-dark-800 dark:text-gray-400">
          <svg class="h-6 w-6" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.5">
            <path stroke-linecap="round" stroke-linejoin="round" d="M9 12.75L11.25 15 15 9.75m-3-7.036A11.959 11.959 0 013.598 6 11.99 11.99 0 003 9.749c0 5.592 3.824 10.29 9 11.623 5.176-1.332 9-6.03 9-11.622 0-1.31-.21-2.571-.598-3.751h-.152c-3.196 0-6.1-1.248-8.25-3.285z" />
          </svg>
        </div>
        <h3 class="text-base font-semibold text-gray-900 dark:text-white">
          {{ t('trustReport.emptyTitle') }}
        </h3>
        <p class="mt-2 max-w-lg text-sm text-gray-500 dark:text-gray-400">
          {{ t('trustReport.emptyDesc') }}
        </p>
      </div>
    </div>

    <!-- WeChat Moments Cards & Copy Modal -->
    <Teleport to="body">
      <div
        v-if="momentsModalOpen"
        data-testid="trust-report-moments-modal"
        class="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/60 p-4 backdrop-blur-xs"
        @click.self="momentsModalOpen = false"
      >
        <div class="flex max-h-[90vh] w-full max-w-5xl flex-col overflow-hidden rounded-2xl border border-gray-200 bg-white shadow-2xl dark:border-dark-700 dark:bg-dark-900">
          <!-- Modal Header -->
          <div class="flex items-start justify-between gap-4 border-b border-gray-200 px-6 py-4 dark:border-dark-700">
            <div>
              <h2 class="text-base font-semibold text-gray-900 dark:text-white">
                {{ t('trustReport.momentsModalTitle') }}
              </h2>
              <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">
                {{ t('trustReport.momentsModalSubtitle') }}
              </p>
            </div>
            <button
              type="button"
              data-testid="trust-report-close-moments"
              class="rounded-lg p-1.5 text-gray-400 hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-800 dark:hover:text-gray-200"
              @click="momentsModalOpen = false"
            >
              <svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
              </svg>
            </button>
          </div>

          <!-- Modal Content -->
          <div class="flex-1 space-y-5 overflow-y-auto px-6 py-5">
            <div v-if="loadingMoments" class="flex items-center justify-center py-16">
              <div class="h-7 w-7 animate-spin rounded-full border-2 border-primary-500 border-t-transparent"></div>
            </div>

            <template v-else-if="momentsData">
              <!-- Caption Copy Block -->
              <div class="rounded-xl border border-gray-200 bg-gray-50/80 p-4 dark:border-dark-700 dark:bg-dark-800/70">
                <div class="mb-2.5 flex items-center justify-between gap-2">
                  <span class="text-sm font-semibold text-gray-900 dark:text-white">
                    {{ t('trustReport.momentsCopyLabel') }}
                  </span>
                  <button
                    type="button"
                    data-testid="trust-report-copy-moments-text"
                    class="btn btn-primary btn-sm inline-flex items-center gap-1.5"
                    @click="handleCopyMomentsText"
                  >
                    <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.6">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M15.75 17.25v3.375c0 .621-.504 1.125-1.125 1.125h-9.75a1.125 1.125 0 01-1.125-1.125V7.875c0-.621.504-1.125 1.125-1.125H6.75a9.06 9.06 0 011.5.124m7.5 10.376h3.375c.621 0 1.125-.504 1.125-1.125V11.25c0-4.46-3.243-8.161-7.5-8.876a9.06 9.06 0 00-1.5-.124H9.375c-.621 0-1.125.504-1.125 1.125v3.5m7.5 10.375H9.375a1.125 1.125 0 01-1.125-1.125v-9.25m12 6.625v-1.875a3.375 3.375 0 00-3.375-3.375h-1.5a1.125 1.125 0 01-1.125-1.125v-1.5a3.375 3.375 0 00-3.375-3.375H9.75" />
                    </svg>
                    {{ t('trustReport.copyMomentsText') }}
                  </button>
                </div>
                <pre
                  data-testid="trust-report-moments-copy-content"
                  class="whitespace-pre-wrap rounded-lg border border-gray-200 bg-white p-3.5 font-sans text-xs leading-relaxed text-gray-800 dark:border-dark-700 dark:bg-dark-900 dark:text-gray-200"
                >{{ momentsData.copy_text }}</pre>
              </div>

              <!-- 3:4 Cards Grid -->
              <div>
                <div class="mb-3 flex flex-wrap items-center justify-between gap-2">
                  <span class="text-sm font-semibold text-gray-900 dark:text-white">
                    {{ t('trustReport.momentsCardsLabel') }} ({{ momentsData.cards.length }})
                  </span>
                  <button
                    type="button"
                    data-testid="trust-report-download-all-moments"
                    class="btn btn-secondary btn-sm inline-flex items-center gap-1.5"
                    @click="handleDownloadAllMomentsCards"
                  >
                    <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.6">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M3 16.5v2.25A2.25 2.25 0 005.25 21h13.5A2.25 2.25 0 0021 18.75V16.5M16.5 12L12 16.5m0 0L7.5 12m4.5 4.5V3" />
                    </svg>
                    {{ t('trustReport.downloadAllMoments') }}
                  </button>
                </div>

                <div class="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
                  <div
                    v-for="card in momentsData.cards"
                    :key="card.filename"
                    class="flex flex-col overflow-hidden rounded-xl border border-gray-200 bg-gray-50/70 dark:border-dark-700 dark:bg-dark-800/60"
                  >
                    <div class="aspect-[3/4] w-full overflow-hidden bg-slate-900/5">
                      <img
                        :src="`data:image/png;base64,${card.png_b64}`"
                        :alt="card.title"
                        class="h-full w-full object-contain"
                      />
                    </div>
                    <div class="flex items-center justify-between gap-2 border-t border-gray-200 px-3 py-2.5 dark:border-dark-700">
                      <span class="truncate text-xs font-medium text-gray-800 dark:text-gray-200" :title="card.title">
                        {{ card.title }}
                      </span>
                      <button
                        type="button"
                        class="btn btn-secondary btn-xs shrink-0"
                        @click="downloadBase64Png(card.png_b64, card.filename)"
                      >
                        {{ t('trustReport.downloadSingleCard') }}
                      </button>
                    </div>
                  </div>
                </div>
              </div>
            </template>
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api'
import { apiClient } from '@/api/client'
import Toggle from '@/components/common/Toggle.vue'
import {
  prepareTrustReportSrcdoc,
  useTkTrustReportIframe,
} from '@/composables/useTkTrustReportIframe'
import { useAdminSettingsStore, useAppStore } from '@/stores'
import { extractApiErrorMessage } from '@/utils/apiError'
import { FeatureFlags, isFeatureFlagEnabled } from '@/utils/featureFlags'
import { getActiveFacadeVariant } from '@/utils/theme.tk'
import { resolveFacadeSkinId } from '@/features/home/marketProfile.tk'

interface TrustReportPromoMeta {
  updated_at: string
  pdf_filename: string
  pdf_bytes: number
  long_image_filename: string
  long_image_bytes: number
  table_image_filename?: string
  table_image_bytes?: number
  moments_copy: string
  moments_cards: Array<{
    filename: string
    title: string
    bytes: number
  }>
}

interface TrustReportPromoMomentsPayload {
  copy_text: string
  cards: Array<{
    filename: string
    title: string
    png_b64: string
  }>
}

interface TrustReportAdminResponse {
  configured: boolean
  public_enabled: boolean
  customer_enabled?: boolean
  bytes: number
  sha256: string
  updated_at: string
  title: string
  html?: string
  promo?: TrustReportPromoMeta
}

const { t } = useI18n()
const appStore = useAppStore()
const adminSettingsStore = useAdminSettingsStore()
const vcSkinId = computed(() => (getActiveFacadeVariant() === 'c' ? resolveFacadeSkinId(typeof window !== 'undefined' ? window.location.hostname : '') : null))

function statusBadgeClass(kind: 'customer' | 'public', active: boolean): string {
  if (vcSkinId.value === '02' || vcSkinId.value === '03') {
    if (!active) {
      return kind === 'public'
        ? 'bg-amber-400/15 text-amber-100 ring-amber-300/30'
        : 'bg-white/10 text-white/75 ring-white/20'
    }
    return kind === 'public'
      ? 'bg-emerald-400/20 text-emerald-100 ring-emerald-300/35'
      : 'bg-cyan-400/20 text-cyan-100 ring-cyan-300/35'
  }
  if (!active) {
    return kind === 'public'
      ? 'bg-amber-50 text-amber-700 ring-amber-600/20 dark:bg-amber-500/10 dark:text-amber-400 dark:ring-amber-500/30'
      : 'bg-gray-100 text-gray-600 ring-gray-500/20 dark:bg-dark-700 dark:text-gray-300 dark:ring-gray-500/30'
  }
  return kind === 'public'
    ? 'bg-emerald-50 text-emerald-700 ring-emerald-600/20 dark:bg-emerald-500/10 dark:text-emerald-400 dark:ring-emerald-500/30'
    : 'bg-blue-50 text-blue-700 ring-blue-600/20 dark:bg-blue-500/10 dark:text-blue-400 dark:ring-blue-500/30'
}

function togglePillClass(tone: 'customer' | 'public'): string {
  if (vcSkinId.value === '02') {
    return 'rounded-lg border border-cyan-400/30 bg-white/10 text-cyan-50'
  }
  if (vcSkinId.value === '03') {
    return 'rounded-[6px] border border-white/25 bg-white/10 text-white'
  }
  if (vcSkinId.value === '04') {
    return tone === 'customer'
      ? 'rounded-full border border-[#dfd8fb] bg-[#f7f4ff] text-[#2b1f57]'
      : 'rounded-full border border-[#e5e0f2] bg-[#faf9fe] text-[#3a3456]'
  }
  return tone === 'customer'
    ? 'rounded-full border border-blue-200 bg-blue-50/70 text-gray-800 dark:border-blue-500/30 dark:bg-blue-500/10 dark:text-gray-200'
    : 'rounded-full border border-gray-200 bg-gray-50/80 text-gray-800 dark:border-dark-700 dark:bg-dark-800/70 dark:text-gray-200'
}

function actionPillClass(tone: 'neutral' | 'emerald' | 'sky' | 'indigo'): string {
  if (vcSkinId.value === '02') {
    return 'rounded-lg border border-cyan-300/25 bg-white/10 text-cyan-50 hover:bg-cyan-400/20'
  }
  if (vcSkinId.value === '03') {
    return 'rounded-[6px] border border-white/25 bg-white/10 text-white hover:bg-white/20'
  }
  if (tone === 'emerald') {
    return 'rounded-full border border-emerald-200 bg-emerald-50/75 text-emerald-700 hover:bg-emerald-100/80 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-300 dark:hover:bg-emerald-500/20'
  }
  if (tone === 'sky') {
    return 'rounded-full border border-sky-200 bg-sky-50/75 text-sky-700 hover:bg-sky-100/80 dark:border-sky-500/30 dark:bg-sky-500/10 dark:text-sky-300 dark:hover:bg-sky-500/20'
  }
  if (tone === 'indigo') {
    return 'rounded-full border border-[#dfd8fb] bg-[#f7f4ff] text-[#4a2cd9] hover:bg-[#efeafe] dark:border-indigo-500/30 dark:bg-indigo-500/10 dark:text-indigo-300 dark:hover:bg-indigo-500/20'
  }
  if (vcSkinId.value === '04') {
    return 'rounded-full border border-[#e5e0f2] bg-white text-[#3a3456] hover:border-[#5b3df5]/40 hover:bg-[#f7f4ff] hover:text-[#4a2cd9]'
  }
  return 'rounded-full border border-gray-200 bg-white text-gray-700 hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200 dark:hover:bg-dark-700'
}

const loading = ref(false)
const toggling = ref(false)
const togglingCustomer = ref(false)
const configured = ref(false)
const publicEnabled = ref(isFeatureFlagEnabled(FeatureFlags.trustReportPublic))
const customerEnabled = ref(isFeatureFlagEnabled(FeatureFlags.trustReportCustomer))
const reportBytes = ref(0)
const reportUpdatedAt = ref('')
const reportTitle = ref('')
const reportHtml = ref('')
const iframeSrcdoc = computed(() => prepareTrustReportSrcdoc(reportHtml.value))
const previewVersion = ref(0)
const promoMeta = ref<TrustReportPromoMeta | null>(null)

const downloadingPdf = ref(false)
const downloadingLongImage = ref(false)
const downloadingTableImage = ref(false)
const momentsModalOpen = ref(false)
const loadingMoments = ref(false)
const momentsData = ref<TrustReportPromoMomentsPayload | null>(null)

const {
  iframeRef,
  iframeStyle,
  handleIframeLoad,
  resetIframeHeight,
} = useTkTrustReportIframe({
  minHeightCss: 'max(640px, calc(100dvh / var(--tk-admin-ui-zoom, 1) - 180px))',
})

const formattedUpdatedAt = computed(() => {
  if (!reportUpdatedAt.value) return ''
  const date = new Date(reportUpdatedAt.value)
  if (Number.isNaN(date.getTime())) return reportUpdatedAt.value
  return date.toLocaleString()
})

const formattedBytes = computed(() => {
  const bytes = reportBytes.value
  if (!bytes || bytes <= 0) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
})

function triggerBlobDownload(blob: Blob, filename: string) {
  const objectUrl = URL.createObjectURL(blob)
  const anchor = document.createElement('a')
  anchor.href = objectUrl
  anchor.download = filename
  document.body.appendChild(anchor)
  anchor.click()
  document.body.removeChild(anchor)
  setTimeout(() => URL.revokeObjectURL(objectUrl), 1000)
}

function downloadBase64Png(pngB64: string, filename: string) {
  const bin = atob(pngB64)
  const bytes = new Uint8Array(bin.length)
  for (let i = 0; i < bin.length; i++) {
    bytes[i] = bin.charCodeAt(i)
  }
  triggerBlobDownload(new Blob([bytes], { type: 'image/png' }), filename)
}

async function fetchReport() {
  loading.value = true
  try {
    const { data } = await apiClient.get<TrustReportAdminResponse>('/admin/trust-report', {
      params: { include_html: '1' },
    })
    configured.value = Boolean(data?.configured)
    if (typeof data?.public_enabled === 'boolean') {
      publicEnabled.value = data.public_enabled
    }
    if (typeof data?.customer_enabled === 'boolean') {
      customerEnabled.value = data.customer_enabled
    }
    reportBytes.value = data?.bytes ?? 0
    reportUpdatedAt.value = data?.updated_at ?? ''
    reportTitle.value = data?.title ?? ''
    promoMeta.value = data?.promo ?? null
    momentsData.value = null
    resetIframeHeight()
    reportHtml.value = data?.html ?? ''
    previewVersion.value++
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('trustReport.loadFailed')))
  } finally {
    loading.value = false
  }
}

async function handleDownloadFormalPdf() {
  if (downloadingPdf.value) return
  downloadingPdf.value = true
  try {
    const { data } = await apiClient.get<Blob>('/admin/trust-report/promo/pdf', {
      responseType: 'blob',
    })
    const filename =
      promoMeta.value?.pdf_filename || 'TokenKey-大模型真实性与硬能力评测报告-正式解读版.pdf'
    triggerBlobDownload(data, filename)
    appStore.showSuccess(t('trustReport.exportPdfSuccess'))
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('trustReport.exportPdfFailed')))
  } finally {
    downloadingPdf.value = false
  }
}

async function handleDownloadWechatLong() {
  if (downloadingLongImage.value) return
  downloadingLongImage.value = true
  try {
    const { data } = await apiClient.get<Blob>('/admin/trust-report/promo/long-image', {
      responseType: 'blob',
    })
    const filename =
      promoMeta.value?.long_image_filename || 'TokenKey-五维模型评测-微信客户触达长图.png'
    triggerBlobDownload(data, filename)
    appStore.showSuccess(t('trustReport.exportLongSuccess'))
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('trustReport.exportLongFailed')))
  } finally {
    downloadingLongImage.value = false
  }
}

async function handleDownloadWechatTable() {
  if (downloadingTableImage.value) return
  downloadingTableImage.value = true
  try {
    const { data } = await apiClient.get<Blob>('/admin/trust-report/promo/table-image', {
      responseType: 'blob',
    })
    const filename =
      promoMeta.value?.table_image_filename || 'TokenKey-V4模型纯能力大表-微信参考长图.png'
    triggerBlobDownload(data, filename)
    appStore.showSuccess(t('trustReport.exportTableSuccess'))
  } catch (err) {
    appStore.showError(extractApiErrorMessage(err, t('trustReport.exportTableFailed')))
  } finally {
    downloadingTableImage.value = false
  }
}

async function handleOpenMomentsModal() {
  momentsModalOpen.value = true
  if (momentsData.value) return
  loadingMoments.value = true
  try {
    const { data } = await apiClient.get<TrustReportPromoMomentsPayload>(
      '/admin/trust-report/promo/moments',
    )
    momentsData.value = data
  } catch (err) {
    momentsModalOpen.value = false
    appStore.showError(extractApiErrorMessage(err, t('trustReport.momentsLoadFailed')))
  } finally {
    loadingMoments.value = false
  }
}

async function handleCopyMomentsText() {
  const text = momentsData.value?.copy_text || promoMeta.value?.moments_copy || ''
  if (!text) return
  try {
    if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      await navigator.clipboard.writeText(text)
    } else {
      const el = document.createElement('textarea')
      el.value = text
      document.body.appendChild(el)
      el.select()
      document.execCommand('copy')
      document.body.removeChild(el)
    }
    appStore.showSuccess(t('trustReport.copiedMomentsText'))
  } catch {
    appStore.showError(t('trustReport.copyMomentsFailed'))
  }
}

function handleDownloadAllMomentsCards() {
  const cards = momentsData.value?.cards || []
  cards.forEach((card, idx) => {
    setTimeout(() => {
      downloadBase64Png(card.png_b64, card.filename)
    }, idx * 160)
  })
  if (cards.length > 0) {
    appStore.showSuccess(t('trustReport.downloadMomentsSuccess'))
  }
}

async function handleTogglePublic(nextVal: boolean) {
  if (toggling.value) return
  const prevVal = publicEnabled.value
  publicEnabled.value = nextVal
  toggling.value = true
  try {
    const updated = await adminAPI.settings.updateSettings({
      trust_report_public_enabled: nextVal,
    })
    if (typeof updated?.trust_report_public_enabled === 'boolean') {
      publicEnabled.value = updated.trust_report_public_enabled
    }
    await Promise.all([
      appStore.fetchPublicSettings(true),
      adminSettingsStore.fetch(true),
    ])
    appStore.showSuccess(
      nextVal ? t('trustReport.publicEnabledToast') : t('trustReport.publicDisabledToast'),
    )
  } catch (err) {
    publicEnabled.value = prevVal
    appStore.showError(extractApiErrorMessage(err, t('trustReport.toggleFailed')))
  } finally {
    toggling.value = false
  }
}

async function handleToggleCustomer(nextVal: boolean) {
  if (togglingCustomer.value) return
  const prevVal = customerEnabled.value
  customerEnabled.value = nextVal
  togglingCustomer.value = true
  try {
    const updated = await adminAPI.settings.updateSettings({
      trust_report_customer_enabled: nextVal,
    })
    if (typeof updated?.trust_report_customer_enabled === 'boolean') {
      customerEnabled.value = updated.trust_report_customer_enabled
    }
    await Promise.all([
      appStore.fetchPublicSettings(true),
      adminSettingsStore.fetch(true),
    ])
    appStore.showSuccess(
      nextVal ? t('trustReport.customerEnabledToast') : t('trustReport.customerDisabledToast'),
    )
  } catch (err) {
    customerEnabled.value = prevVal
    appStore.showError(extractApiErrorMessage(err, t('trustReport.toggleCustomerFailed')))
  } finally {
    togglingCustomer.value = false
  }
}

onMounted(() => {
  void fetchReport()
})
</script>

<style scoped>
.tk-trust-toggle-pill :deep(button[role="switch"]) {
  height: 1.05rem;
  width: 1.9rem;
  border-width: 1.5px;
}
.tk-trust-toggle-pill :deep(button[role="switch"] > span) {
  height: 0.85rem;
  width: 0.85rem;
}
.tk-trust-toggle-pill :deep(button[role="switch"][aria-checked="true"] > span) {
  transform: translateX(0.85rem);
}
.trust-report-iframe {
  flex: 1 1 auto;
  min-height: 640px;
  min-height: max(640px, calc(100dvh / var(--tk-admin-ui-zoom, 1) - 180px));
}
</style>
