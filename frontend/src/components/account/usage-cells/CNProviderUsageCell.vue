<template>
  <div class="space-y-1">
    <div
      v-if="!quotaVisible && !balanceVisible"
      class="text-xs text-gray-400"
      :title="t('admin.accounts.cnProviders.noBalanceEndpoint')"
    >-</div>
    <CNProviderQuotaCell :account="account" :usage-override="usageOverride" />
    <CNProviderBalanceCell :account="account" />
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { Account, AccountUsageInfo } from '@/types'
import CNProviderQuotaCell from '../CNProviderQuotaCell.vue'
import CNProviderBalanceCell from '../CNProviderBalanceCell.vue'
import { cnQuotaCellVisible, cnBalanceCellVisible } from '../credentialsBuilder'

const props = defineProps<{ account: Account; usageOverride?: AccountUsageInfo | null }>()
const { t } = useI18n()
const quotaVisible = computed(() => cnQuotaCellVisible(props.account))
const balanceVisible = computed(() => cnBalanceCellVisible(props.account))
</script>
