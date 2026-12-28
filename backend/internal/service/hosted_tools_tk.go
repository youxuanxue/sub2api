package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/websearch"
)

// HostedToolsConfig is the service-layer alias for domain.HostedToolsConfig.
type HostedToolsConfig = domain.HostedToolsConfig

// Built-in server-side hosted tool identifiers (Meta-Harness Option 2 / TKDEV-T13).
const (
	HostedToolWebSearch        = "tk_web_search"
	HostedToolURLReader        = "tk_url_reader"
	HostedToolSafeCalc         = "tk_safe_calc"
	HostedToolRegulationLookup = "tk_regulation_lookup"

	HostedToolBillingModeIncluded = "included"
	HostedToolBillingModePerCall  = "per_call"

	DefaultHostedToolsMaxSteps          = 4
	MaxHostedToolsSteps                 = 6
	DefaultHostedToolsMaxCostPerRequest = 0.25
	MaxHostedToolsCostPerRequest        = 5.0

	hostedToolSingleExecTimeout = 8 * time.Second
	hostedToolMaxOutputChars    = 6000
	hostedURLReaderMaxBodyBytes = 512 * 1024
	hostedURLReaderMaxRedirects = 3

	hostedToolsCanaryEnvKey      = "TK_HOSTED_TOOLS_CANARY_KEY_IDS"
	hostedRegulationEndpointEnv  = "TK_HOSTED_REGULATION_ENDPOINT"
	hostedRegulationAuthTokenEnv = "TK_HOSTED_REGULATION_TOKEN"
)

// DefaultHostedToolsCanaryKeyIDs restricts the initial MVP rollout to internal
// canary keys (#5, #845) unless explicitly overridden via TK_HOSTED_TOOLS_CANARY_KEY_IDS.
var DefaultHostedToolsCanaryKeyIDs = []int64{5, 845}

// HostedToolSpec describes a gateway-managed read-only tool exposed to models
// inside the server-side tool loop and surfaced in console catalogs.
type HostedToolSpec struct {
	Name            string         `json:"name"`
	DisplayName     string         `json:"display_name"`
	Category        string         `json:"category"`
	Description     string         `json:"description"`
	UnitPriceUSD    float64        `json:"unit_price_usd"`
	ReadOnly        bool           `json:"read_only"`
	Parameters      map[string]any `json:"parameters"`
	DefaultSelected bool           `json:"default_selected"`
}

