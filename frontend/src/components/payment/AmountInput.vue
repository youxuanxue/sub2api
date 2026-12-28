<template>
  <div class="space-y-4">
    <!-- Quick Amount Buttons -->
    <div>
      <label
        class="mb-2 block text-sm font-medium"
        :class="
          vcSkinId === '02'
            ? 'font-mono text-xs uppercase tracking-[0.12em] text-[#0b4b52]'
            : vcSkinId === '03'
              ? 'text-xs font-semibold tracking-wide text-[#0b2254]'
              : vcSkinId === '04'
                ? 'text-sm font-semibold text-[#31255a]'
                : 'text-gray-700 dark:text-gray-300'
        "
      >
        {{ vcSkinId === '02' ? '01 // SELECT CREDIT PACK' : vcSkinId === '03' ? '§ 核定预付算力额度档位' : t('payment.quickAmounts') }}
      </label>

      <!-- 1C (04): Airy rounded-2xl lavender floating pills, NO rotated red tag -->
      <div v-if="vcSkinId === '04'" class="grid grid-cols-3 gap-3.5 pt-1">
        <button
          v-for="amt in filteredAmounts"
          :key="amt"
          type="button"
          :class="[
            'relative flex flex-col items-center justify-center rounded-2xl border px-4 py-4 text-center transition-all',
            modelValue === amt
              ? 'border-[#5b3df5] bg-gradient-to-br from-[#f3efff] to-white text-[#4326d6] shadow-[0_10px_24px_rgba(91,61,245,0.16)] ring-2 ring-[#5b3df5]/20'
              : 'border-[#e6defc] bg-white text-[#1e1836] shadow-[0_4px_14px_rgba(91,61,245,0.05)] hover:-translate-y-0.5 hover:border-[#b9a6f8]',
          ]"
          :data-testid="`quick-amount-${amt}`"
          @click="selectAmount(amt)"
        >
          <span
            v-if="quoteFor(amt).percent > 0"
            class="mb-1.5 inline-flex items-center rounded-full bg-gradient-to-r from-[#6d4aff] to-[#ec4899] px-2.5 py-0.5 text-[10px] font-semibold tracking-wide text-white shadow-sm"
            data-testid="quick-amount-bonus-badge"
          >
            {{ badgeText(amt) }}
          </span>
          <span class="text-xl font-bold tracking-tight">${{ amt }}</span>
          <span
            v-if="showSecondLine"
            :class="[
              'mt-1 block text-[11px] font-medium leading-tight',
              quoteFor(amt).percent > 0 ? 'text-[#5b3df5]' : 'text-[#7b7399]',
            ]"
            data-testid="quick-amount-credited"
          >{{ secondLine(amt) }}</span>
        </button>
      </div>

      <!-- 2C (02): 4-col compact monospace developer credit pack tiles, NO rotated red tag -->
      <div v-else-if="vcSkinId === '02'" class="grid grid-cols-2 gap-2.5 pt-1 sm:grid-cols-3 lg:grid-cols-4">
        <button
          v-for="(amt, idx) in filteredAmounts"
          :key="amt"
          type="button"
          :class="[
            'group relative flex flex-col justify-between rounded-lg border p-3 text-left transition-all',
            modelValue === amt
              ? 'border-[#00b4be] bg-[#06161d] text-white shadow-[0_6px_18px_rgba(6,22,29,0.22)]'
              : 'border-[#c5dce2] bg-white text-[#0c242c] hover:border-[#00848b] hover:bg-[#f1f9fa]',
          ]"
          :data-testid="`quick-amount-${amt}`"
          @click="selectAmount(amt)"
        >
          <div class="flex w-full items-center justify-between gap-1">
            <span
              class="font-mono text-[9px] font-semibold uppercase tracking-wider"
              :class="modelValue === amt ? 'text-cyan-300/80' : 'text-[#587982]'"
            >
              PK-{{ String(idx + 1).padStart(2, '0') }}
            </span>
            <span
              v-if="quoteFor(amt).percent > 0"
              class="rounded px-1.5 py-0.5 font-mono text-[9px] font-bold uppercase tracking-tight"
              :class="modelValue === amt ? 'bg-[#d94e14] text-white' : 'bg-[#00848b]/15 text-[#00666c]'"
              data-testid="quick-amount-bonus-badge"
            >
              {{ badgeText(amt) }}
            </span>
          </div>
          <span class="mt-2 block font-mono text-xl font-bold tabular-nums tracking-tight">${{ amt }}</span>
          <span
            v-if="showSecondLine"
            :class="[
              'mt-1 block font-mono text-[10px] leading-tight tabular-nums',
              modelValue === amt
                ? 'text-cyan-200'
                : quoteFor(amt).percent > 0
                  ? 'text-[#00747a]'
                  : 'text-[#6c858c]',
            ]"
            data-testid="quick-amount-credited"
          >{{ secondLine(amt) }}</span>
        </button>
      </div>

      <!-- 3C (03): Seamless full-grid bordered enterprise denomination matrix, gold corner seal -->
      <div v-else-if="vcSkinId === '03'" class="grid grid-cols-2 border-l border-t border-[#b9cbe8] sm:grid-cols-3 lg:grid-cols-4">
        <button
          v-for="amt in filteredAmounts"
          :key="amt"
          type="button"
          :class="[
            'relative flex flex-col items-start border-b border-r border-[#b9cbe8] px-3.5 py-3.5 text-left transition-colors',
            modelValue === amt
              ? 'bg-[#edf4ff] shadow-[inset_0_3px_0_#1d4ed8]'
              : 'bg-white hover:bg-[#f7faff]',
          ]"
          :data-testid="`quick-amount-${amt}`"
          @click="selectAmount(amt)"
        >
          <div class="flex w-full items-center justify-between gap-2">
            <span class="text-[10px] font-semibold tracking-wider text-[#5b6f94]">预付档位</span>
            <span
              v-if="quoteFor(amt).percent > 0"
              class="rounded-[3px] border border-[#f59e0b]/60 bg-[#fef3c7] px-1.5 py-0.5 text-[9px] font-bold text-[#92400e]"
              data-testid="quick-amount-bonus-badge"
            >
              {{ bonusMode === 'discount' ? `折扣 ${formatRechargeBonusNumber(quoteFor(amt).percent)}%` : `授信 +${formatRechargeBonusNumber(quoteFor(amt).percent)}%` }}
            </span>
          </div>
          <span
            class="mt-2 font-mono text-lg font-bold tabular-nums"
            :class="modelValue === amt ? 'text-[#0b2254]' : 'text-[#15294e]'"
          >
            {{ currency === 'CNY' ? '¥' : '$' }}{{ amt.toLocaleString() }}
          </span>
          <span
            v-if="showSecondLine"
            :class="[
              'mt-1 block text-[11px] leading-tight tabular-nums',
              quoteFor(amt).percent > 0 ? 'font-medium text-[#1d4ed8]' : 'text-[#64748b]',
            ]"
            data-testid="quick-amount-credited"
          >{{ secondLine(amt) }}</span>
        </button>
      </div>

      <!-- Default upstream / non-Variant-C -->
      <div v-else class="grid grid-cols-3 gap-x-4 gap-y-4 pt-2">
        <button
          v-for="amt in filteredAmounts"
          :key="amt"
          type="button"
          :class="[
            'relative rounded-lg border-2 px-3 py-3 text-center font-medium transition-colors',
            modelValue === amt
              ? 'border-primary-500 bg-primary-50 text-primary-700 dark:border-primary-400 dark:bg-primary-900/40 dark:text-primary-300'
              : quoteFor(amt).percent > 0
                ? 'border-red-200 bg-white text-gray-700 hover:border-red-300 dark:border-red-500/40 dark:bg-dark-800 dark:text-gray-200 dark:hover:border-red-400/60'
                : 'border-gray-200 bg-white text-gray-700 hover:border-gray-300 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-200 dark:hover:border-dark-500',
          ]"
          :data-testid="`quick-amount-${amt}`"
          @click="selectAmount(amt)"
        >
          <span
            v-if="quoteFor(amt).percent > 0"
            class="pointer-events-none absolute -right-2 -top-3 z-10 rotate-12"
            data-testid="quick-amount-bonus-badge"
          >
            <span
              class="relative flex items-center gap-1 whitespace-nowrap rounded bg-red-600 py-0.5 pl-1.5 pr-1 text-[11px] font-extrabold leading-tight tracking-tight text-white shadow-md ring-2 ring-white before:pointer-events-none before:absolute before:inset-[2px] before:rounded-sm before:border before:border-dotted before:border-white/70 dark:bg-red-500 dark:ring-dark-800"
            >
              <span>{{ badgeText(amt) }}</span>
              <span class="h-1 w-1 shrink-0 rounded-full bg-white"></span>
            </span>
          </span>
          <span class="block">{{ amt }}</span>
          <span
            v-if="showSecondLine"
            :class="[
              'mt-0.5 block text-[11px] font-normal leading-tight',
              quoteFor(amt).percent > 0 ? 'text-red-600 dark:text-red-300' : 'text-gray-400 dark:text-gray-500',
            ]"
            data-testid="quick-amount-credited"
          >{{ secondLine(amt) }}</span>
        </button>
      </div>
    </div>

    <!-- Custom Amount Input -->
    <div>
      <label
        class="mb-2 block text-sm font-medium"
        :class="
          vcSkinId === '02'
            ? 'font-mono text-xs uppercase tracking-[0.12em] text-[#0b4b52]'
            : vcSkinId === '03'
              ? 'text-xs font-semibold text-[#0b2254]'
              : 'text-gray-700 dark:text-gray-300'
        "
      >
        {{ vcSkinId === '02' ? 'CUSTOM AMOUNT (USD)' : vcSkinId === '03' ? '自定义申购金额' : t('payment.customAmount') }}
      </label>
      <div class="relative">
        <span
          class="absolute left-3 top-1/2 -translate-y-1/2"
          :class="vcSkinId === '02' ? 'font-mono text-sm font-bold text-[#00848b]' : vcSkinId === '03' ? 'font-mono text-sm font-bold text-[#1d4ed8]' : 'text-gray-400 dark:text-dark-500'"
        >
          {{ vcSkinId === '03' && currency === 'CNY' ? '¥' : '$' }}
        </span>
        <input
          type="text"
          inputmode="decimal"
          :value="customText"
          :placeholder="placeholderText"
          :class="[
            'input w-full py-3 pl-8 pr-4',
            vcSkinId === '04' ? 'rounded-2xl border-[#dfd6fa] bg-[#faf8ff] focus:border-[#5b3df5]' : '',
            vcSkinId === '02' ? 'rounded-lg border-[#0b3946] bg-[#06161d] font-mono text-base font-bold text-cyan-50 placeholder:text-cyan-300/40 focus:border-[#00b4be]' : '',
            vcSkinId === '03' ? 'rounded-[4px] border-[#b9cbe8] bg-[#f8fbff] font-mono font-semibold text-[#0b2254] focus:border-[#1d4ed8]' : '',
          ]"
          @input="handleInput"
        />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { RechargeBonusTier } from '@/types/payment'
