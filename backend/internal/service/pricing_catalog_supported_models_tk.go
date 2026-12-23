package service

import (
	"context"
	"slices"
	"strings"

	newapiconstant "github.com/QuantumNous/new-api/constant"
)

// TokenKey native catalog/menu empirical projections. These sets own display
// membership only; they do not own pricing, request legality, account mapping or
// runtime readiness. See pricing-serving-single-source-of-truth.md for the
// delivery composition and pricing-availability-source-of-truth.md for evidence
// and structurally-gone semantics.
//
// supportedCatalogModelIDsForPlatform consumes the platform-local sets. The
// public Claude surface additionally projects Kiro IDs through
// supportedClaudeCatalogModels because the public catalog has no Kiro vendor.
//
// ops/pricing/refresh-servable-allowlist.py rewrites the marker-delimited
// anthropic/openai blocks; Gemini markers remain its read-only scope baseline.
// Vertex evidence updates capability floors through modelops activation. Antigravity and Grok
// remain reviewed projections because their specialized probes are not automatic
// splice inputs. Point-in-time account, fleet and probe evidence belongs in the
// evidence ledger or Git history, not beside these load-bearing sets.

// supportedAnthropicCatalogModels — claude IDs confirmed servable.
var supportedAnthropicCatalogModels = map[string]struct{}{
	// servable-allowlist:begin anthropic
	"claude-fable-5-1":  {},
	"claude-fable-5-2":  {},
	"claude-fable-5":    {},
	"claude-haiku-4-5":  {},
	"claude-opus-4-1":   {},
	"claude-opus-4-5":   {},
	"claude-opus-4-6":   {},
	"claude-opus-4-7":   {},
	"claude-opus-4-8":   {},
	"claude-opus-5-6":   {},
	"claude-sonnet-4-5": {},
	"claude-sonnet-4-6": {},
	"claude-sonnet-5":   {},
	"claude-sonnet-5-6": {},
	// servable-allowlist:end anthropic
}

var supportedClaudeCatalogModels = func() map[string]struct{} {
	out := make(map[string]struct{}, len(supportedAnthropicCatalogModels)+len(supportedKiroCatalogModels))
	for id := range supportedAnthropicCatalogModels {
		out[id] = struct{}{}
	}
	for id := range supportedKiroCatalogModels {
		if strings.HasPrefix(id, "claude-") {
			out[id] = struct{}{}
		}
	}
	return out
}()

// supportedOpenAICatalogModels — gpt IDs confirmed servable.
var supportedOpenAICatalogModels = map[string]struct{}{
	// gpt-5.3-codex-spark is structurally gone: ChatGPT OAuth rejects it and
	// api.openai.com does not list it. Historical billing stays; the account
	// floor must not whitelist it. See servable-reprobe-ledger.json.
	// servable-allowlist:begin openai
	"codex-auto-review": {},
	// gpt-5.4 / gpt-5.4-mini / gpt-5.2 are retired client-facing ids: OAuth
	// remaps them for access, but public /pricing and menus must not advertise
	// them (upstream Codex entitlement dropped 5.2; 5.4 → terra/luna).
	"gpt-5.5":       {},
	"gpt-5.6":       {},
	"gpt-5.6-luna":  {},
	"gpt-5.6-sol":   {},
	"gpt-5.6-terra": {},
	// Bare gpt-6 is a public floor/billing alias → gpt-6-astra (not a catalog row).
	"gpt-6-astra": {},
	"gpt-6-luna":  {},
	"gpt-6-sol":   {},
	// GPT-6 Terra: public catalog owner; OAuth floor remaps wire traffic onto
	// gpt-6.1-terra (see tkOpenAIWireRemapAliases). gpt-6.1-terra is identity.
	"gpt-6-terra":   {},
	"gpt-6.1-sol":   {},
	"gpt-6.1-terra": {},
	// GPT-6.2 Sol/Astra: prod OAuth Codex + api.openai.com /v1/models evidence
	// 2026-11-18; self-mapped floor + public catalog owners.
	"gpt-6.2-astra": {},
	"gpt-6.2-sol":   {},
	"gpt-6.3-astra": {},
	// GPT Image 2 remains the default Images model id and an official OpenAI
	// SKU; keep identity so floor-applied OAuth accounts do not lose it when
	// empty-mapping fail-open is replaced by the compiled floor.
	"gpt-image-2": {},
	// GPT Image 2.5: edge OpenAI OAuth Codex image_generation verified
	// servable_image_generated 2026-09-17 (us4 gpt-34) for flare + sunburst.
	"gpt-image-2.5-flare":    {},
	"gpt-image-2.5-sunburst": {},
	// GPT Image 2.6: prod OpenAI OAuth native Codex Images returned images for
	// flare + sunburst on 2026-11-05. The backend does not report a model and
	// its output matches gpt-image-2 (complexity/svg/gif are not honored); the
	// product decision is to list 2.6 at official API pricing anyway.
	"gpt-image-2.6-flare":    {},
	"gpt-image-2.6-sunburst": {},
	// servable-allowlist:end openai
}

