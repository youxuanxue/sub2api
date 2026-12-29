import { beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { ref } from 'vue'
import AppVariantCShell from '../AppVariantCShell.tk.vue'

const { authState, skinIdRef } = vi.hoisted(() => ({
  authState: {
    isAdmin: true,
    isSimpleMode: false,
    user: { id: 1, email: 'admin@example.com', username: 'admin', role: 'admin', balance: 100 },
    logout: vi.fn(),
  },
  skinIdRef: { value: '03' as '02' | '03' | '04' },
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/admin/dashboard', query: {}, params: {}, meta: { title: 'Dashboard' }, name: 'AdminDashboard' }),
  useRouter: () => ({ push: vi.fn() }),
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key,
      locale: ref('zh'),
    }),
  }
})

vi.mock('@/stores', () => ({
  useAuthStore: () => authState,
  useAppStore: () => ({
    publicSettingsLoaded: true,
    siteName: 'TestBrand',
    siteLogo: '',
    siteVersion: '1.8.462',
    contactInfo: '',
    docUrl: '',
    cachedPublicSettings: {},
  }),
  useAdminSettingsStore: () => ({
    fetch: vi.fn(),
    customMenuItems: [],
  }),
  useOnboardingStore: () => ({
    isCurrentStep: () => false,
    nextStep: vi.fn(),
    replay: vi.fn(),
  }),
}))

vi.mock('@/composables/useBatchImageAccess', () => ({
  useBatchImageAccess: () => ({ refreshBatchImageAccess: vi.fn() }),
}))

vi.mock('@/composables/useConsoleNavigation.tk', () => ({
  useConsoleNavigation: () => ({
    userNavGroups: ref([]),
    adminNavGroups: ref([]),
    userTopBar: ref({ directItems: [], overflowMenus: [], totalLeaves: 0 }),
    adminTopBar: ref({ directItems: [], overflowMenus: [], totalLeaves: 0 }),
  }),
}))

vi.mock('@/features/home/marketProfile.tk', () => ({
  resolveChromeBrand: () => 'TestBrand',
  resolveFacadeSkinId: () => skinIdRef.value,
}))

vi.mock('@/utils/branding', () => ({
  resolveSiteLogo: () => '/logo.svg',
}))

vi.mock('@/utils/featureFlags', () => ({
  FeatureFlags: { modelPlaza: 'modelPlaza' },
  isFeatureFlagEnabled: () => false,
}))

vi.mock('@/utils/siteBillingMode', () => ({
  resolveSiteBillingMode: () => 'balance',
}))

vi.mock('@/router/title', () => ({
  resolveRouteMetaKeys: () => ({ titleKey: '', descriptionKey: '' }),
}))

vi.mock('@/utils/theme.tk', () => ({
  applyStoredTheme: vi.fn(),
}))

function mountShell() {
  return mount(AppVariantCShell, {
    global: {
      stubs: {
        RouterLink: { template: '<a><slot /></a>' },
        AnnouncementBell: {
          props: ['tone', 'compact'],
          template: '<button data-testid="vc-announcement-bell" :data-tone="tone || \'light\'" :data-compact="String(Boolean(compact))">bell</button>',
        },
        LocaleSwitcher: {
          props: ['tone', 'compact'],
          template: '<button data-testid="vc-locale-switcher" :data-tone="tone || \'light\'" :data-compact="String(Boolean(compact))">zh</button>',
        },
        VariantCModuleBanner: true,
        Icon: true,
        VersionBadge: {
          props: ['version', 'tone'],
          template: '<span data-testid="vc-admin-version-badge" :data-tone="tone || \'light\'">v{{ version }}</span>',
        },
      },
    },
  })
}

describe('AppVariantCShell admin VersionBadge coverage', () => {
  beforeEach(() => {
    authState.isAdmin = true
  })

  it.each([
    ['04', 'light'],
    ['02', 'light'],
    ['03', 'dark'],
  ] as const)('renders admin-only version badge on skin %s with %s tone', (skin, expectedTone) => {
    skinIdRef.value = skin
    const wrapper = mountShell()
    const badge = wrapper.find('[data-testid="vc-admin-version-badge"]')
    expect(badge.exists()).toBe(true)
    expect(badge.text()).toContain('v1.8.462')
    expect(badge.attributes('data-tone')).toBe(expectedTone)

    if (skin === '03') {
      const masthead = wrapper.get('[data-testid="vc3-masthead-row"]')
      expect(masthead.classes()).not.toContain('overflow-hidden')
      const bell = masthead.get('[data-testid="vc-announcement-bell"]')
      const switcher = masthead.get('[data-testid="vc-locale-switcher"]')
      expect(bell.attributes('data-tone')).toBe('dark')
      expect(bell.attributes('data-compact')).toBe('true')
      expect(bell.element.parentElement?.className ?? '').not.toContain('bg-white/95')
      expect(switcher.attributes('data-tone')).toBe('dark')
      expect(switcher.attributes('data-compact')).toBe('true')
      expect(switcher.element.parentElement?.className ?? '').not.toContain('bg-white/95')
    }

    authState.isAdmin = false
    const guestWrapper = mountShell()
    expect(guestWrapper.find('[data-testid="vc-admin-version-badge"]').exists()).toBe(false)
  })
})
