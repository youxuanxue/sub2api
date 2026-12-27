<template>
    <div
      class="mx-auto space-y-6"
      :class="[
        vcSkinId === '02' || vcSkinId === '03' ? 'max-w-[1380px]' : 'max-w-6xl',
        !authStore.isAuthenticated ? 'min-h-screen px-4 py-8 sm:px-6' : '',
      ]"
    >
      <header v-if="!authStore.isAuthenticated" class="space-y-3">
        <router-link to="/home" class="text-sm text-primary-600">{{ t('pricing.nav.home') }}</router-link>
        <h1 class="text-3xl font-semibold text-gray-900 dark:text-white">{{ t('onboarding.title') }}</h1>
        <p class="text-gray-500 dark:text-gray-400">{{ t('onboarding.subtitle') }}</p>
      </header>
      <!-- 3C: ApiGo-inspired Horizontal 01 -> 02 -> 03 Enterprise Onboarding Wizard Strip -->
      <div
        v-if="vcSkinId === '03'"
        class="grid grid-cols-1 divide-y divide-[#c9d9f3] overflow-hidden rounded-[4px] border border-[#9fb6dc] border-t-[3px] border-t-[#0b2254] bg-white md:grid-cols-3 md:divide-x md:divide-y-0"
      >
        <div class="flex items-center gap-3 bg-[#0b2254] px-4 py-3 text-white">
          <span class="flex h-7 w-7 shrink-0 items-center justify-center rounded-[3px] bg-[#f59e0b] font-mono text-xs font-extrabold text-[#07193f]">01</span>
          <div class="min-w-0">
            <p class="truncate text-xs font-bold">准入客户端核选</p>
            <p class="truncate text-[11px] text-blue-200">选择下方已备案的接入终端工具</p>
          </div>
        </div>
        <div class="flex items-center gap-3 bg-[#f4f7fd] px-4 py-3">
          <span class="flex h-7 w-7 shrink-0 items-center justify-center rounded-[3px] border border-[#1d4ed8] bg-white font-mono text-xs font-bold text-[#1d4ed8]">02</span>
          <div class="min-w-0">
            <p class="truncate text-xs font-bold text-[#0b2254]">密钥与网关连通性校验</p>
            <p class="truncate text-[11px] text-[#5b6f94]">核验专属 Endpoint 与签名凭证</p>
          </div>
        </div>
        <div class="flex items-center gap-3 bg-[#f4f7fd] px-4 py-3">
          <span class="flex h-7 w-7 shrink-0 items-center justify-center rounded-[3px] border border-[#9fb6dc] bg-white font-mono text-xs font-bold text-[#475b7c]">03</span>
          <div class="min-w-0">
            <p class="truncate text-xs font-bold text-[#0b2254]">标准环境变量与配置下发</p>
            <p class="truncate text-[11px] text-[#5b6f94]">一键导出并下发至生产工作站</p>
          </div>
        </div>
      </div>
      <section>
        <div class="space-y-6">
          <QuickstartClientPicker
            :heading="t('quickstart.chooseClient')"
            :groups="clientGroups"
            :selected-id="selectedClientId"
            @select="selectClient"
          />

          <div
            v-if="selectedClient"
            data-tk="quickstart-config-workspace"
            class="space-y-6 border-t border-gray-200 pt-6 dark:border-dark-700"
          >
            <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                  <h2 class="text-lg font-semibold text-gray-900 dark:text-white">
                    {{ selectedClient.name }}
                  </h2>
                  <span
                    v-if="selectedClientSupportBadge"
                    class="inline-flex items-center rounded-md px-2 py-0.5 text-xs font-semibold tracking-wide"
                    :class="[
                      selectedClientSupportBadge.badgeClass,
                      selectedClientSupportBadge.tier === 'verified' ? 'uppercase' : '',
                    ]"
                  >
                    {{ selectedClientSupportBadge.label }}
                  </span>
                </div>
                <p class="mt-1 text-sm text-gray-500 dark:text-gray-400">
                  {{ selectedClientDescription }}
                </p>
              </div>
              <div class="flex shrink-0 flex-wrap gap-2">
                <button
                  v-if="!preview && showCcSwitchImport"
                  type="button"
                  data-tk="quickstart-ccs-import"
                  class="btn btn-primary inline-flex items-center gap-1.5 text-sm"
                  :disabled="Boolean(selectedClientDisabledReason)"
                  @click="importSelectedClientToCcSwitch"
                >
                  <Icon name="download" size="sm" />
                  {{ t('quickstart.importToCcSwitch') }}
                </button>
                <button
                  v-if="!preview && selectedClient.action === 'app-deeplink' && selectedClient.template"
                  type="button"
                  data-tk="quickstart-client-import"
                  class="btn btn-primary inline-flex items-center gap-1.5 text-sm"
                  :disabled="Boolean(selectedClientDisabledReason)"
                  @click="openSelectedClient"
                >
                  <Icon name="download" size="sm" />
                  {{ t('quickstart.openAndImport') }}
                </button>
                <a
                  :href="selectedClient.docsUrl"
                  target="_blank"
                  rel="noopener noreferrer"
                  class="btn btn-secondary inline-flex items-center gap-1.5 text-sm"
                >
                  {{ t('quickstart.clientDocs') }}
                  <Icon name="externalLink" size="sm" />
                </a>
              </div>
            </div>

            <details
              v-if="selectedKey"
              ref="advancedOptionsRef"
              data-tk="quickstart-advanced-options"
              class="rounded-lg border border-gray-200 bg-gray-50/70 dark:border-dark-600 dark:bg-dark-800/40"
              :open="advancedOptionsOpen"
            >
              <summary
                class="cursor-pointer select-none px-4 py-3 text-sm font-medium text-gray-700 dark:text-gray-200"
                @click.prevent="advancedOptionsOpen = !advancedOptionsOpen"
              >
                {{ t('quickstart.advancedOptions') }}
              </summary>
              <div class="space-y-4 border-t border-gray-200 px-4 py-4 dark:border-dark-600">
                <p v-if="!keyManuallySelected && selectedKey" class="text-xs text-gray-500 dark:text-gray-400">
                  {{ t('quickstart.keyAutoSelected') }}
                </p>
                <div class="flex flex-col gap-3 sm:flex-row sm:items-end">
                  <div class="flex-1">
                    <label for="quickstart-key" class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300">
                      {{ t('quickstart.selectKey') }}
                    </label>
                    <select
                      id="quickstart-key"
                      v-model="selectedKeyId"
                      data-tk="quickstart-key-select"
                      class="w-full rounded-lg border border-gray-300 bg-white px-3 py-2 text-sm text-gray-900 dark:border-dark-600 dark:bg-dark-900 dark:text-gray-100"
                      @change="onKeyManuallySelected"
                    >
                      <option v-for="k in keys" :key="k.id" :value="k.id">
                        {{ k.name }} ({{ maskKey(k.key) }})
                      </option>
                    </select>
                  </div>
                  <div v-if="selectedKey" class="sm:pb-0.5">
                    <span class="text-xs font-medium text-gray-500 dark:text-gray-400">{{ t('keys.group') }}</span>
                    <div class="mt-1">
                      <span
                        v-if="selectedKey.routing_mode === 'universal'"
                        class="inline-flex items-center gap-1 rounded-md bg-primary-50 px-2 py-1 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
                      >
                        {{ t('keys.universalBadge') }}
                      </span>
                      <GroupBadge
                        v-else-if="selectedKey?.group"
                        :name="selectedKey?.group.name"
                        :platform="getPublicPlatformStyleKey(selectedKey?.group.platform) as GroupPlatform"
                        :subscription-type="selectedKey?.group.subscription_type"
                        :rate-multiplier="selectedKey?.group.rate_multiplier"
                        hide-rate-value
                      />
                      <span v-else class="text-sm text-amber-600 dark:text-amber-400">{{ t('keys.noGroup') }}</span>
                    </div>
                  </div>
                </div>
              </div>
            </details>

            <QuickstartConnectionHealth
              :image-model="modalityForModel(selectedModel) === 'image'"
              v-if="selectedClientDisabledReason"
              layout="banner"
              :test-state="connectionTestState"
              setup-blocked
              :setup-blocked-reason="selectedClientDisabledReason || undefined"
              @change-key="openAdvancedKeyOptions"
            />

            <template v-if="!selectedClientDisabledReason">
              <div
                data-tk="quickstart-connection-row"
                class="flex w-full flex-wrap items-center gap-x-3 gap-y-2"
              >
                <div v-if="selectedClient.id === 'qwen-code'" class="flex flex-wrap items-center gap-3">
                  <span class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('quickstart.protocol') }}</span>
                  <div
                    data-tk="quickstart-protocol-picker"
                    role="group"
                    :aria-label="t('quickstart.protocol')"
                    class="inline-flex rounded-lg border border-gray-200 p-1 dark:border-dark-600"
                  >
                    <button
                      v-for="protocol in qwenProtocols"
                      :key="protocol.id"
                      type="button"
                      :data-tk="`quickstart-protocol-${protocol.id}`"
                      :aria-pressed="selectedProtocol === protocol.id"
                      :disabled="protocol.disabled"
                      :title="protocol.disabled ? t('quickstart.unavailableProtocol') : undefined"
                      :class="[
                        selectedProtocol === protocol.id ? selectedOptionClass : idleOptionClass,
                        protocol.disabled ? 'cursor-not-allowed opacity-45' : '',
                      ]"
                      class="rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
                      @click="!protocol.disabled && onProtocolSelected(protocol.id)"
                    >
                      {{ protocol.label }}
                    </button>
                  </div>
                </div>

                <div v-if="selectedClient.id === 'codex-cli'" class="flex flex-wrap items-center gap-3">
                  <span class="text-sm font-medium text-gray-700 dark:text-gray-300">{{ t('quickstart.transport') }}</span>
                  <div
                    data-tk="quickstart-transport-picker"
                    role="group"
                    :aria-label="t('quickstart.transport')"
                    class="inline-flex rounded-lg border border-gray-200 p-1 dark:border-dark-600"
                  >
                    <button
                      v-for="transport in codexTransports"
                      :key="transport.id"
                      type="button"
                      :data-tk="`quickstart-transport-${transport.id}`"
                      :aria-pressed="selectedTransport === transport.id"
                      :disabled="transport.disabled"
                      :title="transport.disabled ? t('quickstart.websocketUnavailable') : undefined"
                      :class="[
                        selectedTransport === transport.id ? selectedOptionClass : idleOptionClass,
                        transport.disabled ? 'cursor-not-allowed opacity-45' : '',
                      ]"
                      class="rounded-md px-3 py-1.5 text-sm font-medium transition-colors"
                      @click="!transport.disabled && onTransportSelected(transport.id)"
                    >
                      {{ transport.label }}
                    </button>
                  </div>
                </div>

                <RegistrationActionTk v-if="!authStore.isAuthenticated" :return-to="returnPath" for-test />
                <div v-else-if="!selectedKey" class="flex flex-wrap items-center gap-3" data-tk="quickstart-key-action">
                  <button class="btn btn-primary" :disabled="keysLoading || creatingKey" @click="keysError ? loadKeys() : createKey()">
                    {{ keysLoading ? t('common.loading') : creatingKey ? t('onboarding.creatingKey') : keysError ? t('common.retry') : t('onboarding.createKey') }}
                  </button>
                  <p class="text-sm text-gray-500" role="status">{{ keysError || t('onboarding.noKey') }}</p>
                </div>
                <QuickstartConnectionHealth
                  :image-model="modalityForModel(selectedModel) === 'image'"
                  v-else
                  layout="inline"
                  :test-state="connectionTestState"
                  :setup-blocked="!selectedModel"
                  @run-test="runConnectionTest"
                  @change-key="openAdvancedKeyOptions"
                />
              </div>

              <HarnessRecipeCards
                :client-id="selectedClient.id"
                :client-name="selectedClient.name"
                :active-recipe-id="selectedRecipeId"
                @apply="applyHarnessRecipe"
              />

              <UseKeyGuide
                ref="useKeyGuideRef"
                :key="`${selectedKey?.id ?? 'preview'}-${selectedRecipeId ?? 'default'}`"
                :preview="preview"
                :api-key="selectedKey?.key ?? 'YOUR_TOKENKEY_API_KEY'"
                :api-key-id="selectedKey?.id"
                :base-url="baseUrl"
                :platform="selectedKey?.group?.platform ?? null"
                :routing-mode="selectedKey?.routing_mode ?? 'universal'"
                :initial-model="effectiveInitialModel"
                :initial-ratio="selectedRatio"
                :initial-count="selectedCount"
                :claude-code-only="selectedKey?.group?.claude_code_only || false"
                :allow-messages-dispatch="selectedKey?.group?.allow_messages_dispatch || false"
                :supported-model-scopes="selectedKey?.group?.supported_model_scopes"
                :key-quota="selectedKey?.quota"
                :rate-limit5h="selectedKey?.rate_limit_5h"
                :rate-limit1d="selectedKey?.rate_limit_1d"
                :rate-limit7d="selectedKey?.rate_limit_7d"
                :selected-client="selectedClient.guideId"
                :selected-protocol="selectedProtocol"
                :selected-transport="selectedTransport"
                :show-client-tabs="false"
                hide-inline-test
                @model-change="selectedModel = $event"
                @image-options-change="selectedRatio = $event.ratio; selectedCount = $event.n"
                @test-state-change="connectionTestState = $event"
              />
            </template>
          </div>
        </div>
      </section>

      <div class="flex flex-wrap items-center justify-center gap-4 pb-6">
        <router-link v-if="authStore.isAuthenticated" to="/keys" class="btn btn-secondary text-sm">{{ t('quickstart.manageKeys') }}</router-link>
        <router-link to="/models?view=pricing" class="btn btn-secondary text-sm">{{ t('quickstart.viewPricing') }}</router-link>
        <router-link v-if="authStore.isAuthenticated" to="/studio" class="btn btn-primary text-sm">{{ t('quickstart.tryStudio') }}</router-link>
      </div>
    </div>
