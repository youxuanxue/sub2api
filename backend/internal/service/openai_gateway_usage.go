package service

// 本文件由 openai_gateway_service.go 纯移动拆分而来：用量记录、计费成本计算与
// Codex 用量快照。仅做代码搬迁，无任何行为变更。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"go.uber.org/zap"
)

// OpenAIRecordUsageInput input for recording usage
type OpenAIRecordUsageInput struct {
	Result              *OpenAIForwardResult
	APIKey              *APIKey
	User                *User
	Account             *Account
	Subscription        *UserSubscription
	InboundEndpoint     string
	UpstreamEndpoint    string
	UserAgent           string // 请求的 User-Agent
	IPAddress           string // 请求的客户端 IP 地址
	SessionID           string // 客户端显式会话标识（session_id / session-id / X-Session-Id 等），仅用于用量行会话关联
	CodexInstallationID string // 出站 installation_id（指纹收敛后）；空表示不适用/未测
	RequestPayloadHash  string
	APIKeyService       APIKeyQuotaUpdater
	QuotaPlatform       string // user×platform quota platform resolved by the handler before async billing.
	TkHoldRequestID     string // pre-flight balance hold key consumed by usage billing settlement.
	// PricingAt 是请求级定价时刻（请求开始捕获，与利润门的 D 同源）：高峰因子
	// 按该时刻计算，保证同一请求从准入到扣费不中途变价。零值回退记录时刻
	//（既有行为），供未装配的路径（图片/异步/cyber 等）沿用。
	PricingAt time.Time
	// CyberBlocked 为 true 时把该用量行标记为 cyber（request_type=cyber），计费逻辑不变。
	CyberBlocked bool
	// NativeCompactionV2 is an orthogonal semantic flag captured by the
	// Responses handler from stream=true + compaction_trigger. It never stores
	// the request payload and does not replace the transport request type.
	NativeCompactionV2 bool
	ChannelUsageFields
	// GatewayLatencyMs is TokenKey dashboard transfer latency (auth+routing), excluding upstream/body wait and queue waits.
	GatewayLatencyMs *int
}

// CyberPolicyUsageInput 是 cyber 拒绝、未走正常 RecordUsage 的请求记录用量的入参。
// 用量按上游真实 token 计费，与 WS cyber 及正常请求口径一致（InputTokens/OutputTokens
// 取自上游 response.failed 报告的 usage，即 mark.UpstreamInTok/OutTok）。
type CyberPolicyUsageInput struct {
	APIKey        *APIKey
	Account       *Account
	Subscription  *UserSubscription
	RequestID     string
	Model         string
	UpstreamModel string
	PricingAt     time.Time
	Stream        bool
	InputTokens   int
	OutputTokens  int
	// 渠道归因与请求级 meta，使 cyber 计费行与正常 RecordUsage 行口径一致
	// （否则 cyber 行 channel_id 等为空，渠道维度统计会遗漏 cyber 命中）。
	InboundEndpoint    string
	UpstreamEndpoint   string
	UserAgent          string
	IPAddress          string
	SessionID          string
	RequestPayloadHash string
	APIKeyService      APIKeyQuotaUpdater
	NativeCompactionV2 bool
	ChannelUsageFields
}

// RecordCyberPolicyUsageLog 为被上游 cyber_policy 拒绝、未走正常 RecordUsage 的请求
// （HTTP forward 返回错误路径）记录用量并按上游真实 token 计费，使其与 WS cyber 路径、
// 与正常请求的计费口径统一（不再是 tokens=0 免费行）。token 取自上游 response.failed
// 报告的 usage（非流式直接拒通常为 0，cost 随之为 0）。复用 RecordUsage 完成成本计算、
// 扣费与用量行写入（request_type=cyber 由 CyberBlocked 置位）。仅 forward 返回错误的
// 路径由 handler 调用，避免与成功路径的正常 RecordUsage 重复。
func (s *OpenAIGatewayService) RecordCyberPolicyUsageLog(ctx context.Context, in CyberPolicyUsageInput) {
	if s == nil || in.APIKey == nil || in.APIKey.User == nil || in.Account == nil || strings.TrimSpace(in.Model) == "" {
		return
	}
	forwardInputModel := strings.TrimSpace(in.Model)
	if mapped := strings.TrimSpace(in.ChannelMappedModel); mapped != "" {
		forwardInputModel = mapped
	}
	billingModel := resolveOpenAIForwardModel(in.Account, forwardInputModel, "")
	upstreamModel := strings.TrimSpace(in.UpstreamModel)
	if upstreamModel == "" {
		upstreamModel = normalizeOpenAIModelForUpstream(in.Account, billingModel)
	}
	result := &OpenAIForwardResult{
		RequestID:     in.RequestID,
		Model:         in.Model,
		BillingModel:  billingModel,
		UpstreamModel: upstreamModel,
		Stream:        in.Stream,
		Usage: OpenAIUsage{
			InputTokens:  in.InputTokens,
			OutputTokens: in.OutputTokens,
		},
	}
	if err := s.RecordUsage(ctx, &OpenAIRecordUsageInput{
		Result:             result,
		APIKey:             in.APIKey,
		User:               in.APIKey.User,
		Account:            in.Account,
		Subscription:       in.Subscription,
		PricingAt:          in.PricingAt,
		InboundEndpoint:    in.InboundEndpoint,
		UpstreamEndpoint:   in.UpstreamEndpoint,
		UserAgent:          in.UserAgent,
		IPAddress:          in.IPAddress,
		SessionID:          in.SessionID,
		RequestPayloadHash: in.RequestPayloadHash,
		APIKeyService:      in.APIKeyService,
		ChannelUsageFields: in.ChannelUsageFields,
		CyberBlocked:       true,
		NativeCompactionV2: in.NativeCompactionV2,
	}); err != nil {
		logger.LegacyPrintf("service.openai_gateway", "cyber usage record failed: request_id=%s err=%v", in.RequestID, err)
	}
}

// ResolveUserGroupRateMultiplier is for admission, profit checks, and balance
// estimates: it uses Resolve, which falls back to 1 when the user-rate lookup
// fails. Formal settlement must call ResolveForBilling (via prepare/settle
// owners) and must not charge that estimate.
func (s *OpenAIGatewayService) ResolveUserGroupRateMultiplier(ctx context.Context, userID, groupID int64, groupDefaultMultiplier float64) float64 {
	if s == nil {
		return groupDefaultMultiplier
	}
	resolver := s.userGroupRateResolver
	if resolver == nil {
		resolver = newUserGroupRateResolver(nil, nil, resolveUserGroupRateCacheTTL(s.cfg), nil, "service.openai_gateway")
	}
	return resolver.Resolve(ctx, userID, groupID, groupDefaultMultiplier)
}

// openAIUsagePricingAt 返回本次用量记录使用的定价时刻：优先请求级 PricingAt
// （与利润门 D 同源同刻），未装配时回退记录时刻（既有行为）。
func openAIUsagePricingAt(input *OpenAIRecordUsageInput) time.Time {
	if input != nil && !input.PricingAt.IsZero() {
		return input.PricingAt
	}
	return timezone.Now()
}

func groupBillsOpenAIFastAtStandard(apiKey *APIKey, account *Account, serviceTier string) bool {
	if apiKey == nil || apiKey.Group == nil || !apiKey.Group.FreeOpenAIFast {
		return false
	}
	if account == nil || !account.IsOpenAI() {
		return false
	}
	if !groupSupportsOpenAIFast(apiKey.Group.Platform) {
		return false
	}
	switch normalizeBillingServiceTier(serviceTier) {
	case "priority", "fast":
		return true
	default:
		return false
	}
}

