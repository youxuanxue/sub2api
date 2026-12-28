//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/websearch"
	"github.com/stretchr/testify/require"
)

func TestNormalizeAPIKeyHostedTools(t *testing.T) {
	t.Run("normalizes defaults and dedupes tools", func(t *testing.T) {
		got, err := NormalizeAPIKeyHostedTools(HostedToolsConfig{
			Enabled: true,
			Tools:   []string{" tk_web_search ", "tk_safe_calc", "tk_web_search"},
		})
		require.NoError(t, err)
		require.True(t, got.Enabled)
		require.Equal(t, []string{HostedToolWebSearch, HostedToolSafeCalc}, got.Tools)
		require.Equal(t, DefaultHostedToolsMaxSteps, got.MaxSteps)
		require.Equal(t, HostedToolBillingModePerCall, got.BillingMode)
		require.InDelta(t, DefaultHostedToolsMaxCostPerRequest, got.MaxToolCostPerReq, 1e-6)
	})

	t.Run("rejects unknown tool", func(t *testing.T) {
		_, err := NormalizeAPIKeyHostedTools(HostedToolsConfig{
			Enabled: true,
			Tools:   []string{"rm_rf_shell"},
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "unsupported hosted tool")
	})

	t.Run("rejects enabled with empty tools", func(t *testing.T) {
		_, err := NormalizeAPIKeyHostedTools(HostedToolsConfig{Enabled: true})
		require.Error(t, err)
	})

	t.Run("rejects invalid max_steps and billing_mode and cost cap", func(t *testing.T) {
		_, err := NormalizeAPIKeyHostedTools(HostedToolsConfig{
			Enabled:  true,
			Tools:    []string{HostedToolSafeCalc},
			MaxSteps: MaxHostedToolsSteps + 1,
		})
		require.Error(t, err)

		_, err = NormalizeAPIKeyHostedTools(HostedToolsConfig{
			Enabled:     true,
			Tools:       []string{HostedToolSafeCalc},
			BillingMode: "free_forever",
		})
		require.Error(t, err)

		_, err = NormalizeAPIKeyHostedTools(HostedToolsConfig{
			Enabled:           true,
			Tools:             []string{HostedToolSafeCalc},
			MaxToolCostPerReq: MaxHostedToolsCostPerRequest + 1,
		})
		require.Error(t, err)
	})
}

func TestEffectiveHostedToolsForRequest_CanaryGateAndHeaderControls(t *testing.T) {
	t.Setenv(hostedToolsCanaryEnvKey, "")

	canaryKey := &APIKey{
		ID: 845,
		HostedTools: HostedToolsConfig{
			Enabled: true,
			Tools:   []string{HostedToolWebSearch, HostedToolSafeCalc},
		},
	}
	nonCanaryKey := &APIKey{
		ID: 999,
		HostedTools: HostedToolsConfig{
			Enabled: true,
			Tools:   []string{HostedToolWebSearch},
		},
	}

	// Default canary allows #845 and #5, blocks non-canary #999.
	cfg, ok := EffectiveHostedToolsForRequest(canaryKey, "")
	require.True(t, ok)
	require.Equal(t, []string{HostedToolWebSearch, HostedToolSafeCalc}, cfg.Tools)

	_, ok = EffectiveHostedToolsForRequest(nonCanaryKey, "")
	require.False(t, ok)

	// Header "off" immediately disables even for canary key.
	_, ok = EffectiveHostedToolsForRequest(canaryKey, "off")
	require.False(t, ok)

	// Header "on" allows canary key #5 without DB toggle yet.
	canaryProbeKey := &APIKey{ID: 5}
	cfg, ok = EffectiveHostedToolsForRequest(canaryProbeKey, "on")
	require.True(t, ok)
	require.Contains(t, cfg.Tools, HostedToolWebSearch)

	// Kill switch "none" blocks everyone.
	t.Setenv(hostedToolsCanaryEnvKey, "none")
	_, ok = EffectiveHostedToolsForRequest(canaryKey, "on")
	require.False(t, ok)

	// Wildcard "*" enables persisted opt-in for any key.
	t.Setenv(hostedToolsCanaryEnvKey, "*")
	_, ok = EffectiveHostedToolsForRequest(nonCanaryKey, "")
	require.True(t, ok)
}

func TestEvaluateSafeCalcExpression(t *testing.T) {
	cases := []struct {
		expr string
		want float64
	}{
		{"(120 + 36) / 12", 13},
		{"2 ^ 3 ^ 2", 512},
		{"pct_change(120, 156)", 30},
		{"compound(1000, 0.05, 2)", 1102.5},
		{"round(avg(10, 20, 35), 2)", 21.67},
		{"sum(1.5, 2.5, max(3, 7), min(4, 2))", 13},
		{"-5 + sqrt(81)", 4},
	}
	for _, tc := range cases {
		got, err := EvaluateSafeCalcExpression(tc.expr)
		require.NoError(t, err, tc.expr)
		require.InDelta(t, tc.want, got, 1e-6, tc.expr)
	}

	for _, bad := range []string{"1 / 0", "os.system('id')", "((1+2)", "unknown_fn(1)"} {
		_, err := EvaluateSafeCalcExpression(bad)
		require.Error(t, err, bad)
	}
}

func TestHostedURLReader_SSRFBlockingAndHTMLCleaning(t *testing.T) {
	// Verify private / loopback / metadata IPs are strictly blocked.
	for _, ipStr := range []string{"127.0.0.1", "::1", "10.0.0.8", "172.16.1.2", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0"} {
		require.True(t, isDisallowedHostedFetchIP(net.ParseIP(ipStr)), "expected blocked IP: %s", ipStr)
	}
	require.False(t, isDisallowedHostedFetchIP(net.ParseIP("1.1.1.1")))

	SetHostedURLReaderClient(nil)
	for _, badURL := range []string{
		"http://127.0.0.1:8080/admin",
		"http://localhost/secret",
		"http://169.254.169.254/latest/meta-data/",
		"file:///etc/passwd",
		"https://user:pass@example.com/",
	} {
		_, rec := ExecuteHostedTool(context.Background(), HostedToolURLReader, `{"url":"`+badURL+`"}`, HostedToolBillingModePerCall)
		require.Equal(t, "error", rec.Status, badURL)
		require.Zero(t, rec.BilledUSD)
	}

	// Verify HTML script/style stripping with an injected test client.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>TokenKey &amp; Docs</title><style>.a{color:red}</style></head><body><script>alert(1)</script><h1>Hello</h1><p>Clean body text.</p></body></html>`))
	}))
	defer srv.Close()

	SetHostedURLReaderClient(srv.Client())
	defer SetHostedURLReaderClient(nil)

	out, rec := ExecuteHostedTool(context.Background(), HostedToolURLReader, `{"url":"`+srv.URL+`","max_chars":1000}`, HostedToolBillingModePerCall)
	require.Equal(t, "ok", rec.Status)
	require.InDelta(t, 0.004, rec.BilledUSD, 1e-6)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &parsed))
	require.Equal(t, "TokenKey & Docs", parsed["title"])
	require.Contains(t, parsed["content"], "Clean body text.")
	require.NotContains(t, parsed["content"], "alert(1)")
}

