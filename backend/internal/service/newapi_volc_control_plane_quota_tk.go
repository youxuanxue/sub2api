package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	newapiintegration "github.com/Wei-Shaw/sub2api/internal/integration/newapi"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httpclient"
	"github.com/Wei-Shaw/sub2api/internal/util/logredact"
	"github.com/tidwall/gjson"
)

const (
	VolcAKCredentialKey = "volc_ak"
	VolcSKCredentialKey = "volc_sk"

	newAPIQuotaSourceExtraKey = "newapi_quota_source"
	QuotaSourceOfficial       = "official"
	QuotaSourceEstimated      = "estimated"

	volcOpenAPIDefaultEndpoint      = "https://open.volcengineapi.com/"
	volcOpenAPIService              = "ark"
	volcOpenAPIRegion               = "cn-beijing"
	volcOpenAPIVersion              = "2024-01-01"
	volcActionGetAFPUsage           = "GetAFPUsage"
	volcActionGetCodingPlanUsage    = "GetCodingPlanUsage"
	volcControlPlaneHTTPTimeout     = 8 * time.Second
	volcControlPlaneMaxBodyBytes    = 256 * 1024
	volcControlPlaneProbeTTL        = 10 * time.Minute
	volcControlPlaneFreshTTL        = 30 * time.Minute
	volcControlPlaneErrorBackoffTTL = 1 * time.Minute
)

var (
	defaultVolcOpenAPIClientOnce sync.Once
	defaultVolcOpenAPIClient     *http.Client
)

func getDefaultVolcOpenAPIClient() *http.Client {
	defaultVolcOpenAPIClientOnce.Do(func() {
		defaultVolcOpenAPIClient = httpclient.NewPublicClient(volcControlPlaneHTTPTimeout)
	})
	return defaultVolcOpenAPIClient
}

type volcProbeThrottleEntry struct {
	timestamp time.Time
	failed    bool
}

type volcParsedWindow struct {
	Utilization float64 // 0..1
	ResetAt     *time.Time
}

type volcControlPlaneQuotaSnapshot struct {
	FiveHour *volcParsedWindow
	SevenDay *volcParsedWindow
	Monthly  *volcParsedWindow
	Action   string
}

func (s *volcControlPlaneQuotaSnapshot) hasAnyWindow() bool {
	return s != nil && (s.FiveHour != nil || s.SevenDay != nil || s.Monthly != nil)
}

func newAPIAccountRawBaseURL(account *Account) string {
	if account == nil {
		return ""
	}
	if base := strings.TrimSpace(account.GetBaseURL()); base != "" {
		return base
	}
	if base := strings.TrimSpace(account.GetOpenAIBaseURL()); base != "" {
		return base
	}
	return strings.TrimSpace(account.GetCredential("base_url"))
}

// isNewAPIVolcTokenPlanAccount reports whether account is a Volcengine Ark
// Token Plan / Agent Plan / Coding Plan NewAPI account (via base_url or
// explicit volc_ak + volc_sk control-plane credentials).
func isNewAPIVolcTokenPlanAccount(account *Account) bool {
	if account == nil || account.Platform != PlatformNewAPI {
		return false
	}
	if isNewAPIVolcEngineAgentPlanAccount(account) {
		return true
	}
	if _, _, hasAKSK := getVolcControlPlaneCredentials(account); hasAKSK {
		return true
	}
	raw := strings.ToLower(strings.TrimRight(newAPIAccountRawBaseURL(account), "/"))
	if raw == "" {
		return false
	}
	if raw == newapiintegration.VolcEngineAgentPlanBaseKey || raw == newapiintegration.VolcEngineCodingPlanBaseKey {
		return true
	}
	if account.ChannelType == newapiconstant.ChannelTypeVolcEngine || account.ChannelType == 0 {
		normalized := newapiintegration.NormalizeArkChannelBaseURL(newapiconstant.ChannelTypeVolcEngine, raw)
		if normalized == newapiintegration.VolcEngineAgentPlanBaseURL || normalized == newapiintegration.VolcEngineCodingPlanBaseKey {
			return true
		}
	}
	return strings.Contains(raw, ".volces.com/api/plan") ||
		strings.Contains(raw, ".volces.com/api/coding") ||
		strings.HasPrefix(raw, "https://volces.com/api/plan") ||
		strings.HasPrefix(raw, "https://volces.com/api/coding")
}

