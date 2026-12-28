<template>
    <div class="mx-auto flex flex-col gap-5 px-4 py-4 lg:px-6" :class="vcSkinId ? 'max-w-[1440px]' : 'max-w-6xl py-6'">
      <!-- No key: gate to /keys (login itself is enforced by the router guard). -->
      <div
        v-if="loadError"
        data-testid="studio-load-error"
        class="rounded-xl border border-amber-200 bg-amber-50 p-4 text-sm text-amber-900 dark:border-amber-900/50 dark:bg-amber-950/40 dark:text-amber-100"
      >
        {{ loadError }}
        <router-link class="ml-2 font-medium text-primary-600 underline dark:text-primary-400" to="/keys">
          {{ t('studio.manageKeys') }}
        </router-link>
      </div>

      <div
        v-else
        class="flex flex-wrap items-center gap-4 rounded-xl border p-4 shadow-sm"
        :class="vcSkinId === '02'
          ? 'border-[#16424f] text-white'
          : vcSkinId === '03'
            ? 'rounded-lg border-[#c9d9f3] border-t-[3px] border-t-[#f59e0b] bg-white'
            : 'border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-900'"
        :style="vcSkinId === '02' ? 'background: linear-gradient(118deg, #06161d 0%, #0d2e3a 100%);' : ''"
      >
        <!-- Modality first: the explicit, user-owned decision (replaces id-prefix guessing). -->
        <div role="tablist" class="flex rounded-xl border border-gray-200 bg-gray-50 p-1 text-sm font-medium dark:border-dark-700 dark:bg-dark-800">
          <button
            role="tab"
            type="button"
            :aria-selected="view === 'chat'"
            class="rounded-lg px-4 py-1.5 transition-colors"
            :class="view === 'chat' ? 'bg-primary-600 text-white shadow-sm dark:bg-primary-500' : 'text-gray-600 hover:text-primary-700 dark:text-dark-300'"
            data-testid="studio-mode-chat"
            @click="view = 'chat'"
          >
            {{ t('studio.modeChat') }}
          </button>
          <button
            role="tab"
            type="button"
            :aria-selected="view === 'image'"
            class="rounded-lg px-4 py-1.5 transition-colors"
            :class="view === 'image' ? 'bg-primary-600 text-white shadow-sm dark:bg-primary-500' : 'text-gray-600 hover:text-primary-700 dark:text-dark-300'"
            data-testid="studio-mode-image"
            @click="view = 'image'"
          >
            {{ t('studio.modeImage') }}
          </button>
          <button
            role="tab"
            type="button"
            :aria-selected="view === 'video'"
            class="rounded-lg px-4 py-1.5 transition-colors"
            :class="view === 'video' ? 'bg-primary-600 text-white shadow-sm dark:bg-primary-500' : 'text-gray-600 hover:text-primary-700 dark:text-dark-300'"
            data-testid="studio-mode-video"
            @click="view = 'video'"
          >
            {{ t('studio.modeVideo') }}
          </button>
          <button
            role="tab"
            type="button"
            :aria-selected="view === 'bakeoff'"
            class="rounded-lg px-4 py-1.5 transition-colors"
            :class="view === 'bakeoff' ? 'bg-primary-600 text-white shadow-sm dark:bg-primary-500' : 'text-gray-600 hover:text-primary-700 dark:text-dark-300'"
            data-testid="studio-mode-bakeoff"
            @click="view = 'bakeoff'"
          >
            {{ t('studio.modeBakeoff') }}
          </button>
        </div>

        <div class="min-w-[220px] flex-1">
          <label class="mb-1 block text-xs font-medium text-gray-600 dark:text-dark-400" for="studio-key">{{
            t('studio.apiKey')
          }}</label>
          <select
            id="studio-key"
            v-model="selectedKeyId"
            class="w-full rounded-lg border border-gray-200 bg-white px-3 py-2 text-sm text-gray-900 dark:border-dark-600 dark:bg-dark-950 dark:text-white"
            :disabled="!keys.length"
          >
            <option v-if="!keys.length" disabled :value="null">{{ t('studio.pickKeyPlaceholder') }}</option>
            <option v-for="k in keys" :key="k.id" :value="k.id">{{ keyLabel(k) }}</option>
          </select>
        </div>

        <p v-if="modelsLoading" class="text-xs text-gray-400 dark:text-dark-500">{{ t('studio.loadingModels') }}</p>
      </div>

      <div
        v-if="!loadError && !probed"
        class="flex min-h-[420px] items-center justify-center rounded-xl border border-dashed border-gray-200 bg-white text-sm text-gray-500 dark:border-dark-700 dark:bg-dark-900 dark:text-dark-400"
        data-testid="studio-bootstrap-loading"
      >
        {{ t('studio.loadingModels') }}
      </div>

      <ChatStudio
        v-if="!loadError && probed && view === 'chat'"
        :api-key="apiKey"
        :gateway-base="gatewayBase"
        :available-ids="availableIds"
      />
      <ImageStudio
        :capability-models="selectedCapabilities"
        v-else-if="userReady && !loadError && probed && view === 'image'"
        :api-key="apiKey"
        :gateway-base="gatewayBase"
        :available-ids="availableIds"
        :price-map="priceMap"
        :balance="balance"
        :user-id="userId"
        :rate-multiplier="1"
        :catalog-loading="mediaCatalogLoading"
        @spent="refreshBalance"
      />
      <VideoStudio
        v-else-if="userReady && !loadError && probed && view === 'video'"
        :api-key="apiKey"
        :gateway-base="gatewayBase"
        :available-ids="availableIds"
        :price-map="priceMap"
        :balance="balance"
        :user-id="userId"
        :key-id="selectedKeyId"
        :keys="keys"
        :rate-multiplier="1"
        :any-key-serves-video="anyKeyServesVideo"
        :catalog-loading="mediaCatalogLoading"
        @spent="refreshBalance"
      />
      <BakeOff
        :capability-models="selectedCapabilities"
        v-else-if="userReady && !loadError && probed && view === 'bakeoff'"
        :api-key="apiKey"
        :gateway-base="gatewayBase"
        :available-ids="availableIds"
        :price-map="priceMap"
        :balance="balance"
        :user-id="userId"
        :key-id="selectedKeyId"
        :keys="keys"
        :rate-multiplier="1"
        :catalog-loading="mediaCatalogLoading"
        @spent="refreshBalance"
        @modality-change="onBakeoffModalityChange"
      />
    </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onActivated, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'