// HostedToolCallRecord captures one tool execution inside the server-side loop
// for response headers, auditability, and future per-call billing ledger writes.
type HostedToolCallRecord struct {
	RequestID    string    `json:"request_id,omitempty"`
	APIKeyID     int64     `json:"api_key_id"`
	UserID       int64     `json:"user_id"`
	ToolName     string    `json:"tool_name"`
	StepIndex    int       `json:"step_index"`
	Status       string    `json:"status"` // "ok" | "error" | "budget_blocked"
	DurationMs   int64     `json:"duration_ms"`
	UnitPriceUSD float64   `json:"unit_price_usd"`
	BilledUSD    float64   `json:"billed_usd"`
	BillingMode  string    `json:"billing_mode"`
	ErrorSummary string    `json:"error_summary,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// HostedToolBillingSink receives completed hosted-tool call records so billing
// settlement or usage-ledger persistence can attach without coupling the loop.
type HostedToolBillingSink interface {
	RecordHostedToolCall(ctx context.Context, record HostedToolCallRecord)
}

// HostedToolBillingSinkFunc adapts a function to HostedToolBillingSink.
type HostedToolBillingSinkFunc func(ctx context.Context, record HostedToolCallRecord)

func (f HostedToolBillingSinkFunc) RecordHostedToolCall(ctx context.Context, record HostedToolCallRecord) {
	if f != nil {
		f(ctx, record)
	}
}

// HostedRegulationLookupFunc allows plugging a vertical regulation/MCP backend
// into tk_regulation_lookup without modifying the core tool loop.
type HostedRegulationLookupFunc func(ctx context.Context, query, jurisdiction string, limit int) (string, error)

// HostedWebSearchFunc allows overriding the web search backend in unit tests.
type HostedWebSearchFunc func(ctx context.Context, req websearch.SearchRequest) (*websearch.SearchResponse, error)

var (
	hostedToolBillingSinkMu sync.RWMutex
	hostedToolBillingSink   HostedToolBillingSink

	hostedToolHooksMu       sync.RWMutex
	hostedRegulationLookup  HostedRegulationLookupFunc
	hostedWebSearchOverride HostedWebSearchFunc

	hostedURLReaderIPResolver = net.DefaultResolver
	hostedURLReaderClient     atomic.Pointer[http.Client]
)

// SetHostedToolBillingSink registers a global sink for hosted-tool per-call records.
func SetHostedToolBillingSink(sink HostedToolBillingSink) {
	hostedToolBillingSinkMu.Lock()
	hostedToolBillingSink = sink
	hostedToolBillingSinkMu.Unlock()
}

// RecordHostedToolCall emits a hosted-tool execution record to the active sink
// (if registered) and structured server logs.
func RecordHostedToolCall(ctx context.Context, record HostedToolCallRecord) {
	hostedToolBillingSinkMu.RLock()
	sink := hostedToolBillingSink
	hostedToolBillingSinkMu.RUnlock()
	if sink != nil {
		sink.RecordHostedToolCall(ctx, record)
	}
	logger.LegacyPrintf(
		"service.hosted_tools",
		"hosted_tool_call request_id=%s api_key_id=%d user_id=%d tool=%s step=%d status=%s duration_ms=%d billing_mode=%s unit_usd=%.4f billed_usd=%.4f",
		record.RequestID, record.APIKeyID, record.UserID, record.ToolName,
		record.StepIndex, record.Status, record.DurationMs,
		record.BillingMode, record.UnitPriceUSD, record.BilledUSD,
	)
}

// SetHostedRegulationLookupHook installs a custom handler for tk_regulation_lookup.
func SetHostedRegulationLookupHook(fn HostedRegulationLookupFunc) {
	hostedToolHooksMu.Lock()
	hostedRegulationLookup = fn
	hostedToolHooksMu.Unlock()
}

// SetHostedWebSearchHook installs a custom handler for tk_web_search (tests/plugins).
func SetHostedWebSearchHook(fn HostedWebSearchFunc) {
	hostedToolHooksMu.Lock()
	hostedWebSearchOverride = fn
	hostedToolHooksMu.Unlock()
}

// HostedToolsCatalog returns the immutable catalog of built-in read-only
// server-side tools supported by TokenKey's Meta-Harness injection bay.
func HostedToolsCatalog() []HostedToolSpec {
	return []HostedToolSpec{
		{
			Name:            HostedToolWebSearch,
			DisplayName:     "实时联网搜索",
			Category:        "search",
			Description:     "Search the live web for up-to-date news, documentation, prices, releases, and facts. Returns top titles, URLs, and snippets.",
			UnitPriceUSD:    0.003,
			ReadOnly:        true,
			DefaultSelected: true,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "Search query keywords.",
					},
					"max_results": map[string]any{
						"type":        "integer",
						"description": "Maximum number of results to return (1-8, default 5).",
					},
				},
				"required": []string{"query"},
			},
		},
		{
			Name:            HostedToolURLReader,
			DisplayName:     "网页正文纯净抓取",
			Category:        "reader",
			Description:     "Fetch a public http/https webpage and extract its clean title and readable plain text content.",
			UnitPriceUSD:    0.004,
			ReadOnly:        true,
			DefaultSelected: true,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url": map[string]any{
						"type":        "string",
						"description": "Public http:// or https:// URL to fetch and read.",
					},
					"max_chars": map[string]any{
						"type":        "integer",
						"description": "Maximum characters of cleaned text to return (500-6000, default 4000).",
					},
				},
				"required": []string{"url"},
			},
		},
		{
			Name:            HostedToolSafeCalc,
			DisplayName:     "确定性公式验算",
			Category:        "compute",
			Description:     "Evaluate deterministic arithmetic and financial formulas safely (supports + - * / ^ %, parentheses, abs, sqrt, round, floor, ceil, min, max, pow, log, ln, log10, exp, sum, avg, pct_change(old,new), compound(principal,rate,periods)).",
			UnitPriceUSD:    0.005,
			ReadOnly:        true,
			DefaultSelected: true,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"expression": map[string]any{
						"type":        "string",
						"description": "Mathematical or financial expression to evaluate, e.g. 'pct_change(120, 156)' or '(1280.5 * 1.06) / 12'.",
					},
					"precision": map[string]any{
						"type":        "integer",
						"description": "Optional decimal places to round to (0-10).",
					},
				},
				"required": []string{"expression"},
			},
		},
		{
			Name:            HostedToolRegulationLookup,
			DisplayName:     "现行法规核验（垂直 MCP Hook）",
			Category:        "compliance",
			Description:     "Query the vertical current-regulations knowledge hook for authoritative statute clauses and effective status.",
			UnitPriceUSD:    0.020,
			ReadOnly:        true,
			DefaultSelected: false,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "Regulation title, keyword, or clause question.",
					},
					"jurisdiction": map[string]any{
						"type":        "string",
						"description": "Optional jurisdiction code (e.g. CN, EU, US).",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Maximum clauses to return (1-5, default 3).",
					},
				},
				"required": []string{"query"},
			},
		},
	}
}

var hostedToolsByName = func() map[string]HostedToolSpec {
	catalog := HostedToolsCatalog()
	m := make(map[string]HostedToolSpec, len(catalog))
	for _, spec := range catalog {
		m[spec.Name] = spec
	}
	return m
}()

// LookupHostedToolSpec returns the tool specification if name is a registered
// gateway hosted tool.
func LookupHostedToolSpec(name string) (HostedToolSpec, bool) {
	spec, ok := hostedToolsByName[strings.TrimSpace(name)]
	return spec, ok
}

// IsHostedToolName reports whether name matches a registered built-in hosted tool.
func IsHostedToolName(name string) bool {
	_, ok := LookupHostedToolSpec(name)
	return ok
}

// NormalizeAPIKeyHostedTools validates and normalizes per-API-key hosted tools
// configuration before persistence.
func NormalizeAPIKeyHostedTools(cfg HostedToolsConfig) (HostedToolsConfig, error) {
	out := HostedToolsConfig{
		Enabled:           cfg.Enabled,
		IncludeTrace:      cfg.IncludeTrace,
		MaxSteps:          cfg.MaxSteps,
		BillingMode:       strings.ToLower(strings.TrimSpace(cfg.BillingMode)),
		MaxToolCostPerReq: cfg.MaxToolCostPerReq,
	}

	seen := make(map[string]struct{}, len(cfg.Tools))
	for _, raw := range cfg.Tools {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if !IsHostedToolName(name) {
			return HostedToolsConfig{}, infraerrors.BadRequest(
				"INVALID_HOSTED_TOOLS",
				fmt.Sprintf("unsupported hosted tool: %s", name),
			)
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out.Tools = append(out.Tools, name)
	}

	if out.Enabled && len(out.Tools) == 0 {
		return HostedToolsConfig{}, infraerrors.BadRequest(
			"INVALID_HOSTED_TOOLS",
			"hosted_tools.tools must contain at least one tool when enabled",
		)
	}

	if out.MaxSteps < 0 || out.MaxSteps > MaxHostedToolsSteps {
		return HostedToolsConfig{}, infraerrors.BadRequest(
			"INVALID_HOSTED_TOOLS",
			fmt.Sprintf("hosted_tools.max_steps must be between 1 and %d", MaxHostedToolsSteps),
		)
	}
	if out.MaxSteps == 0 && (out.Enabled || len(out.Tools) > 0) {
		out.MaxSteps = DefaultHostedToolsMaxSteps
	}

	switch out.BillingMode {
	case "":
		if out.Enabled || len(out.Tools) > 0 {
			out.BillingMode = HostedToolBillingModePerCall
		}
	case HostedToolBillingModeIncluded, HostedToolBillingModePerCall:
	default:
		return HostedToolsConfig{}, infraerrors.BadRequest(
			"INVALID_HOSTED_TOOLS",
			fmt.Sprintf("unsupported hosted_tools.billing_mode: %s", out.BillingMode),
		)
	}

	if math.IsNaN(out.MaxToolCostPerReq) || math.IsInf(out.MaxToolCostPerReq, 0) ||
		out.MaxToolCostPerReq < 0 || out.MaxToolCostPerReq > MaxHostedToolsCostPerRequest {
		return HostedToolsConfig{}, infraerrors.BadRequest(
			"INVALID_HOSTED_TOOLS",
			fmt.Sprintf("hosted_tools.max_tool_cost_per_req must be between 0 and %.2f", MaxHostedToolsCostPerRequest),
		)
	}
	if out.MaxToolCostPerReq == 0 && (out.Enabled || len(out.Tools) > 0) {
		out.MaxToolCostPerReq = DefaultHostedToolsMaxCostPerRequest
	}

	return out, nil
}

// HostedToolsConfigHasValue reports whether any non-zero config should be persisted.
func HostedToolsConfigHasValue(cfg HostedToolsConfig) bool {
	return cfg.Enabled || len(cfg.Tools) > 0 || cfg.IncludeTrace || cfg.MaxSteps > 0 || cfg.BillingMode != "" || cfg.MaxToolCostPerReq > 0
}

func apiKeyHostedToolsEqual(a, b HostedToolsConfig) bool {
	return a.Enabled == b.Enabled &&
		a.MaxSteps == b.MaxSteps &&
		a.IncludeTrace == b.IncludeTrace &&
		a.BillingMode == b.BillingMode &&
		a.MaxToolCostPerReq == b.MaxToolCostPerReq &&
		slices.Equal(a.Tools, b.Tools)
}

func applyAPIKeyHostedToolsCreate(apiKey *APIKey, req CreateAPIKeyRequest) error {
	if apiKey == nil || req.HostedTools == nil {
		return nil
	}
	normalized, err := NormalizeAPIKeyHostedTools(*req.HostedTools)
	if err != nil {
		return err
	}
	apiKey.HostedTools = normalized
	return nil
}

func applyAPIKeyHostedToolsUpdate(apiKey *APIKey, req UpdateAPIKeyRequest, fields *APIKeyUpdateFields) error {
	if apiKey == nil || req.HostedTools == nil {
		return nil
	}
	normalized, err := NormalizeAPIKeyHostedTools(*req.HostedTools)
	if err != nil {
		return err
	}
	if !apiKeyHostedToolsEqual(apiKey.HostedTools, normalized) {
		apiKey.HostedTools = normalized
		if fields != nil {
			fields.HostedTools = true
		}
	}
	return nil
}

// DomainHostedToolsConfig converts the service alias to domain.HostedToolsConfig.
func DomainHostedToolsConfig(cfg HostedToolsConfig) domain.HostedToolsConfig {
	return domain.HostedToolsConfig{
		Enabled:           cfg.Enabled,
		Tools:             append([]string(nil), cfg.Tools...),
		MaxSteps:          cfg.MaxSteps,
		IncludeTrace:      cfg.IncludeTrace,
		BillingMode:       cfg.BillingMode,
		MaxToolCostPerReq: cfg.MaxToolCostPerReq,
	}
}

// HostedToolsConfigFromDomain copies domain.HostedToolsConfig into service space.
func HostedToolsConfigFromDomain(cfg domain.HostedToolsConfig) HostedToolsConfig {
	return HostedToolsConfig{
		Enabled:           cfg.Enabled,
		Tools:             append([]string(nil), cfg.Tools...),
		MaxSteps:          cfg.MaxSteps,
		IncludeTrace:      cfg.IncludeTrace,
		BillingMode:       cfg.BillingMode,
		MaxToolCostPerReq: cfg.MaxToolCostPerReq,
	}
}

// IsHostedToolsCanaryKey reports whether apiKeyID is eligible under the
// gateway canary rollout guard.
//
// Env TK_HOSTED_TOOLS_CANARY_KEY_IDS controls rollout:
//   - empty / unset: internal canary keys (#5, #845) only
//   - "*" or "all":  all API keys with hosted_tools.enabled=true
//   - "none" / "off": globally disabled (instant kill-switch)
//   - comma-separated IDs: explicit key ID allowlist
func IsHostedToolsCanaryKey(apiKeyID int64) bool {
	if apiKeyID <= 0 {
		return false
	}
	raw, ok := os.LookupEnv(hostedToolsCanaryEnvKey)
	if !ok || strings.TrimSpace(raw) == "" {
		return slices.Contains(DefaultHostedToolsCanaryKeyIDs, apiKeyID)
	}
	trimmed := strings.TrimSpace(strings.ToLower(raw))
	switch trimmed {
	case "*", "all":
		return true
	case "none", "off", "0", "false":
		return false
	}
	for _, part := range strings.Split(trimmed, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err == nil && id == apiKeyID {
			return true
		}
	}
	return false
}

// EffectiveHostedToolsForRequest resolves the active HostedToolsConfig for an
// incoming gateway request. Returns (cfg, true) only when the key is allowed by
// the canary gate and hosted tools are enabled (either via persisted key config
// or explicit canary opt-in header "X-TokenKey-Hosted-Tools: on" on a canary key).
// Passing "X-TokenKey-Hosted-Tools: off" always disables injection immediately.
func EffectiveHostedToolsForRequest(apiKey *APIKey, headerMode string) (HostedToolsConfig, bool) {
	if apiKey == nil || apiKey.ID <= 0 {
		return HostedToolsConfig{}, false
	}
	mode := strings.ToLower(strings.TrimSpace(headerMode))
	if mode == "off" || mode == "false" || mode == "0" || mode == "disabled" {
		return HostedToolsConfig{}, false
	}
	if !IsHostedToolsCanaryKey(apiKey.ID) {
		return HostedToolsConfig{}, false
	}

	cfg := apiKey.HostedTools
	if !cfg.Enabled {
		// Allow internal canary keys (#5 / #845) to probe the hosted tool loop
		// with an explicit opt-in header even before editing DB key settings.
		if mode != "on" && mode != "true" && mode != "1" && mode != "auto" {
			return HostedToolsConfig{}, false
		}
		cfg = HostedToolsConfig{
			Enabled:           true,
			Tools:             []string{HostedToolWebSearch, HostedToolURLReader, HostedToolSafeCalc},
			MaxSteps:          DefaultHostedToolsMaxSteps,
			BillingMode:       HostedToolBillingModePerCall,
			MaxToolCostPerReq: DefaultHostedToolsMaxCostPerRequest,
		}
	}

	normalized, err := NormalizeAPIKeyHostedTools(cfg)
	if err != nil || !normalized.Enabled || len(normalized.Tools) == 0 {
		return HostedToolsConfig{}, false
	}
	return normalized, true
}

// ChatCompletionsToolDefs builds OpenAI Chat Completions tool definitions for
// the selected hosted tool names.
func ChatCompletionsToolDefs(toolNames []string) []map[string]any {
	defs := make([]map[string]any, 0, len(toolNames))
	for _, name := range toolNames {
		spec, ok := LookupHostedToolSpec(name)
		if !ok {
			continue
		}
		defs = append(defs, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        spec.Name,
				"description": spec.Description,
				"parameters":  spec.Parameters,
			},
		})
	}
	return defs
}

// ResponsesToolDefs builds OpenAI Responses API function tool definitions for
// the selected hosted tool names.
func ResponsesToolDefs(toolNames []string) []map[string]any {
	defs := make([]map[string]any, 0, len(toolNames))
	for _, name := range toolNames {
		spec, ok := LookupHostedToolSpec(name)
		if !ok {
			continue
		}
		defs = append(defs, map[string]any{
			"type":        "function",
			"name":        spec.Name,
			"description": spec.Description,
			"parameters":  spec.Parameters,
		})
	}
	return defs
}

// ExecuteHostedTool runs a single registered read-only hosted tool with bounded
// timeout, output size caps, and per-call billing calculation.
func ExecuteHostedTool(
	ctx context.Context,
	toolName string,
	rawArgs string,
	billingMode string,
) (output string, record HostedToolCallRecord) {
	started := time.Now()
	spec, ok := LookupHostedToolSpec(toolName)
	record = HostedToolCallRecord{
		ToolName:    toolName,
		BillingMode: billingMode,
		CreatedAt:   started.UTC(),
	}
	if !ok {
		record.Status = "error"
		record.ErrorSummary = "unknown hosted tool"
		record.DurationMs = time.Since(started).Milliseconds()
		return encodeHostedToolError("unknown hosted tool: " + toolName), record
	}
	record.UnitPriceUSD = spec.UnitPriceUSD

	execCtx, cancel := context.WithTimeout(ctx, hostedToolSingleExecTimeout)
	defer cancel()

	var (
		res string
		err error
	)
	switch spec.Name {
	case HostedToolWebSearch:
		res, err = executeHostedWebSearch(execCtx, rawArgs)
	case HostedToolURLReader:
		res, err = executeHostedURLReader(execCtx, rawArgs)
	case HostedToolSafeCalc:
		res, err = executeHostedSafeCalc(rawArgs)
	case HostedToolRegulationLookup:
		res, err = executeHostedRegulationLookup(execCtx, rawArgs)
	default:
		err = fmt.Errorf("tool handler not implemented: %s", spec.Name)
	}

	record.DurationMs = time.Since(started).Milliseconds()
	if err != nil {
		record.Status = "error"
		record.ErrorSummary = truncateHostedText(err.Error(), 240)
		record.BilledUSD = 0
		return encodeHostedToolError(err.Error()), record
	}

	record.Status = "ok"
	if billingMode == HostedToolBillingModeIncluded {
		record.BilledUSD = 0
	} else {
		record.BilledUSD = math.Round(spec.UnitPriceUSD*10000) / 10000
	}
	return truncateHostedText(res, hostedToolMaxOutputChars), record
}

func encodeHostedToolError(msg string) string {
	payload, _ := json.Marshal(map[string]any{
		"ok":    false,
		"error": truncateHostedText(msg, 400),
	})
	return string(payload)
}

func truncateHostedText(s string, maxChars int) string {
	if maxChars <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s
	}
	return string(runes[:maxChars]) + "\n...[truncated]"
}

// --- Tool 1: tk_web_search ---

func executeHostedWebSearch(ctx context.Context, rawArgs string) (string, error) {
	var args struct {
		Query      string `json:"query"`
		MaxResults int    `json:"max_results"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(rawArgs)), &args); err != nil {
		return "", fmt.Errorf("invalid tk_web_search arguments: %w", err)
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		return "", errors.New("query is required")
	}
	maxResults := args.MaxResults
	if maxResults <= 0 {
		maxResults = 5
	}
	if maxResults > 8 {
		maxResults = 8
	}

	hostedToolHooksMu.RLock()
	hook := hostedWebSearchOverride
	hostedToolHooksMu.RUnlock()

	var (
		resp *websearch.SearchResponse
		err  error
	)
	req := websearch.SearchRequest{Query: query, MaxResults: maxResults}
	if hook != nil {
		resp, err = hook(ctx, req)
	} else if mgr := getWebSearchManager(); mgr != nil {
		resp, _, err = mgr.SearchWithBestProvider(ctx, req)
	} else {
		payload, _ := json.Marshal(map[string]any{
			"ok":      false,
			"status":  "search_provider_not_configured",
			"query":   query,
			"results": []any{},
			"note":    "No web search provider is configured on this gateway instance.",
		})
		return string(payload), nil
	}
	if err != nil {
		return "", fmt.Errorf("web search failed: %w", err)
	}

	results := make([]websearch.SearchResult, 0)
	if resp != nil {
		results = resp.Results
	}
	payload, err := json.Marshal(map[string]any{
		"ok":      true,
		"query":   query,
		"count":   len(results),
		"results": results,
	})
	if err != nil {
		return "", err
	}
	return string(payload), nil
}

