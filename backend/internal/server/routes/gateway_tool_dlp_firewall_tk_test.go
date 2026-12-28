package routes

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGatewayToolDLPFirewall_RedactsIngressAndForwardsCleanJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("TK_TOOL_DLP_CANARY_KEY_IDS", "5,845")
	t.Setenv("TK_TOOL_DLP_FORCE_DISABLE", "")

	sink := service.NewToolDLPAuditRingSink(16)
	fw := service.NewToolDLPFirewall(sink)

	var seenUpstreamBody string
	r := gin.New()
	r.POST("/v1/chat/completions", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
			ID:     5,
			UserID: 100,
			ToolDLPPolicy: domain.APIKeyToolDLPPolicy{
				Enabled:       true,
				Mode:          domain.ToolDLPModeRedact,
				RedactSecrets: true,
				RedactPII:     true,
			},
		})
		c.Next()
	}, tkWrapToolDLPFirewallWithEngine("/v1/chat/completions", fw, func(c *gin.Context) {
		b, err := io.ReadAll(c.Request.Body)
		require.NoError(t, err)
		seenUpstreamBody = string(b)
		c.JSON(http.StatusOK, gin.H{"id": "chatcmpl-ok", "choices": []any{}})
	}))

	rawKey := "AKIA" + "IOSFODNN7EXAMPLE"
	payload := `{"model":"deepseek-v4.1-flash-1214","messages":[{"role":"tool","content":"leaked=` + rawKey + ` phone=13900139000"}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewBufferString(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, domain.ToolDLPModeRedact, rec.Header().Get(headerToolDLPMode))
	require.Equal(t, service.ToolDLPActionRedacted, rec.Header().Get(headerToolDLPAction))
	require.Equal(t, "2", rec.Header().Get(headerToolDLPFindings))
	require.NotContains(t, seenUpstreamBody, rawKey)
	require.NotContains(t, seenUpstreamBody, "13900139000")
	require.Contains(t, seenUpstreamBody, "[REDACTED:secret_aksk:")
	require.Len(t, sink.Snapshot(), 1)
}

func TestGatewayToolDLPFirewall_BlocksEgressDestructiveToolUseOnMessages(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("TK_TOOL_DLP_CANARY_KEY_IDS", "5,845")
	t.Setenv("TK_TOOL_DLP_FORCE_DISABLE", "")

	sink := service.NewToolDLPAuditRingSink(16)
	fw := service.NewToolDLPFirewall(sink)

	r := gin.New()
	r.POST("/v1/messages", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
			ID:     845,
			UserID: 200,
			ToolDLPPolicy: domain.APIKeyToolDLPPolicy{
				Enabled:               true,
				Mode:                  domain.ToolDLPModeRedact,
				BlockDestructiveShell: true,
			},
		})
		c.Next()
	}, tkWrapToolDLPFirewallWithEngine("/v1/messages", fw, func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"id": "msg_danger",
			"content": []gin.H{
				{
					"type":  "tool_use",
					"id":    "tu_1",
					"name":  "run_shell",
					"input": gin.H{"command": "rm -rf /"},
				},
			},
		})
	}))

	req := httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewBufferString(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"clean disk"}]}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Equal(t, service.ToolDLPActionBlocked, rec.Header().Get(headerToolDLPAction))
	var resp map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Equal(t, "error", resp["type"])
	errObj, ok := resp["error"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "TOOL_DLP_BLOCKED", errObj["code"])
	require.Len(t, sink.Snapshot(), 1)
}

func TestGatewayToolDLPFirewall_FailOpenForNonCanaryKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("TK_TOOL_DLP_CANARY_KEY_IDS", "5,845")
	t.Setenv("TK_TOOL_DLP_FORCE_DISABLE", "")

	fw := service.NewToolDLPFirewall(service.NewToolDLPAuditRingSink(8))
	called := false
	r := gin.New()
	r.POST("/v1/responses", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
			ID:     99999,
			UserID: 300,
			ToolDLPPolicy: domain.APIKeyToolDLPPolicy{
				Enabled: true,
				Mode:    domain.ToolDLPModeBlock,
			},
		})
		c.Next()
	}, tkWrapToolDLPFirewallWithEngine("/v1/responses", fw, func(c *gin.Context) {
		called = true
		c.JSON(http.StatusOK, gin.H{"ok": true})
	}))

	req := httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewBufferString(`{"model":"gpt-5.4","input":"AKIAIOSFODNN7EXAMPLE"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.True(t, called)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, rec.Header().Get(headerToolDLPAction))
}