// 运营 preflight SQL（B2-④，上线/放量前人工执行；是一次性运营检查，不是迁移，
// 不要放进 migrations/）。用于在放量前扫出「保存期门禁（B2-③）生效前就已存在、
// 或绕过门禁写入」的无价 ollama_cloud 账号；三条都期望 0 行，均为可直接执行的
// 完整语句，在【业务主库】accounts 表跑；命中处置与存量盘点（第 0 条）见完整
// 迁移手册（运营文档）。已定价模型集合（22 名）取自 billing_service.go
// fallbackPrices 的 ollama 条目：18 条字面名 + 家族兜底可计费的
// kimi-k2.7-code / deepseek-v4.1-flash；查询里 regexp_replace 剥 :tag 的二级
// 比对与两级查价同源。
//
//	-- 1) model_mapping 目标值必须全部有价；期望 0 行（命中先甄别家族兜底
//	--    误报，再补价或改 mapping）
//	WITH priced(model) AS (VALUES
//	  ('nemotron-3-super'),('glm-5.3'),('gpt-oss:120b'),('glm-5.3-flash'),
//	  ('kimi-k2.6'),('kimi-k3'),('deepseek-v4.1-flash'),('minimax-m2.7'),
//	  ('mistral-large-3:675b'),('glm-5.1'),('glm-5.2'),('gpt-oss:20b'),
//	  ('qwen3.5:397b'),('kimi-k2.7-code'),('nemotron-3-nano:30b'),('minimax-m3'),
//	  ('gemma4:31b'),('nemotron-3-ultra'),('deepseek-v4-flash:0731'),
//	  ('deepseek-v4-pro:0813'),('deepseek-v4-flash'),('deepseek-v4-pro'))
//	SELECT a.id, a.name, kv.key AS source_model, kv.value AS target_model
//	FROM accounts a,
//	  jsonb_each_text(COALESCE(a.credentials->'model_mapping','{}'::jsonb)) AS kv
//	WHERE a.deleted_at IS NULL AND a.platform = 'ollama_cloud'
//	  AND btrim(kv.value) <> ''
//	  AND lower(btrim(kv.value)) NOT IN (SELECT model FROM priced)
//	  AND lower(regexp_replace(btrim(kv.value), ':.*$', '')) NOT IN (SELECT model FROM priced);
//
//	-- 1b) extra.allowed_models 清单值必须全部有价（清单存 accounts.extra，不在
//	--    credentials；与 model_mapping 是同地位的两条可出站来源）；期望 0 行
//	WITH priced(model) AS (VALUES
//	  ('nemotron-3-super'),('glm-5.3'),('gpt-oss:120b'),('glm-5.3-flash'),
//	  ('kimi-k2.6'),('kimi-k3'),('deepseek-v4.1-flash'),('minimax-m2.7'),
//	  ('mistral-large-3:675b'),('glm-5.1'),('glm-5.2'),('gpt-oss:20b'),
//	  ('qwen3.5:397b'),('kimi-k2.7-code'),('nemotron-3-nano:30b'),('minimax-m3'),
//	  ('gemma4:31b'),('nemotron-3-ultra'),('deepseek-v4-flash:0731'),
//	  ('deepseek-v4-pro:0813'),('deepseek-v4-flash'),('deepseek-v4-pro'))
//	SELECT a.id, a.name, btrim(m.value) AS allowed_model
//	FROM accounts a, jsonb_array_elements_text(a.extra->'allowed_models') AS m
//	WHERE a.deleted_at IS NULL AND a.platform = 'ollama_cloud'
//	  AND jsonb_typeof(a.extra->'allowed_models') = 'array'
//	  AND btrim(m.value) <> ''
//	  AND lower(btrim(m.value)) NOT IN (SELECT model FROM priced)
//	  AND lower(regexp_replace(btrim(m.value), ':.*$', '')) NOT IN (SELECT model FROM priced);
//
//	-- 2) 空 mapping 账号必须有「有效清单」（非空字符串数组）；期望 0 行
//	--    （空 mapping + 合法清单是合规形态，不算命中；此处命中的是既无 mapping
//	--    又无有效清单的账号——运行时 deny-all，需补 allowed_models/mapping 或下线）
//	SELECT a.id, a.name, a.status, a.schedulable,
//	  CASE WHEN NOT (a.extra ? 'allowed_models') THEN 'no_allowed_models_key'
//	    WHEN jsonb_typeof(a.extra->'allowed_models') <> 'array' THEN 'allowed_models_not_array'
//	    WHEN NOT EXISTS (SELECT 1 FROM jsonb_array_elements_text(a.extra->'allowed_models')
//	                     WHERE btrim(value) <> '') THEN 'allowed_models_empty'
//	  END AS reason
//	FROM accounts a
//	WHERE a.deleted_at IS NULL AND a.platform = 'ollama_cloud'
//	  AND COALESCE(a.credentials->'model_mapping','{}'::jsonb) = '{}'::jsonb
//	  AND (NOT (a.extra ? 'allowed_models')
//	    OR jsonb_typeof(a.extra->'allowed_models') <> 'array'
//	    OR NOT EXISTS (SELECT 1 FROM jsonb_array_elements_text(a.extra->'allowed_models')
//	                   WHERE btrim(value) <> ''));
//
// 上线后观察断言：日志中 `openai_usage.pricing_missing_record_zero_cost` 出现
// 次数必须为 0（出现即回滚放量）。定价门禁已前移到上游 I/O 之前的请求期预检
// （openai_gateway_ollama_cloud_pricing_preflight.go，未定价直接 400，不发上游）；
// 记账阶段不再拒绝——这里只保留零成本落账 + 本告警作为「预检漏放」的兜底观测，
// 两者不互相遮蔽：告警出现即说明有请求绕过了预检，需要排查而不是靠记账阶段补拒。
//

func (usage OpenAIUsage) billingUsageTokens() UsageTokens {
	creationTokens := usage.CacheCreationInputTokens
	if creationTokens <= 0 {
		creationTokens = max(usage.CacheCreation5mTokens, 0) + max(usage.CacheCreation1hTokens, 0)
	}
	tokens := UsageTokens{
		InputTokens:            max(usage.InputTokens-usage.CacheReadInputTokens-creationTokens, 0),
		ImageInputTokens:       max(usage.ImageInputTokens-usage.ImageCacheReadTokens, 0),
		ImageCacheReadTokens:   usage.ImageCacheReadTokens,
		OutputTokens:           usage.OutputTokens,
		CacheCreationTokens:    creationTokens,
		CacheCreation5mTokens:  usage.CacheCreation5mTokens,
		CacheCreation1hTokens:  usage.CacheCreation1hTokens,
		CacheCreation30mTokens: usage.CacheCreation30mInputTokens,
		CacheCreation12hTokens: usage.CacheCreation12hInputTokens,
		CacheReadTokens:        usage.CacheReadInputTokens,
		ImageOutputTokens:      usage.ImageOutputTokens,
	}
	return tokens
}

