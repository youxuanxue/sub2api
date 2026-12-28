import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import AutopilotSavingsCard from '../AutopilotSavingsCard.tk.vue'
import { autopilotModeBadgeClass, normalizeAutopilotMode } from '@/constants/autopilot.tk'

const i18n = createI18n({
  legacy: false,
  locale: 'en',
  messages: {
    en: {
      usage: {
        autopilot: {
          title: 'TokenKey Autopilot Savings & Reliability Receipt',
          subtitle: 'Exact counterfactual audit · 0% markup',
          zeroMarkupBadge: '0% Markup',
          totalSaved: 'Total Verified Savings',
          actualSpend: 'Autopilot Actual',
          baselineSpend: 'Frontier Baseline',
          routedRequests: 'Routed Requests',
          stickyLocks: 'Cache Sticky Locks',
          stickyLocksHint: 'Sticky locks hint',
          healthAvoided: 'Health Avoidances',
          healthAvoidedHint: 'Health hint',
          autoEscalated: 'Auto-Escalations',
          autoEscalatedHint: 'Escalated hint',
          autoRescueBadge: 'Auto-Rescued {count} loop(s) · Est. stop-loss ${amount}',
          autoRescueHint: 'Rescue hint',
          emptyTitle: 'Enable Autopilot Smart Routing',
          emptyDesc: 'Bind auto-code on any API key',
          configureKeyCta: 'Enable Autopilot on an API Key',
        },
      },
    },
  },
})

describe('AutopilotSavingsCard.tk.vue & autopilot.tk constants', () => {
  it('normalizes autopilot mode identifiers cleanly', () => {
    expect(normalizeAutopilotMode('')).toBe('')
    expect(normalizeAutopilotMode('auto-code')).toBe('auto-code')
    expect(normalizeAutopilotMode('tokenkey/auto-code')).toBe('auto-code')
    expect(normalizeAutopilotMode('tokenkey/auto-quality')).toBe('auto-quality')
    expect(normalizeAutopilotMode('unknown')).toBe('')
    expect(autopilotModeBadgeClass('auto-code')).toContain('indigo')
  })

  it('renders onboarding quick-start CTA when total_requests is 0', () => {
    const wrapper = mount(AutopilotSavingsCard, {
      props: {
        summary: {
          total_requests: 0,
          total_actual_cost: 0,
          total_baseline_cost: 0,
          total_saved_cost: 0,
          savings_pct: 0,
          health_avoided_count: 0,
          sticky_protected_count: 0,
          escalated_count: 0,
        },
      },
      global: {
        plugins: [i18n],
        stubs: {
          'router-link': { template: '<a><slot /></a>' },
          Icon: true,
        },
      },
    })
    expect(wrapper.find('[data-testid="autopilot-configure-key-cta"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('Enable Autopilot Smart Routing')
  })

  it('renders verified savings USD, percentage, and reliability counters when active', () => {
    const wrapper = mount(AutopilotSavingsCard, {
      props: {
        summary: {
          total_requests: 48,
          total_actual_cost: 1.25,
          total_baseline_cost: 5.0,
          total_saved_cost: 3.75,
          savings_pct: 75.0,
          health_avoided_count: 3,
          sticky_protected_count: 19,
          escalated_count: 2,
          auto_rescue_count: 2,
          est_loop_stop_loss_usd: 3.4,
          by_mode: [
            {
              route_mode: 'auto-code',
              request_count: 48,
              actual_cost: 1.25,
              baseline_cost: 5.0,
              saved_cost: 3.75,
              savings_pct: 75.0,
            },
          ],
        },
      },
      global: {
        plugins: [i18n],
        stubs: {
          'router-link': { template: '<a><slot /></a>' },
          Icon: true,
        },
      },
    })
    expect(wrapper.find('[data-testid="autopilot-total-saved"]').text()).toBe('$3.7500')
    expect(wrapper.find('[data-testid="autopilot-savings-pct"]').text()).toBe('-75.0%')
    expect(wrapper.text()).toContain('auto-code')
    expect(wrapper.text()).toContain('19')
    expect(wrapper.find('[data-testid="autopilot-auto-rescue-badge"]').text()).toContain('Auto-Rescued 2 loop(s)')
    expect(wrapper.find('[data-testid="autopilot-auto-rescue-badge"]').text()).toContain('$3.4000')
  })
})
