<template>
  <Teleport to="body">
    <div v-if="show && (position || anchor)">
      <!-- Backdrop: click anywhere outside to close -->
      <div class="fixed inset-0 z-[9998]" @click="emit('close')"></div>
      <div
        ref="contentRef"
        class="action-menu-content fixed z-[9999] w-52 overflow-y-auto overscroll-contain rounded-lg bg-white shadow-lg ring-1 ring-black/5 dark:bg-dark-800"
        :style="menuStyle"
        @click.stop
      >
        <div class="py-1">
          <template v-if="account">
            <button @click.stop.prevent="emitAction('test', account)" class="flex w-full items-center gap-2 px-4 py-2 text-sm hover:bg-gray-100 dark:hover:bg-dark-700">
              <Icon name="play" size="sm" class="text-green-500" :stroke-width="2" />
              {{ t('admin.accounts.testConnection') }}
            </button>
            <button @click.stop.prevent="emitAction('stats', account)" class="flex w-full items-center gap-2 px-4 py-2 text-sm hover:bg-gray-100 dark:hover:bg-dark-700">
              <Icon name="chart" size="sm" class="text-indigo-500" />
              {{ t('admin.accounts.viewStats') }}
            </button>
            <button @click.stop.prevent="emitAction('schedule', account)" class="flex w-full items-center gap-2 px-4 py-2 text-sm hover:bg-gray-100 dark:hover:bg-dark-700">
              <Icon name="clock" size="sm" class="text-orange-500" />
              {{ t('admin.scheduledTests.schedule') }}
            </button>
            <button v-if="canDuplicate" @click="emitWriteAction('duplicate', account)" class="flex w-full items-center gap-2 px-4 py-2 text-sm hover:bg-gray-100 disabled:cursor-not-allowed disabled:opacity-50 dark:hover:bg-dark-700">
              <Icon name="copy" size="sm" class="text-sky-500" />
              {{ t('admin.accounts.duplicateAccount') }}
            </button>
            <!-- 影子账号不持凭据:重授权/刷新 token 对其无效(后端拒绝),故隐藏(外审 G4)。 -->
            <template v-if="accountAuthorizationAction(account)">
              <button @click.stop.prevent="emitWriteAction('reauth', account)" class="flex w-full items-center gap-2 px-4 py-2 text-sm text-blue-600 hover:bg-gray-100 disabled:cursor-not-allowed disabled:opacity-50 dark:hover:bg-dark-700">
                <Icon name="link" size="sm" />
                {{ t('admin.accounts.reAuthorize') }}
              </button>
              <button :title="t('admin.accounts.refreshTokenHint')" v-if="account.type === 'oauth' || account.type === 'setup-token'" @click.stop.prevent="emitWriteAction('refresh-token', account)" class="flex w-full items-center gap-2 px-4 py-2 text-sm text-purple-600 hover:bg-gray-100 disabled:cursor-not-allowed disabled:opacity-50 dark:hover:bg-dark-700">
                <Icon name="refresh" size="sm" />
                {{ t('admin.accounts.refreshToken') }}
              </button>
            </template>
            <button v-if="isOpenAIOAuthParent" @click.stop.prevent="emitWriteAction('create-spark-shadow', account)" class="flex w-full items-center gap-2 px-4 py-2 text-sm text-amber-600 hover:bg-gray-100 disabled:cursor-not-allowed disabled:opacity-50 dark:hover:bg-dark-700">
              <Icon name="sparkles" size="sm" />
              {{ t('admin.accounts.createSparkShadow') }}
            </button>
            <button v-if="supportsPrivacy" @click.stop.prevent="emitWriteAction('set-privacy', account)" class="flex w-full items-center gap-2 px-4 py-2 text-sm text-emerald-600 hover:bg-gray-100 dark:hover:bg-dark-700">
              <Icon name="shield" size="sm" />
              {{ t('admin.accounts.setPrivacy') }}
            </button>
            <button v-if="canSetTier" @click.stop.prevent="emitWriteAction('set-tier', account)" class="flex w-full items-center gap-2 px-4 py-2 text-sm text-amber-600 hover:bg-gray-100 dark:hover:bg-dark-700">
              <Icon name="chart" size="sm" />
              {{ t('admin.accounts.setTierDialog.menuItem') }}
            </button>
            <div class="my-1 border-t border-gray-100 dark:border-dark-700"></div>
            <button @click.stop.prevent="emitAction('recover-state', account)" class="flex w-full items-center gap-2 px-4 py-2 text-sm text-emerald-600 hover:bg-gray-100 dark:hover:bg-dark-700" :title="t('admin.accounts.recoverStateHint')">
              <Icon name="sync" size="sm" />
              {{ t('admin.accounts.recoverState') }}
            </button>
            <button v-if="hasQuotaLimit" @click.stop.prevent="emitAction('reset-quota', account)" class="flex w-full items-center gap-2 px-4 py-2 text-sm text-teal-600 hover:bg-gray-100 dark:hover:bg-dark-700">
              <Icon name="refresh" size="sm" />
              {{ t('admin.accounts.resetQuota') }}
            </button>
          </template>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { computed, watch, onUnmounted, nextTick, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Icon } from '@/components/icons'
