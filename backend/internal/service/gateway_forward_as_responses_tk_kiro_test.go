//go:build unit

package service

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestKiroGPT56CatalogAndIsolation(t *testing.T) {
	t.Parallel()

	for _, model := range []string{"gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna"} {
		require.True(t, kiroSupportsModel(model), "kiro must support %s", model)
		require.True(t, kiroSupportsNonClaudeModel(model), "kiro non-Claude helper must return true for %s", model)
		require.NotContains(t, supportedClaudeCatalogModels, model, "non-Claude model %s must not leak into Claude public catalog", model)
		require.NotContains(t, kiroExclusiveModelIDs(), model, "non-Claude model %s must not leak into anthropic ForbiddenModelMappingKeys", model)
	}

	require.False(t, kiroSupportsNonClaudeModel("claude-sonnet-4-5"))
	require.False(t, kiroSupportsNonClaudeModel(""))
	require.False(t, kiroSupportsNonClaudeModel("gpt-6.3"))
}

func TestUniversalCandidatePlatforms_IncludesKiroForGPT56Only(t *testing.T) {
	t.Parallel()

	require.Contains(t, universalCandidatePlatforms(ShapeOpenAIChat, "", false, "gpt-5.6-sol"), PlatformKiro)
	require.Contains(t, universalCandidatePlatforms(ShapeOpenAIChat, "", false, "gpt-5.6-terra"), PlatformKiro)
	require.Contains(t, universalCandidatePlatforms(ShapeOpenAIChat, "", false, "gpt-5.6-luna"), PlatformKiro)
	require.NotContains(t, universalCandidatePlatforms(ShapeOpenAIChat, "", false, "gpt-6.3"), PlatformKiro)

	require.True(t, nativePlatformHintMatchesGroup(PlatformKiro, "gpt-5.6-sol"))
	require.True(t, nativePlatformHintMatchesGroup(PlatformKiro, "claude-sonnet-4-5"))
	require.False(t, nativePlatformHintMatchesGroup(PlatformKiro, "gpt-6.3"))
}

func TestForwardAsResponses_KiroAccountBridgesGPT56(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, stream := range []bool{false, true} {
		name := "nonstream"
		if stream {
			name = "stream"
		}
		t.Run(name, func(t *testing.T) {
			rawBody := `{"model":"gpt-5.6-sol","input":"hi","stream":false}`
			if stream {
				rawBody = `{"model":"gpt-5.6-sol","input":"hi","stream":true}`
			}
			body := []byte(rawBody)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(body))
			c.Request.Header.Set("Content-Type", "application/json")

			upstream := &kiroCCUpstreamRecorder{}
			kiroGW := NewKiroGatewayService(upstream, nil, nil)
			svc := &GatewayService{
				cfg:          &config.Config{},
				httpUpstream: upstream,
				kiroGateway:  kiroGW,
			}
			account := newKiroAccountForTest()
			account.ID = 320

			result, err := svc.ForwardAsResponses(context.Background(), c, account, body, nil)
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Equal(t, "gpt-5.6-sol", result.Model)
			require.Equal(t, stream, result.Stream)
			require.Equal(t, "kiro-cache-estimated", result.BillingTier)
			require.Positive(t, result.Usage.InputTokens)
			require.Positive(t, result.Usage.OutputTokens)

			require.NotNil(t, upstream.lastReq)
			require.Contains(t, upstream.lastReq.URL.String(), "generateAssistantResponse")
			require.Equal(t, "gpt-5.6-sol", gjson.GetBytes(upstream.lastReqBody(), "conversationState.currentMessage.userInputMessage.modelId").String())
			require.Equal(t, http.StatusOK, rec.Code)

			if stream {
				require.Contains(t, rec.Body.String(), "response.completed")
				require.Contains(t, rec.Body.String(), "KIRO-CC-OK")
			} else {
				require.Equal(t, "response", gjson.GetBytes(rec.Body.Bytes(), "object").String())
				require.Equal(t, "gpt-5.6-sol", gjson.GetBytes(rec.Body.Bytes(), "model").String())
				require.Contains(t, rec.Body.String(), "KIRO-CC-OK")
			}
		})
	}
}