</template>

<script setup lang="ts">
import { modalityForModel } from '@/constants/playgroundMedia.tk'
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import RegistrationActionTk from '@/components/auth/RegistrationActionTk.vue'
import { quickstartReturnPath } from '@/utils/quickstartJourney.tk'
import * as keysAPI from '@/api/keys'
import type { ApiKey, GroupPlatform } from '@/types'
import { filterUserSelectableApiKeys } from '@/utils/reservedProbeKey.tk'
import { isUniversalKey } from '@/utils/studioUniversalKey.tk'
import {
  keyProtocolsForApiKey,
  quickstartKeyDisabledReason,
  recommendKeyForClient,
} from '@/utils/quickstartKeyMatch.tk'
import GroupBadge from '@/components/common/GroupBadge.vue'
import { getPublicPlatformStyleKey } from '@/utils/publicPlatforms'
import Icon from '@/components/icons/Icon.vue'
import QuickstartClientPicker, { type QuickstartClientGroup } from '@/components/keys/QuickstartClientPicker.vue'
import QuickstartConnectionHealth from '@/components/keys/QuickstartConnectionHealth.vue'
import HarnessRecipeCards from '@/components/quickstart/HarnessRecipeCards.tk.vue'
import UseKeyGuide from '@/components/keys/UseKeyGuide.vue'
import type { HarnessRecipeCard } from '@/constants/harnessRecipes.tk'
import type { TestState } from '@/composables/useTkUseKey'
import {
  resolveTkClientIntegrationUrl,
  TK_QUICKSTART_CLIENTS,
  TK_CLIENT_SUPPORT_META,
  type TkClientCatalogEntry,
} from '@/constants/clientIntegrations.tk'
import { flavorOfModel } from '@/composables/useTkUseKey'
import { gatewayWarmupConnection } from '@/api/playground'
import { PLATFORM_OPENAI } from '@/constants/gatewayPlatforms'
import { useCcSwitchImport } from '@/composables/useCcSwitchImport'
import { resolveChromeBrand, resolveFacadeApiBaseUrl } from '@/features/home/marketProfile.tk'
import { useVcSkinId } from '@/utils/vcSkin.tk'

