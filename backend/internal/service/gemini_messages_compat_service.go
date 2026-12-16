package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	mathrand "math/rand"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/gemini"
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/pkg/googleapi"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/util/responseheaders"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const geminiStickySessionTTL = time.Hour

const (
	// 未注入配置时的同账号重试次数，与 gateway.max_same_account_retries_gemini 默认值一致
	geminiDefaultSameAccountRetries = 4
	// TK: TK-only gemini_responses_compat_service.go keeps a fixed per-account budget equal to the default.
	geminiMaxRetries     = geminiDefaultSameAccountRetries + 1
	geminiRetryBaseDelay = 1 * time.Second
	geminiRetryMaxDelay  = 16 * time.Second
)

const (
	// google.rpc.RetryInfo 的标准 @type（Vertex AI 429 响应携带，retryDelay 形如 "39s"）
	geminiRetryInfoTypeURL = "type.googleapis.com/google.rpc.RetryInfo"
	// RetryInfo.retryDelay 的上限，防止异常值导致账号长时间不可用
	geminiRetryInfoMaxDelay = 15 * time.Minute
	// Vertex（service_account）账号自身的 429（按量付费的项目配额、预留吞吐超额等）无法解析重置时间时的兜底冷却：
	// 这类限速是短窗口 RPM/TPM，没有每日配额，不适用 PST 午夜重置；共享容量不足的 429 不冷却
	geminiVertexFallbackCooldown = time.Minute
)

// Gemini tool calling now requires `thoughtSignature` in parts that include `functionCall`.
// Many clients don't send it; we inject a known dummy signature to satisfy the validator.
// Ref: https://ai.google.dev/gemini-api/docs/thought-signatures
const geminiDummyThoughtSignature = "skip_thought_signature_validator"

// geminiVertexThinkingSignatureMarker 标记 Vertex 账号回给客户端的 thinking 块签名。
// /v1/messages 的请求历史里，任何 Gemini 账号都只回传带这个标记的思考签名：其它账号类型的兼容渲染
// 不输出思考签名，会话中途从 Claude 切过来时历史里的思考签名来自 Anthropic，发给 Gemini 只会换来签名校验失败。
const geminiVertexThinkingSignatureMarker = "vertex-thought-v1:"

// geminiVertexResponseOptions 是 Vertex 账号 /v1/messages 响应（流式与非流式）的渲染选项。
// text part 的签名不回给客户端：只为承载它而输出的空 thinking 块排在文本之后时，
// Claude Code 把最后一个块当作结果，得到空结果。Vertex 只强制校验 functionCall part 的签名。
var geminiVertexResponseOptions = antigravity.ResponseTransformOptions{
	ThinkingSignaturePrefix: geminiVertexThinkingSignatureMarker,
	DropTextSignatures:      true,
}

type GeminiMessagesCompatService struct {
	accountRepo               AccountRepository
	groupRepo                 GroupRepository
	cache                     GatewayCache
	schedulerSnapshot         *SchedulerSnapshotService
	tokenProvider             *GeminiTokenProvider
	rateLimitService          *RateLimitService
	httpUpstream              HTTPUpstream
	antigravityGatewayService *AntigravityGatewayService
	cfg                       *config.Config
	responseHeaderFilter      *responseheaders.CompiledHeaderFilter
	// TK: runtime priced-serving gate deps (docs/approved/priced-or-it-doesnt-ship.md).
	// This service holds neither settingService nor pricing services on the upstream
	// constructor, so all are injected post-construction via SetPricedServingGateDeps
	// (TK companion). nil = gate disabled (fail-open). The gate judges via
	// tkBillingService.GetModelPricing (the same oracle billing uses to decide $0),
	// NOT a catalog shadow predicate; tkPricingCatalog is retained for legacy/list uses.
	tkSettingService         *SettingService
	tkBillingService         *BillingService
	tkPricingCatalog         *PricingCatalogService
	tkPricingMissingNotifier PricingMissingNotifier
	// tkPricingResolver mirrors the billing cost path's channel-pricing source
	// (resolveChannelPricing ← resolver.Resolve). The gate probes it so a model
	// priced ONLY via channel_model_pricing (no litellm/overlay/fallback base) is
	// NOT falsely 404'd — keeping gate ⟺ billing on the channel source too (B1).
	tkPricingResolver   *ModelPricingResolver
	localResponsesState geminiResponsesLocalStateStore
}

func (s *GeminiMessagesCompatService) readUpstreamErrorBody(resp *http.Response) []byte {
	if resp == nil || resp.Body == nil {
		return nil
	}
	limit := gatewayUpstreamErrorBodyReadLimit
	if s != nil && s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody && s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes > int(limit) {
		limit = int64(s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, limit))
	return body
}

func NewGeminiMessagesCompatService(
	accountRepo AccountRepository,
	groupRepo GroupRepository,
	cache GatewayCache,
	schedulerSnapshot *SchedulerSnapshotService,
	tokenProvider *GeminiTokenProvider,
	rateLimitService *RateLimitService,
	httpUpstream HTTPUpstream,
	antigravityGatewayService *AntigravityGatewayService,
	cfg *config.Config,
) *GeminiMessagesCompatService {
	return &GeminiMessagesCompatService{
		accountRepo:               accountRepo,
		groupRepo:                 groupRepo,
		cache:                     cache,
		schedulerSnapshot:         schedulerSnapshot,
		tokenProvider:             tokenProvider,
		rateLimitService:          rateLimitService,
		httpUpstream:              httpUpstream,
		antigravityGatewayService: antigravityGatewayService,
		cfg:                       cfg,
		responseHeaderFilter:      compileResponseHeaderFilter(cfg),
	}
}

// GetTokenProvider returns the token provider for OAuth accounts
func (s *GeminiMessagesCompatService) GetTokenProvider() *GeminiTokenProvider {
	return s.tokenProvider
}

func (s *GeminiMessagesCompatService) SelectAccountForModel(ctx context.Context, groupID *int64, sessionHash string, requestedModel string) (*Account, error) {
	return s.SelectAccountForModelWithExclusions(ctx, groupID, sessionHash, requestedModel, nil)
}

func (s *GeminiMessagesCompatService) SelectAccountForModelWithExclusions(ctx context.Context, groupID *int64, sessionHash string, requestedModel string, excludedIDs map[int64]struct{}) (*Account, error) {
	// 1. 确定目标平台和调度模式
	// Determine target platform and scheduling mode
	platform, useMixedScheduling, hasForcePlatform, err := s.resolvePlatformAndSchedulingMode(ctx, groupID)
	if err != nil {
		return nil, err
	}

	cacheKey := "gemini:" + sessionHash

	// 2. 尝试粘性会话命中
	// Try sticky session hit
	if account := s.tryStickySessionHit(ctx, groupID, sessionHash, cacheKey, requestedModel, excludedIDs, platform, useMixedScheduling); account != nil {
		return account, nil
	}

	// 3. 查询可调度账户（强制平台模式：优先按分组查找，找不到再查全部）
	// Query schedulable accounts (force platform mode: try group first, fallback to all)
	accounts, err := s.listSchedulableAccountsOnce(ctx, groupID, platform, hasForcePlatform)
	if err != nil {
		return nil, fmt.Errorf("query accounts failed: %w", err)
	}
	// 强制平台模式下，分组中找不到账户时回退查询全部
	if len(accounts) == 0 && groupID != nil && hasForcePlatform && !s.cfg.SimpleModeGroupIsolationEnabled() {
		accounts, err = s.listSchedulableAccountsOnce(ctx, nil, platform, hasForcePlatform)
		if err != nil {
			return nil, fmt.Errorf("query accounts failed: %w", err)
		}
	}

	// 4. 按优先级 + LRU 选择最佳账号
	// Select best account by priority + LRU
	selected := s.selectBestGeminiAccount(ctx, accounts, requestedModel, excludedIDs, platform, useMixedScheduling)

	if selected == nil {
		if requestedModel != "" {
			return nil, fmt.Errorf("no available Gemini accounts supporting model: %s", requestedModel)
		}
		return nil, errors.New("no available Gemini accounts")
	}

	// 5. 设置粘性会话绑定
	// Set sticky session binding
	if sessionHash != "" {
		_ = s.cache.SetSessionAccountID(ctx, derefGroupID(groupID), cacheKey, selected.ID, geminiStickySessionTTL)
	}

	return s.schedulerSnapshot.hydrateSelectedAccount(ctx, groupID, selected)
}

// resolvePlatformAndSchedulingMode 解析目标平台和调度模式。
// 返回：平台名称、是否使用混合调度、是否强制平台、错误。
//
// resolvePlatformAndSchedulingMode resolves target platform and scheduling mode.
// Returns: platform name, whether to use mixed scheduling, whether force platform, error.
func (s *GeminiMessagesCompatService) resolvePlatformAndSchedulingMode(ctx context.Context, groupID *int64) (platform string, useMixedScheduling bool, hasForcePlatform bool, err error) {
	// 优先检查 context 中的强制平台（/antigravity 路由）
	forcePlatform, hasForcePlatform := ctx.Value(ctxkey.ForcePlatform).(string)
	if hasForcePlatform && forcePlatform != "" {
		return forcePlatform, false, true, nil
	}

	if groupID != nil {
		// 根据分组 platform 决定查询哪种账号
		var group *Group
		if ctxGroup, ok := ctx.Value(ctxkey.Group).(*Group); ok && IsGroupContextValid(ctxGroup) && ctxGroup.ID == *groupID {
			group = ctxGroup
		} else {
			group, err = s.groupRepo.GetByIDLite(ctx, *groupID)
			if err != nil {
				return "", false, false, fmt.Errorf("get group failed: %w", err)
			}
		}
		// gemini 分组支持混合调度（包含启用了 mixed_scheduling 的 antigravity 账户）
		return group.Platform, group.Platform == PlatformGemini, false, nil
	}

	// 无分组时只使用原生 gemini 平台
	return PlatformGemini, true, false, nil
}

// tryStickySessionHit 尝试从粘性会话获取账号。
// 如果命中且账号可用则返回账号；如果账号不可用则清理会话并返回 nil。
//
// tryStickySessionHit attempts to get account from sticky session.
// Returns account if hit and usable; clears session and returns nil if account unavailable.
func (s *GeminiMessagesCompatService) tryStickySessionHit(
	ctx context.Context,
	groupID *int64,
	sessionHash, cacheKey, requestedModel string,
	excludedIDs map[int64]struct{},
	platform string,
	useMixedScheduling bool,
) *Account {
	if sessionHash == "" {
		return nil
	}

	accountID, err := s.cache.GetSessionAccountID(ctx, derefGroupID(groupID), cacheKey)
	if err != nil || accountID <= 0 {
		return nil
	}

	if _, excluded := excludedIDs[accountID]; excluded {
		return nil
	}

	account, err := s.getSchedulableAccount(ctx, accountID)
	if err != nil {
		return nil
	}

	// 检查账号是否需要清理粘性会话
	// Check if sticky session should be cleared
	if shouldClearStickySession(account, requestedModel) || (s.cfg.SimpleModeGroupIsolationEnabled() && !account.matchesSchedulingGroup(groupID)) {
		_ = s.cache.DeleteSessionAccountID(ctx, derefGroupID(groupID), cacheKey)
		return nil
	}

	// 验证账号是否可用于当前请求
	// Verify account is usable for current request
	if !s.isAccountUsableForRequest(ctx, account, requestedModel, platform, useMixedScheduling) {
		return nil
	}

	// 刷新会话 TTL 并返回账号
	// Refresh session TTL and return account
	_ = s.cache.RefreshSessionTTL(ctx, derefGroupID(groupID), cacheKey, geminiStickySessionTTL)
	return account
}

// isAccountUsableForRequest 检查账号是否可用于当前请求。
// 验证：模型调度、模型支持、平台匹配、速率限制预检。
//
// isAccountUsableForRequest checks if account is usable for current request.
// Validates: model scheduling, model support, platform matching, rate limit precheck.
func (s *GeminiMessagesCompatService) isAccountUsableForRequest(
	ctx context.Context,
	account *Account,
	requestedModel, platform string,
	useMixedScheduling bool,
) bool {
	return s.isAccountUsableForRequestWithPrecheck(ctx, account, requestedModel, platform, useMixedScheduling, nil)
}

func (s *GeminiMessagesCompatService) isAccountUsableForRequestWithPrecheck(
	ctx context.Context,
	account *Account,
	requestedModel, platform string,
	useMixedScheduling bool,
	precheckResult map[int64]bool,
) bool {
	// 检查模型调度能力
	// Check model scheduling capability
	if !account.IsSchedulableForModelWithContext(ctx, requestedModel) {
		return false
	}

	// 检查模型支持
	// Check model support. Governed requests already carry ProtocolRouting;
	// Plan is the only model+protocol door on that path.
	if requestedModel != "" && !s.isModelSupportedByAccountWithContext(ctx, account, requestedModel) {
		return false
	}

	// 检查平台匹配
	// Check platform matching
	if !s.isAccountValidForPlatform(account, platform, useMixedScheduling) {
		return false
	}

	// 速率限制预检
	// Rate limit precheck
	if !s.passesRateLimitPreCheckWithCache(ctx, account, requestedModel, precheckResult) {
		return false
	}

	return true
}

// isAccountValidForPlatform 检查账号是否匹配目标平台。
// 原生平台直接匹配；混合调度模式下 antigravity 需要启用 mixed_scheduling。
//
// isAccountValidForPlatform checks if account matches target platform.
// Native platform matches directly; mixed scheduling mode requires antigravity to enable mixed_scheduling.
func (s *GeminiMessagesCompatService) isAccountValidForPlatform(account *Account, platform string, useMixedScheduling bool) bool {
	if account.Platform == platform {
		return true
	}
	if useMixedScheduling && account.Platform == PlatformAntigravity && account.IsMixedSchedulingEnabled() {
		return true
	}
	return false
}

func (s *GeminiMessagesCompatService) passesRateLimitPreCheckWithCache(ctx context.Context, account *Account, requestedModel string, precheckResult map[int64]bool) bool {
	if s.rateLimitService == nil || requestedModel == "" {
		return true
	}

	if precheckResult != nil {
		if ok, exists := precheckResult[account.ID]; exists {
			return ok
		}
	}

	ok, err := s.rateLimitService.PreCheckUsage(ctx, account, requestedModel)
	if err != nil {
		logger.LegacyPrintf("service.gemini_messages_compat", "[Gemini PreCheck] Account %d precheck error: %v", account.ID, err)
	}
	return ok
}

// selectBestGeminiAccount 从候选账号中选择最佳账号（优先级 + LRU + OAuth 优先）。
// 返回 nil 表示无可用账号。
//
// selectBestGeminiAccount selects best account from candidates (priority + LRU + OAuth preferred).
// Returns nil if no available account.
func (s *GeminiMessagesCompatService) selectBestGeminiAccount(
	ctx context.Context,
	accounts []Account,
	requestedModel string,
	excludedIDs map[int64]struct{},
	platform string,
	useMixedScheduling bool,
) *Account {
	var selected *Account
	precheckResult := s.buildPreCheckUsageResultMap(ctx, accounts, requestedModel)

	for i := range accounts {
		acc := &accounts[i]

		// 跳过被排除的账号
		if _, excluded := excludedIDs[acc.ID]; excluded {
			continue
		}

		// 检查账号是否可用于当前请求
		if !s.isAccountUsableForRequestWithPrecheck(ctx, acc, requestedModel, platform, useMixedScheduling, precheckResult) {
			continue
		}

		// 选择最佳账号
		if selected == nil {
			selected = acc
			continue
		}

		if s.isBetterGeminiAccount(acc, selected, requestedModel) {
			selected = acc
		}
	}

	return selected
}

func (s *GeminiMessagesCompatService) buildPreCheckUsageResultMap(ctx context.Context, accounts []Account, requestedModel string) map[int64]bool {
	if s.rateLimitService == nil || requestedModel == "" || len(accounts) == 0 {
		return nil
	}

	candidates := make([]*Account, 0, len(accounts))
	for i := range accounts {
		candidates = append(candidates, &accounts[i])
	}

	result, err := s.rateLimitService.PreCheckUsageBatch(ctx, candidates, requestedModel)
	if err != nil {
		logger.LegacyPrintf("service.gemini_messages_compat", "[Gemini PreCheckBatch] failed: %v", err)
	}
	return result
}

// isBetterGeminiAccount 判断 candidate 是否比 current 更优。
// 规则：优先级更高（数值更小）优先；同优先级时，未使用过的优先（OAuth > 非 OAuth），其次是最久未使用的。
//
// isBetterGeminiAccount checks if candidate is better than current.
// Rules: higher priority (lower value) wins; same priority: never used (OAuth > non-OAuth) > least recently used.
func (s *GeminiMessagesCompatService) isBetterGeminiAccount(candidate, current *Account, requestedModel ...string) bool {
	// 优先级更高（数值更小）
	model := firstRequestedModel(requestedModel)
	candidatePriority := candidate.EffectivePriorityForModel(model)
	currentPriority := current.EffectivePriorityForModel(model)
	if candidatePriority < currentPriority {
		return true
	}
	if candidatePriority > currentPriority {
		return false
	}

	// 同优先级，比较最后使用时间
	switch {
	case candidate.LastUsedAt == nil && current.LastUsedAt != nil:
		// candidate 从未使用，优先
		return true
	case candidate.LastUsedAt != nil && current.LastUsedAt == nil:
		// current 从未使用，保持
		return false
	case candidate.LastUsedAt == nil && current.LastUsedAt == nil:
		// 都未使用，优先选择 OAuth 账号（更兼容 Code Assist 流程）
		return candidate.Type == AccountTypeOAuth && current.Type != AccountTypeOAuth
	default:
		// 都使用过，选择最久未使用的
		return candidate.LastUsedAt.Before(*current.LastUsedAt)
	}
}

// isModelSupportedByAccountWithContext uses Plan when this request is already
// under protocol routing. Ungoverned callers keep accountAdmitsRequestedModel.
func (s *GeminiMessagesCompatService) isModelSupportedByAccountWithContext(ctx context.Context, account *Account, requestedModel string) bool {
	return accountAdmitsRequestedModelWithContext(ctx, account, requestedModel)
}

// GetAntigravityGatewayService 返回 AntigravityGatewayService
func (s *GeminiMessagesCompatService) GetAntigravityGatewayService() *AntigravityGatewayService {
	return s.antigravityGatewayService
}

func (s *GeminiMessagesCompatService) getSchedulableAccount(ctx context.Context, accountID int64) (*Account, error) {
	if s.schedulerSnapshot != nil {
		return s.schedulerSnapshot.GetAccount(ctx, accountID)
	}
	return s.accountRepo.GetByID(ctx, accountID)
}

func (s *GeminiMessagesCompatService) listSchedulableAccountsOnce(ctx context.Context, groupID *int64, platform string, hasForcePlatform bool) ([]Account, error) {
	if s.schedulerSnapshot != nil {
		accounts, _, err := s.schedulerSnapshot.ListSchedulableAccounts(ctx, groupID, platform, hasForcePlatform)
		return accounts, err
	}

	useMixedScheduling := platform == PlatformGemini && !hasForcePlatform
	queryPlatforms := []string{platform}
	if useMixedScheduling {
		queryPlatforms = []string{platform, PlatformAntigravity}
	}

	if groupID != nil {
		return s.accountRepo.ListSchedulableByGroupIDAndPlatforms(ctx, *groupID, queryPlatforms)
	}
	if s.cfg.UsesSharedSimpleModePool() {
		return s.accountRepo.ListSchedulableByPlatforms(ctx, queryPlatforms)
	}
	return s.accountRepo.ListSchedulableUngroupedByPlatforms(ctx, queryPlatforms)
}

func (s *GeminiMessagesCompatService) validateUpstreamBaseURL(raw string) (string, error) {
	if s.cfg != nil && !s.cfg.Security.URLAllowlist.Enabled {
		normalized, err := urlvalidator.ValidateURLFormat(raw, s.cfg.Security.URLAllowlist.AllowInsecureHTTP)
		if err != nil {
			return "", fmt.Errorf("invalid base_url: %w", err)
		}
		return normalized, nil
	}
	normalized, err := urlvalidator.ValidateHTTPSURL(raw, urlvalidator.ValidationOptions{
		AllowedHosts:     s.cfg.Security.URLAllowlist.UpstreamHosts,
		RequireAllowlist: true,
		AllowPrivate:     s.cfg.Security.URLAllowlist.AllowPrivateHosts,
	})
	if err != nil {
		return "", fmt.Errorf("invalid base_url: %w", err)
	}
	return normalized, nil
}

// AntigravityGeminiModelIDs returns the effective Gemini mappings of schedulable
// Antigravity accounts. Mixed routes must additionally respect the account opt-in.
func (s *GeminiMessagesCompatService) AntigravityGeminiModelIDs(ctx context.Context, groupID *int64, requireMixed bool) ([]string, error) {
	accounts, err := s.listSchedulableAccountsOnce(ctx, groupID, PlatformAntigravity, false)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	for _, account := range accounts {
		if account.Platform != PlatformAntigravity || (requireMixed && !account.IsMixedSchedulingEnabled()) {
			continue
		}
		for model := range account.GetModelMapping() {
			// TK: thinking-tier wire IDs (-low/-medium/-high) are injected for
			// dispatch only and are never part of the client-facing catalog.
			if isAntigravityGeminiModel(model) && !domain.IsAntigravityThinkingWireModel(model) {
				seen[model] = struct{}{}
			}
		}
	}
	models := make([]string, 0, len(seen))
	for model := range seen {
		models = append(models, model)
	}
	sort.Strings(models)
	return models, nil
}

// HasAntigravityAccounts 检查是否有可用的 antigravity 账户
func (s *GeminiMessagesCompatService) HasAntigravityAccounts(ctx context.Context, groupID *int64) (bool, error) {
	accounts, err := s.listSchedulableAccountsOnce(ctx, groupID, PlatformAntigravity, false)
	if err != nil {
		return false, err
	}
	return len(accounts) > 0, nil
}

