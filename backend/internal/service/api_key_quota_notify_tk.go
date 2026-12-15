package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	// DefaultAPIKeyQuotaNotifyThresholdPct is the default warning threshold percentage.
	DefaultAPIKeyQuotaNotifyThresholdPct = 80

	APIKeyQuotaDimTotal   = "total"
	APIKeyQuotaDim5h      = "5h"
	APIKeyQuotaDim1d      = "1d"
	APIKeyQuotaDim7d      = "7d"
	APIKeyQuotaDimMonthly = "monthly"

	APIKeyQuotaLevelWarning   = "warning"
	APIKeyQuotaLevelExhausted = "exhausted"

	apiKeyQuotaWebhookTimeout       = 5 * time.Second
	apiKeyQuotaWebhookMaxURLLen     = 2048
	apiKeyQuotaNotifyMaxEmailLen    = 255
	apiKeyQuotaDedupLocalMaxEntries = 4096

	apiKeyQuotaWebhookProviderFeishu   = "feishu"
	apiKeyQuotaWebhookProviderWeCom    = "wecom"
	apiKeyQuotaWebhookProviderDingTalk = "dingtalk"
	apiKeyQuotaWebhookProviderGeneric  = "generic"
)

var (
	ErrInvalidQuotaNotifyEmail = infraerrors.BadRequest(
		"INVALID_QUOTA_NOTIFY_EMAIL",
		"quota_notify_email must be a valid email address",
	)
	ErrInvalidQuotaNotifyWebhookURL = infraerrors.BadRequest(
		"INVALID_QUOTA_NOTIFY_WEBHOOK_URL",
		"quota_notify_webhook_url must be a valid public HTTPS URL",
	)
	ErrInvalidQuotaNotifyThresholdPct = infraerrors.BadRequest(
		"INVALID_QUOTA_NOTIFY_THRESHOLD_PCT",
		"quota_notify_threshold_pct must be between 1 and 99",
	)
)

// APIKeyQuotaNotifyState carries the exact post-increment API key quota and
// rolling-window counters returned atomically by the billing DB transaction.
type APIKeyQuotaNotifyState struct {
	HasQuota      bool
	QuotaLimit    float64
	QuotaUsed     float64
	HasRateLimits bool
	RateLimit5h   float64
	Usage5h       float64
	Window5hStart *time.Time
	RateLimit1d   float64
	Usage1d       float64
	Window1dStart *time.Time
	RateLimit7d   float64
	Usage7d       float64
	Window7dStart *time.Time
}

// APIKeyQuotaNotifyDedupCache provides distributed SetNX deduplication across
// replicas so an API key quota alert is sent at most once per window/day.
type APIKeyQuotaNotifyDedupCache interface {
	SetNX(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

type apiKeyQuotaNotifyDedupState struct {
	mu      sync.Mutex
	entries map[string]time.Time
	remote  APIKeyQuotaNotifyDedupCache
}

func newAPIKeyQuotaNotifyDedupState(remote APIKeyQuotaNotifyDedupCache) *apiKeyQuotaNotifyDedupState {
	return &apiKeyQuotaNotifyDedupState{
		entries: make(map[string]time.Time),
		remote:  remote,
	}
}

func (d *apiKeyQuotaNotifyDedupState) seenLocally(key string, now time.Time) bool {
	if d == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	exp, ok := d.entries[key]
	if !ok {
		return false
	}
	if !now.Before(exp) {
		delete(d.entries, key)
		return false
	}
	return true
}

func (d *apiKeyQuotaNotifyDedupState) markLocal(key string, exp time.Time, now time.Time) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.entries) >= apiKeyQuotaDedupLocalMaxEntries {
		for k, v := range d.entries {
			if !now.Before(v) {
				delete(d.entries, k)
			}
		}
		if len(d.entries) >= apiKeyQuotaDedupLocalMaxEntries {
			// Still at capacity: drop oldest map slice arbitrarily to stay bounded.
			for k := range d.entries {
				delete(d.entries, k)
				if len(d.entries) < apiKeyQuotaDedupLocalMaxEntries/2 {
					break
				}
			}
		}
	}
	d.entries[key] = exp
}