const { t } = useI18n()
const vcSkinId = useVcSkinId()
const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const authStore = useAuthStore()
const preview = computed(() => !selectedKey.value)
const creatingKey = ref(false)
const returnPath = computed(() => quickstartReturnPath(selectedClientId.value, selectedProtocol.value, selectedTransport.value, selectedModel.value, selectedRatio.value, selectedCount.value))
const { importToCcSwitch } = useCcSwitchImport()

const keys = ref<ApiKey[]>([])
const keysLoading = ref(false)
const keysError = ref('')
const selectedKeyId = ref<number | null>(null)
const selectedClientId = ref(pickDefaultClientId())
const selectedProtocol = ref<'anthropic' | 'openai'>(parseStringQuery('protocol') === 'openai' ? 'openai' : 'anthropic')
const selectedTransport = ref<'http' | 'websocket'>(parseStringQuery('transport') === 'websocket' ? 'websocket' : 'http')
const selectedModel = ref(parseModelFromQuery() ?? '')
const selectedRecipeId = ref<string | null>(null)
const selectedRecipeModel = ref<string | null>(null)
const selectedRatio = ref(parseStringQuery('ratio') ?? '')
const selectedCount = ref(Number(parseStringQuery('n')) || 1)
const requestedModel = parseModelFromQuery()
const keyManuallySelected = ref(false)
const advancedOptionsOpen = ref(false)
const advancedOptionsRef = ref<HTMLDetailsElement | null>(null)
const useKeyGuideRef = ref<InstanceType<typeof UseKeyGuide> | null>(null)
const connectionTestState = ref<TestState>({ status: 'idle' })