defineOptions({ name: 'UserStudioView' })
import ChatStudio from '@/views/user/studio/ChatStudio.vue'
import ImageStudio from '@/views/user/studio/ImageStudio.vue'
import VideoStudio from '@/views/user/studio/VideoStudio.vue'
import BakeOff from '@/views/user/studio/BakeOff.vue'
import { keysAPI } from '@/api/keys'
import {
  getAPIKeyCapabilities,
  type APIKeyCapabilityModel,
  type APIKeyCapabilityModality,
} from '@/api/api-key-capabilities'
import { gatewayListModels, resolveGatewayBaseUrl } from '@/api/playground'
import { resolveFacadeApiBaseUrl } from '@/features/home/marketProfile.tk'
import { getActiveFacadeVariant } from '@/utils/theme.tk'
import { resolveFacadeSkinId } from '@/features/home/marketProfile.tk'

const vcSkinId = computed(() => (getActiveFacadeVariant() === 'c' ? resolveFacadeSkinId(typeof window !== 'undefined' ? window.location.hostname : '') : null))
import { getMePricingCatalog } from '@/api/me-pricing'
import { getPublicPricing, type PublicCatalogModel } from '@/api/pricing'
import {
  attachPublicImageTiers,
  isUniversalKey,
  priceMapFromPublicCatalog,
  priceMapFromMeCatalog,
} from '@/utils/studioUniversalKey.tk'
import {
  groupServes,
  pickModalityKey,
  type ModalityKeyOption,
  type PickerModality,
  type StudioModality,
  type MediaPrice,
  type MediaPriceMap,
} from '@/constants/studioMediaPresentations.tk'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import type { ApiKey } from '@/types'
import { filterUserSelectableApiKeys } from '@/utils/reservedProbeKey.tk'

const { t } = useI18n()
const route = useRoute()
const appStore = useAppStore()
const authStore = useAuthStore()

