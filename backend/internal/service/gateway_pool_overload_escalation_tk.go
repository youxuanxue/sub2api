package service

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"go.uber.org/zap"
)

// DefaultPoolOverloadEscalationThreshold is the number of distinct accounts in
// the same upstream supplier pool (platform/type/host) that must fail with an
// upstream overload / capacity / 5xx error within a single request before the
// remaining failover budget escalates to heterogeneous backup pools.
const DefaultPoolOverloadEscalationThreshold = 2

type poolOverloadTrackerContextKey struct{}

// PoolOverloadTracker tracks per-request upstream overload failures grouped by
// supplier pool so hybrid groups escalate across pools (e.g. openai/oauth ->
// openai/apikey or newapi, or tokensea -> independent backup supplier) instead
// of burning all failover switches inside a single degraded upstream pool.
type PoolOverloadTracker struct {
	mu                   sync.RWMutex
	threshold            int
	accountPoolByID      map[int64]string
	seenCandidatePools   map[string]struct{}
	failedAccountsByPool map[string]map[int64]struct{}
	degradedPools        map[string]struct{}
}

// NewPoolOverloadTracker creates a request-scoped supplier pool overload tracker.
func NewPoolOverloadTracker(threshold int) *PoolOverloadTracker {
	if threshold <= 0 {
		threshold = DefaultPoolOverloadEscalationThreshold
	}
	return &PoolOverloadTracker{
		threshold:            threshold,
		accountPoolByID:      make(map[int64]string, 4),
		seenCandidatePools:   make(map[string]struct{}, 3),
		failedAccountsByPool: make(map[string]map[int64]struct{}, 2),
		degradedPools:        make(map[string]struct{}, 2),
	}
}

// WithPoolOverloadTracker attaches a PoolOverloadTracker to ctx if one is not
// already present.
func WithPoolOverloadTracker(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if poolOverloadTrackerFromContext(ctx) != nil {
		return ctx
	}
	return context.WithValue(ctx, poolOverloadTrackerContextKey{}, NewPoolOverloadTracker(DefaultPoolOverloadEscalationThreshold))
}

// WithFreshPoolOverloadTracker attaches a fresh PoolOverloadTracker to ctx,
// replacing any tracker from an earlier outer-group attempt.
func WithFreshPoolOverloadTracker(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, poolOverloadTrackerContextKey{}, NewPoolOverloadTracker(DefaultPoolOverloadEscalationThreshold))
}

func poolOverloadTrackerFromContext(ctx context.Context) *PoolOverloadTracker {
	if ctx == nil {
		return nil
	}
	t, _ := ctx.Value(poolOverloadTrackerContextKey{}).(*PoolOverloadTracker)
	return t
}

// AccountSupplierPoolKey derives a credential-free supplier pool key
// ("<platform>/<type>/<upstream_host>") so accounts sharing the same upstream
// failure domain group together while heterogeneous pools or independent API
// suppliers remain distinct.
func AccountSupplierPoolKey(account *Account) string {
	if account == nil {
		return ""
	}
	platform := strings.ToLower(strings.TrimSpace(account.Platform))
	accType := strings.ToLower(strings.TrimSpace(account.Type))
	if platform == "" && accType == "" {
		return ""
	}
	host := normalizeAccountSupplierHost(account, accType)
	return platform + "/" + accType + "/" + host
}

