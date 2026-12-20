package domain

import (
	"sort"
	"strings"
)

// Status constants
const (
	StatusActive   = "active"
	StatusDisabled = "disabled"
	StatusError    = "error"
	StatusUnused   = "unused"
	StatusUsed     = "used"
	StatusExpired  = "expired"
)

// Role constants
const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

// Platform constants
const (
	PlatformAnthropic   = "anthropic"
	PlatformOpenAI      = "openai"
	PlatformGemini      = "gemini"
	PlatformAntigravity = "antigravity"
	PlatformNewAPI      = "newapi"
	// PlatformKiro is the sixth platform: AWS Kiro / CodeWhisperer subscriptions
	// relayed via the vendored protocol layer in internal/integration/kiro.
	// Kiro speaks the CodeWhisperer EventStream protocol (not OpenAI-compatible),
	// so it is exposed through the native Anthropic /v1/messages path and schedules
	// in its own isolated pool — it is intentionally NOT an OpenAI-compat member.
	PlatformKiro = "kiro"
	// PlatformGrok is the seventh platform: xAI / Grok (SuperGrok Heavy) OAuth
	// subscriptions relayed to api.x.ai/v1. Unlike Kiro, xAI speaks the
	// OpenAI-compatible wire protocol, so grok is an OpenAI-compat pool member and
	// reuses the OpenAI-compat routing/scheduling/forward path — it differs from
	// the openai (Codex) platform only in its OAuth refresh endpoint and base URL.
	PlatformGrok = "grok"
	// 国产 OpenAI 兼容供应商（经 OpenAI 网关转发，按 Chat Completions 协议）。
	PlatformKimi     = "kimi"     // Kimi (月之暗面 / Moonshot)
	PlatformZhipu    = "zhipu"    // 智谱 GLM (bigmodel)
	PlatformDeepseek = "deepseek" // DeepSeek
	PlatformMiniMax  = "minimax"  // MiniMax (M 系列)
	PlatformTypeSafe = "typesafe" // TypeSafe AI System One (Jev)
	// PlatformOpenCodeGo 是 OpenCode 平台（账号类型 Zen 按量 / Go 订阅）。
	// 值保持 opencode_go 以兼容已落库的账号、分组、配额与 Composite 路由。
	PlatformOpenCodeGo = "opencode_go"
	// PlatformCommandCode 是 Command Code Provider API（多模型聚合，积分计费，
	// 订阅套餐另有 5 小时 / 每周滚动窗口）。
	PlatformCommandCode = "command_code"
	// PlatformCline 是 Cline API（多模型聚合，OpenAI 兼容 Chat Completions；按量积分计费，
	// 另有 ClinePass 订阅）。
	PlatformCline = "cline"
	// PlatformOllamaCloud 是 Ollama Cloud 订阅制聚合上游（多协议 API Key 网关）。
	PlatformOllamaCloud = "ollama_cloud"
	PlatformComposite   = "composite"
)

// Account mode constants 区分国产供应商的「按量付费（余额）」与「Coding Plan」两种接入方式。
// 存储于 credentials["account_mode"]，决定 base_url 预设与额度监控方式。
// ollama_cloud 的两代额度语义同存于此键：legacy 是 5h/7d 滚动窗口（与 Go 订阅同类，
// 受阈值停调保护）；credits 是 2026-08-31 新定价后的月度美元信用池（无滚动窗口，
// 用完不硬停，不走阈值停调）。
const (
	AccountModePayG   = "payg"   // 按量付费：消耗余额，做余额检测冷却
	AccountModeCoding = "coding" // Coding Plan：滚动用量窗口冷却（5h / weekly）
	AccountModeZen    = "zen"    // OpenCode Zen：按量付费，https://opencode.ai/zen/v1
	AccountModeGo     = "go"     // OpenCode Go：订阅额度窗口，https://opencode.ai/zen/go/v1

	AccountModeOllamaLegacy  = "ollama_legacy"  // Ollama Cloud legacy：5h / 7d 滚动窗口
	AccountModeOllamaCredits = "ollama_credits" // Ollama Cloud 月度美元信用池
)