// acquire returns true when this caller owns delivery for key.
func (d *apiKeyQuotaNotifyDedupState) acquire(ctx context.Context, key string, ttl time.Duration, now time.Time) bool {
	if d == nil {
		return true
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	d.mu.Lock()
	if exp, ok := d.entries[key]; ok && now.Before(exp) {
		d.mu.Unlock()
		return false
	}
	remote := d.remote
	if remote == nil {
		// No remote cache: claim atomically under the local mutex.
		if len(d.entries) >= apiKeyQuotaDedupLocalMaxEntries {
			for k, v := range d.entries {
				if !now.Before(v) {
					delete(d.entries, k)
				}
			}
		}
		d.entries[key] = now.Add(ttl)
		d.mu.Unlock()
		return true
	}
	// Reserve locally before network call to prevent same-process stampede.
	d.entries[key] = now.Add(ttl)
	d.mu.Unlock()

	acquired, err := remote.SetNX(ctx, key, ttl)
	if err != nil {
		// Fail-open on Redis error: local reservation still deduplicates within this replica.
		slog.Warn("api key quota notify remote dedup failed; using local dedup",
			"key", key, "error", err)
		return true
	}
	if !acquired {
		return false
	}
	d.markLocal(key, now.Add(ttl), now)
	return true
}

// EffectiveQuotaNotifyThresholdPct returns the configured threshold (1..99) or default 80.
func (k *APIKey) EffectiveQuotaNotifyThresholdPct() int {
	if k == nil || k.QuotaNotifyThresholdPct < 1 || k.QuotaNotifyThresholdPct > 99 {
		return DefaultAPIKeyQuotaNotifyThresholdPct
	}
	return k.QuotaNotifyThresholdPct
}

// HasQuotaNotifyChannel reports whether per-key quota notifications are enabled
// and at least one delivery target (email or webhook) is configured.
func (k *APIKey) HasQuotaNotifyChannel() bool {
	if k == nil || !k.QuotaNotifyEnabled {
		return false
	}
	return strings.TrimSpace(k.QuotaNotifyEmail) != "" || strings.TrimSpace(k.QuotaNotifyWebhookURL) != ""
}

// ValidateAPIKeyQuotaNotifyEmail validates an optional notification email address.
// Empty string is valid and clears the field.
func ValidateAPIKeyQuotaNotifyEmail(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > apiKeyQuotaNotifyMaxEmailLen || strings.ContainsAny(trimmed, "\r\n") {
		return "", ErrInvalidQuotaNotifyEmail
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr == nil || addr.Address != trimmed {
		return "", ErrInvalidQuotaNotifyEmail
	}
	at := strings.LastIndex(trimmed, "@")
	if at <= 0 || at >= len(trimmed)-1 {
		return "", ErrInvalidQuotaNotifyEmail
	}
	domain := trimmed[at+1:]
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return "", ErrInvalidQuotaNotifyEmail
	}
	return trimmed, nil
}

// ValidateAPIKeyQuotaNotifyWebhookURL validates an optional webhook URL with strict SSRF checks.
// Only public HTTPS URLs are permitted; private, loopback, link-local, CGNAT,
// cloud metadata hosts, and non-HTTPS schemes are rejected.
func ValidateAPIKeyQuotaNotifyWebhookURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > apiKeyQuotaWebhookMaxURLLen || strings.ContainsAny(trimmed, "\r\n\t ") {
		return "", ErrInvalidQuotaNotifyWebhookURL
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed == nil {
		return "", ErrInvalidQuotaNotifyWebhookURL
	}
	if !strings.EqualFold(parsed.Scheme, "https") {
		return "", ErrInvalidQuotaNotifyWebhookURL
	}
	if parsed.User != nil {
		return "", ErrInvalidQuotaNotifyWebhookURL
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(parsed.Hostname()), "."))
	if host == "" {
		return "", ErrInvalidQuotaNotifyWebhookURL
	}
	if port := parsed.Port(); port != "" {
		p, portErr := strconv.Atoi(port)
		if portErr != nil || p <= 0 || p > 65535 {
			return "", ErrInvalidQuotaNotifyWebhookURL
		}
	}
	if isBlockedAPIKeyQuotaWebhookHost(host) {
		return "", ErrInvalidQuotaNotifyWebhookURL
	}
	return trimmed, nil
}

// ValidateAPIKeyQuotaNotifyThresholdPct validates threshold percentage in [1, 99].
func ValidateAPIKeyQuotaNotifyThresholdPct(pct int) error {
	if pct < 1 || pct > 99 {
		return ErrInvalidQuotaNotifyThresholdPct
	}
	return nil
}

func isBlockedAPIKeyQuotaWebhookHost(host string) bool {
	if host == "" {
		return true
	}
	if isBlockedHostname(host) {
		return true
	}
	if strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") ||
		strings.HasSuffix(host, ".localdomain") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return isDisallowedWebhookIP(ip)
	}
	return false
}

func isDisallowedWebhookIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	return isPrivateIP(ip)
}

func newAPIKeyQuotaWebhookHTTPClient() *http.Client {
	transport := &http.Transport{
		DialContext:           safeAPIKeyQuotaWebhookDialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   apiKeyQuotaWebhookTimeout,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &http.Client{
		Timeout:   apiKeyQuotaWebhookTimeout,
		Transport: transport,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return errors.New("webhook redirects are disallowed")
		},
	}
}

func safeAPIKeyQuotaWebhookDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	cleanHost := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if isBlockedAPIKeyQuotaWebhookHost(cleanHost) {
		return nil, fmt.Errorf("webhook host %q is blocked by SSRF policy", cleanHost)
	}
	if ip := net.ParseIP(cleanHost); ip != nil {
		if isDisallowedWebhookIP(ip) {
			return nil, fmt.Errorf("webhook ip %s is blocked by SSRF policy", ip.String())
		}
		return monitorDialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, cleanHost)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("webhook host %q resolved to no addresses", cleanHost)
	}
	for _, a := range addrs {
		if isDisallowedWebhookIP(a.IP) {
			return nil, fmt.Errorf("webhook host %q resolved to blocked ip %s", cleanHost, a.IP.String())
		}
	}
	var lastErr error
	for _, a := range addrs {
		conn, dialErr := monitorDialer.DialContext(ctx, network, net.JoinHostPort(a.IP.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}

// detectAPIKeyQuotaWebhookProvider selects payload format by hostname.
func detectAPIKeyQuotaWebhookProvider(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed == nil {
		return apiKeyQuotaWebhookProviderGeneric
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(parsed.Hostname()), "."))
	switch {
	case host == "open.feishu.cn" || host == "open.larksuite.com" ||
		strings.HasSuffix(host, ".feishu.cn") || strings.HasSuffix(host, ".larksuite.com"):
		return apiKeyQuotaWebhookProviderFeishu
	case host == "qyapi.weixin.qq.com" || strings.HasSuffix(host, ".qyapi.weixin.qq.com"):
		return apiKeyQuotaWebhookProviderWeCom
	case host == "oapi.dingtalk.com" || strings.HasSuffix(host, ".dingtalk.com"):
		return apiKeyQuotaWebhookProviderDingTalk
	default:
		return apiKeyQuotaWebhookProviderGeneric
	}
}

type apiKeyQuotaNotifyEvent struct {
	APIKeyID     int64
	APIKeyName   string
	Dimension    string
	Level        string // "warning" | "exhausted"
	UsedUSD      float64
	LimitUSD     float64
	ThresholdPct int
	SiteName     string
	OccurredAt   time.Time
}

func (e apiKeyQuotaNotifyEvent) remainingUSD() float64 {
	rem := e.LimitUSD - e.UsedUSD
	if rem < 0 {
		return 0
	}
	return rem
}

func (e apiKeyQuotaNotifyEvent) usagePercent() float64 {
	if e.LimitUSD <= 0 {
		if e.Level == APIKeyQuotaLevelExhausted {
			return 100
		}
		return 0
	}
	return (e.UsedUSD / e.LimitUSD) * 100
}

func (e apiKeyQuotaNotifyEvent) displayName() string {
	if name := sanitizeClientFacingAPIKeyName(e.APIKeyName); name != "" {
		return name
	}
	return fmt.Sprintf("Key #%d", e.APIKeyID)
}

func (e apiKeyQuotaNotifyEvent) dimensionLabel() string {
	switch e.Dimension {
	case APIKeyQuotaDim5h:
		return "5小时限额 / 5h Limit"
	case APIKeyQuotaDim1d:
		return "日限额 / Daily Limit"
	case APIKeyQuotaDim7d:
		return "7天限额 / Weekly Limit"
	case APIKeyQuotaDimMonthly:
		return "月限额 / Monthly Limit"
	default:
		return "总额度 / Total Quota"
	}
}

func (e apiKeyQuotaNotifyEvent) title() string {
	site := strings.TrimSpace(e.SiteName)
	if site == "" {
		site = defaultSiteName
	}
	if e.Level == APIKeyQuotaLevelExhausted {
		return fmt.Sprintf("[%s] API Key 额度已耗尽 (100%%) / Quota Exhausted - %s", site, e.displayName())
	}
	return fmt.Sprintf("[%s] API Key 额度预警 (%d%%) / Quota Warning - %s", site, e.ThresholdPct, e.displayName())
}

func (e apiKeyQuotaNotifyEvent) summaryMarkdown() string {
	statusText := fmt.Sprintf("已达到 %d%% 预警阈值 / Reached %d%% warning threshold", e.ThresholdPct, e.ThresholdPct)
	advice := "请提前关注额度消耗并在控制台按需调整该 API Key 限额。"
	if e.Level == APIKeyQuotaLevelExhausted {
		statusText = "额度已耗尽（请求已触发 429 拦截） / Quota exhausted (requests rejected with HTTP 429)"
		advice = "请及时联系团队管理员或在控制台提高/重置该 API Key 的配额上限。"
	}
	limitDisplay := "Unlimited"
	if e.LimitUSD > 0 {
		limitDisplay = fmt.Sprintf("$%.2f", e.LimitUSD)
	}
	ts := e.OccurredAt.UTC().Format(time.RFC3339)
	return fmt.Sprintf(
		"**API Key**：%s (#%d)\n**维度 / Dimension**：%s\n**状态 / Status**：%s\n**用量 / Usage**：$%.2f / %s (%.1f%%)\n**剩余 / Remaining**：$%.2f\n**时间 / Time**：%s\n\n**建议 / Action**：%s",
		escapeFeishuText(e.displayName()),
		e.APIKeyID,
		escapeFeishuText(e.dimensionLabel()),
		escapeFeishuText(statusText),
		e.UsedUSD,
		limitDisplay,
		e.usagePercent(),
		e.remainingUSD(),
		ts,
		advice,
	)
}

func buildAPIKeyQuotaWebhookPayload(provider string, evt apiKeyQuotaNotifyEvent) map[string]any {
	title := evt.title()
	md := evt.summaryMarkdown()
	switch provider {
	case apiKeyQuotaWebhookProviderFeishu:
		template := "orange"
		if evt.Level == APIKeyQuotaLevelExhausted {
			template = "red"
		}
		return feishuCardPayload(OpsFeishuAlertConfig{}, func() time.Time { return evt.OccurredAt }, template, title, md)
	case apiKeyQuotaWebhookProviderWeCom:
		return map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]any{
				"content": fmt.Sprintf("### %s\n%s", title, md),
			},
		}
	case apiKeyQuotaWebhookProviderDingTalk:
		return map[string]any{
			"msgtype": "markdown",
			"markdown": map[string]any{
				"title": title,
				"text":  fmt.Sprintf("### %s\n\n%s", title, strings.ReplaceAll(md, "\n", "\n\n")),
			},
		}
	default:
		eventName := "api_key.quota_warning"
		if evt.Level == APIKeyQuotaLevelExhausted {
			eventName = "api_key.quota_exhausted"
		}
		return map[string]any{
			"event":             eventName,
			"level":             evt.Level,
			"api_key_id":        evt.APIKeyID,
			"api_key_name":      evt.displayName(),
			"dimension":         evt.Dimension,
			"dimension_label":   evt.dimensionLabel(),
			"used_usd":          evt.UsedUSD,
			"limit_usd":         evt.LimitUSD,
			"remaining_usd":     evt.remainingUSD(),
			"usage_percent":     evt.usagePercent(),
			"threshold_percent": evt.ThresholdPct,
			"site_name":         evt.SiteName,
			"title":             title,
			"message":           md,
			"timestamp":         evt.OccurredAt.UTC().Format(time.RFC3339),
		}
	}
}

