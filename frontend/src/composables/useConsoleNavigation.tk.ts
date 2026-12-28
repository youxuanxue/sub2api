import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { RouteRecordRaw } from 'vue-router'
import { useAdminSettingsStore, useAppStore, useAuthStore } from '@/stores'
import { FeatureFlags, makeSidebarFlag } from '@/utils/featureFlags'
import { resolveSiteBillingMode } from '@/utils/siteBillingMode'
import { useBatchImageAccess } from '@/composables/useBatchImageAccess'
import { resolveFacadeSkinId } from '@/features/home/marketProfile.tk'
import { userRoutes } from '@/router/user.tk'
import { adminRoutes } from '@/router/admin.tk'

export interface ConsoleNavItem {
  path: string
  label: string
  iconKey: string
  iconSvg?: string
  hideInSimpleMode?: boolean
  children?: ConsoleNavItem[]
  expandOnly?: boolean
  featureFlag?: () => boolean | undefined
}

export interface ConsoleNavLeaf {
  path: string
  label: string
  iconKey: string
  iconSvg?: string
  parentLabel?: string
  mergedChildren?: ConsoleNavLeaf[]
}

export interface ConsoleNavGroup {
  id: string
  indexLabel: string
  romanLabel: string
  label: string
  shortLabel: string
  iconKey: string
  items: ConsoleNavLeaf[]
}

const LEGACY_TRUST_CUSTOM_MENU_IDS = new Set(['trust', 'admin-trust'])

export const KNOWN_MANAGED_USER_PATHS: ReadonlySet<string> = new Set([
  '/',
  '/playground',
  '/dashboard',
  '/quickstart',
  '/models',
  '/studio',
  '/keys',
  '/sub-accounts',
  '/batch-image',
  '/usage',
  '/available-channels',
  '/monitor',
  '/trust-center',
  '/subscriptions',
  '/purchase',
  '/orders',
  '/payment/qrcode',
  '/redeem',
  '/affiliate',
  '/profile',
  '/feedback',
  '/settings/mcp',
  '/custom/:id',
])

export const KNOWN_MANAGED_ADMIN_PATHS: ReadonlySet<string> = new Set([
  '/admin',
  '/admin/dashboard',
  '/admin/ops',
  '/admin/users',
  '/admin/groups',
  '/admin/channels',
  '/admin/channels/pricing',
  '/admin/channels/monitor',
  '/admin/subscriptions',
  '/admin/accounts',
  '/admin/supplier-sources',
  '/admin/announcements',
  '/admin/feedback',
  '/admin/proxies',
  '/admin/security-audit',
  '/admin/risk-control',
  '/admin/prompt-audit',
  '/admin/redeem',
  '/admin/promo-codes',
  '/admin/orders',
  '/admin/orders/dashboard',
  '/admin/orders/plans',
  '/admin/usage',
  '/admin/trust-report',
  '/admin/plugins',
  '/admin/audit-logs',
  '/admin/settings',
  '/admin/affiliates',
  '/admin/affiliates/invites',
  '/admin/affiliates/rebates',
  '/admin/affiliates/transfers',
])

function joinRoutePath(parentPath: string, childPath: string): string {
  if (childPath.startsWith('/')) return childPath
  const base = parentPath.replace(/\/+$/, '')
  const rel = childPath.replace(/^\/+/, '')
  if (!rel) return base || '/'
  return `${base}/${rel}`
}

/**
 * Dynamically inspects shell route definitions so any NEW route added by future
 * upstream `sub2api` merges automatically surfaces in the Variant C overflow
 * ("更多 / More") menu and full module directory without manual shell edits.
 * Feature-gated known routes are tracked in `knownPaths` so disabled known
 * modules are NEVER re-injected as unknown routes.
 */