// API protocol constants 国产供应商的上游 API 协议维度。存储于
// credentials["api_protocol"]，与 account_mode 正交：协议决定转发端点与格式，
// 模式决定额度监控方式。同协议请求零转换直通；跨协议组合才走转换链。
const (
	APIProtocolChatCompletions = "chat_completions" // OpenAI Chat Completions（默认）
	APIProtocolAnthropic       = "anthropic"        // 原生 Anthropic /v1/messages（适配 Claude Code）
	APIProtocolResponses       = "responses"        // OpenAI Responses（deepseek / kimi / minimax 原生端点，适配 Codex）
	APIProtocolAdaptive        = "adaptive"         // 按入站协议优先选择供应商原生端点
)

// Account type constants
const (
	AccountTypeOAuth          = "oauth"           // OAuth类型账号（full scope: profile + inference）
	AccountTypeSetupToken     = "setup-token"     // Setup Token类型账号（inference only scope）
	AccountTypeAPIKey         = "apikey"          // API Key类型账号
	AccountTypeUpstream       = "upstream"        // 上游透传类型账号（通过 Base URL + API Key 连接上游）
	AccountTypeBedrock        = "bedrock"         // AWS Bedrock 类型账号（通过 SigV4 签名或 API Key 连接 Bedrock，由 credentials.auth_mode 区分）
	AccountTypeServiceAccount = "service_account" // Google Service Account 类型账号（用于 Vertex AI）
)

// Redeem type constants
const (
	RedeemTypeBalance          = "balance"
	RedeemTypeConcurrency      = "concurrency"
	RedeemTypeSubscription     = "subscription"
	RedeemTypeInvitation       = "invitation"
	RedeemTypeAffiliateBalance = "affiliate_balance"
)

// PromoCode status constants
const (
	PromoCodeStatusActive   = "active"
	PromoCodeStatusDisabled = "disabled"
)

// Admin adjustment type constants
const (
	AdjustmentTypeAdminBalance       = "admin_balance"     // 管理员调整余额
	AdjustmentTypeAdminConcurrency   = "admin_concurrency" // 管理员调整并发数
	AdjustmentTypeSubAccountTransfer = "sub_transfer"      // 母账号划拨余额至子账号 (<=20 chars for redeem_codes.type)
	AdjustmentTypeSubAccountReclaim  = "sub_reclaim"       // 母账号从子账号回收余额 (<=20 chars for redeem_codes.type)
)

// Group subscription type constants
const (
	SubscriptionTypeStandard     = "standard"     // 标准计费模式（按余额扣费）
	SubscriptionTypeSubscription = "subscription" // 订阅模式（按限额控制）
)

// Subscription status constants
const (
	SubscriptionStatusActive    = "active"
	SubscriptionStatusExpired   = "expired"
	SubscriptionStatusSuspended = "suspended"
	SubscriptionStatusRevoked   = "revoked"
)

// AntigravityGemini31ProAgentModel is the upstream route for Gemini 3.1 Pro High.
const AntigravityGemini31ProAgentModel = "gemini-pro-agent"