func apiKeyQuotaDedupKeyAndTTL(apiKeyID int64, dimension, level string, limit float64, windowStart *time.Time, now time.Time) (string, time.Duration) {
	utcNow := now.UTC()
	var bucket string
	var ttl time.Duration
	switch dimension {
	case APIKeyQuotaDim5h:
		if windowStart != nil && !windowStart.IsZero() {
			bucket = windowStart.UTC().Format("20060102T1504")
		} else {
			bucket = fmt.Sprintf("%s-h%02d", utcNow.Format("2006-01-02"), (utcNow.Hour()/5)*5)
		}
		ttl = 6 * time.Hour
	case APIKeyQuotaDim1d:
		if windowStart != nil && !windowStart.IsZero() {
			bucket = windowStart.UTC().Format("2006-01-02")
		} else {
			bucket = utcNow.Format("2006-01-02")
		}
		ttl = 25 * time.Hour
	case APIKeyQuotaDim7d:
		if windowStart != nil && !windowStart.IsZero() {
			bucket = windowStart.UTC().Format("2006-01-02")
		} else {
			bucket = utcNow.Format("2006-01-02")
		}
		ttl = 8 * 24 * time.Hour
	default:
		// Scope by UTC day + configured limit so raising quota on the same day
		// allows fresh threshold alerts for the new ceiling while preventing spam.
		bucket = fmt.Sprintf("%s:l%.2f", utcNow.Format("2006-01-02"), limit)
		ttl = 25 * time.Hour
	}
	return fmt.Sprintf("tk:apikey_quota_notify:%d:%s:%s:%s", apiKeyID, dimension, level, bucket), ttl
}

// SetAPIKeyQuotaNotifyDedupCache attaches an optional distributed dedup cache (Redis).
func (s *BalanceNotifyService) SetAPIKeyQuotaNotifyDedupCache(cache APIKeyQuotaNotifyDedupCache) {
	if s == nil {
		return
	}
	s.apiKeyQuotaDedupMu.Lock()
	s.apiKeyQuotaDedup = newAPIKeyQuotaNotifyDedupState(cache)
	s.apiKeyQuotaDedupMu.Unlock()
}