// SelectAccountForAIStudioEndpoints selects an account that is likely to succeed against
// generativelanguage.googleapis.com (e.g. GET /v1beta/models).
//
// Preference order:
// 1) API key accounts (AI Studio)
// 2) OAuth accounts without project_id (AI Studio OAuth)
// 3) OAuth accounts explicitly marked as ai_studio
// 4) Any remaining Gemini accounts (fallback)
func (s *GeminiMessagesCompatService) SelectAccountForAIStudioEndpoints(ctx context.Context, groupID *int64) (*Account, error) {
	accounts, err := s.listSchedulableAccountsOnce(ctx, groupID, PlatformGemini, true)
	if err != nil {
		return nil, fmt.Errorf("query accounts failed: %w", err)
	}
	if len(accounts) == 0 {
		return nil, errors.New("no available Gemini accounts")
	}

	rank := func(a *Account) int {
		if a == nil {
			return 999
		}
		switch a.Type {
		case AccountTypeAPIKey:
			if strings.TrimSpace(a.GetCredential("api_key")) != "" {
				return 0
			}
			return 9
		case AccountTypeOAuth:
			if strings.TrimSpace(a.GetCredential("project_id")) == "" {
				return 1
			}
			if strings.TrimSpace(a.GetCredential("oauth_type")) == "ai_studio" {
				return 2
			}
			// Code Assist OAuth tokens often lack AI Studio scopes for models listing.
			return 3
		case AccountTypeServiceAccount:
			// Vertex service accounts use aiplatform.googleapis.com, not the AI Studio
			// endpoint (generativelanguage.googleapis.com), so they cannot serve these requests.
			return 999
		default:
			return 10
		}
	}

	var selected *Account
	for i := range accounts {
		acc := &accounts[i]
		if selected == nil {
			selected = acc
			continue
		}

		r1, r2 := rank(acc), rank(selected)
		if r1 < r2 {
			selected = acc
			continue
		}
		if r1 > r2 {
			continue
		}

		if acc.Priority < selected.Priority {
			selected = acc
		} else if acc.Priority == selected.Priority {
			switch {
			case acc.LastUsedAt == nil && selected.LastUsedAt != nil:
				selected = acc
			case acc.LastUsedAt != nil && selected.LastUsedAt == nil:
				// keep selected
			case acc.LastUsedAt == nil && selected.LastUsedAt == nil:
				if acc.Type == AccountTypeOAuth && selected.Type != AccountTypeOAuth {
					selected = acc
				}
			default:
				if acc.LastUsedAt.Before(*selected.LastUsedAt) {
					selected = acc
				}
			}
		}
	}

	if selected == nil {
		return nil, errors.New("no available Gemini accounts")
	}
	return s.schedulerSnapshot.hydrateSelectedAccount(ctx, groupID, selected)
}

func (s *GeminiMessagesCompatService) Forward(ctx context.Context, c *gin.Context, account *Account, body []byte) (*ForwardResult, error) {
	ctx = bindGoogleGeneric403Request(c, ctx)
	beginUpstreamResponseModelObservation(c)
	beginGeminiImageOutputObservation(c)
	startTime := time.Now()

	var req struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, fmt.Errorf("parse request: %w", err)
	}
	if strings.TrimSpace(req.Model) == "" {
		return nil, fmt.Errorf("missing model")
	}

	originalModel := req.Model
	var prepErr error
	req.Model, prepErr = s.tkPrepareGeminiMessagesForward(ctx, c, account, originalModel, req.Model)
	if prepErr != nil {
		return nil, prepErr
	}
	mappedModel, requestModel := resolveGeminiForwardModels(account, req.Model)
	ctx = withGeminiCodeAssistMappedModel(ctx, mappedModel)

	// Vertex 账号的响应由 antigravity 处理器渲染：思考内容、thoughtSignature 与缓存用量都会回传给客户端，
	// 非流式响应同样带思考内容；回给客户端的思考签名带 geminiVertexThinkingSignatureMarker。
	renderWithAntigravity := account.IsVertexServiceAccount()
	geminiReq, err := convertClaudeMessagesToGeminiRequest(body, mappedModel, true)
	if err != nil {
		return nil, s.writeClaudeError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
	}
	geminiReq = ensureGeminiFunctionCallThoughtSignatures(geminiReq)
	includeThoughts := (req.Stream || renderWithAntigravity) && claudeRequestEnablesThinking(body)
	geminiReq = applyGeminiCompatThinkingConfig(geminiReq, body, mappedModel, includeThoughts)
	originalClaudeBody := body
	geminiReq, imageCanvas, err := prepareGeminiWebImageCanvas(account, mappedModel, geminiReq)
	if err != nil {
		return nil, s.writeClaudeError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
	}
	if filteredBody, ferr := filterEmptyPartsFromGeminiRequest(geminiReq); ferr == nil {
		geminiReq = filteredBody
	}

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}

	var requestIDHeader string
	var buildReq func(ctx context.Context) (*http.Request, string, error)
	useUpstreamStream := req.Stream
	if account.Type == AccountTypeOAuth && !req.Stream && strings.TrimSpace(account.GetCredential("project_id")) != "" {
		// Code Assist's non-streaming generateContent may return no content; use streaming upstream and aggregate.
		useUpstreamStream = true
	}

	switch account.Type {
	case AccountTypeAPIKey:
		buildReq = func(ctx context.Context) (*http.Request, string, error) {
			apiKey := account.GetCredential("api_key")
			if strings.TrimSpace(apiKey) == "" {
				return nil, "", errors.New("gemini api_key not configured")
			}

			baseURL := account.GetGeminiBaseURL(geminicli.AIStudioBaseURL)
			normalizedBaseURL, err := s.validateUpstreamBaseURL(baseURL)
			if err != nil {
				return nil, "", err
			}

			action := "generateContent"
			if req.Stream {
				action = "streamGenerateContent"
			}
			fullURL := fmt.Sprintf("%s/v1beta/models/%s:%s", strings.TrimRight(normalizedBaseURL, "/"), requestModel, action)
			if req.Stream {
				fullURL += "?alt=sse"
			}
			fullURL = protocolExecutionURL(ctx, fullURL)

			restGeminiReq := normalizeGeminiRequestForAIStudio(geminiReq)
			upstreamReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, bytes.NewReader(restGeminiReq))
			if err != nil {
				return nil, "", err
			}
			upstreamReq.Header.Set("Content-Type", "application/json")
			upstreamReq.Header.Set("x-goog-api-key", apiKey)
			setGeminiWebAccountHeader(upstreamReq, account)
			return upstreamReq, "x-request-id", nil
		}
		requestIDHeader = "x-request-id"

	case AccountTypeOAuth:
		buildReq = func(ctx context.Context) (*http.Request, string, error) {
			if s.tokenProvider == nil {
				return nil, "", errors.New("gemini token provider not configured")
			}
			accessToken, err := s.tokenProvider.GetAccessToken(ctx, account)
			if err != nil {
				return nil, "", err
			}

			projectID := strings.TrimSpace(account.GetCredential("project_id"))

			action := "generateContent"
			if useUpstreamStream {
				action = "streamGenerateContent"
			}

			// Two modes for OAuth:
			// 1. With project_id -> Code Assist API (wrapped request)
			// 2. Without project_id -> AI Studio API (direct OAuth, like API key but with Bearer token)
			if projectID != "" {
				// Mode 1: Code Assist API
				baseURL, err := s.validateUpstreamBaseURL(geminicli.GeminiCliBaseURL)
				if err != nil {
					return nil, "", err
				}
				fullURL := fmt.Sprintf("%s/v1internal:%s", strings.TrimRight(baseURL, "/"), action)
				if useUpstreamStream {
					fullURL += "?alt=sse"
				}

				wrapped := map[string]any{
					"model":   mappedModel,
					"project": projectID,
				}
				var inner any
				if err := json.Unmarshal(geminiReq, &inner); err != nil {
					return nil, "", fmt.Errorf("failed to parse gemini request: %w", err)
				}
				wrapped["request"] = inner
				wrappedBytes, _ := json.Marshal(wrapped)

				upstreamReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, bytes.NewReader(wrappedBytes))
				if err != nil {
					return nil, "", err
				}
				upstreamReq.Header.Set("Content-Type", "application/json")
				upstreamReq.Header.Set("Authorization", "Bearer "+accessToken)
				upstreamReq.Header.Set("User-Agent", geminicli.GeminiCLIUserAgent)
				return upstreamReq, "x-request-id", nil
			} else {
				// Mode 2: AI Studio API with OAuth (like API key mode, but using Bearer token)
				baseURL := account.GetGeminiBaseURL(geminicli.AIStudioBaseURL)
				normalizedBaseURL, err := s.validateUpstreamBaseURL(baseURL)
				if err != nil {
					return nil, "", err
				}

				fullURL, err := buildGeminiAIStudioModelActionURL(normalizedBaseURL, mappedModel, action, useUpstreamStream)
				if err != nil {
					return nil, "", err
				}

				restGeminiReq := normalizeGeminiRequestForAIStudio(geminiReq)
				upstreamReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, bytes.NewReader(restGeminiReq))
				if err != nil {
					return nil, "", err
				}
				upstreamReq.Header.Set("Content-Type", "application/json")
				upstreamReq.Header.Set("Authorization", "Bearer "+accessToken)
				return upstreamReq, "x-request-id", nil
			}
		}
		requestIDHeader = "x-request-id"

	case AccountTypeServiceAccount:
		buildReq = func(ctx context.Context) (*http.Request, string, error) {
			action := "generateContent"
			if req.Stream {
				action = "streamGenerateContent"
			}
			fullURL, err := buildVertexGeminiAccountURL(account, mappedModel, action, req.Stream, "")
			if err != nil {
				return nil, "", err
			}
			fullURL = protocolExecutionURL(ctx, fullURL)

			restGeminiReq := normalizeGeminiRequestForAIStudio(geminiReq)
			upstreamReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, bytes.NewReader(restGeminiReq))
			if err != nil {
				return nil, "", err
			}
			upstreamReq.Header.Set("Content-Type", "application/json")
			if err := setVertexGeminiAuth(ctx, upstreamReq, account, s.tokenProvider); err != nil {
				return nil, "", err
			}
			return upstreamReq, "x-request-id", nil
		}
		requestIDHeader = "x-request-id"

	default:
		return nil, fmt.Errorf("unsupported account type: %s", account.Type)
	}

	callerCtx := ctx
	var firstOutputGuard *streamFirstOutputGuard
	streamAttemptCtx := ctx
	if req.Stream {
		base := context.WithoutCancel(ctx)
		budget := resolveStreamFirstOutputTimeout(s.cfg, geminiBodyStreamFirstOutputHighEffort(body))
		RecordOpsFirstOutputBudget(c, account, budget, streamFirstOutputBudgetReason(geminiBodyStreamFirstOutputHighEffort(body)))
		streamAttemptCtx, firstOutputGuard = armStreamFirstOutputGuard(base, budget)
	}

	// TK: non-stream attempts outlive a client disconnect (bounded transport
	// drain) so usage Google already billed is still recorded.
	nonStreamCtx, releaseNonStreamCtx := tkGeminiNonStreamUpstreamContext(ctx, req.Stream)
	defer releaseNonStreamCtx()

	var resp *http.Response
	signatureRetryStage := 0
	maxAttempts := s.geminiMaxAttemptsPerAccount()
	// 签名降级重发不占用同号重试次数：每进入一个降级阶段，循环上限随之顺延一次。
	for attempt := 1; attempt <= maxAttempts+signatureRetryStage; attempt++ {
		if err := tkGeminiCallerGoneBeforeRetry(callerCtx, attempt); err != nil {
			return nil, err
		}
		doCtx := nonStreamCtx
		if req.Stream {
			doCtx = streamAttemptCtx
		}
		upstreamReq, idHeader, err := buildReq(doCtx)
		if err != nil {
			if foErr := streamFirstOutputFailoverIfBudgetFired(c, firstOutputGuard, streamAttemptCtx, callerCtx); foErr != nil {
				return nil, foErr
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, err
			}
			if failoverErr := s.handleVertexServiceAccountNotFound(ctx, c, account, err); failoverErr != nil {
				return nil, failoverErr
			}
			// Local build error: don't retry.
			if strings.Contains(err.Error(), "missing project_id") {
				return nil, s.writeClaudeError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
			}
			return nil, s.writeClaudeError(c, http.StatusBadGateway, "upstream_error", err.Error())
		}
		requestIDHeader = idHeader

		hwka := s.beginHeaderWaitKeepalive(c, req.Stream)
		resp, err = s.httpUpstream.Do(upstreamReq, proxyURL, account.ID, account.Concurrency)
		hwka.stop()
		if err != nil {
			if foErr := streamFirstOutputFailoverIfBudgetFired(c, firstOutputGuard, streamAttemptCtx, callerCtx); foErr != nil {
				return nil, foErr
			}
			return nil, s.handleUpstreamTransportError(ctx, c, account, err)
		}

		// Special-case: signature/thought_signature validation errors are not transient, but may be fixed by
		// downgrading Claude thinking/tool history to plain text (conservative two-stage retry).
		if resp.StatusCode == http.StatusBadRequest && signatureRetryStage < 2 {
			respBody := s.readUpstreamErrorBody(resp)
			_ = resp.Body.Close()

			if isGeminiSignatureRelatedError(respBody) {
				upstreamReqID := resp.Header.Get(requestIDHeader)
				if upstreamReqID == "" {
					upstreamReqID = resp.Header.Get("x-goog-request-id")
				}
				upstreamMsg := strings.TrimSpace(extractUpstreamErrorMessage(respBody))
				upstreamMsg = sanitizeUpstreamErrorMessage(upstreamMsg)
				upstreamDetail := ""
				if s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody {
					maxBytes := s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes
					if maxBytes <= 0 {
						maxBytes = 2048
					}
					upstreamDetail = truncateString(string(respBody), maxBytes)
				}
				appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
					ProxyID:            opsUpstreamProxyID(account),
					ProxyName:          opsUpstreamProxyName(account),
					Platform:           account.Platform,
					AccountID:          account.ID,
					AccountName:        account.Name,
					UpstreamStatusCode: resp.StatusCode,
					UpstreamRequestID:  upstreamReqID,
					Kind:               "signature_error",
					Message:            upstreamMsg,
					Detail:             upstreamDetail,
				})

				var strippedClaudeBody []byte
				stageName := ""
				// 降级函数会把思考块改写成正文，Gemini 侧先删掉历史思考块再降级。
				retrySourceBody := dropClaudeHistoryThinkingBlocks(originalClaudeBody)
				// 路径说明：本处上游是 Gemini，但被剥离的 body 是 Anthropic 格式。传 originalModel
				// （客户端原 Anthropic model）而非 mappedModel（上游 Gemini model），让剥离逻辑按
				// 客户端请求的 Anthropic 子协议族判定（详见 ResolveThinkingProtocol 文档）。
				// thinkingRefModelForAnthropicCompat names the deliberate choice of
				// originalModel over mappedModel on this Anthropic-shape→Gemini-backend
				// path, so an upstream merge cannot silently swap it (see
				// thinking_ref_model_tk.go).
				compatRefModel := thinkingRefModelForAnthropicCompat(originalModel)
				switch signatureRetryStage {
				case 0:
					// Stage 1: disable thinking + thinking->text
					strippedClaudeBody = FilterThinkingBlocksForRetry(retrySourceBody, compatRefModel)
					stageName = "thinking-only"
					signatureRetryStage = 1
				default:
					// Stage 2: additionally downgrade tool_use/tool_result blocks to text
					strippedClaudeBody = FilterSignatureSensitiveBlocksForRetry(retrySourceBody, compatRefModel)
					stageName = "thinking+tools"
					signatureRetryStage = 2
				}
				retryGeminiReq, txErr := convertClaudeMessagesToGeminiRequest(strippedClaudeBody, mappedModel, true)
				if txErr == nil {
					logger.LegacyPrintf("service.gemini_messages_compat", "Gemini account %d: detected signature-related 400, retrying with downgraded Claude blocks (%s)", account.ID, stageName)
					// 降级只改写历史块，思考参数沿用客户端原始请求。
					geminiReq = applyGeminiCompatThinkingConfig(retryGeminiReq, originalClaudeBody, mappedModel, includeThoughts)
					sleepGeminiBackoff(1)
					continue
				}
			}

			// Restore body for downstream error handling.
			resp = &http.Response{
				StatusCode: http.StatusBadRequest,
				Header:     resp.Header.Clone(),
				Body:       io.NopCloser(bytes.NewReader(respBody)),
			}
			break
		}

		// 错误策略优先：匹配则跳过重试直接处理。
		if matched, rebuilt := s.checkErrorPolicyInLoop(ctx, account, resp, req.Model); matched {
			resp = rebuilt
			break
		} else {
			resp = rebuilt
		}

		if resp.StatusCode >= 400 && s.shouldRetryGeminiUpstreamError(account, resp.StatusCode) {
			respBody := s.readUpstreamErrorBody(resp)
			_ = resp.Body.Close()
			// Don't treat insufficient-scope as transient.
			if resp.StatusCode == 403 && isGeminiInsufficientScope(resp.Header, respBody) {
				resp = &http.Response{
					StatusCode: resp.StatusCode,
					Header:     resp.Header.Clone(),
					Body:       io.NopCloser(bytes.NewReader(respBody)),
				}
				break
			}
			if resp.StatusCode == 429 {
				// Mark as rate-limited early so concurrent requests avoid this account.
				s.handleGeminiUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody)
			}
			retryAttempt := attempt - signatureRetryStage
			if retryAttempt < maxAttempts {
				upstreamReqID := resp.Header.Get(requestIDHeader)
				if upstreamReqID == "" {
					upstreamReqID = resp.Header.Get("x-goog-request-id")
				}
				upstreamMsg := strings.TrimSpace(extractUpstreamErrorMessage(respBody))
				upstreamMsg = sanitizeUpstreamErrorMessage(upstreamMsg)
				upstreamDetail := ""
				if s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody {
					maxBytes := s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes
					if maxBytes <= 0 {
						maxBytes = 2048
					}
					upstreamDetail = truncateString(string(respBody), maxBytes)
				}
				appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
					ProxyID:            opsUpstreamProxyID(account),
					ProxyName:          opsUpstreamProxyName(account),
					Platform:           account.Platform,
					AccountID:          account.ID,
					AccountName:        account.Name,
					UpstreamStatusCode: resp.StatusCode,
					UpstreamRequestID:  upstreamReqID,
					Kind:               "retry",
					Message:            upstreamMsg,
					Detail:             upstreamDetail,
				})

				logger.LegacyPrintf("service.gemini_messages_compat", "Gemini account %d: upstream status %d, retry %d/%d", account.ID, resp.StatusCode, retryAttempt, maxAttempts)
				sleepGeminiBackoff(retryAttempt)
				continue
			}
			// Final attempt: surface the upstream error body (mapped below) instead of a generic retry error.
			resp = &http.Response{
				StatusCode: resp.StatusCode,
				Header:     resp.Header.Clone(),
				Body:       io.NopCloser(bytes.NewReader(respBody)),
			}
			break
		}

		break
	}
	defer func() { _ = resp.Body.Close() }()
	if err := imageCanvas.apply(ctx, resp); err != nil {
		return nil, s.writeClaudeError(c, http.StatusBadGateway, "api_error", "Gemini Web image processing failed; generation was not retried")
	}

	if resp.StatusCode >= 400 {
		respBody := s.readUpstreamErrorBody(resp)
		if geminiWebMissingAccountReferenceClientFault(account, resp.StatusCode, respBody) {
			appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
				ProxyID:            opsUpstreamProxyID(account),
				ProxyName:          opsUpstreamProxyName(account),
				Platform:           account.Platform,
				AccountID:          account.ID,
				AccountName:        account.Name,
				UpstreamStatusCode: resp.StatusCode,
				UpstreamRequestID:  resp.Header.Get(requestIDHeader),
				Kind:               "http_error",
				Message:            "Missing Gemini Web account reference",
			})
			return nil, s.writeClaudeError(c, http.StatusBadRequest, "invalid_request_error", "Missing Gemini Web account reference")
		}
		// 统一错误策略：自定义错误码 + 临时不可调度。内部 Antigravity
		// relay 空池已在重试循环内分类并计数，不能再落入 pool_mode skipped。
		// TK: ErrorPolicy switch — see gemini_messages_compat_service_tk_error_policy.go
		upstreamReqID := resp.Header.Get(requestIDHeader)
		if upstreamReqID == "" {
			upstreamReqID = resp.Header.Get("x-goog-request-id")
		}
		if err, handled := s.writeGeminiCachedContentNotFound(c, resp.StatusCode, respBody); handled {
			return nil, err
		}
		if policyErr, handled := s.tkApplyGeminiErrorPolicy(ctx, c, account, resp, respBody, upstreamReqID, false, geminiErrorPolicyClientClaude); handled {
			return nil, policyErr
		}

		{
			s.handleGeminiUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody)
		}
		if resp.StatusCode == http.StatusForbidden && googleGeneric403StopsFailover(ctx) {
			return nil, s.writeGoogleGeneric403Passthrough(c, account, resp.StatusCode, upstreamReqID, respBody)
		}
		// 精确匹配服务端配置类 400 错误，触发 failover + 临时封禁
		if resp.StatusCode == http.StatusBadRequest {
			msg400 := strings.ToLower(strings.TrimSpace(extractUpstreamErrorMessage(respBody)))
			semantic := googleGatewayFailureSemantic(resp.StatusCode, msg400)
			if semantic != gatewayFailureSemanticUnclassified && classifyGatewayFailover(gatewayFailoverObservation{
				Profile: gatewayFailoverProfileGoogle, Semantic: semantic, StatusCode: resp.StatusCode,
			}).RetryNextAccount {
				upstreamMsg := sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(respBody)))
				upstreamDetail := ""
				if s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody {
					maxBytes := s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes
					if maxBytes <= 0 {
						maxBytes = 2048
					}
					upstreamDetail = truncateString(string(respBody), maxBytes)
				}
				log.Printf("[Gemini] status=400 google_config_error failover=true upstream_message=%q account=%d", upstreamMsg, account.ID)
				appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
					ProxyID:            opsUpstreamProxyID(account),
					ProxyName:          opsUpstreamProxyName(account),
					Platform:           account.Platform,
					AccountID:          account.ID,
					AccountName:        account.Name,
					UpstreamStatusCode: resp.StatusCode,
					UpstreamRequestID:  upstreamReqID,
					Kind:               "failover",
					Message:            upstreamMsg,
					Detail:             upstreamDetail,
				})
				return nil, applyGatewayFailoverSemantic(&UpstreamFailoverError{
					StatusCode: resp.StatusCode, ResponseBody: respBody,
					RetryableOnSameAccount: !isModelCapabilityFailureMessage(msg400) &&
						!isGoogleUserLocationUnsupported(msg400),
				}, gatewayFailoverProfileGoogle, semantic)
			}
		}
		if s.shouldFailoverGeminiUpstreamError(resp.StatusCode) {
			upstreamMsg := strings.TrimSpace(extractUpstreamErrorMessage(respBody))
			upstreamMsg = sanitizeUpstreamErrorMessage(upstreamMsg)
			upstreamDetail := ""
			if s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody {
				maxBytes := s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes
				if maxBytes <= 0 {
					maxBytes = 2048
				}
				upstreamDetail = truncateString(string(respBody), maxBytes)
			}
			appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
				ProxyID:            opsUpstreamProxyID(account),
				ProxyName:          opsUpstreamProxyName(account),
				Platform:           account.Platform,
				AccountID:          account.ID,
				AccountName:        account.Name,
				UpstreamStatusCode: resp.StatusCode,
				UpstreamRequestID:  upstreamReqID,
				Kind:               "failover",
				Message:            upstreamMsg,
				Detail:             upstreamDetail,
			})
			return nil, newUpstreamFailoverError(resp.StatusCode, resp.Header, respBody)
		}
		return nil, s.writeGeminiMappedError(c, account, resp.StatusCode, upstreamReqID, respBody)
	}

	requestID := resp.Header.Get(requestIDHeader)
	if requestID == "" {
		requestID = resp.Header.Get("x-goog-request-id")
	}
	if requestID != "" {
		c.Header("x-request-id", requestID)
	}

	var usage *ClaudeUsage
	var responseErr error
	var firstTokenMs *int
	var clientDisconnect, streamFinished bool
	if req.Stream {
		var streamRes *geminiStreamResult
		if renderWithAntigravity {
			streamRes, err = s.handleStreamingResponseWithAntigravity(c, resp, startTime, originalModel)
		} else {
			streamRes, err = s.handleStreamingResponse(c, resp, startTime, originalModel, firstOutputGuard, streamAttemptCtx)
		}
		if streamRes == nil {
			return nil, err
		}
		responseErr = err
		usage = streamRes.usage
		firstTokenMs = streamRes.firstTokenMs
		clientDisconnect, streamFinished = streamRes.clientDisconnect, streamRes.finished
	} else {
		if useUpstreamStream {
			collected, usageObj, internalThinkingBlocks, err := collectGeminiSSE(resp.Body, true, s.cfg)
			if err != nil {
				return nil, s.writeClaudeError(c, http.StatusBadGateway, "upstream_error", "Failed to read upstream stream")
			}
			if len(internalThinkingBlocks) > 0 {
				c.Set("ops_gemini_internal_thinking_blocks", internalThinkingBlocks)
			}
			collectedBytes, _ := json.Marshal(collected)
			s.markGeminiCompatPolicySignal(c, collectedBytes, false)
			upstreamResponseModelObserverFromContext(c).ObserveGemini(collectedBytes)
			observeGeminiImageOutputs(c, collectedBytes)
			stashGeminiWebEstimateResponseBody(c, collectedBytes)
			if err := validateGeminiCompatImageResponse(collected); err != nil {
				return nil, s.writeClaudeError(c, http.StatusBadGateway, "upstream_error", err.Error())
			}
			if err := requireGeminiImageModelOutput(originalModel, collected); err != nil {
				setOpsUpstreamError(c, http.StatusBadGateway, err.Error(), summarizeGeminiEmptyImageBody(collectedBytes))
				return nil, &UpstreamFailoverError{
					StatusCode:             http.StatusBadGateway,
					ResponseBody:           collectedBytes,
					RetryableOnSameAccount: true,
				}
			}
			claudeResp, usageObj2 := convertGeminiToClaudeMessage(collected, originalModel, collectedBytes)
			c.JSON(http.StatusOK, claudeResp)
			usage = usageObj2
			if usageObj != nil && (usageObj.InputTokens > 0 || usageObj.OutputTokens > 0) {
				usage = usageObj
			}
		} else {
			usage, err = s.handleNonStreamingResponse(c, resp, originalModel, renderWithAntigravity)
			if err != nil {
				return nil, err
			}
		}
	}

	if usage == nil {
		usage = &ClaudeUsage{}
	}
	tkGeminiMarkClientGoneAfterNonStream(c, callerCtx, req.Stream)

	// 图片生成计费
	imageInputSize := s.extractImageInputSize(body)
	imageSize := normalizeOpenAIImageSizeTier(imageInputSize)
	imageCount := resolveGeminiImageCount(c, originalModel, mappedModel)
	if clientDisconnect && !streamFinished {
		imageCount = 0
	}

	result := &ForwardResult{
		RequestID:                     requestID,
		UpstreamHeaders:               resp.Header,
		Usage:                         *usage,
		ClientDisconnect:              clientDisconnect,
		Model:                         originalModel,
		UpstreamModel:                 mappedModel,
		UpstreamResponseModel:         observedUpstreamResponseModel(c),
		UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
		Stream:                        req.Stream,
		Duration:                      time.Since(startTime),
		FirstTokenMs:                  firstTokenMs,
		ReasoningEffort:               extractGeminiReasoningEffortFromBody(geminiReq),
		ImageEndpoint:                 imageCount > 0,
		ImageCount:                    imageCount,
		ImageSize:                     imageSize,
		ImageInputSize:                imageInputSize,
		UpstreamPriceMultiplier:       VertexUpstreamPriceMultiplier(account, mappedModel, ""),
	}
	applyGeminiWebTextUsageEstimate(c, account, result, geminiReq, responseErr)
	return result, responseErr
}

