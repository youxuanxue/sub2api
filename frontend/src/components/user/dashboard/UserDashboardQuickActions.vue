<template>
  <div class="card">
    <div class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('dashboard.quickActions') }}</h2>
    </div>
    <div class="space-y-3 p-4">
      <button @click="router.push('/keys')" class="tk-quick-action-item group flex w-full items-center gap-4 rounded-xl bg-gray-50 p-4 text-left transition-all duration-200 hover:bg-gray-100 dark:bg-dark-800/50 dark:hover:bg-dark-800">
        <div class="tk-quick-action-icon flex h-12 w-12 flex-shrink-0 items-center justify-center rounded-xl bg-white text-gray-600 transition-all duration-200 group-hover:scale-105 dark:bg-dark-700/70 dark:text-gray-300">
          <Icon name="key" size="lg" class="text-current" />
        </div>
        <div class="min-w-0 flex-1">
          <p class="text-sm font-medium text-gray-900 dark:text-white">{{ t('dashboard.createApiKey') }}</p>
          <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('dashboard.generateNewKey') }}</p>
        </div>
        <Icon
          name="chevronRight"
          size="md"
          class="tk-quick-action-chevron text-gray-400 transition-colors dark:text-dark-500"
        />
      </button>

      <button @click="router.push('/usage')" class="tk-quick-action-item group flex w-full items-center gap-4 rounded-xl bg-gray-50 p-4 text-left transition-all duration-200 hover:bg-gray-100 dark:bg-dark-800/50 dark:hover:bg-dark-800">
        <div class="tk-quick-action-icon flex h-12 w-12 flex-shrink-0 items-center justify-center rounded-xl bg-white text-gray-600 transition-all duration-200 group-hover:scale-105 dark:bg-dark-700/70 dark:text-gray-300">
          <Icon name="chart" size="lg" class="text-current" />
        </div>
        <div class="min-w-0 flex-1">
          <p class="text-sm font-medium text-gray-900 dark:text-white">{{ t('dashboard.viewUsage') }}</p>
          <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('dashboard.checkDetailedLogs') }}</p>
        </div>
        <Icon
          name="chevronRight"
          size="md"
          class="tk-quick-action-chevron text-gray-400 transition-colors dark:text-dark-500"
        />
      </button>

      <button v-if="canUseBatchImage" @click="router.push('/batch-image')" class="tk-quick-action-item group flex w-full items-center gap-4 rounded-xl bg-gray-50 p-4 text-left transition-all duration-200 hover:bg-gray-100 dark:bg-dark-800/50 dark:hover:bg-dark-800">
        <div class="tk-quick-action-icon flex h-12 w-12 flex-shrink-0 items-center justify-center rounded-xl bg-white text-gray-600 transition-all duration-200 group-hover:scale-105 dark:bg-dark-700/70 dark:text-gray-300">
          <Icon name="sparkles" size="lg" class="text-current" />
        </div>
        <div class="min-w-0 flex-1">
          <p class="text-sm font-medium text-gray-900 dark:text-white">{{ t('dashboard.batchImageAgent') }}</p>
          <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('dashboard.batchImageAgentDesc') }}</p>
        </div>
        <Icon
          name="chevronRight"
          size="md"
          class="tk-quick-action-chevron text-gray-400 transition-colors dark:text-dark-500"
        />
      </button>

      <button @click="router.push('/redeem')" class="tk-quick-action-item group flex w-full items-center gap-4 rounded-xl bg-gray-50 p-4 text-left transition-all duration-200 hover:bg-gray-100 dark:bg-dark-800/50 dark:hover:bg-dark-800">
        <div class="tk-quick-action-icon flex h-12 w-12 flex-shrink-0 items-center justify-center rounded-xl bg-white text-gray-600 transition-all duration-200 group-hover:scale-105 dark:bg-dark-700/70 dark:text-gray-300">
          <Icon name="gift" size="lg" class="text-current" />
        </div>
        <div class="min-w-0 flex-1">
          <p class="text-sm font-medium text-gray-900 dark:text-white">{{ t('dashboard.redeemCode') }}</p>
          <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('dashboard.addBalanceWithCode') }}</p>
        </div>
        <Icon
          name="chevronRight"
          size="md"
          class="tk-quick-action-chevron text-gray-400 transition-colors dark:text-dark-500"
        />
      </button>

      <!-- TK cold-start (US-028): Models & Pricing hub -->
      <router-link
        v-if="pricingCatalogPublic"
        to="/models"
        class="tk-quick-action-item group flex w-full items-center gap-4 rounded-xl bg-gray-50 p-4 text-left transition-all duration-200 hover:bg-gray-100 dark:bg-dark-800/50 dark:hover:bg-dark-800"
        data-tk="cold-start-quickaction-pricing"
      >
        <div class="tk-quick-action-icon flex h-12 w-12 flex-shrink-0 items-center justify-center rounded-xl bg-white text-gray-600 transition-all duration-200 group-hover:scale-105 dark:bg-dark-700/70 dark:text-gray-300">
          <Icon name="creditCard" size="lg" class="text-current" />
        </div>
        <div class="min-w-0 flex-1">
          <p class="text-sm font-medium text-gray-900 dark:text-white">{{ t('models.title') }}</p>
          <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('models.subtitle') }}</p>
        </div>
        <Icon
          name="chevronRight"
          size="md"
          class="tk-quick-action-chevron text-gray-400 transition-colors dark:text-dark-500"
        />
      </router-link>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { useBatchImageAccess } from '@/composables/useBatchImageAccess'

const router = useRouter()
const { t } = useI18n()
const { canUseBatchImage, refreshBatchImageAccess } = useBatchImageAccess()

// TK cold-start (US-028): mirror HomeView/AppHeader visibility logic so the
// pricing entry stays consistent across the public + signed-in surfaces.
const appStore = useAppStore()
const pricingCatalogPublic = computed(() => {
  const v = appStore.cachedPublicSettings?.pricing_catalog_public
  return v === undefined ? true : v
})

onMounted(() => {
  void refreshBatchImageAccess()
})
</script>
