import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

import { describe, expect, it } from 'vitest'

const componentPath = resolve(dirname(fileURLToPath(import.meta.url)), '../AppSidebar.vue')
const componentSource = readFileSync(componentPath, 'utf8')
const stylePath = resolve(dirname(fileURLToPath(import.meta.url)), '../../../style.css')
const styleSource = readFileSync(stylePath, 'utf8')

describe('AppSidebar custom SVG styles', () => {
  it('does not override uploaded SVG fill or stroke colors', () => {
    expect(componentSource).toContain('.sidebar-svg-icon {')
    expect(componentSource).toContain('color: currentColor;')
    expect(componentSource).toContain('display: block;')
    expect(componentSource).not.toContain('stroke: currentColor;')
    expect(componentSource).not.toContain('fill: none;')
  })
})

describe('AppSidebar scroll position persistence', () => {
  it('binds a template ref to the sidebar nav element', () => {
    expect(componentSource).toContain('ref="sidebarNavRef"')
    expect(componentSource).toContain('sidebar-nav')
  })

  it('declares sidebarNavRef in script setup', () => {
    expect(componentSource).toContain("const sidebarNavRef = ref<HTMLElement | null>(null)")
  })

  it('saves scroll position on beforeUnmount', () => {
    expect(componentSource).toContain('onBeforeUnmount')
    expect(componentSource).toContain('appStore.sidebarScrollTop')
    expect(componentSource).toContain('sidebarNavRef.value.scrollTop')
  })

  it('restores scroll position on mount', () => {
    expect(componentSource).toContain('onMounted')
    expect(componentSource).toContain('appStore.sidebarScrollTop')
    expect(componentSource).toContain('nextTick')
  })
})

describe('AppSidebar collapsible groups', () => {
  it('lets the user collapse a group even while a child route is active', () => {
    // The expand state must come from the user's override first, falling back
    // to the active-route heuristic only when the user has not clicked yet.
    expect(componentSource).toContain('const groupExpandOverrides = ref<Map<string, boolean>>(new Map())')
    expect(componentSource).not.toContain('expandedGroups.value.has(item.path) || isGroupActive(item)')
  })
})

describe('AppSidebar header styles', () => {
  it('does not clip the version badge dropdown', () => {
    const sidebarHeaderBlockMatch = styleSource.match(/\.sidebar-header\s*\{[\s\S]*?\n {2}\}/)
    const sidebarBrandBlockMatch = componentSource.match(/\.sidebar-brand\s*\{[\s\S]*?\n\}/)

    expect(sidebarHeaderBlockMatch).not.toBeNull()
    expect(sidebarBrandBlockMatch).not.toBeNull()
    expect(sidebarHeaderBlockMatch?.[0]).not.toContain('@apply overflow-hidden;')
    expect(sidebarBrandBlockMatch?.[0]).not.toContain('overflow: hidden;')
  })
})