export function discoverUnmappedShellRoutes(
  routeRecords: readonly RouteRecordRaw[],
  mode: 'user' | 'admin',
  knownPaths: ReadonlySet<string>,
  translate: (key: string) => string,
  flagResolvers?: {
    payment?: () => boolean | undefined
    subscription?: () => boolean | undefined
    riskControl?: () => boolean | undefined
    pluginManagement?: () => boolean | undefined
  },
): ConsoleNavItem[] {
  const discovered: ConsoleNavItem[] = []
  const seen = new Set<string>()
  const simpleRestricted =
    mode === 'admin'
      ? ['/admin/subscriptions', '/admin/redeem']
      : ['/subscriptions', '/redeem']

  const walk = (records: readonly RouteRecordRaw[], parentPath: string) => {
    for (const rec of records) {
      const fullPath = joinRoutePath(parentPath, rec.path)
      if (rec.children?.length) {
        walk(rec.children, fullPath)
        continue
      }
      if (!rec.path || rec.redirect) continue
      if (fullPath.includes(':')) continue
      if (knownPaths.has(fullPath) || seen.has(fullPath)) continue
      seen.add(fullPath)

      const meta = (rec.meta ?? {}) as Record<string, unknown>
      const titleKey = typeof meta.titleKey === 'string' ? meta.titleKey : ''
      const rawTitle = typeof meta.title === 'string' ? meta.title : ''
      const label = titleKey ? translate(titleKey) : rawTitle || fullPath

      let featureFlag: (() => boolean | undefined) | undefined
      if (meta.requiresPayment && flagResolvers?.payment) featureFlag = flagResolvers.payment
      else if (meta.requiresSubscription && flagResolvers?.subscription) featureFlag = flagResolvers.subscription
      else if (meta.requiresRiskControl && flagResolvers?.riskControl) featureFlag = flagResolvers.riskControl
      else if (meta.requiresPluginManagement && flagResolvers?.pluginManagement) featureFlag = flagResolvers.pluginManagement

      discovered.push({
        path: fullPath,
        label,
        iconKey: 'cube',
        hideInSimpleMode: simpleRestricted.some((p) => fullPath.startsWith(p)),
        featureFlag,
      })
    }
  }

  walk(routeRecords, '')
  return discovered
}

function applyFeatureFlags(items: ConsoleNavItem[]): ConsoleNavItem[] {
  const out: ConsoleNavItem[] = []
  for (const item of items) {
    if (item.featureFlag && item.featureFlag() === false) continue
    if (item.children) {
      out.push({ ...item, children: applyFeatureFlags(item.children) })
    } else {
      out.push(item)
    }
  }
  return out
}

export function flattenNavItems(items: ConsoleNavItem[]): ConsoleNavLeaf[] {
  const leaves: ConsoleNavLeaf[] = []
  for (const item of items) {
    if (item.children?.length) {
      for (const child of item.children) {
        leaves.push({
          path: child.path,
          label: child.label,
          iconKey: child.iconKey || item.iconKey,
          iconSvg: child.iconSvg,
          parentLabel: item.label,
        })
      }
    } else {
      leaves.push({
        path: item.path,
        label: item.label,
        iconKey: item.iconKey,
        iconSvg: item.iconSvg,
      })
    }
  }
  return leaves
}

interface GroupSpec {
  id: string
  labelZh: string
  labelEn: string
  shortZh: string
  shortEn: string
  iconKey: string
  paths: readonly string[]
}

const ROMAN = ['I', 'II', 'III', 'IV', 'V', 'VI', 'VII', 'VIII']

const USER_GROUPS: readonly GroupSpec[] = [
  {
    id: 'overview',
    labelZh: '总览接入',
    labelEn: 'Overview',
    shortZh: '总览',
    shortEn: 'Home',
    iconKey: 'grid',
    paths: ['/dashboard', '/quickstart'],
  },
  {
    id: 'models',
    labelZh: '模型与创作',
    labelEn: 'Models & Lab',
    shortZh: '模型',
    shortEn: 'Models',
    iconKey: 'sparkles',
    paths: ['/models', '/studio', '/batch-image'],
  },
  {
    id: 'keys',
    labelZh: '密钥与团队',
    labelEn: 'Keys & Team',
    shortZh: '密钥',
    shortEn: 'Keys',
    iconKey: 'key',
    paths: ['/keys', '/sub-accounts', '/settings/mcp'],
  },
  {
    id: 'observe',
    labelZh: '用量与渠道',
    labelEn: 'Usage & Status',
    shortZh: '监控',
    shortEn: 'Status',
    iconKey: 'chart',
    paths: ['/usage', '/available-channels', '/monitor', '/trust-center'],
  },
  {
    id: 'billing',
    labelZh: '账单与额度',
    labelEn: 'Billing',
    shortZh: '账单',
    shortEn: 'Billing',
    iconKey: 'creditCard',
    paths: ['/subscriptions', '/purchase', '/orders', '/redeem', '/affiliate'],
  },
  {
    id: 'account',
    labelZh: '账户与支持',
    labelEn: 'Account',
    shortZh: '账户',
    shortEn: 'Account',
    iconKey: 'user',
    paths: ['/profile', '/feedback'],
  },
]

