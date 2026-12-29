import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import type { RouteRecordRaw } from 'vue-router'
import {
  buildDirectTopBarModel,
  discoverUnmappedShellRoutes,
  flattenNavItems,
  groupNavItemsForTopShell,
  KNOWN_MANAGED_ADMIN_PATHS,
  KNOWN_MANAGED_USER_PATHS,
  type ConsoleNavItem,
} from '../useConsoleNavigation.tk'

describe('useConsoleNavigation.tk top-shell route parity mapper', () => {
  const sampleUserNav: ConsoleNavItem[] = [
    { path: '/dashboard', label: '仪表盘', iconKey: 'grid' },
    { path: '/quickstart', label: '工具接入', iconKey: 'sparkles' },
    { path: '/models', label: '模型市场', iconKey: 'cube' },
    { path: '/studio', label: '工作室', iconKey: 'sparkles' },
    { path: '/keys', label: 'API 密钥', iconKey: 'key' },
    { path: '/sub-accounts', label: '子账号', iconKey: 'users' },
    { path: '/batch-image', label: '批量生图', iconKey: 'sparkles' },
    { path: '/usage', label: '使用记录', iconKey: 'chart' },
    { path: '/available-channels', label: '可用渠道', iconKey: 'server' },
    { path: '/monitor', label: '渠道状态', iconKey: 'chart' },
    { path: '/trust-center', label: '评测可信', iconKey: 'shield' },
    { path: '/subscriptions', label: '我的订阅', iconKey: 'creditCard' },
    { path: '/purchase', label: '充值/订阅', iconKey: 'creditCard' },
    { path: '/orders', label: '我的订单', iconKey: 'creditCard' },
    { path: '/redeem', label: '兑换', iconKey: 'gift' },
    { path: '/affiliate', label: '邀请返利', iconKey: 'users' },
    { path: '/profile', label: '个人资料', iconKey: 'user' },
    { path: '/feedback', label: '工单反馈', iconKey: 'chat' },
    { path: '/settings/mcp', label: 'MCP', iconKey: 'terminal' },
  ]

  const sampleAdminNav: ConsoleNavItem[] = [
    { path: '/admin/dashboard', label: '仪表盘', iconKey: 'grid' },
    { path: '/admin/ops', label: '运维监控', iconKey: 'chart' },
    { path: '/admin/users', label: '用户管理', iconKey: 'users' },
    { path: '/admin/groups', label: '分组管理', iconKey: 'server' },
    {
      path: '/admin/channels',
      label: '渠道管理',
      iconKey: 'server',
      expandOnly: true,
      children: [
        { path: '/admin/channels/pricing', label: '渠道定价', iconKey: 'creditCard' },
        { path: '/admin/channels/monitor', label: '渠道监控', iconKey: 'chart' },
      ],
    },
    { path: '/admin/subscriptions', label: '订阅管理', iconKey: 'creditCard' },
    { path: '/admin/accounts', label: '账号管理', iconKey: 'globe' },
    { path: '/admin/supplier-sources', label: '供应源', iconKey: 'server' },
    { path: '/admin/announcements', label: '公告', iconKey: 'bell' },
    { path: '/admin/feedback', label: '工单反馈', iconKey: 'chat' },
    { path: '/admin/proxies', label: 'IP 管理', iconKey: 'server' },
    {
      path: '/admin/security-audit',
      label: '安全审计',
      iconKey: 'shield',
      expandOnly: true,
      children: [
        { path: '/admin/risk-control', label: '内容审核', iconKey: 'shield' },
        { path: '/admin/prompt-audit', label: 'Prompt 审计', iconKey: 'shield' },
      ],
    },
    { path: '/admin/redeem', label: '兑换码', iconKey: 'gift' },
    { path: '/admin/promo-codes', label: '优惠码', iconKey: 'gift' },
    {
      path: '/admin/orders',
      label: '订单管理',
      iconKey: 'creditCard',
      expandOnly: true,
      children: [
        { path: '/admin/orders/dashboard', label: '支付概览', iconKey: 'chart' },
        { path: '/admin/orders', label: '订单管理', iconKey: 'creditCard' },
        { path: '/admin/orders/plans', label: '套餐计划', iconKey: 'creditCard' },
      ],
    },
    { path: '/admin/usage', label: '使用记录', iconKey: 'chart' },
    { path: '/admin/trust-report', label: '评测可信', iconKey: 'shield' },
    { path: '/admin/plugins', label: '插件管理', iconKey: 'cube' },
    { path: '/admin/audit-logs', label: '操作日志', iconKey: 'shield' },
    { path: '/admin/settings', label: '系统设置', iconKey: 'cog' },
  ]

  it('maps 100% of all 19 user leaf routes with zero loss', () => {
    const groups = groupNavItemsForTopShell(sampleUserNav, 'user', 'zh')
    const mappedPaths = groups.flatMap((g) => g.items.map((i) => i.path))
    expect(mappedPaths.length).toBe(19)
    expect(new Set(mappedPaths)).toEqual(new Set(sampleUserNav.map((i) => i.path)))
  })

  it('maps 100% of all 24 admin leaf routes (including flattened submenus) with zero loss', () => {
    const groups = groupNavItemsForTopShell(sampleAdminNav, 'admin', 'zh')
    const expectedLeaves = flattenNavItems(sampleAdminNav).map((i) => i.path)
    const mappedPaths = groups.flatMap((g) => g.items.map((i) => i.path))
    expect(mappedPaths.length).toBe(expectedLeaves.length)
    expect(new Set(mappedPaths)).toEqual(new Set(expectedLeaves))
  })

  it('automatically catches future upstream routes inside a More group so nothing is orphaned', () => {
    const withFuture: ConsoleNavItem[] = [
      ...sampleAdminNav,
      { path: '/admin/future-upstream-module', label: 'Future Feature', iconKey: 'cube' },
    ]
    const groups = groupNavItemsForTopShell(withFuture, 'admin', 'en')
    const more = groups.find((g) => g.id === 'more')
    expect(more).toBeDefined()
    expect(more?.items.some((i) => i.path === '/admin/future-upstream-module')).toBe(true)
  })

  it('promotes high-frequency first-level modules on atelier (incl. IP 管理 & settings), folds unused promo/redeem/ops into ≡, and keeps 100% route parity', () => {
    const userModel = buildDirectTopBarModel(sampleUserNav, 'user', 'zh', 'atelier')
    expect(userModel.directItems.length).toBe(15)
    expect(userModel.directItems.some((i) => i.path === '/trust-center' && i.label === '评测可信')).toBe(true)
    expect(userModel.overflowMenus.length).toBe(1)
    expect(userModel.overflowMenus[0].id).toBe('more')
    const userAll = [
      ...userModel.directItems.map((i) => i.path),
      ...userModel.overflowMenus.flatMap((m) => m.items.map((i) => i.path)),
    ]
    expect(new Set(userAll)).toEqual(new Set(sampleUserNav.map((i) => i.path)))

    const withFuture: ConsoleNavItem[] = [
      ...sampleAdminNav,
      { path: '/admin/future-upstream-module', label: 'Future Feature', iconKey: 'cube' },
    ]
    const adminModel = buildDirectTopBarModel(withFuture, 'admin', 'zh', 'atelier')
    expect(adminModel.directItems.length).toBe(12)
    const dash = adminModel.directItems.find((i) => i.path === '/admin/dashboard')
    expect(dash?.mergedChildren).toBeUndefined()
    expect(adminModel.directItems.some((i) => i.path === '/admin/proxies')).toBe(true)
    expect(adminModel.directItems.some((i) => i.path === '/admin/settings')).toBe(true)
    expect(adminModel.directItems.some((i) => i.path === '/admin/trust-report' && i.label === '评测可信')).toBe(true)
    expect(adminModel.directItems.some((i) => i.path === '/admin/promo-codes')).toBe(false)
    expect(adminModel.directItems.some((i) => i.path === '/admin/redeem')).toBe(false)
    expect(adminModel.directItems.some((i) => i.path === '/admin/announcements')).toBe(false)
    expect(adminModel.directItems.some((i) => i.path === '/admin/subscriptions')).toBe(false)
    expect(adminModel.directItems.some((i) => i.path === '/admin/ops')).toBe(false)
    expect(adminModel.overflowMenus.length).toBe(1)
    expect(adminModel.overflowMenus[0].id).toBe('more')
    const overflowPaths = adminModel.overflowMenus[0].items.map((i) => i.path)
    for (const folded of ['/admin/promo-codes', '/admin/redeem', '/admin/announcements', '/admin/subscriptions', '/admin/ops']) {
      expect(overflowPaths).toContain(folded)
    }
    const adminAll = [
      ...adminModel.directItems.map((i) => i.path),
      ...adminModel.overflowMenus.flatMap((m) => m.items.map((i) => i.path)),
    ]
    expect(new Set(adminAll)).toEqual(new Set(flattenNavItems(withFuture).map((i) => i.path)))
  })

  it('produces 3 distinct orderings and vocabularies across atelier, devcloud, and govcompute with 100% route parity', () => {
    const atelier = buildDirectTopBarModel(sampleUserNav, 'user', 'zh', 'atelier')
    const devcloud = buildDirectTopBarModel(sampleUserNav, 'user', 'en', 'devcloud')
    const govcompute = buildDirectTopBarModel(sampleUserNav, 'user', 'zh', 'govcompute')

    const aPaths = atelier.directItems.map((i) => i.path)
    const dPaths = devcloud.directItems.map((i) => i.path)
    const gPaths = govcompute.directItems.map((i) => i.path)

    expect(aPaths).not.toEqual(dPaths)
    expect(aPaths).not.toEqual(gPaths)
    expect(dPaths).not.toEqual(gPaths)

    expect(atelier.directItems.length).toBe(15)
    expect(devcloud.directItems.length).toBe(12)
    expect(govcompute.directItems.length).toBe(12)
    expect(atelier.directItems[1].label).toBe('模型市场')
    expect(devcloud.directItems[1].label).toBe('API Keys')
    expect(devcloud.overflowMenus[0].label).toBe('Account')
    expect(govcompute.directItems[1].label).toBe('访问凭证')
    expect(govcompute.overflowMenus[0].label).toBe('系统配套')

    for (const model of [atelier, devcloud, govcompute]) {
      const all = [
        ...model.directItems.map((i) => i.path),
        ...model.overflowMenus.flatMap((m) => m.items.map((i) => i.path)),
      ]
      expect(new Set(all)).toEqual(new Set(sampleUserNav.map((i) => i.path)))
    }

    const dAdmin = buildDirectTopBarModel(sampleAdminNav, 'admin', 'en', 'devcloud')
    const gAdmin = buildDirectTopBarModel(sampleAdminNav, 'admin', 'zh', 'govcompute')
    expect(dAdmin.directItems.length).toBe(12)
    expect(gAdmin.directItems.length).toBe(12)
    expect(dAdmin.directItems.find((i) => i.path === '/admin/dashboard')?.mergedChildren).toBeUndefined()
    expect(gAdmin.directItems.find((i) => i.path === '/admin/dashboard')?.mergedChildren).toBeUndefined()
    expect(dAdmin.directItems.some((i) => i.path === '/admin/proxies' && i.label === 'Proxies')).toBe(true)
    expect(gAdmin.directItems.some((i) => i.path === '/admin/proxies' && i.label === '代理IP')).toBe(true)
    for (const m of [dAdmin, gAdmin]) {
      const overflowPaths = m.overflowMenus.flatMap((o) => o.items.map((i) => i.path))
      for (const folded of ['/admin/promo-codes', '/admin/redeem', '/admin/announcements', '/admin/subscriptions', '/admin/ops']) {
        expect(overflowPaths).toContain(folded)
      }
      const all = [
        ...m.directItems.map((i) => i.path),
        ...overflowPaths,
      ]
      expect(new Set(all)).toEqual(new Set(flattenNavItems(sampleAdminNav).map((i) => i.path)))
    }
  })

  it('keeps 100% static parity with every route literal declared in upstream AppSidebar.vue', () => {
    const sidebarPath = resolve(
      dirname(fileURLToPath(import.meta.url)),
      '../../components/layout/AppSidebar.vue',
    )
    const sidebarSource = readFileSync(sidebarPath, 'utf8')
    const allKnown = new Set([...KNOWN_MANAGED_USER_PATHS, ...KNOWN_MANAGED_ADMIN_PATHS])
    const matches = Array.from(sidebarSource.matchAll(/path:\s*'(\/[^']+)'/g)).map((m) => m[1])
    expect(matches.length).toBeGreaterThan(25)
    for (const routePath of matches) {
      expect(allKnown.has(routePath), `AppSidebar route ${routePath} missing in useConsoleNavigation.tk.ts`).toBe(true)
    }
  })

  it('auto-discovers unmapped future upstream routes into overflowMenus across all 3 personas without leaking disabled known routes', () => {
    const mockRoutes: RouteRecordRaw[] = [
      {
        path: '/admin',
        component: { template: '<div />' },
        children: [
          { path: '', redirect: '/admin/dashboard' },
          { path: 'plugins', component: { template: '<div />' }, meta: { title: 'Plugins' } },
          { path: 'items/:id', component: { template: '<div />' }, meta: { title: 'Detail' } },
          { path: 'future-agent-eval', component: { template: '<div />' }, meta: { title: 'Agent Eval' } },
        ],
      },
    ]
    const discovered = discoverUnmappedShellRoutes(
      mockRoutes,
      'admin',
      KNOWN_MANAGED_ADMIN_PATHS,
      (k) => k,
    )
    expect(discovered.map((d) => d.path)).toEqual(['/admin/future-agent-eval'])
    expect(discovered[0].label).toBe('Agent Eval')

    const combined = [...sampleAdminNav, ...discovered]
    for (const persona of ['atelier', 'devcloud', 'govcompute'] as const) {
      const topBar = buildDirectTopBarModel(combined, 'admin', 'en', persona)
      const overflowPaths = topBar.overflowMenus.flatMap((m) => m.items.map((i) => i.path))
      expect(overflowPaths).toContain('/admin/future-agent-eval')
      const groups = groupNavItemsForTopShell(combined, 'admin', 'en')
      expect(groups.find((g) => g.id === 'more')?.items.some((i) => i.path === '/admin/future-agent-eval')).toBe(true)
    }
  })
})
