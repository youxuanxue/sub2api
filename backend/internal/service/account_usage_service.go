package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/pkg/xai"
	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"
)

type UsageLogRepository interface {
	// Create creates a usage log and returns whether it was actually inserted.
	// inserted is false when the insert was skipped due to conflict (idempotent retries).
	Create(ctx context.Context, log *UsageLog) (inserted bool, err error)
	GetByID(ctx context.Context, id int64) (*UsageLog, error)
	Delete(ctx context.Context, id int64) error

	ListByUser(ctx context.Context, userID int64, params pagination.PaginationParams) ([]UsageLog, *pagination.PaginationResult, error)
	ListByAPIKey(ctx context.Context, apiKeyID int64, params pagination.PaginationParams) ([]UsageLog, *pagination.PaginationResult, error)
	ListByAccount(ctx context.Context, accountID int64, params pagination.PaginationParams) ([]UsageLog, *pagination.PaginationResult, error)

	ListByUserAndTimeRange(ctx context.Context, userID int64, startTime, endTime time.Time) ([]UsageLog, *pagination.PaginationResult, error)
	ListByAPIKeyAndTimeRange(ctx context.Context, apiKeyID int64, startTime, endTime time.Time) ([]UsageLog, *pagination.PaginationResult, error)
	ListByAccountAndTimeRange(ctx context.Context, accountID int64, startTime, endTime time.Time) ([]UsageLog, *pagination.PaginationResult, error)
	ListByModelAndTimeRange(ctx context.Context, modelName string, startTime, endTime time.Time) ([]UsageLog, *pagination.PaginationResult, error)

	GetAccountWindowStats(ctx context.Context, accountID int64, startTime time.Time) (*usagestats.AccountStats, error)
	GetAccountTodayStats(ctx context.Context, accountID int64) (*usagestats.AccountStats, error)

	// Admin dashboard stats
	GetDashboardStats(ctx context.Context) (*usagestats.DashboardStats, error)
	GetUsageTrendWithFilters(ctx context.Context, startTime, endTime time.Time, granularity string, userID, apiKeyID, accountID, groupID int64, model string, requestType *int16, stream *bool, billingType *int8) ([]usagestats.TrendDataPoint, error)
	GetModelStatsWithFilters(ctx context.Context, startTime, endTime time.Time, userID, apiKeyID, accountID, groupID int64, requestType *int16, stream *bool, billingType *int8) ([]usagestats.ModelStat, error)
	GetEndpointStatsWithFilters(ctx context.Context, startTime, endTime time.Time, userID, apiKeyID, accountID, groupID int64, model string, requestType *int16, stream *bool, billingType *int8) ([]usagestats.EndpointStat, error)
	GetUpstreamEndpointStatsWithFilters(ctx context.Context, startTime, endTime time.Time, userID, apiKeyID, accountID, groupID int64, model string, requestType *int16, stream *bool, billingType *int8) ([]usagestats.EndpointStat, error)
	GetGroupStatsWithFilters(ctx context.Context, startTime, endTime time.Time, userID, apiKeyID, accountID, groupID int64, requestType *int16, stream *bool, billingType *int8) ([]usagestats.GroupStat, error)
	GetUserBreakdownStats(ctx context.Context, startTime, endTime time.Time, dim usagestats.UserBreakdownDimension, limit int) ([]usagestats.UserBreakdownItem, error)
	GetAllGroupUsageSummary(ctx context.Context, todayStart time.Time) ([]usagestats.GroupUsageSummary, error)
	GetAPIKeyUsageTrend(ctx context.Context, startTime, endTime time.Time, granularity string, limit int) ([]usagestats.APIKeyUsageTrendPoint, error)
	GetUserUsageTrend(ctx context.Context, startTime, endTime time.Time, granularity string, limit int, metric string) ([]usagestats.UserUsageTrendPoint, error)
	GetUserSpendingRanking(ctx context.Context, startTime, endTime time.Time, limit int) (*usagestats.UserSpendingRankingResponse, error)
	GetBatchUserUsageStats(ctx context.Context, userIDs []int64, startTime, endTime time.Time) (map[int64]*usagestats.BatchUserUsageStats, error)
	GetBatchAPIKeyUsageStats(ctx context.Context, apiKeyIDs []int64, startTime, endTime time.Time) (map[int64]*usagestats.BatchAPIKeyUsageStats, error)

	// User dashboard stats
	GetUserDashboardStats(ctx context.Context, userID int64) (*usagestats.UserDashboardStats, error)
	GetAPIKeyDashboardStats(ctx context.Context, apiKeyID int64) (*usagestats.UserDashboardStats, error)
	GetUserUsageTrendByUserID(ctx context.Context, userID int64, startTime, endTime time.Time, granularity string) ([]usagestats.TrendDataPoint, error)
	GetUserModelStats(ctx context.Context, userID int64, startTime, endTime time.Time) ([]usagestats.ModelStat, error)

	// Admin usage listing/stats
	ListWithFilters(ctx context.Context, params pagination.PaginationParams, filters usagestats.UsageLogFilters) ([]UsageLog, *pagination.PaginationResult, error)
	GetGlobalStats(ctx context.Context, startTime, endTime time.Time) (*usagestats.UsageStats, error)
	GetStatsWithFilters(ctx context.Context, filters usagestats.UsageLogFilters) (*usagestats.UsageStats, error)

	// Account stats
	GetAccountUsageStats(ctx context.Context, accountID int64, startTime, endTime time.Time) (*usagestats.AccountUsageStatsResponse, error)

	// Aggregated stats (optimized)
	GetUserStatsAggregated(ctx context.Context, userID int64, startTime, endTime time.Time) (*usagestats.UsageStats, error)
	GetAPIKeyStatsAggregated(ctx context.Context, apiKeyID int64, startTime, endTime time.Time) (*usagestats.UsageStats, error)
	GetAccountStatsAggregated(ctx context.Context, accountID int64, startTime, endTime time.Time) (*usagestats.UsageStats, error)
	GetModelStatsAggregated(ctx context.Context, modelName string, startTime, endTime time.Time) (*usagestats.UsageStats, error)
	GetDailyStatsAggregated(ctx context.Context, userID int64, startTime, endTime time.Time) ([]map[string]any, error)
}

type accountWindowStatsBatchReader interface {
	GetAccountWindowStatsBatch(ctx context.Context, accountIDs []int64, startTime time.Time) (map[int64]*usagestats.AccountStats, error)
}

// accountWindowStatsMultiStartReader aggregates one window per account when the
// window starts differ. One statement replaces a query per distinct start.
type accountWindowStatsMultiStartReader interface {
	GetAccountWindowStatsForStarts(ctx context.Context, accountIDs []int64, startTimes []time.Time) (map[int64]*usagestats.AccountStats, error)
}

// accountWindowStatsDualWindowReader aggregates two nested windows (for example
// 7d and 5h) in one scan of the wider window.
type accountWindowStatsDualWindowReader interface {
	GetAccountWindowStatsDualWindow(ctx context.Context, accountIDs []int64, earlierStart, laterStart time.Time) (map[int64]*usagestats.AccountStats, map[int64]*usagestats.AccountStats, error)
}

// accountUpstreamErrorStatsReader 读取 ops_error_logs 中按账号归属的上游错误次数。
type accountUpstreamErrorStatsReader interface {
	GetAccountUpstreamErrorCountsBatch(ctx context.Context, accountIDs []int64, startTime time.Time) (map[int64]int64, error)
	GetAccountDailyUpstreamErrorCounts(ctx context.Context, accountID int64, startTime, endTime time.Time) (map[string]int64, error)
}

type opsMonitoringStatusReader interface {
	IsMonitoringEnabled(ctx context.Context) bool
}

// apiUsageCache 缓存从 Anthropic API 获取的使用率数据（utilization, resets_at）
// 同时支持缓存错误响应（负缓存），防止 429 等错误导致的重试风暴
type apiUsageCache struct {
	response  *ClaudeUsageResponse
	err       error // 非 nil 表示缓存的错误（负缓存）
	timestamp time.Time
}

// windowStatsCache 缓存从本地数据库查询的窗口统计（requests, tokens, cost）
type windowStatsCache struct {
	stats     *WindowStats
	timestamp time.Time
	startTime time.Time
}

// Separate quota windows while keeping at most two cached entries per account.
type windowStatsCacheKey struct {
	accountID int64
	duration  time.Duration
}

// antigravityUsageCache 缓存 Antigravity 额度数据
type antigravityUsageCache struct {
	accessTokenHash [sha256.Size]byte
	usageInfo       *UsageInfo
	timestamp       time.Time
}

const (
	apiCacheTTL         = 3 * time.Minute
	apiErrorCacheTTL    = 1 * time.Minute        // 负缓存 TTL：429 等错误缓存 1 分钟
	antigravityErrorTTL = 1 * time.Minute        // Antigravity 错误缓存 TTL（可恢复错误）
	apiQueryMaxJitter   = 800 * time.Millisecond // 用量查询最大随机延迟
	windowStatsCacheTTL = 1 * time.Minute
	openAIProbeCacheTTL = 10 * time.Minute
	grokFreeQuotaWindow = 24 * time.Hour
)

// UsageCache 封装账户使用量相关的缓存
type UsageCache struct {
	apiCache              sync.Map           // accountID -> *apiUsageCache
	windowStatsCache      sync.Map           // windowStatsCacheKey -> *windowStatsCache
	antigravityCache      sync.Map           // accountID -> *antigravityUsageCache
	apiFlight             singleflight.Group // 防止同一账号的并发请求击穿缓存（Anthropic）
	antigravityFlight     singleflight.Group // 防止同一 Antigravity 账号的并发请求击穿缓存
	kiroFlight            singleflight.Group // Kiro 主动「查询」并发去重（仅 force=true 用，无正缓存）
	openAIProbeCache      sync.Map           // accountID -> time.Time
	grokProbeCache        sync.Map           // accountID -> last billing probe attempt
	volcProbeCache        sync.Map           // accountID -> volcProbeThrottleEntry
	volcFlight            singleflight.Group // Volcengine OpenAPI V4 control-plane deduplication
	tokenPlanMonthlyCache sync.Map           // accountID -> tokenPlanMonthlyStatsCacheEntry
	tokenPlanPeerCapsMu   sync.Mutex
	tokenPlanPeerCaps     *tokenPlanPeerCapsCacheState
}

// NewUsageCache 创建 UsageCache 实例
func NewUsageCache() *UsageCache {
	return &UsageCache{}
}

// WindowStats 窗口期统计
//
// cost: 账号口径费用（total_cost * account_rate_multiplier）
// standard_cost: 标准费用（total_cost，不含倍率）
// user_cost: 用户/API Key 口径费用（actual_cost，受分组倍率影响）
type WindowStats struct {
	Requests     int64   `json:"requests"`
	Tokens       int64   `json:"tokens"`
	Cost         float64 `json:"cost"`
	StandardCost float64 `json:"standard_cost"`
	UserCost     float64 `json:"user_cost"`
	// UpstreamErrors 仅今日统计填充；运维监控关闭时为 nil。
	UpstreamErrors *int64 `json:"upstream_errors,omitempty"`
}

// UsageProgress 使用量进度
type UsageProgress struct {
	UtilizationUnknown bool         `json:"utilization_unknown,omitempty"` // Local statistics without an observed upstream quota.
	Utilization        float64      `json:"utilization"`                   // 使用率百分比 (0-100+，100表示100%)
	Source             string       `json:"source,omitempty"`              // "official" | "estimated" (domestic Token Plan dual-track)
	ResetsAt           *time.Time   `json:"resets_at"`                     // 重置时间
	RemainingSeconds   int          `json:"remaining_seconds"`             // 距重置剩余秒数
	WindowStats        *WindowStats `json:"window_stats,omitempty"`        // 窗口期统计（从窗口开始到当前的使用量）
	UsedRequests       int64        `json:"used_requests,omitempty"`
	LimitRequests      int64        `json:"limit_requests,omitempty"`
}

