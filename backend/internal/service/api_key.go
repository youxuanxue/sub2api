package service

import (
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
)

// API Key status constants
const (
	StatusAPIKeyActive         = "active"
	StatusAPIKeyDisabled       = "disabled"
	StatusAPIKeyQuotaExhausted = "quota_exhausted"
	StatusAPIKeyExpired        = "expired"
)

// API Key routing mode constants (see docs/approved/universal-key-routing.md).
//   - direct:    legacy behavior — bound to a single fixed group (GroupID).
//   - universal: "Universal Key" — no fixed platform; per request the gateway
//     resolves the right backing group from the requested model +
//     inbound endpoint, spanning the owner's entitlement set.
const (
	RoutingModeDirect    = "direct"
	RoutingModeUniversal = "universal"
)

// RoutingPreference controls candidate ordering only. Eligibility, health,
// capacity and billing gates remain authoritative, and every preference has
// the normal candidate pool as fallback.
const (
	RoutingPreferenceDefault       = "default"
	RoutingPreferenceTokenseaFirst = "tokensea_first"
)

// Rate limit window durations
const (
	RateLimitWindow5h = 5 * time.Hour
	RateLimitWindow1d = 24 * time.Hour
	RateLimitWindow7d = 7 * 24 * time.Hour
)

// IsWindowExpired returns true if the window starting at windowStart has exceeded the given duration.
// A nil windowStart is treated as expired — no initialized window means any accumulated usage is stale.
func IsWindowExpired(windowStart *time.Time, duration time.Duration) bool {
	return windowStart == nil || time.Since(*windowStart) >= duration
}

type APIKey struct {
	ID      int64
	UserID  int64
	Key     string
	Name    string
	GroupID *int64
	Status  string
	// RoutingMode: "direct" (bound to GroupID) | "universal" (全能 Key, resolve
	// backing group per request). Empty string is treated as "direct".
	RoutingMode string
	// RoutingPreference controls candidate ordering only. Empty means default.
	RoutingPreference string
	IPWhitelist       []string
	IPBlacklist       []string
	// 预编译的 IP 规则，用于认证热路径避免重复 ParseIP/ParseCIDR。
	CompiledIPWhitelist *ip.CompiledIPRules `json:"-"`
	CompiledIPBlacklist *ip.CompiledIPRules `json:"-"`
	LastUsedAt          *time.Time
	LastUsedIP          *string
	CreatedAt           time.Time
	UpdatedAt           time.Time
	User                *User
	Group               *Group
	CurrentConcurrency  int

	// Quota fields
	Quota     float64    // Quota limit in USD (0 = unlimited)
	QuotaUsed float64    // Used quota amount
	ExpiresAt *time.Time // Expiration time (nil = never expires)

	// Rate limit fields
	RateLimit5h   float64    // Rate limit in USD per 5h (0 = unlimited)
	RateLimit1d   float64    // Rate limit in USD per 1d (0 = unlimited)
	RateLimit7d   float64    // Rate limit in USD per 7d (0 = unlimited)
	Usage5h       float64    // Used amount in current 5h window
	Usage1d       float64    // Used amount in current 1d window
	Usage7d       float64    // Used amount in current 7d window
	Window5hStart *time.Time // Start of current 5h window
	Window1dStart *time.Time // Start of current 1d window
	Window7dStart *time.Time // Start of current 7d window

	// Quota notification fields (TokenKey)
	QuotaNotifyEnabled      bool   // Enable 80% warning + 100% exhausted notifications
	QuotaNotifyEmail        string // Optional notification email recipient
	QuotaNotifyWebhookURL   string // Optional HTTPS webhook URL (Feishu / WeCom / DingTalk / generic)
	QuotaNotifyThresholdPct int    // Warning threshold percentage (1-99, 0 = default 80)

	// Autopilot smart routing mode (TokenKey: "" | "auto" | "auto-code" | "auto-quality" | "auto-eco")
	AutoRouteMode string

	// Per-API-key model allowlist (TokenKey: optional intersection with group allowlist)
	ModelAllowlist GroupModelAllowlist

	// Per-API-key server-side hosted tools & MCP injection config (TokenKey TKDEV-T13)
	HostedTools HostedToolsConfig
	// Per-API-key Enterprise Tool-Call DLP firewall policy (TokenKey)
	ToolDLPPolicy APIKeyToolDLPPolicy
}

func (k *APIKey) IsActive() bool {
	return k.Status == StatusActive
}

// IsUniversal reports whether this is a "Universal Key" (全能 Key) that routes
// across the owner's entitlement span per request instead of a fixed group.
func (k *APIKey) IsUniversal() bool {
	return k != nil && k.RoutingMode == RoutingModeUniversal
}

// HasRateLimits returns true if any rate limit window is configured
func (k *APIKey) HasRateLimits() bool {
	return k.RateLimit5h > 0 || k.RateLimit1d > 0 || k.RateLimit7d > 0
}

// IsExpired checks if the API key has expired
func (k *APIKey) IsExpired() bool {
	if k.ExpiresAt == nil {
		return false
	}
	return time.Now().After(*k.ExpiresAt)
}

// IsQuotaExhausted checks if the API key quota is exhausted
func (k *APIKey) IsQuotaExhausted() bool {
	if k.Quota <= 0 {
		return false // unlimited
	}
	return k.QuotaUsed >= k.Quota
}

// GetQuotaRemaining returns remaining quota (-1 for unlimited)
func (k *APIKey) GetQuotaRemaining() float64 {
	if k.Quota <= 0 {
		return -1 // unlimited
	}
	remaining := k.Quota - k.QuotaUsed
	if remaining < 0 {
		return 0
	}
	return remaining
}

// GetDaysUntilExpiry returns days until expiry (-1 for never expires)
func (k *APIKey) GetDaysUntilExpiry() int {
	if k.ExpiresAt == nil {
		return -1 // never expires
	}
	duration := time.Until(*k.ExpiresAt)
	if duration < 0 {
		return 0
	}
	return int(duration.Hours() / 24)
}

// EffectiveUsage5h returns the 5h window usage, or 0 if the window has expired.
func (k *APIKey) EffectiveUsage5h() float64 {
	if IsWindowExpired(k.Window5hStart, RateLimitWindow5h) {
		return 0
	}
	return k.Usage5h
}

// EffectiveUsage1d returns the 1d window usage, or 0 if the window has expired.
func (k *APIKey) EffectiveUsage1d() float64 {
	if IsWindowExpired(k.Window1dStart, RateLimitWindow1d) {
		return 0
	}
	return k.Usage1d
}

// EffectiveUsage7d returns the 7d window usage, or 0 if the window has expired.
func (k *APIKey) EffectiveUsage7d() float64 {
	if IsWindowExpired(k.Window7dStart, RateLimitWindow7d) {
		return 0
	}
	return k.Usage7d
}

// APIKeyListFilters holds optional filtering parameters for listing API keys.
type APIKeyListFilters struct {
	Search  string
	Status  string
	GroupID *int64 // nil=不筛选, 0=无分组, >0=指定分组
}