// --- Tool 2: tk_url_reader (with strict SSRF & redirect protection) ---

var (
	hostedHTMLScriptRe = regexp.MustCompile(`(?is)<(script|style|noscript|svg)[^>]*>.*?</(script|style|noscript|svg)>`)
	hostedHTMLTitleRe  = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	hostedHTMLTagRe    = regexp.MustCompile(`(?s)<[^>]+>`)
	hostedWhitespaceRe = regexp.MustCompile(`[ \t\r\f\v]+`)
	hostedBlankLinesRe = regexp.MustCompile(`\n{3,}`)
)

func getHostedURLReaderClient() *http.Client {
	if c := hostedURLReaderClient.Load(); c != nil {
		return c
	}
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			safeIP, err := resolvePublicIPForHostedFetch(ctx, host)
			if err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(safeIP.String(), port))
		},
		ResponseHeaderTimeout: 6 * time.Second,
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   hostedToolSingleExecTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= hostedURLReaderMaxRedirects {
				return errors.New("too many redirects")
			}
			return validateHostedPublicURL(req.Context(), req.URL.String())
		},
	}
	return client
}

// SetHostedURLReaderClient overrides the HTTP client for tk_url_reader (unit tests).
func SetHostedURLReaderClient(c *http.Client) {
	hostedURLReaderClient.Store(c)
}

func isDisallowedHostedFetchIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// Reject RFC 6598 CGNAT 100.64.0.0/10 and 0.0.0.0/8 as well as standard private ranges.
		if ip4[0] == 0 || (ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127) {
			return true
		}
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

func resolvePublicIPForHostedFetch(ctx context.Context, host string) (net.IP, error) {
	trimmed := strings.TrimSpace(strings.TrimSuffix(host, "."))
	if trimmed == "" {
		return nil, errors.New("empty host")
	}
	lower := strings.ToLower(trimmed)
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") || strings.HasSuffix(lower, ".internal") || strings.HasSuffix(lower, ".local") {
		return nil, fmt.Errorf("blocked local host: %s", host)
	}
	if parsed := net.ParseIP(trimmed); parsed != nil {
		if isDisallowedHostedFetchIP(parsed) {
			return nil, fmt.Errorf("blocked private or loopback IP: %s", host)
		}
		return parsed, nil
	}
	ips, err := hostedURLReaderIPResolver.LookupIP(ctx, "ip", trimmed)
	if err != nil || len(ips) == 0 {
		return nil, fmt.Errorf("dns lookup failed for %s", host)
	}
	for _, resolved := range ips {
		if isDisallowedHostedFetchIP(resolved) {
			return nil, fmt.Errorf("host %s resolved to disallowed IP", host)
		}
	}
	return ips[0], nil
}