func isGeminiSignatureRelatedError(respBody []byte) bool {
	msg := strings.ToLower(strings.TrimSpace(extractAntigravityErrorMessage(respBody)))
	if msg == "" {
		msg = strings.ToLower(string(respBody))
	}
	return strings.Contains(msg, "thought_signature") || strings.Contains(msg, "signature")
}

func (s *GeminiMessagesCompatService) ForwardNative(ctx context.Context, c *gin.Context, account *Account, originalModel string, action string, stream bool, body []byte) (*ForwardResult, error) {
	prepared, err := antigravityPrepareRemoteMedia(ctx, account, action, body)
	if err != nil {
		return nil, err
	}
	body = prepared
	ctx = bindGoogleGeneric403Request(c, ctx)
	beginUpstreamResponseModelObservation(c)
	beginGeminiImageOutputObservation(c)
	startTime := time.Now()

	if strings.TrimSpace(originalModel) == "" {
		return nil, s.writeGoogleError(c, http.StatusBadRequest, "Missing model in URL")
	}
	if strings.TrimSpace(action) == "" {
		return nil, s.writeGoogleError(c, http.StatusBadRequest, "Missing action in URL")
	}
	if len(body) == 0 {
		return nil, s.writeGoogleError(c, http.StatusBadRequest, "Request body is empty")
	}

	// 过滤掉 parts 为空的消息（Gemini API 不接受空 parts）
	if filteredBody, err := filterEmptyPartsFromGeminiRequest(body); err == nil {
		body = filteredBody
	}

	switch action {
	case "generateContent", "streamGenerateContent", "countTokens":
		// ok
	default:
		return nil, s.writeGoogleError(c, http.StatusNotFound, "Unsupported action: "+action)
	}

	// Some Gemini upstreams validate tool call parts strictly; ensure any `functionCall` part includes a
	// `thoughtSignature` to avoid frequent INVALID_ARGUMENT 400s.
	body = ensureGeminiFunctionCallThoughtSignatures(body)

	mappedModel, requestModel := resolveGeminiForwardModels(account, originalModel)
	if account.Type == AccountTypeServiceAccount && (strings.HasPrefix(mappedModel, "gemini-3.") || strings.HasPrefix(mappedModel, "gemini-3-")) && action != "countTokens" {
		body = tkNormalizeGeminiFunctionResponseImages(body)
	}
	if err := s.tkPrepareGeminiNativeForward(ctx, c, account, originalModel, action); err != nil {
		return nil, err
	}
	ctx = withGeminiCodeAssistMappedModel(ctx, mappedModel)
	originalNativeBody := body
	body, imageCanvas, canvasErr := prepareGeminiWebImageCanvas(account, mappedModel, body)
	if canvasErr != nil {
		return nil, s.writeGoogleError(c, http.StatusBadRequest, canvasErr.Error())
	}

	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}

	useUpstreamStream := stream
	upstreamAction := action
	if account.Type == AccountTypeOAuth && !stream && action == "generateContent" && strings.TrimSpace(account.GetCredential("project_id")) != "" {
		// Code Assist's non-streaming generateContent may return no content; use streaming upstream and aggregate.
		useUpstreamStream = true
		upstreamAction = "streamGenerateContent"
	}
	forceAIStudio := action == "countTokens"

	var requestIDHeader string
	var buildReq func(ctx context.Context) (*http.Request, string, error)
	// cachedContentLocation 是 Vertex 账号请求引用的显式缓存所在区域，未引用时为空。
	var cachedContentLocation string

	switch account.Type {
	case AccountTypeAPIKey:
		buildReq = func(ctx context.Context) (*http.Request, string, error) {
			apiKey := account.GetCredential("api_key")
			if strings.TrimSpace(apiKey) == "" {
				return nil, "", errors.New("gemini api_key not configured")
			}

			baseURL := account.GetGeminiBaseURL(geminicli.AIStudioBaseURL)
			normalizedBaseURL, err := s.validateUpstreamBaseURL(baseURL)
			if err != nil {
				return nil, "", err
			}

			fullURL := fmt.Sprintf("%s/v1beta/models/%s:%s", strings.TrimRight(normalizedBaseURL, "/"), requestModel, upstreamAction)
			if useUpstreamStream {
				fullURL += "?alt=sse"
			}
			fullURL = protocolExecutionURL(ctx, fullURL)

			upstreamReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, bytes.NewReader(body))
			if err != nil {
				return nil, "", err
			}
			upstreamReq.Header.Set("Content-Type", "application/json")
			upstreamReq.Header.Set("x-goog-api-key", apiKey)
			setGeminiWebAccountHeader(upstreamReq, account)
			return upstreamReq, "x-request-id", nil
		}
		requestIDHeader = "x-request-id"

	case AccountTypeOAuth:
		buildReq = func(ctx context.Context) (*http.Request, string, error) {
			if s.tokenProvider == nil {
				return nil, "", errors.New("gemini token provider not configured")
			}
			accessToken, err := s.tokenProvider.GetAccessToken(ctx, account)
			if err != nil {
				return nil, "", err
			}

			projectID := strings.TrimSpace(account.GetCredential("project_id"))

			// Two modes for OAuth:
			// 1. With project_id -> Code Assist API (wrapped request)
			// 2. Without project_id -> AI Studio API (direct OAuth, like API key but with Bearer token)
			if projectID != "" && !forceAIStudio {
				// Mode 1: Code Assist API
				baseURL, err := s.validateUpstreamBaseURL(geminicli.GeminiCliBaseURL)
				if err != nil {
					return nil, "", err
				}
				fullURL := fmt.Sprintf("%s/v1internal:%s", strings.TrimRight(baseURL, "/"), upstreamAction)
				if useUpstreamStream {
					fullURL += "?alt=sse"
				}

				wrapped := map[string]any{
					"model":   mappedModel,
					"project": projectID,
				}
				var inner any
				if err := json.Unmarshal(body, &inner); err != nil {
					return nil, "", fmt.Errorf("failed to parse gemini request: %w", err)
				}
				wrapped["request"] = inner
				wrappedBytes, _ := json.Marshal(wrapped)

				upstreamReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, bytes.NewReader(wrappedBytes))
				if err != nil {
					return nil, "", err
				}
				upstreamReq.Header.Set("Content-Type", "application/json")
				upstreamReq.Header.Set("Authorization", "Bearer "+accessToken)
				upstreamReq.Header.Set("User-Agent", geminicli.GeminiCLIUserAgent)
				return upstreamReq, "x-request-id", nil
			} else {
				// Mode 2: AI Studio API with OAuth (like API key mode, but using Bearer token)
				baseURL := account.GetGeminiBaseURL(geminicli.AIStudioBaseURL)
				normalizedBaseURL, err := s.validateUpstreamBaseURL(baseURL)
				if err != nil {
					return nil, "", err
				}

				fullURL, err := buildGeminiAIStudioModelActionURL(normalizedBaseURL, mappedModel, upstreamAction, useUpstreamStream)
				if err != nil {
					return nil, "", err
				}

				upstreamReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, bytes.NewReader(body))
				if err != nil {
					return nil, "", err
				}
				upstreamReq.Header.Set("Content-Type", "application/json")
				upstreamReq.Header.Set("Authorization", "Bearer "+accessToken)
				return upstreamReq, "x-request-id", nil
			}
		}
		requestIDHeader = "x-request-id"

	case AccountTypeServiceAccount:
		cachedContentLocation = geminiCachedContentLocationInBody(body)
		buildReq = func(ctx context.Context) (*http.Request, string, error) {
			fullURL, err := buildVertexGeminiAccountURL(account, mappedModel, upstreamAction, useUpstreamStream, cachedContentLocation)
			if err != nil {
				return nil, "", err
			}
			fullURL = protocolExecutionURL(ctx, fullURL)

			upstreamReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, bytes.NewReader(body))
			if err != nil {
				return nil, "", err
			}
			upstreamReq.Header.Set("Content-Type", "application/json")
			if err := setVertexGeminiAuth(ctx, upstreamReq, account, s.tokenProvider); err != nil {
				return nil, "", err
			}
			return upstreamReq, "x-request-id", nil
		}
		requestIDHeader = "x-request-id"

	default:
		return nil, s.writeGoogleError(c, http.StatusBadGateway, "Unsupported account type: "+account.Type)
	}

	callerCtx := ctx
	var firstOutputGuard *streamFirstOutputGuard
	streamAttemptCtx := ctx
	if stream {
		base := context.WithoutCancel(ctx)
		budget := resolveStreamFirstOutputTimeout(s.cfg, geminiBodyStreamFirstOutputHighEffort(body))
		RecordOpsFirstOutputBudget(c, account, budget, streamFirstOutputBudgetReason(geminiBodyStreamFirstOutputHighEffort(body)))
		streamAttemptCtx, firstOutputGuard = armStreamFirstOutputGuard(base, budget)
	}

	// TK: see Forward; countTokens keeps the caller context.
	nonStreamCtx, releaseNonStreamCtx := tkGeminiNonStreamUpstreamContext(ctx, stream || action == "countTokens")
	defer releaseNonStreamCtx()

	var resp *http.Response
	signatureRetried := false
	signatureRetryStage := 0
	maxAttempts := s.geminiMaxAttemptsPerAccount()
	for attempt := 1; attempt <= maxAttempts+signatureRetryStage; attempt++ {
		if err := tkGeminiCallerGoneBeforeRetry(callerCtx, attempt); err != nil {
			return nil, err
		}
		doCtx := nonStreamCtx
		if stream {
			doCtx = streamAttemptCtx
		}
		upstreamReq, idHeader, err := buildReq(doCtx)
		if err != nil {
			if foErr := streamFirstOutputFailoverIfBudgetFired(c, firstOutputGuard, streamAttemptCtx, callerCtx); foErr != nil {
				return nil, foErr
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, err
			}
			if failoverErr := s.handleVertexServiceAccountNotFound(ctx, c, account, err); failoverErr != nil {
				return nil, failoverErr
			}
			// Local build error: don't retry.
			if strings.Contains(err.Error(), "missing project_id") {
				return nil, s.writeGoogleError(c, http.StatusBadRequest, err.Error())
			}
			return nil, s.writeGoogleError(c, http.StatusBadGateway, err.Error())
		}
		requestIDHeader = idHeader

		hwka := s.beginGeminiNativeHeaderWaitKeepalive(c, stream)
		resp, err = s.httpUpstream.Do(upstreamReq, proxyURL, account.ID, account.Concurrency)
		hwka.stop()
		if err != nil {
			if foErr := streamFirstOutputFailoverIfBudgetFired(c, firstOutputGuard, streamAttemptCtx, callerCtx); foErr != nil {
				return nil, foErr
			}
			transportErr := s.handleUpstreamTransportError(ctx, c, account, err)
			// countTokens 不因上游链路故障而失败：本地估算兜底，不换号。
			var failoverErr *UpstreamFailoverError
			if action == "countTokens" && errors.As(transportErr, &failoverErr) {
				estimated := estimateGeminiCountTokens(body)
				c.JSON(http.StatusOK, map[string]any{"totalTokens": estimated})
				return &ForwardResult{
					RequestID:     "",
					Usage:         ClaudeUsage{},
					Model:         originalModel,
					UpstreamModel: mappedModel,
					Stream:        false,
					Duration:      time.Since(startTime),
					FirstTokenMs:  nil,
				}, nil
			}
			return nil, transportErr
		}

		// TK: recover stale native signatures once, before a terminal error policy.
		// Like Forward's signature stages, the repair gets its own iteration and
		// does not consume the configurable same-account retry budget.
		if !signatureRetried && action != "countTokens" {
			if repaired, retry := s.tkRepairGeminiNativeSignature(c, account, resp, body); retry {
				body = repaired
				signatureRetried = true
				signatureRetryStage = 1
				continue
			}
		}

		// 错误策略优先：匹配则跳过重试直接处理。
		if matched, rebuilt := s.checkErrorPolicyInLoop(ctx, account, resp, originalModel); matched {
			resp = rebuilt
			break
		} else {
			resp = rebuilt
		}

		if resp.StatusCode >= 400 && s.shouldRetryGeminiUpstreamError(account, resp.StatusCode) {
			respBody := s.readUpstreamErrorBody(resp)
			_ = resp.Body.Close()
			// Don't treat insufficient-scope as transient.
			if resp.StatusCode == 403 && isGeminiInsufficientScope(resp.Header, respBody) {
				resp = &http.Response{
					StatusCode: resp.StatusCode,
					Header:     resp.Header.Clone(),
					Body:       io.NopCloser(bytes.NewReader(respBody)),
				}
				break
			}
			if resp.StatusCode == 429 {
				s.handleGeminiUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody)
			}
			retryAttempt := attempt - signatureRetryStage
			if retryAttempt < maxAttempts {
				upstreamReqID := resp.Header.Get(requestIDHeader)
				if upstreamReqID == "" {
					upstreamReqID = resp.Header.Get("x-goog-request-id")
				}
				upstreamMsg := strings.TrimSpace(extractUpstreamErrorMessage(respBody))
				upstreamMsg = sanitizeUpstreamErrorMessage(upstreamMsg)
				upstreamDetail := ""
				if s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody {
					maxBytes := s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes
					if maxBytes <= 0 {
						maxBytes = 2048
					}
					upstreamDetail = truncateString(string(respBody), maxBytes)
				}
				appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
					ProxyID:            opsUpstreamProxyID(account),
					ProxyName:          opsUpstreamProxyName(account),
					Platform:           account.Platform,
					AccountID:          account.ID,
					AccountName:        account.Name,
					UpstreamStatusCode: resp.StatusCode,
					UpstreamRequestID:  upstreamReqID,
					Kind:               "retry",
					Message:            upstreamMsg,
					Detail:             upstreamDetail,
				})

				logger.LegacyPrintf("service.gemini_messages_compat", "Gemini account %d: upstream status %d, retry %d/%d", account.ID, resp.StatusCode, retryAttempt, maxAttempts)
				sleepGeminiBackoff(retryAttempt)
				continue
			}
			if action == "countTokens" {
				estimated := estimateGeminiCountTokens(body)
				c.JSON(http.StatusOK, map[string]any{"totalTokens": estimated})
				return &ForwardResult{
					RequestID:     "",
					Usage:         ClaudeUsage{},
					Model:         originalModel,
					UpstreamModel: mappedModel,
					Stream:        false,
					Duration:      time.Since(startTime),
					FirstTokenMs:  nil,
				}, nil
			}
			// Final attempt: surface the upstream error body (passed through below) instead of a generic retry error.
			resp = &http.Response{
				StatusCode: resp.StatusCode,
				Header:     resp.Header.Clone(),
				Body:       io.NopCloser(bytes.NewReader(respBody)),
			}
			break
		}

		break
	}
	defer func() { _ = resp.Body.Close() }()
	if err := imageCanvas.apply(ctx, resp); err != nil {
		return nil, s.writeGoogleError(c, http.StatusBadGateway, "Gemini Web image processing failed; generation was not retried")
	}

	requestID := resp.Header.Get(requestIDHeader)
	if requestID == "" {
		requestID = resp.Header.Get("x-goog-request-id")
	}
	if requestID != "" {
		c.Header("x-request-id", requestID)
	}

	isOAuth := account.Type == AccountTypeOAuth

	if resp.StatusCode >= 400 {
		respBody := s.readUpstreamErrorBody(resp)
		if geminiWebMissingAccountReferenceClientFault(account, resp.StatusCode, respBody) {
			appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
				ProxyID:            opsUpstreamProxyID(account),
				ProxyName:          opsUpstreamProxyName(account),
				Platform:           account.Platform,
				AccountID:          account.ID,
				AccountName:        account.Name,
				UpstreamStatusCode: resp.StatusCode,
				UpstreamRequestID:  requestID,
				Kind:               "http_error",
				Message:            "Missing Gemini Web account reference",
			})
			return nil, s.writeGoogleError(c, http.StatusBadRequest, "Missing Gemini Web account reference")
		}
		// 上游网关的限流 / 不可用只针对其持有缓存的账号：不改本账号状态，按池模式配置同账号重试，用尽后透传。
		// （引用缓存不存在由下方 TK writeGeminiCachedContentNotFound 统一处理。）
		if isGeminiBoundCacheUpstreamPassthrough(ctx, account, resp.StatusCode) {
			return nil, s.boundCacheUpstreamPassthroughError(c, account, resp.StatusCode, respBody, requestID)
		}
		// Best-effort fallback for OAuth tokens missing AI Studio scopes when calling countTokens.
		// This avoids Gemini SDKs failing hard during preflight token counting.
		// Checked before error policy so it always works regardless of custom error codes.
		if action == "countTokens" && isOAuth && isGeminiInsufficientScope(resp.Header, respBody) {
			estimated := estimateGeminiCountTokens(body)
			c.JSON(http.StatusOK, map[string]any{"totalTokens": estimated})
			return &ForwardResult{
				RequestID:       requestID,
				UpstreamHeaders: resp.Header,
				Usage:           ClaudeUsage{},
				Model:           originalModel,
				UpstreamModel:   mappedModel,
				Stream:          false,
				Duration:        time.Since(startTime),
				FirstTokenMs:    nil,
			}, nil
		}

		if err, handled := s.writeGeminiCachedContentNotFound(c, resp.StatusCode, respBody); handled {
			return nil, err
		}
		// 统一错误策略：自定义错误码 + 临时不可调度。内部 Antigravity
		// relay 空池已在重试循环内分类并计数，不能再落入 pool_mode skipped。
		// TK: ErrorPolicy switch — see gemini_messages_compat_service_tk_error_policy.go
		if policyErr, handled := s.tkApplyGeminiErrorPolicy(ctx, c, account, resp, respBody, requestID, isOAuth, geminiErrorPolicyClientNative); handled {
			return nil, policyErr
		}

		{
			s.handleGeminiUpstreamError(ctx, account, resp.StatusCode, resp.Header, respBody)
		}
		if resp.StatusCode == http.StatusForbidden && googleGeneric403StopsFailover(ctx) {
			return nil, s.writeGeminiNativeUpstreamError(c, account, resp, respBody, requestID, isOAuth)
		}
		// 精确匹配服务端配置类 400 错误，触发 failover + 临时封禁
		if resp.StatusCode == http.StatusBadRequest {
			msg400 := strings.ToLower(strings.TrimSpace(extractUpstreamErrorMessage(respBody)))
			semantic := googleGatewayFailureSemantic(resp.StatusCode, msg400)
			if semantic != gatewayFailureSemanticUnclassified && classifyGatewayFailover(gatewayFailoverObservation{
				Profile: gatewayFailoverProfileGoogle, Semantic: semantic, StatusCode: resp.StatusCode,
			}).RetryNextAccount {
				evBody := unwrapIfNeeded(isOAuth, respBody)
				upstreamMsg := sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(evBody)))
				upstreamDetail := ""
				if s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody {
					maxBytes := s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes
					if maxBytes <= 0 {
						maxBytes = 2048
					}
					upstreamDetail = truncateString(string(evBody), maxBytes)
				}
				log.Printf("[Gemini] status=400 google_config_error failover=true upstream_message=%q account=%d", upstreamMsg, account.ID)
				appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
					ProxyID:            opsUpstreamProxyID(account),
					ProxyName:          opsUpstreamProxyName(account),
					Platform:           account.Platform,
					AccountID:          account.ID,
					AccountName:        account.Name,
					UpstreamStatusCode: resp.StatusCode,
					UpstreamRequestID:  requestID,
					Kind:               "failover",
					Message:            upstreamMsg,
					Detail:             upstreamDetail,
				})
				return nil, applyGatewayFailoverSemantic(&UpstreamFailoverError{
					StatusCode: resp.StatusCode, ResponseBody: evBody,
					RetryableOnSameAccount: !isModelCapabilityFailureMessage(msg400) &&
						!isGoogleUserLocationUnsupported(msg400),
				}, gatewayFailoverProfileGoogle, semantic)
			}
		}
		if s.shouldFailoverGeminiUpstreamError(resp.StatusCode) {
			evBody := unwrapIfNeeded(isOAuth, respBody)
			upstreamMsg := strings.TrimSpace(extractUpstreamErrorMessage(evBody))
			upstreamMsg = sanitizeUpstreamErrorMessage(upstreamMsg)
			upstreamDetail := ""
			if s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody {
				maxBytes := s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes
				if maxBytes <= 0 {
					maxBytes = 2048
				}
				upstreamDetail = truncateString(string(evBody), maxBytes)
			}
			appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
				ProxyID:            opsUpstreamProxyID(account),
				ProxyName:          opsUpstreamProxyName(account),
				Platform:           account.Platform,
				AccountID:          account.ID,
				AccountName:        account.Name,
				UpstreamStatusCode: resp.StatusCode,
				UpstreamRequestID:  requestID,
				Kind:               "failover",
				Message:            upstreamMsg,
				Detail:             upstreamDetail,
			})
			return nil, newUpstreamFailoverError(resp.StatusCode, resp.Header, evBody)
		}

		return nil, s.writeGeminiNativeUpstreamError(c, account, resp, respBody, requestID, isOAuth)
	}

	var usage *ClaudeUsage
	var firstTokenMs *int

	var clientDisconnect, streamFinished bool
	if stream {
		streamRes, err := s.handleNativeStreamingResponse(c, resp, startTime, isOAuth, account, requestID, firstOutputGuard, streamAttemptCtx)
		if err != nil {
			return nil, err
		}
		usage = streamRes.usage
		firstTokenMs = streamRes.firstTokenMs
		clientDisconnect, streamFinished = streamRes.clientDisconnect, streamRes.finished
	} else {
		if useUpstreamStream {
			var best geminiResponseSignal
			collected, usageObj, internalThinkingBlocks, stats, err := collectGeminiSSEObservedWithThinking(resp.Body, isOAuth, func(rawBytes []byte) {
				if sig, ok := detectGeminiResponseSignal(rawBytes); ok && sig.Kind > best.Kind {
					best = sig
				}
			}, s.cfg)
			if err != nil {
				return nil, s.writeGoogleError(c, http.StatusBadGateway, "Failed to read upstream stream")
			}
			s.finalizeGeminiSSESignal(c, account, false, requestID, best, stats.dataEvents > 0, stats.fallback)
			if len(internalThinkingBlocks) > 0 {
				c.Set("ops_gemini_internal_thinking_blocks", internalThinkingBlocks)
			}
			b, _ := json.Marshal(collected)
			upstreamResponseModelObserverFromContext(c).ObserveGemini(b)
			observeGeminiImageOutputs(c, b)
			stashGeminiWebEstimateResponseBody(c, b)
			c.Data(http.StatusOK, "application/json", b)
			usage = usageObj
		} else {
			usageResp, err := s.handleNativeNonStreamingResponse(c, resp, isOAuth, account, requestID)
			if err != nil {
				return nil, err
			}
			usage = usageResp
		}
	}

	if usage == nil {
		usage = &ClaudeUsage{}
	}
	tkGeminiMarkClientGoneAfterNonStream(c, callerCtx, stream)

	// 图片生成计费
	imageInputSize := s.extractImageInputSize(originalNativeBody)
	imageSize := normalizeOpenAIImageSizeTier(imageInputSize)
	imageCount := resolveGeminiImageCount(c, originalModel, mappedModel)
	if clientDisconnect && !streamFinished {
		imageCount = observedGeminiImageOutputs(c)
	}

	result := &ForwardResult{
		RequestID:                     requestID,
		UpstreamHeaders:               resp.Header,
		Usage:                         *usage,
		ClientDisconnect:              clientDisconnect,
		Model:                         originalModel,
		UpstreamModel:                 mappedModel,
		UpstreamResponseModel:         observedUpstreamResponseModel(c),
		UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
		Stream:                        stream,
		ReasoningEffort:               extractGeminiReasoningEffortFromBody(body),
		Duration:                      time.Since(startTime),
		FirstTokenMs:                  firstTokenMs,
		ImageEndpoint:                 imageCount > 0,
		ImageCount:                    imageCount,
		ImageSize:                     imageSize,
		ImageInputSize:                imageInputSize,
		UpstreamPriceMultiplier:       VertexUpstreamPriceMultiplier(account, mappedModel, cachedContentLocation),
	}
	// countTokens is a local/probe path — never invent chat settlement usage.
	if action != "countTokens" {
		applyGeminiWebTextUsageEstimate(c, account, result, body, nil)
	}
	return result, nil
}