// SetAPIKeyQuotaWebhookHTTPClient overrides the webhook HTTP client (primarily for tests).
func (s *BalanceNotifyService) SetAPIKeyQuotaWebhookHTTPClient(client opsFeishuHTTPDoer) {
	if s == nil {
		return
	}
	s.apiKeyQuotaWebhookClient = client
}

func (s *BalanceNotifyService) getAPIKeyQuotaDedup() *apiKeyQuotaNotifyDedupState {
	s.apiKeyQuotaDedupMu.Lock()
	defer s.apiKeyQuotaDedupMu.Unlock()
	if s.apiKeyQuotaDedup == nil {
		s.apiKeyQuotaDedup = newAPIKeyQuotaNotifyDedupState(nil)
	}
	return s.apiKeyQuotaDedup
}

func (s *BalanceNotifyService) getAPIKeyQuotaWebhookClient() opsFeishuHTTPDoer {
	if s.apiKeyQuotaWebhookClient != nil {
		return s.apiKeyQuotaWebhookClient
	}
	s.apiKeyQuotaWebhookOnce.Do(func() {
		s.apiKeyQuotaDefaultClient = newAPIKeyQuotaWebhookHTTPClient()
	})
	return s.apiKeyQuotaDefaultClient
}

func (s *BalanceNotifyService) currentNotifyTime() time.Time {
	if s != nil && s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

type apiKeyQuotaEvalDim struct {
	dimension   string
	used        float64
	limit       float64
	windowStart *time.Time
}

// CheckAPIKeyQuotaAfterUsage evaluates all configured quota/rate-limit dimensions
// on an API key after a committed charge and dispatches warning/exhausted alerts.
func (s *BalanceNotifyService) CheckAPIKeyQuotaAfterUsage(ctx context.Context, apiKey *APIKey, cost float64, state *APIKeyQuotaNotifyState) {
	if s == nil || apiKey == nil || cost <= 0 || !apiKey.HasQuotaNotifyChannel() {
		return
	}

	var dims []apiKeyQuotaEvalDim
	if state != nil {
		if state.HasQuota && state.QuotaLimit > 0 {
			dims = append(dims, apiKeyQuotaEvalDim{
				dimension: APIKeyQuotaDimTotal,
				used:      state.QuotaUsed,
				limit:     state.QuotaLimit,
			})
		}
		if state.HasRateLimits {
			if state.RateLimit5h > 0 {
				dims = append(dims, apiKeyQuotaEvalDim{
					dimension:   APIKeyQuotaDim5h,
					used:        state.Usage5h,
					limit:       state.RateLimit5h,
					windowStart: state.Window5hStart,
				})
			}
			if state.RateLimit1d > 0 {
				dims = append(dims, apiKeyQuotaEvalDim{
					dimension:   APIKeyQuotaDim1d,
					used:        state.Usage1d,
					limit:       state.RateLimit1d,
					windowStart: state.Window1dStart,
				})
			}
			if state.RateLimit7d > 0 {
				dims = append(dims, apiKeyQuotaEvalDim{
					dimension:   APIKeyQuotaDim7d,
					used:        state.Usage7d,
					limit:       state.RateLimit7d,
					windowStart: state.Window7dStart,
				})
			}
		}
	} else if apiKey.Quota > 0 {
		// Legacy fallback when transaction state is unavailable.
		dims = append(dims, apiKeyQuotaEvalDim{
			dimension: APIKeyQuotaDimTotal,
			used:      apiKey.QuotaUsed + cost,
			limit:     apiKey.Quota,
		})
	}

	if len(dims) == 0 {
		return
	}

	thresholdPct := apiKey.EffectiveQuotaNotifyThresholdPct()
	for _, dim := range dims {
		if dim.limit <= 0 {
			continue
		}
		oldUsed := dim.used - cost
		if oldUsed < 0 {
			oldUsed = 0
		}
		warnThreshold := dim.limit * float64(thresholdPct) / 100.0
		var level string
		switch {
		case oldUsed < dim.limit && dim.used >= dim.limit:
			level = APIKeyQuotaLevelExhausted
		case dim.used < dim.limit && oldUsed < warnThreshold && dim.used >= warnThreshold:
			level = APIKeyQuotaLevelWarning
		default:
			continue
		}
		s.dispatchAPIKeyQuotaNotification(ctx, apiKey, dim.dimension, level, dim.used, dim.limit, thresholdPct, dim.windowStart)
	}
}

// NotifyAPIKeyQuotaExhaustedAsync triggers a deduplicated, non-blocking 100%
// exhausted notification when a request is rejected for API key quota exhaustion.
// Fast-path L1 dedup keeps retry storms effectively zero-cost on the hot path.
func (s *BalanceNotifyService) NotifyAPIKeyQuotaExhaustedAsync(apiKey *APIKey, dimension string, used, limit float64, windowStart *time.Time) {
	if s == nil || apiKey == nil || !apiKey.HasQuotaNotifyChannel() {
		return
	}
	if dimension == "" {
		dimension = APIKeyQuotaDimTotal
	}
	now := s.currentNotifyTime()
	dedupKey, _ := apiKeyQuotaDedupKeyAndTTL(apiKey.ID, dimension, APIKeyQuotaLevelExhausted, limit, windowStart, now)
	if s.getAPIKeyQuotaDedup().seenLocally(dedupKey, now) {
		return
	}
	// Shallow copy fields needed by the async worker so caller mutations cannot race.
	keyCopy := *apiKey
	var wsCopy *time.Time
	if windowStart != nil {
		t := *windowStart
		wsCopy = &t
	}
	thresholdPct := keyCopy.EffectiveQuotaNotifyThresholdPct()
	task := func(ctx context.Context) {
		s.dispatchAPIKeyQuotaNotification(ctx, &keyCopy, dimension, APIKeyQuotaLevelExhausted, used, limit, thresholdPct, wsCopy)
	}
	if s.usageNotifications != nil {
		s.usageNotifications.submit(task)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), usageNotificationTimeout)
		defer cancel()
		task(ctx)
	}()
}