const ADMIN_GROUPS: readonly GroupSpec[] = [
  {
    id: 'ops',
    labelZh: '监控观测',
    labelEn: 'Observe',
    shortZh: '监控',
    shortEn: 'Ops',
    iconKey: 'chart',
    paths: ['/admin/dashboard', '/admin/ops', '/admin/usage', '/admin/trust-report'],
  },
  {
    id: 'supply',
    labelZh: '供应与路由',
    labelEn: 'Supply & Routing',
    shortZh: '路由',
    shortEn: 'Supply',
    iconKey: 'server',
    paths: [
      '/admin/accounts',
      '/admin/supplier-sources',
      '/admin/groups',
      '/admin/channels/pricing',
      '/admin/channels/monitor',
      '/admin/proxies',
    ],
  },
  {
    id: 'customers',
    labelZh: '用户与订阅',
    labelEn: 'Customers',
    shortZh: '用户',
    shortEn: 'Users',
    iconKey: 'users',
    paths: ['/admin/users', '/admin/subscriptions', '/admin/announcements', '/admin/feedback'],
  },
  {
    id: 'commerce',
    labelZh: '交易与营销',
    labelEn: 'Commerce',
    shortZh: '财务',
    shortEn: 'Orders',
    iconKey: 'creditCard',
    paths: [
      '/admin/orders/dashboard',
      '/admin/orders',
      '/admin/orders/plans',
      '/admin/redeem',
      '/admin/promo-codes',
    ],
  },
  {
    id: 'security',
    labelZh: '安全与审计',
    labelEn: 'Security',
    shortZh: '安全',
    shortEn: 'Audit',
    iconKey: 'shield',
    paths: ['/admin/risk-control', '/admin/prompt-audit', '/admin/audit-logs'],
  },
  {
    id: 'system',
    labelZh: '系统与扩展',
    labelEn: 'System',
    shortZh: '系统',
    shortEn: 'System',
    iconKey: 'cog',
    paths: ['/admin/plugins', '/admin/settings', '/keys', '/settings/mcp'],
  },
]

/**
 * Pure SSOT mapper from upstream `NavItem[]` into top/hybrid navigation groups.
 * Any unrecognized future upstream route automatically lands in a catch-all
 * "扩展与更多 / More" group so zero routes are ever orphaned across upstream upgrades.
 */
export function groupNavItemsForTopShell(
  items: ConsoleNavItem[],
  mode: 'user' | 'admin',
  locale = 'zh',
): ConsoleNavGroup[] {
  const isEn = locale.toLowerCase().startsWith('en')
  const specs = mode === 'admin' ? ADMIN_GROUPS : USER_GROUPS
  const leaves = flattenNavItems(items)
  const used = new Set<number>()
  const groups: ConsoleNavGroup[] = []

  specs.forEach((spec) => {
    const matched: ConsoleNavLeaf[] = []
    for (const targetPath of spec.paths) {
      const idx = leaves.findIndex((leaf, i) => !used.has(i) && leaf.path === targetPath)
      if (idx !== -1) {
        used.add(idx)
        matched.push(leaves[idx])
      }
    }
    if (matched.length > 0) {
      const num = groups.length + 1
      groups.push({
        id: spec.id,
        indexLabel: String(num).padStart(2, '0'),
        romanLabel: ROMAN[num - 1] ?? String(num),
        label: isEn ? spec.labelEn : spec.labelZh,
        shortLabel: isEn ? spec.shortEn : spec.shortZh,
        iconKey: spec.iconKey,
        items: matched,
      })
    }
  })

  // Automatic catch-all bucket for custom menu items & future upstream routes
  const leftovers = leaves.filter((_, idx) => !used.has(idx))
  if (leftovers.length > 0) {
    const num = groups.length + 1
    groups.push({
      id: 'more',
      indexLabel: String(num).padStart(2, '0'),
      romanLabel: ROMAN[num - 1] ?? String(num),
      label: isEn ? 'More Modules' : '扩展与更多',
      shortLabel: isEn ? 'More' : '更多',
      iconKey: 'cube',
      items: leftovers,
    })
  }

  return groups
}