describe('AppSidebar subscription feature flag', () => {
  it('gates the My Subscriptions and Channel Status user entries behind public-settings flags', () => {
    expect(componentSource).toContain('const flagSubscription = makeSidebarFlag(FeatureFlags.subscription)')
    expect(componentSource).toContain('const flagChannelMonitor = makeSidebarFlag(FeatureFlags.channelMonitor)')
    expect(componentSource).toMatch(/path: '\/subscriptions'[^\n]*featureFlag: flagSubscription/)
    expect(componentSource).toMatch(/path: '\/monitor'[^\n]*featureFlag: flagChannelMonitor/)
  })

  it('keeps admin Subscription Management, Channel Monitor, Order Management, and Trust & Eval always visible in adminNavItems', () => {
    expect(componentSource).toMatch(/path: '\/admin\/subscriptions'/)
    expect(componentSource).not.toMatch(/path: '\/admin\/subscriptions'[^\n]*featureFlag: flagSubscription/)
    expect(componentSource).toMatch(/path: '\/admin\/channels\/monitor'/)
    expect(componentSource).not.toMatch(/path: '\/admin\/channels\/monitor'[^\n]*featureFlag: flagChannelMonitor/)
    expect(componentSource).toMatch(/path: '\/admin\/orders'/)
    expect(componentSource).not.toContain('flagAdminPayment')
    expect(componentSource).toMatch(/path: '\/admin\/trust-report'[^\n]*label: t\('nav\.trustReport'\), icon: ShieldCheckIcon/)
    expect(componentSource).not.toMatch(/path: '\/admin\/trust-report'[^\n]*featureFlag:/)
  })

  it('keeps customer purchase and orders gated by flagPayment', () => {
    expect(componentSource).toMatch(/path: '\/purchase'[^\n]*featureFlag: flagPayment/)
    expect(componentSource).toMatch(/path: '\/orders'[^\n]*featureFlag: flagPayment/)
  })

  it('exposes /trust-center in customer main sidebar (withDashboard=true) gated by global FeatureFlags.trustReportCustomer and per-user trust_report_enabled !== false, and filters legacy custom_menu_items', () => {
    expect(componentSource).toContain(
      'const flagGlobalTrustReportCustomer = makeSidebarFlag(FeatureFlags.trustReportCustomer)',
    )
    expect(componentSource).toContain(
      'flagGlobalTrustReportCustomer() && authStore.user?.trust_report_enabled !== false',
    )
    expect(componentSource).toMatch(/withDashboard[\s\S]*?path: '\/trust-center'[^\n]*featureFlag: flagUserTrustReport/)
    expect(componentSource).toContain("new Set(['trust', 'admin-trust'])")
  })

  it('gates /affiliate behind both global FeatureFlags.affiliate and per-user affiliate_enabled !== false', () => {
    expect(componentSource).toContain('const flagGlobalAffiliate = makeSidebarFlag(FeatureFlags.affiliate)')
    expect(componentSource).toContain(
      'const flagAffiliate = () => flagGlobalAffiliate() && authStore.user?.affiliate_enabled !== false',
    )
    expect(componentSource).toMatch(/path: '\/affiliate'[^\n]*featureFlag: flagAffiliate/)
  })

  it('gates /sub-accounts strictly behind sub_account_management_enabled === true && !parent_user_id', () => {
    expect(componentSource).toContain(
      'authStore.user?.sub_account_management_enabled === true && !authStore.user?.parent_user_id',
    )
    expect(componentSource).toMatch(/path: '\/sub-accounts'[^\n]*featureFlag: flagSubAccounts/)
  })

  it('derives the purchase entry label from the site billing mode', () => {
    expect(componentSource).toContain("import { resolveSiteBillingMode } from '@/utils/siteBillingMode'")
    expect(componentSource).toMatch(/case 'recharge_only':\s*return t\('nav\.recharge'\)/)
    expect(componentSource).toMatch(/case 'subscription_only':\s*return t\('nav\.subscribe'\)/)
    expect(componentSource).toMatch(/path: '\/purchase'[^\n]*label: purchaseNavLabel\.value/)
  })
})

describe('AppSidebar MCP entry', () => {
  it('uses the MCP logo and shows the entry only when the deployment enables MCP', () => {
    expect(componentSource).toContain("render: () => h(Icon, { name: 'mcp' })")
    expect(componentSource).toContain('const flagMCP = makeSidebarFlag(FeatureFlags.mcp)')
    expect(componentSource).toMatch(/path: '\/settings\/mcp'[^\n]*icon: MCPIcon, featureFlag: flagMCP/)
    expect(componentSource).toMatch(/if \(flagMCP\(\)\) filtered\.push\(\{ path: '\/settings\/mcp'[^\n]*icon: MCPIcon/)
    expect(componentSource).not.toMatch(/path: '\/settings\/mcp'[^\n]*PluginIcon/)
  })
})
