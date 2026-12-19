//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestTKIsKiroModelRestrictedText(t *testing.T) {
	permanentMsg := "Your access to this model is restricted. You can continue using other available models. Contact support if you believe this is a mistake."
	require.True(t, isKiroModelTemporarilyRestrictedText(permanentMsg))
	require.True(t, tkIsKiroModelTemporarilyRestricted(permanentMsg, nil))
	require.True(t, tkIsKiroModelTemporarilyRestricted("", []byte(permanentMsg)))

	tempMsg := "Your access to this model has been temporarily restricted due to excessive content refusals."
	require.True(t, isKiroModelTemporarilyRestrictedText(tempMsg))

	require.False(t, isKiroModelTemporarilyRestrictedText("I cannot help with that request."))
	require.False(t, isKiroModelTemporarilyRestrictedText(""))
}

func TestKiroGatewayService_Forward_ModelPermanentlyRestrictedTriggersFailoverAndCooldown(t *testing.T) {
	restrictedFrame := buildKiroEventStreamMessage("metadataEvent", []byte(`{"stopDetails":{"refusal":{"explanation":"Your access to this model is restricted. You can continue using other available models. Contact support if you believe this is a mistake."}},"stopReason":"CONTENT_FILTERED"}`))
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			repo := &rateLimitAccountRepoStub{}
			svc := NewKiroGatewayService(&kiroFakeUpstream{body: restrictedFrame}, nil, repo)

			body, _ := json.Marshal(map[string]any{
				"model":      "claude-opus-5-5",
				"messages":   []map[string]any{{"role": "user", "content": "hi"}},
				"max_tokens": 16,
				"stream":     stream,
			})
			parsed := &ParsedRequest{Body: NewRequestBodyRef(body), Model: "claude-opus-5-5", Stream: stream}

			result, err := svc.Forward(context.Background(), c, newKiroAccountForTest(), parsed, time.Now())
			require.Nil(t, result)

			var restrictedErr *KiroModelTemporarilyRestrictedError
			require.ErrorAs(t, err, &restrictedErr)
			require.Equal(t, KiroContentFilteredClientMessage(), restrictedErr.ClientMessage())
			require.False(t, TkLooksLikeUpstreamSupplierLeakMessage(restrictedErr.ClientMessage()))

			var failoverErr *UpstreamFailoverError
			require.ErrorAs(t, err, &failoverErr)
			require.Equal(t, http.StatusTooManyRequests, failoverErr.StatusCode)
			require.Equal(t, GatewayFailureScopeAccount, failoverErr.Scope)
			require.True(t, failoverErr.ShouldRetryNextAccount())
			require.True(t, failoverErr.SafeToFailoverAfterWrite)

			_, recorded := c.Get(OpsUpstreamErrorsKey)
			require.False(t, recorded, "model-restricted failover must not pollute OpsUpstreamErrors with a provider 429")

			require.Len(t, repo.modelRateLimitCalls, 1)
			require.Equal(t, "claude-opus-5-5", repo.modelRateLimitCalls[0].scope)
			require.Equal(t, kiroModelTemporarilyRestrictedReason, repo.modelRateLimitCalls[0].reason)
		})
	}
}