// Chat is the default landing modality: zero-cost + almost every group serves a
// chat model, so the first touch "just works" (image/video need a Vertex/Volc
// group and can dead-end). `?mode=chat|image|video|bakeoff` (compare = bakeoff)
// deep-links a tab — e.g. the retired /playground redirects here with mode=chat.
const VIEW_MODES = ['chat', 'image', 'video', 'bakeoff'] as const
type StudioView = (typeof VIEW_MODES)[number]
function initialView(): StudioView {
  const m = String(route.query.mode || '').toLowerCase()
  if (m === 'compare') return 'bakeoff'
  return (VIEW_MODES as readonly string[]).includes(m) ? (m as StudioView) : 'chat'
}
const view = ref<StudioView>(initialView())
const bakeoffModality = ref<StudioModality>('video')
const keys = ref<ApiKey[]>([])
const selectedKeyId = ref<number | null>(null)
const gatewayBase = ref('')
// Key-scoped model and parameter projections; Universal keys must not share
// capability state merely because they happen to have the same group.
const keyCapabilities = ref(new Map<string, APIKeyCapabilityModel[]>())
const selectedCapabilities = computed(() => selectedKey.value ? keyCapabilities.value.get(groupKeyOf(selectedKey.value)) : undefined)
const groupModelSets = ref<Map<string, Set<string>>>(new Map())
const groupCapabilityModalities = ref<Map<string, Map<string, Set<APIKeyCapabilityModality>>>>(new Map())
const groupProbeReps = ref<Map<string, ApiKey>>(new Map())
const publicCatalogModels = ref<PublicCatalogModel[]>([])
// Live per-model price for the SELECTED key's group (getMePricingCatalog) — the
// single source of media prices (no hardcoding, so prices can't drift).
const priceMap = ref<Map<string, MediaPrice>>(new Map())
const modelsLoading = ref(false)
/** False until loadPriceMap finishes for the current selectedKeyId (avoids media empty-state races). */
const priceCatalogReady = ref(false)
const probed = ref(false)
const loadError = ref('')

const mediaCatalogLoading = computed(() => modelsLoading.value || !priceCatalogReady.value)

const selectedKey = computed(() => keys.value.find((k) => k.id === selectedKeyId.value))
const apiKey = computed(() => selectedKey.value?.key || '')
const balance = computed(() => authStore.user?.balance ?? 0)
// Only mount the studios once a real user id is available, so the media library
// is never keyed to a throwaway "anon" bucket during a brief auth-null window
// (would split history across two localStorage keys).
const userReady = computed(() => authStore.user?.id != null)
const userId = computed(() => authStore.user?.id ?? 'anon')

// Capabilities belong to the key, including its current authorization scope.
function groupKeyOf(k: ApiKey): string {
  return `k${k.id}`
}
function availableIdsOf(k: ApiKey): Set<string> {
  return groupModelSets.value.get(groupKeyOf(k)) ?? new Set<string>()
}

function capabilityModalitiesOf(k: ApiKey): Map<string, Set<APIKeyCapabilityModality>> | undefined {
  return groupCapabilityModalities.value.get(groupKeyOf(k))
}

function servedModalitiesOf(k: ApiKey): Set<PickerModality> | undefined {
  if (!isUniversalKey(k)) return undefined
  const served = new Set<PickerModality>()
  for (const modalities of capabilityModalitiesOf(k)?.values() ?? []) {
    for (const modality of modalities) {
      if (modality === 'chat' || modality === 'image' || modality === 'video') served.add(modality)
    }
  }
  return served
}

function keyServesModality(k: ApiKey, modality: PickerModality): boolean {
	const served = servedModalitiesOf(k)
	if (served) return served.has(modality)
  return groupServes(modality, availableIdsOf(k))
}

// Model pool of the currently selected key — what the child studios resolve
// tiers against.
const availableIds = computed<Set<string>>(() => {
  const key = selectedKey.value
  if (!key) return new Set<string>()
  const modality = pickerModality.value
  const capabilityModalities = capabilityModalitiesOf(key)
  if (!isUniversalKey(key) || !modality || !capabilityModalities) return availableIdsOf(key)
  const ids = new Set<string>()
  for (const [id, modalities] of capabilityModalities) {
    if (modalities.has(modality)) ids.add(id)
  }
  return ids
})

const anyKeyServesVideo = computed(() => keys.value.some((k) => keyServesModality(k, 'video')))

// The single modality the picker can optimize a key for. Bake-off has its own
// internal image/video toggle, but the shell still owns key selection so the
// selected key must track the active sub-modality.
const pickerModality = computed<PickerModality | null>(() =>
  view.value === 'bakeoff' ? bakeoffModality.value : view.value
)

