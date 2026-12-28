<template>
  <div
    data-tk="quickstart-harness-recipes"
    class="rounded-xl border border-gray-200 bg-gray-50/70 p-4 dark:border-dark-700 dark:bg-dark-800/40"
  >
    <div class="flex flex-col gap-1 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
          {{ t('quickstart.harnessRecipes.heading') }}
        </h3>
        <p class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('quickstart.harnessRecipes.subtitle', { client: clientName }) }}
        </p>
      </div>
      <span
        class="inline-flex w-fit items-center rounded-full bg-primary-50 px-2.5 py-0.5 text-[11px] font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
      >
        {{ t('quickstart.harnessRecipes.observatorySlotBadge') }}
      </span>
    </div>

    <div class="mt-3 grid grid-cols-1 gap-3 md:grid-cols-3">
      <article
        v-for="recipe in recipes"
        :key="recipe.id"
        :data-tk="`harness-recipe-${recipe.tier}`"
        :class="[
          'flex flex-col justify-between rounded-xl border bg-white p-3.5 transition-all dark:bg-dark-900',
          activeRecipeId === recipe.id
            ? 'border-primary-500 ring-1 ring-primary-500/40 dark:border-primary-400'
            : 'border-gray-200 hover:border-gray-300 dark:border-dark-600 dark:hover:border-dark-500'
        ]"
      >
        <div class="space-y-2.5">
          <div class="flex items-start justify-between gap-2">
            <div class="flex items-center gap-1.5">
              <span class="text-base leading-none" aria-hidden="true">{{ recipe.icon }}</span>
              <span class="text-sm font-semibold text-gray-900 dark:text-white">
                {{ t(recipe.titleKey) }}
              </span>
            </div>
            <span
              v-if="recipe.benchmark.status === 'verified'"
              class="shrink-0 rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-semibold text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300"
            >
              {{ t('quickstart.harnessRecipes.verifiedBadge') }}
            </span>
            <span
              v-else
              class="shrink-0 rounded-full bg-amber-50 px-2 py-0.5 text-[10px] font-medium text-amber-700 dark:bg-amber-900/30 dark:text-amber-300"
            >
              {{ t('quickstart.harnessRecipes.pendingEvalBadge') }}
            </span>
          </div>

          <p class="text-xs leading-5 text-gray-500 dark:text-gray-400">
            {{ t(recipe.subtitleKey) }}
          </p>

          <div class="rounded-lg bg-gray-50 px-2.5 py-2 dark:bg-dark-800">
            <div class="text-[10px] font-medium uppercase tracking-wide text-gray-400 dark:text-gray-500">
              {{ t('quickstart.harnessRecipes.recommendedModelLabel') }}
            </div>
            <div class="mt-0.5 flex items-center justify-between gap-2">
              <code class="truncate text-xs font-semibold text-gray-900 dark:text-gray-100">
                {{ recipe.recommendedModel }}
              </code>
              <button
                type="button"
                class="shrink-0 text-[11px] font-medium text-primary-600 hover:text-primary-700 dark:text-primary-400"
                @click="copyModel(recipe.recommendedModel)"
              >
                {{ copiedModel === recipe.recommendedModel ? t('common.copied') : t('common.copy') }}
              </button>
            </div>
          </div>

          <!-- Typed 3-metric benchmark slot for Model Observatory drop-in -->
          <dl class="grid grid-cols-3 gap-1.5 rounded-lg border border-dashed border-gray-200 p-2 text-center dark:border-dark-700">
            <div>
              <dt class="text-[10px] text-gray-400 dark:text-gray-500">Pass@1</dt>
              <dd class="mt-0.5 text-xs font-semibold tabular-nums text-gray-800 dark:text-gray-200">
                {{ formatPercent(recipe.benchmark.passAt1Pct) }}
              </dd>
            </div>
            <div>
              <dt class="text-[10px] text-gray-400 dark:text-gray-500">{{ t('quickstart.harnessRecipes.avgCostMetric') }}</dt>
              <dd class="mt-0.5 text-xs font-semibold tabular-nums text-gray-800 dark:text-gray-200">
                {{ formatUsd(recipe.benchmark.avgTaskCostUsd) }}
              </dd>
            </div>
            <div>
              <dt class="text-[10px] text-gray-400 dark:text-gray-500">{{ t('quickstart.harnessRecipes.loopRateMetric') }}</dt>
              <dd class="mt-0.5 text-xs font-semibold tabular-nums text-gray-800 dark:text-gray-200">
                {{ formatPercent(recipe.benchmark.loopRatePct) }}
              </dd>
            </div>
          </dl>

          <div class="flex flex-wrap gap-1">
            <span
              v-for="badgeKey in recipe.featureBadgeKeys"
              :key="badgeKey"
              class="inline-flex items-center rounded bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-600 dark:bg-dark-800 dark:text-gray-300"
            >
              {{ t(badgeKey) }}
            </span>
          </div>
        </div>

        <div class="mt-3 pt-2.5 border-t border-gray-100 dark:border-dark-800">
          <button
            type="button"
            :data-tk="`apply-harness-recipe-${recipe.tier}`"
            :class="[
              'w-full rounded-lg px-3 py-1.5 text-xs font-medium transition-colors',
              activeRecipeId === recipe.id
                ? 'bg-primary-600 text-white'
                : 'bg-gray-100 text-gray-800 hover:bg-primary-50 hover:text-primary-700 dark:bg-dark-800 dark:text-gray-200 dark:hover:bg-primary-900/30 dark:hover:text-primary-300'
            ]"
            @click="emit('apply', recipe)"
          >
            {{
              activeRecipeId === recipe.id
                ? t('quickstart.harnessRecipes.appliedButton')
                : t('quickstart.harnessRecipes.applyButton')
            }}
          </button>
        </div>
      </article>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  getHarnessRecipesForClient,
  type HarnessRecipeBenchmarkSlot,
  type HarnessRecipeCard,
  type HarnessRecipeTier,
} from '@/constants/harnessRecipes.tk'

const props = defineProps<{
  clientId: string
  clientName: string
  activeRecipeId?: string | null
  benchmarkOverrides?: Partial<Record<HarnessRecipeTier, HarnessRecipeBenchmarkSlot>>
}>()

const emit = defineEmits<{
  apply: [recipe: HarnessRecipeCard]
}>()

const { t } = useI18n()
const copiedModel = ref<string | null>(null)

const recipes = computed(() =>
  getHarnessRecipesForClient(props.clientId, props.benchmarkOverrides),
)

function formatPercent(val: number | null): string {
  if (val == null || Number.isNaN(val)) return '—'
  return `${val.toFixed(1)}%`
}

function formatUsd(val: number | null): string {
  if (val == null || Number.isNaN(val)) return '—'
  return `$${val.toFixed(2)}`
}

async function copyModel(model: string) {
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(model)
    }
    copiedModel.value = model
    setTimeout(() => {
      if (copiedModel.value === model) copiedModel.value = null
    }, 1500)
  } catch {
    // Ignore clipboard rejection in restricted browser contexts.
  }
}
</script>
