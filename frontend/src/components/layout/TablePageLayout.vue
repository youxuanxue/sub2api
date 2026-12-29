<template>
  <div
    class="table-page-layout"
    :class="[
      { 'mobile-mode': isMobile, 'table-page-layout--fluid': fluid },
      vcSkinId ? `table-page-layout--vc-${vcSkinId}` : '',
      vcSkinId === '02' && $slots.filters && !isMobile ? 'table-page-layout--vc2-split' : '',
      vcSkinId === '03' && !isMobile ? 'table-page-layout--vc3-sheet' : '',
    ]"
  >
    <!-- 固定区域：操作按钮 -->
    <div v-if="$slots.actions" class="layout-section-fixed layout-section-actions">
      <slot name="actions" />
    </div>

    <!-- 固定区域：搜索和过滤器 -->
    <div v-if="$slots.filters" class="layout-section-fixed layout-section-filters">
      <slot name="filters" />
    </div>

    <!-- 滚动区域：表格 -->
    <div class="layout-section-scrollable">
      <div class="card table-scroll-container">
        <slot name="table" />
      </div>
    </div>

    <!-- 固定区域：分页器 -->
    <div v-if="$slots.pagination" class="layout-section-fixed layout-section-pagination">
      <slot name="pagination" />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted } from 'vue'
import { getActiveFacadeVariant } from '@/utils/theme.tk'
import { resolveFacadeSkinId } from '@/features/home/marketProfile.tk'

withDefaults(
  defineProps<{
    /** Fit table to viewport width; hide horizontal scroll (use with DataTable fluid). */
    fluid?: boolean
  }>(),
  { fluid: false }
)

const isMobile = ref(false)
const vcSkinId = computed(() => (getActiveFacadeVariant() === 'c' ? resolveFacadeSkinId(typeof window !== 'undefined' ? window.location.hostname : '') : null))

const checkMobile = () => {
  isMobile.value = window.innerWidth < 1024
}

onMounted(() => {
  checkMobile()
  window.addEventListener('resize', checkMobile)
})

onUnmounted(() => {
  window.removeEventListener('resize', checkMobile)
})
</script>

<style scoped>
/* 桌面端：Flexbox 布局 */
.table-page-layout {
  @apply flex flex-col gap-6;
  height: calc(100vh - 64px - 4rem); /* 减去 header + lg:p-8 的上下padding */
}

.layout-section-fixed {
  @apply flex-shrink-0;
}

.layout-section-scrollable {
  @apply flex-1 min-h-0 flex flex-col;
}

/* 表格滚动容器 - 增强版表体滚动方案 */
.table-scroll-container {
  @apply flex flex-col overflow-hidden h-full bg-white dark:bg-dark-800 rounded-2xl border border-gray-200 dark:border-dark-700 shadow-sm;
}

.table-scroll-container :deep(.table-wrapper) {
  @apply flex-1 overflow-x-auto overflow-y-auto;
  /* 确保横向滚动条显示在最底部 */
  scrollbar-gutter: stable;
}

.table-page-layout--fluid.table-page-layout:not(.mobile-mode) {
  @apply gap-4;
}

/* Fluid mode: no horizontal scrollbar when content fits, but fall back to
   `overflow-x: auto` rather than `overflow-x: hidden` so narrow viewports
   (e.g. 100% browser zoom on a laptop) don't silently clip the rightmost
   columns with no scrollbar affordance. See sibling rule in DataTable.vue. */
.table-page-layout--fluid .table-scroll-container :deep(.table-wrapper) {
  @apply overflow-x-auto overflow-y-auto;
  scrollbar-gutter: auto;
}

.table-page-layout--fluid .table-scroll-container :deep(table) {
  min-width: 0;
  max-width: 100%;
  width: 100%;
}

.table-scroll-container :deep(table) {
  @apply w-full;
  min-width: max-content; /* 关键：确保表格宽度根据内容撑开，从而触发横向滚动 */
  display: table; /* 使用标准 table 布局以支持 sticky 列 */
}

.table-scroll-container :deep(thead) {
  @apply bg-gray-50/80 dark:bg-dark-800/80 backdrop-blur-sm;
}

.table-scroll-container :deep(tbody) {
  /* 保持默认 table-row-group 显示，不使用 block */
}

.table-scroll-container :deep(th) {
  @apply px-5 py-4 text-left text-sm font-medium text-gray-600 dark:text-dark-300 border-b border-gray-200 dark:border-dark-700;
}

.table-scroll-container :deep(td) {
  @apply px-5 py-4 text-sm text-gray-700 dark:text-gray-300 border-b border-gray-100 dark:border-dark-800;
}