func (s *BalanceNotifyService) dispatchAPIKeyQuotaNotification(
	ctx context.Context,
	apiKey *APIKey,
	dimension string,
	level string,
	used float64,
	limit float64,
	thresholdPct int,
	windowStart *time.Time,
) {
	if s == nil || apiKey == nil || !apiKey.HasQuotaNotifyChannel() {
		return
	}
	now := s.currentNotifyTime()
	dedupKey, ttl := apiKeyQuotaDedupKeyAndTTL(apiKey.ID, dimension, level, limit, windowStart, now)
	if !s.getAPIKeyQuotaDedup().acquire(ctx, dedupKey, ttl, now) {
		return
	}

	siteName := defaultSiteName
	if s.settingRepo != nil {
		siteName = s.getSiteName(ctx)
	}
	evt := apiKeyQuotaNotifyEvent{
		APIKeyID:     apiKey.ID,
		APIKeyName:   apiKey.Name,
		Dimension:    dimension,
		Level:        level,
		UsedUSD:      used,
		LimitUSD:     limit,
		ThresholdPct: thresholdPct,
		SiteName:     siteName,
		OccurredAt:   now,
	}

	if email := strings.TrimSpace(apiKey.QuotaNotifyEmail); email != "" && s.emailService != nil {
		s.sendAPIKeyQuotaEmail(ctx, email, evt)
	}
	if webhookURL := strings.TrimSpace(apiKey.QuotaNotifyWebhookURL); webhookURL != "" {
		if err := s.sendAPIKeyQuotaWebhook(ctx, webhookURL, evt); err != nil {
			slog.Warn("failed to send api key quota webhook notification",
				"api_key_id", apiKey.ID,
				"dimension", dimension,
				"level", level,
				"provider", detectAPIKeyQuotaWebhookProvider(webhookURL),
				"error", err,
			)
		}
	}
}

func (s *BalanceNotifyService) sendAPIKeyQuotaEmail(parent context.Context, to string, evt apiKeyQuotaNotifyEvent) {
	subject := sanitizeEmailHeader(evt.title())
	body := buildAPIKeyQuotaEmailBody(evt)
	ctx, cancel := context.WithTimeout(parent, emailSendTimeout)
	defer cancel()
	if err := s.emailService.SendEmail(ctx, to, subject, body); err != nil {
		slog.Warn("failed to send api key quota email notification",
			"api_key_id", evt.APIKeyID,
			"dimension", evt.Dimension,
			"level", evt.Level,
			"error", err,
		)
	}
}

func (s *BalanceNotifyService) sendAPIKeyQuotaWebhook(parent context.Context, webhookURL string, evt apiKeyQuotaNotifyEvent) error {
	validatedURL, err := ValidateAPIKeyQuotaNotifyWebhookURL(webhookURL)
	if err != nil {
		return err
	}
	provider := detectAPIKeyQuotaWebhookProvider(validatedURL)
	payload := buildAPIKeyQuotaWebhookPayload(provider, evt)
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode webhook payload: %w", err)
	}
	ctx, cancel := context.WithTimeout(parent, apiKeyQuotaWebhookTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, validatedURL, bytes.NewReader(rawBody))
	if err != nil {
		return fmt.Errorf("create webhook request: %s", sanitizeFeishuWebhookError(err, validatedURL))
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "TokenKey-QuotaNotifier/1.0")

	resp, err := s.getAPIKeyQuotaWebhookClient().Do(req)
	if err != nil {
		return fmt.Errorf("send webhook request: %s", sanitizeFeishuWebhookError(err, validatedURL))
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s webhook returned http_status=%d", provider, resp.StatusCode)
	}
	if provider == apiKeyQuotaWebhookProviderFeishu || provider == apiKeyQuotaWebhookProviderWeCom || provider == apiKeyQuotaWebhookProviderDingTalk {
		var result struct {
			Code    int `json:"code"`
			ErrCode int `json:"errcode"`
		}
		if len(respBody) > 0 && json.Unmarshal(respBody, &result) == nil {
			if result.Code != 0 {
				return fmt.Errorf("%s webhook returned code=%d", provider, result.Code)
			}
			if result.ErrCode != 0 {
				return fmt.Errorf("%s webhook returned errcode=%d", provider, result.ErrCode)
			}
		}
	}
	return nil
}