const selectedOptionClass = 'bg-primary-600 text-white shadow-sm'
const idleOptionClass = 'text-gray-600 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-dark-700'

const keyMatchOptions = computed(() => ({
  protocol: selectedProtocol.value,
  transport: selectedTransport.value,
}))

const qwenProtocols = computed(() => {
  const key = selectedKey.value
  const available = key ? keyProtocolsForApiKey(key) : []
  return [
    {
      id: 'anthropic' as const,
      label: t('quickstart.protocolAnthropic'),
      disabled: !preview.value && !available.includes('anthropic'),
    },
    {
      id: 'openai' as const,
      label: t('quickstart.protocolOpenAI'),
      disabled: !preview.value && !available.includes('openai'),
    },
  ]
})

const codexTransports = computed(() => [
  { id: 'http' as const, label: t('quickstart.transportHttp'), disabled: false },
  { id: 'websocket' as const, label: t('quickstart.transportWebSocket'), disabled: !preview.value && !codexWebSocketAvailable() },
])

const baseUrl = computed(() =>
  resolveFacadeApiBaseUrl(
    typeof window !== 'undefined' ? window.location.hostname : '',
    appStore.cachedPublicSettings?.api_base_url,
    preview.value ? 'YOUR_TOKENKEY_BASE_URL' : (typeof window !== 'undefined' ? window.location.origin : ''),
  )
)