import { formatRechargeBonusNumber, quoteRechargeBonus, type RechargeBonusMode } from '@/utils/rechargeBonus'
import { useVcSkinId } from '@/utils/vcSkin.tk'
import { formatPaymentAmount } from './currency'

const vcSkinId = useVcSkinId()

const props = withDefaults(defineProps<{
  amounts?: number[]
  modelValue: number | null
  min?: number
  max?: number
  bonusTiers?: RechargeBonusTier[]
  bonusMode?: RechargeBonusMode
  multiplier?: number
  currency?: string
}>(), {
  amounts: () => [10, 20, 50, 100, 200, 500, 1000, 2000, 5000],
  min: 0,
  max: 0,
  bonusTiers: () => [],
  bonusMode: 'bonus',
  multiplier: 1,
  currency: undefined,
})

const emit = defineEmits<{
  'update:modelValue': [value: number | null]
}>()

const { t } = useI18n()

const customText = ref('')

const filteredAmounts = computed(() =>
  props.amounts.filter((a) => (props.min <= 0 || a >= props.min) && (props.max <= 0 || a <= props.max))
)

const showSecondLine = computed(() => props.bonusTiers.length > 0)

function currencyDigits(): number {
  if (!props.currency) return 2
  try {
    return new Intl.NumberFormat(undefined, { style: 'currency', currency: props.currency }).resolvedOptions().maximumFractionDigits ?? 2
  } catch {
    return 2
  }
}