const apiKeyQuotaEmailTemplate = `<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <style>
        body { font-family: -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif; background-color: #f5f5f5; margin: 0; padding: 20px; }
        .container { max-width: 600px; margin: 0 auto; background-color: #fff; border-radius: 8px; overflow: hidden; box-shadow: 0 2px 8px rgba(0,0,0,0.1); }
        .header { background: %s; color: white; padding: 28px; text-align: center; }
        .header h1 { margin: 0; font-size: 22px; }
        .content { padding: 32px 28px; }
        .metric { display: flex; justify-content: space-between; padding: 10px 0; border-bottom: 1px solid #eee; font-size: 14px; }
        .metric-label { color: #666; }
        .metric-value { font-weight: 600; color: #222; }
        .info { color: #555; font-size: 14px; line-height: 1.6; margin-top: 20px; text-align: center; }
        .footer { background-color: #f8f9fa; padding: 16px; text-align: center; color: #999; font-size: 12px; }
    </style>
</head>
<body>
    <div class="container">
        <div class="header"><h1>%s</h1></div>
        <div class="content">
            <p style="font-size: 17px; color: #222; text-align: center; margin-top: 0;">%s</p>
            <div class="metric"><span class="metric-label">API Key</span><span class="metric-value">%s (#%d)</span></div>
            <div class="metric"><span class="metric-label">维度 / Dimension</span><span class="metric-value">%s</span></div>
            <div class="metric"><span class="metric-label">已使用 / Used</span><span class="metric-value">$%.2f (%.1f%%)</span></div>
            <div class="metric"><span class="metric-label">限额 / Limit</span><span class="metric-value">%s</span></div>
            <div class="metric"><span class="metric-label">剩余额度 / Remaining</span><span class="metric-value">$%.2f</span></div>
            <div class="metric"><span class="metric-label">触发级别 / Alert Level</span><span class="metric-value">%s</span></div>
            <div class="info">
                <p>%s</p>
                <p>%s</p>
            </div>
        </div>
        <div class="footer"><p>此邮件由系统自动发送，请勿回复。</p></div>
    </div>
</body>
</html>`

func buildAPIKeyQuotaEmailBody(evt apiKeyQuotaNotifyEvent) string {
	headerBG := "linear-gradient(135deg, #f59e0b 0%, #d97706 100%)"
	heading := fmt.Sprintf("API Key 额度预警 (%d%%) / API Key Quota Warning", evt.ThresholdPct)
	levelText := fmt.Sprintf("预警 / Warning (%d%%)", evt.ThresholdPct)
	zhHint := "该 API Key 已达到设定的预警阈值，请提前关注消费进度并按需调整限额。"
	enHint := "This API key has reached its configured warning threshold. Please review usage or increase the quota limit in the console."
	if evt.Level == APIKeyQuotaLevelExhausted {
		headerBG = "linear-gradient(135deg, #ef4444 0%, #dc2626 100%)"
		heading = "API Key 额度已耗尽 (100%) / API Key Quota Exhausted"
		levelText = "已耗尽 / Exhausted (100%)"
		zhHint = "该 API Key 额度已耗尽，后续请求将返回 HTTP 429。请及时联系管理员或在控制台提高/重置配额。"
		enHint = "This API key's quota is exhausted and requests are now rejected with HTTP 429. Please contact your workspace/team administrator to increase or reset its quota limit."
	}
	limitStr := "无限制 / Unlimited"
	if evt.LimitUSD > 0 {
		limitStr = fmt.Sprintf("$%.2f", evt.LimitUSD)
	}
	return fmt.Sprintf(
		apiKeyQuotaEmailTemplate,
		headerBG,
		html.EscapeString(evt.SiteName),
		html.EscapeString(heading),
		html.EscapeString(evt.displayName()),
		evt.APIKeyID,
		html.EscapeString(evt.dimensionLabel()),
		evt.UsedUSD,
		evt.usagePercent(),
		limitStr,
		evt.remainingUSD(),
		html.EscapeString(levelText),
		zhHint,
		enHint,
	)
}