const selectedKey = computed(() =>
  keys.value.find((k) => k.id === selectedKeyId.value) ?? null,
)

const selectedClient = computed(() =>
  TK_QUICKSTART_CLIENTS.find((client) => client.id === selectedClientId.value) ?? null,
)

const selectedClientDescription = computed(() =>
  selectedClient.value ? t(`quickstart.clientDescriptions.${selectedClient.value.guideId}`) : '',
)

const selectedClientSupportBadge = computed(() => {
  const client = selectedClient.value
  if (!client) return null
  const meta = TK_CLIENT_SUPPORT_META[client.supportTier]
  return {
    tier: client.supportTier,
    label: t(meta.labelKey),
    badgeClass: meta.badgeClass,
  }
})

const showCcSwitchImport = computed(() => {
  const client = selectedClient.value
  if (!client?.ccsApp) return false
  if (appStore.cachedPublicSettings?.hide_ccs_import_button) return false
  return client.action === 'ccs-import'
})

const selectedClientDisabledReason = computed(() => {
  const client = selectedClient.value
  if (!client) return ''
  return disabledReasonFor(client, true)
})

function maskKey(key: string) {
  if (key.length <= 14) return key
  return `${key.slice(0, 6)}${'•'.repeat(8)}${key.slice(-4)}`
}