func validateHostedPublicURL(ctx context.Context, rawURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("invalid url: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported url scheme: %s", parsed.Scheme)
	}
	if parsed.User != nil {
		return errors.New("credentials in url are not allowed")
	}
	if parsed.Hostname() == "" {
		return errors.New("url host is required")
	}
	_, err = resolvePublicIPForHostedFetch(ctx, parsed.Hostname())
	return err
}

func executeHostedURLReader(ctx context.Context, rawArgs string) (string, error) {
	var args struct {
		URL      string `json:"url"`
		MaxChars int    `json:"max_chars"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(rawArgs)), &args); err != nil {
		return "", fmt.Errorf("invalid tk_url_reader arguments: %w", err)
	}
	targetURL := strings.TrimSpace(args.URL)
	if targetURL == "" {
		return "", errors.New("url is required")
	}
	maxChars := args.MaxChars
	if maxChars <= 0 {
		maxChars = 4000
	}
	if maxChars < 500 {
		maxChars = 500
	}
	if maxChars > hostedToolMaxOutputChars {
		maxChars = hostedToolMaxOutputChars
	}

	if hostedURLReaderClient.Load() == nil {
		if err := validateHostedPublicURL(ctx, targetURL); err != nil {
			return "", err
		}
	} else {
		// Even with an injected test client, always enforce scheme and userinfo hygiene.
		parsed, err := url.Parse(targetURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
			return "", errors.New("invalid or unsupported url")
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "TokenKey-HostedReader/1.0 (+https://tokenkey.dev)")
	req.Header.Set("Accept", "text/html,text/plain,application/json;q=0.9,*/*;q=0.1")

	resp, err := getHostedURLReaderClient().Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch url failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("url returned HTTP %d", resp.StatusCode)
	}

	rawBytes, err := io.ReadAll(io.LimitReader(resp.Body, hostedURLReaderMaxBodyBytes))
	if err != nil {
		return "", fmt.Errorf("read url body failed: %w", err)
	}

	title, text := extractCleanReadableText(string(rawBytes), resp.Header.Get("Content-Type"))
	payload, err := json.Marshal(map[string]any{
		"ok":           true,
		"url":          resp.Request.URL.String(),
		"content_type": resp.Header.Get("Content-Type"),
		"title":        title,
		"content":      truncateHostedText(text, maxChars),
	})
	if err != nil {
		return "", err
	}
	return string(payload), nil
}

func extractCleanReadableText(raw, contentType string) (title, text string) {
	lowerCT := strings.ToLower(contentType)
	if strings.Contains(lowerCT, "text/plain") || strings.Contains(lowerCT, "application/json") || !strings.Contains(raw, "<") {
		cleaned := strings.TrimSpace(hostedBlankLinesRe.ReplaceAllString(strings.ReplaceAll(raw, "\r\n", "\n"), "\n\n"))
		return "", cleaned
	}
	if m := hostedHTMLTitleRe.FindStringSubmatch(raw); len(m) == 2 {
		title = strings.TrimSpace(html.UnescapeString(hostedHTMLTagRe.ReplaceAllString(m[1], "")))
	}
	stripped := hostedHTMLScriptRe.ReplaceAllString(raw, " ")
	stripped = strings.NewReplacer(
		"</p>", "\n", "</div>", "\n", "</li>", "\n", "</tr>", "\n",
		"<br>", "\n", "<br/>", "\n", "<br />", "\n",
		"</h1>", "\n", "</h2>", "\n", "</h3>", "\n", "</h4>", "\n",
	).Replace(stripped)
	stripped = hostedHTMLTagRe.ReplaceAllString(stripped, " ")
	stripped = html.UnescapeString(stripped)
	lines := strings.Split(stripped, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(hostedWhitespaceRe.ReplaceAllString(line, " "))
		if line != "" {
			kept = append(kept, line)
		}
	}
	return title, strings.Join(kept, "\n")
}

// --- Tool 3: tk_safe_calc (deterministic pure-Go math & financial evaluator) ---

func executeHostedSafeCalc(rawArgs string) (string, error) {
	var args struct {
		Expression string `json:"expression"`
		Precision  *int   `json:"precision"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(rawArgs)), &args); err != nil {
		return "", fmt.Errorf("invalid tk_safe_calc arguments: %w", err)
	}
	expr := strings.TrimSpace(args.Expression)
	if expr == "" {
		return "", errors.New("expression is required")
	}
	if len(expr) > 512 {
		return "", errors.New("expression too long (max 512 chars)")
	}

	val, err := EvaluateSafeCalcExpression(expr)
	if err != nil {
		return "", err
	}
	formatted := strconv.FormatFloat(val, 'f', -1, 64)
	if args.Precision != nil {
		p := *args.Precision
		if p < 0 {
			p = 0
		}
		if p > 10 {
			p = 10
		}
		factor := math.Pow10(p)
		val = math.Round(val*factor) / factor
		formatted = strconv.FormatFloat(val, 'f', p, 64)
	}

	payload, err := json.Marshal(map[string]any{
		"ok":         true,
		"expression": expr,
		"result":     val,
		"formatted":  formatted,
	})
	if err != nil {
		return "", err
	}
	return string(payload), nil
}

