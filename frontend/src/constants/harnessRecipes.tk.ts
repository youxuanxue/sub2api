// TokenKey Quickstart Three-Tier Harness Recipes SSOT & Benchmark Slot Contract.
//
// Designed for seamless drop-in ingestion of real 4x6 Harness x Model benchmark results
// from the Model Observatory evaluation pipeline (pass@1, avg task cost, loop rate)
// without rewriting any Quickstart UI components.

export type HarnessRecipeTier = 'eco_safe' | 'flagship' | 'cn_compliant'

export type HarnessBenchmarkStatus = 'pending_eval' | 'verified'

export interface HarnessRecipeBenchmarkSlot {
  /** 'pending_eval' renders a live-eval-in-progress placeholder; 'verified' renders real numbers. */
  status: HarnessBenchmarkStatus
  /** Verified Pass@1 success rate percentage (0-100), null while pending_eval. */
  passAt1Pct: number | null
  /** Verified average cost per completed coding task in USD, null while pending_eval. */
  avgTaskCostUsd: number | null
  /** Verified tool-call loop / stall rate percentage (0-100), null while pending_eval. */
  loopRatePct: number | null
  /** Optional evaluation batch identifier, e.g. 'obs-2026-12-harness-v1'. */
  evalBatchTag: string | null
  /** ISO date string of last benchmark verification, null while pending_eval. */
  updatedAt: string | null
}

export interface HarnessRecipeCard {
  id: string
  tier: HarnessRecipeTier
  icon: string
  titleKey: string
  subtitleKey: string
  recommendedModel: string
  fallbackModel?: string
  /** Optional Autopilot virtual route hint shown on the card. */
  autopilotMode?: 'auto-code' | 'auto-quality' | 'auto-eco'
  /** Whether this recipe recommends enabling Enterprise Tool-Call DLP on the API key. */
  recommendsToolDLP?: boolean
  /** i18n keys for compact gateway capability badges on the card. */
  featureBadgeKeys: string[]
  benchmark: HarnessRecipeBenchmarkSlot
}

const PENDING_BENCHMARK_SLOT: HarnessRecipeBenchmarkSlot = {
  status: 'pending_eval',
  passAt1Pct: null,
  avgTaskCostUsd: null,
  loopRatePct: null,
  evalBatchTag: null,
  updatedAt: null,
}

interface ClientRecipeModelOverrides {
  ecoModel: string
  flagshipModel: string
  cnCompliantModel: string
  cnFallbackModel?: string
}

const CLIENT_MODEL_OVERRIDES: Record<string, ClientRecipeModelOverrides> = {
  'claude-code': {
    ecoModel: 'tokenkey/auto-code',
    flagshipModel: 'claude-opus-4-6',
    cnCompliantModel: 'deepseek-v4.1-flash-1214',
    cnFallbackModel: 'qwen4-max',
  },
  'codex-cli': {
    ecoModel: 'tokenkey/auto-code',
    flagshipModel: 'gpt-5.4',
    cnCompliantModel: 'deepseek-v4.1-flash-1214',
    cnFallbackModel: 'qwen4-max',
  },
  'qwen-code': {
    ecoModel: 'tokenkey/auto-code',
    flagshipModel: 'qwen4-max',
    cnCompliantModel: 'qwen4-max',
    cnFallbackModel: 'deepseek-v4.1-flash-1214',
  },
  'gemini-cli': {
    ecoModel: 'gemini-3-flash-preview',
    flagshipModel: 'gemini-3.1-pro-preview',
    cnCompliantModel: 'deepseek-v4.1-flash-1214',
  },
  opencode: {
    ecoModel: 'tokenkey/auto-code',
    flagshipModel: 'claude-sonnet-4-6',
    cnCompliantModel: 'deepseek-v4.1-flash-1214',
    cnFallbackModel: 'qwen4-max',
  },
  cline: {
    ecoModel: 'tokenkey/auto-code',
    flagshipModel: 'claude-sonnet-4-6',
    cnCompliantModel: 'deepseek-v4.1-flash-1214',
    cnFallbackModel: 'qwen4-max',
  },
}

const DEFAULT_MODEL_OVERRIDES: ClientRecipeModelOverrides = {
  ecoModel: 'tokenkey/auto-code',
  flagshipModel: 'claude-sonnet-4-6',
  cnCompliantModel: 'deepseek-v4.1-flash-1214',
  cnFallbackModel: 'qwen4-max',
}

/**
 * Returns the 3 standardized Meta-Harness recipes tailored to a Quickstart client ID.
 * Benchmark slots remain strongly typed and ready for Model Observatory ingestion.
 */
export function getHarnessRecipesForClient(
  clientId: string,
  benchmarkOverrides?: Partial<Record<HarnessRecipeTier, HarnessRecipeBenchmarkSlot>>,
): HarnessRecipeCard[] {
  const models = CLIENT_MODEL_OVERRIDES[clientId] ?? DEFAULT_MODEL_OVERRIDES
  return [
    {
      id: `${clientId || 'default'}-eco-safe`,
      tier: 'eco_safe',
      icon: '⚡',
      titleKey: 'quickstart.harnessRecipes.ecoSafeTitle',
      subtitleKey: 'quickstart.harnessRecipes.ecoSafeDesc',
      recommendedModel: models.ecoModel,
      autopilotMode: 'auto-code',
      featureBadgeKeys: [
        'quickstart.harnessRecipes.badgeCacheAligned',
        'quickstart.harnessRecipes.badgeAutoRescue',
      ],
      benchmark: benchmarkOverrides?.eco_safe ?? { ...PENDING_BENCHMARK_SLOT },
    },
    {
      id: `${clientId || 'default'}-flagship`,
      tier: 'flagship',
      icon: '🏆',
      titleKey: 'quickstart.harnessRecipes.flagshipTitle',
      subtitleKey: 'quickstart.harnessRecipes.flagshipDesc',
      recommendedModel: models.flagshipModel,
      autopilotMode: 'auto-quality',
      featureBadgeKeys: [
        'quickstart.harnessRecipes.badgeTopPassAt1',
        'quickstart.harnessRecipes.badgeZeroMarkup',
      ],
      benchmark: benchmarkOverrides?.flagship ?? { ...PENDING_BENCHMARK_SLOT },
    },
    {
      id: `${clientId || 'default'}-cn-compliant`,
      tier: 'cn_compliant',
      icon: '🛡',
      titleKey: 'quickstart.harnessRecipes.cnCompliantTitle',
      subtitleKey: 'quickstart.harnessRecipes.cnCompliantDesc',
      recommendedModel: models.cnCompliantModel,
      fallbackModel: models.cnFallbackModel,
      recommendsToolDLP: true,
      featureBadgeKeys: [
        'quickstart.harnessRecipes.badgeDomesticData',
        'quickstart.harnessRecipes.badgeToolDlp',
      ],
      benchmark: benchmarkOverrides?.cn_compliant ?? { ...PENDING_BENCHMARK_SLOT },
    },
  ]
}
