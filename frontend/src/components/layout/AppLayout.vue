<template>
  <slot v-if="alreadyInAppLayout" />
  <AppVariantCShell v-else-if="isVariantC">
    <slot />
  </AppVariantCShell>
  <div v-else class="min-h-screen bg-gray-50 dark:bg-dark-950 tk-app-canvas">
    <!-- Background Decoration -->
    <div class="pointer-events-none fixed inset-0 bg-mesh-gradient tk-ambient-glow"></div>

    <!-- Sidebar -->
    <AppSidebar />

    <!-- Main Content Area -->
    <div
      class="relative min-h-screen transition-all duration-300"
      :class="[sidebarCollapsed ? 'lg:ml-[72px]' : TK_SIDEBAR_MAIN_MARGIN_CLASS]"
    >
      <!-- Header -->
      <AppHeader />

      <!-- Main Content -->
      <main class="p-4 md:p-6 lg:p-8">
        <slot />
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import '@/styles/onboarding.css'
import { computed, inject, onMounted, provide } from 'vue'
import { useAppStore } from '@/stores'
import { useAuthStore } from '@/stores/auth'
import { useOnboardingTour } from '@/composables/useOnboardingTour'
import { useOnboardingStore } from '@/stores/onboarding'
import AppSidebar from './AppSidebar.vue'
import AppHeader from './AppHeader.vue'
import AppVariantCShell from './AppVariantCShell.tk.vue'
import { TK_SIDEBAR_MAIN_MARGIN_CLASS } from '@/constants/layout'
import { getActiveFacadeVariant } from '@/utils/theme.tk'

const alreadyInAppLayout = inject<boolean>('tkInAppLayout', false)
if (!alreadyInAppLayout) {
  provide('tkInAppLayout', true)
}

const appStore = useAppStore()
const authStore = useAuthStore()
const sidebarCollapsed = computed(() => appStore.sidebarCollapsed)
const isAdmin = computed(() => authStore.user?.role === 'admin')
const isVariantC = computed(() => getActiveFacadeVariant() === 'c')

const { replayTour } = useOnboardingTour({
  storageKey: isAdmin.value ? 'admin_guide' : 'user_guide',
  autoStart: !alreadyInAppLayout
})

const onboardingStore = useOnboardingStore()

onMounted(() => {
  if (!alreadyInAppLayout) {
    onboardingStore.setReplayCallback(replayTour)
  }
})

defineExpose({ replayTour })
</script>