export function useConsoleNavigation() {
  const { t, locale } = useI18n()
  const appStore = useAppStore()
  const authStore = useAuthStore()
  const adminSettingsStore = useAdminSettingsStore()
  const { canUseBatchImage } = useBatchImageAccess()

  const flagChannelMonitor = makeSidebarFlag(FeatureFlags.channelMonitor)
  const flagPayment = makeSidebarFlag(FeatureFlags.payment)
  const flagAvailableChannels = makeSidebarFlag(FeatureFlags.availableChannels)
  const flagSubscription = makeSidebarFlag(FeatureFlags.subscription)
  const flagGlobalTrustReportCustomer = makeSidebarFlag(FeatureFlags.trustReportCustomer)
  const flagUserTrustReport = () =>
    flagGlobalTrustReportCustomer() && authStore.user?.trust_report_enabled !== false
  const flagGlobalAffiliate = makeSidebarFlag(FeatureFlags.affiliate)
  const flagAffiliate = () => flagGlobalAffiliate() && authStore.user?.affiliate_enabled !== false
  const flagSubAccounts = () =>
    authStore.user?.sub_account_management_enabled === true && !authStore.user?.parent_user_id
  const flagRiskControl = makeSidebarFlag(FeatureFlags.riskControl)
  const flagPluginManagement = makeSidebarFlag(FeatureFlags.pluginManagement)
  const flagMCP = makeSidebarFlag(FeatureFlags.mcp)
  const flagOpsMonitoring = () => adminSettingsStore.opsMonitoringEnabled
  const flagBatchImageAccess = () => canUseBatchImage.value

  const purchaseNavLabel = computed(() => {
    switch (resolveSiteBillingMode(appStore.cachedPublicSettings)) {
      case 'recharge_only':
        return t('nav.recharge')
      case 'subscription_only':
        return t('nav.subscribe')
      default:
        return t('nav.buySubscription')
    }
  })

  const customMenuItemsForUser = computed(() => {
    const items = appStore.cachedPublicSettings?.custom_menu_items ?? []
    return items
      .filter((item) => item.visibility === 'user' && !LEGACY_TRUST_CUSTOM_MENU_IDS.has(item.id))
      .sort((a, b) => a.sort_order - b.sort_order)
  })

  const customMenuItemsForAdmin = computed(() =>
    adminSettingsStore.customMenuItems
      .filter((item) => item.visibility === 'admin' && !LEGACY_TRUST_CUSTOM_MENU_IDS.has(item.id))
      .sort((a, b) => a.sort_order - b.sort_order),
  )

  function buildSelfNavItems(withDashboard: boolean): ConsoleNavItem[] {
    const items: ConsoleNavItem[] = []
    if (withDashboard) {
      items.push({ path: '/dashboard', label: t('nav.dashboard'), iconKey: 'grid' })
    }
    items.push(
      { path: '/quickstart', label: t('nav.quickstart'), iconKey: 'sparkles' },
      { path: '/models', label: t('nav.modelMarketplace'), iconKey: 'cube' },
      { path: '/studio', label: t('nav.studio'), iconKey: 'sparkles' },
      { path: '/keys', label: t('nav.apiKeys'), iconKey: 'key' },
      { path: '/sub-accounts', label: t('nav.subAccounts'), iconKey: 'users', hideInSimpleMode: true, featureFlag: flagSubAccounts },
      { path: '/batch-image', label: t('nav.batchImage'), iconKey: 'sparkles', hideInSimpleMode: true, featureFlag: flagBatchImageAccess },
      { path: '/usage', label: t('nav.usage'), iconKey: 'chart', hideInSimpleMode: true },
      { path: '/available-channels', label: t('nav.availableChannels'), iconKey: 'server', hideInSimpleMode: true, featureFlag: flagAvailableChannels },
      { path: '/monitor', label: t('nav.channelStatus'), iconKey: 'chart', featureFlag: flagChannelMonitor },
      ...(withDashboard
        ? [{ path: '/trust-center', label: t('nav.trustReport'), iconKey: 'shield', featureFlag: flagUserTrustReport }]
        : []),
      { path: '/subscriptions', label: t('nav.mySubscriptions'), iconKey: 'creditCard', hideInSimpleMode: true, featureFlag: flagSubscription },
      { path: '/purchase', label: purchaseNavLabel.value, iconKey: 'creditCard', hideInSimpleMode: true, featureFlag: flagPayment },
      { path: '/orders', label: t('nav.myOrders'), iconKey: 'creditCard', hideInSimpleMode: true, featureFlag: flagPayment },
      { path: '/redeem', label: t('nav.redeem'), iconKey: 'gift', hideInSimpleMode: true },
      { path: '/affiliate', label: t('nav.affiliate'), iconKey: 'users', hideInSimpleMode: true, featureFlag: flagAffiliate },
      { path: '/profile', label: t('nav.profile'), iconKey: 'user' },
      { path: '/feedback', label: t('nav.feedback'), iconKey: 'chat' },
      { path: '/settings/mcp', label: t('mcp.title'), iconKey: 'terminal', featureFlag: flagMCP },
      ...customMenuItemsForUser.value.map((item): ConsoleNavItem => ({
        path: `/custom/${item.id}`,
        label: item.label,
        iconKey: 'cube',
        iconSvg: item.icon_svg,
      })),
    )
    return items
  }

  function finalizeNav(items: ConsoleNavItem[]): ConsoleNavItem[] {
    const visible = applyFeatureFlags(items)
    return authStore.isSimpleMode ? visible.filter((item) => !item.hideInSimpleMode) : visible
  }

  const userDynamicUpstreamItems = computed(() =>
    discoverUnmappedShellRoutes(userRoutes, 'user', KNOWN_MANAGED_USER_PATHS, t, {
      payment: flagPayment,
      subscription: flagSubscription,
    }),
  )

  const adminDynamicUpstreamItems = computed(() =>
    discoverUnmappedShellRoutes(adminRoutes, 'admin', KNOWN_MANAGED_ADMIN_PATHS, t, {
      payment: flagPayment,
      subscription: flagSubscription,
      riskControl: flagRiskControl,
      pluginManagement: flagPluginManagement,
    }),
  )

  const userNavItems = computed(() =>
    finalizeNav([
      ...buildSelfNavItems(true),
      ...userDynamicUpstreamItems.value,
    ]),
  )
  const personalNavItems = computed(() => finalizeNav(buildSelfNavItems(false)))

  const adminNavItems = computed((): ConsoleNavItem[] => {
    const baseItems: ConsoleNavItem[] = [
      { path: '/admin/dashboard', label: t('nav.dashboard'), iconKey: 'grid' },
      { path: '/admin/ops', label: t('nav.ops'), iconKey: 'chart', featureFlag: flagOpsMonitoring },
      { path: '/admin/users', label: t('nav.users'), iconKey: 'users', hideInSimpleMode: true },
      { path: '/admin/groups', label: t('nav.groups'), iconKey: 'server' },
      {
        path: '/admin/channels',
        label: t('nav.channelManagement'),
        iconKey: 'server',
        hideInSimpleMode: true,
        expandOnly: true,
        children: [
          { path: '/admin/channels/pricing', label: t('nav.channelPricing'), iconKey: 'creditCard' },
          { path: '/admin/channels/monitor', label: t('nav.channelMonitor'), iconKey: 'chart' },
        ],
      },
      { path: '/admin/subscriptions', label: t('nav.subscriptions'), iconKey: 'creditCard', hideInSimpleMode: true },
      { path: '/admin/accounts', label: t('nav.accounts'), iconKey: 'globe' },
      { path: '/admin/supplier-sources', label: t('admin.supplierSources.title'), iconKey: 'server', hideInSimpleMode: true },
      { path: '/admin/announcements', label: t('nav.announcements'), iconKey: 'bell' },
      { path: '/admin/feedback', label: t('nav.feedback'), iconKey: 'chat' },
      { path: '/admin/proxies', label: t('nav.proxies'), iconKey: 'server' },
      {
        path: '/admin/security-audit',
        label: t('nav.securityAudit'),
        iconKey: 'shield',
        expandOnly: true,
        featureFlag: flagRiskControl,
        children: [
          { path: '/admin/risk-control', label: t('nav.contentModeration'), iconKey: 'shield' },
          { path: '/admin/prompt-audit', label: t('nav.promptAudit'), iconKey: 'shield' },
        ],
      },
      { path: '/admin/redeem', label: t('nav.redeemCodes'), iconKey: 'gift', hideInSimpleMode: true },
      { path: '/admin/promo-codes', label: t('nav.promoCodes'), iconKey: 'gift', hideInSimpleMode: true },
      {
        path: '/admin/orders',
        label: t('nav.orderManagement'),
        iconKey: 'creditCard',
        hideInSimpleMode: true,
        expandOnly: true,
        children: [
          { path: '/admin/orders/dashboard', label: t('nav.paymentDashboard'), iconKey: 'chart' },
          { path: '/admin/orders', label: t('nav.orderManagement'), iconKey: 'creditCard' },
          { path: '/admin/orders/plans', label: t('nav.paymentPlans'), iconKey: 'creditCard' },
        ],
      },
      { path: '/admin/usage', label: t('nav.usage'), iconKey: 'chart' },
      { path: '/admin/trust-report', label: t('nav.trustReport'), iconKey: 'shield' },
      { path: '/admin/plugins', label: t('nav.plugins'), iconKey: 'cube', hideInSimpleMode: true, featureFlag: flagPluginManagement },
      { path: '/admin/audit-logs', label: t('nav.auditLogs'), iconKey: 'shield', hideInSimpleMode: true },
      ...adminDynamicUpstreamItems.value,
    ]

    const visible = applyFeatureFlags(baseItems)
    if (authStore.isSimpleMode) {
      const filtered = visible.filter((item) => !item.hideInSimpleMode)
      filtered.push({ path: '/keys', label: t('nav.apiKeys'), iconKey: 'key' })
      if (flagMCP()) filtered.push({ path: '/settings/mcp', label: t('mcp.title'), iconKey: 'terminal' })
      filtered.push({ path: '/admin/settings', label: t('nav.settings'), iconKey: 'cog' })
      for (const cm of customMenuItemsForAdmin.value) {
        filtered.push({ path: `/custom/${cm.id}`, label: cm.label, iconKey: 'cube', iconSvg: cm.icon_svg })
      }
      return filtered
    }
    visible.push({ path: '/admin/settings', label: t('nav.settings'), iconKey: 'cog' })
    for (const cm of customMenuItemsForAdmin.value) {
      visible.push({ path: `/custom/${cm.id}`, label: cm.label, iconKey: 'cube', iconSvg: cm.icon_svg })
    }
    return visible
  })

  const userNavGroups = computed(() => groupNavItemsForTopShell(userNavItems.value, 'user', locale.value))
  const personalNavGroups = computed(() => groupNavItemsForTopShell(personalNavItems.value, 'user', locale.value))
  const adminNavGroups = computed(() => groupNavItemsForTopShell(adminNavItems.value, 'admin', locale.value))

  const persona = computed(() =>
    resolveNavPersonaFromSkin(
      resolveFacadeSkinId(typeof window !== 'undefined' ? window.location.hostname : ''),
    ),
  )

  const userTopBar = computed(() => buildDirectTopBarModel(userNavItems.value, 'user', locale.value, persona.value))
  const adminTopBar = computed(() => buildDirectTopBarModel(adminNavItems.value, 'admin', locale.value, persona.value))

  return {
    userNavItems,
    personalNavItems,
    adminNavItems,
    userNavGroups,
    personalNavGroups,
    adminNavGroups,
    userTopBar,
    adminTopBar,
  }
}