// AntigravityQuotaGroup is a group of Antigravity models that share their quota windows.
type AntigravityQuotaGroup struct {
	Key         string                    `json:"key"` // bucket prefix, e.g. "gemini" or "3p"
	Name        string                    `json:"name"`
	Description string                    `json:"description,omitempty"`
	Windows     []*AntigravityQuotaWindow `json:"windows"`
}

// AntigravityQuotaWindow is one window ("5h" or "weekly") of an Antigravity quota group.
type AntigravityQuotaWindow struct {
	Window      string     `json:"window"`
	Utilization float64    `json:"utilization"` // used percentage, 0-100
	ResetsAt    *time.Time `json:"resets_at"`
}

// AntigravityModelQuota Antigravity 单个模型的配额信息
type AntigravityModelQuota struct {
	Utilization float64 `json:"utilization"` // 使用率 0-100
	ResetTime   string  `json:"reset_time"`  // 重置时间 ISO8601
}

// AntigravityModelDetail Antigravity 单个模型的详细能力信息
type AntigravityModelDetail struct {
	DisplayName        string          `json:"display_name,omitempty"`
	SupportsImages     *bool           `json:"supports_images,omitempty"`
	SupportsThinking   *bool           `json:"supports_thinking,omitempty"`
	ThinkingBudget     *int            `json:"thinking_budget,omitempty"`
	Recommended        *bool           `json:"recommended,omitempty"`
	MaxTokens          *int            `json:"max_tokens,omitempty"`
	MaxOutputTokens    *int            `json:"max_output_tokens,omitempty"`
	SupportedMimeTypes map[string]bool `json:"supported_mime_types,omitempty"`
}

// AICredit 表示 Antigravity 账号的 AI Credits 余额信息。
type AICredit struct {
	CreditType     string  `json:"credit_type,omitempty"`
	Amount         float64 `json:"amount,omitempty"`
	MinimumBalance float64 `json:"minimum_balance,omitempty"`
}

// UpstreamQuotaInfo is the platform-neutral quota/capacity snapshot surfaced by
// the account usage endpoint. Existing platform-specific fields remain for
// compatibility, but admin UI quota display should prefer this normalized block.
type UpstreamQuotaInfo struct {
	Provider            string                   `json:"provider,omitempty"`
	Source              string                   `json:"source,omitempty"` // active, passive, headers, simulated, unsupported
	State               string                   `json:"state,omitempty"`  // observed, simulated, unsupported, unknown, degraded
	UpdatedAt           *time.Time               `json:"updated_at,omitempty"`
	StatusCode          int                      `json:"status_code,omitempty"`
	SubscriptionTier    string                   `json:"subscription_tier,omitempty"`
	SubscriptionTierRaw string                   `json:"subscription_tier_raw,omitempty"`
	EntitlementStatus   string                   `json:"entitlement_status,omitempty"`
	RetryAfterSeconds   *int                     `json:"retry_after_seconds,omitempty"`
	ErrorCode           string                   `json:"error_code,omitempty"`
	Error               string                   `json:"error,omitempty"`
	Dimensions          []UpstreamQuotaDimension `json:"dimensions,omitempty"`
	Credits             []UpstreamQuotaCredit    `json:"credits,omitempty"`
}

type UpstreamQuotaDimension struct {
	Key         string     `json:"key"`
	Label       string     `json:"label,omitempty"`
	Unit        string     `json:"unit,omitempty"`   // requests, tokens, credits, percent
	Window      string     `json:"window,omitempty"` // 5h, 7d, 1d, 1m, monthly, trial
	Source      string     `json:"source,omitempty"` // official, estimated
	Used        *float64   `json:"used,omitempty"`
	Limit       *float64   `json:"limit,omitempty"`
	Remaining   *float64   `json:"remaining,omitempty"`
	Utilization *float64   `json:"utilization,omitempty"`
	ResetsAt    *time.Time `json:"resets_at,omitempty"`
	Status      string     `json:"status,omitempty"`
}