function quoteFor(amt: number) {
  return quoteRechargeBonus(props.bonusTiers, amt, {
    multiplier: props.multiplier,
    mode: props.bonusMode,
    currencyDigits: currencyDigits(),
  })
}

function badgeText(amt: number): string {
  const percent = formatRechargeBonusNumber(quoteFor(amt).percent)
  return props.bonusMode === 'discount' ? `${percent}% OFF` : `+${percent}%`
}

function secondLine(amt: number): string {
  const quote = quoteFor(amt)
  if (props.bonusMode === 'discount') {
    return t('payment.rechargeBonus.payShort', { amount: formatPaymentAmount(quote.payBase, props.currency) })
  }
  return t('payment.rechargeBonus.creditedShort', { amount: '$' + quote.credited.toFixed(2) })
}

const placeholderText = computed(() => {
  if (props.min > 0 && props.max > 0) return `${props.min} - ${props.max}`
  if (props.min > 0) return `≥ ${props.min}`
  if (props.max > 0) return `≤ ${props.max}`
  return t('payment.enterAmount')
})

const AMOUNT_PATTERN = /^\d*(\.\d{0,2})?$/

function selectAmount(amt: number) {
  customText.value = String(amt)
  emit('update:modelValue', amt)
}

function handleInput(e: Event) {
  const input = e.target as HTMLInputElement
  const val = input.value
  if (!AMOUNT_PATTERN.test(val)) {
    input.value = customText.value
    return
  }
  customText.value = val
  if (val === '') {
    emit('update:modelValue', null)
    return
  }
  const num = parseFloat(val)
  if (!isNaN(num) && num > 0) {
    emit('update:modelValue', num)
  } else {
    emit('update:modelValue', null)
  }
}

watch(() => props.modelValue, (v) => {
  if (v !== null && String(v) !== customText.value) {
    customText.value = String(v)
  }
}, { immediate: true })
</script>
