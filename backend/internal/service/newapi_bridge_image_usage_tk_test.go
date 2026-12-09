//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/Wei-Shaw/sub2api/internal/relay/bridge"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Regression anchors for the New API bridge → TokenKey image billing handoff.
//
// New API's dto.Usage has no output_tokens_details field, so
// output_tokens_details.image_tokens never survives the adaptor conversion.
// TokenKey's token-priced image owners (gpt-image-2 / 2.5 / 2.6) bill from
// ImageOutputTokens and fail closed when it is zero
// (billing_service_tk_image_token_settlement.go). Live evidence: tokensea
// newapi accounts returned 200 images while
// openai_images_generations.record_usage_failed logged
// "image output tokens unavailable for token-priced image owner".

func TestOpenAIUsageFromNewAPIDTO_DropsImageTokens(t *testing.T) {
	upstream := &dto.Usage{PromptTokens: 12, CompletionTokens: 196, TotalTokens: 208}
	got := openAIUsageFromNewAPIDTO(upstream)
	require.Equal(t, 12, got.InputTokens)
	require.Equal(t, 196, got.OutputTokens)
	require.Zero(t, got.ImageOutputTokens,
		"dto.Usage cannot carry image tokens; mergeBridgeImageUsage must supply them")
}

func TestMergeBridgeImageUsage_FeedsTokenPricedOwner(t *testing.T) {
	usage := openAIUsageFromNewAPIDTO(&dto.Usage{PromptTokens: 12, CompletionTokens: 196, TotalTokens: 208})
	mergeBridgeImageUsage(&usage, &bridge.ImageUsageDetails{ImageOutputTokens: 196, TextOutputTokens: 0})

	require.Equal(t, 196, usage.OutputTokens)
	require.Equal(t, 196, usage.ImageOutputTokens)

	tokens := UsageTokens{
		InputTokens:       usage.InputTokens,
		OutputTokens:      usage.OutputTokens,
		ImageOutputTokens: usage.ImageOutputTokens,
	}
	require.Greater(t, tokens.ImageOutputTokens, 0,
		"token-priced image settlement requires a non-zero image output token count")
}

func TestMergeBridgeImageUsage_TextOnlyOutputFillsOutputTokens(t *testing.T) {
	usage := openAIUsageFromNewAPIDTO(&dto.Usage{})
	mergeBridgeImageUsage(&usage, &bridge.ImageUsageDetails{ImageOutputTokens: 196, TextOutputTokens: 8})

	require.Equal(t, 8, usage.OutputTokens)
	require.Equal(t, 196, usage.ImageOutputTokens)
}

func TestMergeBridgeImageUsage_NilObservedIsNoOp(t *testing.T) {
	usage := openAIUsageFromNewAPIDTO(&dto.Usage{PromptTokens: 3, CompletionTokens: 4})
	mergeBridgeImageUsage(&usage, nil)

	require.Equal(t, 3, usage.InputTokens)
	require.Equal(t, 4, usage.OutputTokens)
	require.Zero(t, usage.ImageOutputTokens)
}

// Observed image input tokens (image edits) must survive the merge too.
func TestMergeBridgeImageUsage_CarriesImageInputTokens(t *testing.T) {
	usage := openAIUsageFromNewAPIDTO(&dto.Usage{PromptTokens: 5, CompletionTokens: 196})
	mergeBridgeImageUsage(&usage, &bridge.ImageUsageDetails{ImageInputTokens: 42, ImageOutputTokens: 196})

	require.Equal(t, 42, usage.ImageInputTokens)
	require.Equal(t, 196, usage.ImageOutputTokens)
}