// geminiMaxAttemptsPerAccount 返回可重试上游错误在单个账号上的最大请求次数（首次请求 + 同账号重试）。
func (s *GeminiMessagesCompatService) geminiMaxAttemptsPerAccount() int {
	if s == nil || s.cfg == nil {
		return geminiDefaultSameAccountRetries + 1
	}
	return s.cfg.Gateway.MaxSameAccountRetriesGemini + 1
}

func (s *GeminiMessagesCompatService) shouldRetryGeminiUpstreamError(account *Account, statusCode int) bool {
	switch statusCode {
	case 429, 500, 502, 503, 504, 529:
		return true
	case 403:
		// GeminiCli OAuth occasionally returns 403 transiently (activation/quota propagation); allow retry.
		if account == nil || account.Type != AccountTypeOAuth {
			return false
		}
		oauthType := strings.ToLower(strings.TrimSpace(account.GetCredential("oauth_type")))
		if oauthType == "" && strings.TrimSpace(account.GetCredential("project_id")) != "" {
			// Legacy/implicit Code Assist OAuth accounts.
			oauthType = "code_assist"
		}
		return oauthType == "code_assist"
	default:
		return false
	}
}

func (s *GeminiMessagesCompatService) shouldFailoverGeminiUpstreamError(statusCode int) bool {
	return classifyGatewayFailover(gatewayFailoverObservation{
		Profile:    gatewayFailoverProfileGoogle,
		StatusCode: statusCode,
	}).RetryNextAccount
}

// boundCacheUpstreamPassthroughError 构造绑定显式缓存的请求在上游网关账号上收到 429 / 5xx 时的 failover 错误。
// 缓存只存在于该账号，handler 不换号；池模式账号对 pool_mode_retry_status_codes 内的状态码按 pool_mode_retry_count
// 同账号重试，用尽或不可重试时原样回写上游响应。故障在上游网关持有缓存的账号上，与本账号健康无关，
// 因此可重试的错误标为请求级瞬时故障：重试用尽也不临时封禁本账号。可重试时每次尝试登记一条 retry 事件，
// 重试成功的请求在 ops 记为恢复。
func (s *GeminiMessagesCompatService) boundCacheUpstreamPassthroughError(c *gin.Context, account *Account, statusCode int, respBody []byte, upstreamRequestID string) *UpstreamFailoverError {
	retryable := account.IsPoolMode() && account.IsPoolModeRetryableStatus(statusCode)
	if retryable {
		appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
			ProxyID:            opsUpstreamProxyID(account),
			ProxyName:          opsUpstreamProxyName(account),
			Platform:           account.Platform,
			AccountID:          account.ID,
			AccountName:        account.Name,
			UpstreamStatusCode: statusCode,
			UpstreamRequestID:  upstreamRequestID,
			Kind:               "retry",
			Message:            sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(respBody))),
			Detail:             s.upstreamErrorDetail(respBody),
		})
	}
	return &UpstreamFailoverError{
		StatusCode:               statusCode,
		ResponseBody:             respBody,
		BoundUpstreamPassthrough: true,
		RetryableOnSameAccount:   retryable,
		RequestScopedTransient:   retryable,
	}
}

// geminiCustomCodeSkippedClientMessage 自定义错误码未命中时对客户端隐藏上游细节的固定文案，
// 与 OpenAI 网关路径同场景的文案一致。
const geminiCustomCodeSkippedClientMessage = "Upstream gateway error"

// upstreamErrorDetail 按配置截断上游错误响应体，用于 ops 错误日志的 Detail 字段；
// 未开启 LogUpstreamErrorBody 时返回空。
func (s *GeminiMessagesCompatService) upstreamErrorDetail(body []byte) string {
	if s.cfg == nil || !s.cfg.Gateway.LogUpstreamErrorBody {
		return ""
	}
	maxBytes := s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes
	if maxBytes <= 0 {
		maxBytes = 2048
	}
	return truncateString(string(body), maxBytes)
}

// writeGeminiCustomCodeSkippedError 处理自定义错误码未命中且不可 failover 的上游错误：
// 客户端统一收到 500 + 固定文案（由 write 按端点格式写出），不透传上游细节；
// 上游真实状态码与错误信息仅记录到 ops 错误日志。
func (s *GeminiMessagesCompatService) writeGeminiCustomCodeSkippedError(c *gin.Context, account *Account, upstreamStatus int, upstreamRequestID string, body []byte, write func()) error {
	upstreamMsg := sanitizeUpstreamErrorMessage(strings.TrimSpace(extractUpstreamErrorMessage(body)))
	upstreamDetail := s.upstreamErrorDetail(body)
	setOpsUpstreamError(c, upstreamStatus, upstreamMsg, upstreamDetail)
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		ProxyID:            opsUpstreamProxyID(account),
		ProxyName:          opsUpstreamProxyName(account),
		Platform:           account.Platform,
		AccountID:          account.ID,
		AccountName:        account.Name,
		UpstreamStatusCode: upstreamStatus,
		UpstreamRequestID:  upstreamRequestID,
		Kind:               "http_error",
		Message:            upstreamMsg,
		Detail:             upstreamDetail,
	})
	write()
	if upstreamMsg == "" {
		return fmt.Errorf("gemini upstream error: %d (not in custom error codes)", upstreamStatus)
	}
	return fmt.Errorf("gemini upstream error: %d (not in custom error codes) message=%s", upstreamStatus, upstreamMsg)
}

// writeGeminiNativeUpstreamError 将不可 failover 的上游错误按原始状态码与响应体透传给客户端，
// 并记录 ops 错误事件。状态码保真：下游据此区分请求级错误与可重试的链路故障。
func (s *GeminiMessagesCompatService) writeGeminiNativeUpstreamError(c *gin.Context, account *Account, resp *http.Response, respBody []byte, requestID string, isOAuth bool) error {
	respBody = unwrapIfNeeded(isOAuth, respBody)
	upstreamMsg := strings.TrimSpace(extractUpstreamErrorMessage(respBody))
	upstreamMsg = sanitizeUpstreamErrorMessage(upstreamMsg)
	upstreamDetail := s.upstreamErrorDetail(respBody)
	if s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody {
		logger.LegacyPrintf("service.gemini_messages_compat", "[Gemini] native upstream error %d: %s", resp.StatusCode, truncateForLog(respBody, s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes))
	}
	setOpsUpstreamError(c, resp.StatusCode, upstreamMsg, upstreamDetail)
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		ProxyID:            opsUpstreamProxyID(account),
		ProxyName:          opsUpstreamProxyName(account),
		Platform:           account.Platform,
		AccountID:          account.ID,
		AccountName:        account.Name,
		UpstreamStatusCode: resp.StatusCode,
		UpstreamRequestID:  requestID,
		Kind:               "http_error",
		Message:            upstreamMsg,
		Detail:             upstreamDetail,
	})

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/json"
	}
	MarkResponseCommitted(c)
	c.Data(resp.StatusCode, contentType, respBody)
	if upstreamMsg == "" {
		return fmt.Errorf("gemini upstream error: %d", resp.StatusCode)
	}
	return fmt.Errorf("gemini upstream error: %d message=%s", resp.StatusCode, upstreamMsg)
}

func sleepGeminiBackoff(attempt int) {
	delay := geminiRetryBaseDelay * time.Duration(1<<uint(attempt-1))
	if delay > geminiRetryMaxDelay {
		delay = geminiRetryMaxDelay
	}

	// +/- 20% jitter
	r := mathrand.New(mathrand.NewSource(time.Now().UnixNano()))
	jitter := time.Duration(float64(delay) * 0.2 * (r.Float64()*2 - 1))
	sleepFor := delay + jitter
	if sleepFor < 0 {
		sleepFor = 0
	}
	time.Sleep(sleepFor)
}

var (
	sensitiveQueryParamRegex = regexp.MustCompile(`(?i)([?&](?:key|client_secret|access_token|refresh_token)=)[^&"\s]+`)
	retryInRegex             = regexp.MustCompile(`Please retry in ([0-9.]+)s`)
	geminiSubsecondRetryRE   = regexp.MustCompile(`Please retry in ([0-9.]+(?:ms|us|µs|μs|ns))[.,]?(?:\s|$)`)
)

func sanitizeUpstreamErrorMessage(msg string) string {
	if msg == "" {
		return msg
	}
	return sensitiveQueryParamRegex.ReplaceAllString(msg, `$1***`)
}

func (s *GeminiMessagesCompatService) writeGeminiMappedError(c *gin.Context, account *Account, upstreamStatus int, upstreamRequestID string, body []byte) error {
	MarkResponseCommitted(c)
	upstreamMsg := strings.TrimSpace(extractUpstreamErrorMessage(body))
	upstreamMsg = sanitizeUpstreamErrorMessage(upstreamMsg)
	upstreamDetail := ""
	if s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody {
		maxBytes := s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes
		if maxBytes <= 0 {
			maxBytes = 2048
		}
		upstreamDetail = truncateString(string(body), maxBytes)
	}
	setOpsUpstreamError(c, upstreamStatus, upstreamMsg, upstreamDetail)
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		ProxyID:            opsUpstreamProxyID(account),
		ProxyName:          opsUpstreamProxyName(account),
		Platform:           account.Platform,
		AccountID:          account.ID,
		AccountName:        account.Name,
		UpstreamStatusCode: upstreamStatus,
		UpstreamRequestID:  upstreamRequestID,
		Kind:               "http_error",
		Message:            upstreamMsg,
		Detail:             upstreamDetail,
	})

	if s.cfg != nil && s.cfg.Gateway.LogUpstreamErrorBody {
		logger.LegacyPrintf("service.gemini_messages_compat", "[Gemini] upstream error %d: %s", upstreamStatus, truncateForLog(body, s.cfg.Gateway.LogUpstreamErrorBodyMaxBytes))
	}

	if status, errType, errMsg, matched := applyErrorPassthroughRule(
		c,
		PlatformGemini,
		upstreamStatus,
		body,
		http.StatusBadGateway,
		"upstream_error",
		"Upstream request failed",
	); matched {
		c.JSON(status, gin.H{
			"type":  "error",
			"error": gin.H{"type": errType, "message": errMsg},
		})
		if upstreamMsg == "" {
			upstreamMsg = errMsg
		}
		if upstreamMsg == "" {
			return fmt.Errorf("upstream error: %d (passthrough rule matched)", upstreamStatus)
		}
		return fmt.Errorf("upstream error: %d (passthrough rule matched) message=%s", upstreamStatus, upstreamMsg)
	}

	var statusCode int
	var errType, errMsg string

	if mapped := mapGeminiErrorBodyToClaudeError(body); mapped != nil {
		errType = mapped.Type
		if mapped.Message != "" {
			errMsg = mapped.Message
		}
		if mapped.StatusCode > 0 {
			statusCode = mapped.StatusCode
		}
	}

	switch upstreamStatus {
	case 400:
		if statusCode == 0 {
			statusCode = http.StatusBadRequest
		}
		if errType == "" {
			errType = "invalid_request_error"
		}
		// 400 是确定性的请求错误：回传上游 message（已脱敏），客户端据此定位非法字段。
		if errMsg == "" {
			errMsg = upstreamMsg
		}
		if errMsg == "" {
			errMsg = "Invalid request"
		}
	case 401:
		if statusCode == 0 {
			statusCode = http.StatusBadGateway
		}
		if errType == "" {
			errType = "authentication_error"
		}
		if errMsg == "" {
			errMsg = "Upstream authentication failed, please contact administrator"
		}
	case 403:
		if statusCode == 0 {
			statusCode = http.StatusBadGateway
		}
		if errType == "" {
			errType = "permission_error"
		}
		if errMsg == "" {
			errMsg = TkEnrichForbiddenMessage(c, "Upstream access forbidden, please contact administrator")
		}
	case 404:
		if statusCode == 0 {
			statusCode = http.StatusNotFound
		}
		if errType == "" {
			errType = "not_found_error"
		}
		if errMsg == "" {
			errMsg = "Resource not found"
		}
	case 429:
		if statusCode == 0 {
			statusCode = http.StatusTooManyRequests
		}
		if errType == "" {
			errType = "rate_limit_error"
		}
		if errMsg == "" {
			errMsg = TkClientFacingBusy429Message
		}
	case 529:
		if statusCode == 0 {
			statusCode = http.StatusServiceUnavailable
		}
		if errType == "" {
			errType = "overloaded_error"
		}
		if errMsg == "" {
			errMsg = "Upstream service overloaded, please retry later"
		}
	case 500, 502, 503, 504:
		if statusCode == 0 {
			statusCode = http.StatusBadGateway
		}
		if errType == "" {
			switch upstreamStatus {
			case 504:
				errType = "timeout_error"
			case 503:
				errType = "overloaded_error"
			default:
				errType = "api_error"
			}
		}
		if errMsg == "" {
			errMsg = "Upstream service temporarily unavailable"
		}
	default:
		if statusCode == 0 {
			statusCode = http.StatusBadGateway
		}
		if errType == "" {
			errType = "upstream_error"
		}
		if errMsg == "" {
			errMsg = "Upstream request failed"
		}
	}

	errMsg, _ = TkSanitizeBusy429WireMessage(statusCode, errMsg)
	errMsg, _ = TkSanitizeUpstreamProductWireMessage(errMsg)
	c.JSON(statusCode, gin.H{
		"type":  "error",
		"error": gin.H{"type": errType, "message": errMsg},
	})
	if upstreamMsg == "" {
		return fmt.Errorf("upstream error: %d", upstreamStatus)
	}
	return fmt.Errorf("upstream error: %d message=%s", upstreamStatus, upstreamMsg)
}

type claudeErrorMapping struct {
	Type       string
	Message    string
	StatusCode int
}