// DefaultAntigravityModelMapping 是 Antigravity 平台的默认模型映射
// 当账号未配置 model_mapping 时使用此默认值（serving 还会叠加
// tk_account_model_mapping_runtime.platforms.antigravity）
// 与前端 useModelWhitelist.ts 中的 antigravityDefaultMappings 保持一致。
//
// Antigravity image requests serve Flash only. Pro image IDs must never remap
// to Flash; Gemini Web provides the independently verified Pro path.
// 2026-11-16：gemini-3-flash 改为自身映射（Ultra catalog 有该字面量 ID）。
// 2026-09-22：3.8 Flash 裸名默认 wire 锁 high；-{low,medium,high} 为非公开
// wire 档位，由 AntigravityThinkingWireFloorEntries 注入 account floor。
// 2026-11-12：gemini-4-argon 与 gemini-4-carbon 的 low/medium/high token 单价相同，
// 裸名默认使用 high；显式 thinkingLevel 仍选同名后缀。
// 2026-11-13：gemini-4-hydrogen 的四档 token 单价相同。官方默认思考档是 high，
// 裸名仍锁 medium；显式档位含 xhigh。
// 2026-11-20：gemini-4-neon 同 Hydrogen 四档（含 xhigh）单价相同；官方默认思考档
// 是 high，裸名仍锁 medium。
// 2026-12-19：gemini-helium（Gemini Helium，Hydrogen 继任者）四档（含 xhigh）同价，
// 官方标准价 $1.50/$7.50/$0.075，裸名锁 medium。
var DefaultAntigravityModelMapping = map[string]string{
	"claude-sonnet-4-5":      "claude-sonnet-4-5",
	"gemini-3.8-flash":       "gemini-3.8-flash-high",
	"gemini-4-argon":         "gemini-4-argon-high",
	"gemini-4-carbon":        "gemini-4-carbon-high",
	"gemini-4-hydrogen":      "gemini-4-hydrogen-medium",
	"gemini-4-neon":          "gemini-4-neon-medium",
	"gemini-helium":          "gemini-helium-medium",
	"gemini-3-flash":         "gemini-3-flash", // upstream advertises this literal id on Ultra
	"gemini-3.1-flash-image": "gemini-3.1-flash-image",
	"nano-2":                 "gemini-3.1-flash-image",
	"nano-banana-2":          "gemini-3.1-flash-image",
}

// antigravityThinkingWireBases lists public Gemini families whose AG upstream
// catalog exposes -low/-medium/-high wire IDs. These tier IDs are NOT public
// display names; they exist so explicit model requests and
// generationConfig.thinkingConfig can select native AG depth.
//
// 2026-10-24: tier selection goes through a PARAMETER, never through the model
// name -- thinking.type / output_config.effort / thinking.budget_tokens all map
// to generationConfig.thinkingConfig.thinkingLevel (gemini_compat_thinking.go),
// which is also how the official Gemini API does it (thinking_level is a
// parameter). Two reasons the wire IDs stay off the client-facing surface:
//
//   - the suffix does not mean what it says. tk_pricing_overlay.json records
//     gemini-3.5-flash-low as app 'Gemini 3.5 Flash (Medium)' and
//     gemini-pro-agent as app 'Gemini 3.1 Pro (High)' -- a caller picking -low
//     by its name would get Medium and be billed Medium;
//   - one mechanism, not two. A caller choosing depth should not have to decide
//     between a parameter and a model name that express the same thing.
//
// What used to keep them off the public surface was an accident, not a rule:
// the public catalog projection requires a pricing row and most tier wires have
// none -- but gemini-3.1-pro-high/-low DO have overlay rows, so pricing any
// single tier would have published it with no test going red.
// TestAntigravityThinkingWireModelsNeverPublic now asserts the rule directly,
// independent of pricing rows.
var antigravityThinkingWireBases = []string{
	// 2026-10-23: gemini-3.6-flash retired. Its AG tier wires never served --
	// model_availability has last_seen_ok_at=NULL for -low/-medium/-high and the
	// bare name, while -tiered has returned 404 model_not_found since 10-09.
	// Native newapi serving is retired in the same change (single-account
	// capacity), so there is nothing left for these wires to select.
	// 2026-11-16: gemini-3.7-flash retired from AG defaults/public surface.
	"gemini-3.8-flash",
	"gemini-4-argon",
	"gemini-4-carbon",
	"gemini-4-hydrogen",
	"gemini-4-neon",
	"gemini-helium",
}