import type { Account } from '@/types'
import { PLATFORM_ANTHROPIC, PLATFORM_ANTIGRAVITY, PLATFORM_OPENAI } from '@/constants/gatewayPlatforms'
import { accountAuthorizationAction } from '@/utils/accountAuthorization'
import { anchoredMenuStyle, getAnchoredMenuPosition, getFixedViewport, normalizeFixedRect } from '@/utils/floatingPanel'
import { supportsAccountQuota } from '@/utils/accountQuota'

const props = defineProps<{
  show: boolean
  account: Account | null
  /** Trigger rect snapshot used when `anchor` is disconnected (row recycle). */
  position: { top: number; left: number; right?: number; bottom?: number; width?: number } | null
  anchor?: HTMLElement | null
}>()
const emit = defineEmits(['close', 'test', 'stats', 'schedule', 'duplicate', 'reauth', 'refresh-token', 'recover-state', 'reset-quota', 'set-privacy', 'set-tier', 'create-spark-shadow'])
const { t } = useI18n()

const canDuplicate = computed(() => !!props.account)

const DEFAULT_MENU_WIDTH = 208
const DEFAULT_MENU_HEIGHT = 240
const contentRef = ref<HTMLElement | null>(null)
const menuStyle = ref<Record<string, string>>(
  anchoredMenuStyle({ top: 0, bottom: null, left: 0, right: null })
)
let positionRaf = 0

type AnimationFrameHandler = (time: number) => void
const requestPositionFrame = (callback: AnimationFrameHandler) => {
  if (typeof window.requestAnimationFrame === 'function') {
    return window.requestAnimationFrame(callback)
  }
  return window.setTimeout(() => callback(window.performance?.now?.() ?? Date.now()), 0)
}
const cancelPositionFrame = (handle: number) => {
  if (typeof window.cancelAnimationFrame === 'function') {
    window.cancelAnimationFrame(handle)
    return
  }
  window.clearTimeout(handle)
}

const resolveMenuSize = () => {
  const rect = contentRef.value?.getBoundingClientRect()
  const { width: viewportWidth, height: viewportHeight, zoom } = getFixedViewport()
  return {
    width: Math.min(rect ? rect.width / zoom : DEFAULT_MENU_WIDTH, Math.max(0, viewportWidth - 16)),
    height: Math.min(rect ? rect.height / zoom : DEFAULT_MENU_HEIGHT, Math.max(0, viewportHeight - 16))
  }
}

const resolveTriggerRect = (): Pick<DOMRect, 'top' | 'right' | 'bottom' | 'left' | 'width'> | null => {
  if (props.anchor?.isConnected) {
    return normalizeFixedRect(props.anchor.getBoundingClientRect())
  }
  if (props.position) {
    const zoom = getFixedViewport().zoom
    const width = props.position.width ?? DEFAULT_MENU_WIDTH
    return {
      top: props.position.top / zoom,
      left: props.position.left / zoom,
      right: (props.position.right ?? props.position.left + width) / zoom,
      bottom: (props.position.bottom ?? props.position.top) / zoom,
      width: width / zoom
    }
  }
  return null
}

const updateMenuPosition = () => {
  if (!props.show) return
  const trigger = resolveTriggerRect()
  if (!trigger) return
  const { width: viewportWidth, height: viewportHeight } = getFixedViewport()
  menuStyle.value = { ...anchoredMenuStyle(
    getAnchoredMenuPosition(
      trigger,
      resolveMenuSize(),
      viewportWidth,
      viewportHeight
    )
  ), maxHeight: `${Math.max(0, viewportHeight - 16)}px`, maxWidth: `${Math.max(0, viewportWidth - 16)}px` }
}