.table-page-layout--fluid:not(.mobile-mode) .table-scroll-container :deep(th),
.table-page-layout--fluid:not(.mobile-mode) .table-scroll-container :deep(td) {
  @apply px-3 py-2;
}

/* 移动端：恢复正常滚动 */
.table-page-layout.mobile-mode .table-scroll-container {
  @apply h-auto overflow-visible border-none shadow-none bg-transparent;
}

.table-page-layout.mobile-mode .layout-section-scrollable {
  @apply flex-none min-h-fit;
}

.table-page-layout.mobile-mode .table-scroll-container :deep(table) {
  @apply flex-none;
  display: table;
  min-width: 100%;
}

/* =====================================================================
 * VARIANT C POLYMORPHIC TABLE WORKBENCH SKELETONS (15 modules at once)
 * 1C: Airy lavender Bento floating pill toolbar + rounded-[24px] table
 * 2C: Asymmetric 2-col Split Workbench (Left 232px Filter Rail + Dark-Thead Grid)
 * 3C: Sapphire & Gold Executive Specification Matrix + Full-Grid Ledger
 * ===================================================================== */
.table-page-layout--vc-04,
.table-page-layout--vc-02,
.table-page-layout--vc-03 {
  height: auto;
  min-height: 520px;
}

.table-page-layout--vc-04 {
  gap: 0.55rem;
}