type safeCalcParser struct {
	input string
	pos   int
	depth int
}

// EvaluateSafeCalcExpression deterministically evaluates a numeric/financial
// expression with zero external process execution and bounded recursion depth.
func EvaluateSafeCalcExpression(expr string) (float64, error) {
	p := &safeCalcParser{input: strings.TrimSpace(expr)}
	val, err := p.parseAddSub()
	if err != nil {
		return 0, err
	}
	p.skipSpaces()
	if p.pos < len(p.input) {
		return 0, fmt.Errorf("unexpected token at position %d: %q", p.pos, p.input[p.pos:])
	}
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, errors.New("result is not a finite number")
	}
	return val, nil
}

func (p *safeCalcParser) skipSpaces() {
	for p.pos < len(p.input) && unicode.IsSpace(rune(p.input[p.pos])) {
		p.pos++
	}
}

func (p *safeCalcParser) parseAddSub() (float64, error) {
	left, err := p.parseMulDiv()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpaces()
		if p.pos >= len(p.input) {
			return left, nil
		}
		op := p.input[p.pos]
		if op != '+' && op != '-' {
			return left, nil
		}
		p.pos++
		right, err := p.parseMulDiv()
		if err != nil {
			return 0, err
		}
		if op == '+' {
			left += right
		} else {
			left -= right
		}
	}
}