export interface ConsoleOverflowMenu {
  id: string
  label: string
  items: ConsoleNavLeaf[]
}

export interface DirectTopBarModel {
  directItems: ConsoleNavLeaf[]
  overflowMenus: ConsoleOverflowMenu[]
  totalLeaves: number
}

export type NavPersona = 'atelier' | 'devcloud' | 'govcompute'

export function resolveNavPersonaFromSkin(skinId: string): NavPersona {
  if (skinId === '02') return 'devcloud'
  if (skinId === '03') return 'govcompute'
  return 'atelier'
}

const USER_DIRECT_PRIORITY_BY_PERSONA: Record<NavPersona, readonly string[]> = {
  atelier: [
    '/dashboard',
    '/models',
    '/studio',
    '/trust-center',
    '/keys',
    '/quickstart',
    '/usage',
    '/available-channels',
    '/monitor',
    '/purchase',
    '/subscriptions',
    '/orders',
    '/redeem',
    '/affiliate',
    '/feedback',
  ],
  devcloud: [
    '/dashboard',
    '/keys',
    '/studio',
    '/models',
    '/usage',
    '/quickstart',
    '/available-channels',
    '/monitor',
    '/trust-center',
    '/purchase',
    '/subscriptions',
    '/orders',
  ],
  govcompute: [
    '/dashboard',
    '/keys',
    '/models',
    '/studio',
    '/quickstart',
    '/available-channels',
    '/monitor',
    '/usage',
    '/trust-center',
    '/purchase',
    '/subscriptions',
    '/orders',
  ],
}