// End-to-end: the live tokensea image usage shape, after the bridge merge, must
// settle a positive amount for a token-priced image owner instead of failing
// closed. Values mirror a real 2026-11-11 /v1/images/generations response from
// agent.tokensea.ai (input 12 text tokens, output 196 image tokens).
func TestBridgeImageUsage_SettlesTokenPricedOwner(t *testing.T) {
	svc := activeRegistryBillingService(t)

	// Upstream JSON usage as tokensea returned it.
	upstream := &dto.Usage{PromptTokens: 12, CompletionTokens: 196, TotalTokens: 208}
	usage := openAIUsageFromNewAPIDTO(upstream)
	require.Zero(t, usage.ImageOutputTokens)

	// Before the fix: zero image output tokens -> fail closed, no charge.
	_, err := svc.TkCalculateImageTokenCost("gpt-image-2.5-flare", UsageTokens{
		InputTokens:       usage.InputTokens,
		OutputTokens:      usage.OutputTokens,
		ImageOutputTokens: usage.ImageOutputTokens,
	}, 1)
	require.ErrorIs(t, err, ErrImageUsageTokensUnavailable)

	// After the merge with the observed breakdown: positive settlement.
	mergeBridgeImageUsage(&usage, &bridge.ImageUsageDetails{ImageOutputTokens: 196})
	cost, err := svc.TkCalculateImageTokenCost("gpt-image-2.5-flare", UsageTokens{
		InputTokens:       usage.InputTokens,
		OutputTokens:      usage.OutputTokens,
		ImageOutputTokens: usage.ImageOutputTokens,
	}, 1)
	require.NoError(t, err)
	require.NotNil(t, cost)
	require.Positive(t, cost.TotalCost)
	require.Positive(t, cost.ImageOutputCost)
	require.Equal(t, string(BillingModeImage), cost.BillingMode)
}

// Regression anchor for Gemini image models served through NewAPI bridge
// /v1/chat/completions (e.g. tokensea nano-as channel_type=24).
//
// Without merging out.ImageUsage into OpenAIForwardResult.Usage on the chat
// bridge path, 1,120 image output tokens were billed at plain text output rates
// ($12/M for gemini-3-pro-image -> $0.0135 instead of $0.1344; $3/M for
// gemini-3.1-flash-image -> $0.0041 instead of $0.0679), causing a 10x-20x
// underbill.
func TestBridgeChatImageUsage_SettlesGeminiImageByTokens(t *testing.T) {
	svc := activeRegistryBillingService(t)

	t.Run("gemini-3-pro-image", func(t *testing.T) {
		usage := openAIUsageFromNewAPIDTO(&dto.Usage{PromptTokens: 9, CompletionTokens: 1120, TotalTokens: 1129})
		mergeBridgeImageUsage(&usage, &bridge.ImageUsageDetails{ImageOutputTokens: 1120})

		cost, err := svc.CalculateCost("gemini-3-pro-image", usage.billingUsageTokens(), 0.3)
		require.NoError(t, err)
		// 9 * $2/M + 1120 * $120/M = $0.134418 total; at 0.3x = $0.0403254.
		require.InDelta(t, 0.134418, cost.TotalCost, 1e-6)
		require.InDelta(t, 0.1344, cost.ImageOutputCost, 1e-6)
		require.Zero(t, cost.OutputCost)
		require.InDelta(t, 0.0403254, cost.ActualCost, 1e-6)
	})

	t.Run("gemini-3.1-flash-image_with_reasoning_tokens", func(t *testing.T) {
		usage := openAIUsageFromNewAPIDTO(&dto.Usage{PromptTokens: 9, CompletionTokens: 1366, TotalTokens: 1375})
		mergeBridgeImageUsage(&usage, &bridge.ImageUsageDetails{ImageOutputTokens: 1120})

		cost, err := svc.CalculateCost("gemini-3.1-flash-image", usage.billingUsageTokens(), 0.3)
		require.NoError(t, err)
		// 9 * $0.50/M + 246 * $3/M + 1120 * $60/M = $0.0679425 total; at 0.3x = $0.02038275.
		require.InDelta(t, 0.0679425, cost.TotalCost, 1e-6)
		require.InDelta(t, 0.0672, cost.ImageOutputCost, 1e-6)
		require.InDelta(t, 0.000738, cost.OutputCost, 1e-6)
		require.InDelta(t, 0.02038275, cost.ActualCost, 1e-6)
	})
}