// supportedOpenAIAinzyRelayCatalogModels is the compiled mapping floor for the
// api.ainzy.net/v1 relay scope. It is separate from native OpenAI membership.
var supportedOpenAIAinzyRelayCatalogModels = map[string]struct{}{
	"gpt-5.5":       {},
	"gpt-5.6-luna":  {},
	"gpt-5.6-sol":   {},
	"gpt-5.6-terra": {},
}

// CloudWise relay model families: openai_cloudwise_relay_tk.go (openAICloudwiseRelayAllowedModelPrefixes).

// supportedGeminiCatalogModels is the native Gemini catalog projection.
// Public Google rows additionally consume the Vertex capability-floor union.
// An empty set preserves the existing passthrough/canonical fallback.
var supportedGeminiCatalogModels = map[string]struct{}{
	// servable-allowlist:begin gemini
	"gemini-3-flash": {},
	// 2026-11-16: gemini-3-flash-preview withdrawn — literal upstream 404; use gemini-3-flash.
	// 2026-10-23 退役：3.6-flash 仅剩账号 74（newapi/ch41）单账号支撑，
	// 容量不足以保证体验；AG 侧裸名 last_seen_ok_at 恒为 NULL（从未成功）、
	// -tiered 自 10-09 起 404。3.5-flash-lite 的唯一上游就是 3.6-flash，
	// 30 天内仅 3 次且全走已死的 -tiered，随之退役。
	// 2026-11-16 退役：gemini-3.7-flash / gemini-3-pro-image / veo-3.1-generate-001
	// 已从公开目录撤下。证据：AG Ultra 无 3.7 wire；Gemini Web Pro 网关
	// Unsupported model；Google-Vertex(group 16) 全号 billing 403 且不可调度。
	// 结算价目保留，不进 servable allowlist。
	"gemini-3.8-flash":     {},
	"gemini-embedding-001": {},
	// servable-allowlist:end gemini
}