// AntigravityThinkingWireFloorEntries returns identity mappings for non-public
// AG thinking-tier wire IDs. Callers merge these into account floors / empty
// default serving maps without advertising them on /v1/models or pricing menus.
// Hydrogen, Neon, and Helium also have -xhigh; other families do not.
func AntigravityThinkingWireFloorEntries() map[string]string {
	out := make(map[string]string)
	for _, base := range antigravityThinkingWireBases {
		suffixes := []string{"-low", "-medium", "-high"}
		if base == "gemini-4-hydrogen" || base == "gemini-4-neon" || base == "gemini-helium" {
			suffixes = append(suffixes, "-xhigh")
		}
		for _, suffix := range suffixes {
			id := base + suffix
			out[id] = id
		}
	}
	return out
}

// IsAntigravityThinkingWireModel reports whether id is a non-public AG
// thinking-tier wire ID derived from AntigravityThinkingWireFloorEntries.
func IsAntigravityThinkingWireModel(id string) bool {
	_, ok := AntigravityThinkingWireFloorEntries()[id]
	return ok
}

var antigravityStructuralDeadModelMappingKeys = map[string]struct{}{
	// 2026-10-16: the tiered wire is absent from serving catalogs and returns
	// native NOT_FOUND. Withdraw its default aliases; keep native Gemini intact.
	"gemini-3.6-flash-tiered": {},
	"gemini-3.6-flash":        {},
	"gemini-3.5-flash-lite":   {},
	// 2026-11-16: gemini-3.7-flash family no longer served on AG Ultra; keep
	// stale account mappings from being reintroduced.
	"gemini-3.7-flash":        {},
	"gemini-3.7-flash-high":   {},
	"gemini-3.7-flash-low":    {},
	"gemini-3.7-flash-medium": {},
	// 2026-11-16: preview aliases 404 as literal upstream ids. Do not persist
	// them. gemini-3-flash-preview is rewritten at request lookup onto
	// gemini-3-flash (service.canonicalGeminiServableTrafficModel); the
	// literal id must not be stored or forwarded. gemini-3.1-flash-image-preview
	// stays rejected.
	"gemini-3-flash-preview":         {},
	"gemini-3.1-flash-image-preview": {},
	// PR #921 inventory + 2026-06-22 live snapshot: these are stale request aliases
	// in persisted antigravity account mappings. Keep them in this deadlist, not
	// in DefaultAntigravityModelMapping or canonical account mappings.
	"gemini-2.5-flash-image-preview": {},
	"gemini-3-pro-high":              {},
	"gemini-3-pro-image-preview":     {},
	"gemini-3-pro-low":               {},
	"gemini-3-pro-preview":           {},
	"gemini-3.1-pro-high":            {},
	"gemini-3.1-pro-preview":         {},
}

var antigravityUnpricedModelMappingKeys = map[string]struct{}{
	// Served by Antigravity but absent from reliable public pricing. Keeping it
	// in a visible/custom account mapping bills successful requests at $0.
	"tab_flash_lite_preview": {},
}