function modalityOptions(): ModalityKeyOption[] {
  return keys.value.map((k) => ({
    id: k.id,
    isTrial: k.name?.toLowerCase() === 'trial',
    availableIds: availableIdsOf(k),
    servedModalities: servedModalitiesOf(k),
  }))
}

function keyLabel(k: ApiKey): string {
  const group = isUniversalKey(k) ? t('studio.universalKeyBadge') : k.group?.name || t('studio.defaultGroup')
  const base = `${k.name || k.id} · ${group}`
  const m = pickerModality.value
  if (probed.value && m && !keyServesModality(k, m)) {
    return `${base} · ${t('studio.keyNoModality')}`
  }
  return base
}

async function loadPublicCatalog(): Promise<void> {
  try {
    const publicCatalog = await getPublicPricing()
    publicCatalogModels.value = publicCatalog.data || []
  } catch {
    publicCatalogModels.value = []
  }
}

async function refreshBalance(): Promise<void> {
  try {
    await authStore.refreshUser()
  } catch {
    /* balance refresh is best-effort; the 60s auto-refresh will catch up */
  }
}

/** Key-scoped entries shared by staged and full probes. */
function groupRepresentatives(keyList: ApiKey[]): Map<string, ApiKey> {
  const reps = new Map<string, ApiKey>()
  for (const k of keyList) {
    const gk = groupKeyOf(k)
    if (!reps.has(gk)) reps.set(gk, k)
  }
  return reps
}

function mergeGroupProbe(
  gk: string,
  ids: Iterable<string>,
  modalities?: Map<string, Set<APIKeyCapabilityModality>>,
): void {
  const next = new Map(groupModelSets.value)
  next.set(gk, new Set(ids))
  groupModelSets.value = next
  const nextModalities = new Map(groupCapabilityModalities.value)
  if (modalities) nextModalities.set(gk, modalities)
  else nextModalities.delete(gk)
  groupCapabilityModalities.value = nextModalities
}

/** Probe direct groups through the gateway and automatic-routing keys through the capability SSOT. */
async function probeGroupEntries(entries: readonly [string, ApiKey][]): Promise<boolean> {
  if (entries.length === 0) return false
  const results = await Promise.allSettled(
    entries.map(async ([, k]) => {
      if (isUniversalKey(k)) {
        const capabilities = await getAPIKeyCapabilities(k.id)
        return {
          models: capabilities.models,
          ids: capabilities.models.map(model => model.id),
          modalities: new Map(capabilities.models.map(model => [model.id, new Set(model.modalities)])),
        }
      }
      const [response, capabilities] = await Promise.all([
        gatewayListModels(k.key, gatewayBase.value),
        getAPIKeyCapabilities(k.id).catch(() => null),
      ])
      return { ids: (response.data || []).map(model => model.id), models: capabilities?.models ?? [], modalities: undefined }
    })
  )
  let anyOk = false
  let capabilityError: unknown
  results.forEach((r, i) => {
    const [gk, key] = entries[i]
    if (r.status === 'fulfilled') {
      anyOk = true
		mergeGroupProbe(gk, r.value.ids, r.value.modalities)
      keyCapabilities.value.set(gk, r.value.models)
    } else {
      mergeGroupProbe(gk, [])
      keyCapabilities.value.delete(gk)
      if (isUniversalKey(key) && capabilityError == null) capabilityError = r.reason
    }
  })
  if (capabilityError != null) throw capabilityError
  return anyOk
}

function orderedGroupEntries(reps: Map<string, ApiKey>, priorityGk: string): [string, ApiKey][] {
  const entries = [...reps.entries()]
  const idx = entries.findIndex(([gk]) => gk === priorityGk)
  if (idx <= 0) return entries
  const [prio] = entries.splice(idx, 1)
  return [prio, ...entries]
}

let backgroundProbeGen = 0

async function ensurePickerGroupProbes(): Promise<void> {
  const missing = [...groupProbeReps.value.entries()].filter(([gk]) => !groupModelSets.value.has(gk))
  if (missing.length === 0) return
  modelsLoading.value = true
  try {
    await probeGroupEntries(missing)
  } finally {
    modelsLoading.value = false
  }
}