// RecordUsage records usage and deducts balance
func (s *OpenAIGatewayService) RecordUsage(ctx context.Context, input *OpenAIRecordUsageInput) error {
	if input == nil {
		return errors.New("openai usage input is nil")
	}
	// TK: settlement owns the handed-off pre-flight hold, so no path out of
	// RecordUsage may leave the usage_holds row behind. Only a committed
	// settlement consumes it in-transaction (tkConsumeBalanceHoldInTx); every
	// other exit must refund it here, or the reservation pins real user balance
	// until the 30-minute reconciler TTL. That covers an early return below (nil
	// result, shadow-credential failure, a pricing error that is not
	// pricing-unavailable), a dedup/fingerprint rejection where Apply returns
	// before applying effects, and the legacy postUsageBilling fallback which
	// has no hold handling at all.
	//
	// holdSettled is set only on the committed path, so the deferred release is
	// skipped exactly when the hold is already gone. Even if the two raced, both
	// are `DELETE ... RETURNING` guarded, so the second finds no row and moves no
	// money — this can never double-refund.
	holdRequestID := strings.TrimSpace(input.TkHoldRequestID)
	holdSettled := false
	if holdRequestID != "" {
		defer func() {
			if !holdSettled {
				s.TkReleaseHoldIfUnconsumed(ctx, holdRequestID)
			}
		}()
	}
	result := input.Result
	if result == nil {
		return errors.New("openai usage result is nil")
	}
	if facts, ok := result.ProtocolRouteFacts(); ok {
		input.UpstreamEndpoint = facts.UpstreamEndpoint()
		result.UpstreamEndpoint = facts.UpstreamEndpoint()
		result.UpstreamModel = preferUsageUpstreamModel(result.UpstreamModel, facts.ResolvedModel())
	}
	// 成功响应清零累计 403 计数。必须覆盖阶梯递增侧的全部 platform
	// （UsesOpenAI403Ladder），而不只是 openai：CN 供应商与 OpenCodeGo 同样会被
	// handle403 喂进这个阶梯，若此处漏掉它们，计数只增不减，健康账号会在 180 分钟
	// 窗口内攒够 3 次零散 403 后被永久禁用。
	if s.rateLimitService != nil && input.Account != nil && UsesOpenAI403Ladder(input.Account.Platform) {
		s.rateLimitService.ResetOpenAI403Counter(ctx, input.Account.ID)
	}

	apiKey := input.APIKey
	user := input.User
	account := input.Account
	subscription := input.Subscription
	quotaPlatform := input.QuotaPlatform
	if quotaPlatform == "" {
		quotaPlatform = PlatformFromAPIKey(apiKey)
		if quotaPlatform == PlatformComposite && account != nil {
			quotaPlatform = account.Platform
		}
	}
	ctx = usagePricingContext(ctx, apiKey, quotaPlatform)
	if !isOpenAIVideoUsageResult(result) {
		ApplyOpenAIImageBillingResolution(result)
	}

	// Get rate multiplier / customer cost. Settlement owner is
	// settleOpenAICustomerFacingCost (shared with response usage.cost preview).
	pricingAt := openAIUsagePricingAt(input)
	billingAccount := account
	if account.IsShadow() {
		var resolveErr error
		billingAccount, resolveErr = resolveCredentialAccount(ctx, s.accountRepo, account)
		if resolveErr != nil {
			return resolveErr
		}
	}
	logServiceTierBillingDowngrade("service.openai_gateway", account, result.RequestID, ApplyOpenAIServiceTierBillingResolution(billingAccount, result))

	costInput := &openAICustomerFacingCostInput{
		Result:             result,
		APIKey:             apiKey,
		User:               user,
		Account:            account,
		BillingAccount:     billingAccount,
		PricingAt:          pricingAt,
		ChannelUsageFields: input.ChannelUsageFields,
	}

	var cost *CostBreakdown
	var err error
	var multiplier, imageMultiplier, videoMultiplier float64
	var billingModels []string
	var serviceTier string
	var tokens UsageTokens
	var longContextBillingGate *bool
	var actualInputTokens int

	if result.PrecomputedCost != nil && result.PrecomputedCost.openAISettlement != nil {
		cost = result.PrecomputedCost
		prepared := result.PrecomputedCost.openAISettlement
		multiplier = prepared.Multiplier
		imageMultiplier = prepared.ImageMultiplier
		videoMultiplier = prepared.VideoMultiplier
		billingModels = prepared.BillingModels
		serviceTier = prepared.ServiceTier
		tokens = prepared.Tokens
		longContextBillingGate = prepared.LongContextBillingGate
		actualInputTokens = prepared.ActualInputTokens
	} else {
		var settled *openAICustomerFacingCostSettlement
		settled, err = s.settleOpenAICustomerFacingCost(ctx, costInput)
		if err != nil {
			if !isUsagePricingUnavailableError(err) {
				return err
			}
			prepared, prepareErr := s.prepareOpenAICustomerFacingCostInputs(ctx, costInput)
			if prepareErr != nil {
				return prepareErr
			}
			logger.L().With(
				zap.String("component", "service.openai_gateway"),
				zap.Strings("billing_models", prepared.BillingModels),
				zap.String("requested_model", input.OriginalModel),
				zap.String("mapped_model", input.ChannelMappedModel),
				zap.String("upstream_model", result.UpstreamModel),
				zap.Int64("api_key_id", apiKey.ID),
				zap.Int64("account_id", account.ID),
			).Warn("openai_usage.pricing_missing_record_zero_cost", zap.Error(err))
			cost = &CostBreakdown{BillingMode: string(BillingModeToken)}
			multiplier = prepared.Multiplier
			imageMultiplier = prepared.ImageMultiplier
			videoMultiplier = prepared.VideoMultiplier
			billingModels = prepared.BillingModels
			serviceTier = prepared.ServiceTier
			tokens = prepared.Tokens
			longContextBillingGate = prepared.LongContextBillingGate
			actualInputTokens = prepared.ActualInputTokens
		} else {
			cost = settled.Cost
			multiplier = settled.Multiplier
			imageMultiplier = settled.ImageMultiplier
			videoMultiplier = settled.VideoMultiplier
			billingModels = settled.BillingModels
			serviceTier = settled.ServiceTier
			tokens = settled.Tokens
			longContextBillingGate = settled.LongContextBillingGate
			actualInputTokens = settled.ActualInputTokens
		}
	}
	billingModel := firstUsageBillingModel(billingModels)

	// Determine billing type
	isSubscriptionBilling := subscription != nil && apiKey.Group != nil && apiKey.Group.IsSubscriptionType()
	billingType := BillingTypeBalance
	if isSubscriptionBilling {
		billingType = BillingTypeSubscription
	}

	// Create usage log
	durationMs := int(result.Duration.Milliseconds())
	accountRateMultiplier := account.BillingRateMultiplier()

	// TK: served-but-zero-cost and family-floor observability probes.
	s.tkNotifyServedZeroCost(cost, result, apiKey, input, billingModels, actualInputTokens, multiplier, accountRateMultiplier)
	{
		reqModel := result.Model
		if input.OriginalModel != "" {
			reqModel = input.OriginalModel
		}
		fbUnits := int64(actualInputTokens) + int64(result.Usage.OutputTokens) +
			int64(result.Usage.CacheCreationInputTokens) + int64(result.Usage.CacheReadInputTokens) +
			int64(result.Usage.ImageOutputTokens)
		if fbUnits <= 0 && result.ImageCount > 0 {
			fbUnits = int64(result.ImageCount)
		}
		tkNotifyServedAtFallback(s.tkPricingMissingNotifier, s.billingService, cost, apiKey, firstUsageBillingModel(billingModels), reqModel, result.UpstreamModel, fbUnits)
	}

	requestID := resolveUsageBillingRequestID(ctx, result.RequestID)
	if result.OpenAIWSMode {
		if upstreamRequestID := strings.TrimSpace(result.RequestID); upstreamRequestID != "" {
			requestID = upstreamRequestID
		}
	}
	// Async Grok video: always use the stable task id for dedup (status + content polls
	// share one bill). Context-local client/local IDs would otherwise create a new row
	// per poll if Redis claim is lost.
	if result.VideoCount > 0 {
		if stable := StableGrokVideoBillingRequestID(firstNonEmpty(
			strings.TrimPrefix(strings.TrimSpace(result.RequestID), "grok-video:"),
			strings.TrimSpace(result.ResponseID),
			strings.TrimPrefix(strings.TrimSpace(requestID), "grok-video:"),
		)); stable != "" {
			requestID = stable
		}
	}

	// 确定 RequestedModel（渠道映射前的原始模型）
	requestedModel := result.Model
	if input.OriginalModel != "" {
		requestedModel = input.OriginalModel
	}
	sentModel := upstreamSentModel(result.Model, result.UpstreamModel)
	if result.UpstreamResponseModelConflict {
		logger.L().Warn("upstream_response_model_conflict",
			zap.String("platform", account.Platform),
			zap.Int64("account_id", account.ID),
			zap.String("request_id", requestID),
			zap.String("sent_model", sentModel),
			zap.String("selected_response_model", strings.TrimSpace(result.UpstreamResponseModel)),
		)
	}

	usageLog := &UsageLog{
		UserID:                   user.ID,
		APIKeyID:                 apiKey.ID,
		AccountID:                account.ID,
		RequestID:                requestID,
		UpstreamRequestID:        usageUpstreamRequestIDPtr(account, result.UpstreamHeaders, result.OpenAIWSMode),
		Model:                    result.Model,
		RequestedModel:           requestedModel,
		UpstreamModel:            optionalTrimmedStringPtr(result.UpstreamModel),
		UpstreamResponseModel:    optionalTrimmedStringPtr(result.UpstreamResponseModel),
		UpstreamModelMismatch:    upstreamModelMismatch(sentModel, result.UpstreamResponseModel),
		ServiceTier:              result.ServiceTier,
		ReasoningEffort:          result.ReasoningEffort,
		RequestedReasoningEffort: coalesceRequestedReasoningEffort(result.RequestedReasoningEffort, result.ReasoningEffort),
		NativeCompactionV2:       input.NativeCompactionV2,
		InboundEndpoint:          optionalTrimmedStringPtr(input.InboundEndpoint),
		UpstreamEndpoint:         optionalTrimmedStringPtr(input.UpstreamEndpoint),
		InputTokens:              actualInputTokens,
		OutputTokens:             result.Usage.OutputTokens,
		CacheCreationTokens:      result.Usage.CacheCreationInputTokens,
		CacheCreation5mTokens:    result.Usage.CacheCreation5mTokens,
		CacheCreation1hTokens:    result.Usage.CacheCreation1hTokens,
		CacheCreation30mTokens:   result.Usage.CacheCreation30mInputTokens,
		CacheCreation12hTokens:   result.Usage.CacheCreation12hInputTokens,
		CacheReadTokens:          result.Usage.CacheReadInputTokens,
		ImageOutputTokens:        result.Usage.ImageOutputTokens,
		ImageInputTokens:         result.Usage.ImageInputTokens,
		ImageCount:               result.ImageCount,
		ImageSize:                optionalTrimmedStringPtr(result.ImageSize),
		ImageInputSize:           optionalTrimmedStringPtr(result.ImageInputSize),
		ImageOutputSize:          optionalTrimmedStringPtr(result.ImageOutputSize),
		ImageSizeSource:          optionalTrimmedStringPtr(result.ImageSizeSource),
		ImageSizeBreakdown:       result.ImageSizeBreakdown,
		BillingTier:              openAIUsageLogBillingTier(result),
	}

	isVideoUsage := isOpenAIVideoUsageResult(result)
	if isVideoUsage {
		usageLog.VideoCount = result.VideoCount
		resolution := NormalizeVideoBillingResolutionForModel(billingModel, result.VideoResolution)
		usageLog.VideoResolution = optionalTrimmedStringPtr(resolution)
		videoDurationSeconds := int64(NormalizeVideoBillingDurationSecondsOrDefault(result.VideoDurationSeconds))
		usageLog.VideoDurationSeconds = &videoDurationSeconds
	}
	if cost != nil {
		usageLog.InputCost = cost.InputCost
		usageLog.OutputCost = cost.OutputCost
		usageLog.ImageOutputCost = cost.ImageOutputCost
		usageLog.CacheCreationCost = cost.CacheCreationCost
		usageLog.CacheReadCost = cost.CacheReadCost
		usageLog.TotalCost = cost.TotalCost
		usageLog.ActualCost = cost.ActualCost
		usageLog.LongContextBillingApplied = cost.LongContextBillingApplied
	}
	if isVideoUsage && (cost == nil || cost.BillingMode != string(BillingModeToken)) {
		usageLog.RateMultiplier = videoMultiplier
	} else if result.ImageCount > 0 && (cost == nil || cost.BillingMode != string(BillingModeToken)) {
		usageLog.RateMultiplier = imageMultiplier
	} else {
		usageLog.RateMultiplier = multiplier
	}
	usageLog.AccountRateMultiplier = &accountRateMultiplier
	usageLog.BillingType = billingType
	usageLog.Stream = result.Stream
	if input.CyberBlocked {
		usageLog.RequestType = RequestTypeCyberBlocked
	}
	usageLog.OpenAIWSMode = result.OpenAIWSMode
	usageLog.DurationMs = &durationMs
	usageLog.GatewayLatencyMs = input.GatewayLatencyMs
	usageLog.FirstTokenMs = result.FirstTokenMs
	usageLog.CreatedAt = time.Now()
	// 设置渠道信息
	usageLog.ChannelID = optionalInt64Ptr(input.ChannelID)
	usageLog.ModelMappingChain = optionalTrimmedStringPtr(input.ModelMappingChain)
	// 设置计费模式
	if cost != nil && cost.BillingMode != "" {
		billingMode := cost.BillingMode
		usageLog.BillingMode = &billingMode
	} else if isVideoUsage {
		billingMode := string(BillingModeVideo)
		usageLog.BillingMode = &billingMode
	} else if result.ImageCount > 0 {
		billingMode := string(BillingModeImage)
		usageLog.BillingMode = &billingMode
	} else {
		billingMode := string(BillingModeToken)
		usageLog.BillingMode = &billingMode
	}
	// 添加 UserAgent / IPAddress。取副本地址：指向 input 字段会让整个 input（含 Result
	// 及其引用的请求体）随异步写入的 usageLog 一直存活。
	if userAgent := input.UserAgent; userAgent != "" {
		usageLog.UserAgent = &userAgent
	}
	if ipAddress := input.IPAddress; ipAddress != "" {
		usageLog.IPAddress = &ipAddress
	}

	// 添加 SessionID（客户端显式会话标识；缺失/无效时保持 nil）
	usageLog.SessionID = optionalTrimmedStringPtr(input.SessionID)
	usageLog.CodexInstallationID = optionalTrimmedStringPtr(input.CodexInstallationID)

	if apiKey.GroupID != nil {
		usageLog.GroupID = apiKey.GroupID
	}
	if subscription != nil {
		usageLog.SubscriptionID = &subscription.ID
	}

	// 计算账号统计定价费用（使用最终上游模型匹配自定义规则）
	if apiKey.GroupID != nil {
		var mirroredTokenCost *float64
		if cost != nil {
			mirroredTokenCost = s.mirrorOpenAIAccountStatsTokenCost(
				ctx, result, apiKey, billingModels, pricingAt, tokens, serviceTier, longContextBillingGate, cost, openAISubscriptionLongContextExempt(billingAccount, result),
			)
		}
		applyAccountStatsCost(ctx, usageLog, s.channelService, s.billingService,
			account.ID, *apiKey.GroupID, result.UpstreamModel, result.Model,
			cost.TotalCost, pricingAt, mirroredTokenCost,
		)
	}

	simpleModeKeyRateLimitOnly := simpleModeKeyRateLimitBillingEnabled(s.cfg, apiKey)
	if s.cfg != nil && s.cfg.RunMode == config.RunModeSimple && !simpleModeKeyRateLimitOnly {
		writeUsageLogBestEffort(ctx, s.usageLogRepo, usageLog, "service.openai_gateway")
		logger.LegacyPrintf("service.openai_gateway", "[SIMPLE MODE] Usage recorded (not billed): user=%d, tokens=%d", usageLog.UserID, usageLog.TotalTokens())
		s.deferredService.ScheduleLastUsedUpdate(account.ID)
		return nil
	}

	_, holdConsumed, billingErr := applyUsageBilling(ctx, requestID, usageLog, &postUsageBillingParams{
		TkHoldRequestID:            input.TkHoldRequestID,
		Cost:                       cost,
		User:                       user,
		APIKey:                     apiKey,
		Account:                    account,
		Subscription:               subscription,
		RequestPayloadHash:         resolveUsageBillingPayloadFingerprint(ctx, input.RequestPayloadHash),
		IsSubscriptionBill:         isSubscriptionBilling && !simpleModeKeyRateLimitOnly,
		AccountRateMultiplier:      accountRateMultiplier,
		APIKeyService:              input.APIKeyService,
		Platform:                   quotaPlatform,
		SimpleModeKeyRateLimitOnly: simpleModeKeyRateLimitOnly,
	}, s.billingDeps(), s.usageBillingRepo)
	holdSettled = holdConsumed

	if billingErr != nil {
		usageLog.ActualCost = 0
		writeUsageLogBestEffort(ctx, s.usageLogRepo, usageLog, "service.openai_gateway")
		return billingErr
	}
	writeUsageLogBestEffort(ctx, s.usageLogRepo, usageLog, "service.openai_gateway")

	return nil
}