func mapGeminiErrorBodyToClaudeError(body []byte) *claudeErrorMapping {
	if len(body) == 0 {
		return nil
	}

	var parsed struct {
		Error struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Status  string `json:"status"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}
	if strings.TrimSpace(parsed.Error.Status) == "" && parsed.Error.Code == 0 && strings.TrimSpace(parsed.Error.Message) == "" {
		return nil
	}

	mapped := &claudeErrorMapping{
		Type:    mapGeminiStatusToClaudeErrorType(parsed.Error.Status),
		Message: "",
	}
	if mapped.Type == "" {
		mapped.Type = "upstream_error"
	}

	switch strings.ToUpper(strings.TrimSpace(parsed.Error.Status)) {
	case "INVALID_ARGUMENT":
		mapped.StatusCode = http.StatusBadRequest
	case "NOT_FOUND":
		mapped.StatusCode = http.StatusNotFound
	case "RESOURCE_EXHAUSTED":
		mapped.StatusCode = http.StatusTooManyRequests
	default:
		// Keep StatusCode unset and let HTTP status mapping decide.
	}

	// Keep messages generic by default; upstream error message can be long or include sensitive fragments.
	return mapped
}

func mapGeminiStatusToClaudeErrorType(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "INVALID_ARGUMENT":
		return "invalid_request_error"
	case "PERMISSION_DENIED":
		return "permission_error"
	case "NOT_FOUND":
		return "not_found_error"
	case "RESOURCE_EXHAUSTED":
		return "rate_limit_error"
	case "UNAUTHENTICATED":
		return "authentication_error"
	case "UNAVAILABLE":
		return "overloaded_error"
	case "INTERNAL":
		return "api_error"
	case "DEADLINE_EXCEEDED":
		return "timeout_error"
	default:
		return ""
	}
}

type geminiStreamResult struct {
	clientDisconnect bool
	finished         bool
	usage            *ClaudeUsage
	firstTokenMs     *int
}

// handleNonStreamingResponse 转换非流式响应。renderWithAntigravity 为 true 时响应体由 antigravity 的非流式处理器渲染，
// 计费用量仍取自上游 usageMetadata。
func (s *GeminiMessagesCompatService) handleNonStreamingResponse(c *gin.Context, resp *http.Response, originalModel string, renderWithAntigravity bool) (*ClaudeUsage, error) {
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, s.writeClaudeError(c, http.StatusBadGateway, "upstream_error", "Failed to read upstream response")
	}

	unwrappedBody, err := unwrapGeminiResponse(body)
	if err != nil {
		return nil, s.writeClaudeError(c, http.StatusBadGateway, "upstream_error", "Failed to parse upstream response")
	}
	observer := upstreamResponseModelObserverFromContext(c)
	if observer == nil {
		observer = beginUpstreamResponseModelObservation(c)
	}
	observer.ObserveGemini(unwrappedBody)
	observeGeminiImageOutputs(c, unwrappedBody)
	s.markGeminiCompatPolicySignal(c, unwrappedBody, false)

	if renderWithAntigravity {
		claudeResp, _, err := antigravity.TransformGeminiToClaudeWithOptions(unwrappedBody, originalModel, geminiVertexResponseOptions)
		if err != nil {
			return nil, s.writeClaudeError(c, http.StatusBadGateway, "upstream_error", "Failed to parse upstream response")
		}
		c.Data(http.StatusOK, "application/json", claudeResp)
		usage := extractGeminiUsage(unwrappedBody)
		if usage == nil {
			usage = &ClaudeUsage{}
		}
		return usage, nil
	}

	var geminiResp map[string]any
	if err := json.Unmarshal(unwrappedBody, &geminiResp); err != nil {
		return nil, s.writeClaudeError(c, http.StatusBadGateway, "upstream_error", "Failed to parse upstream response")
	}

	internalThinkingBlocks := extractGeminiInternalThinkingBlocks(geminiResp)
	if len(internalThinkingBlocks) > 0 {
		c.Set("ops_gemini_internal_thinking_blocks", internalThinkingBlocks)
	}
	if err := validateGeminiCompatImageResponse(geminiResp); err != nil {
		return nil, s.writeClaudeError(c, http.StatusBadGateway, "upstream_error", err.Error())
	}
	if err := requireGeminiImageModelOutput(originalModel, geminiResp); err != nil {
		setOpsUpstreamError(c, http.StatusBadGateway, err.Error(), summarizeGeminiEmptyImageBody(unwrappedBody))
		return nil, &UpstreamFailoverError{
			StatusCode:             http.StatusBadGateway,
			ResponseBody:           unwrappedBody,
			RetryableOnSameAccount: true,
		}
	}
	claudeResp, usage := convertGeminiToClaudeMessage(geminiResp, originalModel, unwrappedBody)
	c.JSON(http.StatusOK, claudeResp)
	stashGeminiWebEstimateResponseBody(c, unwrappedBody)

	return usage, nil
}

// handleStreamingResponseWithAntigravity 用 antigravity 的流式处理器把上游 SSE 渲染为 Claude SSE。
// 计费所需的用量（含图片输出 token）、图片张数与结束标记，按 handleStreamingResponse 的口径逐行取自上游。
func (s *GeminiMessagesCompatService) handleStreamingResponseWithAntigravity(c *gin.Context, resp *http.Response, startTime time.Time, originalModel string) (*geminiStreamResult, error) {
	var usage *ClaudeUsage
	finished := false
	observeLine := func(line string) {
		payload := strings.TrimSpace(line)
		if !strings.HasPrefix(payload, "data:") {
			return
		}
		payload = strings.TrimSpace(strings.TrimPrefix(payload, "data:"))
		if payload == "" || payload == "[DONE]" {
			return
		}
		unwrappedBytes, err := unwrapGeminiResponse([]byte(payload))
		if err != nil {
			return
		}
		observer := upstreamResponseModelObserverFromContext(c)
		if observer == nil {
			observer = beginUpstreamResponseModelObservation(c)
		}
		observer.ObserveGemini(unwrappedBytes)
		observeGeminiImageOutputs(c, unwrappedBytes)
		if u := extractGeminiUsage(unwrappedBytes); u != nil {
			usage = u
		}
		if gjson.GetBytes(unwrappedBytes, "candidates.0.finishReason").String() != "" {
			finished = true
		}
	}

	streamRes, err := streamGeminiSSEAsClaude(c, resp, startTime, originalModel, s.cfg, observeLine, geminiVertexResponseOptions, antigravity.NewStreamingProcessor(originalModel))
	if err != nil {
		return nil, err
	}
	// 与 handleStreamingResponse 一致：客户端断开前没有可计费输出时按读取失败返回，不记零用量。
	if streamRes.clientDisconnect && !usage.hasObservedTokens() && observedGeminiImageOutputs(c) == 0 {
		return nil, fmt.Errorf("stream read error: %w", context.Canceled)
	}
	if usage == nil {
		usage = &ClaudeUsage{}
	}
	return &geminiStreamResult{
		usage:            usage,
		firstTokenMs:     streamRes.firstTokenMs,
		clientDisconnect: streamRes.clientDisconnect,
		finished:         finished,
	}, nil
}

func (s *GeminiMessagesCompatService) handleStreamingResponse(
	c *gin.Context,
	resp *http.Response,
	startTime time.Time,
	originalModel string,
	firstOutputGuard *streamFirstOutputGuard,
	streamAttemptCtx context.Context,
) (*geminiStreamResult, error) {
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return nil, errors.New("streaming not supported")
	}
	if firstOutputGuard != nil && resp != nil && resp.Body != nil {
		firstOutputGuard.WatchClose(resp.Body)
	}

	messageID := generateAnthropicMsgID()
	messageStart := map[string]any{
		"type": "message_start",
		"message": map[string]any{
			"id":            messageID,
			"type":          "message",
			"role":          "assistant",
			"model":         originalModel,
			"content":       []any{},
			"stop_reason":   nil,
			"stop_sequence": nil,
			"usage": map[string]any{
				"input_tokens":  0,
				"output_tokens": 0,
			},
		},
	}
	// Defer client headers + message_start until useful first output so the
	// universal stream budget can still silent-failover.
	clientStarted := false
	ensureClientStarted := func() {
		if clientStarted {
			return
		}
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")
		c.Status(http.StatusOK)
		writeSSE(c.Writer, "message_start", messageStart)
		flusher.Flush()
		clientStarted = true
	}

	var firstTokenMs *int
	var usage ClaudeUsage
	finishReason := ""
	sawDone := false
	sawPolicyBlock := false
	sawToolUse := false

	nextBlockIndex := 0
	openBlockIndex := -1
	openBlockType := ""
	var seenText geminiTextDelta
	var seenThought geminiTextDelta
	imageStream := newGeminiImageStream()
	openToolIndex := -1
	openToolID := ""
	openToolName := ""
	var toolBoundary geminiToolCallBoundary
	var seenToolJSON geminiTextDelta
	var internalThinkingBlocks []string
	defer func() { stashGeminiWebEstimateOutputText(c, seenText.seen.String()) }()
	var callerCtx context.Context
	if c != nil && c.Request != nil {
		callerCtx = c.Request.Context()
	}
	var grounding geminiGroundingAccumulator

	reader := newBoundedSSELineReader(resp.Body, s.cfg)
	for {
		line, err := reader.ReadLineString()
		if err != nil && !errors.Is(err, io.EOF) {
			if !clientStarted {
				if foErr := streamFirstOutputFailoverIfBudgetFired(c, firstOutputGuard, streamAttemptCtx, callerCtx); foErr != nil {
					return &geminiStreamResult{usage: &usage, firstTokenMs: firstTokenMs}, foErr
				}
			}
			if geminiStreamAbortedWithBillableOutput(c, err, &usage) {
				return &geminiStreamResult{usage: &usage, firstTokenMs: firstTokenMs, clientDisconnect: true, finished: finishReason != ""}, nil
			}
			if errors.Is(err, context.Canceled) {
				return nil, err
			}
			return &geminiStreamResult{usage: &usage, firstTokenMs: firstTokenMs}, fmt.Errorf("stream read error: %w", err)
		}

		if !strings.HasPrefix(line, "data:") {
			if errors.Is(err, io.EOF) {
				break
			}
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "[DONE]" {
			sawDone = true
		}
		if payload == "" || payload == "[DONE]" {
			if errors.Is(err, io.EOF) {
				break
			}
			continue
		}

		unwrappedBytes, err := unwrapGeminiResponse([]byte(payload))
		if err != nil {
			continue
		}
		observer := upstreamResponseModelObserverFromContext(c)
		if observer == nil {
			observer = beginUpstreamResponseModelObservation(c)
		}
		observer.ObserveGemini(unwrappedBytes)

		var geminiResp map[string]any
		if err := json.Unmarshal(unwrappedBytes, &geminiResp); err != nil {
			return &geminiStreamResult{usage: &usage, firstTokenMs: firstTokenMs}, fmt.Errorf("malformed Gemini stream response: %w", err)
		}

		if err := validateGeminiCompatImageResponse(geminiResp); err != nil {
			return &geminiStreamResult{usage: &usage, firstTokenMs: firstTokenMs}, err
		}
		observeGeminiImageOutputs(c, unwrappedBytes)
		if !sawPolicyBlock {
			sawPolicyBlock = s.markGeminiCompatPolicySignal(c, unwrappedBytes, true)
		}
		if fr := extractGeminiFinishReason(geminiResp); fr != "" {
			finishReason = fr
		}
		grounding.Observe(geminiResp)

		parts := imageStream.textParts(extractGeminiParts(geminiResp))
		for _, part := range parts {
			if text, ok := part["text"].(string); ok && text != "" {
				if geminiTextPartIsThought(part) {
					delta := seenThought.next(text)

					if delta == "" {
						continue
					}
					// Thought/thinking_delta is not visible TTFT (non-thought
					// text/tool/media only). Still commit first-output budget
					// so long thinking does not trip silent failover.
					firstOutputGuard.Commit()
					ensureClientStarted()
					if openToolIndex >= 0 {
						writeSSE(c.Writer, "content_block_stop", map[string]any{
							"type":  "content_block_stop",
							"index": openToolIndex,
						})
						openToolIndex = -1
						openToolName = ""
						seenToolJSON.reset()
					}
					if openBlockType != "thinking" {
						if openBlockIndex >= 0 {
							writeSSE(c.Writer, "content_block_stop", map[string]any{
								"type":  "content_block_stop",
								"index": openBlockIndex,
							})
						}
						openBlockType = "thinking"
						openBlockIndex = nextBlockIndex
						nextBlockIndex++
						writeSSE(c.Writer, "content_block_start", map[string]any{
							"type":  "content_block_start",
							"index": openBlockIndex,
							"content_block": map[string]any{
								"type":      "thinking",
								"thinking":  "",
								"signature": "",
							},
						})
					}
					writeSSE(c.Writer, "content_block_delta", map[string]any{
						"type":  "content_block_delta",
						"index": openBlockIndex,
						"delta": map[string]any{
							"type":     "thinking_delta",
							"thinking": delta,
						},
					})
					flusher.Flush()
					continue
				}
				if shouldDropGeminiInternalText(text) {
					internalThinkingBlocks = append(internalThinkingBlocks, strings.TrimSpace(text))
					continue
				}
				delta := text
				if part["gemini_inline_image"] != true {
					delta = seenText.next(text)
				}
				if delta == "" {
					continue
				}
				if openToolIndex >= 0 {
					writeSSE(c.Writer, "content_block_stop", map[string]any{
						"type":  "content_block_stop",
						"index": openToolIndex,
					})
					openToolIndex = -1
					openToolName = ""
					seenToolJSON.reset()
					toolBoundary = geminiToolCallBoundary{}
				}
				if openBlockType != "thinking" {
					if openBlockIndex >= 0 {
						writeSSE(c.Writer, "content_block_stop", map[string]any{
							"type":  "content_block_stop",
							"index": openBlockIndex,
						})
					}
					openBlockType = "thinking"
					openBlockIndex = nextBlockIndex
					nextBlockIndex++
					writeSSE(c.Writer, "content_block_start", map[string]any{
						"type":  "content_block_start",
						"index": openBlockIndex,
						"content_block": map[string]any{
							"type":      "thinking",
							"thinking":  "",
							"signature": "",
						},
					})
				}
				if firstTokenMs == nil {
					ms := int(time.Since(startTime).Milliseconds())
					firstTokenMs = &ms
					firstOutputGuard.Commit()
					ensureClientStarted()
				}

				// Close an open tool_use block before starting text. HEAD tracks tool
				// and text blocks separately (openToolIndex vs openBlockIndex), so —
				// mirroring the functionCall branch that closes the open text block —
				// the text path must explicitly stop openToolIndex, or a tool→text
				// turn emits overlapping Anthropic content blocks (SSE contract break).
				if openToolIndex >= 0 {
					writeSSE(c.Writer, "content_block_stop", map[string]any{
						"type":  "content_block_stop",
						"index": openToolIndex,
					})
					openToolIndex = -1
					openToolName = ""
					seenToolJSON.reset()
					toolBoundary = geminiToolCallBoundary{}
				}

				if openBlockType != "text" {
					if openBlockIndex >= 0 {
						writeSSE(c.Writer, "content_block_stop", map[string]any{
							"type":  "content_block_stop",
							"index": openBlockIndex,
						})
					}
					openBlockType = "text"
					openBlockIndex = nextBlockIndex
					nextBlockIndex++
					writeSSE(c.Writer, "content_block_start", map[string]any{
						"type":  "content_block_start",
						"index": openBlockIndex,
						"content_block": map[string]any{
							"type": "text",
							"text": "",
						},
					})
				}

				writeSSE(c.Writer, "content_block_delta", map[string]any{
					"type":  "content_block_delta",
					"index": openBlockIndex,
					"delta": map[string]any{
						"type": "text_delta",
						"text": delta,
					},
				})
				flusher.Flush()
				continue
			}

			if fc, ok := part["functionCall"].(map[string]any); ok && fc != nil {
				name, _ := fc["name"].(string)
				if strings.TrimSpace(name) == "" {
					name = "tool"
				}

				if firstTokenMs == nil {
					ms := int(time.Since(startTime).Milliseconds())
					firstTokenMs = &ms
					firstOutputGuard.Commit()
					ensureClientStarted()
				}

				// Close any open text block before tool_use.
				if openBlockIndex >= 0 {
					writeSSE(c.Writer, "content_block_stop", map[string]any{
						"type":  "content_block_stop",
						"index": openBlockIndex,
					})
					openBlockIndex = -1
					openBlockType = ""
				}

				// If we receive streamed tool args in pieces, keep a single tool block open and emit deltas.
				argsJSONText := geminiToolCallArgsJSON(fc["args"])
				if openToolIndex >= 0 && toolBoundary.startsNewBlock(openToolName, seenToolJSON.seen.String(), argsJSONText, fc) {
					writeSSE(c.Writer, "content_block_stop", map[string]any{
						"type":  "content_block_stop",
						"index": openToolIndex,
					})
					openToolIndex = -1
					openToolName = ""
					seenToolJSON.reset()
					toolBoundary = geminiToolCallBoundary{}
				}

				if openToolIndex < 0 {
					openToolID = "toolu_" + randomHex(8)
					openToolIndex = nextBlockIndex
					openToolName = name
					nextBlockIndex++
					sawToolUse = true

					writeSSE(c.Writer, "content_block_start", map[string]any{
						"type":  "content_block_start",
						"index": openToolIndex,
						"content_block": map[string]any{
							"type":  "tool_use",
							"id":    openToolID,
							"name":  name,
							"input": map[string]any{},
						},
					})
				}

				delta := seenToolJSON.next(argsJSONText)
				toolBoundary.observe(fc)
				if delta != "" {
					writeSSE(c.Writer, "content_block_delta", map[string]any{
						"type":  "content_block_delta",
						"index": openToolIndex,
						"delta": map[string]any{
							"type":         "input_json_delta",
							"partial_json": delta,
						},
					})
				}
				flusher.Flush()
			}
		}

		if u := extractGeminiUsage(unwrappedBytes); u != nil {
			usage = *u
		}

		// Process the final unterminated line at EOF as well.
		if errors.Is(err, io.EOF) {
			break
		}
	}

	if !clientStarted {
		if foErr := streamFirstOutputFailoverIfBudgetFired(c, firstOutputGuard, streamAttemptCtx, callerCtx); foErr != nil {
			return &geminiStreamResult{usage: &usage, firstTokenMs: firstTokenMs}, foErr
		}
	}
	if finishReason == "" && !sawDone && !sawPolicyBlock {
		return &geminiStreamResult{usage: &usage, firstTokenMs: firstTokenMs}, fmt.Errorf("incomplete Gemini stream: missing terminal event")
	}
	if err := requireGeminiImageModelStreamOutput(originalModel, c); err != nil {
		return &geminiStreamResult{usage: &usage, firstTokenMs: firstTokenMs}, err
	}

	ensureClientStarted()
	groundingInfo := grounding.Build()
	if groundingInfo != nil && openBlockType == "text" && openBlockIndex >= 0 {
		for _, citation := range geminiGroundingToAnthropicCitations(groundingInfo) {
			writeSSE(c.Writer, "content_block_delta", map[string]any{
				"type":  "content_block_delta",
				"index": openBlockIndex,
				"delta": map[string]any{
					"type":     "citations_delta",
					"citation": citation,
				},
			})
		}
	}

	if openBlockIndex >= 0 {
		writeSSE(c.Writer, "content_block_stop", map[string]any{
			"type":  "content_block_stop",
			"index": openBlockIndex,
		})
	}
	if openToolIndex >= 0 {
		writeSSE(c.Writer, "content_block_stop", map[string]any{
			"type":  "content_block_stop",
			"index": openToolIndex,
		})
	}
	if groundingInfo != nil {
		for _, block := range geminiGroundingToAnthropicBlocks(groundingInfo) {
			idx := nextBlockIndex
			nextBlockIndex++
			writeSSE(c.Writer, "content_block_start", map[string]any{
				"type":          "content_block_start",
				"index":         idx,
				"content_block": block,
			})
			writeSSE(c.Writer, "content_block_stop", map[string]any{
				"type":  "content_block_stop",
				"index": idx,
			})
		}
	}

	stopReason := mapGeminiFinishReasonToClaudeStopReason(finishReason)
	if sawToolUse {
		stopReason = "tool_use"
	}

	usageObj := map[string]any{
		"output_tokens": usage.OutputTokens,
	}
	if usage.InputTokens > 0 || usage.CacheReadInputTokens > 0 {
		usageObj["input_tokens"] = usage.InputTokens
	}
	if usage.CacheReadInputTokens > 0 {
		usageObj["cache_read_input_tokens"] = usage.CacheReadInputTokens
	}
	writeSSE(c.Writer, "message_delta", map[string]any{
		"type": "message_delta",
		"delta": map[string]any{
			"stop_reason":   stopReason,
			"stop_sequence": nil,
		},
		"usage": usageObj,
	})
	writeSSE(c.Writer, "message_stop", map[string]any{
		"type": "message_stop",
	})
	flusher.Flush()
	if len(internalThinkingBlocks) > 0 {
		c.Set("ops_gemini_internal_thinking_blocks", internalThinkingBlocks)
	}

	return &geminiStreamResult{usage: &usage, firstTokenMs: firstTokenMs}, nil
}

func writeSSE(w io.Writer, event string, data any) {
	if event != "" {
		_, _ = fmt.Fprintf(w, "event: %s\n", event)
	}
	b, _ := json.Marshal(data)
	_, _ = fmt.Fprintf(w, "data: %s\n\n", string(b))
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// generateAnthropicMsgID 生成 Anthropic 官方格式的 message ID：msg_01 + 22 位 Base62
func generateAnthropicMsgID() string {
	const charset = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	const idLen = 22
	randomBytes := make([]byte, idLen)
	if _, err := rand.Read(randomBytes); err != nil {
		return "msg_01" + randomHex(11)
	}
	b := make([]byte, idLen)
	for i := range b {
		b[i] = charset[int(randomBytes[i])%len(charset)]
	}
	return "msg_01" + string(b)
}

func (s *GeminiMessagesCompatService) writeClaudeError(c *gin.Context, status int, errType, message string) error {
	MarkResponseCommitted(c)
	c.JSON(status, gin.H{
		"type":  "error",
		"error": gin.H{"type": errType, "message": message},
	})
	return fmt.Errorf("%s", message)
}

func (s *GeminiMessagesCompatService) writeGoogleError(c *gin.Context, status int, message string) error {
	MarkResponseCommitted(c)
	c.JSON(status, gin.H{
		"error": gin.H{
			"code":    status,
			"message": message,
			"status":  googleapi.HTTPStatusToGoogleStatus(status),
		},
	})
	return fmt.Errorf("%s", message)
}

func unwrapIfNeeded(isOAuth bool, raw []byte) []byte {
	if !isOAuth {
		return raw
	}
	inner, err := unwrapGeminiResponse(raw)
	if err != nil {
		return raw
	}
	return inner
}

func collectGeminiSSE(body io.Reader, isOAuth bool, configs ...*config.Config) (map[string]any, *ClaudeUsage, []string, error) {
	collected, usage, internalThinkingBlocks, _, err := collectGeminiSSEObservedWithThinking(body, isOAuth, nil, configs...)
	return collected, usage, internalThinkingBlocks, err
}

// geminiSSECollectStats 记录一次 SSE 聚合读到的 data 事件数，以及非 data 行的兜底内容。
type geminiSSECollectStats struct {
	dataEvents int
	fallback   *geminiSSEFallbackBody
}

func collectGeminiSSEObservedWithThinking(body io.Reader, isOAuth bool, observe func(rawBytes []byte), configs ...*config.Config) (map[string]any, *ClaudeUsage, []string, geminiSSECollectStats, error) {
	var cfg *config.Config
	if len(configs) > 0 {
		cfg = configs[0]
	}
	reader := newBoundedSSELineReader(body, cfg)

	sawTerminal := false
	var last map[string]any
	var lastWithParts map[string]any
	var collectedTextParts []string // Collect all text parts for aggregation
	var collectedImageParts []any
	imageStream := newGeminiImageStream()
	var internalThinkingBlocks []string
	var grounding geminiGroundingAccumulator
	usage := &ClaudeUsage{}
	stats := geminiSSECollectStats{fallback: &geminiSSEFallbackBody{}}

	for {
		line, err := reader.ReadLineString()
		if len(line) > 0 {
			trimmed := strings.TrimRight(line, "\r\n")
			if !strings.HasPrefix(trimmed, "data:") {
				if stats.dataEvents == 0 {
					stats.fallback.AddLine(trimmed)
				}
			} else {
				payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
				switch payload {
				case "", "[DONE]":
					if payload == "[DONE]" {
						return attachGeminiGroundingMetadata(mergeCollectedGeminiParts(pickGeminiCollectResult(last, lastWithParts), collectedTextParts, collectedImageParts), grounding.Raw()), usage, internalThinkingBlocks, stats, nil
					}
				default:
					var parsed map[string]any
					var rawBytes []byte
					if isOAuth {
						innerBytes, err := unwrapGeminiResponse([]byte(payload))
						if err == nil {
							rawBytes = innerBytes
							_ = json.Unmarshal(innerBytes, &parsed)
						}
					} else {
						rawBytes = []byte(payload)
						_ = json.Unmarshal(rawBytes, &parsed)
					}
					if len(rawBytes) > 0 {
						stats.dataEvents++
						if observe != nil {
							observe(rawBytes)
						}
					}
					if parsed == nil {
						return nil, usage, internalThinkingBlocks, stats, fmt.Errorf("malformed Gemini stream response")
					}
					if err := validateGeminiImageResponse(parsed, true); err != nil {
						return nil, usage, internalThinkingBlocks, stats, err
					}
					if parsed != nil {
						last = parsed
						_, policyTerminal := geminiCompatPolicySignal(rawBytes)
						if extractGeminiFinishReason(parsed) != "" || policyTerminal {
							sawTerminal = true
						}
						grounding.Observe(parsed)
						if u := extractGeminiUsage(rawBytes); u != nil {
							usage = u
						}
						if parts := extractGeminiParts(parsed); len(parts) > 0 {
							lastWithParts = parsed
							for _, part := range imageStream.parts(parts, false) {
								if _, ok := geminiInlineImageMarkdown(part); ok {
									collectedImageParts = append(collectedImageParts, part)
								}
							}
							// Collect text from each part for aggregation
							for _, part := range parts {
								if text, ok := part["text"].(string); ok && text != "" {
									if shouldDropGeminiInternalText(text) {
										internalThinkingBlocks = append(internalThinkingBlocks, strings.TrimSpace(text))
										continue
									}
									collectedTextParts = append(collectedTextParts, text)
								}
							}
						}
					}
				}
			}
		}

		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, nil, stats, err
		}
	}

	if stats.dataEvents > 0 && !sawTerminal {
		return nil, usage, internalThinkingBlocks, stats, fmt.Errorf("incomplete Gemini stream: missing terminal event")
	}

	return attachGeminiGroundingMetadata(mergeCollectedGeminiParts(pickGeminiCollectResult(last, lastWithParts), collectedTextParts, collectedImageParts), grounding.Raw()), usage, internalThinkingBlocks, stats, nil
}

// Retain image parts from every event, including when the final event carries
// text or usage only. Native clients keep native inlineData in buffered output.
func mergeCollectedGeminiParts(response map[string]any, textParts []string, images []any) map[string]any {
	response = mergeCollectedTextParts(response, textParts)
	if len(images) == 0 {
		return response
	}
	candidates, _ := response["candidates"].([]any)
	if len(candidates) == 0 {
		return response
	}
	candidate, _ := candidates[0].(map[string]any)
	content, _ := candidate["content"].(map[string]any)
	if content == nil {
		content = map[string]any{"role": "model"}
		candidate["content"] = content
	}
	parts, _ := content["parts"].([]any)
	kept := make([]any, 0, len(parts)+len(images))
	for _, part := range parts {
		if p, ok := part.(map[string]any); ok {
			if _, isImage := geminiInlineImageMarkdown(p); isImage {
				continue
			}
		}
		kept = append(kept, part)
	}
	content["parts"] = append(kept, images...)
	return response
}

func pickGeminiCollectResult(last map[string]any, lastWithParts map[string]any) map[string]any {
	if lastWithParts != nil {
		return lastWithParts
	}
	if last != nil {
		return last
	}
	return map[string]any{}
}

// mergeCollectedTextParts merges all collected text chunks into the final response.
// This fixes the issue where non-streaming responses only returned the last chunk
// instead of the complete aggregated text.
func mergeCollectedTextParts(response map[string]any, textParts []string) map[string]any {
	if len(textParts) == 0 {
		return response
	}

	// Join all text parts
	mergedText := strings.Join(textParts, "")

	// Deep copy response
	result := make(map[string]any)
	for k, v := range response {
		result[k] = v
	}

	// Get or create candidates
	candidates, ok := result["candidates"].([]any)
	if !ok || len(candidates) == 0 {
		candidates = []any{map[string]any{}}
	}

	// Get first candidate
	candidate, ok := candidates[0].(map[string]any)
	if !ok {
		candidate = make(map[string]any)
		candidates[0] = candidate
	}

	// Get or create content
	content, ok := candidate["content"].(map[string]any)
	if !ok {
		content = map[string]any{"role": "model"}
		candidate["content"] = content
	}

	// Get existing parts
	existingParts, ok := content["parts"].([]any)
	if !ok {
		existingParts = []any{}
	}

	// Find and update first text part, or create new one
	newParts := make([]any, 0, len(existingParts)+1)
	textUpdated := false

	for _, p := range existingParts {
		pm, ok := p.(map[string]any)
		if !ok {
			newParts = append(newParts, p)
			continue
		}
		if _, hasText := pm["text"]; hasText && !textUpdated {
			// Replace with merged text
			newPart := make(map[string]any)
			for k, v := range pm {
				newPart[k] = v
			}
			newPart["text"] = mergedText
			newParts = append(newParts, newPart)
			textUpdated = true
		} else {
			newParts = append(newParts, pm)
		}
	}

	if !textUpdated {
		newParts = append([]any{map[string]any{"text": mergedText}}, newParts...)
	}

	content["parts"] = newParts
	result["candidates"] = candidates

	return result
}

type geminiNativeStreamResult = geminiStreamResult

func isGeminiInsufficientScope(headers http.Header, body []byte) bool {
	if strings.Contains(strings.ToLower(headers.Get("Www-Authenticate")), "insufficient_scope") {
		return true
	}
	lower := strings.ToLower(string(body))
	return strings.Contains(lower, "insufficient authentication scopes") || strings.Contains(lower, "access_token_scope_insufficient")
}

func estimateGeminiCountTokens(reqBody []byte) int {
	total := 0

	// systemInstruction.parts[].text
	gjson.GetBytes(reqBody, "systemInstruction.parts").ForEach(func(_, part gjson.Result) bool {
		if t := strings.TrimSpace(part.Get("text").String()); t != "" {
			total += estimateTokensForText(t)
		}
		return true
	})

	// contents[].parts[].text
	gjson.GetBytes(reqBody, "contents").ForEach(func(_, content gjson.Result) bool {
		content.Get("parts").ForEach(func(_, part gjson.Result) bool {
			if t := strings.TrimSpace(part.Get("text").String()); t != "" {
				total += estimateTokensForText(t)
			}
			return true
		})
		return true
	})

	if total < 0 {
		return 0
	}
	return total
}

func estimateTokensForText(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	runes := []rune(s)
	if len(runes) == 0 {
		return 0
	}
	ascii := 0
	for _, r := range runes {
		if r <= 0x7f {
			ascii++
		}
	}
	asciiRatio := float64(ascii) / float64(len(runes))
	if asciiRatio >= 0.8 {
		// Roughly 4 chars per token for English-like text.
		return (len(runes) + 3) / 4
	}
	// For CJK-heavy text, approximate 1 rune per token.
	return len(runes)
}

type UpstreamHTTPResult struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

func (s *GeminiMessagesCompatService) handleNativeNonStreamingResponse(c *gin.Context, resp *http.Response, isOAuth bool, account *Account, upstreamRequestID string) (*ClaudeUsage, error) {
	if s.cfg != nil && s.cfg.Gateway.GeminiDebugResponseHeaders {
		logger.LegacyPrintf("service.gemini_messages_compat", "[GeminiAPI] ========== Response Headers ==========")
		for key, values := range resp.Header {
			if strings.HasPrefix(strings.ToLower(key), "x-ratelimit") {
				logger.LegacyPrintf("service.gemini_messages_compat", "[GeminiAPI] %s: %v", key, values)
			}
		}
		logger.LegacyPrintf("service.gemini_messages_compat", "[GeminiAPI] ========================================")
	}

	respBody, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		return nil, err
	}

	if isOAuth {
		unwrappedBody, uwErr := unwrapGeminiResponse(respBody)
		if uwErr == nil {
			respBody = unwrappedBody
		}
	}
	observer := upstreamResponseModelObserverFromContext(c)
	if observer == nil {
		observer = beginUpstreamResponseModelObservation(c)
	}
	observer.ObserveGemini(respBody)
	observeGeminiImageOutputs(c, respBody)
	if sig, ok := detectGeminiResponseSignalInBody(respBody); ok {
		s.markGeminiResponseSignal(c, account, sig, false, upstreamRequestID)
	} else if isGeminiEmptyResponseBody(respBody) {
		s.markGeminiEmptyResponse(c, account, false, upstreamRequestID)
	}

	responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/json"
	}
	c.Data(resp.StatusCode, contentType, respBody)

	stashGeminiWebEstimateResponseBody(c, respBody)
	if u := extractGeminiUsage(respBody); u != nil {
		return u, nil
	}
	return &ClaudeUsage{}, nil
}

func (s *GeminiMessagesCompatService) handleNativeStreamingResponse(
	c *gin.Context,
	resp *http.Response,
	startTime time.Time,
	isOAuth bool,
	account *Account,
	upstreamRequestID string,
	firstOutputGuard *streamFirstOutputGuard,
	streamAttemptCtx context.Context,
) (*geminiNativeStreamResult, error) {
	if s.cfg != nil && s.cfg.Gateway.GeminiDebugResponseHeaders {
		logger.LegacyPrintf("service.gemini_messages_compat", "[GeminiAPI] ========== Streaming Response Headers ==========")
		for key, values := range resp.Header {
			if strings.HasPrefix(strings.ToLower(key), "x-ratelimit") {
				logger.LegacyPrintf("service.gemini_messages_compat", "[GeminiAPI] %s: %v", key, values)
			}
		}
		logger.LegacyPrintf("service.gemini_messages_compat", "[GeminiAPI] ====================================================")
	}

	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "text/event-stream; charset=utf-8"
	}
	isEventStream := strings.Contains(strings.ToLower(contentType), "text/event-stream")

	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		return nil, errors.New("streaming not supported")
	}
	if firstOutputGuard != nil && resp != nil && resp.Body != nil {
		firstOutputGuard.WatchClose(resp.Body)
	}

	clientStarted := false
	ensureClientStarted := func() {
		if clientStarted {
			return
		}
		if s.responseHeaderFilter != nil {
			responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
		}
		c.Status(resp.StatusCode)
		c.Header("Cache-Control", "no-cache")
		c.Header("Connection", "keep-alive")
		c.Header("X-Accel-Buffering", "no")
		c.Header("Content-Type", contentType)
		clientStarted = true
	}

	reader := newBoundedSSELineReader(resp.Body, s.cfg)
	usage := &ClaudeUsage{}
	observer := upstreamResponseModelObserverFromContext(c)
	if observer == nil {
		observer = beginUpstreamResponseModelObservation(c)
	}
	var firstTokenMs *int
	var best geminiResponseSignal
	finished := false
	var terminal geminiNativeStreamTerminalState
	sawDataEvent := false
	usableWritten := false
	lastWroteDataEvent := false
	fallback := &geminiSSEFallbackBody{}
	estimateSeenText := ""
	defer func() { stashGeminiWebEstimateOutputText(c, estimateSeenText) }()
	var callerCtx context.Context
	if c != nil && c.Request != nil {
		callerCtx = c.Request.Context()
	}

	for {
		line, err := reader.ReadLineString()
		// 读错误时 line 是未以换行结尾的残行，不透传也不参与用量统计；EOF 时的末行完整有效。
		if len(line) > 0 && (err == nil || errors.Is(err, io.EOF)) {
			trimmed := strings.TrimRight(line, "\r\n")
			if !isEventStream {
				if !sawDataEvent {
					fallback.AddLine(trimmed)
				}
				if firstTokenMs == nil {
					ms := int(time.Since(startTime).Milliseconds())
					firstTokenMs = &ms
					firstOutputGuard.Commit()
				}
				ensureClientStarted()
				_, _ = io.WriteString(c.Writer, line)
				flusher.Flush()
				usableWritten = true
			} else if strings.HasPrefix(trimmed, "data:") {
				payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
				// Drop empty keepalives and OpenAI-style [DONE]. Gemini CLI /
				// @google/genai throws "Incomplete JSON segment at the end" when
				// the stream closes with a residual unterminated SSE frame
				// (e.g. "data: [DONE]\n" without a trailing blank line).
				if payload == "[DONE]" {
					terminal.ObserveDone()
				}
				if payload != "" && payload != "[DONE]" {
					rawToWrite := payload

					var rawBytes []byte
					if isOAuth {
						innerBytes, unwrapErr := unwrapGeminiResponse([]byte(payload))
						if unwrapErr == nil {
							rawToWrite = string(innerBytes)
							rawBytes = innerBytes
						}
					} else {
						rawBytes = []byte(payload)
					}

					sawDataEvent = true
					terminal.ObserveEvent(rawBytes)
					finished = finished || gjson.GetBytes(rawBytes, "candidates.0.finishReason").String() != ""
					if sig, ok := detectGeminiResponseSignal(rawBytes); ok && sig.Kind > best.Kind {
						best = sig
					}
					if u := extractGeminiUsage(rawBytes); u != nil {
						usage = u
					}
					observer.ObserveGemini(rawBytes)
					observeGeminiImageOutputs(c, rawBytes)
					if len(rawBytes) > 0 {
						stashGeminiWebEstimateResponseBody(c, rawBytes)
						var geminiResp map[string]any
						if json.Unmarshal(rawBytes, &geminiResp) == nil {
							for _, part := range extractGeminiParts(geminiResp) {
								if text, ok := part["text"].(string); ok && text != "" && part["gemini_inline_image"] != true {
									_, estimateSeenText = computeGeminiTextDelta(estimateSeenText, text)
								}
							}
						}
					}

					classified := rawBytes
					if len(classified) == 0 {
						classified = []byte(rawToWrite)
					}
					// Visible TTFT (OpenAI-visible equivalent): thought/keepalive
					// frames do not start the meter; first-output budget still
					// commits on any non-empty data frame for failover safety.
					if firstTokenMs == nil && geminiPayloadStartsVisibleTTFT(classified) {
						ms := int(time.Since(startTime).Milliseconds())
						firstTokenMs = &ms
					}
					firstOutputGuard.Commit()
					ensureClientStarted()
					if geminiPayloadDeliveredUsableOutput(classified) {
						usableWritten = true
					}

					// Always emit a complete SSE frame. Pass-through of a single
					// ReadString line can leave "data: ...\n" without the event
					// delimiter when upstream omits the trailing blank line.
					_, _ = fmt.Fprintf(c.Writer, "data: %s\n\n", rawToWrite)
					flusher.Flush()
					lastWroteDataEvent = true
				} else if !sawDataEvent {
					// Empty / [DONE]-only streams must still reach the client so
					// finalizeGeminiSSESignal can mark empty-stream ops evidence.
					// Do not Commit: these are not useful first output.
					ensureClientStarted()
					_, _ = io.WriteString(c.Writer, line)
					flusher.Flush()
					lastWroteDataEvent = false
				} else if payload == "[DONE]" {
					// Consume the separator of the suppressed terminal frame.
					lastWroteDataEvent = true
				}
			} else if trimmed == "" {
				// Upstream follows each data event with a blank separator. The
				// data branch already wrote "data: ...\n\n"; re-emitting that
				// blank as keepalive "\n" yields "\n\n\n" and breaks framing.
				if lastWroteDataEvent {
					lastWroteDataEvent = false
				} else if downstreamRejectsSSEComments(c) {
					// go-genai / Antigravity CLI: odd bare "\n" → "\ndata:…" →
					// invalid stream chunk. Drop separator-as-keepalive for them.
					if !sawDataEvent {
						fallback.AddLine(trimmed)
					}
				} else {
					if !sawDataEvent {
						fallback.AddLine(trimmed)
					}
					// Relayed Edge heartbeats must reach the client even before
					// content; they do not Commit the first-output budget.
					ensureClientStarted()
					_, _ = fmt.Fprint(c.Writer, geminiNativeSSEKeepaliveFrame)
					flusher.Flush()
				}
			} else if isGeminiNativeSSEKeepalive(trimmed) {
				lastWroteDataEvent = false
				if !sawDataEvent {
					fallback.AddLine(trimmed)
				}
				if !downstreamRejectsSSEComments(c) {
					ensureClientStarted()
					_, _ = fmt.Fprint(c.Writer, geminiNativeSSEKeepaliveFrame)
					flusher.Flush()
				}
			} else if !sawDataEvent {
				lastWroteDataEvent = false
				fallback.AddLine(trimmed)
				if account != nil && !isOAuth {
					ensureClientStarted()
					_, _ = io.WriteString(c.Writer, line)
					flusher.Flush()
				}
			} else {
				lastWroteDataEvent = false
			}
			// Drop blank lines, SSE comments (":"), and other non-data fields.
			// @google/genai only accepts data: frames; forwarding ":\n\n"
			// heartbeats leaves residual buffer → Incomplete JSON at EOF.
		}

		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if geminiUpstreamUnexpectedEOF(err) && !geminiNativeStreamClientAborted(callerCtx) {
				noteGeminiStreamDisruptionWhenDelivered(callerCtx, s.accountRepo, account, usableWritten)
			}
			if foErr := streamFirstOutputFailoverIfBudgetFired(c, firstOutputGuard, streamAttemptCtx, callerCtx); foErr != nil {
				return nil, foErr
			}
			if geminiStreamAbortedWithBillableOutput(c, err, usage) {
				return &geminiNativeStreamResult{usage: usage, firstTokenMs: firstTokenMs, clientDisconnect: true, finished: finished}, nil
			}
			if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				ensureClientStarted()
				_, _ = fmt.Fprint(c.Writer, geminiNativeSSEErrorFrame(http.StatusBadGateway, "stream_read_error"))
				flusher.Flush()
			}
			return nil, err
		}
	}

	if foErr := streamFirstOutputFailoverIfBudgetFired(c, firstOutputGuard, streamAttemptCtx, callerCtx); foErr != nil {
		return nil, foErr
	}

	s.finalizeGeminiSSESignal(c, account, true, upstreamRequestID, best, sawDataEvent, fallback)

	// TK: 上游在任何终止事件之前干净 EOF 时不能再按成功收尾——此前无条件返回
	// nil error，把上游截断伪装成 `HTTP 200 + usage 0/0`：客户端拿到半截回答，
	// Ops 侧完全无感，断流账号继续按健康参与候选评分。字节已写给客户端，所以
	// 这里返回普通终止错误（不是 UpstreamFailoverError），禁止重放。
	if terminal.IsTruncated() && !geminiNativeStreamClientAborted(callerCtx) {
		noteGeminiStreamDisruptionWhenDelivered(callerCtx, s.accountRepo, account, usableWritten)
		ensureClientStarted()
		_, _ = fmt.Fprint(c.Writer, geminiNativeSSEErrorFrame(http.StatusBadGateway, GeminiNativeStreamTruncatedCode))
		flusher.Flush()
		return &geminiNativeStreamResult{usage: usage, firstTokenMs: firstTokenMs},
			recordGeminiNativeStreamTruncation(c, account, upstreamRequestID)
	}

	return &geminiNativeStreamResult{usage: usage, firstTokenMs: firstTokenMs}, nil
}

// ForwardAIStudioGET forwards a GET request to AI Studio (generativelanguage.googleapis.com) for
// endpoints like /v1beta/models and /v1beta/models/{model}.
//
// This is used to support Gemini SDKs that call models listing endpoints before generation.
func (s *GeminiMessagesCompatService) ForwardAIStudioGET(ctx context.Context, account *Account, path string) (*UpstreamHTTPResult, error) {
	if account == nil {
		return nil, errors.New("account is nil")
	}
	// path 会被直接拼到上游 base URL 后面，因此按路径护栏逐片段校验，
	// 见 upstream_path_guard.go。
	sanitizedPath, ok := sanitizedUpstreamPathSuffix(path)
	if !ok || sanitizedPath == "" {
		return nil, errors.New("invalid path")
	}
	path = sanitizedPath

	baseURL := account.GetGeminiBaseURL(geminicli.AIStudioBaseURL)
	normalizedBaseURL, err := s.validateUpstreamBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	fullURL := strings.TrimRight(normalizedBaseURL, "/") + path

	var proxyURL string
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, err
	}

	switch account.Type {
	case AccountTypeAPIKey:
		apiKey := strings.TrimSpace(account.GetCredential("api_key"))
		if apiKey == "" {
			return nil, errors.New("gemini api_key not configured")
		}
		req.Header.Set("x-goog-api-key", apiKey)
	case AccountTypeOAuth:
		if s.tokenProvider == nil {
			return nil, errors.New("gemini token provider not configured")
		}
		accessToken, err := s.tokenProvider.GetAccessToken(ctx, account)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+accessToken)
	default:
		return nil, fmt.Errorf("unsupported account type: %s", account.Type)
	}

	resp, err := s.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	wwwAuthenticate := resp.Header.Get("Www-Authenticate")
	filteredHeaders := responseheaders.FilterHeaders(resp.Header, s.responseHeaderFilter)
	if wwwAuthenticate != "" {
		filteredHeaders.Set("Www-Authenticate", wwwAuthenticate)
	}
	return &UpstreamHTTPResult{
		StatusCode: resp.StatusCode,
		Headers:    filteredHeaders,
		Body:       body,
	}, nil
}

// unwrapGeminiResponse 解包 Gemini OAuth 响应中的 response 字段
// 使用 gjson 零拷贝提取，避免完整 Unmarshal+Marshal
func unwrapGeminiResponse(raw []byte) ([]byte, error) {
	result := gjson.GetBytes(raw, "response")
	if result.Exists() && result.Type == gjson.JSON {
		return []byte(result.Raw), nil
	}
	return raw, nil
}

func convertGeminiToClaudeMessage(geminiResp map[string]any, originalModel string, rawData []byte, inlineData ...bool) (map[string]any, *ClaudeUsage) {
	includeInlineData := len(inlineData) == 0 || inlineData[0]
	usage := extractGeminiUsage(rawData)
	if usage == nil {
		usage = &ClaudeUsage{}
	}

	contentBlocks := make([]any, 0)
	sawToolUse := false
	if candidates, ok := geminiResp["candidates"].([]any); ok && len(candidates) > 0 {
		if cand, ok := candidates[0].(map[string]any); ok {
			if content, ok := cand["content"].(map[string]any); ok {
				if parts, ok := content["parts"].([]any); ok {
					for _, part := range parts {
						pm, ok := part.(map[string]any)
						if !ok {
							continue
						}
						if text, ok := pm["text"].(string); ok && text != "" && !isGeminiThoughtPart(pm) {
							if shouldDropGeminiInternalText(text) {
								continue
							}
							contentBlocks = append(contentBlocks, map[string]any{
								"type": "text",
								"text": text,
							})
						}
						if markdown, ok := geminiInlineImageMarkdown(pm); includeInlineData && ok {
							contentBlocks = append(contentBlocks, map[string]any{"type": "text", "text": markdown})
						}
						if fc, ok := pm["functionCall"].(map[string]any); ok {
							name, _ := fc["name"].(string)
							if strings.TrimSpace(name) == "" {
								name = "tool"
							}
							args := fc["args"]
							sawToolUse = true
							contentBlocks = append(contentBlocks, map[string]any{
								"type":  "tool_use",
								"id":    "toolu_" + randomHex(8),
								"name":  name,
								"input": normalizeGeminiFunctionArgs(args),
							})
						}
					}
				}
			}
		}
	}

	if groundingInfo := extractGeminiGroundingMetadata(geminiResp); groundingInfo != nil {
		if citations := geminiGroundingToAnthropicCitations(groundingInfo); len(citations) > 0 {
			for _, block := range contentBlocks {
				bm, ok := block.(map[string]any)
				if !ok || bm["type"] != "text" {
					continue
				}
				if text, _ := bm["text"].(string); strings.HasPrefix(text, "![image](data:") {
					continue
				}
				bm["citations"] = citations
				break
			}
		}
		if searchBlocks := geminiGroundingToAnthropicBlocks(groundingInfo); len(searchBlocks) > 0 {
			prefixed := make([]any, 0, len(searchBlocks)+len(contentBlocks))
			for _, sb := range searchBlocks {
				prefixed = append(prefixed, sb)
			}
			prefixed = append(prefixed, contentBlocks...)
			contentBlocks = prefixed
		}
	}

	stopReason := mapGeminiFinishReasonToClaudeStopReason(extractGeminiFinishReason(geminiResp))
	if sawToolUse {
		stopReason = "tool_use"
	}

	usageMap := map[string]any{
		"input_tokens":  usage.InputTokens,
		"output_tokens": usage.OutputTokens,
	}
	if usage.CacheReadInputTokens > 0 {
		usageMap["cache_read_input_tokens"] = usage.CacheReadInputTokens
	}

	resp := map[string]any{
		"id":            generateAnthropicMsgID(),
		"type":          "message",
		"role":          "assistant",
		"model":         originalModel,
		"content":       contentBlocks,
		"stop_reason":   stopReason,
		"stop_sequence": nil,
		"usage":         usageMap,
	}

	return resp, usage
}

func isGeminiInlineImageMIMEType(mimeType string) bool {
	switch mimeType {
	case "image/gif", "image/jpeg", "image/png", "image/webp":
		return true
	default:
		return false
	}
}

func isValidBase64(data string) bool {
	if data == "" {
		return false
	}
	_, err := base64.StdEncoding.DecodeString(data)
	return err == nil
}

func extractGeminiUsage(data []byte) *ClaudeUsage {
	usage := gjson.GetBytes(data, "usageMetadata")
	if !usage.IsObject() {
		return nil
	}
	prompt := usage.Get("promptTokenCount")
	cand := usage.Get("candidatesTokenCount")
	cached := usage.Get("cachedContentTokenCount")
	thoughts := usage.Get("thoughtsTokenCount")

	// 从 candidatesTokensDetails 提取 IMAGE 模态 token 数
	var imageTokens gjson.Result
	candidateDetails := usage.Get("candidatesTokensDetails")
	if candidateDetails.Exists() {
		candidateDetails.ForEach(func(_, detail gjson.Result) bool {
			if detail.Get("modality").String() == "IMAGE" {
				imageTokens = detail.Get("tokenCount")
				return false
			}
			return true
		})
	}

	// A frame without usage counters must not replace usage already seen in the stream.
	// Explicit zeroes are valid counters.
	if prompt.Type == gjson.Null && cand.Type == gjson.Null && cached.Type == gjson.Null &&
		thoughts.Type == gjson.Null && imageTokens.Type == gjson.Null {
		return nil
	}

	// 注意：Gemini 的 promptTokenCount 包含 cachedContentTokenCount，
	// 但 Claude 的 input_tokens 不包含 cache_read_input_tokens，需要减去。
	// prompt 被拦截时上游可能只报 cachedContentTokenCount，差值下限为 0。
	cacheReadTokens := int(cached.Int())
	return &ClaudeUsage{
		InputTokens:          max(int(prompt.Int())-cacheReadTokens, 0),
		OutputTokens:         int(cand.Int() + thoughts.Int()),
		CacheReadInputTokens: cacheReadTokens,
		ImageOutputTokens:    int(imageTokens.Int()),
	}
}

func asInt(v any) (int, bool) {
	switch t := v.(type) {
	case float64:
		return int(t), true
	case int:
		return t, true
	case int64:
		return int(t), true
	case json.Number:
		i, err := t.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	default:
		return 0, false
	}
}

// ParseGeminiRateLimitResetTime 解析 Gemini 格式的 429 响应，返回重置时间的 Unix 时间戳
func ParseGeminiRateLimitResetTime(body []byte) *int64 {
	// 第一阶段：gjson 结构化提取
	errMsg := gjson.GetBytes(body, "error.message").String()
	if looksLikeGeminiDailyQuota(errMsg) {
		if ts := nextGeminiDailyResetUnix(); ts != nil {
			return ts
		}
	}

	// 遍历 error.details 查找 reset delay。
	// Google 错误体常见两种位置：
	//  1) ErrorInfo.metadata.quotaResetDelay
	//  2) RetryInfo.retryDelay（部分代理会放到 metadata.retryDelay）
	var found *int64
	gjson.GetBytes(body, "error.details").ForEach(func(_, detail gjson.Result) bool {
		candidates := []string{
			detail.Get("metadata.quotaResetDelay").String(),
			detail.Get("retryDelay").String(),
			detail.Get("metadata.retryDelay").String(),
		}
		for index, v := range candidates {
			if index > 0 && detail.Get("@type").String() != "" && detail.Get("@type").String() != geminiRetryInfoTypeURL {
				continue
			}
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			if dur, err := time.ParseDuration(v); err == nil && dur > 0 {
				// Use ceil to avoid undercounting fractional seconds (e.g. 10.1s should not become 10s),
				// which can affect scheduling decisions around thresholds (like 10s).
				if index > 0 && dur > geminiRetryInfoMaxDelay {
					dur = geminiRetryInfoMaxDelay
				}
				ts := time.Now().Unix() + int64(math.Ceil(dur.Seconds()))
				found = &ts
				return false
			}
		}
		return true
	})
	if found != nil {
		return found
	}

	// 第二阶段：regex 回退匹配 "Please retry in Xs"
	matches := retryInRegex.FindStringSubmatch(string(body))
	if len(matches) == 2 {
		if dur, err := time.ParseDuration(matches[1] + "s"); err == nil {
			ts := time.Now().Unix() + int64(math.Ceil(dur.Seconds()))
			return &ts
		}
	}

	return nil
}

func parseGeminiSubsecondRetryResetTime(body []byte) *int64 {
	msg := gjson.GetBytes(body, "error.message")
	match := geminiSubsecondRetryRE.FindStringSubmatch(msg.Str)
	if match == nil {
		return nil
	}
	dur, err := time.ParseDuration(match[1])
	if err != nil || dur <= 0 {
		return nil
	}
	deadline := time.Now().Add(min(dur, geminiRetryInfoMaxDelay))
	ts := deadline.Unix()
	if deadline.Nanosecond() != 0 {
		ts++
	}
	return &ts
}

func looksLikeGeminiDailyQuota(message string) bool {
	m := strings.ToLower(message)
	if strings.Contains(m, "per day") || strings.Contains(m, "requests per day") || strings.Contains(m, "quota") && strings.Contains(m, "per day") {
		return true
	}
	return false
}

func nextGeminiDailyResetUnix() *int64 {
	reset := geminiDailyResetTime(time.Now())
	ts := reset.Unix()
	return &ts
}

func ensureGeminiFunctionCallThoughtSignatures(body []byte) []byte {
	// Fast path: only run when functionCall is present.
	if !bytes.Contains(body, []byte(`"functionCall"`)) {
		return body
	}

	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return body
	}

	contentsAny, ok := payload["contents"].([]any)
	if !ok || len(contentsAny) == 0 {
		return body
	}

	modified := false
	for _, c := range contentsAny {
		cm, ok := c.(map[string]any)
		if !ok {
			continue
		}
		partsAny, ok := cm["parts"].([]any)
		if !ok || len(partsAny) == 0 {
			continue
		}
		for _, p := range partsAny {
			pm, ok := p.(map[string]any)
			if !ok || pm == nil {
				continue
			}
			if fc, ok := pm["functionCall"].(map[string]any); !ok || fc == nil {
				continue
			}
			ts, _ := pm["thoughtSignature"].(string)
			if strings.TrimSpace(ts) == "" {
				pm["thoughtSignature"] = geminiDummyThoughtSignature
				modified = true
			}
		}
	}

	if !modified {
		return body
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return body
	}
	return b
}

func extractGeminiFinishReason(geminiResp map[string]any) string {
	if candidates, ok := geminiResp["candidates"].([]any); ok && len(candidates) > 0 {
		if cand, ok := candidates[0].(map[string]any); ok {
			if fr, ok := cand["finishReason"].(string); ok {
				return fr
			}
		}
	}
	return ""
}

func geminiTextPartIsThought(part map[string]any) bool {
	thought, ok := part["thought"].(bool)
	return ok && thought
}

func extractGeminiParts(geminiResp map[string]any) []map[string]any {
	if candidates, ok := geminiResp["candidates"].([]any); ok && len(candidates) > 0 {
		if cand, ok := candidates[0].(map[string]any); ok {
			if content, ok := cand["content"].(map[string]any); ok {
				if partsAny, ok := content["parts"].([]any); ok && len(partsAny) > 0 {
					out := make([]map[string]any, 0, len(partsAny))
					for _, p := range partsAny {
						pm, ok := p.(map[string]any)
						if !ok {
							continue
						}
						out = append(out, pm)
					}
					return out
				}
			}
		}
	}
	return nil
}

func extractGeminiInternalThinkingBlocks(geminiResp map[string]any) []string {
	parts := extractGeminiParts(geminiResp)
	if len(parts) == 0 {
		return nil
	}
	blocks := make([]string, 0, len(parts))
	for _, part := range parts {
		text, ok := part["text"].(string)
		if !ok || text == "" {
			continue
		}
		if !shouldDropGeminiInternalText(text) {
			continue
		}
		blocks = append(blocks, strings.TrimSpace(text))
	}
	if len(blocks) == 0 {
		return nil
	}
	return blocks
}

func shouldDropGeminiInternalText(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}
	if !strings.HasPrefix(trimmed, "{") || !strings.HasSuffix(trimmed, "}") {
		return false
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil {
		return false
	}
	typeVal, _ := payload["type"].(string)
	typeVal = strings.TrimSpace(strings.ToLower(typeVal))
	if typeVal != "thinking" {
		return false
	}
	_, hasSignature := payload["signature"]
	return hasSignature
}

func normalizeGeminiFunctionArgs(args any) map[string]any {
	switch v := args.(type) {
	case nil:
		return map[string]any{}
	case map[string]any:
		return v
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return map[string]any{}
		}
		var parsed any
		if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
			return map[string]any{}
		}
		obj, ok := parsed.(map[string]any)
		if !ok {
			return map[string]any{}
		}
		return obj
	default:
		b, err := json.Marshal(v)
		if err != nil || len(b) == 0 {
			return map[string]any{}
		}
		var parsed any
		if err := json.Unmarshal(b, &parsed); err != nil {
			return map[string]any{}
		}
		obj, ok := parsed.(map[string]any)
		if !ok {
			return map[string]any{}
		}
		return obj
	}
}

func computeGeminiTextDelta(seen, incoming string) (delta, newSeen string) {
	incoming = strings.TrimSuffix(incoming, "\u0000")
	if incoming == "" {
		return "", seen
	}

	// Cumulative mode: incoming contains full text so far.
	if strings.HasPrefix(incoming, seen) {
		return strings.TrimPrefix(incoming, seen), incoming
	}
	// Duplicate/rewind: ignore.
	if strings.HasPrefix(seen, incoming) {
		return "", seen
	}
	// Delta mode: treat incoming as incremental chunk.
	return incoming, seen + incoming
}

type geminiTextDelta struct {
	seen strings.Builder
}

// next returns the part of incoming that has not been emitted yet.
func (d *geminiTextDelta) next(incoming string) string {
	incoming = strings.TrimSuffix(incoming, "\u0000")
	if incoming == "" {
		return ""
	}
	seen := d.seen.String()

	// Cumulative mode: incoming contains full text so far.
	if strings.HasPrefix(incoming, seen) {
		delta := incoming[len(seen):]
		_, _ = d.seen.WriteString(delta)
		return delta
	}
	// Duplicate/rewind: ignore.
	if strings.HasPrefix(seen, incoming) {
		return ""
	}
	// Delta mode: treat incoming as incremental chunk.
	_, _ = d.seen.WriteString(incoming)
	return incoming
}

func (d *geminiTextDelta) reset() {
	d.seen.Reset()
}

func mapGeminiFinishReasonToClaudeStopReason(finishReason string) string {
	normalized := strings.ToUpper(strings.TrimSpace(finishReason))
	switch {
	case normalized == "MAX_TOKENS":
		return "max_tokens"
	case normalized == "STOP":
		return "end_turn"
	case antigravity.GeminiContentFilterFinishReason(normalized):
		return "refusal"
	default:
		return "end_turn"
	}
}

func convertClaudeMessagesToGeminiGenerateContent(body []byte, models ...string) ([]byte, error) {
	var model string
	if len(models) > 0 {
		model = models[0]
	}
	return convertClaudeMessagesToGeminiRequest(body, model, false)
}

// convertClaudeMessagesToGeminiRequest 同 convertClaudeMessagesToGeminiGenerateContent；
// markedThinkingSignatures 见 convertClaudeMessagesToGeminiContents。
func convertClaudeMessagesToGeminiRequest(body []byte, model string, markedThinkingSignatures bool) ([]byte, error) {
	var req map[string]any
	if err := json.Unmarshal(body, &req); err != nil {
		return nil, err
	}

	if model == "" {
		model, _ = req["model"].(string)
	}
	toolUseIDToName := make(map[string]string)

	systemText := extractClaudeSystemText(req["system"])
	contents, err := convertClaudeMessagesToGeminiContents(req["messages"], toolUseIDToName, gemini.SupportsMultimodalFunctionResponses(model), markedThinkingSignatures)
	if err != nil {
		return nil, err
	}

	out := make(map[string]any)
	if systemText != "" {
		out["systemInstruction"] = map[string]any{
			"parts": []any{map[string]any{"text": systemText}},
		}
	}
	out["contents"] = contents

	tools, err := convertClaudeToolsToGeminiTools(req["tools"])
	if err != nil {
		return nil, err
	}
	if tools != nil {
		out["tools"] = tools
	}
	toolConfig, err := claudeToolChoiceToGemini(req["tool_choice"])
	if err != nil {
		return nil, err
	}
	if toolConfig != nil {
		if tools == nil {
			return nil, errors.New("tool_choice requires tools")
		}
		out["toolConfig"] = toolConfig
	}

	generationConfig := convertClaudeGenerationConfig(req)
	imageConfig, err := geminiCompatGenerationOptions(req)
	if err != nil {
		return nil, err
	}
	if len(imageConfig) > 0 && generationConfig == nil {
		generationConfig = make(map[string]any)
	}
	for key, value := range imageConfig {
		generationConfig[key] = value
	}
	if generationConfig != nil {
		out["generationConfig"] = generationConfig
	}

	stripGeminiFunctionIDs(out)
	_ = antigravity.EnsureImageResponseModalities(out, model)
	_ = antigravity.OmitImageModelMaxOutputTokens(out, model)
	return json.Marshal(out)
}

func stripGeminiFunctionIDs(req map[string]any) {
	// Defensive cleanup: some upstreams reject unexpected `id` fields in functionCall/functionResponse.
	contents, ok := req["contents"].([]any)
	if !ok {
		return
	}
	for _, c := range contents {
		cm, ok := c.(map[string]any)
		if !ok {
			continue
		}
		contentParts, ok := cm["parts"].([]any)
		if !ok {
			continue
		}
		for _, p := range contentParts {
			pm, ok := p.(map[string]any)
			if !ok {
				continue
			}
			if fc, ok := pm["functionCall"].(map[string]any); ok && fc != nil {
				delete(fc, "id")
			}
			if fr, ok := pm["functionResponse"].(map[string]any); ok && fr != nil {
				delete(fr, "id")
			}
		}
	}
}

func extractClaudeSystemText(system any) string {
	switch v := system.(type) {
	case string:
		return strings.TrimSpace(v)
	case []any:
		var parts []string
		for _, p := range v {
			pm, ok := p.(map[string]any)
			if !ok {
				continue
			}
			if t, _ := pm["type"].(string); t != "text" {
				continue
			}
			if text, ok := pm["text"].(string); ok && strings.TrimSpace(text) != "" {
				parts = append(parts, text)
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	default:
		return ""
	}
}

// convertClaudeMessagesToGeminiContents 转换 Claude 历史。markedThinkingSignatures 为 true 时，思考块签名只有带
// geminiVertexThinkingSignatureMarker 的才回传（去掉标记），tool_use 的签名不受影响。
func convertClaudeMessagesToGeminiContents(messages any, toolUseIDToName map[string]string, multimodalToolResults bool, markedThinkingSignatures bool) ([]any, error) {
	arr, ok := messages.([]any)
	if !ok {
		return nil, errors.New("messages must be an array")
	}

	out := make([]any, 0, len(arr))
	// prevCallIDs 是最近一条 assistant 消息里 tool_use 的 id，按调用顺序。
	var prevCallIDs []string
	for _, m := range arr {
		mm, ok := m.(map[string]any)
		if !ok {
			continue
		}
		role, _ := mm["role"].(string)
		role = strings.ToLower(strings.TrimSpace(role))
		gRole := "user"
		if role == "assistant" {
			gRole = "model"
		}

		parts := make([]any, 0)
		droppedThinking := false
		var callIDs []string
		switch content := mm["content"].(type) {
		case string:
			// 字符串形式的 content，保留所有内容（包括空白）
			parts = append(parts, map[string]any{"text": content})
		case []any:
			// 如果只有一个 block，不过滤空白（让上游 API 报错）
			singleBlock := len(content) == 1
			var toolImageParts []any
			// pendingSignature 是历史思考块携带的真实 thoughtSignature，只交给紧随其后的那个 part；
			// 该 part 自带签名时作废，并行的后续调用保留占位签名。carriedIndex 是收到它的文本 part。
			var pendingSignature string
			carriedIndex := -1
			var resultPositions []int
			var resultIDs []string

			for _, block := range content {
				bm, ok := block.(map[string]any)
				if !ok {
					continue
				}
				// 历史思考块不回传给 Gemini：Gemini 的思考连续性由 thoughtSignature 承载。
				if bt, _ := bm["type"].(string); bt == "thinking" || bt == "reasoning" || bt == "redacted_thinking" {
					droppedThinking = true
					if sig, ok := historyThinkingSignature(bm, markedThinkingSignatures); ok {
						// 只带签名的空思考块是 antigravity 为它前面的文本 part 补发的签名。
						thinking, _ := bm["thinking"].(string)
						text, _ := bm["text"].(string)
						if strings.TrimSpace(thinking) == "" && strings.TrimSpace(text) == "" && attachSignatureToTrailingText(parts, sig, carriedIndex) {
							continue
						}
						pendingSignature = sig
					}
					continue
				}
				bt, _ := bm["type"].(string)
				switch bt {
				case "text":
					if text, ok := bm["text"].(string); ok {
						// 单个 block 时保留所有内容（包括空白）
						// 多个 blocks 时过滤掉空白
						if singleBlock || strings.TrimSpace(text) != "" {
							part := map[string]any{"text": text}
							if pendingSignature != "" {
								part["thoughtSignature"] = pendingSignature
								pendingSignature = ""
								carriedIndex = len(parts)
							}
							parts = append(parts, part)
						}
					}
				case "tool_use":
					id, _ := bm["id"].(string)
					name, _ := bm["name"].(string)
					if strings.TrimSpace(id) != "" && strings.TrimSpace(name) != "" {
						toolUseIDToName[id] = name
					}
					callIDs = append(callIDs, id)
					signature, _ := bm["signature"].(string)
					signature = strings.TrimSpace(signature)
					if signature == "" {
						signature = pendingSignature
					}
					pendingSignature = ""
					if signature == "" {
						signature = geminiDummyThoughtSignature
					}
					parts = append(parts, map[string]any{
						"thoughtSignature": signature,
						"functionCall": map[string]any{
							"name": name,
							"args": bm["input"],
						},
					})
				case "tool_result":
					toolUseID, _ := bm["tool_use_id"].(string)
					name := toolUseIDToName[toolUseID]
					if name == "" {
						name = "tool"
					}
					text := extractClaudeContentText(bm["content"])
					media := extractClaudeToolResultMediaParts(bm["content"])
					var inlineResponseParts []any
					var trailingMediaParts []any
					hasNonImageTrailing := false
					for _, mediaPart := range media {
						// Google /v1beta functionResponse.parts[] only permits image/*;
						// non-image documents (e.g. application/pdf) must be sent as sibling
						// inlineData parts in the user turn so both official /v1beta and
						// compatible upstreams accept them without 400 Unsupported MIME type.
						if multimodalToolResults && isGeminiFunctionResponseInlineMediaPart(mediaPart) {
							inlineResponseParts = append(inlineResponseParts, mediaPart)
						} else {
							trailingMediaParts = append(trailingMediaParts, mediaPart)
							if !isGeminiFunctionResponseInlineMediaPart(mediaPart) {
								hasNonImageTrailing = true
							}
						}
					}
					if text == "" && len(trailingMediaParts) > 0 {
						if hasNonImageTrailing {
							text = "[document attached below]"
						} else {
							text = "[image attached below]"
						}
					}
					result := map[string]any{"content": text}
					if isError, _ := bm["is_error"].(bool); isError {
						result = map[string]any{"error": text}
					}
					response := map[string]any{
						"name":     name,
						"response": result,
					}
					if len(inlineResponseParts) > 0 {
						response["parts"] = inlineResponseParts
					}
					toolImageParts = append(toolImageParts, trailingMediaParts...)
					resultPositions = append(resultPositions, len(parts))
					resultIDs = append(resultIDs, toolUseID)
					parts = append(parts, map[string]any{"functionResponse": response})
				case "image":
					if src, ok := bm["source"].(map[string]any); ok {
						if srcType, _ := src["type"].(string); srcType == "base64" {
							mediaType, _ := src["media_type"].(string)
							data, _ := src["data"].(string)
							if mediaType != "" && data != "" {
								parts = append(parts, map[string]any{
									"inlineData": map[string]any{
										"mimeType": mediaType,
										"data":     data,
									},
								})
							}
						}
					}
				case "document":
					if part := claudeDocumentToGeminiPart(bm); part != nil {
						parts = append(parts, part)
					} else if b, err := json.Marshal(bm); err == nil {
						parts = append(parts, map[string]any{"text": string(b)})
					}
				default:
					// best-effort: preserve unknown blocks as text
					if b, err := json.Marshal(bm); err == nil {
						parts = append(parts, map[string]any{"text": string(b)})
					}
				}
			}
			orderGeminiFunctionResponsesByCalls(parts, resultPositions, resultIDs, prevCallIDs)
			parts = append(parts, toolImageParts...)
		default:
			// ignore
		}
		if gRole == "model" {
			prevCallIDs = callIDs
		}
		// 只含思考块的消息去掉思考后为空，整条跳过（Gemini 拒收空 parts）。
		if droppedThinking && len(parts) == 0 {
			continue
		}

		out = append(out, map[string]any{
			"role":  gRole,
			"parts": parts,
		})
	}
	// Vertex requires a final tool-result turn to end with its last
	// functionResponse. Keep any following user content in a separate turn.
	if len(out) == 0 {
		return out, nil
	}
	last, _ := out[len(out)-1].(map[string]any)
	if last["role"] != "user" {
		return out, nil
	}
	parts, _ := last["parts"].([]any)
	for i := len(parts) - 1; i >= 0; i-- {
		part, _ := parts[i].(map[string]any)
		if _, ok := part["functionResponse"]; !ok {
			continue
		}
		if i+1 < len(parts) {
			last["parts"] = parts[:i+1]
			out = append(out, map[string]any{"role": "user", "parts": parts[i+1:]})
		}
		break
	}
	return out, nil
}

func extractClaudeContentText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		var sb strings.Builder
		for _, part := range t {
			pm, ok := part.(map[string]any)
			if !ok {
				continue
			}
			switch pm["type"] {
			case "text":
				if text, ok := pm["text"].(string); ok {
					_, _ = sb.WriteString(text)
				}
			case "document":
				if source, ok := pm["source"].(map[string]any); ok {
					if sourceType, _ := source["type"].(string); sourceType == "text" {
						if data, ok := source["data"].(string); ok && data != "" {
							if sb.Len() > 0 {
								_, _ = sb.WriteString("\n")
							}
							_, _ = sb.WriteString(data)
						}
					}
				}
			}
		}
		return sb.String()
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

// historyThinkingSignature 返回历史思考块上能回传给 Gemini 的签名。marked 为 true 时只认带
// geminiVertexThinkingSignatureMarker 的签名，并去掉标记。
func historyThinkingSignature(block map[string]any, marked bool) (string, bool) {
	signature, _ := block["signature"].(string)
	signature = strings.TrimSpace(signature)
	if marked {
		unmarked, found := strings.CutPrefix(signature, geminiVertexThinkingSignatureMarker)
		if !found {
			return "", false
		}
		signature = strings.TrimSpace(unmarked)
	}
	return signature, isRealGeminiThoughtSignature(signature)
}

// isRealGeminiThoughtSignature 判断历史块上的签名能否回传：空串与占位签名不算。
func isRealGeminiThoughtSignature(signature string) bool {
	signature = strings.TrimSpace(signature)
	return signature != "" && signature != geminiDummyThoughtSignature
}

// attachSignatureToTrailingText 把签名挂到 parts 末尾的文本 part 上，成功时返回 true。该 part 已有签名时，
// 只有签名是从前面思考块转来的（下标为 carriedIndex）才被覆盖：紧随文本的签名块才是这段文本自己的签名。
func attachSignatureToTrailingText(parts []any, signature string, carriedIndex int) bool {
	if len(parts) == 0 {
		return false
	}
	last, ok := parts[len(parts)-1].(map[string]any)
	if !ok {
		return false
	}
	if _, isText := last["text"]; !isText || (last["thoughtSignature"] != nil && carriedIndex != len(parts)-1) {
		return false
	}
	last["thoughtSignature"] = signature
	return true
}

// orderGeminiFunctionResponsesByCalls 把 user 消息里的 functionResponse 按上一条 model 消息的
// functionCall 顺序重排（按 tool_use_id 匹配），未知 id 的结果排在其后；其它 part 位置不变。
// 发往 Vertex v1 的 functionCall/functionResponse 不带 id，同名并行调用只能按位置对应。
func orderGeminiFunctionResponsesByCalls(parts []any, positions []int, resultIDs []string, callIDs []string) {
	if len(positions) < 2 || len(callIDs) == 0 {
		return
	}
	callOrder := make(map[string]int, len(callIDs))
	for i, id := range callIDs {
		if _, seen := callOrder[id]; !seen && id != "" {
			callOrder[id] = i
		}
	}
	order := make([]int, len(positions))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		rankA, knownA := callOrder[resultIDs[order[a]]]
		rankB, knownB := callOrder[resultIDs[order[b]]]
		if knownA != knownB {
			return knownA
		}
		return knownA && rankA < rankB
	})
	results := make([]any, len(positions))
	for i, pos := range positions {
		results[i] = parts[pos]
	}
	for i, pos := range positions {
		parts[pos] = results[order[i]]
	}
}

// claudeDocumentToGeminiPart 转换 document 块：base64 来源转为 inlineData，纯文本来源转为 text part；
// 其它来源返回 nil。
func claudeDocumentToGeminiPart(block map[string]any) map[string]any {
	source, ok := block["source"].(map[string]any)
	if !ok {
		return nil
	}
	data, _ := source["data"].(string)
	switch sourceType, _ := source["type"].(string); sourceType {
	case "base64":
		mediaType, _ := source["media_type"].(string)
		if mediaType == "" || data == "" {
			return nil
		}
		return map[string]any{"inlineData": map[string]any{"mimeType": mediaType, "data": data}}
	case "text":
		if data == "" {
			return nil
		}
		return map[string]any{"text": data}
	default:
		return nil
	}
}

// isGeminiFunctionResponseInlineMediaPart 报告 media part 是否适合放入 functionResponse.parts[]。
// Google 官方 /v1beta 的 functionResponse.parts[] 仅支持 image/*；application/pdf 等非图片文档
// 放进去会被官方报 400 Unsupported MIME type，必须作为 user turn 同级 inlineData part 传递。
func isGeminiFunctionResponseInlineMediaPart(part any) bool {
	pm, ok := part.(map[string]any)
	if !ok {
		return false
	}
	inlineData, ok := pm["inlineData"].(map[string]any)
	if !ok {
		return false
	}
	mimeType, _ := inlineData["mimeType"].(string)
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(mimeType)), "image/")
}

// extractClaudeToolResultMediaParts 取出 tool_result 里的图片与 base64 文档，按出现顺序。
func extractClaudeToolResultMediaParts(v any) []any {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	parts := make([]any, 0)
	for _, part := range arr {
		pm, ok := part.(map[string]any)
		if !ok {
			continue
		}
		if pm["type"] == "document" {
			if source, _ := pm["source"].(map[string]any); source["type"] == "base64" {
				if documentPart := claudeDocumentToGeminiPart(pm); documentPart != nil {
					parts = append(parts, documentPart)
				}
			}
			continue
		}
		if pm["type"] != "image" {
			continue
		}
		source, ok := pm["source"].(map[string]any)
		if !ok {
			continue
		}
		if sourceType, _ := source["type"].(string); sourceType != "base64" {
			continue
		}
		mediaType, _ := source["media_type"].(string)
		data, _ := source["data"].(string)
		if mediaType == "" || data == "" {
			continue
		}
		parts = append(parts, map[string]any{
			"inlineData": map[string]any{
				"mimeType": mediaType,
				"data":     data,
			},
		})
	}
	return parts
}

func convertClaudeToolsToGeminiTools(tools any) ([]any, error) {
	arr, ok := tools.([]any)
	if !ok || len(arr) == 0 {
		return nil, nil
	}

	hasWebSearch := false
	funcDecls := make([]any, 0, len(arr))
	for _, t := range arr {
		tm, ok := t.(map[string]any)
		if !ok {
			continue
		}
		if isClaudeWebSearchToolMap(tm) {
			hasWebSearch = true
			continue
		}

		var name, desc string
		var params any

		// 检查是否为 custom 类型工具 (MCP)
		toolType, _ := tm["type"].(string)
		if toolType == "custom" {
			// Custom 格式: 从 custom 字段获取 description 和 input_schema
			custom, ok := tm["custom"].(map[string]any)
			if !ok {
				continue
			}
			name, _ = tm["name"].(string)
			desc, _ = custom["description"].(string)
			params = custom["input_schema"]
		} else {
			// 标准格式: 从顶层字段获取
			name, _ = tm["name"].(string)
			desc, _ = tm["description"].(string)
			params = tm["input_schema"]
		}

		if name == "" {
			continue
		}

		// 为 nil params 提供默认值
		if params == nil {
			params = map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			}
		}
		// 清理 JSON Schema
		cleanedParams, err := tkCleanToolSchema(params)
		if err != nil {
			return nil, fmt.Errorf("invalid tool schema: %w", err)
		}

		funcDecls = append(funcDecls, map[string]any{
			"name":        name,
			"description": desc,
			"parameters":  cleanedParams,
		})
	}

	out := make([]any, 0, 2)
	if len(funcDecls) > 0 {
		out = append(out, map[string]any{
			"functionDeclarations": funcDecls,
		})
	}
	if hasWebSearch {
		out = append(out, map[string]any{
			"googleSearch": map[string]any{},
		})
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func normalizeGeminiRequestForAIStudio(body []byte) []byte {
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return body
	}

	tools, ok := payload["tools"].([]any)
	if !ok || len(tools) == 0 {
		return body
	}

	modified := false
	for _, rawTool := range tools {
		tool, ok := rawTool.(map[string]any)
		if !ok {
			continue
		}
		googleSearch, ok := tool["googleSearch"]
		if !ok {
			continue
		}
		if _, exists := tool["google_search"]; exists {
			continue
		}
		tool["google_search"] = googleSearch
		delete(tool, "googleSearch")
		modified = true
	}

	if !modified {
		return body
	}

	normalized, err := json.Marshal(payload)
	if err != nil {
		return body
	}
	return normalized
}

func claudeToolChoiceToGemini(raw any) (map[string]any, error) {
	if raw == nil {
		return nil, nil
	}
	mode := ""
	allowed := ""
	switch choice := raw.(type) {
	case string:
		switch strings.ToLower(strings.TrimSpace(choice)) {
		case "auto":
			mode = "AUTO"
		case "none":
			mode = "NONE"
		case "any", "required":
			mode = "ANY"
		default:
			return nil, fmt.Errorf("unsupported tool_choice %q", choice)
		}
	case map[string]any:
		if disabled, ok := choice["disable_parallel_tool_use"].(bool); ok && disabled {
			return nil, errors.New("disable_parallel_tool_use is not preserved on Gemini")
		}
		kind, _ := choice["type"].(string)
		switch strings.ToLower(strings.TrimSpace(kind)) {
		case "", "auto":
			mode = "AUTO"
		case "none":
			mode = "NONE"
		case "any":
			mode = "ANY"
		case "tool":
			name, _ := choice["name"].(string)
			name = strings.TrimSpace(name)
			if name == "" {
				return nil, errors.New("tool_choice requires a function name")
			}
			mode = "ANY"
			allowed = name
		default:
			return nil, fmt.Errorf("unsupported tool_choice type %q", kind)
		}
	default:
		return nil, errors.New("tool_choice must be a string or object")
	}
	config := map[string]any{"mode": mode}
	if allowed != "" {
		config["allowedFunctionNames"] = []any{allowed}
	}
	return map[string]any{"functionCallingConfig": config}, nil
}

func isClaudeWebSearchToolMap(tool map[string]any) bool {
	toolType, _ := tool["type"].(string)
	// A function named web_search is still a client-side function. This is
	// especially important for Chat Completions clients such as Hermes, whose
	// built-in runtime tools are represented as ordinary function tools.
	// Promote only explicitly typed server-side search tools to Gemini's
	// built-in googleSearch tool.
	return strings.HasPrefix(toolType, "web_search") || toolType == "google_search"
}

// cleanToolSchema 清理工具的 JSON Schema，移除 Gemini 不支持的字段。
// schema 节点和 annotation/const 值分开递归：关键字清洗只作用在 schema 上，
// 避免把 properties 里名为 examples 的字段，或 default/const 里的 pattern 当成 schema 关键字删掉。
// 字符串 const 收成 enum，Gemini 不接受 const 字段。
func cleanToolSchema(schema any) any {
	return cleanToolSchemaNode(schema, true)
}

// vertexSchemaFields 是 Vertex AI v1 Schema 类型的字段，其它关键字会被上游以 400 拒收
// （如 Unknown name "propertyNames"），见 https://docs.cloud.google.com/vertex-ai/docs/reference/rest/v1/Schema
var vertexSchemaFields = map[string]bool{
	"type": true, "format": true, "title": true, "description": true, "nullable": true, "default": true,
	"items": true, "minItems": true, "maxItems": true, "enum": true, "properties": true, "propertyOrdering": true,
	"required": true, "minProperties": true, "maxProperties": true, "minimum": true, "maximum": true,
	"minLength": true, "maxLength": true, "pattern": true, "example": true, "anyOf": true,
	"additionalProperties": true, "ref": true, "defs": true,
}

// vertexSchemaFormats 是同一参考页按类型列出的 format 取值。
var vertexSchemaFormats = map[string]map[string]bool{
	"STRING":  {"email": true, "byte": true, "date": true, "date-time": true, "password": true, "enum": true},
	"NUMBER":  {"float": true, "double": true},
	"INTEGER": {"int32": true, "int64": true},
}

func cleanToolSchemaNode(schema any, schemaNode bool) any {
	if schema == nil {
		return nil
	}

	switch v := schema.(type) {
	case map[string]any:
		if !schemaNode {
			cleaned := make(map[string]any, len(v))
			for key, value := range v {
				cleaned[key] = cleanToolSchemaNode(value, false)
			}
			return cleaned
		}

		cleaned := make(map[string]any)
		dropped := make(map[string]any)
		for key, value := range v {
			// 跳过不支持的字段
			if key == "$schema" || key == "$id" || key == "$ref" ||
				key == "$defs" || key == "definitions" ||
				key == "additionalProperties" || key == "patternProperties" || key == "minLength" ||
				key == "maxLength" || key == "minItems" || key == "maxItems" || key == "exclusiveMinimum" ||
				key == "deprecated" || key == "examples" {
				continue
			}
			// const 在下方折算为 enum。
			if key == "const" {
				continue
			}
			if key == "oneOf" {
				if _, hasAnyOf := v["anyOf"]; !hasAnyOf {
					key = "anyOf"
				}
			}
			if !vertexSchemaFields[key] {
				dropped[key] = value
				continue
			}

			switch key {
			case "properties", "defs":
				if propertySchemas, ok := value.(map[string]any); ok {
					cleanedProperties := make(map[string]any, len(propertySchemas))
					for propertyName, propertySchema := range propertySchemas {
						cleanedProperties[propertyName] = cleanToolSchemaNode(propertySchema, true)
					}
					cleaned[key] = cleanedProperties
				} else {
					cleaned[key] = cleanToolSchemaNode(value, false)
				}
			case "items":
				cleaned[key] = cleanToolSchemaNode(value, true)
			case "anyOf":
				if schemas, ok := value.([]any); ok {
					cleanedSchemas := make([]any, len(schemas))
					for i, childSchema := range schemas {
						cleanedSchemas[i] = cleanToolSchemaNode(childSchema, true)
					}
					cleaned[key] = cleanedSchemas
				} else {
					cleaned[key] = cleanToolSchemaNode(value, false)
				}
			default:
				cleaned[key] = cleanToolSchemaNode(value, false)
			}
		}
		if constValue, exists := v["const"]; exists {
			if stringValue, ok := constValue.(string); ok {
				if originalEnum, hasEnum := v["enum"].([]any); hasEnum {
					intersection := make([]any, 0, 1)
					for _, value := range originalEnum {
						if enumString, ok := value.(string); ok && enumString == stringValue {
							intersection = append(intersection, stringValue)
							break
						}
					}
					cleaned["enum"] = intersection
				} else {
					cleaned["enum"] = []any{stringValue}
				}
				if _, hasType := cleaned["type"]; !hasType {
					cleaned["type"] = "STRING"
				}
			}
			delete(cleaned, "const")
		}
		if enum, ok := cleaned["enum"].([]any); ok {
			if normalized, ok := normalizeGeminiEnum(enum); ok {
				cleaned["enum"] = normalized
			} else {
				delete(cleaned, "enum")
			}
		}
		// 规范化 type 字段为大写
		if typeVal, ok := cleaned["type"].(string); ok {
			cleaned["type"] = strings.ToUpper(typeVal)
		} else if typeValues, ok := cleaned["type"].([]any); ok {
			for _, typeValue := range typeValues {
				typeName, ok := typeValue.(string)
				if ok && !strings.EqualFold(typeName, "null") {
					cleaned["type"] = strings.ToUpper(typeName)
					break
				}
			}
			if _, ok := cleaned["type"].([]any); ok {
				delete(cleaned, "type")
			}
		}
		if cleaned["type"] == "INTEGER" {
			if minimum, ok := incrementIntegralSchemaBound(v["exclusiveMinimum"]); ok {
				if existing, exists := cleaned["minimum"]; !exists || schemaNumberLess(existing, minimum) {
					cleaned["minimum"] = minimum
				}
			}
		}
		if format, ok := cleaned["format"].(string); ok {
			typeName, _ := cleaned["type"].(string)
			if !vertexSchemaFormats[typeName][format] {
				dropped["format"] = format
				delete(cleaned, "format")
			}
		}
		appendDroppedSchemaConstraints(cleaned, dropped)
		return cleaned
	case []any:
		cleaned := make([]any, len(v))
		for i, item := range v {
			cleaned[i] = cleanToolSchemaNode(item, schemaNode)
		}
		return cleaned
	default:
		return v
	}
}

// appendDroppedSchemaConstraints 把删掉的关键字以提示写进 description 末尾，模型仍能读到这些约束。
// 按关键字排序，同一份 schema 每次得到相同的请求体。
func appendDroppedSchemaConstraints(schema map[string]any, dropped map[string]any) {
	keys := make([]string, 0, len(dropped))
	for key := range dropped {
		if !strings.HasPrefix(key, "$") {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return
	}
	sort.Strings(keys)
	hints := make([]string, 0, len(keys))
	for _, key := range keys {
		value, isString := dropped[key].(string)
		if !isString {
			encoded, err := json.Marshal(dropped[key])
			if err != nil {
				continue
			}
			value = string(encoded)
		}
		hints = append(hints, key+": "+value)
	}
	hint := "[Constraint: " + strings.Join(hints, ", ") + "]"
	if description, _ := schema["description"].(string); strings.TrimSpace(description) != "" {
		hint = description + " " + hint
	}
	schema["description"] = hint
}

func normalizeGeminiEnum(values []any) ([]any, bool) {
	normalized := make([]any, len(values))
	for i, value := range values {
		if stringValue, ok := value.(string); ok {
			normalized[i] = stringValue
			continue
		}

		switch value.(type) {
		case nil, bool, float32, float64, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, json.Number:
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, false
			}
			normalized[i] = string(encoded)
		default:
			return nil, false
		}
	}
	return normalized, true
}

func incrementIntegralSchemaBound(value any) (any, bool) {
	switch v := value.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v != math.Trunc(v) || v+1 <= v {
			return nil, false
		}
		return v + 1, true
	case int:
		if v == math.MaxInt {
			return nil, false
		}
		return v + 1, true
	case int64:
		if v == math.MaxInt64 {
			return nil, false
		}
		return v + 1, true
	case json.Number:
		i, err := v.Int64()
		if err != nil || i == math.MaxInt64 {
			return nil, false
		}
		return json.Number(fmt.Sprintf("%d", i+1)), true
	default:
		return nil, false
	}
}

func schemaNumberLess(left, right any) bool {
	leftNumber, leftOK := schemaNumberFloat64(left)
	rightNumber, rightOK := schemaNumberFloat64(right)
	return leftOK && rightOK && leftNumber < rightNumber
}

func schemaNumberFloat64(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, !math.IsNaN(v) && !math.IsInf(v, 0)
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		n, err := v.Float64()
		return n, err == nil && !math.IsInf(n, 0)
	default:
		return 0, false
	}
}

func convertClaudeGenerationConfig(req map[string]any) map[string]any {
	out := make(map[string]any)
	if mt, ok := asInt(req["max_tokens"]); ok && mt > 0 {
		out["maxOutputTokens"] = mt
	}
	if temp, ok := req["temperature"].(float64); ok {
		out["temperature"] = temp
	}
	if topP, ok := req["top_p"].(float64); ok {
		out["topP"] = topP
	}
	if stopSeq, ok := req["stop_sequences"].([]any); ok && len(stopSeq) > 0 {
		out["stopSequences"] = stopSeq
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (s *GeminiMessagesCompatService) extractImageInputSize(body []byte) string {
	var req struct {
		GenerationConfig *struct {
			ImageConfig *struct {
				ImageSize string `json:"imageSize"`
			} `json:"imageConfig"`
		} `json:"generationConfig"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}

	if req.GenerationConfig != nil && req.GenerationConfig.ImageConfig != nil {
		return strings.TrimSpace(req.GenerationConfig.ImageConfig.ImageSize)
	}

	return ""
}

func collectGeminiSSEObserved(cfg *config.Config, body io.Reader, isOAuth bool, observe func([]byte)) (map[string]any, *ClaudeUsage, geminiSSECollectStats, error) {
	collected, usage, _, stats, err := collectGeminiSSEObservedWithThinking(body, isOAuth, observe, cfg)
	return collected, usage, stats, err
}