function clientListDisabledReason(client: TkClientCatalogEntry): string {
  if (preview.value) return ''
  const compatible = keys.value.some((key) => !quickstartKeyDisabledReason(key, client, {}, t))
  if (compatible) return ''
  const sample = recommendKeyForClient(keys.value, client) ?? keys.value[0]
  return quickstartKeyDisabledReason(sample, client, {}, t)
}

function disabledReasonFor(client: TkClientCatalogEntry, selectedVariant = false): string {
  const key = selectedKey.value
  if (!key) return ''
  const options = selectedVariant && client.id === 'qwen-code'
    ? { protocol: selectedProtocol.value, transport: selectedTransport.value }
    : keyMatchOptions.value
  return quickstartKeyDisabledReason(key, client, options, t)
}

const clientGroups = computed<QuickstartClientGroup[]>(() => {
  const categories = [
    { id: 'coding', label: t('quickstart.categories.coding') },
    { id: 'apps', label: t('quickstart.categories.apps') },
    { id: 'build', label: t('quickstart.categories.build') },
  ] as const
  return categories.map((category) => ({
    ...category,
    clients: TK_QUICKSTART_CLIENTS
      .filter((client) => client.category === category.id)
      .sort((a, b) => a.sortOrder - b.sortOrder)
      .map((client) => {
        const reason = clientListDisabledReason(client)
        return {
          id: client.id,
          name: client.name,
          icon: client.icon,
          supportTier: client.supportTier,
          disabled: Boolean(reason),
          disabledReason: reason || undefined,
        }
      }),
  }))
})

function applyRecommendedKey(client = selectedClient.value, preserveManual = keyManuallySelected.value): void {
  if (!client || preserveManual) return
  const recommended = recommendKeyForClient(keys.value, client, keyMatchOptions.value)
  if (recommended) selectedKeyId.value = recommended.id
}

function selectClient(id: string): void {
  selectedClientId.value = id
  selectedRecipeId.value = null
  selectedRecipeModel.value = null
  keyManuallySelected.value = false
  connectionTestState.value = { status: 'idle' }
  applyRecommendedKey(TK_QUICKSTART_CLIENTS.find((client) => client.id === id) ?? null)
}

function applyHarnessRecipe(recipe: HarnessRecipeCard): void {
  selectedRecipeId.value = recipe.id
  selectedRecipeModel.value = recipe.recommendedModel
  selectedModel.value = recipe.recommendedModel
}