// hasIdentifiedOpenAIResponsePricing 判断上游自报的响应模型是否可以作为计费基准，
// 并回传它是否解析到了渠道级定价（供 responseModelBillingAdoptable 的跨定价源守卫使用，
// 避免为此再解析一次）。
// 只接受管理员为该模型显式配置的渠道定价，或价格表中能被确定性识别的条目；
// 刻意不接受按子串猜出来的系列兜底价，否则上游随便编一个含 "haiku" 的名字就能把
// 计费拉到最便宜的系列价上。详见 responseModelBillingDeclaration。
func (s *OpenAIGatewayService) hasIdentifiedOpenAIResponsePricing(ctx context.Context, model string, apiKey *APIKey) (identified bool, channelPriced bool) {
	model = strings.TrimSpace(model)
	if model == "" {
		return false, false
	}
	if s.resolveOpenAIChannelPricing(ctx, model, apiKey) != nil {
		return true, true
	}
	return s.billingService.HasIdentifiedTokenPricing(model), false
}

// openAILongContextBillingGate returns the per-account long-context opt-in.
// The flag is an OpenAI-only account setting, so other platforms (Grok) return
// nil — "no per-account gate" — and are governed by the group toggle alone.
// Returning a hardcoded false for them would veto the official model ladders
// (e.g. the Grok >=200k 2x card) that no account setting can ever re-enable.
func openAILongContextBillingGate(account *Account) *bool {
	if account == nil || !account.IsOpenAI() {
		return nil
	}
	enabled := account.IsOpenAILongContextBillingEnabled()
	return &enabled
}

