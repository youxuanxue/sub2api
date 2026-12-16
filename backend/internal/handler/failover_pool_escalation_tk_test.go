//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestFailoverState_CrossPoolOverloadEscalatesBeforeSwitchBudgetExhausted(t *testing.T) {
	t.Parallel()
	gin.SetMode(gin.TestMode)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	fs := newFailoverState(3, false, func(_ context.Context, _ time.Duration) bool { return true })
	tkAttachFreshPoolOverloadTracker(c)
	mock := &mockTempUnscheduler{}

	oauth1 := &service.Account{ID: 226, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth}
	oauth2 := &service.Account{ID: 237, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth}
	oauth3 := &service.Account{ID: 239, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth}
	apiFallback := &service.Account{ID: 646, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey}

	// Attempt 1: oauth1 fails with 503 -> switch #1, pool not yet degraded.
	service.ObserveSelectedAccountPool(c.Request.Context(), oauth1)
	action := fs.HandleFailoverError(
		c.Request.Context(),
		mock,
		oauth1.ID,
		oauth1.Platform,
		0,
		&service.UpstreamFailoverError{StatusCode: http.StatusServiceUnavailable},
	)
	require.Equal(t, FailoverContinue, action)
	require.Equal(t, 1, fs.SwitchCount)
	require.False(t, service.IsAccountPoolDegraded(c.Request.Context(), oauth3))

	// Attempt 2: oauth2 also fails with 503 -> switch #2, openai/oauth pool escalates to degraded!
	service.ObserveSelectedAccountPool(c.Request.Context(), oauth2)
	action = fs.HandleFailoverError(
		c.Request.Context(),
		mock,
		oauth2.ID,
		oauth2.Platform,
		0,
		&service.UpstreamFailoverError{StatusCode: http.StatusServiceUnavailable},
	)
	require.Equal(t, FailoverContinue, action)
	require.Equal(t, 2, fs.SwitchCount)
	require.True(t, service.IsAccountPoolDegraded(c.Request.Context(), oauth3))
	require.False(t, service.IsAccountPoolDegraded(c.Request.Context(), apiFallback))
}