// supportedAntigravityCatalogModels is the reviewed Antigravity client/wire
// projection. It is maintained from the specialized Antigravity evidence path;
// an empty set preserves the existing passthrough/canonical fallback.
var supportedAntigravityCatalogModels = map[string]struct{}{
	// servable-allowlist:begin antigravity
	"gemini-3-flash":         {},
	"gemini-3.1-flash-image": {},
	// 2026-11-16: gemini-3-flash-preview / gemini-3.1-flash-image-preview withdrawn —
	// literal upstream 404 on Ultra; were remap-only aliases.
	// gemini-3.7-flash: retired from the Antigravity surface 2026-10-23. Upstream
	// replaced it with 3.8 and no longer serves any 3.7 tier wire. Evidence, all
	// from live prod:
	//   - probing -high / -medium / -low on /v1internal:streamGenerateContent
	//     returns Google's own 404 body, {"error":{"code":404,"message":
	//     "Requested entity was not found.","status":"NOT_FOUND"}} -- not a TK
	//     wrapper, and all three tiers agree;
	//   - gemini-3.8-flash-high returns 200 on the same account, endpoint and
	//     request shape, which rules out auth, account state and payload;
	//   - no 3.7 row remains in model_availability with status=ok for
	//     antigravity; the newest ok row is gemini-3.8-flash-high (10-23);
	//   - the last successful 3.7 call was 2026-10-13 04:36 (44819 that day,
	//     50402 the day before), and 3.8 picked up the traffic from 10-14.
	// The 429 "No available accounts" that clients saw is downstream of this:
	// each 404 pinned a model-level cooldown (reason
	// antigravity_404_model_unavailable), which emptied the schedulable pool.
	// Probe while those cooldowns are live and you only see the empty pool, so
	// the upstream 404 is visible only after they expire.
	//
	// Antigravity only. gemini-3.7-flash left both AG and Gemini public catalogs
	// on 2026-11-16 (Vertex pool unschedulable; AG Ultra has no 3.7 wires).
	"gemini-3.8-flash": {},
	// gemini-4-argon: published 2026-10-30 after the per-account split that the
	// previous note was waiting on was finally explained. Upstream ships TWO
	// catalog tiers to Antigravity OAuth accounts, and the split is in the
	// catalog itself, not in quota or request shape. Evidence, all live prod,
	// fetchAvailableModels on each of the 17 active accounts:
	//
	//   - 6 accounts (233/244/268/291/292/294) advertise 26 models including
	//     gemini-4-argon-{high,medium,low};
	//   - 11 accounts (228/229/231/232/247/249/250/271/272/275/293) advertise 20
	//     models, where argon appears as the literal id
	//     "gemini-4-argon-disabled";
	//   - direct v1internal:generateContent on the daily endpoint returns 200 for
	//     gemini-4-argon-high on all 6 advertised accounts, and Google's own 404
	//     "Requested entity was not found." on the other 11 -- while
	//     gemini-3.8-flash-high returns 200 on both tiers, which rules out auth,
	//     account state, plan_type (all Pro) and payload.
	//
	// So the earlier 404-vs-429 confusion was two unrelated facts stacked: the
	// 404s came from accounts that genuinely lack the model, and the 429s came
	// from the free quota pool on accounts that have it. Publication is therefore
	// correct, but the mapping floor must reach only the advertising accounts --
	// activation is targeted (modelops activate --account-ids), not platform-wide.
	// Re-check the tier with fetchAvailableModels before widening that set; an
	// account moving tiers changes its answer without any TK change.
	//
	// Paid plans serve from the daily endpoint (resolveAntigravityForwardBaseURL);
	// probing prod returns 429 for every model, including ones that serve, so a
	// prod-endpoint 429 is not quota evidence.
	//
	// Do not re-derive any of this from model_availability alone. That row reads
	// unreachable / rate_limited with a stale last_seen_ok_at while the model
	// serves, because classifyFailureKind keeps the last classified failure and
	// 429s dominate by volume. Reading it as the whole story is what produced the
	// two earlier wrong notes in this spot.
	"gemini-4-argon": {},
	// gemini-4-carbon: same Antigravity wire shape as Argon. 2026-11-12
	// fetchAvailableModels on 15 schedulable OAuth accounts: 233/244/292/529
	// advertise low/medium/high; 268/291/294 advertise Argon wires but
	// gemini-4-carbon-disabled; the rest are disabled, and 275 omits Carbon.
	// Bare name maps to -medium. Activation stays targeted to advertising
	// accounts. Native Gemini catalog stays off.
	"gemini-4-carbon": {},
	// gemini-4-hydrogen: 2026-11-13 direct daily-cloudcode fetchAvailableModels
	// plus generateContent on schedulable Antigravity OAuth accounts.
	// 233/244/292/529 (Ultra) and 268/291/294 (Pro) advertise
	// low/medium/high/xhigh and gemini-4-hydrogen-high returns 200.
	// 245/247/248/249/271/528 advertise only gemini-4-hydrogen-disabled and
	// generateContent returns 404. 527 is disabled plus 403 verify-account.
	// 275's prod-endpoint catalog omits Hydrogen; its 429 is not capability
	// evidence. Bare name maps to -medium even though the official thinking
	// default is high, because the four tiers share one token price.
	// Tier wires, including xhigh, stay off this public list. Native Gemini
	// catalog stays off. Do not apply the floor to the disabled accounts.
	"gemini-4-hydrogen": {},
	// gemini-4-neon: 2026-11-20 fetchAvailableModels on schedulable Antigravity
	// OAuth accounts 233/244/291/292/294/529 advertise low/medium/high/xhigh;
	// temp-mapping account_test generateContent on 233 gemini-4-neon-high
	// returned 200/"OK". 275 omits Neon (argon-disabled catalog). Bare name
	// maps to -medium; official thinking default is high; four tiers share
	// one token price. Tier wires stay off this public list. Native Gemini
	// catalog stays off. Do not apply the floor to non-advertising accounts.
	"gemini-4-neon": {},
	// gemini-helium: 2026-12-19 sync-upstream on schedulable Antigravity OAuth
	// accounts 245/275/655 advertises gemini-helium-{low,medium,high,xhigh} and
	// tiered-{high,xhigh} (1M context, 262K max output). Bare name maps to
	// -medium; four tiers share one Standard token price ($1.50/$7.50/$0.075).
	// Tier wires stay off this public list. Native Gemini catalog stays off.
	"gemini-helium": {},
	// Nano Banana 2 is Flash; Pro aliases belong to Gemini Web.
	"nano-2":        {},
	"nano-banana-2": {},
	// servable-allowlist:end antigravity
}