// openAICustomerFacingCostInput feeds the single OpenAI customer-cost settlement
// owner shared by RecordUsage and response usage.cost preview.
type openAICustomerFacingCostInput struct {
	Result         *OpenAIForwardResult
	APIKey         *APIKey
	User           *User
	Account        *Account
	BillingAccount *Account
	PricingAt      time.Time
	ChannelUsageFields
}

// openAICustomerFacingCostPrepared holds multiplier / model / token inputs shared
// by settle and by RecordUsage metadata when PrecomputedCost short-circuits.
type openAICustomerFacingCostPrepared struct {
	Multiplier                     float64
	ImageMultiplier                float64
	VideoMultiplier                float64
	BaseMultiplier                 float64
	BillingModels                  []string
	ServiceTier                    string
	Tokens                         UsageTokens
	LongContextBillingGate         *bool
	DisableModelLongContextPricing bool
	ActualInputTokens              int
}

// openAICustomerFacingCostSettlement is the settled customer-facing cost plus
// RecordUsage metadata derived during the same preparation.
type openAICustomerFacingCostSettlement struct {
	Cost *CostBreakdown
	openAICustomerFacingCostPrepared
}

func (s *OpenAIGatewayService) prepareOpenAICustomerFacingCostInputs(
	ctx context.Context,
	in *openAICustomerFacingCostInput,
) (openAICustomerFacingCostPrepared, error) {
	var out openAICustomerFacingCostPrepared
	if in == nil || in.Result == nil {
		return out, nil
	}
	result := in.Result
	apiKey := in.APIKey
	user := in.User
	pricingAt := in.PricingAt
	if pricingAt.IsZero() {
		pricingAt = timezone.Now()
	}

	out.Tokens = result.Usage.billingUsageTokens()
	out.ActualInputTokens = out.Tokens.InputTokens

	multiplier := 1.0
	if s.cfg != nil {
		multiplier = s.cfg.Default.RateMultiplier
	}
	if apiKey != nil && apiKey.GroupID != nil && apiKey.Group != nil && user != nil {
		resolver := s.userGroupRateResolver
		if resolver == nil {
			resolver = newUserGroupRateResolver(nil, nil, resolveUserGroupRateCacheTTL(s.cfg), nil, "service.openai_gateway")
		}
		var err error
		multiplier, err = resolver.ResolveForBilling(ctx, user.ID, *apiKey.GroupID, apiKey.Group.RateMultiplier)
		if err != nil {
			return out, err
		}
	}
	baseMultiplier := multiplier
	multiplier, imageMultiplier := computePeakAwareMultipliers(apiKey, baseMultiplier, pricingAt)
	out.BaseMultiplier = baseMultiplier
	out.Multiplier = multiplier
	out.ImageMultiplier = imageMultiplier
	out.VideoMultiplier = resolveVideoRateMultiplier(apiKey, baseMultiplier)

	concreteBillingModel := forwardResultBillingModel(result.Model, result.UpstreamModel)
	if result.BillingModel != "" {
		concreteBillingModel = strings.TrimSpace(result.BillingModel)
	}
	if apiKey != nil && apiKey.Group != nil && apiKey.Group.Platform == PlatformComposite &&
		strings.TrimSpace(result.UpstreamModel) != "" &&
		strings.EqualFold(concreteBillingModel, strings.TrimSpace(result.Model)) &&
		!strings.EqualFold(strings.TrimSpace(result.Model), strings.TrimSpace(result.UpstreamModel)) &&
		(s.billingService == nil || !s.billingService.HasIdentifiedPositiveTokenPricing(result.Model)) {
		concreteBillingModel = strings.TrimSpace(result.UpstreamModel)
	}
	billingModel := concreteBillingModel
	if in.BillingModelSource == BillingModelSourceChannelMapped && in.ChannelMappedModel != "" && in.ChannelMappedModel != in.OriginalModel {
		billingModel = in.ChannelMappedModel
	}
	if in.BillingModelSource == BillingModelSourceRequested && in.OriginalModel != "" {
		billingModel = in.OriginalModel
	}
	if apiKey != nil && apiKey.Group != nil && apiKey.Group.Platform == PlatformComposite &&
		concreteBillingModel != "" && billingModel != concreteBillingModel &&
		!compositeAliasHasExplicitChannelPrice(s.resolveOpenAIChannelPricing(ctx, billingModel, apiKey), billingModel) {
		billingModel = concreteBillingModel
	}
	requestedForBilling := in.OriginalModel
	if requestedForBilling == "" {
		requestedForBilling = result.Model
	}
	billingAccount := in.BillingAccount
	if billingAccount == nil {
		billingAccount = in.Account
	}
	billingModel = settleBillingOnAccountServedModel(billingAccount, requestedForBilling, billingModel)
	billingModels := usageBillingModelCandidates(
		billingModel,
		result.BillingModel,
		in.ChannelMappedModel,
		in.OriginalModel,
		result.UpstreamModel,
		result.Model,
	)
	out.BillingModels = s.filterCNProviderBillingModelCandidates(ctx, in.Account, apiKey, billingModels)
	if result.ServiceTier != nil {
		out.ServiceTier = strings.TrimSpace(*result.ServiceTier)
	}
	out.LongContextBillingGate = openAILongContextBillingGate(billingAccount)
	out.DisableModelLongContextPricing = openAISubscriptionLongContextExempt(billingAccount, result)
	return out, nil
}

// settleOpenAICustomerFacingCost is the single owner for OpenAI customer-facing
// CostBreakdown (baseline calculate + response_model adoption + Free Fast ActualCost).
// RecordUsage and response usage.cost injection must both call this.
func (s *OpenAIGatewayService) settleOpenAICustomerFacingCost(
	ctx context.Context,
	in *openAICustomerFacingCostInput,
) (*openAICustomerFacingCostSettlement, error) {
	if in == nil || in.Result == nil {
		return nil, errors.New("openai customer cost input is nil")
	}
	prepared, err := s.prepareOpenAICustomerFacingCostInputs(ctx, in)
	if err != nil {
		return nil, err
	}

	pricingAt := in.PricingAt
	if pricingAt.IsZero() {
		pricingAt = timezone.Now()
	}
	billingAccount := in.BillingAccount
	if billingAccount == nil {
		billingAccount = in.Account
	}

	cost, err := s.calculateOpenAIRecordUsageCost(
		ctx,
		in.Result,
		in.APIKey,
		prepared.BillingModels,
		prepared.Multiplier,
		prepared.ImageMultiplier,
		prepared.VideoMultiplier,
		prepared.BaseMultiplier,
		prepared.Tokens,
		prepared.ServiceTier,
		prepared.LongContextBillingGate,
		pricingAt, prepared.DisableModelLongContextPricing,
	)
	if err != nil {
		return nil, err
	}

	billingModels := prepared.BillingModels
	baselineBillingModel := firstUsageBillingModel(billingModels)
	if responseModel := responseModelBillingDeclaration(
		in.BillingModelSource,
		in.Result.UpstreamResponseModel,
		in.Result.UpstreamResponseModelConflict,
		in.Result.ImageCount > 0 || in.Result.VideoCount > 0 || in.Result.WebSearchCalls > 0 ||
			in.Result.AudioUsage != nil || in.Result.SearchCount > 0,
	); responseModel != "" && !strings.EqualFold(responseModel, baselineBillingModel) {
		if identified, responseChannelPriced := s.hasIdentifiedOpenAIResponsePricing(ctx, responseModel, in.APIKey); identified {
			responseModels := s.filterCNProviderBillingModelCandidates(ctx, in.Account, in.APIKey, usageBillingModelCandidates(responseModel))
			responseCost, responseErr := s.calculateOpenAIRecordUsageCost(
				ctx, in.Result, in.APIKey, responseModels, prepared.Multiplier, prepared.ImageMultiplier,
				prepared.VideoMultiplier, prepared.BaseMultiplier, prepared.Tokens, prepared.ServiceTier,
				prepared.LongContextBillingGate, pricingAt, prepared.DisableModelLongContextPricing,
			)
			baselineChannelPriced := s.resolveOpenAIChannelPricing(ctx, baselineBillingModel, in.APIKey) != nil
			if responseErr == nil && responseModelBillingAdoptable(cost, responseCost, baselineChannelPriced, responseChannelPriced) {
				logResponseModelBillingApplied("service.openai_gateway", in.Account, in.Result.RequestID,
					baselineBillingModel, responseModel, cost, responseCost)
				billingModels = responseModels
				cost = responseCost
			}
		}
	}

	// Free Fast changes only the customer charge. Keep priority TotalCost and
	// service_tier for upstream accounting, but evaluate ActualCost once more at
	// the Standard tier using the same channel, peak, and long-context policy.
	if groupBillsOpenAIFastAtStandard(in.APIKey, billingAccount, prepared.ServiceTier) {
		standardCost, standardErr := s.calculateOpenAIRecordUsageCost(
			ctx,
			in.Result,
			in.APIKey,
			billingModels,
			prepared.Multiplier,
			prepared.ImageMultiplier,
			prepared.VideoMultiplier,
			prepared.BaseMultiplier,
			prepared.Tokens,
			"",
			prepared.LongContextBillingGate,
			pricingAt, prepared.DisableModelLongContextPricing,
		)
		if standardErr != nil && !isUsagePricingUnavailableError(standardErr) {
			return nil, standardErr
		}
		if standardErr == nil && cost != nil && standardCost != nil {
			cost.ActualCost = standardCost.ActualCost
		}
	}

	prepared.BillingModels = billingModels
	if cost != nil {
		cost.openAISettlement = &prepared
	}
	return &openAICustomerFacingCostSettlement{
		Cost:                             cost,
		openAICustomerFacingCostPrepared: prepared,
	}, nil
}