// notifyAPIKeyQuota sends per-API-key quota threshold notifications after usage billing.
func notifyAPIKeyQuota(ctx context.Context, p *postUsageBillingParams, deps *billingDeps, result *UsageBillingApplyResult) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("panic in notifyAPIKeyQuota", "recover", r)
		}
	}()
	if p == nil || p.Cost == nil || p.Cost.ActualCost <= 0 || p.APIKey == nil || deps == nil || deps.balanceNotifyService == nil {
		return
	}
	if !p.APIKey.HasQuotaNotifyChannel() {
		return
	}
	var state *APIKeyQuotaNotifyState
	if result != nil {
		state = result.APIKeyQuotaState
	}
	deps.balanceNotifyService.CheckAPIKeyQuotaAfterUsage(ctx, p.APIKey, p.Cost.ActualCost, state)
}

// applyAPIKeyQuotaNotifyCreate validates and populates quota notify fields on key creation.
func applyAPIKeyQuotaNotifyCreate(apiKey *APIKey, req CreateAPIKeyRequest) error {
	threshold := DefaultAPIKeyQuotaNotifyThresholdPct
	if req.QuotaNotifyThresholdPct != nil {
		if err := ValidateAPIKeyQuotaNotifyThresholdPct(*req.QuotaNotifyThresholdPct); err != nil {
			return err
		}
		threshold = *req.QuotaNotifyThresholdPct
	}
	var email, webhookURL string
	if req.QuotaNotifyEmail != nil {
		v, err := ValidateAPIKeyQuotaNotifyEmail(*req.QuotaNotifyEmail)
		if err != nil {
			return err
		}
		email = v
	}
	if req.QuotaNotifyWebhookURL != nil {
		v, err := ValidateAPIKeyQuotaNotifyWebhookURL(*req.QuotaNotifyWebhookURL)
		if err != nil {
			return err
		}
		webhookURL = v
	}
	apiKey.QuotaNotifyEnabled = req.QuotaNotifyEnabled != nil && *req.QuotaNotifyEnabled
	apiKey.QuotaNotifyEmail = email
	apiKey.QuotaNotifyWebhookURL = webhookURL
	apiKey.QuotaNotifyThresholdPct = threshold
	return nil
}

// applyAPIKeyQuotaNotifyUpdate validates and applies partial updates to quota notify fields.
func applyAPIKeyQuotaNotifyUpdate(apiKey *APIKey, req UpdateAPIKeyRequest, fields *APIKeyUpdateFields) error {
	if req.QuotaNotifyEnabled != nil {
		apiKey.QuotaNotifyEnabled = *req.QuotaNotifyEnabled
		fields.QuotaNotify = true
	}
	if req.QuotaNotifyEmail != nil {
		v, err := ValidateAPIKeyQuotaNotifyEmail(*req.QuotaNotifyEmail)
		if err != nil {
			return err
		}
		apiKey.QuotaNotifyEmail = v
		fields.QuotaNotify = true
	}
	if req.QuotaNotifyWebhookURL != nil {
		v, err := ValidateAPIKeyQuotaNotifyWebhookURL(*req.QuotaNotifyWebhookURL)
		if err != nil {
			return err
		}
		apiKey.QuotaNotifyWebhookURL = v
		fields.QuotaNotify = true
	}
	if req.QuotaNotifyThresholdPct != nil {
		if err := ValidateAPIKeyQuotaNotifyThresholdPct(*req.QuotaNotifyThresholdPct); err != nil {
			return err
		}
		apiKey.QuotaNotifyThresholdPct = *req.QuotaNotifyThresholdPct
		fields.QuotaNotify = true
	}
	return nil
}

// SetBalanceNotifyService wires BalanceNotifyService into APIKeyService so
// auth/quota rejection paths can fire non-blocking deduplicated exhaustion alerts.
func (s *APIKeyService) SetBalanceNotifyService(svc *BalanceNotifyService) {
	if s == nil {
		return
	}
	s.balanceNotifyService = svc
}

// NotifyQuotaExhaustedOnReject triggers a non-blocking, deduplicated 100%
// exhausted alert for an API key whose request was rejected due to quota exhaustion.
func (s *APIKeyService) NotifyQuotaExhaustedOnReject(apiKey *APIKey, dimension string, used, limit float64, windowStart *time.Time) {
	if s == nil || s.balanceNotifyService == nil || apiKey == nil {
		return
	}
	s.balanceNotifyService.NotifyAPIKeyQuotaExhaustedAsync(apiKey, dimension, used, limit, windowStart)
}

// SetBalanceNotifyService wires BalanceNotifyService into BillingCacheService so
// rate-limit / quota eligibility rejections trigger deduplicated 100% alerts.
func (s *BillingCacheService) SetBalanceNotifyService(svc *BalanceNotifyService) {
	if s == nil {
		return
	}
	s.balanceNotifyService = svc
}