func (p *safeCalcParser) parseMulDiv() (float64, error) {
	left, err := p.parsePow()
	if err != nil {
		return 0, err
	}
	for {
		p.skipSpaces()
		if p.pos >= len(p.input) {
			return left, nil
		}
		op := p.input[p.pos]
		if op != '*' && op != '/' && op != '%' {
			return left, nil
		}
		p.pos++
		right, err := p.parsePow()
		if err != nil {
			return 0, err
		}
		switch op {
		case '*':
			left *= right
		case '/':
			if right == 0 {
				return 0, errors.New("division by zero")
			}
			left /= right
		case '%':
			if right == 0 {
				return 0, errors.New("modulo by zero")
			}
			left = math.Mod(left, right)
		}
	}
}

func (p *safeCalcParser) parsePow() (float64, error) {
	base, err := p.parseUnary()
	if err != nil {
		return 0, err
	}
	p.skipSpaces()
	if p.pos < len(p.input) && p.input[p.pos] == '^' {
		p.pos++
		exp, err := p.parsePow()
		if err != nil {
			return 0, err
		}
		return math.Pow(base, exp), nil
	}
	return base, nil
}

func (p *safeCalcParser) parseUnary() (float64, error) {
	p.skipSpaces()
	if p.pos >= len(p.input) {
		return 0, errors.New("unexpected end of expression")
	}
	switch p.input[p.pos] {
	case '+':
		p.pos++
		return p.parseUnary()
	case '-':
		p.pos++
		v, err := p.parseUnary()
		return -v, err
	default:
		return p.parsePrimary()
	}
}

func (p *safeCalcParser) parsePrimary() (float64, error) {
	p.depth++
	if p.depth > 32 {
		return 0, errors.New("expression nesting too deep")
	}
	defer func() { p.depth-- }()

	p.skipSpaces()
	if p.pos >= len(p.input) {
		return 0, errors.New("unexpected end of expression")
	}
	ch := p.input[p.pos]
	if ch == '(' {
		p.pos++
		val, err := p.parseAddSub()
		if err != nil {
			return 0, err
		}
		p.skipSpaces()
		if p.pos >= len(p.input) || p.input[p.pos] != ')' {
			return 0, errors.New("missing closing parenthesis")
		}
		p.pos++
		return val, nil
	}
	if unicode.IsDigit(rune(ch)) || ch == '.' {
		return p.parseNumber()
	}
	if unicode.IsLetter(rune(ch)) || ch == '_' {
		return p.parseIdentOrCall()
	}
	return 0, fmt.Errorf("unexpected character %q at position %d", ch, p.pos)
}

func (p *safeCalcParser) parseNumber() (float64, error) {
	start := p.pos
	for p.pos < len(p.input) {
		c := p.input[p.pos]
		if unicode.IsDigit(rune(c)) || c == '.' {
			p.pos++
			continue
		}
		if (c == 'e' || c == 'E') && p.pos > start {
			p.pos++
			if p.pos < len(p.input) && (p.input[p.pos] == '+' || p.input[p.pos] == '-') {
				p.pos++
			}
			continue
		}
		break
	}
	numStr := p.input[start:p.pos]
	val, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid number %q", numStr)
	}
	return val, nil
}

func (p *safeCalcParser) parseIdentOrCall() (float64, error) {
	start := p.pos
	for p.pos < len(p.input) {
		r := rune(p.input[p.pos])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			p.pos++
			continue
		}
		break
	}
	ident := strings.ToLower(p.input[start:p.pos])
	p.skipSpaces()
	if p.pos >= len(p.input) || p.input[p.pos] != '(' {
		switch ident {
		case "pi":
			return math.Pi, nil
		case "e":
			return math.E, nil
		default:
			return 0, fmt.Errorf("unknown identifier %q", ident)
		}
	}
	p.pos++ // consume '('
	args := make([]float64, 0, 4)
	p.skipSpaces()
	if p.pos < len(p.input) && p.input[p.pos] == ')' {
		p.pos++
	} else {
		for {
			arg, err := p.parseAddSub()
			if err != nil {
				return 0, err
			}
			args = append(args, arg)
			p.skipSpaces()
			if p.pos >= len(p.input) {
				return 0, fmt.Errorf("unclosed function call %s", ident)
			}
			if p.input[p.pos] == ',' {
				p.pos++
				continue
			}
			if p.input[p.pos] == ')' {
				p.pos++
				break
			}
			return 0, fmt.Errorf("expected ',' or ')' in %s()", ident)
		}
	}
	return evalSafeCalcFunc(ident, args)
}

