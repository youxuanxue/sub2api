import { createI18n } from 'vue-i18n'

type LocaleCode = 'en' | 'zh'

type LocaleMessages = Record<string, any>

const LOCALE_KEY = 'tokenkey_locale'
const LEGACY_LOCALE_KEY = 'sub2api_locale'
const DEFAULT_LOCALE: LocaleCode = 'en'

const localeLoaders: Record<LocaleCode, () => Promise<{ default: LocaleMessages }>> = {
  en: () => import('./locales/en'),
  zh: () => import('./locales/zh')
}

function isLocaleCode(value: string): value is LocaleCode {
  return value === 'en' || value === 'zh'
}

function getSavedLocale(): LocaleCode | null {
  const saved = localStorage.getItem(LOCALE_KEY)
  if (saved && isLocaleCode(saved)) {
    return saved
  }

  const legacy = localStorage.getItem(LEGACY_LOCALE_KEY)
  if (legacy && isLocaleCode(legacy)) {
    localStorage.setItem(LOCALE_KEY, legacy)
    localStorage.removeItem(LEGACY_LOCALE_KEY)
    return legacy
  }

  return null
}

function getDefaultLocale(): LocaleCode {
  const saved = getSavedLocale()
  if (saved) {
    return saved
  }

  const browserLang = navigator.language.toLowerCase()
  if (browserLang.startsWith('zh')) {
    return 'zh'
  }

  return DEFAULT_LOCALE
}

export const i18n = createI18n({
  legacy: false,
  locale: getDefaultLocale(),
  fallbackLocale: DEFAULT_LOCALE,
  messages: {},
  // 禁用 HTML 消息警告 - 引导步骤使用富文本内容（driver.js 支持 HTML）
  // 这些内容是内部定义的，不存在 XSS 风险
  warnHtmlMessage: false
})

const loadedLocales = new Set<LocaleCode>()

export async function loadLocaleMessages(locale: LocaleCode): Promise<void> {
  if (loadedLocales.has(locale)) {
    return
  }

  const loader = localeLoaders[locale]
  const [module, tkHome, tkInviteTrial, tkLegacyMissing, tkSupplierSources, tkSubAccounts] = await Promise.all([
    loader(),
    import('./tk/home.tk'),
    import('./tk/inviteTrial.tk'),
    import('./tk/legacyMissing.tk'),
    import('./tk/supplierSources.tk'),
    import('./tk/subAccounts.tk'),
  ])
  i18n.global.setLocaleMessage(locale, module.default)
  // TK: deep-merge TokenKey-only home/landing strings over the upstream locale.
  // Keeps locales/{en,zh}.ts near-upstream and merge-safe (CLAUDE.md §5).
  i18n.global.mergeLocaleMessage(locale, tkHome.default[locale] ?? {})
  // TK: Invite-to-Trial admin strings (admin.users.inviteTrial.*).
  i18n.global.mergeLocaleMessage(locale, tkInviteTrial.default[locale] ?? {})
  // TK: legacy single-file locale keys not present in upstream split modules.
  i18n.global.mergeLocaleMessage(locale, tkLegacyMissing.default[locale] ?? {})
  i18n.global.mergeLocaleMessage(locale, tkSupplierSources.default[locale] ?? {})
  // TK: single-level enterprise sub-account strings (tk_123).
  i18n.global.mergeLocaleMessage(locale, tkSubAccounts.default[locale] ?? {})
  const tkOnboarding = await import('./tk/onboarding.tk')
  i18n.global.mergeLocaleMessage(locale, tkOnboarding.default[locale] ?? {})
  loadedLocales.add(locale)
}

export async function initI18n(): Promise<void> {
  const current = getLocale()
  await loadLocaleMessages(current)
  document.documentElement.setAttribute('lang', current)
}

export async function setLocale(locale: string): Promise<void> {
  if (!isLocaleCode(locale)) {
    return
  }

  await loadLocaleMessages(locale)
  i18n.global.locale.value = locale
  localStorage.setItem(LOCALE_KEY, locale)
  localStorage.removeItem(LEGACY_LOCALE_KEY)
  document.documentElement.setAttribute('lang', locale)

  // 同步更新浏览器页签标题，使其跟随语言切换
  const { resolveRouteDocumentTitle } = await import('@/router/title')
  const { default: router } = await import('@/router')
  const { useAppStore } = await import('@/stores/app')
  const { useAuthStore } = await import('@/stores/auth')
  const { useAdminSettingsStore } = await import('@/stores/adminSettings')
  const { resolveChromeBrand } = await import('@/features/home/marketProfile.tk')
  const route = router.currentRoute.value
  const appStore = useAppStore()
  const authStore = useAuthStore()
  const adminSettingsStore = useAdminSettingsStore()
  const customMenuItems = [
    ...(appStore.cachedPublicSettings?.custom_menu_items ?? []),
    ...(authStore.isAdmin ? adminSettingsStore.customMenuItems : []),
  ]
  document.title = resolveRouteDocumentTitle(
    route,
    resolveChromeBrand(window.location.hostname, appStore.siteName),
    customMenuItems,
  )
}

export function getLocale(): LocaleCode {
  const current = i18n.global.locale.value
  return isLocaleCode(current) ? current : DEFAULT_LOCALE
}

export const availableLocales = [
  { code: 'en', name: 'English', flag: '🇺🇸' },
  { code: 'zh', name: '中文', flag: '🇨🇳' }
] as const

export default i18n