const ADMIN_DIRECT_PRIORITY_BY_PERSONA: Record<NavPersona, readonly string[]> = {
  atelier: [
    '/admin/dashboard',
    '/admin/trust-report',
    '/admin/users',
    '/admin/groups',
    '/admin/accounts',
    '/admin/supplier-sources',
    '/admin/channels/pricing',
    '/admin/channels/monitor',
    '/admin/subscriptions',
    '/admin/orders',
    '/admin/usage',
    '/admin/redeem',
    '/admin/promo-codes',
    '/admin/announcements',
    '/admin/settings',
  ],
  devcloud: [
    '/admin/dashboard',
    '/admin/accounts',
    '/admin/channels/pricing',
    '/admin/channels/monitor',
    '/admin/groups',
    '/admin/supplier-sources',
    '/admin/users',
    '/admin/subscriptions',
    '/admin/usage',
    '/admin/orders',
    '/admin/trust-report',
    '/admin/settings',
  ],
  govcompute: [
    '/admin/dashboard',
    '/admin/users',
    '/admin/groups',
    '/admin/accounts',
    '/admin/supplier-sources',
    '/admin/channels/pricing',
    '/admin/channels/monitor',
    '/admin/subscriptions',
    '/admin/usage',
    '/admin/trust-report',
    '/admin/orders',
    '/admin/settings',
  ],
}