function onKeyManuallySelected(): void {
  keyManuallySelected.value = true
}

function onProtocolSelected(protocol: 'anthropic' | 'openai'): void {
  selectedProtocol.value = protocol
  if (!keyManuallySelected.value) applyRecommendedKey()
}

function onTransportSelected(transport: 'http' | 'websocket'): void {
  selectedTransport.value = transport
  if (!keyManuallySelected.value) applyRecommendedKey()
}

function openAdvancedKeyOptions(): void {
  advancedOptionsOpen.value = true
  advancedOptionsRef.value?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
}

function runConnectionTest(): void {
  if (authStore.isAuthenticated && selectedKey.value) useKeyGuideRef.value?.runTest()
}

function openSelectedClient(): void {
  const client = selectedClient.value
  const key = selectedKey.value
  if (!client?.template || !key) return
  const url = resolveTkClientIntegrationUrl({
    template: client.template,
    apiKey: key.key,
    baseUrl: baseUrl.value,
    model: selectedModel.value,
    brand: resolveChromeBrand(
      window.location.hostname,
      appStore.cachedPublicSettings?.site_name,
    ),
  })
  const target = window.open(url, '_blank', 'noopener,noreferrer')
  if (target) target.opener = null
}

function importSelectedClientToCcSwitch(): void {
  const client = selectedClient.value
  const key = selectedKey.value
  if (!client?.ccsApp || !key) return
  const providerName = resolveChromeBrand(
    window.location.hostname,
    appStore.cachedPublicSettings?.site_name,
  )
  importToCcSwitch({
    key,
    ccsApp: client.ccsApp,
    baseUrl: baseUrl.value,
    providerName,
  })
}

function parseKeyIdFromQuery(): number | null {
  const raw = route.query.keyId
  const value = Array.isArray(raw) ? raw[0] : raw
  if (!value) return null
  const id = Number.parseInt(String(value), 10)
  return Number.isFinite(id) ? id : null
}

function parseModelFromQuery(): string | null {
  const raw = route.query.model
  const value = Array.isArray(raw) ? raw[0] : raw
  if (!value) return null
  const model = String(value).trim()
  return model || null
}

function parseStringQuery(name: string): string | null {
  const raw = route.query[name]
  const value = Array.isArray(raw) ? raw[0] : raw
  const parsed = value == null ? '' : String(value).trim()
  return parsed || null
}

const initialModelFromQuery = computed(() => requestedModel)
const effectiveInitialModel = computed(() => selectedRecipeModel.value || initialModelFromQuery.value)

function pickDefaultClientId(): string {
  const requested = parseStringQuery('client')
  if (requested && TK_QUICKSTART_CLIENTS.some((client) => client.id === requested)) return requested

  const model = parseModelFromQuery()
  if (model) {
    const flavor = flavorOfModel(model)
    if (flavor === 'anthropic') return 'claude-code'
    if (flavor === 'gemini') return 'gemini-cli'
    return 'codex-cli'
  }

  return 'claude-code'
}

function pickDefaultKeyId(client: TkClientCatalogEntry, items: ApiKey[]): number | null {
  if (!items.length) return null
  const fromQuery = parseKeyIdFromQuery()
  if (fromQuery != null && items.some((k) => k.id === fromQuery)) {
    keyManuallySelected.value = true
    return fromQuery
  }
  const recommended = recommendKeyForClient(items, client, keyMatchOptions.value)
  if (recommended) return recommended.id
  if (parseModelFromQuery()) {
    const universal = items.find(isUniversalKey)
    if (universal) return universal.id
  }
  const trial = items.find((k) => k.name?.toLowerCase() === 'trial')
  return (trial || items[0])?.id ?? null
}

function codexWebSocketAvailable(): boolean {
  return selectedKey.value?.routing_mode === 'universal' || selectedKey.value?.group?.platform === PLATFORM_OPENAI
}