type UpstreamQuotaCredit struct {
	Key            string     `json:"key"`
	Label          string     `json:"label,omitempty"`
	Current        *float64   `json:"current,omitempty"`
	Limit          *float64   `json:"limit,omitempty"`
	Remaining      *float64   `json:"remaining,omitempty"`
	MinimumBalance *float64   `json:"minimum_balance,omitempty"`
	Utilization    *float64   `json:"utilization,omitempty"`
	ResetsAt       *time.Time `json:"resets_at,omitempty"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	Status         string     `json:"status,omitempty"`
}

// UsageInfo 账号使用量信息
type UsageInfo struct {
	Source             string         `json:"source,omitempty"`               // "passive" or "active"
	UpdatedAt          *time.Time     `json:"updated_at,omitempty"`           // 更新时间
	FiveHour           *UsageProgress `json:"five_hour"`                      // 5小时窗口
	SevenDay           *UsageProgress `json:"seven_day,omitempty"`            // 7天窗口
	ThirtyDay          *UsageProgress `json:"thirty_day,omitempty"`           // 官方月度窗口（Grok 等）
	SevenDaySonnet     *UsageProgress `json:"seven_day_sonnet,omitempty"`     // 7天Sonnet窗口
	SevenDayFable      *UsageProgress `json:"seven_day_fable,omitempty"`      // 7天Fable窗口（响应头 7d_oi）
	GeminiSharedDaily  *UsageProgress `json:"gemini_shared_daily,omitempty"`  // Gemini shared pool RPD (Google One / Code Assist)
	GeminiProDaily     *UsageProgress `json:"gemini_pro_daily,omitempty"`     // Gemini Pro 日配额
	GeminiFlashDaily   *UsageProgress `json:"gemini_flash_daily,omitempty"`   // Gemini Flash 日配额
	GeminiSharedMinute *UsageProgress `json:"gemini_shared_minute,omitempty"` // Gemini shared pool RPM (Google One / Code Assist)
	GeminiProMinute    *UsageProgress `json:"gemini_pro_minute,omitempty"`    // Gemini Pro RPM
	GeminiFlashMinute  *UsageProgress `json:"gemini_flash_minute,omitempty"`  // Gemini Flash RPM

	// Antigravity 多模型配额
	AntigravityQuota map[string]*AntigravityModelQuota `json:"antigravity_quota,omitempty"`
	// Antigravity per-group 5-hour and weekly windows (retrieveUserQuotaSummary). Within a group
	// every model shares both windows; fetchAvailableModels cannot tell the two apart.
	AntigravityQuotaGroups []*AntigravityQuotaGroup `json:"antigravity_quota_groups,omitempty"`

	// Kiro（CodeWhisperer）credits/额度/重置日/订阅/试用，见
	// account_usage_service_tk_kiro.go。其它平台的「用量窗口」是 5h/7d 滚动窗，
	// kiro 是一个 credits 预算 + 月度重置日 + 可选试用额度，故单列一块。
	KiroUsage *KiroUsageInfo `json:"kiro_usage,omitempty"`

	// Grok / xAI 被动额度快照
	GrokRequestQuota       *xai.QuotaWindow    `json:"grok_request_quota,omitempty"`
	GrokTokenQuota         *xai.QuotaWindow    `json:"grok_token_quota,omitempty"`
	GrokRetryAfterSeconds  *int                `json:"grok_retry_after_seconds,omitempty"`
	GrokEntitlementStatus  string              `json:"grok_entitlement_status,omitempty"`
	GrokQuotaSnapshotState string              `json:"grok_quota_snapshot_state,omitempty"`
	GrokLastQuotaProbeAt   string              `json:"grok_last_quota_probe_at,omitempty"`
	GrokLastHeadersSeenAt  string              `json:"grok_last_headers_seen_at,omitempty"`
	GrokLastStatusCode     int                 `json:"grok_last_status_code,omitempty"`
	GrokLocalUsage         *WindowStats        `json:"grok_local_usage,omitempty"`
	GrokLocalUsage24h      *WindowStats        `json:"grok_local_usage_24h,omitempty"`
	GrokLocalUsage7d       *WindowStats        `json:"grok_local_usage_7d,omitempty"`
	GrokLocalUsageMonthly  *WindowStats        `json:"grok_local_usage_monthly,omitempty"`
	GrokBilling            *xai.BillingSummary `json:"grok_billing,omitempty"`

	// Antigravity 账号级信息
	SubscriptionTier    string `json:"subscription_tier,omitempty"`     // 归一化订阅等级: FREE/PRO/ULTRA/UNKNOWN
	SubscriptionTierRaw string `json:"subscription_tier_raw,omitempty"` // 上游原始订阅等级名称

	// Antigravity 模型详细能力信息（与 antigravity_quota 同 key）
	AntigravityQuotaDetails map[string]*AntigravityModelDetail `json:"antigravity_quota_details,omitempty"`

	// Antigravity AI Credits 余额
	AICredits []AICredit `json:"ai_credits,omitempty"`

	// Unified upstream quota/capacity/balance snapshot. This is the display SSOT
	// for cross-platform quota data; legacy fields above remain wire-compatible.
	UpstreamQuota *UpstreamQuotaInfo `json:"upstream_quota,omitempty"`

	// Antigravity 废弃模型转发规则 (old_model_id -> new_model_id)
	ModelForwardingRules map[string]string `json:"model_forwarding_rules,omitempty"`

	// Antigravity 账号是否被上游禁止 (HTTP 403)
	IsForbidden     bool   `json:"is_forbidden,omitempty"`
	ForbiddenReason string `json:"forbidden_reason,omitempty"`
	ForbiddenType   string `json:"forbidden_type,omitempty"` // "validation" / "violation" / "forbidden"
	ValidationURL   string `json:"validation_url,omitempty"` // 验证/申诉链接

	// 状态标记（从 ForbiddenType / HTTP 错误码推导）
	NeedsVerify bool `json:"needs_verify,omitempty"` // 需要人工验证（forbidden_type=validation）
	IsBanned    bool `json:"is_banned,omitempty"`    // 账号被封（forbidden_type=violation）
	NeedsReauth bool `json:"needs_reauth,omitempty"` // 已确认需要重新授权

	// 错误码（机器可读）：forbidden / unauthenticated / access_token_expired / rate_limited / network_error
	ErrorCode string `json:"error_code,omitempty"`

	// 获取 usage 时的错误信息（降级返回，而非 500）
	Error string `json:"error,omitempty"`
}

// ClaudeUsageWindow Anthropic /api/oauth/usage 返回的单个用量窗口
type ClaudeUsageWindow struct {
	Utilization float64 `json:"utilization"`
	ResetsAt    string  `json:"resets_at"`
}

// ClaudeUsageResponse Anthropic API返回的usage结构
type ClaudeUsageResponse struct {
	FiveHour struct {
		Utilization float64 `json:"utilization"`
		ResetsAt    string  `json:"resets_at"`
	} `json:"five_hour"`
	SevenDay struct {
		Utilization float64 `json:"utilization"`
		ResetsAt    string  `json:"resets_at"`
	} `json:"seven_day"`
	SevenDaySonnet struct {
		Utilization float64 `json:"utilization"`
		ResetsAt    string  `json:"resets_at"`
	} `json:"seven_day_sonnet"`
	// Fable 专属 7d 窗口（对应响应头 7d_oi，claim 名为 seven_day_overage_included，
	// 见 anthropic-ratelimit-unified-representative-claim 头）。上游 usage API
	// 若不下发该字段，先读取 limits[]，仍缺失时 GetUsage 用被动采样回填。
	SevenDayOverageIncluded ClaudeUsageWindow `json:"seven_day_overage_included"`
	Limits                  []struct {
		Kind     string   `json:"kind"`
		Group    string   `json:"group"`
		Percent  *float64 `json:"percent"`
		ResetsAt string   `json:"resets_at"`
		Scope    struct {
			Model struct {
				DisplayName string `json:"display_name"`
			} `json:"model"`
			Surface json.RawMessage `json:"surface"`
		} `json:"scope"`
	} `json:"limits"`
}

// ClaudeUsageFetchOptions 包含获取 Claude 用量数据所需的所有选项
type ClaudeUsageFetchOptions struct {
	AccessToken string                  // OAuth access token
	ProxyURL    string                  // 代理 URL（可选）
	AccountID   int64                   // 账号 ID（用于连接池隔离）
	TLSProfile  *tlsfingerprint.Profile // TLS 指纹 Profile（nil 表示不启用）
	Fingerprint *Fingerprint            // 缓存的指纹信息（User-Agent 等）
}

// ClaudeUsageFetcher fetches usage data from Anthropic OAuth API
type ClaudeUsageFetcher interface {
	FetchUsage(ctx context.Context, accessToken, proxyURL string) (*ClaudeUsageResponse, error)
	// FetchUsageWithOptions 使用完整选项获取用量数据，支持 TLS 指纹和自定义 User-Agent
	FetchUsageWithOptions(ctx context.Context, opts *ClaudeUsageFetchOptions) (*ClaudeUsageResponse, error)
}

// AccountUsageService 账号使用量查询服务
type AccountUsageService struct {
	accountRepo              AccountRepository
	usageLogRepo             UsageLogRepository
	usageFetcher             ClaudeUsageFetcher
	geminiQuotaService       *GeminiQuotaService
	antigravityQuotaFetcher  *AntigravityQuotaFetcher
	grokQuotaFetcher         *GrokQuotaFetcher
	grokQuotaService         *GrokQuotaService
	openAIQuotaService       *OpenAIQuotaService
	cache                    *UsageCache
	identityCache            IdentityCache
	tlsFPProfileService      *TLSFingerprintProfileService
	oauthRefreshAPI          *OAuthRefreshAPI
	kiroOAuthRefreshExecutor OAuthRefreshExecutor
	kiroUsageFetcher         kiroAccountInfoFetcher
	agentIdentityWS          agentIdentityWSConnectionInvalidator
	opsMonitoring            opsMonitoringStatusReader
	volcOpenAPIClient        *http.Client
	volcOpenAPIEndpoint      string
}

// NewAccountUsageService 创建AccountUsageService实例
func NewAccountUsageService(
	accountRepo AccountRepository,
	usageLogRepo UsageLogRepository,
	usageFetcher ClaudeUsageFetcher,
	geminiQuotaService *GeminiQuotaService,
	antigravityQuotaFetcher *AntigravityQuotaFetcher,
	grokQuotaFetcher *GrokQuotaFetcher,
	grokQuotaService *GrokQuotaService,
	openAIQuotaService *OpenAIQuotaService,
	cache *UsageCache,
	identityCache IdentityCache,
	tlsFPProfileService *TLSFingerprintProfileService,
	oauthRefreshAPI *OAuthRefreshAPI,
) *AccountUsageService {
	return &AccountUsageService{
		accountRepo:              accountRepo,
		usageLogRepo:             usageLogRepo,
		usageFetcher:             usageFetcher,
		geminiQuotaService:       geminiQuotaService,
		antigravityQuotaFetcher:  antigravityQuotaFetcher,
		grokQuotaFetcher:         grokQuotaFetcher,
		grokQuotaService:         grokQuotaService,
		openAIQuotaService:       openAIQuotaService,
		cache:                    cache,
		identityCache:            identityCache,
		tlsFPProfileService:      tlsFPProfileService,
		oauthRefreshAPI:          oauthRefreshAPI,
		kiroOAuthRefreshExecutor: NewKiroTokenRefresher(),
	}
}

func supportsAnthropicPassiveUsage(account *Account) bool {
	return account != nil && account.IsAnthropicOAuthOrSetupToken()
}

func batchUsageErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (s *AccountUsageService) GetUsage(ctx context.Context, accountID int64, force ...bool) (*UsageInfo, error) {
	forceProbe := len(force) > 0 && force[0]

	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("get account failed: %w", err)
	}

	return s.getUsageForAccount(ctx, account, forceProbe)
}

// GetUsageForAccount 已加载账号的使用量直通入口（配额监控 fetcher 复用，
// 避免缓存未命中时账号被加载两次——每次 GetByID 含 proxies/groups 联查）。
func (s *AccountUsageService) GetUsageForAccount(ctx context.Context, account *Account, force ...bool) (*UsageInfo, error) {
	forceProbe := len(force) > 0 && force[0]
	return s.getUsageForAccount(ctx, account, forceProbe)
}

// GetUsageBatch 批量获取账号使用量。
// Anthropic OAuth/SetupToken 统一走 passive 链路，其他账号复用现有主动查询逻辑。
// 单个账号失败不会中断整批请求，错误会按账号返回。
func (s *AccountUsageService) GetUsageBatch(ctx context.Context, accountIDs []int64, force bool) (map[int64]*UsageInfo, map[int64]string, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		if len(accountIDs) > 100 {
			return nil, nil, fmt.Errorf("账户数量超过限制")
		}
		for _, id := range accountIDs {
			if id <= 0 {
				return nil, nil, fmt.Errorf("账户 ID 无效")
			}
		}
	}
	uniqueIDs := make([]int64, 0, len(accountIDs))
	seen := make(map[int64]struct{}, len(accountIDs))
	for _, accountID := range accountIDs {
		if accountID <= 0 {
			continue
		}
		if _, ok := seen[accountID]; ok {
			continue
		}
		seen[accountID] = struct{}{}
		uniqueIDs = append(uniqueIDs, accountID)
	}

	usageByAccount := make(map[int64]*UsageInfo, len(uniqueIDs))
	errorsByAccount := make(map[int64]string)
	if len(uniqueIDs) == 0 {
		return usageByAccount, errorsByAccount, nil
	}

	accounts, err := s.accountRepo.GetByIDs(ctx, uniqueIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("get accounts failed: %w", err)
	}

	accountsByID := make(map[int64]*Account, len(accounts))
	for _, account := range accounts {
		if account == nil {
			continue
		}
		accountsByID[account.ID] = account
	}

	if adminaccess.RestrictedFromContext(ctx) != nil {
		for _, id := range uniqueIDs {
			if err := scopedAccountAccess(ctx, s.accountRepo, accountsByID[id], "accounts.usage.read", true); err != nil {
				return nil, nil, err
			}
		}
	}
	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(6)

	for _, accountID := range uniqueIDs {
		id := accountID
		account := accountsByID[id]
		if account == nil {
			errorsByAccount[id] = ErrAccountNotFound.Error()
			continue
		}

		g.Go(func() error {
			var usage *UsageInfo
			var usageErr error
			if supportsAnthropicPassiveUsage(account) {
				usage, usageErr = s.getPassiveUsageForAccount(gctx, account)
			} else {
				usage, usageErr = s.getUsageForAccount(gctx, account, force)
			}

			mu.Lock()
			defer mu.Unlock()
			if usageErr != nil {
				errorsByAccount[id] = batchUsageErrorMessage(usageErr)
				return nil
			}
			usageByAccount[id] = usage
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, nil, err
	}

	return usageByAccount, errorsByAccount, nil
}

func (s *AccountUsageService) getUsageForAccount(ctx context.Context, account *Account, forceProbe bool) (*UsageInfo, error) {
	if err := scopedAccountAccess(ctx, s.accountRepo, account, "accounts.usage.read", true); err != nil {
		return nil, err
	}
	if account == nil {
		return nil, fmt.Errorf("get account failed: nil account")
	}

	// Dedicated UI load-test accounts must remain fully interactive without ever
	// contacting Anthropic with synthetic credentials. Reuse the same persisted
	// passive snapshot that the account table loads on mount.
	if account.IsSyntheticUITest() && account.IsAnthropicOAuthOrSetupToken() {
		return s.GetPassiveUsage(ctx, account.ID)
	}

	if account.Type == AccountTypeSetupToken {
		if account.Platform == PlatformAnthropic {
			return s.getPassiveUsageForAccount(ctx, account)
		}
		usage := s.estimateSetupTokenUsage(account)
		s.addWindowStats(ctx, account, usage)
		attachUpstreamQuotaForAccount(account, usage)
		return usage, nil
	}

	var (
		usage *UsageInfo
		err   error
	)
	if account.IsGrok() && s.grokQuotaFetcher != nil {
		usage, err = s.getGrokUsage(ctx, account, forceProbe)
		if err == nil && usage != nil && usage.Error == "" {
			s.tryClearRecoverableAccountError(ctx, account)
		}
		if err != nil {
			return nil, err
		}
		attachUpstreamQuotaForAccount(account, usage)
		return usage, nil
	}

	switch accountUsageWindowAdapterFor(account) {
	case accountUsageWindowAdapterOpenAI:
		// Upstream invariant (account_usage_service_batch_test.go:211): OpenAI OAuth
		// usage can come from a stored snapshot even when a probe fails; neither that
		// nor a valid access token proves a rejected refresh token recovered. Do NOT
		// call tryClearRecoverableAccountError here (Anthropic/Gemini
		// real-probe paths below keep TK's auto-recovery).
		usage, err = s.getOpenAIUsage(ctx, account, forceProbe)
	case accountUsageWindowAdapterLocal:
		usage = s.buildLocalWindowUsage(ctx, account)
		applyNewAPIUsageWindowSnapshot(account, usage)
		s.applyNewAPIDualTrackQuotaActive(ctx, account, usage, forceProbe)
	case accountUsageWindowAdapterGemini:
		usage, err = s.getGeminiUsage(ctx, account)
		if err == nil {
			s.tryClearRecoverableAccountError(ctx, account)
		}
	case accountUsageWindowAdapterAntigravity:
		// A quota response cannot establish refresh credential recovery.
		usage, err = s.getAntigravityUsage(ctx, account, forceProbe)
	case accountUsageWindowAdapterKiro:
		// Kiro（第六平台）：credits/额度/重置日/订阅/试用走 CodeWhisperer 的
		// GetUsageLimits，而非 Anthropic 的 /api/oauth/usage。该 control-plane
		// 查询只更新凭据和用量；绝不据此清 error 或恢复调度，恢复必须由真实模型测试确认。
		usage, err = s.getKiroUsage(ctx, account, forceProbe)
	case accountUsageWindowAdapterAnthropic:
		usage, err = s.getAnthropicOAuthUsage(ctx, account, forceProbe)
	default:
		err = fmt.Errorf("account type %s does not support usage query", account.Type)
	}

	if err != nil {
		return nil, err
	}
	attachUpstreamQuotaForAccount(account, usage)
	return usage, nil
}

func (s *AccountUsageService) getAnthropicOAuthUsage(ctx context.Context, account *Account, forceProbe bool) (*UsageInfo, error) {
	accountID := account.ID
	if account.Status == StatusError && tkIsForbiddenAccountError(account.ErrorMessage) {
		if passive, perr := s.getPassiveUsageForAccount(ctx, account); perr == nil && passive != nil {
			enrichUsageWithAccountError(passive, account)
			return passive, nil
		}
		info := &UsageInfo{Source: "active"}
		enrichUsageWithAccountError(info, account)
		return info, nil
	}

	var apiResp *ClaudeUsageResponse

	// 1. 检查缓存（成功响应 3 分钟 / 错误响应 1 分钟）
	if cached, ok := s.cache.apiCache.Load(accountID); ok {
		if cache, ok := cached.(*apiUsageCache); ok {
			age := time.Since(cache.timestamp)
			if cache.err != nil && age < apiErrorCacheTTL {
				// 负缓存命中：返回缓存的错误，避免重试风暴。
				// force 也尊重负缓存：上游 usage 端点刚 429 时，手动「查询」
				// 不应在 1 分钟内反复打它。
				return nil, cache.err
			}
			// force（手动「查询」）跳过正缓存命中以强制刷新，对齐 41e7ae53
			// 对 OpenAI manual refresh 的修复；singleflight + jitter + 负缓存仍生效。
			if !forceProbe && cache.response != nil && age < apiCacheTTL {
				apiResp = cache.response
			}
		}
	}

	// 2. 如果没有有效缓存，通过 singleflight 从 API 获取（防止并发击穿）
	if apiResp == nil {
		// 随机延迟：打散多账号并发请求，避免同一时刻大量相同 TLS 指纹请求
		// 触发上游反滥用检测。延迟范围 0~800ms，仅在缓存未命中时生效。
		jitter := time.Duration(rand.Int64N(int64(apiQueryMaxJitter)))
		select {
		case <-time.After(jitter):
		case <-ctx.Done():
			return nil, ctx.Err()
		}

		flightKey := fmt.Sprintf("usage:%d", accountID)
		result, flightErr, _ := s.cache.apiFlight.Do(flightKey, func() (any, error) {
			// 再次检查缓存（可能在等待 singleflight 期间被其他请求填充）
			if cached, ok := s.cache.apiCache.Load(accountID); ok {
				if cache, ok := cached.(*apiUsageCache); ok {
					age := time.Since(cache.timestamp)
					if cache.err != nil && age < apiErrorCacheTTL {
						return nil, cache.err
					}
					if !forceProbe && cache.response != nil && age < apiCacheTTL {
						return cache.response, nil
					}
				}
			}
			resp, fetchErr := s.fetchOAuthUsageRaw(ctx, account)
			if fetchErr != nil {
				// 负缓存：缓存错误响应，防止后续请求重复触发 429
				s.cache.apiCache.Store(accountID, &apiUsageCache{
					err:       fetchErr,
					timestamp: time.Now(),
				})
				return nil, fetchErr
			}
			// 缓存成功响应
			s.cache.apiCache.Store(accountID, &apiUsageCache{
				response:  resp,
				timestamp: time.Now(),
			})
			return resp, nil
		})
		if flightErr != nil {
			return nil, flightErr
		}
		apiResp, _ = result.(*ClaudeUsageResponse)
	}

	// 3. 构建 UsageInfo（每次都重新计算 RemainingSeconds）
	now := time.Now()
	usage := s.buildUsageInfo(apiResp, &now)

	// 4. 添加窗口统计（有独立缓存，1 分钟）
	s.addWindowStats(ctx, account, usage)

	// 5. 将主动查询结果同步到被动缓存，下次 passive 加载即为最新值
	// 主动查询同步被动缓存；其中还会在上游明确给出已回落的 7d_oi 用量时
	// 撤销窗口耗尽写入的模型级限流（#8777 / upstream #8779）。
	s.syncActiveToPassive(ctx, account, usage)

	// 上游 usage API 目前不一定下发 Fable 7d 窗口；缺失时回填被动采样
	// （7d_oi 响应头）的数据，避免主动查询后 7d F 进度条丢失。
	if usage.SevenDayFable == nil {
		usage.SevenDayFable = buildPassiveUsageWindow(account.Extra, "passive_usage_7d_oi_utilization", "passive_usage_7d_oi_reset")
	}

	s.tryClearRecoverableAccountError(ctx, account)
	return usage, nil
}

// buildPassiveWindow 从 Extra 的被动采样键重建一个用量窗口（7d / 7d-Sonnet 同构）。
// utilKey 存 0-1 小数利用率，resetKey 存 Unix 秒重置时间。两者都缺（≤0）时返回 nil，
// 让调用方把对应窗口留空而不是渲染一个 0% 空窗。
func buildPassiveWindow(extra map[string]any, utilKey, resetKey string) *UsageProgress {
	util := parseExtraFloat64(extra[utilKey])
	resetRaw := parseExtraFloat64(extra[resetKey])
	if util <= 0 && resetRaw <= 0 {
		return nil
	}
	var resetAt *time.Time
	var remaining int
	if resetRaw > 0 {
		t := time.Unix(int64(resetRaw), 0)
		resetAt = &t
		remaining = int(time.Until(t).Seconds())
		if remaining < 0 {
			remaining = 0
		}
	}
	return &UsageProgress{
		Utilization:      util * 100,
		ResetsAt:         resetAt,
		RemainingSeconds: remaining,
	}
}

// GetPassiveUsage 从账号对应的被动 adapter 构建 UsageInfo，不调用外部 API。
func (s *AccountUsageService) GetPassiveUsage(ctx context.Context, accountID int64) (*UsageInfo, error) {
	account, err := s.accountRepo.GetByID(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("get account failed: %w", err)
	}

	return s.getPassiveUsageForAccount(ctx, account)
}

func (s *AccountUsageService) getPassiveUsageForAccount(ctx context.Context, account *Account) (*UsageInfo, error) {
	if err := scopedAccountAccess(ctx, s.accountRepo, account, "accounts.usage.read", false); err != nil {
		return nil, err
	}
	if account == nil {
		return nil, fmt.Errorf("get account failed: nil account")
	}

	switch accountUsageWindowAdapterFor(account) {
	case accountUsageWindowAdapterOpenAI:
		// OpenAI OAuth（codex）账号：从 Extra 的 codex_*_used_percent 被动采样重建
		// 5h/7d 窗口，绝不调用上游 /responses 探测。
		info := s.buildPassiveOpenAIUsage(ctx, account)
		attachUpstreamQuotaForAccount(account, info)
		return info, nil
	case accountUsageWindowAdapterKiro:
		// Kiro 账号：从 Extra 的 kiro_usage_* 被动采样重建 credits/订阅/试用，绝不
		// 调用上游 GetUsageLimits。
		info := s.buildPassiveKiroUsage(account)
		attachUpstreamQuotaForAccount(account, info)
		return info, nil
	case accountUsageWindowAdapterLocal:
		info := s.buildLocalWindowUsage(ctx, account)
		applyNewAPIUsageWindowSnapshot(account, info)
		s.applyNewAPIDualTrackQuotaPassive(ctx, account, info)
		attachUpstreamQuotaForAccount(account, info)
		return info, nil
	case accountUsageWindowAdapterAnthropic:
		info := s.passiveAnthropicWindows(account)
		// 添加窗口统计
		s.addWindowStats(ctx, account, info)

		attachUpstreamQuotaForAccount(account, info)
		return info, nil
	default:
		return nil, fmt.Errorf("passive usage only supported for account usage window adapters")
	}
}

func (s *AccountUsageService) passiveAnthropicWindows(account *Account) *UsageInfo {
	// 复用 estimateSetupTokenUsage 构建 5h 窗口（OAuth 和 SetupToken 逻辑一致）
	info := s.estimateSetupTokenUsage(account)
	info.Source = "passive"

	// 设置采样时间
	info.UpdatedAt = parseExtraSampledAt(account.Extra["passive_usage_sampled_at"])

	// 构建 7d 窗口 + 7d Sonnet 子窗口（均从被动采样数据；7d-S 仅由 active 查询回写，
	// 见 syncActiveToPassive——限流响应头里没有 sonnet 子窗）。7d_oi/Fable 来自
	// 限流响应头被动采样或 active usage API 回写。
	info.SevenDay = buildPassiveWindow(account.Extra, "passive_usage_7d_utilization", "passive_usage_7d_reset")
	info.SevenDaySonnet = buildPassiveWindow(account.Extra, "passive_usage_7d_sonnet_utilization", "passive_usage_7d_sonnet_reset")
	info.SevenDayFable = buildPassiveUsageWindow(account.Extra, "passive_usage_7d_oi_utilization", "passive_usage_7d_oi_reset")

	return info
}

// buildPassiveOpenAIUsage 从 OpenAI OAuth（codex）账号 Extra 里的被动采样
// （codex_5h/7d_used_percent + reset）重建 5h/7d 用量窗口，绝不调用上游
// quota 查询——这正是它与 getOpenAIUsage 的区别：后者会按条件主动查询，
// 而被动列表端点跨全部账号扇出，渲染概览时不能打上游。
//
// 当上游 codex 快照过期（窗口已 roll 但未收到新 x-codex 头）时，used% 会被丢弃，
// 改由本地 usage 日志的 rolling 5h/7d WindowStats 让运营仍能看到近期 TokenKey 侧
// 计费活动——与 getOpenAIUsage 主动路径同口径，避免「今日统计很高、5h 条却 0%」。
func (s *AccountUsageService) buildPassiveOpenAIUsage(ctx context.Context, account *Account, preloaded ...*localWindowStatsForPassive) *UsageInfo {
	now := time.Now()
	usage := &UsageInfo{Source: "passive", UpdatedAt: &now}
	if account == nil {
		return usage
	}

	applyExtraToUsage(usage, account.Extra, now)

	if len(preloaded) > 0 && preloaded[0] != nil {
		applyPreloadedCodexWindowStats(usage, preloaded[0])
	} else {
		s.attachOpenAICodexWindowStats(ctx, account, usage, now)
	}
	return usage
}

func (s *AccountUsageService) buildLocalWindowUsage(ctx context.Context, account *Account) *UsageInfo {
	now := time.Now()
	if account == nil || s.usageLogRepo == nil {
		return buildLocalWindowUsageFromStats(now, nil, nil)
	}

	var fiveHourStats *usagestats.AccountStats
	if stats, err := s.usageLogRepo.GetAccountWindowStats(ctx, account.ID, now.Add(-5*time.Hour)); err == nil {
		fiveHourStats = stats
	}

	var sevenDayStats *usagestats.AccountStats
	if stats, err := s.usageLogRepo.GetAccountWindowStats(ctx, account.ID, now.Add(-7*24*time.Hour)); err == nil {
		sevenDayStats = stats
	}
	return buildLocalWindowUsageFromStats(now, fiveHourStats, sevenDayStats)
}

func buildLocalWindowUsageFromStats(now time.Time, fiveHourStats, sevenDayStats *usagestats.AccountStats) *UsageInfo {
	usage := &UsageInfo{
		Source:    "passive",
		UpdatedAt: &now,
	}
	if fiveHourStats != nil {
		usage.FiveHour = &UsageProgress{
			UtilizationUnknown: true,
			WindowStats:        windowStatsFromAccountStats(fiveHourStats),
		}
	}
	if sevenDayStats != nil {
		usage.SevenDay = &UsageProgress{
			UtilizationUnknown: true,
			WindowStats:        windowStatsFromAccountStats(sevenDayStats),
		}
	}
	return usage
}

// buildPassiveUsageWindow 从 Extra 中的被动采样数据（utilization 为 0-1 小数、reset 为 Unix 秒）
// 构建用量窗口，无数据时返回 nil。
func buildPassiveUsageWindow(extra map[string]any, utilKey, resetKey string) *UsageProgress {
	util := parseExtraFloat64(extra[utilKey])
	resetRaw := parseExtraFloat64(extra[resetKey])
	if util <= 0 && resetRaw <= 0 {
		return nil
	}
	var resetAt *time.Time
	var remaining int
	if resetRaw > 0 {
		t := time.Unix(int64(resetRaw), 0)
		resetAt = &t
		remaining = int(time.Until(t).Seconds())
		if remaining < 0 {
			remaining = 0
		}
	}
	return &UsageProgress{
		Utilization:      util * 100,
		ResetsAt:         resetAt,
		RemainingSeconds: remaining,
	}
}

// syncActiveToPassive 将主动查询的最新数据回写到 Extra 被动缓存，
// 这样下次被动加载时能看到最新值。
//
// 主动查询是“重置卡生效后额度已恢复”最直接的观测点：这里在拿到 API 明确回报的
// 7d_oi 用量后，顺手撤销窗口耗尽写入的模型级限流。回填被动采样发生在调用方，
// 因此本函数的 usage.SevenDayFable 一定是上游返回值，不会把旧采样当成恢复依据。
func (s *AccountUsageService) syncActiveToPassive(ctx context.Context, account *Account, usage *UsageInfo) {
	if account == nil {
		return
	}
	accountID := account.ID
	extraUpdates := make(map[string]any, 6)

	if usage.FiveHour != nil {
		extraUpdates["session_window_utilization"] = usage.FiveHour.Utilization / 100
	}
	if usage.SevenDay != nil {
		extraUpdates["passive_usage_7d_utilization"] = usage.SevenDay.Utilization / 100
		if usage.SevenDay.ResetsAt != nil {
			extraUpdates["passive_usage_7d_reset"] = usage.SevenDay.ResetsAt.Unix()
		}
	}
	// 7d Sonnet 子窗口只来自 active /api/oauth/usage（限流响应头没有 sonnet 子窗），
	// 必须显式回写，否则点击「查询」拿到的 7d-S 在下次 passive 加载时丢失。
	if usage.SevenDaySonnet != nil {
		extraUpdates["passive_usage_7d_sonnet_utilization"] = usage.SevenDaySonnet.Utilization / 100
		if usage.SevenDaySonnet.ResetsAt != nil {
			extraUpdates["passive_usage_7d_sonnet_reset"] = usage.SevenDaySonnet.ResetsAt.Unix()
		}
	}
	if usage.SevenDayFable != nil {
		extraUpdates["passive_usage_7d_oi_utilization"] = usage.SevenDayFable.Utilization / 100
		if usage.SevenDayFable.ResetsAt != nil {
			extraUpdates["passive_usage_7d_oi_reset"] = usage.SevenDayFable.ResetsAt.Unix()
		}
	}

	if len(extraUpdates) > 0 {
		extraUpdates["passive_usage_sampled_at"] = time.Now().UTC().Format(time.RFC3339)
		if err := s.accountRepo.UpdateExtra(ctx, accountID, extraUpdates); err != nil {
			slog.Warn("sync_active_to_passive_failed", "account_id", accountID, "error", err)
		}
	}

	// 5h ResetsAt 必须回写到 SessionWindowEnd column，estimateSetupTokenUsage
	// 读这个字段作为窗口结束时间；只塞 Extra 会让 UI 一直拿到上个窗口的过期时间。
	if usage.FiveHour != nil && usage.FiveHour.ResetsAt != nil {
		if err := s.accountRepo.UpdateSessionWindowEnd(ctx, accountID, *usage.FiveHour.ResetsAt); err != nil {
			slog.Warn("sync_active_to_passive_session_window_end_failed", "account_id", accountID, "error", err)
		}
	}

	if usage.SevenDayFable != nil {
		recoverAnthropicFableWindowLimit(ctx, s.accountRepo, account, usage.SevenDayFable.Utilization/100)
	}
}

func (s *AccountUsageService) getOpenAIUsage(ctx context.Context, account *Account, force bool) (*UsageInfo, error) {
	now := time.Now()
	usage := &UsageInfo{Source: "passive"}

	if account == nil {
		return usage, nil
	}

	applyExtraToUsage(usage, account.Extra, now)

	if (force || shouldRefreshOpenAICodexSnapshot(account, usage, now)) && s.shouldProbeOpenAICodexSnapshot(account.ID, now, force) {
		updates, err := s.probeOpenAICodexSnapshot(ctx, account)
		if err != nil {
			// An explicit query must not report the old snapshot as a fresh success.
			if force {
				return nil, err
			}
			usage.Error = "Failed to refresh OpenAI quota"
		} else if len(updates) > 0 {
			mergeAccountExtra(account, updates)
			applyExtraToUsage(usage, account.Extra, now)
			usage.Source = "active"
		}
		if usage.Source != "active" {
			// Keep the last observation available, but never turn a failed probe
			// (or a response without quota data) into a fresh successful read.
			usage.ErrorCode = errorCodeQuotaRefreshFailed
			usage.Error = "Unable to refresh OpenAI quota; displayed values may be from an earlier observation"
		}
	}

	if s.usageLogRepo == nil {
		return usage, nil
	}

	s.attachOpenAICodexWindowStats(ctx, account, usage, now)
	return usage, nil
}

func (s *AccountUsageService) attachOpenAICodexWindowStats(ctx context.Context, account *Account, usage *UsageInfo, now time.Time) {
	if s == nil || s.usageLogRepo == nil || account == nil || usage == nil {
		return
	}
	if stats, err := s.usageLogRepo.GetAccountWindowStats(ctx, account.ID, codexWindowStatsStart(usage.FiveHour, 5*time.Hour, now)); err == nil {
		if usage.FiveHour != nil {
			usage.FiveHour.WindowStats = windowStatsFromAccountStats(stats)
		}
	}
	if stats, err := s.usageLogRepo.GetAccountWindowStats(ctx, account.ID, codexWindowStatsStart(usage.SevenDay, 7*24*time.Hour, now)); err == nil {
		if usage.SevenDay == nil {
			usage.SevenDay = &UsageProgress{UtilizationUnknown: true}
		}
		usage.SevenDay.WindowStats = windowStatsFromAccountStats(stats)
	}
}

func shouldRefreshOpenAICodexSnapshot(account *Account, usage *UsageInfo, now time.Time) bool {
	if account == nil {
		return false
	}
	if usage == nil {
		return true
	}
	if usage.FiveHour == nil || usage.SevenDay == nil {
		return true
	}
	if account.IsRateLimited() {
		return true
	}
	if account.Extra != nil {
		if openAIQuotaWindowReset(account.Extra, "5h", now) || openAIQuotaWindowReset(account.Extra, "7d", now) {
			return true
		}
	}
	return isOpenAICodexSnapshotStale(account, now)
}

func isOpenAICodexSnapshotStale(account *Account, now time.Time) bool {
	if account == nil || !account.IsOpenAIOAuth() {
		return false
	}
	if account.Extra == nil {
		return true
	}
	raw, ok := account.Extra["codex_usage_updated_at"]
	if !ok {
		return true
	}
	ts, err := parseTime(fmt.Sprint(raw))
	if err != nil {
		return true
	}
	return now.Sub(ts) >= openAIProbeCacheTTL
}

func (s *AccountUsageService) shouldProbeOpenAICodexSnapshot(accountID int64, now time.Time, force ...bool) bool {
	if s == nil || s.cache == nil || accountID <= 0 {
		return true
	}
	forceProbe := len(force) > 0 && force[0]
	if !forceProbe {
		if cached, ok := s.cache.openAIProbeCache.Load(accountID); ok {
			if ts, ok := cached.(time.Time); ok && now.Sub(ts) < openAIProbeCacheTTL {
				return false
			}
		}
	}
	s.cache.openAIProbeCache.Store(accountID, now)
	return true
}

func (s *AccountUsageService) probeOpenAICodexSnapshot(ctx context.Context, account *Account) (map[string]any, error) {
	if account == nil || !account.IsOAuth() {
		return nil, nil
	}
	if err := validateOAuthProxyBinding(account); err != nil {
		return nil, err
	}
	if s.openAIQuotaService == nil {
		return nil, fmt.Errorf("OpenAI quota service is unavailable")
	}
	// Read the quota endpoint; generating a model response can itself be gated,
	// rate limited, or omit the headers needed to refresh an exhausted account.
	usage, err := s.openAIQuotaService.QueryUsage(WithScopedAdminAccountOperation(ctx, "accounts.usage.read"), account.ID)
	if err != nil {
		return nil, err
	}
	updates := buildOpenAIQuotaSnapshotUpdates(account, usage, time.Now())
	if len(updates) == 0 {
		return nil, fmt.Errorf("OpenAI quota response contains no usage windows")
	}
	// Persist before returning, so a passive list reload cannot restore the old
	// percentage immediately after an explicit successful query.
	if err := s.persistOpenAICodexProbeSnapshotContext(ctx, account, updates); err != nil {
		return nil, err
	}
	return updates, nil
}

// persistOpenAICodexProbeSnapshotContext is TK's synchronous form of upstream's
// async helper: re-check the scoped admin key, write the snapshot, and notify
// automatic reset only for unrestricted callers (upstream 194d69e63).
func (s *AccountUsageService) persistOpenAICodexProbeSnapshotContext(ctx context.Context, account *Account, updates map[string]any) error {
	if err := scopedAccountIDAccess(ctx, s.accountRepo, account.ID, "accounts.usage.read", true); err != nil {
		return err
	}
	if err := s.accountRepo.UpdateExtra(ctx, account.ID, updates); err != nil {
		return fmt.Errorf("persist OpenAI quota snapshot: %w", err)
	}
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return nil
	}
	notifyOpenAIAutoReset(account.ID)
	if account.IsShadow() && account.ParentAccountID != nil {
		notifyOpenAIAutoReset(*account.ParentAccountID)
	}
	return nil
}

func extractOpenAICodexProbeUpdates(resp *http.Response) (map[string]any, error) {
	if resp == nil {
		return nil, nil
	}
	if snapshot := ParseCodexRateLimitHeaders(resp.Header); snapshot != nil {
		return buildCodexUsageExtraUpdates(snapshot, time.Now()), nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("openai codex probe returned status %d", resp.StatusCode)
	}
	return nil, nil
}

func mergeAccountExtra(account *Account, updates map[string]any) {
	if account == nil || len(updates) == 0 {
		return
	}
	if account.Extra == nil {
		account.Extra = make(map[string]any, len(updates))
	}
	for k, v := range updates {
		account.Extra[k] = v
	}
}

// applyExtraToUsage rebuilds the codex 5h/7d windows in usage from the
// account's Extra map.  Called after mergeAccountExtra to make the in-memory
// UsageInfo consistent with the just-persisted Extra values.
func applyExtraToUsage(usage *UsageInfo, extra map[string]any, now time.Time) {
	if usage == nil {
		return
	}
	usage.FiveHour = buildCodexUsageProgressFromExtra(extra, "5h", now)
	usage.SevenDay = buildCodexUsageProgressFromExtra(extra, "7d", now)
	usage.UpdatedAt = nil
	stale := true
	if updated, err := parseTime(fmt.Sprint(extra["codex_usage_updated_at"])); err == nil {
		usage.UpdatedAt = &updated
		stale = now.Sub(updated) >= openAIProbeCacheTTL
	}
	if stale {
		for _, progress := range []*UsageProgress{usage.FiveHour, usage.SevenDay} {
			if progress != nil {
				progress.UtilizationUnknown = true
			}
		}
	}
}

// errorCodeQuotaRefreshFailed 标记 OpenAI OAuth 额度主动刷新失败：返回值仍是上次
// 观测（或未知），只说明额度数据可能陈旧，不代表账号不可用。
const errorCodeQuotaRefreshFailed = "quota_refresh_failed"

func (s *AccountUsageService) getGeminiUsage(ctx context.Context, account *Account) (*UsageInfo, error) {
	now := time.Now()
	usage := &UsageInfo{
		UpdatedAt: &now,
	}

	if s.geminiQuotaService == nil || s.usageLogRepo == nil {
		return usage, nil
	}

	quota, ok := s.geminiQuotaService.QuotaForAccount(ctx, account)
	if !ok {
		return usage, nil
	}

	dayStart := geminiDailyWindowStart(now)
	stats, err := s.usageLogRepo.GetModelStatsWithFilters(ctx, dayStart, now, 0, 0, account.ID, 0, nil, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("get gemini usage stats failed: %w", err)
	}

	dayTotals := geminiAggregateUsage(stats)
	dailyResetAt := geminiDailyResetTime(now)

	// Daily window (RPD)
	if quota.SharedRPD > 0 {
		totalReq := dayTotals.ProRequests + dayTotals.FlashRequests
		totalTokens := dayTotals.ProTokens + dayTotals.FlashTokens
		totalCost := dayTotals.ProCost + dayTotals.FlashCost
		usage.GeminiSharedDaily = buildGeminiUsageProgress(totalReq, quota.SharedRPD, dailyResetAt, totalTokens, totalCost, now)
	} else {
		usage.GeminiProDaily = buildGeminiUsageProgress(dayTotals.ProRequests, quota.ProRPD, dailyResetAt, dayTotals.ProTokens, dayTotals.ProCost, now)
		usage.GeminiFlashDaily = buildGeminiUsageProgress(dayTotals.FlashRequests, quota.FlashRPD, dailyResetAt, dayTotals.FlashTokens, dayTotals.FlashCost, now)
	}

	// Minute window (RPM) - fixed-window approximation: current minute [truncate(now), truncate(now)+1m)
	minuteStart := now.Truncate(time.Minute)
	minuteResetAt := minuteStart.Add(time.Minute)
	minuteStats, err := s.usageLogRepo.GetModelStatsWithFilters(ctx, minuteStart, now, 0, 0, account.ID, 0, nil, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("get gemini minute usage stats failed: %w", err)
	}
	minuteTotals := geminiAggregateUsage(minuteStats)

	if quota.SharedRPM > 0 {
		totalReq := minuteTotals.ProRequests + minuteTotals.FlashRequests
		totalTokens := minuteTotals.ProTokens + minuteTotals.FlashTokens
		totalCost := minuteTotals.ProCost + minuteTotals.FlashCost
		usage.GeminiSharedMinute = buildGeminiUsageProgress(totalReq, quota.SharedRPM, minuteResetAt, totalTokens, totalCost, now)
	} else {
		usage.GeminiProMinute = buildGeminiUsageProgress(minuteTotals.ProRequests, quota.ProRPM, minuteResetAt, minuteTotals.ProTokens, minuteTotals.ProCost, now)
		usage.GeminiFlashMinute = buildGeminiUsageProgress(minuteTotals.FlashRequests, quota.FlashRPM, minuteResetAt, minuteTotals.FlashTokens, minuteTotals.FlashCost, now)
	}

	return usage, nil
}

// cachedAntigravityUsage returns the account's cached usage while it is fresh, unless force is
// set: a manual refresh (the usage cell's query button, force=true) must reach Google, or an
// account upgraded or reset upstream keeps showing the old figures for the cache TTL.
func (s *AccountUsageService) cachedAntigravityUsage(accountID int64, accessTokenHash [sha256.Size]byte, force bool) (*UsageInfo, bool) {
	if force {
		return nil, false
	}
	cached, ok := s.cache.antigravityCache.Load(accountID)
	if !ok {
		return nil, false
	}
	cache, ok := cached.(*antigravityUsageCache)
	if !ok || cache.accessTokenHash != accessTokenHash || time.Since(cache.timestamp) >= antigravityCacheTTL(cache.usageInfo) {
		return nil, false
	}
	usage := cache.usageInfo
	// 重新计算 RemainingSeconds，避免返回过时的剩余秒数
	recalcAntigravityRemainingSeconds(usage)
	return usage, true
}

// getAntigravityUsage 获取 Antigravity 账户额度；force 跳过缓存（仍经 singleflight 合并并发请求）。
func (s *AccountUsageService) getAntigravityUsage(ctx context.Context, account *Account, force bool) (*UsageInfo, error) {
	now := time.Now()
	if account.Type == AccountTypeOAuth {
		// OAuth stores expires_at with a refresh margin, before the provider deadline.
		if expiresAt := account.GetCredentialAsTime("expires_at"); expiresAt != nil && !now.Before(expiresAt.Add(antigravityOAuthExpirySkew)) {
			return antigravityUsageWithAccountStatus(&UsageInfo{
				UpdatedAt: &now,
				ErrorCode: errorCodeAccessTokenExpired,
				Error:     "OAuth access token expired",
			}, account), nil
		}
	}
	if s.antigravityQuotaFetcher == nil || !s.antigravityQuotaFetcher.CanFetch(account) {
		return &UsageInfo{UpdatedAt: &now}, nil
	}

	accessTokenHash := sha256.Sum256([]byte(account.GetCredential("access_token")))
	if usage, ok := s.cachedAntigravityUsage(account.ID, accessTokenHash, force); ok {
		return antigravityUsageWithAccountStatus(usage, account), nil
	}

	flightKey := fmt.Sprintf("ag-usage:%d:%x", account.ID, accessTokenHash)
	result, flightErr, _ := s.cache.antigravityFlight.Do(flightKey, func() (any, error) {
		if usage, ok := s.cachedAntigravityUsage(account.ID, accessTokenHash, force); ok {
			return usage, nil
		}

		// 使用独立 context，避免调用方 cancel 导致所有共享 flight 的请求失败
		fetchCtx, fetchCancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer fetchCancel()

		fetchResult, err := s.antigravityQuotaFetcher.FetchQuota(fetchCtx, account, "")
		if err != nil {
			if errors.Is(err, ErrOAuthProxyUnavailable) {
				return nil, err
			}
			degraded := buildAntigravityDegradedUsage(err)
			s.cache.antigravityCache.Store(account.ID, &antigravityUsageCache{
				accessTokenHash: accessTokenHash,
				usageInfo:       degraded,
				timestamp:       time.Now(),
			})
			return degraded, nil
		}

		s.cache.antigravityCache.Store(account.ID, &antigravityUsageCache{
			accessTokenHash: accessTokenHash,
			usageInfo:       fetchResult.UsageInfo,
			timestamp:       time.Now(),
		})
		return fetchResult.UsageInfo, nil
	})

	if flightErr != nil {
		return nil, flightErr
	}
	usage, ok := result.(*UsageInfo)
	if !ok || usage == nil {
		now := time.Now()
		return &UsageInfo{UpdatedAt: &now}, nil
	}
	return antigravityUsageWithAccountStatus(usage, account), nil
}

// recalcAntigravityRemainingSeconds 重新计算 Antigravity UsageInfo 中各窗口的 RemainingSeconds
// 用于从缓存取出时更新倒计时，避免返回过时的剩余秒数
func recalcAntigravityRemainingSeconds(info *UsageInfo) {
	if info == nil {
		return
	}
	if info.FiveHour != nil && info.FiveHour.ResetsAt != nil {
		remaining := int(time.Until(*info.FiveHour.ResetsAt).Seconds())
		if remaining < 0 {
			remaining = 0
		}
		info.FiveHour.RemainingSeconds = remaining
	}
}

// antigravityCacheTTL 根据 UsageInfo 内容决定缓存 TTL
// 403 forbidden 状态稳定，缓存与成功相同（3 分钟）；
// 其他错误（401/网络）可能快速恢复，缓存 1 分钟。
func antigravityCacheTTL(info *UsageInfo) time.Duration {
	if info == nil {
		return antigravityErrorTTL
	}
	if info.IsForbidden {
		return apiCacheTTL // 封号/验证状态不会很快变
	}
	if info.ErrorCode != "" || info.Error != "" {
		return antigravityErrorTTL
	}
	return apiCacheTTL
}

func antigravityUsageWithAccountStatus(raw *UsageInfo, account *Account) *UsageInfo {
	usage := *raw
	if account.Type == AccountTypeOAuth && (usage.ErrorCode == errorCodeUnauthenticated || usage.ErrorCode == errorCodeAccessTokenExpired) {
		message := strings.ToLower(strings.TrimSpace(account.ErrorMessage))
		refreshRejected := account.Status == StatusError &&
			strings.HasPrefix(message, "token refresh failed (non-retryable):") &&
			(strings.Contains(message, "invalid_grant") || strings.Contains(message, "invalid_refresh_token"))
		usage.NeedsReauth = refreshRejected || strings.TrimSpace(account.GetCredential("refresh_token")) == ""
	}
	enrichUsageWithAccountError(&usage, account)
	return &usage
}

// buildAntigravityDegradedUsage 从 FetchQuota 错误构建降级 UsageInfo
func buildAntigravityDegradedUsage(err error) *UsageInfo {
	now := time.Now()
	errMsg := fmt.Sprintf("usage API error: %v", err)
	slog.Warn("antigravity usage fetch failed, returning degraded response", "error", err)

	info := &UsageInfo{
		UpdatedAt: &now,
		Error:     errMsg,
	}

	// 从错误信息推断 error_code 和状态标记
	// 错误格式来自 antigravity/client.go: "fetchAvailableModels 失败 (HTTP %d): ..."
	errStr := err.Error()
	switch {
	case strings.Contains(errStr, "HTTP 401") ||
		strings.Contains(errStr, "UNAUTHENTICATED") ||
		strings.Contains(errStr, "invalid_grant"):
		// This endpoint only checks the access token.
		info.ErrorCode = errorCodeUnauthenticated
	case strings.Contains(errStr, "HTTP 429"):
		info.ErrorCode = errorCodeRateLimited
	default:
		info.ErrorCode = errorCodeNetworkError
	}

	return info
}

// enrichUsageWithAccountError 结合账号错误状态修正 UsageInfo
// 场景 1（成功路径）：FetchAvailableModels 正常返回，但账号已因 403 被标记为 error，
//
//	需要在正常 usage 数据上附加 forbidden/validation 信息。
//
// 场景 2（降级路径）：被封号的账号 OAuth token 失效，FetchAvailableModels 返回 401，
//
//	已知的封禁或验证状态优先于额度查询的认证错误。
func enrichUsageWithAccountError(info *UsageInfo, account *Account) {
	if info == nil || account == nil || account.Status != StatusError {
		return
	}
	msg := strings.ToLower(account.ErrorMessage)
	if !strings.Contains(msg, "403") && !strings.Contains(msg, "forbidden") &&
		!strings.Contains(msg, "violation") && !strings.Contains(msg, "validation") {
		return
	}
	fbType := classifyForbiddenType(account.ErrorMessage)
	info.IsForbidden = true
	info.ForbiddenType = fbType
	info.ForbiddenReason = account.ErrorMessage
	info.NeedsVerify = fbType == forbiddenTypeValidation
	info.IsBanned = fbType == forbiddenTypeViolation
	info.ValidationURL = extractValidationURL(account.ErrorMessage)
	info.ErrorCode = errorCodeForbidden
	info.NeedsReauth = false
}

// addWindowStats 为 usage 数据添加窗口期统计
// 使用独立缓存（1 分钟），与 API 缓存分离
func (s *AccountUsageService) addWindowStats(ctx context.Context, account *Account, usage *UsageInfo) {
	if s.usageLogRepo == nil || usage == nil {
		return
	}

	now := time.Now()
	for _, window := range []struct {
		progress *UsageProgress
		duration time.Duration
	}{
		{usage.FiveHour, 5 * time.Hour},
		{usage.SevenDay, 7 * 24 * time.Hour},
	} {
		if window.progress == nil {
			continue
		}

		startTime := account.GetCurrentWindowStartTime()
		if supportsAnthropicPassiveUsage(account) {
			// Only pair local costs with a known, current upstream quota window.
			// A rolling lookback or expired sample would produce a misleading estimate.
			if window.progress.ResetsAt == nil || !now.Before(*window.progress.ResetsAt) {
				continue
			}
			startTime = window.progress.ResetsAt.Add(-window.duration)
			if startTime.After(now) {
				continue
			}
		} else if window.duration != 5*time.Hour {
			continue
		}

		key := windowStatsCacheKey{accountID: account.ID, duration: window.duration}
		if cached, ok := s.cache.windowStatsCache.Load(key); ok {
			if cache, ok := cached.(*windowStatsCache); ok && cache.startTime.Equal(startTime) && now.Sub(cache.timestamp) < windowStatsCacheTTL {
				window.progress.WindowStats = cache.stats
				continue
			}
		}

		stats, err := s.usageLogRepo.GetAccountWindowStats(ctx, account.ID, startTime)
		if err != nil {
			log.Printf("Failed to get window stats for account %d: %v", account.ID, err)
			continue
		}
		if stats == nil {
			continue
		}
		windowStats := windowStatsFromAccountStats(stats)
		window.progress.WindowStats = windowStats
		s.cache.windowStatsCache.Store(key, &windowStatsCache{
			stats:     windowStats,
			timestamp: now,
			startTime: startTime,
		})
	}
}

// GetTodayStats 获取账号今日统计
func (s *AccountUsageService) GetTodayStats(ctx context.Context, accountID int64) (*WindowStats, error) {
	if err := scopedAccountIDAccess(ctx, s.accountRepo, accountID, "accounts.stats.read", false); err != nil {
		return nil, err
	}
	stats, err := s.usageLogRepo.GetAccountTodayStats(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("get today stats failed: %w", err)
	}

	result := &WindowStats{
		Requests:     stats.Requests,
		Tokens:       stats.Tokens,
		Cost:         stats.Cost,
		StandardCost: stats.StandardCost,
		UserCost:     stats.UserCost,
	}
	s.attachTodayUpstreamErrors(ctx, map[int64]*WindowStats{accountID: result}, []int64{accountID})
	return result, nil
}

// upstreamErrorStatsReader 返回上游错误统计读取器；运维监控关闭（不再写入错误日志）时返回 nil，
// 调用方据此不下发错误次数，避免前端把“未记录”误显示为 0。
func (s *AccountUsageService) upstreamErrorStatsReader(ctx context.Context) accountUpstreamErrorStatsReader {
	if s.opsMonitoring == nil || !s.opsMonitoring.IsMonitoringEnabled(ctx) {
		return nil
	}
	reader, ok := s.usageLogRepo.(accountUpstreamErrorStatsReader)
	if !ok {
		return nil
	}
	return reader
}

// attachTodayUpstreamErrors 为今日统计补充上游错误次数；查询失败仅记录日志，不影响主统计。
func (s *AccountUsageService) attachTodayUpstreamErrors(ctx context.Context, result map[int64]*WindowStats, accountIDs []int64) {
	reader := s.upstreamErrorStatsReader(ctx)
	if reader == nil || len(accountIDs) == 0 {
		return
	}
	counts, err := reader.GetAccountUpstreamErrorCountsBatch(ctx, accountIDs, timezone.Today())
	if err != nil {
		slog.Warn("account_today_upstream_errors_query_failed", "accounts", len(accountIDs), "error", err)
		return
	}
	for _, accountID := range accountIDs {
		stats := result[accountID]
		if stats == nil {
			continue
		}
		count := counts[accountID]
		stats.UpstreamErrors = &count
	}
}

// GetTodayStatsBatch 批量获取账号今日统计，优先走批量 SQL，失败时回退单账号查询。
func (s *AccountUsageService) GetTodayStatsBatch(ctx context.Context, accountIDs []int64) (map[int64]*WindowStats, error) {
	if adminaccess.RestrictedFromContext(ctx) != nil {
		if len(accountIDs) > 100 {
			return nil, fmt.Errorf("账户数量超过限制")
		}
		for _, id := range accountIDs {
			if err := scopedAccountIDAccess(ctx, s.accountRepo, id, "accounts.stats.read", false); err != nil {
				return nil, err
			}
		}
	}
	uniqueIDs := make([]int64, 0, len(accountIDs))
	seen := make(map[int64]struct{}, len(accountIDs))
	for _, accountID := range accountIDs {
		if accountID <= 0 {
			continue
		}
		if _, exists := seen[accountID]; exists {
			continue
		}
		seen[accountID] = struct{}{}
		uniqueIDs = append(uniqueIDs, accountID)
	}

	result := make(map[int64]*WindowStats, len(uniqueIDs))
	if len(uniqueIDs) == 0 {
		return result, nil
	}

	startTime := timezone.Today()
	if batchReader, ok := s.usageLogRepo.(accountWindowStatsBatchReader); ok {
		statsByAccount, err := batchReader.GetAccountWindowStatsBatch(ctx, uniqueIDs, startTime)
		if err == nil {
			for _, accountID := range uniqueIDs {
				result[accountID] = windowStatsFromAccountStats(statsByAccount[accountID])
			}
			s.attachTodayUpstreamErrors(ctx, result, uniqueIDs)
			return result, nil
		}
	}

	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(8)

	for _, accountID := range uniqueIDs {
		id := accountID
		g.Go(func() error {
			stats, err := s.usageLogRepo.GetAccountWindowStats(gctx, id, startTime)
			if err != nil {
				return nil
			}
			mu.Lock()
			result[id] = windowStatsFromAccountStats(stats)
			mu.Unlock()
			return nil
		})
	}

	_ = g.Wait()

	for _, accountID := range uniqueIDs {
		if _, ok := result[accountID]; !ok {
			result[accountID] = &WindowStats{}
		}
	}
	s.attachTodayUpstreamErrors(ctx, result, uniqueIDs)
	return result, nil
}

func grokLocalUsageForQuota(ctx context.Context, repo UsageLogRepository, accountID int64, billing *xai.BillingSummary, now time.Time) (*WindowStats, *WindowStats, *WindowStats) {
	if grokBillingHasAuthoritativeQuota(billing) {
		weekly, monthly := grokLocalUsageForBilling(ctx, repo, accountID, billing, now)
		return nil, weekly, monthly
	}
	return grokLocalUsage24h(ctx, repo, accountID, now), nil, nil
}

func grokLocalUsage24h(ctx context.Context, repo UsageLogRepository, accountID int64, now time.Time) *WindowStats {
	if repo == nil || accountID <= 0 {
		return nil
	}
	start := now.UTC().Add(-grokFreeQuotaWindow)
	stats, err := repo.GetAccountWindowStats(ctx, accountID, start)
	if err != nil {
		slog.Warn("grok_rolling_24h_usage_query_failed", "account_id", accountID, "window_start", start, "error", err)
		return nil
	}
	return windowStatsFromAccountStats(stats)
}

func grokLocalUsageForBilling(ctx context.Context, repo UsageLogRepository, accountID int64, billing *xai.BillingSummary, now time.Time) (*WindowStats, *WindowStats) {
	var weekly *WindowStats
	var monthly *WindowStats
	if repo == nil || accountID <= 0 {
		return weekly, monthly
	}
	if start, ok := currentGrokBillingWindow(billing, true, now); ok {
		if stats, err := repo.GetAccountWindowStats(ctx, accountID, start); err == nil {
			weekly = windowStatsFromAccountStats(stats)
		} else {
			slog.Warn("grok_window_usage_query_failed", "account_id", accountID, "window_start", start, "error", err)
		}
	}
	if start, ok := currentGrokBillingWindow(billing, false, now); ok {
		if stats, err := repo.GetAccountWindowStats(ctx, accountID, start); err == nil {
			monthly = windowStatsFromAccountStats(stats)
		} else {
			slog.Warn("grok_monthly_usage_query_failed", "account_id", accountID, "window_start", start, "error", err)
		}
	}
	return weekly, monthly
}

func currentGrokBillingWindow(billing *xai.BillingSummary, weekly bool, now time.Time) (time.Time, bool) {
	if billing == nil {
		return time.Time{}, false
	}
	startRaw, endRaw := billing.BillingPeriodStart, billing.BillingPeriodEnd
	if weekly {
		if billing.PeriodType != "weekly" {
			return time.Time{}, false
		}
		startRaw, endRaw = billing.PeriodStart, billing.PeriodEnd
	}
	start, startErr := parseTime(strings.TrimSpace(startRaw))
	end, endErr := parseTime(strings.TrimSpace(endRaw))
	if startErr != nil || endErr != nil || now.Before(start) || !now.Before(end) {
		return time.Time{}, false
	}
	return start, true
}

func windowStatsFromAccountStats(stats *usagestats.AccountStats) *WindowStats {
	if stats == nil {
		return &WindowStats{}
	}
	return &WindowStats{
		Requests:     stats.Requests,
		Tokens:       stats.Tokens,
		Cost:         stats.Cost,
		StandardCost: stats.StandardCost,
		UserCost:     stats.UserCost,
	}
}

func codexExtraCanonicalWindowAbsent(extra map[string]any, window string) bool {
	var wmKey string
	switch window {
	case "5h":
		wmKey = "codex_5h_window_minutes"
	case "7d":
		wmKey = "codex_7d_window_minutes"
	default:
		return false
	}
	raw, ok := extra[wmKey]
	if !ok {
		return false
	}
	return parseExtraInt(raw) <= 0
}

func buildCodexUsageProgressFromExtra(extra map[string]any, window string, now time.Time) *UsageProgress {
	if len(extra) == 0 {
		return nil
	}

	var (
		usedPercentKey string
		resetAfterKey  string
		resetAtKey     string
	)

	switch window {
	case "5h":
		usedPercentKey = "codex_5h_used_percent"
		resetAfterKey = "codex_5h_reset_after_seconds"
		resetAtKey = "codex_5h_reset_at"
	case "7d":
		usedPercentKey = "codex_7d_used_percent"
		resetAfterKey = "codex_7d_reset_after_seconds"
		resetAtKey = "codex_7d_reset_at"
	default:
		return nil
	}

	usedRaw, ok := extra[usedPercentKey]
	if !ok {
		return nil
	}
	if codexExtraCanonicalWindowAbsent(extra, window) {
		return nil
	}

	progress := &UsageProgress{Utilization: parseExtraFloat64(usedRaw)}
	if resetAtRaw, ok := extra[resetAtKey]; ok {
		if resetAt, err := parseTime(fmt.Sprint(resetAtRaw)); err == nil {
			progress.ResetsAt = &resetAt
			progress.RemainingSeconds = int(time.Until(resetAt).Seconds())
			if progress.RemainingSeconds < 0 {
				progress.RemainingSeconds = 0
			}
		}
	}
	if progress.ResetsAt == nil {
		if resetAfterSeconds := parseExtraInt(extra[resetAfterKey]); resetAfterSeconds > 0 {
			base := now
			if updatedAtRaw, ok := extra["codex_usage_updated_at"]; ok {
				if updatedAt, err := parseTime(fmt.Sprint(updatedAtRaw)); err == nil {
					base = updatedAt
				}
			}
			resetAt := base.Add(time.Duration(resetAfterSeconds) * time.Second)
			progress.ResetsAt = &resetAt
			progress.RemainingSeconds = int(time.Until(resetAt).Seconds())
			if progress.RemainingSeconds < 0 {
				progress.RemainingSeconds = 0
			}
		}
	}

	// 窗口已过期（resetAt 在 now 之前）且快照未刷新：used% 属于上一窗口，丢弃以免
	// 展示误导性的 0%（旧实现）或过期高利用率。运营侧 rolling 窗口统计由
	// attachOpenAICodexWindowStats 从本地 usage 日志补全。
	if progress.ResetsAt != nil && !now.Before(*progress.ResetsAt) {
		return nil
	}

	return progress
}

func codexWindowStatsStart(progress *UsageProgress, fallbackWindow time.Duration, now time.Time) time.Time {
	if progress != nil && progress.ResetsAt != nil && now.Before(*progress.ResetsAt) {
		return progress.ResetsAt.Add(-fallbackWindow)
	}
	return now.Add(-fallbackWindow)
}

func (s *AccountUsageService) GetAccountUsageStats(ctx context.Context, accountID int64, startTime, endTime time.Time) (*usagestats.AccountUsageStatsResponse, error) {
	if err := scopedAccountIDAccess(ctx, s.accountRepo, accountID, "accounts.stats.read", false); err != nil {
		return nil, err
	}
	stats, err := s.usageLogRepo.GetAccountUsageStats(ctx, accountID, startTime, endTime)
	if err != nil {
		return nil, fmt.Errorf("get account usage stats failed: %w", err)
	}
	if reader := s.upstreamErrorStatsReader(ctx); reader != nil && stats != nil {
		counts, err := reader.GetAccountDailyUpstreamErrorCounts(ctx, accountID, startTime, endTime)
		if err != nil {
			slog.Warn("account_daily_upstream_errors_query_failed", "account_id", accountID, "error", err)
		} else {
			mergeAccountDailyUpstreamErrors(stats, counts, timezone.Now().Format("2006-01-02"))
		}
	}
	return stats, nil
}

// mergeAccountDailyUpstreamErrors 将按日上游错误次数并入 history：已有日期直接填充，
// 只有错误没有成功请求的日期补入空用量行，保证趋势图不丢点。
func mergeAccountDailyUpstreamErrors(stats *usagestats.AccountUsageStatsResponse, counts map[string]int64, todayStr string) {
	seen := make(map[string]struct{}, len(stats.History))
	for i := range stats.History {
		h := &stats.History[i]
		count := counts[h.Date]
		h.UpstreamErrors = &count
		seen[h.Date] = struct{}{}
	}
	for date, count := range counts {
		if _, ok := seen[date]; ok {
			continue
		}
		t, err := time.Parse("2006-01-02", date)
		if err != nil {
			continue
		}
		stats.History = append(stats.History, usagestats.AccountUsageHistory{
			Date:           date,
			Label:          t.Format("01/02"),
			UpstreamErrors: &count,
		})
	}
	sort.Slice(stats.History, func(i, j int) bool { return stats.History[i].Date < stats.History[j].Date })

	var total int64
	for _, count := range counts {
		total += count
	}
	today := counts[todayStr]
	stats.Summary.TotalUpstreamErrors = &total
	stats.Summary.TodayUpstreamErrors = &today
}

// fetchOAuthUsageRaw 从 Anthropic API 获取原始响应（不构建 UsageInfo）
// 如果账号开启了 TLS 指纹，则使用 TLS 指纹伪装
// 如果有缓存的 Fingerprint，则使用缓存的 User-Agent 等信息
func (s *AccountUsageService) fetchOAuthUsageRaw(ctx context.Context, account *Account) (*ClaudeUsageResponse, error) {
	if err := validateOAuthProxyBinding(account); err != nil {
		return nil, err
	}
	accessToken := account.GetCredential("access_token")
	if accessToken == "" {
		return nil, fmt.Errorf("no access token available")
	}

	var proxyURL string
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}

	// 构建完整的选项
	opts := &ClaudeUsageFetchOptions{
		AccessToken: accessToken,
		ProxyURL:    proxyURL,
		AccountID:   account.ID,
		TLSProfile:  s.tlsFPProfileService.ResolveTLSProfile(account),
	}

	// 尝试获取缓存的 Fingerprint（包含 User-Agent 等信息）
	if s.identityCache != nil {
		if fp, err := s.identityCache.GetFingerprint(ctx, account.ID); err == nil && fp != nil {
			opts.Fingerprint = fp
		}
	}

	return s.usageFetcher.FetchUsageWithOptions(ctx, opts)
}

// parseTime 尝试多种格式解析时间
func parseTime(s string) (time.Time, error) {
	formats := []string{
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05.000Z",
	}
	for _, format := range formats {
		if t, err := time.Parse(format, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unable to parse time: %s", s)
}

func (s *AccountUsageService) tryClearRecoverableAccountError(ctx context.Context, account *Account) {
	// 额度读取不能隐式恢复账户状态或调度。
	if adminaccess.RestrictedFromContext(ctx) != nil {
		return
	}
	if account == nil || account.Status != StatusError {
		return
	}

	msg := strings.ToLower(strings.TrimSpace(account.ErrorMessage))
	if msg == "" {
		return
	}

	if !strings.Contains(msg, "token refresh failed") &&
		!strings.Contains(msg, "invalid_client") &&
		!strings.Contains(msg, "missing_project_id") &&
		!strings.Contains(msg, "unauthenticated") {
		return
	}

	if err := s.accountRepo.ClearError(ctx, account.ID); err != nil {
		log.Printf("[usage] failed to clear recoverable account error for account %d: %v", account.ID, err)
		return
	}

	account.Status = StatusActive
	account.ErrorMessage = ""
}

// buildUsageInfo 构建UsageInfo
func (s *AccountUsageService) buildUsageInfo(resp *ClaudeUsageResponse, updatedAt *time.Time) *UsageInfo {
	info := &UsageInfo{
		UpdatedAt: updatedAt,
	}

	// 5小时窗口 - 始终创建对象（即使 ResetsAt 为空）
	info.FiveHour = &UsageProgress{
		Utilization: resp.FiveHour.Utilization,
	}
	if resp.FiveHour.ResetsAt != "" {
		if fiveHourReset, err := parseTime(resp.FiveHour.ResetsAt); err == nil {
			info.FiveHour.ResetsAt = &fiveHourReset
			info.FiveHour.RemainingSeconds = int(time.Until(fiveHourReset).Seconds())
		} else {
			log.Printf("Failed to parse FiveHour.ResetsAt: %s, error: %v", resp.FiveHour.ResetsAt, err)
		}
	}

	// 7天窗口
	if resp.SevenDay.ResetsAt != "" {
		if sevenDayReset, err := parseTime(resp.SevenDay.ResetsAt); err == nil {
			info.SevenDay = &UsageProgress{
				Utilization:      resp.SevenDay.Utilization,
				ResetsAt:         &sevenDayReset,
				RemainingSeconds: int(time.Until(sevenDayReset).Seconds()),
			}
		} else {
			log.Printf("Failed to parse SevenDay.ResetsAt: %s, error: %v", resp.SevenDay.ResetsAt, err)
			info.SevenDay = &UsageProgress{
				Utilization: resp.SevenDay.Utilization,
			}
		}
	}

	// 7天Sonnet窗口
	if resp.SevenDaySonnet.ResetsAt != "" {
		if sonnetReset, err := parseTime(resp.SevenDaySonnet.ResetsAt); err == nil {
			info.SevenDaySonnet = &UsageProgress{
				Utilization:      resp.SevenDaySonnet.Utilization,
				ResetsAt:         &sonnetReset,
				RemainingSeconds: int(time.Until(sonnetReset).Seconds()),
			}
		} else {
			log.Printf("Failed to parse SevenDaySonnet.ResetsAt: %s, error: %v", resp.SevenDaySonnet.ResetsAt, err)
			info.SevenDaySonnet = &UsageProgress{
				Utilization: resp.SevenDaySonnet.Utilization,
			}
		}
	}

	// 7天Fable窗口（响应头 7d_oi 对应的窗口）
	fable := resp.SevenDayOverageIncluded
	if fable.ResetsAt == "" {
		// 新版 usage 将模型周窗口放在 limits[]。仅投影无 surface 限定的
		// Fable 周额度；percent 已是百分比，显式 0 也必须覆盖旧被动采样。
		for _, limit := range resp.Limits {
			if limit.Kind != "weekly_scoped" || limit.Group != "weekly" ||
				limit.Scope.Model.DisplayName != "Fable" || limit.Percent == nil || *limit.Percent < 0 {
				continue
			}
			if surface := bytes.TrimSpace(limit.Scope.Surface); len(surface) > 0 && !bytes.Equal(surface, []byte("null")) {
				continue
			}
			if _, err := parseTime(limit.ResetsAt); err != nil {
				continue
			}
			fable = ClaudeUsageWindow{Utilization: *limit.Percent, ResetsAt: limit.ResetsAt}
			break
		}
	}
	if fable.ResetsAt != "" {
		if fableReset, err := parseTime(fable.ResetsAt); err == nil {
			info.SevenDayFable = &UsageProgress{
				Utilization:      fable.Utilization,
				ResetsAt:         &fableReset,
				RemainingSeconds: int(time.Until(fableReset).Seconds()),
			}
		} else {
			log.Printf("Failed to parse SevenDayFable.ResetsAt: %s, error: %v", fable.ResetsAt, err)
			info.SevenDayFable = &UsageProgress{
				Utilization: fable.Utilization,
			}
		}
	}

	return info
}

// estimateSetupTokenUsage 根据session_window推算Setup Token账号的使用量
func (s *AccountUsageService) estimateSetupTokenUsage(account *Account) *UsageInfo {
	info := &UsageInfo{}

	// 如果有session_window信息
	if account.SessionWindowEnd != nil {
		remaining := int(time.Until(*account.SessionWindowEnd).Seconds())
		if remaining < 0 {
			remaining = 0
		}

		// 优先使用响应头中存储的真实 utilization 值（0-1 小数，转为 0-100 百分比）
		var utilization float64
		var found bool
		if stored, ok := account.Extra["session_window_utilization"]; ok {
			switch v := stored.(type) {
			case float64:
				utilization = v * 100
				found = true
			case json.Number:
				if f, err := v.Float64(); err == nil {
					utilization = f * 100
					found = true
				}
			}
		}

		// 陈旧采样护栏：session_window_utilization 是上次上游响应的被动采样值。
		// 若它的采样时间早于当前窗口开始（窗口已滚动但尚未被新请求重新采样——
		// 写入侧的 clear-on-roll 仅在过期驱动的 init 触发，header 驱动的窗口变更
		// 不触发），它属于上一个窗口，会在刚重置的新窗口上显示误导性高利用率
		// （线上观察到刚滚动的 5h 窗口显示 99%）。此时丢弃该值，回退状态估算。
		if found && account.SessionWindowStart != nil {
			if sampled := parseExtraSampledAt(account.Extra["passive_usage_sampled_at"]); sampled != nil && sampled.Before(*account.SessionWindowStart) {
				found = false
				utilization = 0 // clear the stale value; the status fallback below re-derives it
			}
		}

		// 如果没有存储的 utilization，回退到状态估算
		if !found {
			switch account.SessionWindowStatus {
			case "rejected":
				utilization = 100.0
			case "allowed_warning":
				utilization = 80.0
			}
		}

		info.FiveHour = &UsageProgress{
			Utilization:      utilization,
			ResetsAt:         account.SessionWindowEnd,
			RemainingSeconds: remaining,
		}

		// 窗口已过期（resetAt 在 now 之前）→ 额度已重置，归零；
		// 与 Codex 分支 buildCodexUsageProgressFromExtra 保持一致，避免
		// UI 在 active poll 没回写 SessionWindowEnd 时渲染矛盾状态。
		if info.FiveHour.ResetsAt != nil && !time.Now().Before(*info.FiveHour.ResetsAt) {
			info.FiveHour.Utilization = 0
			info.FiveHour.ResetsAt = nil
			info.FiveHour.RemainingSeconds = 0
		}
	} else {
		// 没有窗口信息，返回空数据
		info.FiveHour = &UsageProgress{
			Utilization:      0,
			RemainingSeconds: 0,
		}
	}

	return info
}

// parseExtraSampledAt parses the passive_usage_sampled_at Extra value (an
// RFC3339 string written by the gateway's passive sampler) into a time, or nil
// when absent/unparseable.
func parseExtraSampledAt(raw any) *time.Time {
	str, ok := raw.(string)
	if !ok {
		return nil
	}
	t, err := time.Parse(time.RFC3339, str)
	if err != nil {
		return nil
	}
	return &t
}

func buildGeminiUsageProgress(used, limit int64, resetAt time.Time, tokens int64, cost float64, now time.Time) *UsageProgress {
	// limit <= 0 means "no local quota window" (unknown or unlimited).
	if limit <= 0 {
		return nil
	}
	utilization := (float64(used) / float64(limit)) * 100
	remainingSeconds := int(resetAt.Sub(now).Seconds())
	if remainingSeconds < 0 {
		remainingSeconds = 0
	}
	resetCopy := resetAt
	return &UsageProgress{
		Utilization:      utilization,
		ResetsAt:         &resetCopy,
		RemainingSeconds: remainingSeconds,
		UsedRequests:     used,
		LimitRequests:    limit,
		WindowStats: &WindowStats{
			Requests: used,
			Tokens:   tokens,
			Cost:     cost,
		},
	}
}

// GetAccountWindowStats 获取账号在指定时间窗口内的使用统计
// 用于账号列表页面显示当前窗口费用
func (s *AccountUsageService) GetAccountWindowStats(ctx context.Context, accountID int64, startTime time.Time) (*usagestats.AccountStats, error) {
	return s.usageLogRepo.GetAccountWindowStats(ctx, accountID, startTime)
}