const PERSONA_USER_LABELS_EN: Partial<Record<NavPersona, Record<string, string>>> = {
  devcloud: {
    '/dashboard': 'Overview',
    '/keys': 'API Keys',
    '/studio': 'Playground',
    '/models': 'Catalog',
    '/usage': 'Logs',
    '/quickstart': 'SDK Docs',
    '/available-channels': 'Endpoints',
    '/monitor': 'Health',
    '/trust-center': 'Benchmarks',
    '/purchase': 'Credits',
    '/subscriptions': 'Plans',
    '/orders': 'Invoices',
  },
}

const PERSONA_USER_LABELS_ZH: Partial<Record<NavPersona, Record<string, string>>> = {
  atelier: {
    '/trust-center': '评测可信',
    '/keys': 'API密钥',
    '/purchase': '充值订阅',
  },
  devcloud: {
    '/dashboard': '总览',
    '/keys': '密钥管理',
    '/studio': '在线沙盒',
    '/models': '模型目录',
    '/usage': '调用日志',
    '/quickstart': '开发文档',
    '/available-channels': '路由节点',
    '/monitor': '健康状态',
    '/trust-center': '基准跑分',
    '/purchase': '额度充值',
    '/subscriptions': '套餐',
    '/orders': '账单',
  },
  govcompute: {
    '/dashboard': '运行总览',
    '/keys': '访问凭证',
    '/models': '模型目录',
    '/studio': '在线调试',
    '/quickstart': '接入规范',
    '/available-channels': '算力通道',
    '/monitor': 'SLA 状态',
    '/usage': '调用流水',
    '/trust-center': '质量合规基线',
    '/purchase': '账户额度',
    '/subscriptions': '资源包',
    '/orders': '结算单据',
  },
}

const PERSONA_ADMIN_LABELS_EN: Partial<Record<NavPersona, Record<string, string>>> = {
  devcloud: {
    '/admin/dashboard': 'Overview',
    '/admin/ops': 'Telemetry',
    '/admin/accounts': 'Upstreams',
    '/admin/channels/pricing': 'Rates',
    '/admin/channels/monitor': 'Probes',
    '/admin/groups': 'Pools',
    '/admin/supplier-sources': 'Providers',
    '/admin/users': 'Customers',
    '/admin/usage': 'Logs',
    '/admin/orders': 'Billing',
    '/admin/trust-report': 'Benchmarks',
    '/admin/settings': 'Config',
  },
}

const PERSONA_ADMIN_LABELS_ZH: Partial<Record<NavPersona, Record<string, string>>> = {
  atelier: {
    '/admin/trust-report': '评测可信',
    '/admin/proxies': 'IP管理',
  },
  govcompute: {
    '/admin/dashboard': '运行总览',
    '/admin/ops': '调度态势',
    '/admin/users': '租户管理',
    '/admin/groups': '资源分组',
    '/admin/accounts': '通道实例',
    '/admin/supplier-sources': '上游供给',
    '/admin/channels/pricing': '计费目录',
    '/admin/channels/monitor': '质量巡检',
    '/admin/usage': '审计流水',
    '/admin/trust-report': '合规基线',
    '/admin/orders': '结算订单',
    '/admin/settings': '平台配置',
  },
}

const ADMIN_COMMERCE_PATHS: readonly string[] = [
  '/admin/subscriptions',
  '/admin/orders/dashboard',
  '/admin/orders/plans',
  '/admin/redeem',
  '/admin/promo-codes',
  '/admin/announcements',
  '/admin/feedback',
]