const schedulePositionUpdate = () => {
  if (!props.show) return
  void nextTick(() => {
    if (positionRaf) cancelPositionFrame(positionRaf)
    positionRaf = requestPositionFrame(() => {
      positionRaf = 0
      updateMenuPosition()
    })
  })
}

type MenuActionEvent =
  | 'test'
  | 'stats'
  | 'schedule'
  | 'duplicate'
  | 'reauth'
  | 'refresh-token'
  | 'recover-state'
  | 'reset-quota'
  | 'set-privacy'
  | 'set-tier'
  | 'create-spark-shadow'

// Defer menu teardown until after the click finishes. Synchronous close unmounts
// the z-[9998] backdrop while the pointer is still over the row "more" trigger;
// the ghost click reopens the menu above the test modal (z-50), which looks like
// "flash, no dialog" to operators (prod cc-us5 repro).
const emitAction = (event: MenuActionEvent, account: Account) => {
  emit(event, account)
  void nextTick(() => emit('close'))
}
const emitWriteAction = (event: MenuActionEvent, account: Account) => {
  emitAction(event, account)
}
const isAntigravityOAuth = computed(() => props.account?.platform === PLATFORM_ANTIGRAVITY && props.account?.type === 'oauth')
const isOpenAIOAuth = computed(() => props.account?.platform === PLATFORM_OPENAI && props.account?.type === 'oauth')
// 影子账号(链接型,持 parent_account_id)不持凭据、type 不可变,凭据/隐私类操作对其无效。
const isShadow = computed(() => props.account?.parent_account_id != null)
// A "parent" OpenAI OAuth account is one that is NOT itself a shadow (parent_account_id == null)
const isOpenAIOAuthParent = computed(() => isOpenAIOAuth.value && !isShadow.value)
const supportsPrivacy = computed(() => (isAntigravityOAuth.value || isOpenAIOAuth.value) && !isShadow.value)
const isAnthropicOAuthPassthrough = computed(
  () => (props.account?.extra as Record<string, unknown> | undefined)?.anthropic_oauth_passthrough === true
)
// Tier (5h window / session control) only applies to non-passthrough anthropic
// OAUTH and setup-token accounts — mirrors backend AccountTierService.applyTier,
// which rejects api-key / mirror-stub / passthrough accounts.
const canSetTier = computed(
  () =>
    props.account?.platform === PLATFORM_ANTHROPIC &&
    (props.account?.type === 'oauth' || props.account?.type === 'setup-token') &&
    !isAnthropicOAuthPassthrough.value
)
const hasQuotaLimit = computed(() => {
  return supportsAccountQuota(props.account?.type) && (
    (props.account?.quota_limit ?? 0) > 0 ||
    (props.account?.quota_daily_limit ?? 0) > 0 ||
    (props.account?.quota_weekly_limit ?? 0) > 0
  )
})

const handleKeydown = (event: KeyboardEvent) => {
  if (event.key === 'Escape') emit('close')
}

let resizeObserver: ResizeObserver | null = null
watch(contentRef, (element) => {
  resizeObserver?.disconnect()
  if (element && typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(schedulePositionUpdate)
    resizeObserver.observe(element)
  }
}, { flush: 'post' })

watch(
  () => props.show,
  (visible) => {
    if (visible) {
      window.addEventListener('keydown', handleKeydown)
      window.addEventListener('resize', schedulePositionUpdate)
      schedulePositionUpdate()
    } else {
      window.removeEventListener('keydown', handleKeydown)
      window.removeEventListener('resize', schedulePositionUpdate)
    }
  },
  { immediate: true }
)

watch(
  () => [props.anchor, props.position?.top, props.position?.left, props.position?.right, props.position?.bottom, props.account?.id],
  schedulePositionUpdate,
  { flush: 'post' }
)

onUnmounted(() => {
  resizeObserver?.disconnect()
  if (positionRaf) cancelPositionFrame(positionRaf)
  window.removeEventListener('keydown', handleKeydown)
  window.removeEventListener('resize', schedulePositionUpdate)
})
</script>
