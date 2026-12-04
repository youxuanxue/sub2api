import {
  ref,
  computed,
  watch,
  onMounted,
  onBeforeUnmount,
  onUnmounted,
  type Ref
} from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { Account, AccountUsageInfo } from '@/types'
import { buildAccountUsageRefreshKey } from '@/utils/accountUsageRefresh'
import { enqueueUsageRequest } from '@/utils/usageLoadQueue'
import type { AccountUsageCellProps } from '../accountUsageCellProps'
import {
  canSelfFetchUsage as accountCanSelfFetchUsage,
  isBatchPassiveCapable,
  usesLocalUsageWindows,
  usesGeminiSimulatedQuota,
  usesPassiveUsageOnMount as accountUsesPassiveUsageOnMount
} from '@/utils/accountUsageBatch.tk'
import { PLATFORM_KIRO, PLATFORM_OPENAI } from '@/constants/gatewayPlatforms'

// Module-level cache shared across all usage cell instances
const _usageCache = new Map<number, { data: AccountUsageInfo; ts: number; refreshKey: string }>()
// Tracks the latest manualRefreshToken already handled per account so virtualized
// rows that mount or recycle after an explicit page refresh still refresh once.
const _handledManualRefreshToken = new Map<number, number>()
export function estimateWindowTotalCost(window?: AccountUsageInfo['seven_day']) {
  const utilization = window?.utilization
  const currentCost = window?.window_stats?.cost
  if (
    window?.utilization_unknown ||
    typeof utilization !== 'number' ||
    typeof currentCost !== 'number' ||
    !Number.isFinite(utilization) ||
    !Number.isFinite(currentCost) ||
    utilization <= 0 ||
    currentCost <= 0
  ) {
    return null
  }

  const estimate = (currentCost * 100) / utilization
  return Number.isFinite(estimate) && estimate > 0 ? estimate : null
}

export const USAGE_CACHE_TTL = 5 * 60 * 1000 // 5 minutes

export function clearAccountUsageCache(accountId?: number) {
  if (accountId === undefined) {
    _usageCache.clear()
    _handledManualRefreshToken.clear()
    return
  }
  _usageCache.delete(accountId)
  _handledManualRefreshToken.delete(accountId)
}

const desktopViewportQuery = '(min-width: 768px)'

function canFetchUsageForAccount(props: AccountUsageCellProps): boolean {
  return accountCanSelfFetchUsage(props.account)
}

function shouldAutoFetchUsageForAccount(props: AccountUsageCellProps): boolean {
  if (props.usageOverride !== undefined) return false
  return canFetchUsageForAccount(props)
}