.table-page-layout--vc-04 .layout-section-filters :deep(> div) {
  border-radius: 1rem;
  border-color: #e6defc;
  background: linear-gradient(120deg, #faf8ff 0%, #ffffff 70%);
  box-shadow: 0 4px 14px rgba(91, 61, 245, 0.04);
  padding: 0.55rem 0.75rem;
}

.table-page-layout--vc-04 .table-scroll-container {
  border-radius: 1rem;
  border: none !important;
  background: transparent !important;
  box-shadow: none !important;
  overflow: visible !important;
  height: auto !important;
}

.table-page-layout--vc-04 .table-scroll-container :deep(table) {
  border-collapse: separate !important;
  border-spacing: 0 4px !important;
  padding: 0 2px 6px;
}

.table-page-layout--vc-04 .table-scroll-container :deep(thead) {
  background-color: transparent !important;
}

.table-page-layout--vc-04 .table-scroll-container :deep(th) {
  color: #6b5ca5;
  font-weight: 600;
  font-size: 11.5px !important;
  letter-spacing: 0.02em;
  border-bottom: none !important;
  padding: 0.35rem 0.65rem !important;
  background-color: transparent !important;
}

.table-page-layout--vc-04 .table-scroll-container :deep(tbody tr) {
  background-color: #ffffff;
  box-shadow: 0 2px 8px rgba(91, 61, 245, 0.045);
}

.table-page-layout--vc-04 .table-scroll-container :deep(tbody td) {
  background-color: #ffffff;
  border-top: 1px solid #ece6fb;
  border-bottom: 1px solid #ece6fb !important;
  padding: 0.45rem 0.65rem !important;
  font-size: 12px !important;
}

.table-page-layout--vc-04.table-page-layout--fluid .table-scroll-container :deep(th),
.table-page-layout--vc-04.table-page-layout--fluid .table-scroll-container :deep(td) {
  padding: 0.35rem 0.45rem !important;
  font-size: 11.5px !important;
}

.table-page-layout--vc-04 .table-scroll-container :deep(tbody td:first-child) {
  border-left: 1px solid #ece6fb;
  border-radius: 10px 0 0 10px;
}

.table-page-layout--vc-04 .table-scroll-container :deep(tbody td:last-child) {
  border-right: 1px solid #ece6fb;
  border-radius: 0 10px 10px 0;
}

/* 3C: Volcengine / Cloudwise Welded Zero-Gap Full-Width Enterprise Sheet (ZERO side rail!) */
.table-page-layout--vc3-sheet {
  gap: 0 !important;
  border: 1px solid #9fb6dc;
  border-top: 3px solid #0b2254;
  border-radius: 4px;
  background: #ffffff;
  overflow: hidden;
  height: auto !important;
  min-height: 0 !important;
  box-shadow: 0 6px 18px rgba(11, 34, 84, 0.055);
}

.table-page-layout--vc3-sheet .layout-section-actions:empty {
  display: none;
}

.table-page-layout--vc3-sheet .layout-section-actions {
  padding: 0.45rem 0.75rem;
  background: #0b2254;
  border-bottom: 2px solid #f59e0b;
  color: #ffffff;
}

.table-page-layout--vc3-sheet .layout-section-filters {
  padding: 0.45rem 0.75rem;
  border-bottom: 1px solid #c9d9f3;
  background: linear-gradient(180deg, #f5f8ff 0%, #ebf1fc 100%);
}

.table-page-layout--vc3-sheet .layout-section-filters :deep(> div),
.table-page-layout--vc3-sheet .layout-section-filters :deep(.card) {
  border: 0 !important;
  border-left: 0 !important;
  border-radius: 0 !important;
  background: transparent !important;
  box-shadow: none !important;
  padding: 0 !important;
}

.table-page-layout--vc3-sheet .layout-section-scrollable {
  flex: none !important;
  min-height: 0 !important;
}

.table-page-layout--vc3-sheet .table-scroll-container {
  border: 0 !important;
  border-top: 0 !important;
  border-radius: 0 !important;
  box-shadow: none !important;
  height: auto !important;
  min-height: 0 !important;
}

.table-page-layout--vc3-sheet .table-scroll-container :deep(th),
.table-page-layout--vc3-sheet .table-scroll-container :deep(td) {
  padding: 0.42rem 0.3rem !important;
  font-size: 0.72rem !important;
}

.table-page-layout--vc3-sheet .table-scroll-container :deep(.sticky-col-right) {
  padding-left: 0.35rem !important;
  padding-right: 0.35rem !important;
}

.table-page-layout--vc2-split .table-scroll-container :deep(.table-wrapper),
.table-page-layout--vc3-sheet .table-scroll-container :deep(.table-wrapper) {
  --select-col-width: 40px;
}

.table-page-layout--vc2-split .table-scroll-container :deep(.sticky-col-left-first),
.table-page-layout--vc3-sheet .table-scroll-container :deep(.sticky-col-left-first) {
  width: 40px !important;
  min-width: 40px !important;
  max-width: 40px !important;
  padding-left: 12px !important;
  padding-right: 12px !important;
}

.table-page-layout--vc3-sheet .layout-section-pagination {
  padding: 0.5rem 0.9rem;
  border-top: 1px solid #c9d9f3;
  background: #f4f7fd;
}

@media (min-width: 1280px) {
  .table-page-layout--vc2-split {
    display: grid;
    grid-template-columns: 232px minmax(0, 1fr);
    grid-template-rows: max-content max-content 1fr;
    grid-template-areas:
      'filters actions'
      'filters table'
      'filters pagination';
    column-gap: 1rem;
    row-gap: 0.75rem;
    align-items: start;
    align-content: start;
  }

  .table-page-layout--vc2-split .layout-section-actions:empty {
    display: none;
  }

  .table-page-layout--vc2-split .layout-section-actions {
    grid-area: actions;
    min-width: 0;
  }

  .table-page-layout--vc2-split .layout-section-filters {
    grid-area: filters;
    position: sticky;
    top: 4.25rem;
    box-sizing: border-box;
    min-width: 0;
    max-width: 232px;
    overflow: hidden;
    border-radius: 0.875rem;
    border: 1px solid #c7e3e8;
    background: #ffffff;
    padding: 0.75rem;
    box-shadow: 0 8px 22px rgba(0, 132, 139, 0.06);
  }

  .table-page-layout--vc2-split .layout-section-filters::before {
    content: 'FACET FILTERS';
    display: block;
    margin: -0.75rem -0.75rem 0.65rem;
    padding: 0.5rem 0.75rem;
    background: #0b2229;
    border-bottom: 2px solid #00a8b0;
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
    font-size: 11px;
    font-weight: 700;
    letter-spacing: 0.14em;
    color: #5ef0f6;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep(> div),
  .table-page-layout--vc2-split .layout-section-filters :deep(.card) {
    border: 0 !important;
    background: transparent !important;
    box-shadow: none !important;
    padding: 0 !important;
    min-width: 0 !important;
    width: 100% !important;
    max-width: 100% !important;
    box-sizing: border-box !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep(> div > div),
  .table-page-layout--vc2-split .layout-section-filters :deep(form) {
    min-width: 0 !important;
    width: 100% !important;
    max-width: 100% !important;
    box-sizing: border-box !important;
  }

  .table-page-layout--vc2-split .table-scroll-container :deep(th),
  .table-page-layout--vc2-split .table-scroll-container :deep(td) {
    padding: 0.42rem 0.38rem !important;
    font-size: 0.72rem !important;
  }

  .table-page-layout--vc2-split .table-scroll-container :deep(.sticky-col-right) {
    padding-left: 0.3rem !important;
    padding-right: 0.3rem !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep([data-testid="user-tier-tabs"]) {
    display: flex !important;
    flex-direction: column !important;
    align-items: stretch !important;
    width: 100% !important;
    max-width: 100% !important;
    box-sizing: border-box !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep([data-testid="user-tier-tabs"] > button) {
    display: flex !important;
    flex-direction: row !important;
    align-items: center !important;
    justify-content: space-between !important;
    width: 100% !important;
    padding: 0.42rem 0.6rem !important;
    font-size: 0.73rem !important;
    text-align: left !important;
    gap: 0.35rem !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep([data-testid="user-tier-tabs"] > button > span:first-child) {
    display: block !important;
    flex: 1 1 auto !important;
    min-width: 0 !important;
    width: auto !important;
    white-space: normal !important;
    overflow: visible !important;
    text-overflow: clip !important;
    line-height: 1.25 !important;
    color: inherit !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep([data-testid="user-tier-tabs"] > button > span:last-child) {
    flex: 0 0 auto !important;
    width: auto !important;
    min-width: 1.35rem !important;
    max-width: none !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep(.flex),
  .table-page-layout--vc2-split .layout-section-filters :deep(.flex-wrap) {
    flex-direction: column !important;
    align-items: stretch !important;
    gap: 0.5rem !important;
    min-width: 0 !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep(button),
  .table-page-layout--vc2-split .layout-section-filters :deep(input),
  .table-page-layout--vc2-split .layout-section-filters :deep(select),
  .table-page-layout--vc2-split .layout-section-filters :deep(.btn) {
    max-width: 100% !important;
    min-width: 0 !important;
    box-sizing: border-box !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep(input:not([type="checkbox"]):not([type="radio"])),
  .table-page-layout--vc2-split .layout-section-filters :deep(select) {
    width: 100% !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep(.relative),
  .table-page-layout--vc2-split .layout-section-filters :deep(.shrink-0) {
    width: 100% !important;
    max-width: 100% !important;
    min-width: 0 !important;
    flex-shrink: 1 !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep(.btn) {
    display: inline-flex !important;
    flex-direction: row !important;
    align-items: center !important;
    width: 100% !important;
    justify-content: center !important;
    gap: 0.375rem !important;
    white-space: nowrap !important;
    text-align: center !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep(.btn svg) {
    margin-right: 0 !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep(.w-32),
  .table-page-layout--vc2-split .layout-section-filters :deep(.w-36),
  .table-page-layout--vc2-split .layout-section-filters :deep(.w-40),
  .table-page-layout--vc2-split .layout-section-filters :deep(.w-44),
  .table-page-layout--vc2-split .layout-section-filters :deep(.w-48),
  .table-page-layout--vc2-split .layout-section-filters :deep(.w-56),
  .table-page-layout--vc2-split .layout-section-filters :deep(.w-64),
  .table-page-layout--vc2-split .layout-section-filters :deep(.w-auto),
  .table-page-layout--vc2-split .layout-section-filters :deep(.sm\:w-40),
  .table-page-layout--vc2-split .layout-section-filters :deep(.sm\:w-48),
  .table-page-layout--vc2-split .layout-section-filters :deep(.sm\:w-56),
  .table-page-layout--vc2-split .layout-section-filters :deep(.sm\:w-64),
  .table-page-layout--vc2-split .layout-section-filters :deep(.sm\:max-w-64),
  .table-page-layout--vc2-split .layout-section-filters :deep([class*="min-w-"]:not(span)),
  .table-page-layout--vc2-split .layout-section-filters :deep(.min-w-0:not(span)),
  .table-page-layout--vc2-split .layout-section-filters :deep(.flex-1:not(span)) {
    width: 100% !important;
    max-width: 100% !important;
    min-width: 0 !important;
    flex: none !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep(button > svg) {
    width: 1rem !important;
    height: 1rem !important;
    flex-shrink: 0 !important;
  }

  .table-page-layout--vc2-split .layout-section-filters :deep(.input-icon),
  .table-page-layout--vc2-split .layout-section-filters :deep(svg.pointer-events-none) {
    width: 1rem !important;
  }

  .table-page-layout--vc2-split .layout-section-scrollable {
    grid-area: table;
    min-width: 0;
    width: 100%;
    overflow: hidden;
    align-self: start;
  }

  .table-page-layout--vc2-split .layout-section-pagination {
    grid-area: pagination;
    min-width: 0;
    align-self: start;
  }
}

.table-page-layout--vc-02 .table-scroll-container {
  border-radius: 0.75rem;
  border: 1px solid #c7e3e8;
  box-shadow: 0 8px 20px rgba(0, 132, 139, 0.05);
}

.table-page-layout--vc-03 {
  gap: 0.55rem;
}

.table-page-layout--vc-03 .layout-section-filters :deep(> div) {
  border-radius: 0.375rem;
  border: 1px solid #c9d9f3;
  border-left: 3px solid #1d4ed8;
  background-color: #f4f7fd;
}

.table-page-layout--vc-03 .table-scroll-container {
  border-radius: 0.375rem;
  border: 1px solid #c9d9f3;
  border-top: 3px solid #f59e0b;
  box-shadow: none;
}
</style>
