package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestOpsSeverityNoiseReductionAndSignalPreservation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("client self-configured quota/concurrency 429s log as P3 while retaining full row", func(t *testing.T) {
		cases := []struct {
			name    string
			errType string
			code    string
			message string
		}{
			{"api key quota exhausted", "rate_limit_error", opsCodeAPIKeyQuotaExhausted, "API key 额度已用完"},
			{"account concurrency limit", "rate_limit_error", "", "Concurrency limit exceeded for account, please retry later"},
			{"rpm limit exceeded", "rate_limit_error", "", "Requests-per-minute limit exceeded"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				service.MarkOpsClientBusinessLimited(c, "quota_exceeded")
				phase, isBusinessLimited, owner, _ := classifyOpsErrorLog(c, tc.errType, tc.message, tc.code, http.StatusTooManyRequests)

				require.Equal(t, "client", owner)
				require.True(t, isBusinessLimited)
				require.Equal(t, "request", phase)
				require.Equal(t, "P3", classifyOpsErrorSeverity(tc.errType, http.StatusTooManyRequests, owner))
			})
		}
	})

	t.Run("recovered HTTP 200 retries log as P3 while retaining upstream telemetry", func(t *testing.T) {
		setupOpsErrorLogTestQueue(t, 4)

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		setOpsRequestContext(c, "gpt-6-luna", true)
		c.Set(service.OpsUpstreamErrorsKey, []*service.OpsUpstreamErrorEvent{{
			Platform:           service.PlatformOpenAI,
			AccountID:          139,
			UpstreamStatusCode: http.StatusServiceUnavailable,
			Kind:               "failover",
			Message:            "Our servers are currently overloaded. Please try again later.",
		}})

		ops := service.NewOpsService(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
		logOpsRecoveredUpstream(c, ops, http.StatusOK)

		require.Equal(t, int64(1), OpsErrorLogEnqueuedTotal())
		job := <-opsErrorLogQueue
		require.NotNil(t, job.entry)
		require.Equal(t, http.StatusOK, job.entry.StatusCode)
		require.NotNil(t, job.entry.UpstreamStatusCode)
		require.Equal(t, http.StatusServiceUnavailable, *job.entry.UpstreamStatusCode)
		require.Equal(t, "provider", job.entry.ErrorOwner)
		require.Equal(t, "upstream", job.entry.ErrorPhase)
		require.Equal(t, "P3", job.entry.Severity, "recovered 200 retry must not be marked P1")
	})

	t.Run("genuine platform and provider faults preserve P1/P2 severity", func(t *testing.T) {
		t.Run("empty-pool routing 429 stays P1 despite isBusinessLimited=true", func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			markOpsRoutingCapacityLimited(c)
			phase, isBusinessLimited, owner, _ := classifyOpsErrorLog(c, "api_error", "No available accounts for this request. Please retry.", "", http.StatusTooManyRequests)

			require.Equal(t, "routing", phase)
			require.Equal(t, "platform", owner)
			require.True(t, isBusinessLimited)
			require.Equal(t, "P1", classifyOpsErrorSeverity("api_error", http.StatusTooManyRequests, owner))
		})

		t.Run("provider upstream 429 stays P1", func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			service.SetOpsUpstreamError(c, http.StatusTooManyRequests, "Rate limit exceeded", "")
			phase, _, owner, _ := classifyOpsErrorLog(c, "rate_limit_error", "Rate limit exceeded", "", http.StatusTooManyRequests)

			require.Equal(t, "upstream", phase)
			require.Equal(t, "provider", owner)
			require.Equal(t, "P1", classifyOpsErrorSeverity("rate_limit_error", http.StatusTooManyRequests, owner))
		})

		t.Run("platform 500 stays P1", func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set(service.OpsRoutingInternalErrorKey, true)
			phase, _, owner, _ := classifyOpsErrorLog(c, "api_error", "Failed to prepare authorized candidates for this request. Please retry.", "", http.StatusInternalServerError)

			require.Equal(t, "routing", phase)
			require.Equal(t, "platform", owner)
			require.Equal(t, "P1", classifyOpsErrorSeverity("api_error", http.StatusInternalServerError, owner))
		})

		t.Run("provider 502/504 stay P1", func(t *testing.T) {
			for _, st := range []int{http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				service.SetOpsUpstreamError(c, st, "upstream error", "")
				_, _, owner, _ := classifyOpsErrorLog(c, "upstream_error", "upstream error", "", st)
				require.Equal(t, "provider", owner)
				require.Equal(t, "P1", classifyOpsErrorSeverity("upstream_error", st, owner))
			}
		})

		t.Run("genuine upstream 400 bridge error stays P2", func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			service.SetOpsUpstreamError(c, http.StatusBadRequest, "bad_response_status_code: bridge schema error", "")
			_, _, owner, _ := classifyOpsErrorLog(c, "api_error", "bad_response_status_code: bridge schema error", "", http.StatusBadRequest)
			require.Equal(t, "provider", owner)
			require.Equal(t, "P2", classifyOpsErrorSeverity("api_error", http.StatusBadRequest, owner))
		})

		t.Run("provider in-band SSE failure still uses IntendedStatus for P1", func(t *testing.T) {
			setupOpsErrorLogTestQueue(t, 4)

			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			setOpsRequestContext(c, "gpt-6-luna", true)
			service.MarkOpsStreamFailure(c, "upstream_error", "upstream_stream_failed", "Upstream HTTP/2 stream failed", http.StatusBadGateway)

			ops := service.NewOpsService(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
			logOpsStreamError(c, ops, http.StatusOK)

			job := <-opsErrorLogQueue
			require.NotNil(t, job.entry)
			require.Equal(t, "provider", job.entry.ErrorOwner)
			require.Equal(t, "P1", job.entry.Severity)
		})
	})
}