func (s *OpenAIGatewayService) calculateOpenAIRecordUsageCost(
	ctx context.Context,
	result *OpenAIForwardResult,
	apiKey *APIKey,
	billingModels []string,
	multiplier float64,
	imageMultiplier float64,
	videoMultiplier float64,
	webSearchMultiplier float64,
	tokens UsageTokens,
	serviceTier string,
	longContextBillingGate *bool,
	pricingAt time.Time,
	disableModelLongContext ...bool,
) (*CostBreakdown, error) {
	billingModel := firstUsageBillingModel(billingModels)
	if result != nil && result.WebSearchCalls > 0 {
		// Codex alpha/search 网页搜索按次计费：上游不返回 usage/token 字段，单价只取
		// 分组覆盖价（nil 时默认 0.01 = 官方 $10/1000 次），不参与渠道级模型定价。
		// 倍率与 image/video 按次口径一致：使用不含高峰因子的基础倍率
		//（用户专属 > 分组 rate_multiplier > 系统默认），与分组表单的价格预览承诺一致。
		return s.billingService.CalculateWebSearchCost(result.WebSearchCalls, webSearchPricePerCallFromAPIKey(apiKey), webSearchMultiplier), nil
	}
	if cost, ok := s.tkTryCalculateOpenAIVideoUsageCost(ctx, result, apiKey, billingModels, videoMultiplier); ok {
		return cost, nil
	}
	if result != nil && result.AudioUsage != nil {
		if resolved := s.resolveOpenAIChannelPricing(ctx, billingModel, apiKey); resolved != nil &&
			(resolved.Mode == BillingModePerRequest) {
			gid := apiKey.Group.ID
			return s.billingService.CalculateCostUnified(CostInput{
				Ctx: ctx, Model: billingModel, GroupID: &gid, Group: apiKey.Group,
				UsageUnits: result.AudioUsage.DurationOrUnits, SizeTier: result.AudioUsage.Mode,
				RateMultiplier: webSearchMultiplier, Resolver: s.resolver, Resolved: resolved,
				ReasoningEffort: optionalStringValue(result.ReasoningEffort),
			})
		}
		cfg := groupAudioPriceConfigFromAPIKey(apiKey)
		return s.billingService.CalculateAudioCostForModel(billingModel, result.AudioUsage.Mode, result.AudioUsage.DurationOrUnits, cfg, webSearchMultiplier), nil
	}

	if result != nil && result.ImageCount > 0 {
		// 分组显式开启按张计费且来自图片端点时强制走图片计费；否则渠道 token 定价优先。
		// 混合的 Responses/Chat/WS 请求即使产出了图片，也不能因开关丢失文本 token 费用。
		if imageCountBillingApplies(apiKey, result.ImageEndpoint) {
			return s.calculateOpenAIImageCost(ctx, billingModel, apiKey, result, imageMultiplier)
		}
		resolved := s.resolveOpenAIChannelPricing(ctx, billingModel, apiKey)
		useTokenPath := resolved != nil && resolved.Mode == BillingModeToken
		// TK: imagen-* overlay rows are image-only; channel token mode must not
		// force token settlement (would bill $0).
		if useTokenPath && s.resolver != nil && s.resolver.tkResolveOverlayMediaPerRequest(billingModel) != nil {
			useTokenPath = false
		}
		if !useTokenPath {
			return s.calculateOpenAIImageCost(ctx, billingModel, apiKey, result, imageMultiplier)
		}
	}

	// Token path (optional search surcharge is additive — never replaces token cost).
	var tokenCost *CostBreakdown
	var lastErr error
	if len(billingModels) > 0 && billingModel != "" {
		for _, candidate := range billingModels {
			candidate = strings.TrimSpace(candidate)
			if candidate == "" {
				continue
			}
			cost, err := s.calculateOpenAIRecordUsageTokenCost(
				ctx,
				apiKey,
				candidate,
				multiplier,
				pricingAt,
				tokens,
				serviceTier,
				optionalStringValue(result.ReasoningEffort),
				longContextBillingGate, result != nil && result.ImageCount == 0 && func() bool {
					resolved := s.resolveOpenAIChannelPricing(ctx, candidate, apiKey)
					return resolved != nil && resolved.Mode == BillingModeImage
				}(), disableModelLongContext...,
			)
			if err == nil {
				tokenCost = cost
				break
			}
			lastErr = err
		}
	}
	// Search surcharge is additive. Never let a zero/default search cost mask a
	// real token-pricing failure for requests that attempted token billing.
	searchCost := (*CostBreakdown)(nil)
	if result != nil && result.SearchCount > 0 {
		price := groupSearchPricePer1kFromAPIKey(apiKey)
		if price != nil && *price == 0 {
			logger.L().Info("openai_usage.search_price_per_1k_explicit_free",
				zap.Int("search_count", result.SearchCount),
				zap.String("model", billingModel),
				zap.Int64("api_key_id", apiKey.ID),
				zap.Any("group_id", apiKey.GroupID),
			)
		}
		searchCost = s.billingService.CalculateSearchCost(result.SearchCount, price, webSearchMultiplier)
	}

	tokenBillingAttempted := len(billingModels) > 0 && billingModel != ""
	if tokenCost == nil {
		if tokenBillingAttempted {
			if lastErr == nil {
				lastErr = fmt.Errorf("%w: no non-empty billing model candidates", ErrModelPricingUnavailable)
			}
			return nil, fmt.Errorf("calculate OpenAI usage cost failed for billing models %s: %w", strings.Join(billingModels, ","), lastErr)
		}
		// Search-only (no model / pure tool path): allow search billing alone.
		if searchCost != nil {
			return searchCost, nil
		}
		// 空候选按「无价可循」处理并携带 ErrModelPricingUnavailable：上层据此走
		// 零成本+告警落账，而不是丢弃整条 usage 记录。CN 账号的 claude-* 候选被
		// filterCNProviderBillingModelCandidates 全数过滤后即落到这里。
		if lastErr == nil {
			lastErr = fmt.Errorf("%w: openai usage billing model is empty", ErrModelPricingUnavailable)
		}
		return nil, fmt.Errorf("calculate OpenAI usage cost failed for billing models %s: %w", strings.Join(billingModels, ","), lastErr)
	}
	if searchCost == nil || (searchCost.TotalCost == 0 && searchCost.ActualCost == 0) {
		return tokenCost, nil
	}
	// Additive: tokens + search surcharge.
	tokenCost.TotalCost += searchCost.TotalCost
	tokenCost.ActualCost += searchCost.ActualCost
	return tokenCost, nil
}

func isUsagePricingUnavailableError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrModelPricingUnavailable) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no pricing available") || strings.Contains(msg, "pricing not found")
}

