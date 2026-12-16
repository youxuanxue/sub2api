import type { ApiKeyAutoRouteMode } from '@/types'

export const AUTOPILOT_MODES: readonly ApiKeyAutoRouteMode[] = [
  '',
  'auto-code',
  'auto',
  'auto-quality',
  'auto-eco',
] as const

export function normalizeAutopilotMode(raw?: string | null): ApiKeyAutoRouteMode {
  switch ((raw || '').trim().toLowerCase()) {
    case 'auto':
    case 'tokenkey/auto':
      return 'auto'
    case 'auto-code':
    case 'tokenkey/auto-code':
      return 'auto-code'
    case 'auto-quality':
    case 'tokenkey/auto-quality':
      return 'auto-quality'
    case 'auto-eco':
    case 'tokenkey/auto-eco':
      return 'auto-eco'
    default:
      return ''
  }
}

export function autopilotModeBadgeClass(mode?: string | null): string {
  switch (normalizeAutopilotMode(mode)) {
    case 'auto-code':
      return 'bg-indigo-50 text-indigo-700 ring-indigo-200 dark:bg-indigo-500/15 dark:text-indigo-300 dark:ring-indigo-500/30'
    case 'auto-quality':
      return 'bg-violet-50 text-violet-700 ring-violet-200 dark:bg-violet-500/15 dark:text-violet-300 dark:ring-violet-500/30'
    case 'auto-eco':
      return 'bg-emerald-50 text-emerald-700 ring-emerald-200 dark:bg-emerald-500/15 dark:text-emerald-300 dark:ring-emerald-500/30'
    case 'auto':
    default:
      return 'bg-sky-50 text-sky-700 ring-sky-200 dark:bg-sky-500/15 dark:text-sky-300 dark:ring-sky-500/30'
  }
}

export function autopilotTierBadgeClass(tier?: string | null, escalated?: boolean): string {
  if (escalated) {
    return 'bg-amber-50 text-amber-700 ring-amber-200 dark:bg-amber-500/15 dark:text-amber-300 dark:ring-amber-500/30'
  }
  switch ((tier || '').trim().toLowerCase()) {
    case 'simple':
      return 'bg-emerald-50 text-emerald-700 ring-emerald-200 dark:bg-emerald-500/15 dark:text-emerald-300 dark:ring-emerald-500/30'
    case 'complex':
      return 'bg-violet-50 text-violet-700 ring-violet-200 dark:bg-violet-500/15 dark:text-violet-300 dark:ring-violet-500/30'
    case 'sticky':
      return 'bg-sky-50 text-sky-700 ring-sky-200 dark:bg-sky-500/15 dark:text-sky-300 dark:ring-sky-500/30'
    case 'medium':
    default:
      return 'bg-indigo-50 text-indigo-700 ring-indigo-200 dark:bg-indigo-500/15 dark:text-indigo-300 dark:ring-indigo-500/30'
  }
}
