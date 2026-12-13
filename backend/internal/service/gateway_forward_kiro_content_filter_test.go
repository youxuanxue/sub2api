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
)

func TestForwardAsChatCompletions_KiroContentFilteredReturns400(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := []byte(`{"model":"claude-sonnet-4-5","messages":[{"role":"user","content":"hi"}],"max_tokens":32,"stream":false}`)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))

	upstream := &kiroFakeUpstream{body: kiroContentFilteredEventStream()}
	svc := &GatewayService{
		cfg:          &config.Config{},
		httpUpstream: upstream,
		kiroGateway:  NewKiroGatewayService(upstream, nil, nil),
	}

	result, err := svc.ForwardAsChatCompletions(context.Background(), c, newKiroAccountForTest(), body, nil)
	require.Nil(t, result)
	var contentFilteredErr *KiroContentFilteredError
	require.ErrorAs(t, err, &contentFilteredErr)
	var failoverErr *UpstreamFailoverError
	require.NotErrorAs(t, err, &failoverErr)
	// Response must remain uncommitted so the Chat Completions handler can fail
	// over in 1 hop to a non-Kiro account in hybrid groups, or write 400
	// content_filter_error via handleCCFailoverExhausted in pure-Kiro groups.
	require.Empty(t, rec.Body.String())
	require.False(t, IsResponseCommitted(c))
	require.True(t, HasOpsClientContentFiltered(c))
}