func (s *OpenAIGatewayService) calculateOpenAIRecordUsageTokenCost(
	ctx context.Context,
	apiKey *APIKey,
	billingModel string,
	multiplier float64,
	pricingAt time.Time,
	tokens UsageTokens,
	serviceTier string,
	reasoningEffort string,
	longContextBillingGate *bool,
	requestCountKnown bool,
	disableModelLongContext ...bool,
) (*CostBreakdown, error) {
	exempt := len(disableModelLongContext) > 0 && disableModelLongContext[0]
	if s.resolver != nil && apiKey.Group != nil {
		gid := apiKey.Group.ID
		billingAt := RecordUsageBillingAt(pricingAt)
		requestCount := 1
		if requestCountKnown {
			requestCount = 0
		}
		return s.billingService.CalculateCostUnified(CostInput{
			Ctx: ctx, Model: billingModel, GroupID: &gid, Group: apiKey.Group,
			Tokens: tokens, RequestCount: requestCount, RequestCountKnown: requestCountKnown, RateMultiplier: multiplier,
			PricingAt: pricingAt, BillingAt: billingAt,
			ServiceTier: serviceTier, ReasoningEffort: reasoningEffort, Resolver: s.resolver,
			LongContextBillingEnabled:      longContextBillingGate,
			DisableModelLongContextPricing: exempt,
		})
	}
	breakdown, err := s.billingService.calculateCostInternalWithPolicyAt(
		billingModel, tokens, multiplier, serviceTier, nil,
		(longContextBillingGate == nil || *longContextBillingGate) && !exempt,
		RecordUsageBillingAt(pricingAt),
	)
	if err == nil {
		applyCostBreakdownMultiplier(breakdown, maxReasoningEffortBillingMultiplier(billingModel, reasoningEffort, nil))
	}
	return breakdown, err
}

func (s *OpenAIGatewayService) calculateOpenAIImageCost(
	ctx context.Context,
	billingModel string,
	apiKey *APIKey,
	result *OpenAIForwardResult,
	multiplier float64,
) (*CostBreakdown, error) {
	sizeTier := NormalizeImageBillingTierOrDefault(result.ImageSize)
	resolved := s.resolveOpenAIChannelPricing(ctx, billingModel, apiKey)
	if resolved != nil && resolved.Source == PricingSourceGroup &&
		(resolved.Mode == BillingModePerRequest || resolved.Mode == BillingModeImage) {
		gid := apiKey.Group.ID
		cost, err := s.billingService.CalculateCostUnified(CostInput{
			Ctx: ctx, Model: billingModel, GroupID: &gid, Group: apiKey.Group,
			RequestCount: result.ImageCount, SizeTier: sizeTier,
			RateMultiplier: multiplier, Resolver: s.resolver, Resolved: resolved,
			ReasoningEffort: optionalStringValue(result.ReasoningEffort),
		})
		if err == nil {
			return cost, nil
		}
	}
	groupConfig := imagePriceConfigFromAPIKey(apiKey)
	if apiKeyHasConfiguredImagePrice(apiKey, sizeTier) {
		return s.billingService.CalculateImageCost(billingModel, sizeTier, result.ImageCount, groupConfig, multiplier), nil
	}
	if refreshed := s.apiKeyWithFreshGroupMediaPricing(ctx, apiKey); refreshed != apiKey {
		apiKey = refreshed
		groupConfig = imagePriceConfigFromAPIKey(apiKey)
		if apiKeyHasConfiguredImagePrice(apiKey, sizeTier) {
			return s.billingService.CalculateImageCost(billingModel, sizeTier, result.ImageCount, groupConfig, multiplier), nil
		}
	}
	if resolved != nil && resolved.Source == PricingSourceChannel &&
		(resolved.Mode == BillingModePerRequest || resolved.Mode == BillingModeImage) {
		gid := apiKey.Group.ID
		cost, err := s.billingService.CalculateCostUnified(CostInput{
			Ctx:             ctx,
			Model:           billingModel,
			GroupID:         &gid,
			Group:           apiKey.Group,
			RequestCount:    result.ImageCount,
			SizeTier:        sizeTier,
			ReasoningEffort: optionalStringValue(result.ReasoningEffort),
			RateMultiplier:  multiplier,
			Resolver:        s.resolver,
			Resolved:        resolved,
		})
		if err == nil {
			return cost, nil
		}
		return nil, fmt.Errorf("calculate OpenAI image channel cost: %w", err)
	}
	if cost, err := s.billingService.TkCalculateImageTokenCost(
		billingModel,
		UsageTokens{
			InputTokens:       result.Usage.InputTokens,
			ImageInputTokens:  result.Usage.ImageInputTokens,
			OutputTokens:      result.Usage.OutputTokens,
			ImageOutputTokens: result.Usage.ImageOutputTokens,
			CacheReadTokens:   result.Usage.CacheReadInputTokens,
		},
		multiplier,
	); cost != nil || err != nil {
		return cost, err
	}

	return s.billingService.CalculateImageCost(billingModel, sizeTier, result.ImageCount, groupConfig, multiplier), nil
}

func (s *OpenAIGatewayService) calculateOpenAIVideoCost(
	ctx context.Context,
	billingModel string,
	apiKey *APIKey,
	result *OpenAIForwardResult,
	multiplier float64,
) *CostBreakdown {
	videoCount := result.VideoCount
	if videoCount <= 0 {
		videoCount = 1
	}
	resolution := NormalizeVideoBillingResolutionForModel(billingModel, result.VideoResolution)
	durationSeconds := NormalizeVideoBillingDurationSecondsOrDefault(result.VideoDurationSeconds)
	videoOpts := videoBillingOptionsFromForwardResult(result)
	resolved := s.resolveOpenAIChannelPricing(ctx, billingModel, apiKey)
	if resolved != nil && resolved.Source == PricingSourceGroup && resolved.Mode == BillingModeVideo {
		gid := apiKey.Group.ID
		cost, err := s.billingService.CalculateCostUnified(CostInput{
			Ctx: ctx, Model: billingModel, GroupID: &gid, Group: apiKey.Group,
			UsageUnits: float64(videoCount * durationSeconds), SizeTier: resolution,
			RateMultiplier: multiplier, Resolver: s.resolver, Resolved: resolved,
			ReasoningEffort: optionalStringValue(result.ReasoningEffort),
		})
		if err == nil {
			return cost
		}
	}
	groupConfig := videoPriceConfigFromAPIKey(apiKey)
	if apiKeyHasConfiguredVideoPrice(apiKey, billingModel, resolution) {
		return s.billingService.CalculateVideoCost(billingModel, resolution, videoCount, durationSeconds, groupConfig, multiplier, videoOpts)
	}
	if refreshed := s.apiKeyWithFreshGroupMediaPricing(ctx, apiKey); refreshed != apiKey {
		apiKey = refreshed
		groupConfig = videoPriceConfigFromAPIKey(apiKey)
		if apiKeyHasConfiguredVideoPrice(apiKey, billingModel, resolution) {
			return s.billingService.CalculateVideoCost(billingModel, resolution, videoCount, durationSeconds, groupConfig, multiplier, videoOpts)
		}
	}
	if resolved != nil && resolved.Source == PricingSourceChannel &&
		(resolved.Mode == BillingModePerRequest || resolved.Mode == BillingModeImage || resolved.Mode == BillingModeVideo) {
		// 渠道 per_request/image 定价保持"按请求次数"口径（价格由管理员按次配置），不乘视频时长。
		gid := apiKey.Group.ID
		units := float64(videoCount)
		if resolved.Mode == BillingModeVideo {
			units = float64(videoCount * durationSeconds)
		}
		cost, err := s.billingService.CalculateCostUnified(CostInput{
			Ctx:             ctx,
			Model:           billingModel,
			GroupID:         &gid,
			Group:           apiKey.Group,
			RequestCount:    videoCount,
			UsageUnits:      units,
			SizeTier:        resolution,
			ReasoningEffort: optionalStringValue(result.ReasoningEffort),
			RateMultiplier:  multiplier,
			Resolver:        s.resolver,
			Resolved:        resolved,
		})
		if err == nil {
			cost.BillingMode = string(BillingModeVideo)
			return cost
		}
		logger.LegacyPrintf("service.openai_gateway", "Calculate video channel cost failed: %v", err)
	}

	return s.billingService.CalculateVideoCost(billingModel, resolution, videoCount, durationSeconds, groupConfig, multiplier, videoOpts)
}

