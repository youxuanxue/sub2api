package service

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

const (
	openAIAstraSilentDowngradeModel  = "gpt-6.3-astra"
	openAIAstraSilentDowngradeReason = "audio_modality_rejected"
	openAIAstraSilentDowngradeTTL    = 24 * time.Hour

	openAIAstraAudioUnsupportedNeedle = "audio input is not supported by this model"
	openAIAstraSafetyBufferingHeader  = "x-codex-safety-buffering-enabled"
)

func isOpenAIAstraModel(model string) bool {
	return openai.GPT63ModelID(model) == openAIAstraSilentDowngradeModel
}

// isOpenAIAstraSilentDowngrade400 detects OpenAI OAuth seats that silently
// downgraded gpt-6.3-astra (e.g., to gpt-5.6-luna) and confess when sent native
// audio input: HTTP 400 "Audio input is not supported by this model."
//
// Strictly gated to OpenAI OAuth-like accounts and canonical gpt-6.3-astra so
// apikey accounts, other models, and unrelated 400 errors never trigger.
func isOpenAIAstraSilentDowngrade400(account *Account, requestedModel string, statusCode int, responseBody []byte) bool {
	if account == nil || account.Platform != PlatformOpenAI || !account.IsOpenAIOAuthLike() {
		return false
	}
	if !isOpenAIAstraModel(requestedModel) {
		return false
	}
	if statusCode != http.StatusBadRequest || len(responseBody) == 0 {
		return false
	}
	if gjson.ValidBytes(responseBody) {
		for _, path := range []string{"error.message", "response.error.message", "message"} {
			if strings.Contains(strings.ToLower(strings.TrimSpace(gjson.GetBytes(responseBody, path).String())), openAIAstraAudioUnsupportedNeedle) {
				return true
			}
		}
		return false
	}
	return strings.Contains(strings.ToLower(strings.TrimSpace(string(responseBody))), openAIAstraAudioUnsupportedNeedle)
}

// tkHandleOpenAIAstraSilentDowngradeFastpath quarantines gpt-6.3-astra on the
// offending OpenAI OAuth account for 24h without affecting sibling models
// (gpt-5.6-luna, gpt-6-sol, etc.), logs the quarantine event, and signals the
// caller to fail over to another account.
func (s *OpenAIGatewayService) tkHandleOpenAIAstraSilentDowngradeFastpath(
	stateCtx context.Context,
	account *Account,
	requestedModel string,
	statusCode int,
	responseBody []byte,
) bool {
	if !isOpenAIAstraSilentDowngrade400(account, requestedModel, statusCode, responseBody) {
		return false
	}
	if stateCtx == nil {
		stateCtx = context.Background()
	}

	now := time.Now()
	quarantineUntil := now.Add(openAIAstraSilentDowngradeTTL)
	existing := account.modelRateLimitResetAt(openAIAstraSilentDowngradeModel)
	existingCoversWindow := existing != nil && !existing.Add(time.Second).Before(quarantineUntil)
	if existingCoversWindow {
		quarantineUntil = *existing
	} else {
		if s != nil && s.rateLimitService != nil && s.rateLimitService.accountRepo != nil {
			if err := s.rateLimitService.accountRepo.SetModelRateLimit(
				stateCtx,
				account.ID,
				openAIAstraSilentDowngradeModel,
				quarantineUntil,
				openAIAstraSilentDowngradeReason,
			); err != nil {
				logger.FromContext(stateCtx).Warn("openai_oauth.silent_downgrade_quarantine_persist_failed",
					zap.Int64("account_id", account.ID),
					zap.String("model", openAIAstraSilentDowngradeModel),
					zap.String("reason", openAIAstraSilentDowngradeReason),
					zap.Error(err),
				)
			}
		}
		setAccountModelRateLimitSnapshot(account, openAIAstraSilentDowngradeModel, quarantineUntil, openAIAstraSilentDowngradeReason, now)
	}

	logger.FromContext(stateCtx).Warn("openai_oauth.silent_downgrade_quarantined",
		zap.Int64("account_id", account.ID),
		zap.String("model", openAIAstraSilentDowngradeModel),
		zap.String("reason", openAIAstraSilentDowngradeReason),
		zap.Time("quarantine_until", quarantineUntil.UTC()),
	)
	return true
}