func TestHostedWebSearchAndRegulationHooksAndBillingSink(t *testing.T) {
	SetHostedWebSearchHook(func(_ context.Context, req websearch.SearchRequest) (*websearch.SearchResponse, error) {
		return &websearch.SearchResponse{
			Query: req.Query,
			Results: []websearch.SearchResult{
				{Title: "TokenKey Release", URL: "https://tokenkey.dev", Snippet: "Meta-Harness gateway"},
			},
		}, nil
	})
	defer SetHostedWebSearchHook(nil)

	SetHostedRegulationLookupHook(func(_ context.Context, query, jurisdiction string, limit int) (string, error) {
		return `{"ok":true,"jurisdiction":"` + jurisdiction + `","clauses":[{"title":"数据安全法","match":"` + query + `"}]}`, nil
	})
	defer SetHostedRegulationLookupHook(nil)

	outWS, recWS := ExecuteHostedTool(context.Background(), HostedToolWebSearch, `{"query":"TokenKey","max_results":3}`, HostedToolBillingModePerCall)
	require.Equal(t, "ok", recWS.Status)
	require.InDelta(t, 0.003, recWS.BilledUSD, 1e-6)
	require.Contains(t, outWS, "Meta-Harness gateway")

	outReg, recReg := ExecuteHostedTool(context.Background(), HostedToolRegulationLookup, `{"query":"数据分类分级"}`, HostedToolBillingModeIncluded)
	require.Equal(t, "ok", recReg.Status)
	require.Zero(t, recReg.BilledUSD) // included mode bills $0
	require.Contains(t, outReg, "数据安全法")

	var captured []HostedToolCallRecord
	SetHostedToolBillingSink(HostedToolBillingSinkFunc(func(_ context.Context, r HostedToolCallRecord) {
		captured = append(captured, r)
	}))
	defer SetHostedToolBillingSink(nil)

	RecordHostedToolCall(context.Background(), recWS)
	require.Len(t, captured, 1)
	require.Equal(t, HostedToolWebSearch, captured[0].ToolName)
}