func videoBillingOptionsFromForwardResult(result *OpenAIForwardResult) *VideoBillingOptions {
	if result == nil {
		return nil
	}
	if result.VideoGenerateAudio == nil && !result.VideoHasInputImage {
		return nil
	}
	return &VideoBillingOptions{
		GenerateAudio: result.VideoGenerateAudio,
		HasInputImage: result.VideoHasInputImage,
	}
}

func (s *OpenAIGatewayService) apiKeyWithFreshGroupMediaPricing(ctx context.Context, apiKey *APIKey) *APIKey {
	if apiKey == nil || apiKey.GroupID == nil || *apiKey.GroupID <= 0 {
		return apiKey
	}
	if !groupMediaPricingLooksIncomplete(apiKey.Group) {
		return apiKey
	}
	if s == nil || s.channelService == nil || s.channelService.groupRepo == nil {
		return apiKey
	}
	group, err := s.channelService.groupRepo.GetByIDLite(ctx, *apiKey.GroupID)
	if err != nil || group == nil {
		return apiKey
	}
	clone := *apiKey
	clone.Group = group
	return &clone
}

// groupMediaPricingLooksIncomplete 判断分组对象是否可能缺失媒体/搜索/语音计费字段
// （例如由不含这些字段的旧快照或手工构造的上下文对象生成）。image/video 独立倍率在
// 数据库中的默认值均为 1.0；正常加载的分组不可能两个倍率同时为 0 且未开启独立倍率、
// 全部媒体/搜索/语音价为 nil——只有这种情况才回源查库，避免对未配置覆盖价的分组每条
// 用量都多打一次 DB 查询。
//
// 注意：apiKeyAuthSnapshotVersion 升级会强制刷新存量快照；本函数是热路径上的二次兜底，
// 不能仅凭 legacy video_price_* 判定完整而跳过 VideoModelPrices/search/audio 的回源。
func groupMediaPricingLooksIncomplete(group *Group) bool {
	if group == nil {
		return true
	}
	if group.ImageRateIndependent || group.VideoRateIndependent {
		return false
	}
	if group.ImageRateMultiplier != 0 || group.VideoRateMultiplier != 0 {
		return false
	}
	// Any first-class pricing field present means the projection is not a blank shell.
	if len(group.VideoModelPrices) > 0 {
		return false
	}
	if len(group.ModelPricing) > 0 || group.LongContextPricingEnabled {
		return false
	}
	if group.SearchPricePer1k != nil ||
		group.AudioRealtimePricePerMin != nil ||
		group.AudioTTSPricePerMillionChars != nil ||
		group.AudioSTTPricePerHour != nil ||
		group.WebSearchPricePerCall != nil {
		return false
	}
	return group.ImagePrice1K == nil && group.ImagePrice2K == nil && group.ImagePrice4K == nil &&
		group.VideoPrice480P == nil && group.VideoPrice720P == nil && group.VideoPrice1080P == nil
}

// filterCNProviderBillingModelCandidates 过滤 CN/类 CN 平台（kimi/zhipu/deepseek/
// opencode_go/ollama_cloud）账号的计费候选模型名：claude-* 候选仅在运营者显式
// 配置了分组/渠道定价时保留。
//
// 背景：候选链的兜底候选含客户端请求的原始模型名。CN 上游的 Anthropic 兼容端点
// 接受 claude-* 模型名但从不真正服务 Claude 模型；若放行，目录里的 Claude 价卡
// 与 getFallbackPricing 的 "claude"→Sonnet 统一兜底会把 CN 流量按 Claude 原价
// （数倍～数十倍）静默误计，且 usage 日志显示的正是 claude-* 名，无从察觉。
// ollama_cloud 同理：它服务的是自家托管模型（qwen3.5/gpt-oss/nemotron 等），
// 请求里的 claude-* 名不会真的被 Claude 服务，放行即按 Anthropic 价误计。
// 候选全部落空时走既有的零成本+告警路径（openai_usage.pricing_missing_record_
// zero_cost；ollama_cloud 已由 B2-④ 收窄为显式拒绝），与定价层「未知型号不回退
// 以避免误计价」的既有设计意图一致；运营者的修复手段是配置账号级 model_mapping
// （映射到已定价的 CN/ollama 模型）或分组/渠道显式定价。
func (s *OpenAIGatewayService) filterCNProviderBillingModelCandidates(ctx context.Context, account *Account, apiKey *APIKey, candidates []string) []string {
	if !accountServesHostedModels(account) {
		return candidates
	}
	return dropUnpricedClaudeBillingCandidates(candidates, func(model string) bool {
		return hasExplicitChannelOrGroupRate(s.resolveOpenAIChannelPricing(ctx, model, apiKey))
	})
}

// accountServesHostedModels 报告账号上游是否只服务自家托管模型（CN 供应商 /
// OpenCode Go / Ollama Cloud）：请求里的 claude-* 等名字只是入站别名，计费须按
// 实际转发的模型，不能按请求名。
func accountServesHostedModels(account *Account) bool {
	return account != nil && (account.IsCNProvider() || account.IsOpenCodeGo() || account.IsOllamaCloud())
}

// dropUnpricedClaudeBillingCandidates 剔除未显式配置分组/渠道定价的 claude-* 候选。
func dropUnpricedClaudeBillingCandidates(candidates []string, channelPriced func(model string) bool) []string {
	out := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		trimmed := strings.TrimSpace(candidate)
		if trimmed == "" {
			continue
		}
		if strings.Contains(strings.ToLower(trimmed), "claude") && !channelPriced(trimmed) {
			continue
		}
		out = append(out, candidate)
	}
	return out
}

func (s *OpenAIGatewayService) resolveOpenAIChannelPricing(ctx context.Context, billingModel string, apiKey *APIKey) *ResolvedPricing {
	if s.resolver == nil || apiKey == nil || apiKey.Group == nil {
		return nil
	}
	gid := apiKey.Group.ID
	resolved := s.resolver.Resolve(ctx, PricingInput{Model: billingModel, GroupID: &gid, Group: apiKey.Group})
	if resolved.Source == PricingSourceGroup || resolved.Source == PricingSourceChannel {
		return resolved
	}
	return nil
}

// mirrorOpenAIAccountStatsTokenCost re-runs OpenAI token billing at multiplier=1 for account stats.
func (s *OpenAIGatewayService) mirrorOpenAIAccountStatsTokenCost(
	ctx context.Context,
	result *OpenAIForwardResult,
	apiKey *APIKey,
	billingModels []string,
	pricingAt time.Time,
	tokens UsageTokens,
	serviceTier string,
	longContextBillingGate *bool,
	userCost *CostBreakdown,
	disableModelLongContext ...bool,
) *float64 {
	if userCost == nil {
		return nil
	}
	if userCost.BillingMode != "" && userCost.BillingMode != string(BillingModeToken) {
		return nil
	}
	if result != nil {
		if result.VideoCount > 0 || result.WebSearchCalls > 0 || result.AudioUsage != nil {
			return nil
		}
		if result.ImageCount > 0 {
			billingModel := firstUsageBillingModel(billingModels)
			resolved := s.resolveOpenAIChannelPricing(ctx, billingModel, apiKey)
			useTokenPath := resolved != nil && resolved.Mode == BillingModeToken
			if useTokenPath && s.resolver != nil && s.resolver.tkResolveOverlayMediaPerRequest(billingModel) != nil {
				useTokenPath = false
			}
			if !useTokenPath {
				return nil
			}
		}
	}
	for _, candidate := range billingModels {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		mirror, err := s.calculateOpenAIRecordUsageTokenCost(
			ctx, apiKey, candidate, 1.0, pricingAt, tokens, serviceTier, optionalStringValue(result.ReasoningEffort), longContextBillingGate, false, disableModelLongContext...,
		)
		if err == nil {
			if cost := accountStatsTokenCostFromBreakdown(mirror); cost != nil {
				return cost
			}
		}
	}
	return nil
}

func openAISubscriptionLongContextExempt(account *Account, result *OpenAIForwardResult) bool {
	if !account.IsOpenAIOAuthLike() || result == nil {
		return false
	}
	model := strings.TrimSpace(result.UpstreamModel)
	if model == "" {
		model = result.Model
	}
	return openai.IsGPT61SolModelSpelling(model) || openai.IsGPT61TerraModelSpelling(model)
}