function repickKeyForCurrentModality(): void {
  const m = pickerModality.value
  if (!m) return
  selectedKeyId.value = pickModalityKey(modalityOptions(), m, selectedKeyId.value)
}

async function onBakeoffModalityChange(modality: StudioModality): Promise<void> {
  bakeoffModality.value = modality
  if (!probed.value || view.value !== 'bakeoff') return
  await ensurePickerGroupProbes()
  selectedKeyId.value = pickModalityKey(modalityOptions(), modality, selectedKeyId.value)
  if (selectedKeyId.value != null) await ensurePriceCatalog(selectedKeyId.value)
}

/** Finish probing groups the fast path skipped; refresh key annotations when done. */
async function finishBackgroundProbe(
  reps: Map<string, ApiKey>,
  alreadyProbed: ReadonlySet<string>
): Promise<void> {
  const gen = ++backgroundProbeGen
  const remaining = [...reps.entries()].filter(([gk]) => !alreadyProbed.has(gk))
  try {
    if (remaining.length > 0) {
      await probeGroupEntries(remaining)
      if (gen !== backgroundProbeGen) return
      repickKeyForCurrentModality()
    }
  } catch (e) {
    if (gen === backgroundProbeGen) {
      loadError.value = e instanceof Error ? e.message : t('studio.loadFailed')
    }
  } finally {
    if (gen === backgroundProbeGen) modelsLoading.value = false
  }
}

// Live media prices for the selected key's group. your_price from the catalog is
// the OFFICIAL list price (rate-decoupled by ops policy) — exactly what the cost
// mirror needs (settlement applies the rate later), so the studio keeps
// rateMultiplier=1. A model with no per_image/per_second price is simply omitted
// (omit models without a live catalog price). Failure → empty map (models hide)
// rather than stale prices.
async function loadPriceMap(keyId: number): Promise<MediaPriceMap> {
  const k = keys.value.find((x) => x.id === keyId)
  if (k && isUniversalKey(k)) {
    return priceMapFromPublicCatalog(publicCatalogModels.value, availableIdsOf(k))
  }
  try {
    const catalog = await getMePricingCatalog({ apiKeyId: keyId })
    return attachPublicImageTiers(priceMapFromMeCatalog(catalog.models || []), publicCatalogModels.value)
  } catch {
    return new Map()
  }
}

let priceCatalogGen = 0

/** Only the latest selected-key request may publish prices or loading state. */
async function ensurePriceCatalog(keyId: number): Promise<void> {
  const gen = ++priceCatalogGen
  priceCatalogReady.value = false
  const prices = await loadPriceMap(keyId)
  if (gen !== priceCatalogGen || selectedKeyId.value !== keyId) return
  priceMap.value = new Map(prices)
  priceCatalogReady.value = true
}

// Re-pick when the modality tab changes: if the current key already serves the
// new modality it is kept, otherwise we move to one that does (the dropdown
// still lets the user override). Bake-off (null modality) keeps the current key.
watch(view, async (v) => {
  if (!probed.value) return
  const m = pickerModality.value
  if (!m) return
  if (m === 'image' || m === 'video') await ensurePickerGroupProbes()
  selectedKeyId.value = pickModalityKey(modalityOptions(), m, selectedKeyId.value)
  if (v === 'image' || v === 'video' || v === 'bakeoff') {
    const id = selectedKeyId.value
    if (id != null) await ensurePriceCatalog(id)
  }
})

// Refetch the price catalog whenever the selected key changes (prices are
// per-group). Bootstrap awaits the first load before mounting media studios.
watch(selectedKeyId, async (id) => {
  if (!probed.value || id == null) return
  loadError.value = ''
  try {
    await ensurePickerGroupProbes()
    if (selectedKeyId.value === id) await ensurePriceCatalog(id)
  } catch (error) {
    if (selectedKeyId.value === id) loadError.value = error instanceof Error ? error.message : t('studio.loadFailed')
  }
})

// A cached Studio must consume an explicit Quickstart journey on re-entry too.
watch(() => route.fullPath, () => {
  if (route.path !== '/studio' || !probed.value) return
  if (route.query.mode) view.value = initialView()
  const key = keys.value.find(k => String(k.id) === route.query.key)
  if (key) selectedKeyId.value = key.id
})