// supportedGrokCatalogModels is the reviewed native Grok catalog/menu
// projection. Grok accounts may have empty model_mapping, so this set supplies
// the platform-local menu owner. It is not rewritten by the automatic refresh;
// public membership still requires CatalogPolicy and structurally-gone review.
var supportedGrokCatalogModels = map[string]struct{}{
	// servable-allowlist:begin grok
	// Operator 2026-11-21: grok oauth text-only surface — identity IDs only.
	// Account mapping floor adds same-name xai/ and grok/ prefixes; media /
	// 4.20 / build / code-fast / -latest stay priced for settlement but off
	// public allowlist + account mapping.
	"grok-4.3": {},
	"grok-4.5": {},
	"grok-4.6": {},
	"grok-4.7": {},
	// servable-allowlist:end grok
}

// isPublicCatalogModelSupported reports whether a catalog row is kept in the
// public /pricing response. Native platform rows are gated by the empirical
// allowlists above; curated newapi long-tail rows use tk_served_models.json
// display=true; unknown vendors are hidden until a universal platform mapping
// exists. Vendor → platform classification reuses inferPlatformFromVendor so
// azure_openai and vertex_ai-style provider strings map consistently with the
// availability decoration path.
func isPublicCatalogModelSupported(vendor, modelID string) bool {
	if !isCatalogModelRecommended(modelID) {
		return false
	}
	// Fifth-platform newapi long-tail: only manifest-listed models may appear on
	// /pricing when their manifest display bit is true. Unlisted newapi long-tail
	// residue is excluded from BuildPublicCatalog overlay fill and from
	// IsModelPriced membership; hidden-but-listed rows may remain priced and
	// explicitly servable, but are not advertised.
	if isNewAPILongTailCatalogVendor(vendor) {
		return isTkCuratedNewAPICatalogRowDisplayed(vendor, modelID)
	}
	switch inferPlatformFromVendor(vendor) {
	case PlatformAnthropic:
		_, ok := supportedClaudeCatalogModels[modelID]
		return ok
	case PlatformOpenAI:
		_, ok := supportedOpenAICatalogModels[modelID]
		return ok
	case PlatformGemini:
		// Empty set => not yet probed => passthrough (no regression). Once the
		// refresh tool populates it, the gate activates like claude/gpt.
		if len(supportedGeminiCatalogModels) == 0 {
			return true
		}
		_, ok := supportedGeminiCatalogModels[modelID]
		return ok || slices.Contains(vertexModelDisplayIDs(), modelID)
	case PlatformAntigravity:
		// Empty set => not yet probed => passthrough (no regression). Populated
		// here from empirical probes (Gemini + PR #1265 live Claude subset;
		// gpt-oss remains off antigravity).
		if len(supportedAntigravityCatalogModels) == 0 {
			return true
		}
		_, ok := supportedAntigravityCatalogModels[modelID]
		return ok
	case PlatformGrok:
		// Reached only because inferPlatformFromVendor maps the "xai" vendor to
		// grok. Empty set => passthrough (no regression). Populated with the
		// priced grok overlay set so public /pricing and the per-user menu gate
		// on the same source.
		if len(supportedGrokCatalogModels) == 0 {
			return true
		}
		_, ok := supportedGrokCatalogModels[modelID]
		return ok
	default:
		return false
	}
}