func getVolcControlPlaneCredentials(account *Account) (ak, sk string, ok bool) {
	if account == nil || account.Credentials == nil {
		return "", "", false
	}
	ak = strings.TrimSpace(account.GetCredential(VolcAKCredentialKey))
	sk = strings.TrimSpace(account.GetCredential(VolcSKCredentialKey))
	if ak == "" || sk == "" || isBlankOrMaskedSensitiveCredential(sk) {
		return "", "", false
	}
	return ak, sk, true
}

// signVolcengineOpenAPIV4Request signs req in-place using Volcengine OpenAPI V4
// HMAC-SHA256 signature specification (X-Date, X-Content-Sha256, CredentialScope
// YYYYMMDD/<region>/<service>/request).
func signVolcengineOpenAPIV4Request(req *http.Request, body []byte, ak, sk, region, service string, now time.Time) {
	if req == nil || req.URL == nil {
		return
	}
	xDate := now.UTC().Format("20060102T150405Z")
	shortDate := xDate[:8]

	bodySum := sha256.Sum256(body)
	payloadHash := hex.EncodeToString(bodySum[:])

	host := req.URL.Host
	if req.Host != "" {
		host = req.Host
	} else {
		req.Host = host
	}
	contentType := req.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/json; charset=utf-8"
		req.Header.Set("Content-Type", contentType)
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/json")
	}
	req.Header.Set("X-Date", xDate)
	req.Header.Set("X-Content-Sha256", payloadHash)

	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalQuery := volcCanonicalQueryString(req.URL.Query())
	signedHeaders := "content-type;host;x-content-sha256;x-date"
	canonicalHeaders := "content-type:" + strings.TrimSpace(contentType) + "\n" +
		"host:" + strings.TrimSpace(host) + "\n" +
		"x-content-sha256:" + payloadHash + "\n" +
		"x-date:" + xDate + "\n"

	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	creqSum := sha256.Sum256([]byte(canonicalRequest))
	credentialScope := shortDate + "/" + region + "/" + service + "/request"
	stringToSign := strings.Join([]string{
		"HMAC-SHA256",
		xDate,
		credentialScope,
		hex.EncodeToString(creqSum[:]),
	}, "\n")

	kDate := volcHMACSHA256([]byte(sk), shortDate)
	kRegion := volcHMACSHA256(kDate, region)
	kService := volcHMACSHA256(kRegion, service)
	kSigning := volcHMACSHA256(kService, "request")
	signature := hex.EncodeToString(volcHMACSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf(
		"HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		ak,
		credentialScope,
		signedHeaders,
		signature,
	)
	req.Header.Set("Authorization", authHeader)
}

func volcHMACSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}

func volcCanonicalQueryString(values url.Values) string {
	if len(values) == 0 {
		return ""
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		ek := volcRFC3986Escape(k)
		vs := append([]string(nil), values[k]...)
		sort.Strings(vs)
		for _, v := range vs {
			pairs = append(pairs, ek+"="+volcRFC3986Escape(v))
		}
	}
	return strings.Join(pairs, "&")
}

func volcRFC3986Escape(s string) string {
	escaped := url.QueryEscape(s)
	return strings.ReplaceAll(escaped, "+", "%20")
}

type volcOpenAPIActionError struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *volcOpenAPIActionError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("volcengine openapi HTTP %d (%s): %s", e.StatusCode, e.Code, e.Message)
	}
	return fmt.Sprintf("volcengine openapi HTTP %d: %s", e.StatusCode, e.Message)
}

func (e *volcOpenAPIActionError) isAuthFailure() bool {
	if e == nil {
		return false
	}
	if e.StatusCode == http.StatusUnauthorized || e.StatusCode == http.StatusForbidden {
		return true
	}
	code := strings.ToLower(e.Code)
	return strings.Contains(code, "signature") ||
		strings.Contains(code, "accesskey") ||
		strings.Contains(code, "credential") ||
		strings.Contains(code, "auth")
}

func (s *AccountUsageService) volcHTTPClient() *http.Client {
	if s != nil && s.volcOpenAPIClient != nil {
		return s.volcOpenAPIClient
	}
	return getDefaultVolcOpenAPIClient()
}