async function bootstrap(): Promise<void> {
  loadError.value = ''
  await appStore.fetchPublicSettings()
  gatewayBase.value = resolveGatewayBaseUrl(
    resolveFacadeApiBaseUrl(
      typeof window !== 'undefined' ? window.location.hostname : '',
      appStore.apiBaseUrl || appStore.cachedPublicSettings?.api_base_url,
      typeof window !== 'undefined' ? window.location.origin : '',
    ),
  )
  try {
    const page = await keysAPI.list(1, 50, { status: 'active' })
    keys.value = filterUserSelectableApiKeys((page.items || []).filter((k) => !!k.key))
    const trial = keys.value.find((k) => k.name?.toLowerCase() === 'trial')
    const seed = (keys.value.find(k => k.id === selectedKeyId.value) || keys.value.find(k => String(k.id) === route.query.key) || trial || keys.value[0])?.id ?? null
    if (seed == null) {
      loadError.value = t('studio.noApiKey')
      return
    }
    const seedKey = keys.value.find((k) => k.id === seed)
    if (!seedKey) {
      loadError.value = t('studio.loadFailed')
      return
    }

    const reps = groupRepresentatives(keys.value)
    groupProbeReps.value = reps
    const seedGk = groupKeyOf(seedKey)
    const landingView = view.value
    modelsLoading.value = true

    // Chat is the default landing tab. Probing every distinct group up front made
    // first paint wait on N gateway round-trips (painful for admins with many
    // groups). Probe the seed group first, mount Chat, then finish the rest in
    // the background for key-picker annotations and tab switches.
    if (landingView === 'chat') {
      const [, anyOk] = await Promise.all([
        loadPublicCatalog(),
        probeGroupEntries([[seedGk, seedKey]]),
      ])
      if (!anyOk && reps.size === 1) {
        loadError.value = t('studio.loadFailed')
        modelsLoading.value = false
        return
      }
      selectedKeyId.value = pickModalityKey(modalityOptions(), 'chat', seed)
      probed.value = true
      if (selectedKeyId.value != null) void ensurePriceCatalog(selectedKeyId.value)
      void (async () => {
        await finishBackgroundProbe(reps, new Set([seedGk]))
        if (!anyOk && reps.size > 1 && ![...groupModelSets.value.values()].some((s) => s.size > 0)) {
          loadError.value = t('studio.loadFailed')
        }
      })()
      return
    }

    // Image / video / bake-off deep-links need a price catalog before the child
    // studio mounts. Probe the seed group first, then batch the rest if needed.
    const ordered = orderedGroupEntries(reps, seedGk)
    const [, anyOk] = await Promise.all([
      loadPublicCatalog(),
      probeGroupEntries(ordered.length ? [ordered[0]] : []),
    ])

    if (landingView === 'bakeoff') {
      if (!anyOk) {
        loadError.value = t('studio.loadFailed')
        modelsLoading.value = false
        return
      }
      selectedKeyId.value = pickModalityKey(modalityOptions(), bakeoffModality.value, seed)
      if (ordered.length > 1) {
        void finishBackgroundProbe(reps, new Set([seedGk]))
      } else {
        modelsLoading.value = false
      }
      if (selectedKeyId.value != null) await ensurePriceCatalog(selectedKeyId.value)
      probed.value = true
      return
    }

    let picked = pickModalityKey(modalityOptions(), landingView, seed)
    const currentServes =
      picked != null &&
      keys.value.some((k) => k.id === picked && keyServesModality(k, landingView))
    if (!currentServes && ordered.length > 1) {
      await probeGroupEntries(ordered.slice(1))
      picked = pickModalityKey(modalityOptions(), landingView, seed)
    }
    if (!anyOk) {
      loadError.value = t('studio.loadFailed')
      modelsLoading.value = false
      return
    }
    selectedKeyId.value = picked
    if (selectedKeyId.value != null) await ensurePriceCatalog(selectedKeyId.value)
    probed.value = true
    modelsLoading.value = false
  } catch (e) {
    loadError.value = e instanceof Error ? e.message : t('studio.loadFailed')
    modelsLoading.value = false
  }
}

let lastFetchedAt = 0
const STALE_THRESHOLD_MS = 30_000

onMounted(() => {
  void bootstrap()
  lastFetchedAt = Date.now()
})

onActivated(() => {
  if (Date.now() - lastFetchedAt > STALE_THRESHOLD_MS) {
    void bootstrap()
    lastFetchedAt = Date.now()
  }
})
</script>
