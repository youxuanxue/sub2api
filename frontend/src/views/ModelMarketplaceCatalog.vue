<template>
  <div :class="isVariantC ? 'space-y-4' : 'space-y-6'">
    <!-- Signature Multi-Brand Hero Banner (Variant C only) -->
    <CatalogSignatureBanner
      v-if="isVariantC"
      :skin-id="skinId"
      :models="models"
      @select-model="searchQuery = $event"
      @select-category="activeCategory = $event"
    />

    <!-- View switcher + search + category filters on one row (authed console). -->
    <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:gap-4">
      <CatalogViewSwitcher v-if="showViewSwitcher" class="shrink-0" />

      <div class="relative min-w-0 flex-1 lg:max-w-md">
        <svg
          class="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-gray-400"
          fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"
        >
          <path stroke-linecap="round" stroke-linejoin="round" d="M21 21l-5.197-5.197m0 0A7.5 7.5 0 105.196 5.196a7.5 7.5 0 0010.607 10.607z" />
        </svg>
        <input
          v-model="searchQuery"
          type="text"
          :placeholder="t('models.searchPlaceholder')"
          class="w-full rounded-lg border border-gray-200 bg-white py-2 pl-10 pr-4 text-sm text-gray-900 placeholder-gray-400 transition-colors focus:border-primary-500 focus:outline-none focus:ring-1 focus:ring-primary-500 dark:border-dark-700 dark:bg-dark-800 dark:text-white dark:placeholder-dark-500"
        />
      </div>

      <div class="flex shrink-0 flex-wrap gap-2 lg:ml-auto">
        <button
          v-for="filter in categoryFilters"
          :key="filter.key"
          :data-tk="`models-marketplace-tab-${filter.key}`"
          @click="activeCategory = filter.key"
          class="rounded-full px-4 py-1.5 text-sm font-medium transition-all"
          :class="
            activeCategory === filter.key
              ? 'bg-primary-500 text-white shadow-sm'
              : 'bg-white text-gray-600 hover:bg-gray-100 dark:bg-dark-800 dark:text-dark-300 dark:hover:bg-dark-700'
          "
        >
          {{ filter.label }}
        </button>
      </div>
    </div>

    <!-- Top Horizontal Vendor Ribbon (Variant C 1C & 3C only; 2C uses left developer facet sidebar!) -->
    <div
      v-if="isVariantC && skinId !== '02'"
      class="scrollbar-hide flex items-center gap-2 overflow-x-auto pb-1"
      :class="skinId === '03' ? 'rounded-lg border bg-white p-2 shadow-sm' : 'rounded-2xl border bg-white/85 p-2.5 backdrop-blur-sm'"
      :style="skinId === '03' ? 'border-color: #d7e3f6;' : 'border-color: #e6e0f3;'"
    >
      <button
        type="button"
        class="shrink-0 whitespace-nowrap px-3.5 py-1.5 text-xs font-semibold transition-all"
        :class="skinId === '03' ? 'rounded-md' : 'rounded-full'"
        :style="activeVendor === null
          ? (skinId === '03' ? 'background:#1d4ed8;color:#fff;' : 'background:#5b3df5;color:#fff;')
          : 'color: var(--tk-sub-ink);'"
        @click="activeVendor = null"
      >
        {{ t('models.filterAll') }} ({{ filteredByCategory.length }})
      </button>
      <button
        v-for="vendor in vendorList"
        :key="'vc-' + vendor.name"
        type="button"
        :data-tk="`models-marketplace-vendor-${vendor.name}`"
        class="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap px-3 py-1.5 text-xs font-medium transition-all"
        :class="skinId === '03' ? 'rounded-md border bg-[#f8faff]' : 'rounded-full border bg-white'"
        :style="activeVendor === vendor.name
          ? (skinId === '03' ? 'border-color:#1d4ed8;background:#e8f0fe;color:#1d4ed8;font-weight:700;' : 'border-color:#5b3df5;background:#efeafe;color:#4a2cd9;font-weight:700;')
          : 'border-color: var(--tk-border); color: var(--tk-ink);'"
        @click="activeVendor = vendor.name"
      >
        <ModelIcon :vendor="vendor.name" size="14px" />
        <span>{{ formatCatalogVendorLabel(vendor.name) }}</span>
        <span class="opacity-60">({{ vendor.count }})</span>
      </button>
    </div>

    <!-- Content: Sidebar + Grid -->
    <div class="flex flex-col gap-6 lg:flex-row">
      <!-- Provider Sidebar (desktop, A/B and 2C developer facet panel) -->
      <aside v-if="!isVariantC || skinId === '02'" class="hidden shrink-0 lg:block" :class="isVariantC && skinId === '02' ? 'w-52' : 'w-56'">
        <div
          class="sticky top-6 p-3.5"
          :class="isVariantC && skinId === '02'
            ? 'rounded-2xl border border-[#c7e3e8] bg-white shadow-sm'
            : 'rounded-xl border border-gray-200/60 bg-white/80 p-4 backdrop-blur-sm dark:border-dark-700/60 dark:bg-dark-800/80'"
        >
          <h3 class="mb-3 text-xs font-semibold uppercase tracking-wider text-gray-500 dark:text-dark-400">
            {{ t('models.providers') }}
          </h3>
          <ul class="space-y-1">
            <li>
              <button
                @click="activeVendor = null"
                class="w-full rounded-lg px-3 py-1.5 text-left text-sm transition-colors"
                :class="
                  activeVendor === null
                    ? 'bg-primary-50 font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300'
                    : 'text-gray-600 hover:bg-gray-50 dark:text-dark-300 dark:hover:bg-dark-700'
                "
              >
                {{ t('models.filterAll') }}
                <span class="ml-1 text-xs text-gray-400 dark:text-dark-500">({{ filteredByCategory.length }})</span>
              </button>
            </li>
            <li v-for="vendor in vendorList" :key="vendor.name">
              <button
                @click="activeVendor = vendor.name"
                class="flex w-full items-center gap-2 rounded-lg px-3 py-1.5 text-left text-sm transition-colors"
                :class="
                  activeVendor === vendor.name
                    ? 'bg-primary-50 font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300'
                    : 'text-gray-600 hover:bg-gray-50 dark:text-dark-300 dark:hover:bg-dark-700'
                "
                :data-tk="`models-marketplace-vendor-${vendor.name}`"
              >
                <ModelIcon :vendor="vendor.name" size="16px" />
                <span class="min-w-0 flex-1 truncate">{{ formatCatalogVendorLabel(vendor.name) }}</span>
                <span class="shrink-0 text-xs text-gray-400 dark:text-dark-500">({{ vendor.count }})</span>
              </button>
            </li>
          </ul>
        </div>
      </aside>

      <!-- Mobile Provider Filter -->
      <div class="flex flex-wrap gap-2 lg:hidden">
        <button
          @click="activeVendor = null"
          class="rounded-full px-3 py-1 text-xs font-medium transition-all"
          :class="
            activeVendor === null
              ? 'bg-gray-900 text-white dark:bg-white dark:text-gray-900'
              : 'bg-gray-100 text-gray-600 dark:bg-dark-800 dark:text-dark-300'
          "
        >
          {{ t('models.filterAll') }}
        </button>
        <button
          v-for="vendor in vendorList"
          :key="'m-' + vendor.name"
          @click="activeVendor = vendor.name"
          class="inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-medium transition-all"
          :class="
            activeVendor === vendor.name
              ? 'bg-gray-900 text-white dark:bg-white dark:text-gray-900'
              : 'bg-gray-100 text-gray-600 dark:bg-dark-800 dark:text-dark-300'
          "
          :data-tk="`models-marketplace-vendor-mobile-${vendor.name}`"
        >
          <ModelIcon :vendor="vendor.name" size="12px" />
          <span>{{ formatCatalogVendorLabel(vendor.name) }} ({{ vendor.count }})</span>
        </button>
      </div>

      <!-- Model Cards Grid -->
      <div class="min-w-0 flex-1">
        <!-- Loading -->
        <div v-if="loading" class="flex items-center justify-center py-20">
          <div class="h-8 w-8 animate-spin rounded-full border-2 border-primary-500 border-t-transparent"></div>
        </div>

        <!-- Empty -->
        <div v-else-if="filteredModels.length === 0" data-tk="models-marketplace-empty" class="py-20 text-center">
          <p class="text-gray-500 dark:text-dark-400">{{ t('models.noModels') }}</p>
        </div>

        <!-- Grid (Variant C switches macro layout: 1C vertical poster / 2C 2-col wide horizontal / 3C 1-col museum rows) -->
        <!-- 3C Formal Enterprise Model Registry Table Header -->
        <div
          v-else
          data-tk="models-marketplace-grid"
          :class="isVariantC
            ? (skinId === '03'
                ? 'overflow-hidden rounded-xl border border-[#d7e3f6] border-t-[3px] border-t-[#f59e0b] bg-white shadow-[0_8px_24px_rgba(13,38,92,0.05)] divide-y divide-[#e2eaf8]'
                : skinId === '02'
                  ? 'grid gap-4 lg:grid-cols-2'
                  : 'grid gap-5 sm:grid-cols-2 xl:grid-cols-3')
            : 'grid gap-4 sm:grid-cols-2 xl:grid-cols-3'"
        >
          <div
            v-if="isVariantC && skinId === '03'"
            class="hidden grid-cols-12 items-center gap-4 px-4 py-2.5 text-[11px] font-bold tracking-wider text-white sm:grid"
            style="background: linear-gradient(110deg, #0b2254 0%, #163d8f 100%);"
          >
            <span class="col-span-1 text-[#fbbf24]">序号</span>
            <span class="col-span-6">模型标识与能力规格</span>
            <span class="col-span-4 border-l border-white/20 pl-5">计费标准（官方直连对齐）</span>
            <span class="col-span-1 text-right">详情</span>
          </div>
          <router-link
            v-for="(model, idx) in filteredModels"
            :key="model.model_id"
            :data-tk="`models-marketplace-card-${model.model_id}`"
            :to="catalogBrowseModelCardRoute(model.model_id, { isAuthenticated: isAuthenticated })"
            :class="isVariantC
              ? (skinId === '03'
                  ? 'group grid grid-cols-1 items-center gap-4 px-4 py-3.5 transition-colors hover:bg-[#f6f9ff] sm:grid-cols-12'
                  : skinId === '02'
                    ? 'group flex flex-col justify-between gap-3 rounded-2xl border border-[#d6eaee] bg-white p-5 transition-all hover:-translate-y-0.5 hover:border-[#00848b] hover:shadow-md sm:flex-row sm:flex-wrap sm:items-center sm:gap-x-5 sm:gap-y-2'
                    : 'group flex flex-col overflow-hidden rounded-[24px] border border-[#ece6f7] bg-white transition-all hover:-translate-y-1 hover:shadow-lg')
              : 'group rounded-xl border border-gray-200/60 bg-white p-5 transition-all duration-200 hover:-translate-y-0.5 hover:border-primary-300 hover:shadow-lg hover:shadow-primary-500/10 dark:border-dark-700/60 dark:bg-dark-800 dark:hover:border-primary-700'"
          >
            <!-- 1C Vertical Designer Poster Top Art Strip -->
            <div
              v-if="isVariantC && skinId === '04'"
              class="flex h-16 items-center justify-between px-5"
              :style="`background: ${idx % 3 === 0 ? 'linear-gradient(135deg,#f3effe,#ffeadd)' : idx % 3 === 1 ? 'linear-gradient(135deg,#e9fbf4,#eef2ff)' : 'linear-gradient(135deg,#fff0f3,#f4f0ff)'};`"
            >
              <span class="font-mono text-[11px] font-bold uppercase tracking-[0.12em]" style="color: #4a2cd9;">
                NO.{{ String(idx + 1).padStart(2, '0') }}
              </span>
              <span v-if="model.vendor" class="inline-flex items-center gap-1 rounded-full bg-white/90 px-2.5 py-0.5 text-[10px] font-semibold text-[#18152e]">
                <ModelIcon :vendor="marketplaceVendor(model)" size="12px" />
                {{ formatCatalogVendorLabel(marketplaceVendor(model)) }}
              </span>
            </div>

            <!-- 3C Riviera Sapphire Index Number -->
            <span
              v-if="isVariantC && skinId === '03'"
              class="font-mono text-sm font-bold sm:col-span-1"
              style="color: #1d4ed8;"
            >
              {{ String(idx + 1).padStart(2, '0') }}
            </span>

            <div :class="isVariantC ? (skinId === '04' ? 'flex flex-1 flex-col p-5' : skinId === '02' ? 'min-w-0 flex-1' : 'min-w-0 sm:col-span-6') : ''">
            <!-- Model Name + Vendor -->
            <div class="mb-3 flex items-start justify-between gap-2">
              <h3 class="min-w-0 break-all text-sm font-semibold text-gray-900 group-hover:text-primary-600 dark:text-white dark:group-hover:text-primary-400" :class="isVariantC && skinId === '03' ? 'font-mono text-base font-bold' : isVariantC && skinId === '04' ? 'text-base font-bold' : ''">
                {{ model.model_id }}
              </h3>
                  <span
                    v-if="model.vendor && !(isVariantC && skinId === '04')"
                    class="inline-flex shrink-0 items-center gap-1 rounded-full bg-gray-100 px-2 py-0.5 text-[10px] font-medium text-gray-600 dark:bg-dark-700 dark:text-dark-300"
                  >
                    <ModelIcon :vendor="marketplaceVendor(model)" size="12px" />
                    {{ formatCatalogVendorLabel(marketplaceVendor(model)) }}
                  </span>
            </div>

            <!-- Capabilities -->
            <div class="flex flex-wrap gap-1.5" :class="isVariantC && (skinId === '02' || skinId === '03') ? '' : 'mb-3'">
              <span
                v-for="cap in model.capabilities"
                :key="cap"
                class="rounded-md px-2 py-0.5 text-[10px] font-medium"
                :class="capabilityClass(cap)"
              >
                {{ formatCapabilityLabel(cap) }}
              </span>
            </div>
            </div>

            <!-- Pricing -->
            <div
              v-if="model.pricing"
              :class="isVariantC
                ? (skinId === '03'
                    ? 'sm:col-span-4 sm:border-l sm:border-[#e2eaf8] sm:pl-5'
                    : skinId === '02'
                      ? 'shrink-0 rounded-xl bg-[#f4fafb] p-3 sm:min-w-[190px] sm:border sm:border-[#dcecef]'
                      : 'mt-auto border-t border-gray-100 pt-3 px-5 pb-4 dark:border-dark-700')
                : 'border-t border-gray-100 pt-3 dark:border-dark-700'"
            >
              <CatalogAudioPrice
                v-if="modelListingCategory(model) === 'audio'"
                :mode="model.pricing.billing_mode"
                :per-character="model.pricing.output_cost_per_character"
                :per-input-second="model.pricing.input_cost_per_second"
              />
              <CatalogEmbeddingPrice
                v-else-if="modelListingCategory(model) === 'embedding' && model.pricing.input_cost_per_image_token != null"
                :input-per1k="model.pricing.input_per_1k_tokens"
                :per-image-input-token="model.pricing.input_cost_per_image_token"
              />
              <CatalogImagePrice
                v-else-if="modelListingCategory(model) === 'image'"
                :output-cost-per-image="model.pricing.output_cost_per_image"
                :output-cost-per-image-token="model.pricing.output_cost_per_image_token"
                :input-cost-per-image-token="model.pricing.input_cost_per_image_token"
                :input-per1k-tokens="model.pricing.input_per_1k_tokens"
              />
              <template v-else-if="modelListingCategory(model) === 'video'">
                <div class="min-w-0">
                  <template v-if="videoVariantOf(model).lines.length">
                    <p v-if="videoHeadlineOf(model)" class="mb-1 text-sm font-semibold text-gray-900 dark:text-white">
                      {{ videoHeadlineOf(model) }}
                    </p>
                    <CatalogTieredPriceGrid
                      mode="single"
                      :lines="videoGridLines(model)"
                      :price-label="t('models.outputPrice')"
                      :unit-label="t('pricing.perSecond')"
                    />
                  </template>
                  <CatalogTieredPriceGrid
                    v-else
                    mode="single"
                    :lines="[{ label: '', priceText: formatCatalogMediaPrice(model.pricing.output_cost_per_second) }]"
                    :price-label="t('models.outputPrice')"
                    :unit-label="t('pricing.perSecond')"
                  />
                </div>
              </template>
              <!-- Text token models: one grid for flat and tiered (分档列按需出现). -->
              <template v-else>
                <CatalogTieredPriceGrid
                  :lines="tokenGridLines(model)"
                  :input-label="t('models.inputPrice')"
                  :output-label="t('models.outputPrice')"
                  :unit-label="t('models.pricePerM')"
                />
              </template>
            </div>

            <!-- 3C Sapphire Arrow Tile -->
            <div v-if="isVariantC && skinId === '03'" class="hidden sm:col-span-1 sm:flex sm:justify-end">
              <span class="inline-flex h-8 w-8 items-center justify-center rounded-md border border-[#c7d7f4] bg-[#eff5ff] text-xs font-bold text-[#1d4ed8] transition group-hover:bg-[#1d4ed8] group-hover:text-white">→</span>
            </div>

            <!--
              Why the price varies (分档依据 / 高峰窗口). Prose, so it sits below the
              aligned price lines rather than inside a price column.
            -->
            <p
              v-if="variantOf(model).caption"
              class="mt-2 text-[10px] leading-snug text-gray-400 dark:text-dark-500"
              :class="isVariantC && skinId === '04' ? 'px-5 pb-4 mt-0' : isVariantC && skinId === '02' ? 'mt-0 w-full sm:basis-full' : isVariantC && skinId === '03' ? 'sm:col-span-12 sm:pl-[8.33%] mt-0' : ''"
              :data-tk="`models-marketplace-variant-caption-${model.model_id}`"
            >
              {{ variantOf(model).caption }}
            </p>
          </router-link>
        </div>
      </div>
    </div>

    <!-- Bottom CTA -->
    <div v-if="showBottomCta" class="pt-6 text-center">
      <RegistrationActionTk class="justify-center" />
    </div>
  </div>