func evalSafeCalcFunc(name string, args []float64) (float64, error) {
	switch name {
	case "abs":
		if len(args) != 1 {
			return 0, errors.New("abs requires 1 argument")
		}
		return math.Abs(args[0]), nil
	case "sqrt":
		if len(args) != 1 || args[0] < 0 {
			return 0, errors.New("sqrt requires 1 non-negative argument")
		}
		return math.Sqrt(args[0]), nil
	case "round":
		if len(args) == 1 {
			return math.Round(args[0]), nil
		}
		if len(args) == 2 {
			f := math.Pow10(int(args[1]))
			return math.Round(args[0]*f) / f, nil
		}
		return 0, errors.New("round requires 1 or 2 arguments")
	case "floor":
		if len(args) != 1 {
			return 0, errors.New("floor requires 1 argument")
		}
		return math.Floor(args[0]), nil
	case "ceil":
		if len(args) != 1 {
			return 0, errors.New("ceil requires 1 argument")
		}
		return math.Ceil(args[0]), nil
	case "pow":
		if len(args) != 2 {
			return 0, errors.New("pow requires 2 arguments")
		}
		return math.Pow(args[0], args[1]), nil
	case "ln", "log":
		if len(args) != 1 || args[0] <= 0 {
			return 0, errors.New("log requires 1 positive argument")
		}
		return math.Log(args[0]), nil
	case "log10":
		if len(args) != 1 || args[0] <= 0 {
			return 0, errors.New("log10 requires 1 positive argument")
		}
		return math.Log10(args[0]), nil
	case "exp":
		if len(args) != 1 {
			return 0, errors.New("exp requires 1 argument")
		}
		return math.Exp(args[0]), nil
	case "min":
		if len(args) == 0 {
			return 0, errors.New("min requires at least 1 argument")
		}
		m := args[0]
		for _, v := range args[1:] {
			if v < m {
				m = v
			}
		}
		return m, nil
	case "max":
		if len(args) == 0 {
			return 0, errors.New("max requires at least 1 argument")
		}
		m := args[0]
		for _, v := range args[1:] {
			if v > m {
				m = v
			}
		}
		return m, nil
	case "sum":
		if len(args) == 0 {
			return 0, errors.New("sum requires at least 1 argument")
		}
		var total float64
		for _, v := range args {
			total += v
		}
		return total, nil
	case "avg":
		if len(args) == 0 {
			return 0, errors.New("avg requires at least 1 argument")
		}
		var total float64
		for _, v := range args {
			total += v
		}
		return total / float64(len(args)), nil
	case "pct_change":
		if len(args) != 2 || args[0] == 0 {
			return 0, errors.New("pct_change(old, new) requires 2 arguments with old != 0")
		}
		return ((args[1] - args[0]) / args[0]) * 100.0, nil
	case "compound":
		if len(args) != 3 {
			return 0, errors.New("compound(principal, rate, periods) requires 3 arguments")
		}
		return args[0] * math.Pow(1+args[1], args[2]), nil
	default:
		return 0, fmt.Errorf("unsupported function %q", name)
	}
}

// --- Tool 4: tk_regulation_lookup (vertical MCP / HTTP read-only hook) ---

func executeHostedRegulationLookup(ctx context.Context, rawArgs string) (string, error) {
	var args struct {
		Query        string `json:"query"`
		Jurisdiction string `json:"jurisdiction"`
		Limit        int    `json:"limit"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(rawArgs)), &args); err != nil {
		return "", fmt.Errorf("invalid tk_regulation_lookup arguments: %w", err)
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		return "", errors.New("query is required")
	}
	jurisdiction := strings.ToUpper(strings.TrimSpace(args.Jurisdiction))
	if jurisdiction == "" {
		jurisdiction = "CN"
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 3
	}
	if limit > 5 {
		limit = 5
	}

	hostedToolHooksMu.RLock()
	hook := hostedRegulationLookup
	hostedToolHooksMu.RUnlock()
	if hook != nil {
		return hook(ctx, query, jurisdiction, limit)
	}

	endpoint := strings.TrimSpace(os.Getenv(hostedRegulationEndpointEnv))
	if endpoint == "" {
		payload, _ := json.Marshal(map[string]any{
			"ok":           false,
			"status":       "regulation_hook_not_configured",
			"query":        query,
			"jurisdiction": jurisdiction,
			"note":         "Vertical regulation lookup endpoint is not configured on this gateway node.",
		})
		return string(payload), nil
	}

	reqBody, _ := json.Marshal(map[string]any{
		"query":        query,
		"jurisdiction": jurisdiction,
		"limit":        limit,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqBody))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if tok := strings.TrimSpace(os.Getenv(hostedRegulationAuthTokenEnv)); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := &http.Client{Timeout: hostedToolSingleExecTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("regulation hook request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("regulation hook returned HTTP %d", resp.StatusCode)
	}
	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	if err != nil {
		return "", err
	}
	return truncateHostedText(string(rawResp), hostedToolMaxOutputChars), nil
}
