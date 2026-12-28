import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import router from './router'
import i18n, { initI18n } from './i18n'
import { useAppStore } from '@/stores/app'
import { resolveChromeBrand, resolveHomepageProfile } from '@/features/home/marketProfile.tk'
import { applyHomepageSeo } from '@/features/home/homepageSeo.tk'
import { resolveDocumentTitle } from '@/router/title'
import { updateFavicon } from '@/utils/branding'
import { isIOSDevice } from '@/utils/device'
import { captureAttributionParams, initGoogleTagIfConfigured } from '@/utils/analytics.tk'
import { applyFacadeSkin, applyFacadeVariant, applyStoredTheme } from '@/utils/theme.tk'
import './style.css'

function initIOSViewportZoomFix() {
  // iOS Safari 在输入框字号小于 16px 时聚焦会自动放大页面，且失焦后不会恢复。
  // 限制 maximum-scale 可阻止该行为；iOS 10+ 用户仍可双指手动缩放，不影响可访问性。
  // 仅在 iOS 设备上注入，避免影响 Android Chrome 的手动缩放能力。
  if (!isIOSDevice()) return

  const viewport = document.querySelector('meta[name="viewport"]')
  if (!viewport) return

  const content = viewport.getAttribute('content') || ''
  if (/maximum-scale/i.test(content)) return
  viewport.setAttribute('content', `${content}, maximum-scale=1.0`)
}

async function bootstrap() {
  // Apply facade skin, layout variant, and stored theme globally before app mount to prevent first-frame flicker.
  applyFacadeSkin(window.location.hostname)
  applyFacadeVariant(window.location.hostname, window.location.search)
  applyStoredTheme()
  initIOSViewportZoomFix()
  captureAttributionParams()
  initGoogleTagIfConfigured()

  const app = createApp(App)
  const pinia = createPinia()
  app.use(pinia)

  // Initialize settings from injected config BEFORE mounting (prevents flash)
  // This must happen after pinia is installed but before router and i18n
  const appStore = useAppStore()
  appStore.initFromInjectedConfig()

  // Dual-facade: bootstrap title & canonical follow hostname chrome, never raw Settings site_name.
  const chromeBrand = resolveChromeBrand(window.location.hostname, appStore.siteName)
  applyHomepageSeo(resolveHomepageProfile(window.location.hostname))
  document.title = resolveDocumentTitle(undefined, chromeBrand)
  updateFavicon(appStore.siteLogo)

  await initI18n()

  app.use(router)
  app.use(i18n)

  // 等待路由器完成初始导航后再挂载，避免竞态条件导致的空白渲染
  await router.isReady()
  app.mount('#app')
}

bootstrap()