func (s *AccountUsageService) volcEndpointURL() string {
	if s != nil && strings.TrimSpace(s.volcOpenAPIEndpoint) != "" {
		return strings.TrimSpace(s.volcOpenAPIEndpoint)
	}
	return volcOpenAPIDefaultEndpoint
}

func (s *AccountUsageService) fetchVolcControlPlaneQuota(ctx context.Context, ak, sk string, now time.Time) (*volcControlPlaneQuotaSnapshot, error) {
	snap, err := s.callVolcControlPlaneAction(ctx, volcActionGetAFPUsage, ak, sk, now)
	if err == nil && snap.hasAnyWindow() {
		return snap, nil
	}
	var actionErr *volcOpenAPIActionError
	if errors.As(err, &actionErr) && actionErr.isAuthFailure() {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	fallbackSnap, fallbackErr := s.callVolcControlPlaneAction(ctx, volcActionGetCodingPlanUsage, ak, sk, now)
	if fallbackErr == nil && fallbackSnap.hasAnyWindow() {
		return fallbackSnap, nil
	}
	if err != nil {
		return nil, err
	}
	if fallbackErr != nil {
		return nil, fallbackErr
	}
	return nil, errors.New("volcengine control-plane usage response contained no recognized windows")
}

func (s *AccountUsageService) callVolcControlPlaneAction(ctx context.Context, action, ak, sk string, now time.Time) (*volcControlPlaneQuotaSnapshot, error) {
	baseEndpoint := s.volcEndpointURL()
	parsedURL, err := url.Parse(baseEndpoint)
	if err != nil {
		return nil, fmt.Errorf("parse volcengine endpoint: %w", err)
	}
	if parsedURL.Path == "" {
		parsedURL.Path = "/"
	}
	q := parsedURL.Query()
	q.Set("Action", action)
	q.Set("Version", volcOpenAPIVersion)
	q.Set("Region", volcOpenAPIRegion)
	parsedURL.RawQuery = q.Encode()

	body := []byte("{}")
	callCtx, cancel := context.WithTimeout(ctx, volcControlPlaneHTTPTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(callCtx, http.MethodPost, parsedURL.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build volcengine request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Accept", "application/json")
	signVolcengineOpenAPIV4Request(req, body, ak, sk, volcOpenAPIRegion, volcOpenAPIService, now)

	resp, err := s.volcHTTPClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("request %s: %w", action, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, volcControlPlaneMaxBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("read %s body: %w", action, err)
	}

	errNode := gjson.GetBytes(respBytes, "ResponseMetadata.Error")
	if errNode.Exists() && errNode.Type == gjson.JSON {
		code := strings.TrimSpace(errNode.Get("Code").String())
		msg := strings.TrimSpace(errNode.Get("Message").String())
		if code != "" || msg != "" {
			return nil, &volcOpenAPIActionError{
				StatusCode: resp.StatusCode,
				Code:       code,
				Message:    truncateVolcDiagnostic(msg),
			}
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &volcOpenAPIActionError{
			StatusCode: resp.StatusCode,
			Message:    truncateVolcDiagnostic(strings.TrimSpace(string(respBytes))),
		}
	}

	snap, parseErr := parseVolcControlPlaneUsageJSON(respBytes, now)
	if parseErr != nil {
		return nil, parseErr
	}
	snap.Action = action
	return snap, nil
}

func truncateVolcDiagnostic(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 200 {
		return s[:200] + "..."
	}
	return s
}

func sanitizeVolcControlPlaneError(err error, ak, sk string) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if sk != "" {
		msg = strings.ReplaceAll(msg, sk, "[REDACTED]")
	}
	if ak != "" && len(ak) > 6 {
		msg = strings.ReplaceAll(msg, ak, ak[:4]+"***")
	} else if ak != "" {
		msg = strings.ReplaceAll(msg, ak, "[REDACTED]")
	}
	return truncateVolcDiagnostic(logredact.RedactText(msg, VolcSKCredentialKey, VolcAKCredentialKey))
}

// parseVolcControlPlaneUsageJSON resiliently extracts 5h, 7d/weekly, and monthly
// quota windows from Volcengine GetAFPUsage / GetCodingPlanUsage JSON responses.
func parseVolcControlPlaneUsageJSON(body []byte, now time.Time) (*volcControlPlaneQuotaSnapshot, error) {
	if !gjson.ValidBytes(body) {
		return nil, errors.New("invalid json in volcengine control-plane response")
	}
	root := gjson.ParseBytes(body)
	target := root.Get("Result")
	if !target.Exists() || target.Type == gjson.Null {
		if d := root.Get("data"); d.Exists() && d.Type != gjson.Null {
			target = d
		} else if d := root.Get("Data"); d.Exists() && d.Type != gjson.Null {
			target = d
		} else {
			target = root
		}
	}

	snap := &volcControlPlaneQuotaSnapshot{}
	volcCollectWindowsFromNode(target, snap, now, 0)
	if !snap.hasAnyWindow() {
		return nil, errors.New("no recognized 5h/7d/monthly quota windows in volcengine response")
	}
	return snap, nil
}

func volcCollectWindowsFromNode(node gjson.Result, snap *volcControlPlaneQuotaSnapshot, now time.Time, depth int) {
	if depth > 5 || !node.Exists() {
		return
	}
	if node.IsArray() {
		node.ForEach(func(_, item gjson.Result) bool {
			if item.IsObject() {
				if winName := volcClassifyWindowFromItem(item); winName != "" {
					if parsed, ok := volcParseSingleWindowObject(item, now); ok {
						snap.assignWindow(winName, parsed)
						return true
					}
				}
				volcCollectWindowsFromNode(item, snap, now, depth+1)
			}
			return true
		})
		return
	}
	if !node.IsObject() {
		return
	}

	// Check if this object itself carries an explicit window discriminator.
	if winName := volcClassifyWindowFromItem(node); winName != "" {
		if parsed, ok := volcParseSingleWindowObject(node, now); ok {
			snap.assignWindow(winName, parsed)
		}
	}

	// Check flat prefix fields (e.g. FiveHourUsed / FiveHourLimit / FiveHourUtilization).
	volcTryParseFlatPrefixedWindows(node, snap, now)

	// Traverse named child objects & arrays.
	node.ForEach(func(k, v gjson.Result) bool {
		key := strings.TrimSpace(k.String())
		if winName := volcClassifyWindowKey(key); winName != "" && v.IsObject() {
			if parsed, ok := volcParseSingleWindowObject(v, now); ok {
				snap.assignWindow(winName, parsed)
				return true
			}
		}
		if v.IsObject() || v.IsArray() {
			volcCollectWindowsFromNode(v, snap, now, depth+1)
		}
		return true
	})
}

func (s *volcControlPlaneQuotaSnapshot) assignWindow(win string, parsed *volcParsedWindow) {
	if s == nil || parsed == nil {
		return
	}
	switch win {
	case "5h":
		if s.FiveHour == nil || parsed.Utilization > s.FiveHour.Utilization {
			s.FiveHour = parsed
		}
	case "7d":
		if s.SevenDay == nil || parsed.Utilization > s.SevenDay.Utilization {
			s.SevenDay = parsed
		}
	case "monthly":
		if s.Monthly == nil || parsed.Utilization > s.Monthly.Utilization {
			s.Monthly = parsed
		}
	}
}

func volcClassifyWindowFromItem(item gjson.Result) string {
	for _, field := range []string{
		"Window", "window", "Period", "period", "Cycle", "cycle",
		"Interval", "interval", "WindowType", "window_type",
		"QuotaWindow", "quota_window", "Duration", "duration",
		"Unit", "unit", "Type", "type", "Name", "name",
	} {
		val := item.Get(field)
		if !val.Exists() {
			continue
		}
		if val.Type == gjson.Number {
			switch val.Int() {
			case 18000, 300:
				return "5h"
			case 604800, 10080:
				return "7d"
			case 2592000, 43200:
				return "monthly"
			}
			continue
		}
		if w := volcClassifyWindowKey(val.String()); w != "" {
			return w
		}
	}
	return ""
}

func volcClassifyWindowKey(raw string) string {
	k := strings.ToLower(strings.TrimSpace(raw))
	if k == "" {
		return ""
	}
	k = strings.NewReplacer("-", "_", " ", "_").Replace(k)
	switch k {
	case "5h", "five_hour", "five_hours", "5_hour", "5_hours", "window_5h", "limit_5h", "interval_5h", "current_interval", "300m", "18000s":
		return "5h"
	case "7d", "seven_day", "seven_days", "7_day", "7_days", "weekly", "week", "1w", "1_week", "window_7d", "window_weekly", "limit_7d", "604800s":
		return "7d"
	case "monthly", "month", "1mo", "1m", "1_month", "30d", "30_day", "30_days", "thirty_day", "window_monthly", "window_30d", "limit_month", "limit_monthly":
		return "monthly"
	}
	if strings.Contains(k, "5h") || strings.Contains(k, "five_hour") || strings.Contains(k, "5_hour") {
		return "5h"
	}
	if strings.Contains(k, "7d") || strings.Contains(k, "seven_day") || strings.Contains(k, "7_day") || strings.Contains(k, "weekly") {
		return "7d"
	}
	if strings.Contains(k, "month") || strings.Contains(k, "30d") || strings.Contains(k, "30_day") || strings.Contains(k, "1mo") {
		return "monthly"
	}
	return ""
}

func volcParseSingleWindowObject(obj gjson.Result, now time.Time) (*volcParsedWindow, bool) {
	if !obj.IsObject() {
		return nil, false
	}
	util, hasUtil := volcExtractUtilization01(obj)
	resetAt := volcExtractResetTime(obj, now)
	if !hasUtil {
		return nil, false
	}
	return &volcParsedWindow{
		Utilization: clampVolcUtilization01(util),
		ResetAt:     resetAt,
	}, true
}

func volcTryParseFlatPrefixedWindows(obj gjson.Result, snap *volcControlPlaneQuotaSnapshot, now time.Time) {
	specs := []struct {
		win      string
		prefixes []string
	}{
		{win: "5h", prefixes: []string{"FiveHour", "five_hour", "5h", "Window5h", "window_5h"}},
		{win: "7d", prefixes: []string{"SevenDay", "seven_day", "7d", "Weekly", "weekly", "Window7d", "window_7d"}},
		{win: "monthly", prefixes: []string{"Monthly", "monthly", "Month", "month", "WindowMonthly", "window_monthly"}},
	}
	for _, spec := range specs {
		for _, p := range spec.prefixes {
			util, ok := volcExtractPrefixedUtilization01(obj, p)
			if !ok {
				continue
			}
			resetAt := volcExtractPrefixedResetTime(obj, p, now)
			snap.assignWindow(spec.win, &volcParsedWindow{
				Utilization: clampVolcUtilization01(util),
				ResetAt:     resetAt,
			})
			break
		}
	}
}

func volcExtractPrefixedUtilization01(obj gjson.Result, prefix string) (float64, bool) {
	sep := ""
	if strings.Contains(prefix, "_") || prefix == strings.ToLower(prefix) {
		sep = "_"
	}
	getNum := func(suffixes ...string) (float64, bool) {
		for _, suf := range suffixes {
			key := prefix + sep + suf
			if sep == "" {
				key = prefix + suf
			}
			if v, ok := volcParseJSONFloat(obj.Get(key)); ok {
				return v, true
			}
		}
		return 0, false
	}

	used, hasUsed := getNum("Used", "used", "UsedTokens", "used_tokens", "Consumed", "consumed")
	limit, hasLimit := getNum("Limit", "limit", "Total", "total", "Quota", "quota", "TotalTokens", "total_tokens")
	if hasUsed && hasLimit && limit > 0 && used >= 0 {
		return used / limit, true
	}
	rem, hasRem := getNum("Remaining", "remaining", "Remain", "remain", "RemainingTokens", "remaining_tokens")
	if hasRem && hasLimit && limit > 0 && rem >= 0 && rem <= limit {
		return (limit - rem) / limit, true
	}
	if pct, ok := getNum("UsedPercent", "used_percent", "Percent", "percent", "Percentage", "percentage"); ok && pct >= 0 {
		return pct / 100.0, true
	}
	if ratio, ok := getNum("UsedRatio", "used_ratio", "Ratio", "ratio"); ok && ratio >= 0 {
		return ratio, true
	}
	if util, ok := getNum("Utilization", "utilization"); ok && util >= 0 {
		if util > 1.0 {
			return util / 100.0, true
		}
		return util, true
	}
	return 0, false
}

func volcExtractPrefixedResetTime(obj gjson.Result, prefix string, now time.Time) *time.Time {
	sep := ""
	if strings.Contains(prefix, "_") || prefix == strings.ToLower(prefix) {
		sep = "_"
	}
	for _, suf := range []string{"ResetAt", "reset_at", "ResetsAt", "resets_at", "ResetTime", "reset_time", "EndTime", "end_time"} {
		key := prefix + sep + suf
		if sep == "" {
			key = prefix + suf
		}
		if t := volcParseFlexibleTime(obj.Get(key), now); t != nil {
			return t
		}
	}
	return nil
}

func volcExtractUtilization01(obj gjson.Result) (float64, bool) {
	getNum := func(keys ...string) (float64, bool) {
		for _, k := range keys {
			if v, ok := volcParseJSONFloat(obj.Get(k)); ok {
				return v, true
			}
		}
		return 0, false
	}

	limit, hasLimit := getNum(
		"Limit", "limit", "Total", "total", "Quota", "quota", "Cap", "cap", "Max", "max",
		"LimitTokens", "limit_tokens", "TotalTokens", "total_tokens", "TokenLimit", "token_limit",
		"TotalQuota", "total_quota",
	)
	used, hasUsed := getNum(
		"Used", "used", "Consumed", "consumed", "Usage", "usage", "Current", "current",
		"UsedTokens", "used_tokens", "ConsumedTokens", "consumed_tokens", "TokenUsed", "token_used",
		"UsedQuota", "used_quota",
	)
	if hasUsed && hasLimit && limit > 0 && used >= 0 {
		return used / limit, true
	}

	rem, hasRem := getNum(
		"Remaining", "remaining", "Remain", "remain",
		"RemainingTokens", "remaining_tokens", "RemainTokens", "remain_tokens",
		"RemainingQuota", "remaining_quota",
	)
	if hasRem && hasLimit && limit > 0 && rem >= 0 && rem <= limit {
		return (limit - rem) / limit, true
	}

	if pct, ok := getNum(
		"UsedPercent", "used_percent", "UsagePercent", "usage_percent",
		"Percentage", "percentage", "Percent", "percent",
	); ok && pct >= 0 {
		return pct / 100.0, true
	}

	if remPct, ok := getNum(
		"RemainingPercent", "remaining_percent", "RemainPercent", "remain_percent",
	); ok && remPct >= 0 && remPct <= 100 {
		return (100.0 - remPct) / 100.0, true
	}

	if ratio, ok := getNum("UsedRatio", "used_ratio", "UsageRatio", "usage_ratio", "Ratio", "ratio"); ok && ratio >= 0 {
		if ratio > 1.0 && ratio <= 100.0 {
			return ratio / 100.0, true
		}
		return ratio, true
	}

	if util, ok := getNum("Utilization", "utilization"); ok && util >= 0 {
		if util > 1.0 {
			return util / 100.0, true
		}
		return util, true
	}

	return 0, false
}

func volcExtractResetTime(obj gjson.Result, now time.Time) *time.Time {
	for _, k := range []string{
		"ResetAt", "reset_at", "ResetsAt", "resets_at",
		"ResetTime", "reset_time", "NextResetTime", "next_reset_time",
		"EndTime", "end_time", "WindowEnd", "window_end",
		"ExpireTime", "expire_time", "ExpiresAt", "expires_at",
	} {
		if t := volcParseFlexibleTime(obj.Get(k), now); t != nil {
			return t
		}
	}
	return nil
}

func volcParseJSONFloat(res gjson.Result) (float64, bool) {
	if !res.Exists() || res.Type == gjson.Null {
		return 0, false
	}
	switch res.Type {
	case gjson.Number:
		f := res.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	case gjson.String:
		s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(res.String()), "%"))
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func volcParseFlexibleTime(res gjson.Result, _ time.Time) *time.Time {
	if !res.Exists() || res.Type == gjson.Null {
		return nil
	}
	parseEpoch := func(n int64) *time.Time {
		if n <= 0 {
			return nil
		}
		var t time.Time
		if n >= 1_000_000_000_000 {
			t = time.UnixMilli(n).UTC()
		} else {
			t = time.Unix(n, 0).UTC()
		}
		return &t
	}
	if res.Type == gjson.Number {
		return parseEpoch(res.Int())
	}
	if res.Type != gjson.String {
		return nil
	}
	raw := strings.TrimSpace(res.String())
	if raw == "" {
		return nil
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return parseEpoch(n)
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05 -0700 MST",
		"2006-01-02 15:04:05 -0700",
		"2006-01-02T15:04:05",
	} {
		if t, err := time.Parse(layout, raw); err == nil {
			utc := t.UTC()
			return &utc
		}
	}
	// Bare "YYYY-MM-DD HH:MM:SS" from Volcengine CN control-plane is CST (UTC+8).
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", raw, time.FixedZone("CST", 8*3600)); err == nil {
		utc := t.UTC()
		return &utc
	}
	return nil
}

func clampVolcUtilization01(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func (s *AccountUsageService) shouldProbeVolcControlPlane(account *Account, now time.Time, force bool) bool {
	if account == nil || !isNewAPIVolcTokenPlanAccount(account) {
		return false
	}
	if _, _, ok := getVolcControlPlaneCredentials(account); !ok {
		return false
	}
	if !force {
		if hasFreshVolcOfficialExtraSnapshot(account, now, volcControlPlaneProbeTTL) {
			return false
		}
		if s != nil && s.cache != nil && account.ID > 0 {
			if raw, ok := s.cache.volcProbeCache.Load(account.ID); ok {
				if entry, ok := raw.(volcProbeThrottleEntry); ok {
					ttl := volcControlPlaneProbeTTL
					if entry.failed {
						ttl = volcControlPlaneErrorBackoffTTL
					}
					if now.Sub(entry.timestamp) < ttl {
						return false
					}
				}
			}
		}
	}
	return true
}

func hasFreshVolcOfficialExtraSnapshot(account *Account, now time.Time, maxAge time.Duration) bool {
	if account == nil || account.Extra == nil {
		return false
	}
	src, _ := account.Extra[newAPIQuotaSourceExtraKey].(string)
	if src != QuotaSourceOfficial {
		return false
	}
	for _, sampledKey := range []string{
		newAPIFiveHourSampledExtraKey,
		newAPISevenDaySampledExtraKey,
		newAPIMonthlySampledExtraKey,
	} {
		if ts := parseExtraSampledAt(account.Extra[sampledKey]); ts != nil {
			if age := now.Sub(*ts); age >= 0 && age < maxAge {
				return true
			}
		}
	}
	return false
}

// maybeRefreshVolcControlPlaneQuota executes Track A (Volcengine OpenAPI V4)
// with a 10-minute throttle and strict FAIL-OPEN semantics: any invalid AK/SK,
// network timeout, or upstream schema mismatch logs a redacted warning without
// marking the account error/unschedulable, allowing Track B estimation to take over.
func (s *AccountUsageService) maybeRefreshVolcControlPlaneQuota(ctx context.Context, account *Account, now time.Time, force bool) {
	if s == nil || account == nil || !s.shouldProbeVolcControlPlane(account, now, force) {
		return
	}
	ak, sk, ok := getVolcControlPlaneCredentials(account)
	if !ok {
		return
	}

	runProbe := func() (*volcControlPlaneQuotaSnapshot, error) {
		if !force && s.cache != nil && account.ID > 0 {
			if raw, hit := s.cache.volcProbeCache.Load(account.ID); hit {
				if entry, valid := raw.(volcProbeThrottleEntry); valid {
					ttl := volcControlPlaneProbeTTL
					if entry.failed {
						ttl = volcControlPlaneErrorBackoffTTL
					}
					if time.Since(entry.timestamp) < ttl {
						return nil, nil
					}
				}
			}
		}
		probeNow := time.Now().UTC()
		snap, err := s.fetchVolcControlPlaneQuota(ctx, ak, sk, probeNow)
		if s.cache != nil && account.ID > 0 {
			s.cache.volcProbeCache.Store(account.ID, volcProbeThrottleEntry{
				timestamp: probeNow,
				failed:    err != nil,
			})
		}
		return snap, err
	}

	var (
		snap *volcControlPlaneQuotaSnapshot
		err  error
	)
	if s.cache != nil && account.ID > 0 {
		flightKey := "volc-cp-quota:" + strconv.FormatInt(account.ID, 10)
		val, flightErr, _ := s.cache.volcFlight.Do(flightKey, func() (any, error) {
			return runProbe()
		})
		snap, _ = val.(*volcControlPlaneQuotaSnapshot)
		err = flightErr
	} else {
		snap, err = runProbe()
	}

	if err != nil {
		slog.Warn("volc_control_plane_quota_probe_failed",
			"account_id", account.ID,
			"error", sanitizeVolcControlPlaneError(err, ak, sk),
		)
		return
	}
	if snap == nil || !snap.hasAnyWindow() {
		return
	}

	updates := buildVolcControlPlaneExtraUpdates(account, snap, now)
	if s.accountRepo != nil && account.ID > 0 {
		if persistErr := s.accountRepo.UpdateExtra(ctx, account.ID, updates); persistErr != nil {
			slog.Warn("volc_control_plane_quota_persist_failed",
				"account_id", account.ID,
				"error", persistErr,
			)
		}
	}
	applyExtraUpdatesInMemory(account, updates)
}

func buildVolcControlPlaneExtraUpdates(account *Account, snap *volcControlPlaneQuotaSnapshot, now time.Time) map[string]any {
	sampled := now.UTC().Format(time.RFC3339Nano)
	updates := map[string]any{
		newAPIQuotaSourceExtraKey:         QuotaSourceOfficial,
		newAPIUsageWindowObservedExtraKey: 1.0,
	}

	hasWindowLock := account != nil && account.Extra != nil && parseExtraFloat64(account.Extra[NewAPIAccountWindowLockExtraKey]) > 0
	isActive429Key := func(utilKey, resetKey string) bool {
		if !hasWindowLock {
			return false
		}
		u := parseExtraFloat64(account.Extra[utilKey])
		r := parseExtraFloat64(account.Extra[resetKey])
		return u >= 0.999 && r > 0 && time.Unix(int64(r), 0).After(now)
	}

	anyExhausted := false
	writeWin := func(w *volcParsedWindow, utilKey, resetKey, sampledKey string) {
		if w == nil {
			if isActive429Key(utilKey, resetKey) {
				anyExhausted = true
				return
			}
			updates[utilKey] = nil
			updates[resetKey] = nil
			updates[sampledKey] = nil
			return
		}
		updates[utilKey] = w.Utilization
		updates[sampledKey] = sampled
		if w.ResetAt != nil && w.ResetAt.After(now) {
			updates[resetKey] = float64(w.ResetAt.UTC().Unix())
			if w.Utilization >= 0.999 {
				anyExhausted = true
			}
		} else {
			updates[resetKey] = nil
		}
	}

	writeWin(snap.FiveHour, newAPIFiveHourUtilExtraKey, newAPIFiveHourResetExtraKey, newAPIFiveHourSampledExtraKey)
	writeWin(snap.SevenDay, newAPISevenDayUtilExtraKey, newAPISevenDayResetExtraKey, newAPISevenDaySampledExtraKey)
	writeWin(snap.Monthly, newAPIMonthlyUtilExtraKey, newAPIMonthlyResetExtraKey, newAPIMonthlySampledExtraKey)
	if snap.SevenDay != nil {
		// Clear legacy weekly keys when canonical 7d official keys are written so
		// applyNewAPIUsageWindowSnapshot renders one unambiguous 7d window.
		updates[newAPIWeeklyUtilExtraKey] = nil
		updates[newAPIWeeklyResetExtraKey] = nil
		updates[newAPIWeeklySampledExtraKey] = nil
	}

	if anyExhausted {
		updates[NewAPIAccountWindowLockExtraKey] = 1.0
	} else {
		updates[NewAPIAccountWindowLockExtraKey] = nil
	}
	return updates
}

func applyExtraUpdatesInMemory(account *Account, updates map[string]any) {
	if account == nil || len(updates) == 0 {
		return
	}
	if account.Extra == nil {
		account.Extra = make(map[string]any, len(updates))
	}
	for k, v := range updates {
		if v == nil {
			delete(account.Extra, k)
		} else {
			account.Extra[k] = v
		}
	}
}
