<template>
  <OpenCodeGoUsageCell
    v-if="account.opencode_go_usage?.eligible"
    :account="account"
    @updated="onOpenCodeUpdated"
  />
  <component
    v-else-if="activeCell"
    :is="activeCell"
    v-bind="props"
    @account-updated="emit('account-updated', $event)"
    @updated="onOllamaUpdated"
  />
  <div v-else class="text-xs text-gray-400">-</div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import OpenCodeGoUsageCell from './OpenCodeGoUsageCell.vue'
import type { Account, OllamaCloudUsageState } from '@/types'
import {
  accountUsageCellPropDefaults,
  type AccountUsageCellProps
} from './accountUsageCellProps'
import { showUsageWindowsForAccount } from './usage-cells/useAccountUsageFetch'
import PlainUsageCell from './usage-cells/PlainUsageCell.vue'
import AnthropicUsageCell from './usage-cells/AnthropicUsageCell.vue'
import OpenAIUsageCell from './usage-cells/OpenAIUsageCell.vue'
import AntigravityUsageCell from './usage-cells/AntigravityUsageCell.vue'
import GeminiUsageCell from './usage-cells/GeminiUsageCell.vue'
import KiroUsageCell from './usage-cells/KiroUsageCell.vue'
import OllamaCloudUsageCell from './OllamaCloudUsageCell.vue'
import CNProviderUsageCell from './usage-cells/CNProviderUsageCell.vue'
import { isNewAPIMiniMaxTokenPlanAccount, usesCNProviderUsageCell } from './credentialsBuilder'
import { usesLocalUsageWindows } from '@/utils/accountUsageBatch.tk'
import {
  PLATFORM_ANTHROPIC,
  PLATFORM_ANTIGRAVITY,
  PLATFORM_GEMINI,
  PLATFORM_KIRO,
  PLATFORM_OPENAI,
} from '@/constants/gatewayPlatforms'

const props = withDefaults(defineProps<AccountUsageCellProps>(), accountUsageCellPropDefaults)
const emit = defineEmits<{ 'account-updated': [account: Account] }>()

function onOllamaUpdated(state: OllamaCloudUsageState) {
  emit('account-updated', { ...props.account, ollama_cloud_usage: state })
}

function onOpenCodeUpdated(state: NonNullable<Account['opencode_go_usage']>) {
  emit('account-updated', { ...props.account, opencode_go_usage: state })
}

const activeCell = computed(() => {
  const { account } = props

  if (account.ollama_cloud_usage && (account.platform === 'ollama_cloud' || account.ollama_cloud_usage.eligible)) {
    return OllamaCloudUsageCell
  }

  // NewAPI MiniMax Token Plan uses coding_plan/remains (same as native minimax
  // coding) — route to CN remains bars instead of local NewAPI 5h/7d stats.
  if (isNewAPIMiniMaxTokenPlanAccount(account) || usesCNProviderUsageCell(account.platform)) {
    return CNProviderUsageCell
  }

  if (!showUsageWindowsForAccount(account)) {
    return PlainUsageCell
  }

  if (
    account.platform === PLATFORM_ANTHROPIC &&
    (account.type === 'oauth' || account.type === 'setup-token')
  ) {
    return AnthropicUsageCell
  }

  // Local-window adapters reuse the generic 5h/7d usage display.
  if (
    (account.platform === PLATFORM_OPENAI && account.type === 'oauth') ||
    usesLocalUsageWindows(account)
  ) {
    return OpenAIUsageCell
  }

  if (account.platform === PLATFORM_ANTIGRAVITY && account.type === 'oauth') {
    return AntigravityUsageCell
  }

  if (account.platform === PLATFORM_GEMINI) {
    return GeminiUsageCell
  }

  if (account.platform === PLATFORM_KIRO) {
    return KiroUsageCell
  }

  return null
})
</script>