func TestMergeBridgeImageUsageClaude_CarriesImageOutputTokens(t *testing.T) {
	usage := claudeUsageFromNewAPIDTO(&dto.Usage{PromptTokens: 9, CompletionTokens: 1120})
	mergeBridgeImageUsageClaude(&usage, &bridge.ImageUsageDetails{ImageOutputTokens: 1120})
	require.Equal(t, 1120, usage.ImageOutputTokens)
	require.Equal(t, 1120, usage.OutputTokens)
}

// End-to-end proof: ForwardAsChatCompletionsDispatched -> bridge.DispatchChatCompletions
// -> bridgeUsageCostWriter -> RecordUsage for a Gemini image model on a newapi
// ChannelTypeGemini (24) account (mirroring live tokensea nano-as).
// Verifies BOTH the client-facing usage.cost field and the persisted usage_logs
// row bill 1,120 image output tokens at $60/M (and 246 reasoning tokens at $3/M)
// at 0.3x customer multiplier, not plain text output price.
func TestBridgeChatUsageCost_GeminiImageAdaptorAndLedger(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const geminiBody = `{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"image/jpeg","data":"iVBORw0KGgo="}}],"role":"model"},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":9,"candidatesTokenCount":1120,"thoughtsTokenCount":246,"totalTokenCount":1375,"promptTokensDetails":[{"modality":"TEXT","tokenCount":9}],"candidatesTokensDetails":[{"modality":"IMAGE","tokenCount":1120}]}}`
	supplier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(geminiBody))
	}))
	defer supplier.Close()

	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	svc := newOpenAIRecordUsageServiceForTest(usageRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
	apiKey := openAIRecordUsageAPIKeyWithGroup(svc, 1779, false)
	apiKey.User = &User{ID: 61, Balance: 100}
	apiKey.GroupID = &apiKey.Group.ID
	apiKey.Group.Platform = PlatformNewAPI
	apiKey.Group.RateMultiplier = 0.3
	apiKey.Group.AllowImageGeneration = true

	account := &Account{
		ID:          653,
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeGemini,
		Credentials: map[string]any{
			"base_url": supplier.URL,
			"api_key":  "test-key",
			"model_mapping": map[string]any{
				"gemini-3.1-flash-image": "gemini-3.1-flash-image",
			},
		},
	}

	body, err := json.Marshal(gin.H{
		"model":    "gemini-3.1-flash-image",
		"messages": []gin.H{{"role": "user", "content": "Draw a small green triangle"}},
		"stream":   false,
	})
	require.NoError(t, err)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	ctx := context.Background()
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body)).WithContext(ctx)
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("api_key", apiKey)
	BindResponseUsageCostBillingWithTier(c, time.Now(), ChannelUsageFields{}, "")

	result, err := svc.ForwardAsChatCompletionsDispatched(ctx, c, account, body, "", "")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, 9, result.Usage.InputTokens)
	require.Equal(t, 1366, result.Usage.OutputTokens)
	require.Equal(t, 1120, result.Usage.ImageOutputTokens)
	require.NotNil(t, result.PrecomputedCost)

	// 9 * $0.50/M + 246 * $3/M + 1120 * $60/M = $0.0679425; at 0.3x = $0.02038275.
	wireCost := gjson.GetBytes(rec.Body.Bytes(), "usage.cost").Float()
	require.InDelta(t, 0.0679425, wireCost, 1e-6)
	require.InDelta(t, 0.0679425, result.PrecomputedCost.TotalCost, 1e-6)
	require.InDelta(t, 0.02038275, result.PrecomputedCost.ActualCost, 1e-6)

	result.RequestID = "bridge-gemini-image-cost-test"
	err = svc.RecordUsage(ctx, &OpenAIRecordUsageInput{Result: result, APIKey: apiKey, User: apiKey.User, Account: account})
	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)
	require.Equal(t, 1120, usageRepo.lastLog.ImageOutputTokens)
	require.InDelta(t, 0.0679425, usageRepo.lastLog.TotalCost, 1e-6)
	require.InDelta(t, 0.02038275, usageRepo.lastLog.ActualCost, 1e-6)
}