watch(selectedKey, () => {
  const key = selectedKey.value
  if (!key) return
  const protocols = keyProtocolsForApiKey(key)
  if (!protocols.includes(selectedProtocol.value)) {
    selectedProtocol.value = protocols.includes('anthropic') ? 'anthropic' : 'openai'
  }
  if (!codexWebSocketAvailable()) selectedTransport.value = 'http'
})

watch([selectedKey, baseUrl], ([key, url]) => {
  if (!key?.key || !url) return
  if (isUniversalKey(key)) return
  void gatewayWarmupConnection(key.key, url)
})

watch([selectedKeyId, selectedClientId, selectedProtocol, selectedTransport, selectedModel, selectedRatio, selectedCount], ([keyId, clientId]) => {
  if (!clientId) return
  const query: Record<string, string | null | (string | null)[]> = {
    ...route.query,
    ...(keyId != null ? { keyId: String(keyId) } : {}),
    client: clientId,
  }
  if (clientId === 'qwen-code') query.protocol = selectedProtocol.value
  else delete query.protocol
  if (clientId === 'codex-cli') query.transport = selectedTransport.value
  else delete query.transport
  if (preview.value) delete query.keyId
  if (selectedCount.value > 1) query.n = String(selectedCount.value)
  else delete query.n
  if (selectedRatio.value) query.ratio = selectedRatio.value
  else delete query.ratio
  if (selectedModel.value) query.model = selectedModel.value
  else if (!requestedModel) delete query.model
  const unchanged = Object.entries(query).every(([key, value]) => route.query[key] === value)
    && Object.keys(route.query).every((key) => key in query)
  if (!unchanged) void router.replace({ query })
})

let keyLoadEpoch = 0
async function loadKeys() {
  const epoch = ++keyLoadEpoch
  if (!authStore.isAuthenticated) {
    keys.value = []
    selectedKeyId.value = null
    keysLoading.value = false
    keysError.value = ''
    return
  }
  keysLoading.value = true
  keysError.value = ''
  try {
    const result = await keysAPI.list(1, 100, { status: 'active' })
    if (epoch !== keyLoadEpoch || !authStore.isAuthenticated) return
    keys.value = filterUserSelectableApiKeys(result.items ?? [])
    const client = TK_QUICKSTART_CLIENTS.find((entry) => entry.id === selectedClientId.value)
    if (client) {
      selectedKeyId.value = pickDefaultKeyId(client, keys.value)
    }

    const key = selectedKey.value
    if (key) {
      const protocols = keyProtocolsForApiKey(key)
      if (!protocols.includes(selectedProtocol.value)) {
        selectedProtocol.value = protocols.includes('anthropic') ? 'anthropic' : 'openai'
      }
      if (!codexWebSocketAvailable()) selectedTransport.value = 'http'
    }
  } catch (e: unknown) {
    if (epoch === keyLoadEpoch) keysError.value = e instanceof Error ? e.message : String(e)
  } finally {
    if (epoch === keyLoadEpoch) keysLoading.value = false
  }
}

async function createKey() {
  if (!authStore.isAuthenticated || creatingKey.value || selectedKey.value) return
  creatingKey.value = true
  const epoch = keyLoadEpoch
  try {
    const created = await keysAPI.create('Quick Start', undefined, undefined, undefined, undefined, undefined, undefined, undefined, 'universal')
    if (epoch !== keyLoadEpoch || !authStore.isAuthenticated) return
    keys.value = [created, ...keys.value]
    selectedKeyId.value = created.id
  } catch (error) {
    if (epoch === keyLoadEpoch) keysError.value = error instanceof Error ? error.message : String(error)
  } finally { creatingKey.value = false }
}

watch(() => authStore.isAuthenticated, () => { void loadKeys() })

onMounted(() => {
  loadKeys()
})
</script>