export function useAccountUsageFetch(
  props: AccountUsageCellProps,
  rootRef: Ref<HTMLElement | null>,
  options?: {
    enableOpenAIRefreshKeyWatch?: boolean
  }
) {
  const { t } = useI18n()

  const unmounted = ref(false)
  onBeforeUnmount(() => {
    unmounted.value = true
  })

  const localLoading = ref(false)
  const loading = computed(() => localLoading.value || props.usageLoadingOverride)
  const activeQueryLoading = ref(false)
  const error = ref<string | null>(null)
  const usageInfo = ref<AccountUsageInfo | null>(
    props.usageOverride !== undefined ? props.usageOverride : null
  )

  const adoptUsage = (next: AccountUsageInfo | null) => {
    // A delayed passive batch must not undo a successful live quota query.
    const currentTime = Date.parse(usageInfo.value?.updated_at ?? '')
    const nextTime = Date.parse(next?.updated_at ?? '')
    if (props.account.platform === PLATFORM_OPENAI && Number.isFinite(currentTime) &&
        (!Number.isFinite(nextTime) || nextTime < currentTime)) return false
    if (
      props.account.platform === PLATFORM_KIRO &&
      usageInfo.value?.source === 'active' &&
      next?.source !== 'active'
    ) {
      return false
    }
    usageInfo.value = next
    return true
  }

  const usageRefreshKey = computed(() => buildAccountUsageRefreshKey(props.account))

  watch(
    () => [props.account.id, props.usageOverride] as const,
    ([id, value], previous) => {
      if (previous && id !== previous[0]) {
        usageInfo.value = null
        localLoading.value = false
        activeQueryLoading.value = false
        error.value = null
      }
      if (
        (!previous || id !== previous[0]) &&
        (props.account.platform === PLATFORM_OPENAI || props.account.platform === PLATFORM_KIRO)
      ) {
        const cached = _usageCache.get(id)
        if (cached && cached.refreshKey === usageRefreshKey.value && Date.now() - cached.ts < USAGE_CACHE_TTL) adoptUsage(cached.data)
      }
      if (value !== undefined) adoptUsage(value)
    },
    { immediate: true }
  )

  const isDesktopViewport = ref(
    typeof window === 'undefined' ? true : window.matchMedia(desktopViewportQuery).matches
  )
  const hasEnteredViewport = ref(false)
  const pendingAutoLoad = ref(false)
  const pendingAutoLoadSource = ref<'passive' | 'active' | undefined>(undefined)

  let desktopViewportMediaQuery: MediaQueryList | null = null
  let desktopViewportListener: ((event: MediaQueryListEvent) => void) | null = null
  let visibilityObserver: IntersectionObserver | null = null

  const shouldFetchUsage = computed(() => shouldAutoFetchUsageForAccount(props))
  const canFetchUsage = computed(() => canFetchUsageForAccount(props))

  const shouldAutoLoadUsageOnMount = computed(() => shouldFetchUsage.value)

  const shouldLazyLoadOnMobile = computed(() => {
    return shouldFetchUsage.value && !isDesktopViewport.value
  })



  const loadUsage = async (loadOptions?: {
    source?: 'passive' | 'active'
    bypassCache?: boolean
  }) => {
    if (!canFetchUsage.value) return

    if (!loadOptions?.bypassCache) {
      const cached = _usageCache.get(props.account.id)
      if (cached && cached.refreshKey === usageRefreshKey.value && Date.now() - cached.ts < USAGE_CACHE_TTL) {
        adoptUsage(cached.data)
        localLoading.value = false
        return
      }
    }

    const accountId = props.account.id
    const refreshKey = usageRefreshKey.value
    localLoading.value = true
    error.value = null

    try {
      const fetchFn = () => loadOptions?.source ? adminAPI.accounts.getUsage(accountId, loadOptions.source) : adminAPI.accounts.getUsage(accountId)
      const result = await enqueueUsageRequest(props.account, fetchFn)
      if (!unmounted.value && props.account.id === accountId) {
        if (refreshKey === usageRefreshKey.value && adoptUsage(result)) _usageCache.set(accountId, { data: result, ts: Date.now(), refreshKey })
      }
    } catch (e: unknown) {
      if (!unmounted.value && props.account.id === accountId) {
        error.value = t('common.error')
        console.error('Failed to load usage:', e)
      }
    } finally {
      if (!unmounted.value && props.account.id === accountId) localLoading.value = false
    }
  }

  const flushPendingAutoLoad = () => {
    if (!pendingAutoLoad.value) return
    const source = pendingAutoLoadSource.value
    pendingAutoLoad.value = false
    pendingAutoLoadSource.value = undefined
    loadUsage({ source }).catch((e) => {
      console.error('Failed to load deferred usage:', e)
    })
  }

  const requestAutoLoad = (source?: 'passive' | 'active') => {
    if (!shouldFetchUsage.value) return
    if (shouldLazyLoadOnMobile.value && !hasEnteredViewport.value) {
      pendingAutoLoad.value = true
      pendingAutoLoadSource.value = source
      return
    }
    loadUsage({ source }).catch((e) => {
      console.error('Failed to auto load usage:', e)
    })
  }

  const detachVisibilityObserver = () => {
    visibilityObserver?.disconnect()
    visibilityObserver = null
  }

  const attachVisibilityObserver = () => {
    detachVisibilityObserver()
    if (!shouldLazyLoadOnMobile.value || hasEnteredViewport.value) return
    if (typeof window === 'undefined' || typeof IntersectionObserver === 'undefined') {
      hasEnteredViewport.value = true
      flushPendingAutoLoad()
      return
    }
    if (!rootRef.value) return

    visibilityObserver = new IntersectionObserver(
      (entries) => {
        if (!entries.some((entry) => entry.isIntersecting)) return
        hasEnteredViewport.value = true
        detachVisibilityObserver()
        flushPendingAutoLoad()
      },
      {
        root: null,
        rootMargin: '200px 0px',
        threshold: 0.01
      }
    )
    visibilityObserver.observe(rootRef.value)
  }

  const loadActiveUsage = async () => {
    if (loading.value || activeQueryLoading.value) return
    const accountId = props.account.id
    const refreshKey = usageRefreshKey.value
    activeQueryLoading.value = true
    error.value = null
    try {
      const result = props.activeUsageLoader
        ? await props.activeUsageLoader()
        : await adminAPI.accounts.getUsage(accountId, 'active', true)
      if (!unmounted.value && props.account.id === accountId) {
        if (refreshKey === usageRefreshKey.value && adoptUsage(result)) _usageCache.set(accountId, { data: result, ts: Date.now(), refreshKey })
      }
    } catch (e: unknown) {
      if (!unmounted.value && props.account.id === accountId) {
        error.value = t('admin.accounts.usageError')
        console.error('Failed to load active usage:', e)
      }
    } finally {
      if (!unmounted.value && props.account.id === accountId) activeQueryLoading.value = false
    }
  }

  const runManualRefreshIfNeeded = (token: number) => {
    if (!token || token <= 0) return
    if (!canFetchUsage.value) return
    const accountId = props.account.id
    if ((_handledManualRefreshToken.get(accountId) ?? 0) >= token) return
    _handledManualRefreshToken.set(accountId, token)

    // Kiro: explicit 刷新 pulls live credits once (#1031). Must run before the
    // batch-passive early return (kiro is batch-capable but not batch-only on refresh).
    if (props.account.platform === PLATFORM_KIRO) {
      _usageCache.delete(accountId)
      loadActiveUsage().catch((e) => {
        console.error('Failed to refresh kiro usage after manual refresh:', e)
      })
      return
    }

    // AccountsView already refreshes Anthropic/OpenAI/Kiro passive usage through the
    // batch endpoint before bumping this token; do not reintroduce per-row fan-out.
    if (props.usageOverride !== undefined && isBatchPassiveCapable(props.account)) return

    const source = accountUsesPassiveUsageOnMount(props.account) ? 'passive' : undefined
    _usageCache.delete(accountId)
    loadUsage({ source, bypassCache: true }).catch((e) => {
      console.error('Failed to refresh usage after manual refresh:', e)
    })
  }

  onMounted(() => {
    if (typeof window !== 'undefined') {
      desktopViewportMediaQuery = window.matchMedia(desktopViewportQuery)
      isDesktopViewport.value = desktopViewportMediaQuery.matches
      desktopViewportListener = (event: MediaQueryListEvent) => {
        isDesktopViewport.value = event.matches
      }
      if (typeof desktopViewportMediaQuery.addEventListener === 'function') {
        desktopViewportMediaQuery.addEventListener('change', desktopViewportListener)
      } else {
        desktopViewportMediaQuery.addListener(desktopViewportListener)
      }
    }

    if ((props.manualRefreshToken ?? 0) > 0) {
      runManualRefreshIfNeeded(props.manualRefreshToken ?? 0)
      return
    }

    if (!shouldAutoLoadUsageOnMount.value) return
    const source = accountUsesPassiveUsageOnMount(props.account) ? 'passive' : undefined
    requestAutoLoad(source)
  })

  let acknowledgedRefreshKey: string | undefined
  const acknowledgeAccountUpdate = (account: Account) => {
    acknowledgedRefreshKey = buildAccountUsageRefreshKey(account)
  }

  {
    watch(usageRefreshKey, (nextKey, prevKey) => {
      if (!prevKey || nextKey === prevKey) return
      if (!shouldFetchUsage.value || (props.account.platform === PLATFORM_OPENAI && !options?.enableOpenAIRefreshKeyWatch)) return
      const acknowledged = nextKey === acknowledgedRefreshKey
      acknowledgedRefreshKey = undefined
      if (acknowledged) return

      _usageCache.delete(props.account.id)
      requestAutoLoad(accountUsesPassiveUsageOnMount(props.account) ? 'passive' : undefined)
    })
  }

  watch(
    () => [props.account.id, props.manualRefreshToken] as const,
    ([, nextToken], prev) => {
      if (!nextToken || nextToken <= 0) return
      if (prev && nextToken === prev[1] && props.account.id === prev[0]) return
      runManualRefreshIfNeeded(nextToken)
    }
  )

  watch(
    [rootRef, shouldLazyLoadOnMobile],
    () => {
      if (shouldLazyLoadOnMobile.value) {
        attachVisibilityObserver()
        return
      }
      detachVisibilityObserver()
    },
    { immediate: true, flush: 'post' }
  )

  watch(isDesktopViewport, (isDesktop) => {
    if (isDesktop) {
      detachVisibilityObserver()
      hasEnteredViewport.value = true
      flushPendingAutoLoad()
      return
    }
    hasEnteredViewport.value = false
    attachVisibilityObserver()
  })

  onUnmounted(() => {
    detachVisibilityObserver()
    if (desktopViewportMediaQuery && desktopViewportListener) {
      if (typeof desktopViewportMediaQuery.removeEventListener === 'function') {
        desktopViewportMediaQuery.removeEventListener('change', desktopViewportListener)
      } else {
        desktopViewportMediaQuery.removeListener(desktopViewportListener)
      }
    }
    desktopViewportListener = null
    desktopViewportMediaQuery = null
  })

  return {
    loading,
    activeQueryLoading,
    error,
    usageInfo,
    loadUsage,
    loadActiveUsage,
    acknowledgeAccountUpdate,
    shouldFetchUsage
  }
}

export function showUsageWindowsForAccount(account: Account): boolean {
  if (
    usesGeminiSimulatedQuota(account) ||
    account.platform === PLATFORM_KIRO ||
    usesLocalUsageWindows(account)
  ) {
    return true
  }
  return account.type === 'oauth' || account.type === 'setup-token'
}