func sortedAntigravityModelMappingKeys(src map[string]struct{}) []string {
	out := make([]string, 0, len(src))
	for k := range src {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// AntigravityStructuralDeadModelMappingKeys returns stale Antigravity request
// aliases that must not be persisted in account model_mapping.
func AntigravityStructuralDeadModelMappingKeys() []string {
	return sortedAntigravityModelMappingKeys(antigravityStructuralDeadModelMappingKeys)
}

// AntigravityUnpricedModelMappingKeys returns Antigravity keys blocked from
// account model_mapping because they would serve at $0.
func AntigravityUnpricedModelMappingKeys() []string {
	return sortedAntigravityModelMappingKeys(antigravityUnpricedModelMappingKeys)
}

// IsAntigravityStructuralDeadModelMappingKey reports whether k is a stale
// Antigravity request alias that should not be persisted in canonical account
// mappings. DefaultAntigravityModelMapping must not keep these compatibility remaps.
func IsAntigravityStructuralDeadModelMappingKey(k string) bool {
	_, ok := antigravityStructuralDeadModelMappingKeys[k]
	return ok
}

// IsAntigravityUnpricedModelMappingKey reports whether k is an Antigravity model
// mapping key that must not be persisted because no reliable public price exists.
func IsAntigravityUnpricedModelMappingKey(k string) bool {
	_, ok := antigravityUnpricedModelMappingKeys[k]
	return ok
}

// DefaultBedrockModelMapping 是 AWS Bedrock 平台的默认模型映射
// 将 Anthropic 标准模型名映射到 Bedrock 模型 ID
// 注意：此处的 "us." 前缀仅为默认值，ResolveBedrockModelID 会根据账号配置的
// aws_region 自动调整为匹配的区域前缀（如 eu.、apac.、jp. 等）
var DefaultBedrockModelMapping = map[string]string{
	// Claude Fable
	"claude-fable-5-2":  "anthropic.claude-fable-5-2",
	"claude-mythos-5-2": "anthropic.claude-mythos-5-2",
	"claude-fable-5-1":  "anthropic.claude-fable-5-1",
	"claude-fable-5":    "anthropic.claude-fable-5",
	// Claude Opus
	"claude-opus-5":            "us.anthropic.claude-opus-5-v1",
	"claude-opus-4-8":          "us.anthropic.claude-opus-4-8-v1",
	"claude-opus-4-7":          "us.anthropic.claude-opus-4-7-v1",
	"claude-opus-4-6-thinking": "us.anthropic.claude-opus-4-6-v1",
	"claude-opus-4-6":          "us.anthropic.claude-opus-4-6-v1",
	"claude-opus-4-5-thinking": "us.anthropic.claude-opus-4-5-20251101-v1:0",
	"claude-opus-4-5-20251101": "us.anthropic.claude-opus-4-5-20251101-v1:0",
	"claude-opus-4-1":          "us.anthropic.claude-opus-4-1-20250805-v1:0",
	"claude-opus-4-20250514":   "us.anthropic.claude-opus-4-20250514-v1:0",
	// Claude Sonnet
	// Sonnet 5.5 is available on bedrock-runtime through Global inference only.
	"claude-sonnet-5-5":          "global.anthropic.claude-sonnet-5-5",
	"claude-sonnet-5":            "us.anthropic.claude-sonnet-5-v1",
	"claude-sonnet-4-6-thinking": "us.anthropic.claude-sonnet-4-6",
	"claude-sonnet-4-6":          "us.anthropic.claude-sonnet-4-6",
	"claude-sonnet-4-5":          "us.anthropic.claude-sonnet-4-5-20250929-v1:0",
	"claude-sonnet-4-5-thinking": "us.anthropic.claude-sonnet-4-5-20250929-v1:0",
	"claude-sonnet-4-5-20250929": "us.anthropic.claude-sonnet-4-5-20250929-v1:0",
	"claude-sonnet-4-20250514":   "us.anthropic.claude-sonnet-4-20250514-v1:0",
	// Claude Haiku
	"claude-haiku-4-5":          "us.anthropic.claude-haiku-4-5-20251001-v1:0",
	"claude-haiku-4-5-20251001": "us.anthropic.claude-haiku-4-5-20251001-v1:0",
}

// GeminiProImageModelIDs names Pro image identities, including legacy aliases.
// Antigravity cannot serve these even through persisted or wildcard remaps.
func GeminiProImageModelIDs() []string {
	return []string{"gemini-3-pro-image", "gemini-3-pro-image-preview", "nano-banana-pro", "nano-banana-pro-preview", "nano-pro", "gemini-web-nano-banana-pro"}
}

func IsGeminiProImageModel(model string) bool {
	model = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(model)), "models/")
	for _, id := range GeminiProImageModelIDs() {
		if model == id {
			return true
		}
	}
	return false
}