</template>

<script setup lang="ts">
import RegistrationActionTk from '@/components/auth/RegistrationActionTk.vue'
import { ref, computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { getPublicPricing, type PublicCatalogModel } from '@/api/pricing'
import {
  formatCatalogMediaPrice,
  formatCatalogTokenPrice,
  pricingCatalogModality,
  type PricingCatalogModality,
} from '@/utils/pricingCatalogPresentation.tk'
import CatalogImagePrice from '@/components/catalog/CatalogImagePrice.tk.vue'
import {
  formatCatalogVendorLabel,
  normalizeCatalogVendorSlug,
} from '@/utils/catalogVendorIcon.tk'
import { catalogBrowseModelCardRoute } from '@/utils/catalogBrowseModelCardRoute.tk'
import {
  FLAT_PRICING_VARIANT,
  resolvePricingVariant,
  type PricingVariantView,
} from '@/utils/pricingVariants.tk'
import {
  formatCatalogVideoHeadline,
  resolveVideoPricingVariant,
  type VideoPricingVariantView,
} from '@/utils/videoPricingVariants.tk'
import ModelIcon from '@/components/common/ModelIcon.vue'
import CatalogViewSwitcher from '@/components/catalog/CatalogViewSwitcher.vue'
import CatalogTieredPriceGrid from '@/components/catalog/CatalogTieredPriceGrid.tk.vue'
import CatalogAudioPrice from '@/components/catalog/CatalogAudioPrice.tk.vue'
import CatalogEmbeddingPrice from '@/components/catalog/CatalogEmbeddingPrice.tk.vue'
import CatalogSignatureBanner from '@/components/catalog/CatalogSignatureBanner.tk.vue'
import type { CatalogTieredPriceLine } from '@/components/catalog/CatalogTieredPriceGrid.tk.vue'
import { resolveChromeBrand, resolveFacadeSkinId } from '@/features/home/marketProfile.tk'
import { sortCatalogForCallModel } from '@/utils/pricingCatalogPresentation.tk'
import { getActiveFacadeVariant } from '@/utils/theme.tk'

withDefaults(
  defineProps<{
    /** Guest landing keeps the signup CTA; authed console users already have quickstart in nav. */
    showBottomCta?: boolean
    /** Logged-in /models hub: browse/pricing tabs share the search toolbar row. */
    showViewSwitcher?: boolean
  }>(),
  { showBottomCta: true, showViewSwitcher: false },
)

const { t, te } = useI18n()
const authStore = useAuthStore()

const isAuthenticated = computed(() => authStore.isAuthenticated)
const hostname = typeof window !== 'undefined' ? window.location.hostname : ''
const skinId = computed(() => resolveFacadeSkinId(hostname))
const isCallModelHost = computed(() => resolveChromeBrand(hostname) === 'CallModel')
const isVariantC = computed(() => getActiveFacadeVariant() === 'c')

const loading = ref(true)
const models = ref<PublicCatalogModel[]>([])
const searchQuery = ref('')
const activeCategory = ref<string>('all')
const activeVendor = ref<string | null>(null)

const categoryFilters = computed(() => [
  { key: 'all', label: t('models.filterAll') },
  { key: 'text', label: t('models.filterText') },
  { key: 'embedding', label: t('models.filterEmbedding') },
  { key: 'audio', label: t('pricing.modality.audio') },
  { key: 'image', label: t('models.filterImage') },
  { key: 'video', label: t('models.filterVideo') },
])

function modelListingCategory(m: PublicCatalogModel): PricingCatalogModality {
  return pricingCatalogModality(m.pricing?.billing_mode)
}

/**
 * Price-variant lines per card, from the shared owner module — the same lines,
 * in the same order, as the /pricing table renders. A card that showed only the
 * first tier (or the off-peak price) would contradict the table it links to.
 *
 * Precomputed into a map because each card reads it from several places in the
 * template; resolving inline would rebuild the lines on every one.
 */
const videoVariantByModel = computed(() => {
  const map = new Map<string, VideoPricingVariantView>()
  for (const m of models.value) {
    if (modelListingCategory(m) !== 'video' || !m.pricing) {
      map.set(m.model_id, resolveVideoPricingVariant(undefined, t))
      continue
    }
    map.set(m.model_id, resolveVideoPricingVariant(m.pricing, t))
  }
  return map
})

function videoVariantOf(m: PublicCatalogModel): VideoPricingVariantView {
  return videoVariantByModel.value.get(m.model_id) ?? resolveVideoPricingVariant(m.pricing, t)
}

function videoHeadlineOf(m: PublicCatalogModel): string {
  return formatCatalogVideoHeadline(videoVariantOf(m), t)
}

function tokenGridLines(m: PublicCatalogModel): CatalogTieredPriceLine[] {
  const variant = variantOf(m)
  if (variant.lines.length > 0) {
    return variant.lines.map((line) => ({
      label: line.label,
      inputText: line.inputPer1K != null ? formatCatalogTokenPrice(line.inputPer1K) : null,
      outputText: line.outputPer1K != null ? formatCatalogTokenPrice(line.outputPer1K) : null,
    }))
  }
  const p = m.pricing
  if (!p) return []
  return [
    {
      label: '',
      inputText: formatCatalogTokenPrice(p.input_per_1k_tokens),
      outputText: formatCatalogTokenPrice(p.output_per_1k_tokens),
    },
  ]
}

function videoGridLines(m: PublicCatalogModel): CatalogTieredPriceLine[] {
  return videoVariantOf(m).lines.map((line) => ({
    label: line.label,
    priceText: formatCatalogMediaPrice(line.perSecond),
  }))
}

const variantByModel = computed(() => {
  const map = new Map<string, PricingVariantView>()
  for (const m of models.value) {
    const p = m.pricing
    if (!p) continue
    map.set(
      m.model_id,
      resolvePricingVariant(
        {
          flat: {
            inputPer1K: p.input_per_1k_tokens ?? null,
            outputPer1K: p.output_per_1k_tokens ?? null,
            cacheReadPer1K: p.cache_read_per_1k ?? null,
          },
          tiers: p.tiers?.map((tt) => ({
            minTokens: tt.min_tokens,
            maxTokens: tt.max_tokens ?? null,
            inputPer1K: tt.input_per_1k_tokens ?? null,
            outputPer1K: tt.output_per_1k_tokens ?? null,
            thinkingOutputPer1K: tt.thinking_output_per_1k_tokens ?? null,
            cacheReadPer1K: tt.cache_read_per_1k ?? null,
          })),
          peakValley: p.peak_valley
            ? {
                timezone: p.peak_valley.timezone,
                windows: p.peak_valley.windows,
                peakMultiplier: p.peak_valley.peak_multiplier,
				weekdaysOnly: p.peak_valley.weekdays_only,
                inputPer1K: p.peak_valley.input_per_1k_tokens,
                outputPer1K: p.peak_valley.output_per_1k_tokens,
                cacheReadPer1K: p.peak_valley.cache_read_per_1k ?? null,
              }
            : null,
        },
        t
      )
    )
  }
  return map
})

/** Variant lines for a card; `flat` (no extra lines) when the price is one number. */
function variantOf(m: PublicCatalogModel): PricingVariantView {
  return variantByModel.value.get(m.model_id) ?? FLAT_PRICING_VARIANT
}

/** LiteLLM uses modality-specific Vertex provider names; the marketplace groups by provider. */
function marketplaceVendor(m: PublicCatalogModel): string {
  return normalizeCatalogVendorSlug(m.vendor?.trim() || 'Unknown')
}

// Filter by category (billing_mode-driven — same truth as /pricing modality tabs)
const filteredByCategory = computed(() => {
  if (activeCategory.value === 'all') return models.value
  if (activeCategory.value === 'audio') return models.value.filter((m) => modelListingCategory(m) === 'audio')
  if (activeCategory.value === 'image') {
    return models.value.filter((m) => modelListingCategory(m) === 'image')
  }
  if (activeCategory.value === 'video') {
    return models.value.filter((m) => modelListingCategory(m) === 'video')
  }
  if (activeCategory.value === 'embedding') {
    return models.value.filter((m) => modelListingCategory(m) === 'embedding')
  }
  return models.value.filter((m) => modelListingCategory(m) === 'text')
})

// Vendor list derived from category-filtered models
const vendorList = computed(() => {
  const map = new Map<string, number>()
  for (const m of filteredByCategory.value) {
    const v = marketplaceVendor(m)
    map.set(v, (map.get(v) || 0) + 1)
  }
  return Array.from(map.entries())
    .map(([name, count]) => ({ name, count }))
    .sort((a, b) => b.count - a.count)
})

// Final filtered list
const filteredModels = computed(() => {
  let result = filteredByCategory.value

  // Vendor filter
  if (activeVendor.value) {
    result = result.filter(m => marketplaceVendor(m) === activeVendor.value)
  }

  // Search filter
  if (searchQuery.value.trim()) {
    const q = searchQuery.value.toLowerCase().trim()
    result = result.filter(m => m.model_id.toLowerCase().includes(q))
  }

  return sortCatalogForCallModel(result, isCallModelHost.value)
})

function formatCapabilityLabel(cap: string): string {
  const key = `models.capabilities.${cap}`
  if (te(key)) return t(key)
  return cap.replace(/_/g, ' ').replace(/\b\w/g, (c) => c.toUpperCase())
}

function capabilityClass(cap: string): string {
  switch (cap) {
    case 'vision':
      return 'bg-blue-50 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300'
    case 'image_generation':
      return 'bg-purple-50 text-purple-700 dark:bg-purple-900/30 dark:text-purple-300'
    case 'video_generation':
      return 'bg-pink-50 text-pink-700 dark:bg-pink-900/30 dark:text-pink-300'
    case 'tools':
    case 'function_calling':
      return 'bg-amber-50 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
    case 'thinking':
      return 'bg-teal-50 text-teal-700 dark:bg-teal-900/30 dark:text-teal-300'
    default:
      return 'bg-gray-50 text-gray-600 dark:bg-dark-700 dark:text-dark-300'
  }
}

onMounted(async () => {
  try {
    const response = await getPublicPricing()
    models.value = response.data
  } catch (e) {
    console.error('Failed to load model catalog:', e)
  } finally {
    loading.value = false
  }
})
</script>