// appendOpenAIAstraRateLimitKey ensures canonical gpt-6.3-astra quarantines
// apply to dated snapshots and alias variants (e.g., gpt-6.3-astra-2026-12-11)
// without affecting any other model family.
func appendOpenAIAstraRateLimitKey(keys []string, modelKey string) []string {
	if !isOpenAIAstraModel(modelKey) || modelKey == openAIAstraSilentDowngradeModel {
		return keys
	}
	for _, existing := range keys {
		if existing == openAIAstraSilentDowngradeModel {
			return keys
		}
	}
	return append(keys, openAIAstraSilentDowngradeModel)
}

func (s *OpenAIGatewayService) shouldFailoverOpenAIUpstreamResponseForModel(
	account *Account,
	requestedModel string,
	statusCode int,
	upstreamMsg string,
	upstreamBody []byte,
) bool {
	if isOpenAIAstraSilentDowngrade400(account, requestedModel, statusCode, upstreamBody) {
		return classifyGatewayFailover(gatewayFailoverObservation{
			Profile:    gatewayFailoverProfileOpenAI,
			Semantic:   gatewayFailureSemanticAccountFault,
			StatusCode: statusCode,
		}).RetryNextAccount
	}
	return s.shouldFailoverOpenAIUpstreamResponse(account, statusCode, upstreamMsg, upstreamBody)
}

func shouldFailoverOpenAIPassthroughResponseForModel(
	account *Account,
	requestedModel string,
	statusCode int,
	responseBody []byte,
) bool {
	if isOpenAIAstraSilentDowngrade400(account, requestedModel, statusCode, responseBody) {
		return classifyGatewayFailover(gatewayFailoverObservation{
			Profile:    gatewayFailoverProfileOpenAIPassthrough,
			Semantic:   gatewayFailureSemanticAccountFault,
			StatusCode: statusCode,
		}).RetryNextAccount
	}
	return shouldFailoverOpenAIPassthroughResponse(account, statusCode, responseBody)
}

// markOpenAIAstraSilentDowngradeFailover classifies a silent-downgrade 400
// failover error as an account-scoped fault eligible to retry on the next
// account in the pool, never retrying on the same quarantined seat.
func markOpenAIAstraSilentDowngradeFailover(
	failoverErr *UpstreamFailoverError,
	account *Account,
	requestedModel string,
) *UpstreamFailoverError {
	if failoverErr == nil {
		return nil
	}
	if !isOpenAIAstraSilentDowngrade400(account, requestedModel, failoverErr.StatusCode, failoverErr.ResponseBody) {
		return failoverErr
	}
	failoverErr.RetryableOnSameAccount = false
	failoverErr.RequestScopedTransient = false
	failoverErr.Scope = GatewayFailureScopeAccount
	failoverErr.Reason = GatewayFailureReason(openAIAstraSilentDowngradeReason)
	return applyGatewayFailoverSemantic(failoverErr, gatewayFailoverProfileOpenAI, gatewayFailureSemanticAccountFault)
}

// logOpenAIAstraSafetyBufferingHeader records the passive
// x-codex-safety-buffering-enabled diagnostic observed on genuine vs downgraded
// OpenAI OAuth gpt-6.3-astra responses. Never mutates responses or routing.
func logOpenAIAstraSafetyBufferingHeader(ctx context.Context, account *Account, model string, resp *http.Response) {
	if account == nil || account.Platform != PlatformOpenAI || !account.IsOpenAIOAuthLike() || resp == nil {
		return
	}
	if !isOpenAIAstraModel(model) {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	value := resp.Header.Get(openAIAstraSafetyBufferingHeader)
	logger.FromContext(ctx).Info("openai_oauth.astra_safety_buffering_header",
		zap.Int64("account_id", account.ID),
		zap.String("model", openAIAstraSilentDowngradeModel),
		zap.Int("status_code", resp.StatusCode),
		zap.Bool("has_safety_buffering_header", value != ""),
		zap.String("safety_buffering_enabled", value),
	)
}