// FilterPublicCatalogToServable returns a shallow copy of resp with the
// native rows narrowed to their empirically-servable allowlists and the newapi
// long-tail rows narrowed to display=true in tk_served_models.json. Unknown
// vendors are hidden until a universal platform mapping exists.
//
// This is the PRESENTATION-layer filter for GET /api/v1/public/pricing ONLY.
// It deliberately does NOT live inside BuildPublicCatalog / buildCatalogFromBytes,
// because that shared parse also backs IsModelPriced (billing-capability +
// gateway /v1/models filtering) and the Your-Menu metadata join — those need
// the full priced set, not the curated display set. Conflating "priced" with
// "servable display" would silently drop gateway-advertised models and break
// IsModelPriced's contract.
//
// nil-safe: a nil resp returns nil; rows are filtered in place into a new
// slice so the caller's cached BuildPublicCatalog pointer is never mutated.
func FilterPublicCatalogToServable(resp *PublicCatalogResponse) *PublicCatalogResponse {
	if resp == nil {
		return nil
	}
	out := *resp // shallow copy: Object/UpdatedAt carried, Data replaced
	filtered := make([]PublicCatalogModel, 0, len(resp.Data))
	for _, m := range resp.Data {
		// m is a by-value copy of the row — re-tagging its vendor here is
		// presentation-only and never mutates the caller's cached BuildPublicCatalog.
		m.Vendor = presentationVendorForServable(m.ModelID, m.Vendor)
		// Public embeddings follow the reviewed NewAPI manifest selection.
		// Native capability floors and retained settlement rows do not expand it.
		if m.Pricing.BillingMode == "embedding" &&
			(!isNewAPILongTailCatalogVendor(m.Vendor) || !isTkCuratedNewAPIModelDisplayed(m.ModelID)) {
			continue
		}
		if isPublicCatalogModelSupported(m.Vendor, m.ModelID) {
			filtered = append(filtered, m)
		}
	}
	out.Data = filtered
	return &out
}

// presentationVendorForServable attributes Google rows exclusively served by
// Antigravity to that vendor. Native Gemini or Vertex membership preserves the
// original vendor. The caller copies rows, so billing metadata is untouched.
func presentationVendorForServable(modelID, vendor string) string {
	if _, ag := supportedAntigravityCatalogModels[modelID]; !ag {
		return vendor
	}
	if _, gem := supportedGeminiCatalogModels[modelID]; gem {
		return vendor
	}
	if slices.Contains(vertexModelDisplayIDs(), modelID) {
		return vendor
	}
	if inferPlatformFromVendor(vendor) == PlatformGemini {
		return PlatformAntigravity
	}
	return vendor
}

// supportedCatalogModelIDsForPlatform returns the empirically-servable model
// IDs for a platform, or nil for platforms whose empirical set is empty
// (unprobed) or absent (newapi, …). Used by the Your-Menu unrestricted-account
// fallback so that surface advertises the same servable set as the public
// catalog. The returned slice is freshly built each call (callers may sort).
//
// anthropic/openai/gemini/antigravity/kiro/grok have curated sets. Antigravity
// account-mapped menus still use credentials.model_mapping, but the gateway
// /antigravity/models and admin selector both consume the curated set through
// tkServableCandidateIDs/servableIDs, so a probed-but-unpriced id cannot leak
// into client-visible defaults.
func supportedCatalogModelIDsForPlatform(platform string) []string {
	var src map[string]struct{}
	switch platform {
	case PlatformAnthropic:
		src = supportedAnthropicCatalogModels
	case PlatformOpenAI:
		src = supportedOpenAICatalogModels
	case PlatformGemini:
		// Empty (unprobed) => nil so the caller keeps the canonical fallback;
		// a populated set advertises only the empirically-servable gemini IDs.
		if len(supportedGeminiCatalogModels) == 0 {
			return nil
		}
		src = supportedGeminiCatalogModels
	case PlatformAntigravity:
		if len(supportedAntigravityCatalogModels) == 0 {
			return nil
		}
		src = supportedAntigravityCatalogModels
	case PlatformGrok:
		// Grok is a native OAuth platform with no canonical DefaultModels list;
		// its served set IS its priced overlay set. Empty => nil so the caller
		// keeps its no-canonical fallback.
		if len(supportedGrokCatalogModels) == 0 {
			return nil
		}
		src = supportedGrokCatalogModels
	case PlatformKiro:
		src = supportedKiroCatalogModels
	default:
		return nil
	}
	out := make([]string, 0, len(src))
	for id := range src {
		out = append(out, id)
	}
	return out
}

// VertexNewAPIChannelServableModelIDs returns TokenKey's empirically verified
// Gemini/Vertex wire IDs for newapi channel_type 41 (Vertex SA bridge). Admin
// UIs use this as the preset model_mapping list — delegated to
// AccountModelMappingPresetIDs (single SSOT).
func VertexNewAPIChannelServableModelIDs() []string {
	return AccountModelMappingPresetIDs(context.Background(), PlatformNewAPI, newapiconstant.ChannelTypeVertexAi, nil)
}