func normalizeAccountSupplierHost(account *Account, accType string) string {
	if account == nil {
		return "official"
	}
	raw := resolveAccountRawSupplierBaseURL(account, accType)
	if raw == "" {
		return "official"
	}
	// Reject accidental secret/header paste before prepending a URL scheme.
	lowerRaw := strings.ToLower(raw)
	if strings.ContainsAny(raw, " \t\r\n") ||
		strings.HasPrefix(lowerRaw, "sk-") ||
		strings.HasPrefix(lowerRaw, "bearer ") {
		return "official"
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed == nil {
		return "official"
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if !isValidSupplierPoolHost(host) {
		return "official"
	}
	switch host {
	case "api.openai.com", "api.anthropic.com", "generativelanguage.googleapis.com":
		return "official"
	default:
		return host
	}
}

func resolveAccountRawSupplierBaseURL(account *Account, accType string) string {
	switch accType {
	case AccountTypeAPIKey, AccountTypeUpstream:
		if raw := strings.TrimSpace(account.GetCredential("base_url")); raw != "" {
			return raw
		}
		if raw := strings.TrimSpace(account.GetBaseURL()); raw != "" {
			return raw
		}
		if raw := firstDeterministicAPIBaseURL(account); raw != "" {
			return raw
		}
		return ""
	default:
		if account.IsCustomBaseURLEnabled() {
			return strings.TrimSpace(account.GetCustomBaseURL())
		}
		return ""
	}
}

func firstDeterministicAPIBaseURL(account *Account) string {
	if account == nil || account.Credentials == nil {
		return ""
	}
	rawMap, ok := account.Credentials["api_base_urls"]
	if !ok || rawMap == nil {
		return ""
	}
	switch typed := rawMap.(type) {
	case map[string]string:
		keys := make([]string, 0, len(typed))
		for k, v := range typed {
			if strings.TrimSpace(v) != "" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		if len(keys) > 0 {
			return strings.TrimSpace(typed[keys[0]])
		}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		vals := make(map[string]string, len(typed))
		for k, v := range typed {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				keys = append(keys, k)
				vals[k] = strings.TrimSpace(s)
			}
		}
		sort.Strings(keys)
		if len(keys) > 0 {
			return vals[keys[0]]
		}
	}
	return ""
}

func isValidSupplierPoolHost(host string) bool {
	if host == "" || strings.HasPrefix(host, "sk-") {
		return false
	}
	if host == "localhost" || net.ParseIP(host) != nil {
		return true
	}
	if !strings.Contains(host, ".") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return false
	}
	for _, r := range host {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '-' {
			continue
		}
		return false
	}
	return true
}

// IsPoolOverloadEscalationError reports whether failoverErr represents an
// upstream overload, rate-limit storm, gateway timeout, or 5xx failure that
// warrants cross-pool escalation after consecutive distinct-account switches.
// Single-account auth/permission errors (401/402/403/400) intentionally return
// false so isolated expired credentials do not degrade healthy peers.
func IsPoolOverloadEscalationError(failoverErr *UpstreamFailoverError) bool {
	if failoverErr == nil || !failoverErr.ShouldRetryNextAccount() {
		return false
	}
	code := failoverErr.StatusCode
	return code == http.StatusTooManyRequests ||
		code == http.StatusRequestTimeout ||
		code == 529 ||
		code >= http.StatusInternalServerError
}

// ObserveSelectedAccountPool records the selected account's supplier pool key
// on the request's PoolOverloadTracker so subsequent failover switches can
// attribute errors accurately without widening handler signatures.
func ObserveSelectedAccountPool(ctx context.Context, account *Account) {
	if account == nil || account.ID <= 0 {
		return
	}
	tracker := poolOverloadTrackerFromContext(ctx)
	if tracker == nil {
		return
	}
	key := AccountSupplierPoolKey(account)
	if key == "" {
		return
	}
	tracker.mu.Lock()
	tracker.accountPoolByID[account.ID] = key
	tracker.seenCandidatePools[key] = struct{}{}
	tracker.mu.Unlock()
}

// RecordPoolOverloadAccountSwitch observes account and records an overload
// failover switch in one step (used by OpenAIGatewayHandler inline switch loops).
func RecordPoolOverloadAccountSwitch(
	ctx context.Context,
	account *Account,
	failoverErr *UpstreamFailoverError,
	switchCount int,
) bool {
	if account == nil {
		return false
	}
	ObserveSelectedAccountPool(ctx, account)
	return RecordPoolOverloadSwitch(ctx, account.ID, account.Platform, failoverErr, switchCount)
}

// RecordPoolOverloadSwitch records an account-switch failover event and marks
// the account's supplier pool degraded once distinct failed accounts in that
// pool reach the escalation threshold.
func RecordPoolOverloadSwitch(
	ctx context.Context,
	accountID int64,
	platform string,
	failoverErr *UpstreamFailoverError,
	switchCount int,
) bool {
	if accountID <= 0 || !IsPoolOverloadEscalationError(failoverErr) {
		return false
	}
	tracker := poolOverloadTrackerFromContext(ctx)
	if tracker == nil {
		return false
	}

	var newlyDegraded bool
	var poolKey string
	var distinctFailed int

	tracker.mu.Lock()
	poolKey = tracker.accountPoolByID[accountID]
	if poolKey == "" {
		normPlatform := strings.ToLower(strings.TrimSpace(platform))
		if normPlatform != "" {
			poolKey = normPlatform + "//official"
		}
	}
	if poolKey != "" {
		tracker.seenCandidatePools[poolKey] = struct{}{}
		failedSet := tracker.failedAccountsByPool[poolKey]
		if failedSet == nil {
			failedSet = make(map[int64]struct{}, tracker.threshold)
			tracker.failedAccountsByPool[poolKey] = failedSet
		}
		failedSet[accountID] = struct{}{}
		distinctFailed = len(failedSet)
		if distinctFailed >= tracker.threshold {
			if _, already := tracker.degradedPools[poolKey]; !already {
				tracker.degradedPools[poolKey] = struct{}{}
				newlyDegraded = true
			}
		}
	}
	tracker.mu.Unlock()

	if newlyDegraded {
		logger.FromContext(ctx).Warn("gateway.failover_pool_overload_escalated",
			zap.String("pool", poolKey),
			zap.Int("distinct_failed_accounts", distinctFailed),
			zap.Int64("trigger_account_id", accountID),
			zap.Int("upstream_status", failoverErr.StatusCode),
			zap.Int("switch_count", switchCount),
		)
	}
	return newlyDegraded
}

// ShouldBypassOAuth429StormForPoolEscalation grants a single cross-pool
// failover hop past ShouldStopOpenAIOAuth429Failover when an OAuth pool has
// just transitioned to degraded AND the request's observed candidate set
// includes at least one non-degraded heterogeneous backup supplier pool.
// Pure single-pool OAuth groups still stop immediately under 429 storm rules.
func ShouldBypassOAuth429StormForPoolEscalation(ctx context.Context, newlyDegraded bool) bool {
	if !newlyDegraded {
		return false
	}
	tracker := poolOverloadTrackerFromContext(ctx)
	if tracker == nil {
		return false
	}
	tracker.mu.RLock()
	defer tracker.mu.RUnlock()
	for poolKey := range tracker.seenCandidatePools {
		if _, degraded := tracker.degradedPools[poolKey]; !degraded {
			return true
		}
	}
	return false
}

// IsAccountPoolDegraded reports whether account belongs to a supplier pool
// marked degraded during the current request.
func IsAccountPoolDegraded(ctx context.Context, account *Account) bool {
	if account == nil {
		return false
	}
	tracker := poolOverloadTrackerFromContext(ctx)
	if tracker == nil {
		return false
	}
	key := AccountSupplierPoolKey(account)
	if key == "" {
		return false
	}
	tracker.mu.RLock()
	_, degraded := tracker.degradedPools[key]
	tracker.mu.RUnlock()
	return degraded
}

func observeCandidateAccountPools(tracker *PoolOverloadTracker, candidates []*Account) bool {
	if tracker == nil {
		return false
	}
	tracker.mu.Lock()
	for _, acc := range candidates {
		if key := AccountSupplierPoolKey(acc); key != "" {
			tracker.seenCandidatePools[key] = struct{}{}
		}
	}
	hasDegraded := len(tracker.degradedPools) > 0
	tracker.mu.Unlock()
	return hasDegraded
}

func observeCandidatePathPools(tracker *PoolOverloadTracker, paths []*candidateExecutionPath) bool {
	if tracker == nil {
		return false
	}
	tracker.mu.Lock()
	for _, p := range paths {
		if p != nil && p.account != nil {
			if key := AccountSupplierPoolKey(p.account); key != "" {
				tracker.seenCandidatePools[key] = struct{}{}
			}
		}
	}
	hasDegraded := len(tracker.degradedPools) > 0
	tracker.mu.Unlock()
	return hasDegraded
}

// tkFilterCandidatesByDegradedPools records observed eligible pools and prefers
// candidates from non-degraded supplier pools during failover, with a strict
// fail-open safety valve: when all surviving candidates belong to degraded
// pool(s) (pure single-pool group), candidates are returned unchanged so
// existing retry budgets are preserved.
func tkFilterCandidatesByDegradedPools(ctx context.Context, candidates []*Account) []*Account {
	if len(candidates) == 0 {
		return candidates
	}
	tracker := poolOverloadTrackerFromContext(ctx)
	hasDegraded := observeCandidateAccountPools(tracker, candidates)
	if len(candidates) <= 1 || !hasDegraded {
		return candidates
	}
	healthy := make([]*Account, 0, len(candidates))
	filteredAny := false
	for _, acc := range candidates {
		if acc != nil && IsAccountPoolDegraded(ctx, acc) {
			filteredAny = true
			continue
		}
		healthy = append(healthy, acc)
	}
	if !filteredAny || len(healthy) == 0 {
		return candidates
	}
	return healthy
}

// tkFilterCandidatePathsByDegradedPools records observed eligible pools and
// applies cross-pool overload escalation with fail-open safety for Universal /
// CandidateRequest execution paths.
func tkFilterCandidatePathsByDegradedPools(ctx context.Context, paths []*candidateExecutionPath) []*candidateExecutionPath {
	if len(paths) == 0 {
		return paths
	}
	tracker := poolOverloadTrackerFromContext(ctx)
	hasDegraded := observeCandidatePathPools(tracker, paths)
	if len(paths) <= 1 || !hasDegraded {
		return paths
	}
	healthy := make([]*candidateExecutionPath, 0, len(paths))
	filteredAny := false
	for _, p := range paths {
		if p != nil && p.account != nil && IsAccountPoolDegraded(ctx, p.account) {
			filteredAny = true
			continue
		}
		healthy = append(healthy, p)
	}
	if !filteredAny || len(healthy) == 0 {
		return paths
	}
	return healthy
}