function applyPersonaLabel(
  leaf: ConsoleNavLeaf,
  mode: 'user' | 'admin',
  isEn: boolean,
  persona: NavPersona,
): ConsoleNavLeaf {
  const dict =
    mode === 'admin'
      ? isEn
        ? PERSONA_ADMIN_LABELS_EN[persona]
        : PERSONA_ADMIN_LABELS_ZH[persona]
      : isEn
        ? PERSONA_USER_LABELS_EN[persona]
        : PERSONA_USER_LABELS_ZH[persona]
  const override = dict?.[leaf.path]
  return override ? { ...leaf, label: override } : leaf
}

/**
 * First-level direct top-bar model: surfaces 12 high-frequency modules directly
 * as 1-click links in persona-specific priority order & vocabulary, and folds
 * remaining modules into at most 1 user popover (`id: 'more'`) or 2 admin
 * popovers (`commerce`, `system`), with zero orphaned routes.
 */
export function buildDirectTopBarModel(
  items: ConsoleNavItem[],
  mode: 'user' | 'admin',
  locale = 'zh',
  persona: NavPersona = 'atelier',
): DirectTopBarModel {
  const isEn = locale.toLowerCase().startsWith('en')
  const leaves = flattenNavItems(items)
  const used = new Set<number>()
  const priority =
    mode === 'admin'
      ? ADMIN_DIRECT_PRIORITY_BY_PERSONA[persona]
      : USER_DIRECT_PRIORITY_BY_PERSONA[persona]
  const directItems: ConsoleNavLeaf[] = []

  for (const targetPath of priority) {
    const idx = leaves.findIndex((leaf, i) => !used.has(i) && leaf.path === targetPath)
    if (idx !== -1) {
      used.add(idx)
      const mapped = applyPersonaLabel(leaves[idx], mode, isEn, persona)
      if (mode === 'admin' && targetPath === '/admin/dashboard') {
        const opsIdx = leaves.findIndex((leaf, i) => !used.has(i) && leaf.path === '/admin/ops')
        if (opsIdx !== -1) {
          used.add(opsIdx)
          mapped.mergedChildren = [applyPersonaLabel(leaves[opsIdx], mode, isEn, persona)]
        }
      }
      directItems.push(mapped)
    }
  }

  const overflowMenus: ConsoleOverflowMenu[] = []

  if (mode === 'admin') {
    if (persona === 'atelier') {
      const remainingItems = leaves
        .filter((_, idx) => !used.has(idx))
        .map((leaf) => applyPersonaLabel(leaf, mode, isEn, persona))
      if (remainingItems.length > 0) {
        overflowMenus.push({
          id: 'more',
          label: isEn ? 'More' : '更多模块',
          items: remainingItems,
        })
      }
    } else {
      const commerceItems: ConsoleNavLeaf[] = []
      for (const targetPath of ADMIN_COMMERCE_PATHS) {
        const idx = leaves.findIndex((leaf, i) => !used.has(i) && leaf.path === targetPath)
        if (idx !== -1) {
          used.add(idx)
          commerceItems.push(applyPersonaLabel(leaves[idx], mode, isEn, persona))
        }
      }
      if (commerceItems.length > 0) {
        const commerceLabel =
          persona === 'devcloud'
            ? isEn
              ? 'Finance'
              : '账务'
            : isEn
              ? 'Billing & Ops'
              : '运营结算'
        overflowMenus.push({
          id: 'commerce',
          label: commerceLabel,
          items: commerceItems,
        })
      }
      const systemItems = leaves
        .filter((_, idx) => !used.has(idx))
        .map((leaf) => applyPersonaLabel(leaf, mode, isEn, persona))
      if (systemItems.length > 0) {
        const systemLabel =
          persona === 'devcloud'
            ? isEn
              ? 'Security'
              : '安全'
            : isEn
              ? 'Security & Ext'
              : '安全合规'
        overflowMenus.push({
          id: 'system',
          label: systemLabel,
          items: systemItems,
        })
      }
    }
  } else {
    const moreItems = leaves
      .filter((_, idx) => !used.has(idx))
      .map((leaf) => applyPersonaLabel(leaf, mode, isEn, persona))
    if (moreItems.length > 0) {
      const moreLabel =
        persona === 'devcloud'
          ? isEn
            ? 'Account'
            : '账户'
          : persona === 'govcompute'
            ? isEn
              ? 'More'
              : '系统配套'
            : isEn
              ? 'More'
              : '更多'
      overflowMenus.push({
        id: 'more',
        label: moreLabel,
        items: moreItems,
      })
    }
  }

  return {
    directItems,
    overflowMenus,
    totalLeaves: leaves.length,
  }
}
