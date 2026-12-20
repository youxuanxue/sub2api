package service

import (
	"context"
	"fmt"
	"math"
	"net/mail"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

const (
	// SubAccountBalanceNoteTransferOut prefixes parent-side redeem_codes audit notes.
	SubAccountBalanceNoteTransferOut = "transfer_to_sub_account"
	// SubAccountBalanceNoteTransferIn prefixes child-side redeem_codes audit notes.
	SubAccountBalanceNoteTransferIn = "transfer_from_parent"
	// SubAccountBalanceNoteReclaimIn prefixes parent-side redeem_codes audit notes.
	SubAccountBalanceNoteReclaimIn = "reclaim_from_sub_account"
	// SubAccountBalanceNoteReclaimOut prefixes child-side redeem_codes audit notes.
	SubAccountBalanceNoteReclaimOut = "reclaim_to_parent"

	subAccountDefaultPeriod = "month"
	subAccountMaxPassword   = 128
	subAccountMinPassword   = 6
)

var (
	// ErrSubAccountManagementDisabled is returned when a user without the enterprise
	// sub-account management flag attempts to manage sub-accounts.
	ErrSubAccountManagementDisabled = infraerrors.Forbidden("SUB_ACCOUNT_MANAGEMENT_DISABLED", "sub-account management is not enabled for this account")
	// ErrSubAccountNestingForbidden enforces the strict single-level hierarchy invariant:
	// sub-accounts can never create or manage grandchild accounts.
	ErrSubAccountNestingForbidden = infraerrors.Forbidden("SUB_ACCOUNT_NESTING_FORBIDDEN", "sub-accounts cannot create or manage nested sub-accounts")
	// ErrSubAccountParentInactive is returned when a disabled master account attempts sub-account mutations.
	ErrSubAccountParentInactive = infraerrors.Forbidden("SUB_ACCOUNT_PARENT_INACTIVE", "parent account is not active")
	// ErrSubAccountNotFound is returned for missing or non-owned sub-accounts to avoid leaking existence.
	ErrSubAccountNotFound = infraerrors.NotFound("SUB_ACCOUNT_NOT_FOUND", "sub-account not found")
	// ErrSubAccountGroupNotAllowed is returned when requested groups exceed parent permissions.
	ErrSubAccountGroupNotAllowed = infraerrors.BadRequest("SUB_ACCOUNT_GROUP_NOT_ALLOWED", "requested group is not permitted by parent account")
	// ErrSubAccountInsufficientBalance is returned when a transfer or reclaim exceeds available balance.
	ErrSubAccountInsufficientBalance = infraerrors.BadRequest("INSUFFICIENT_BALANCE", "insufficient balance for transfer")
)

// SubAccountTransferDirection identifies the direction of an atomic parent<->child balance transfer.
type SubAccountTransferDirection string

const (
	SubAccountTransferToChild   SubAccountTransferDirection = "to_child"
	SubAccountTransferFromChild SubAccountTransferDirection = "from_child"
)

// SubAccountUsageStats holds aggregated API usage metrics for a sub-account.
type SubAccountUsageStats struct {
	UserID        int64      `json:"user_id"`
	RequestCount  int64      `json:"request_count"`
	TotalTokens   int64      `json:"total_tokens"`
	TotalCost     float64    `json:"total_cost"`
	ActualCost    float64    `json:"actual_cost"`
	ActiveAPIKeys int64      `json:"active_api_keys"`
	LastUsedAt    *time.Time `json:"last_used_at,omitempty"`
}

// SubAccountItem is the master-facing view of a single child account.
// It intentionally omits credentials, TOTP secrets, and raw API keys.
type SubAccountItem struct {
	ID                   int64                `json:"id"`
	ParentUserID         int64                `json:"parent_user_id"`
	Email                string               `json:"email"`
	Username             string               `json:"username"`
	Notes                string               `json:"notes"`
	Status               string               `json:"status"`
	Balance              float64              `json:"balance"`
	FrozenBalance        float64              `json:"frozen_balance"`
	Concurrency          int                  `json:"concurrency"`
	RPMLimit             int                  `json:"rpm_limit"`
	AllowedGroups        []int64              `json:"allowed_groups"`
	RestrictPublicGroups bool                 `json:"restrict_public_groups"`
	LastLoginAt          *time.Time           `json:"last_login_at,omitempty"`
	LastActiveAt         *time.Time           `json:"last_active_at,omitempty"`
	CreatedAt            time.Time            `json:"created_at"`
	UpdatedAt            time.Time            `json:"updated_at"`
	Usage                SubAccountUsageStats `json:"usage"`
}

// SubAccountListSummary summarizes all sub-accounts under a master user.
type SubAccountListSummary struct {
	Period             string  `json:"period"`
	TotalCount         int     `json:"total_count"`
	ActiveCount        int     `json:"active_count"`
	DisabledCount      int     `json:"disabled_count"`
	ParentBalance      float64 `json:"parent_balance"`
	TotalChildBalance  float64 `json:"total_child_balance"`
	TotalRequests      int64   `json:"total_requests"`
	TotalTokens        int64   `json:"total_tokens"`
	TotalCost          float64 `json:"total_cost"`
	TotalActualCost    float64 `json:"total_actual_cost"`
	TotalActiveAPIKeys int64   `json:"total_active_api_keys"`
}

// SubAccountListResult bundles sub-account rows with rolled-up summary statistics.
type SubAccountListResult struct {
	Summary SubAccountListSummary `json:"summary"`
	Items   []SubAccountItem      `json:"items"`
}

// SubAccountTransferResult reports updated balances after an atomic transfer or reclaim.
type SubAccountTransferResult struct {
	Direction     SubAccountTransferDirection `json:"direction"`
	ParentUserID  int64                       `json:"parent_user_id"`
	ChildUserID   int64                       `json:"child_user_id"`
	Amount        float64                     `json:"amount"`
	ParentBalance float64                     `json:"parent_balance"`
	ChildBalance  float64                     `json:"child_balance"`
	Notes         string                      `json:"notes,omitempty"`
}

// CreateSubAccountInput carries validated parameters for creating a child login account.
type CreateSubAccountInput struct {
	Email          string   `json:"email"`
	Password       string   `json:"password"`
	Username       string   `json:"username"`
	Notes          string   `json:"notes"`
	Concurrency    *int     `json:"concurrency"`
	RPMLimit       *int     `json:"rpm_limit"`
	AllowedGroups  *[]int64 `json:"allowed_groups"`
	InitialBalance float64  `json:"initial_balance"`
}

// UpdateSubAccountInput carries mutable profile/permission fields for an owned child account.
type UpdateSubAccountInput struct {
	Username      *string  `json:"username"`
	Notes         *string  `json:"notes"`
	Concurrency   *int     `json:"concurrency"`
	RPMLimit      *int     `json:"rpm_limit"`
	AllowedGroups *[]int64 `json:"allowed_groups"`
}

// SubAccountRepository handles transactional storage and usage aggregation for tk_123.
type SubAccountRepository interface {
	ListByParentID(ctx context.Context, parentID int64) ([]User, error)
	CreateWithInitialTransfer(ctx context.Context, parentID int64, child *User, initialBalance float64, notes string) (*User, *SubAccountTransferResult, error)
	TransferAtomic(ctx context.Context, parentID, childID int64, direction SubAccountTransferDirection, amount float64, reclaimAll bool, notes string) (*SubAccountTransferResult, error)
	GetUsageStatsByUserIDs(ctx context.Context, userIDs []int64, since *time.Time) (map[int64]SubAccountUsageStats, error)
}

// SubAccountSessionRevoker revokes refresh tokens and MCP grants for a user.
type SubAccountSessionRevoker interface {
	RevokeAllUserTokens(ctx context.Context, userID int64) error
}

// SubAccountService implements single-level enterprise sub-account management (tk_123).
// It operates exclusively on standard users/redeem_codes/usage_logs rows and requires
// zero changes to the gateway request hot path.
type SubAccountService struct {
	userRepo             UserRepository
	groupRepo            GroupRepository
	subAccountRepo       SubAccountRepository
	apiKeyRepo           APIKeyRepository
	authCacheInvalidator APIKeyAuthCacheInvalidator
	sessionRevoker       SubAccountSessionRevoker
}

// NewSubAccountService constructs a SubAccountService.
func NewSubAccountService(
	userRepo UserRepository,
	groupRepo GroupRepository,
	subAccountRepo SubAccountRepository,
	apiKeyRepo APIKeyRepository,
	authCacheInvalidator APIKeyAuthCacheInvalidator,
	authService *AuthService,
) *SubAccountService {
	var revoker SubAccountSessionRevoker
	if authService != nil {
		revoker = authService
	}
	return &SubAccountService{
		userRepo:             userRepo,
		groupRepo:            groupRepo,
		subAccountRepo:       subAccountRepo,
		apiKeyRepo:           apiKeyRepo,
		authCacheInvalidator: authCacheInvalidator,
		sessionRevoker:       revoker,
	}
}

func (s *SubAccountService) ensureMasterCanManage(ctx context.Context, parentID int64) (*User, error) {
	if parentID <= 0 || s.userRepo == nil {
		return nil, ErrSubAccountManagementDisabled
	}
	parent, err := s.userRepo.GetByID(ctx, parentID)
	if err != nil {
		return nil, err
	}
	if parent.ParentUserID != nil {
		return nil, ErrSubAccountNestingForbidden
	}
	if !parent.SubAccountManagementEnabled {
		return nil, ErrSubAccountManagementDisabled
	}
	if !parent.IsActive() {
		return nil, ErrSubAccountParentInactive
	}
	return parent, nil
}

func (s *SubAccountService) loadOwnedChild(ctx context.Context, parentID, childID int64) (*User, error) {
	if childID <= 0 || childID == parentID {
		return nil, ErrSubAccountNotFound
	}
	child, err := s.userRepo.GetByID(ctx, childID)
	if err != nil {
		return nil, ErrSubAccountNotFound
	}
	if child.ParentUserID == nil || *child.ParentUserID != parentID {
		return nil, ErrSubAccountNotFound
	}
	return child, nil
}

// resolveChildGroups validates that requested groups strictly narrow (never widen)
// the master account's accessible groups. Returns normalized group IDs and whether
// restrict_public_groups must be forced true on the child account.
func (s *SubAccountService) resolveChildGroups(ctx context.Context, parent *User, requested *[]int64) ([]int64, bool, error) {
	parentAllowed := make(map[int64]bool, len(parent.AllowedGroups))
	for _, gid := range parent.AllowedGroups {
		if gid > 0 {
			parentAllowed[gid] = true
		}
	}

	// Default when omitted on create.
	if requested == nil {
		if parent.RestrictPublicGroups {
			inherited := dedupePositiveGroupIDs(parent.AllowedGroups)
			return inherited, true, nil
		}
		return nil, false, nil
	}

	ids, err := validateAndDedupeGroupIDs(*requested)
	if err != nil {
		return nil, false, err
	}

	// Empty list means no explicitly granted groups.
	if len(ids) == 0 {
		if parent.RestrictPublicGroups {
			return []int64{}, true, nil
		}
		return []int64{}, false, nil
	}

	for _, gid := range ids {
		if s.groupRepo != nil {
			g, err := s.groupRepo.GetByID(ctx, gid)
			if err != nil || g == nil || g.Status != StatusActive {
				return nil, false, fmt.Errorf("%w: group %d", ErrSubAccountGroupNotAllowed, gid)
			}
			if !parent.CanBindGroup(g.ID, g.IsExclusive) {
				return nil, false, fmt.Errorf("%w: group %d", ErrSubAccountGroupNotAllowed, gid)
			}
		} else if (parent.RestrictPublicGroups || len(parentAllowed) > 0) && !parentAllowed[gid] {
			return nil, false, fmt.Errorf("%w: group %d", ErrSubAccountGroupNotAllowed, gid)
		}
	}

	// Always pin restrict_public_groups=true when explicit allowed_groups are assigned
	// so the child can never implicitly access groups outside the granted subset.
	return ids, true, nil
}

func validateAndDedupeGroupIDs(raw []int64) ([]int64, error) {
	seen := make(map[int64]struct{}, len(raw))
	out := make([]int64, 0, len(raw))
	for _, gid := range raw {
		if gid <= 0 {
			return nil, infraerrors.BadRequest("INVALID_GROUP_ID", "allowed_groups entries must be positive integers")
		}
		if _, ok := seen[gid]; ok {
			continue
		}
		seen[gid] = struct{}{}
		out = append(out, gid)
	}
	return out, nil
}

func dedupePositiveGroupIDs(raw []int64) []int64 {
	seen := make(map[int64]struct{}, len(raw))
	out := make([]int64, 0, len(raw))
	for _, gid := range raw {
		if gid <= 0 {
			continue
		}
		if _, ok := seen[gid]; ok {
			continue
		}
		seen[gid] = struct{}{}
		out = append(out, gid)
	}
	return out
}

func normalizeSubAccountEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" {
		return "", infraerrors.BadRequest("INVALID_EMAIL", "email is required")
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || !strings.EqualFold(addr.Address, email) || !strings.Contains(email, "@") {
		return "", infraerrors.BadRequest("INVALID_EMAIL", "email address is invalid")
	}
	return email, nil
}

func validateSubAccountPassword(raw string) error {
	if len(raw) < subAccountMinPassword {
		return infraerrors.BadRequest("INVALID_PASSWORD", fmt.Sprintf("password must be at least %d characters", subAccountMinPassword))
	}
	if len(raw) > subAccountMaxPassword {
		return infraerrors.BadRequest("INVALID_PASSWORD", fmt.Sprintf("password must be at most %d characters", subAccountMaxPassword))
	}
	return nil
}

func validateSubAccountAmount(amount float64, allowZero bool) (float64, error) {
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return 0, infraerrors.BadRequest("INVALID_AMOUNT", "amount must be a finite number")
	}
	rounded := math.Round(amount*1e8) / 1e8
	if allowZero {
		if rounded < 0 {
			return 0, infraerrors.BadRequest("INVALID_AMOUNT", "amount must be non-negative")
		}
		return rounded, nil
	}
	if rounded <= 0 {
		return 0, infraerrors.BadRequest("INVALID_AMOUNT", "amount must be greater than zero")
	}
	return rounded, nil
}

func resolveSubAccountPeriod(period string) (string, *time.Time) {
	now := time.Now().UTC()
	switch strings.ToLower(strings.TrimSpace(period)) {
	case "today", "day":
		t := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		return "today", &t
	case "week", "7d":
		t := now.AddDate(0, 0, -7)
		return "week", &t
	case "all":
		return "all", nil
	case "", "month", "30d":
		t := now.AddDate(0, 0, -30)
		return subAccountDefaultPeriod, &t
	default:
		t := now.AddDate(0, 0, -30)
		return subAccountDefaultPeriod, &t
	}
}

func (s *SubAccountService) invalidateUserAuthCache(ctx context.Context, userID int64) {
	if s.authCacheInvalidator == nil || userID <= 0 {
		return
	}
	s.authCacheInvalidator.InvalidateAuthCacheByUserID(ctx, userID)
}

func (s *SubAccountService) invalidateSubAccountCacheAndSessions(ctx context.Context, childID int64, revokeSessions bool) {
	if s.authCacheInvalidator != nil && s.apiKeyRepo != nil {
		// Evict every per-key auth cache entry so disabled sub-account keys fail immediately.
		const pageSize = 1000
		for page := 1; ; page++ {
			keys, result, err := s.apiKeyRepo.ListByUserID(ctx, childID, pagination.PaginationParams{
				Page:      page,
				PageSize:  pageSize,
				SortBy:    "id",
				SortOrder: pagination.SortOrderAsc,
			}, APIKeyListFilters{})
			if err != nil {
				logger.LegacyPrintf("service.sub_account", "failed to list api keys for cache eviction sub-account=%d: %v", childID, err)
				break
			}
			for _, k := range keys {
				if trimmed := strings.TrimSpace(k.Key); trimmed != "" {
					s.authCacheInvalidator.InvalidateAuthCacheByKey(ctx, trimmed)
				}
			}
			if result == nil || int64(page*pageSize) >= result.Total || len(keys) < pageSize {
				break
			}
		}
	}
	s.invalidateUserAuthCache(ctx, childID)
	if revokeSessions && s.sessionRevoker != nil {
		if err := s.sessionRevoker.RevokeAllUserTokens(ctx, childID); err != nil {
			logger.LegacyPrintf("service.sub_account", "failed to revoke sessions for sub-account=%d: %v", childID, err)
		}
	}
}

// CreateSubAccount creates a single-level enterprise sub-account with zero signup bonus,
// disabled affiliate/trust gates, narrowed allowed_groups, and optional atomic initial balance transfer.
func (s *SubAccountService) CreateSubAccount(ctx context.Context, parentID int64, input CreateSubAccountInput) (*SubAccountItem, *SubAccountTransferResult, error) {
	parent, err := s.ensureMasterCanManage(ctx, parentID)
	if err != nil {
		return nil, nil, err
	}
	email, err := normalizeSubAccountEmail(input.Email)
	if err != nil {
		return nil, nil, err
	}
	if err := validateSubAccountPassword(input.Password); err != nil {
		return nil, nil, err
	}
	initialBalance, err := validateSubAccountAmount(input.InitialBalance, true)
	if err != nil {
		return nil, nil, err
	}
	if initialBalance > 0 && parent.Balance < initialBalance {
		return nil, nil, ErrSubAccountInsufficientBalance
	}

	allowedGroups, restrictPublicGroups, err := s.resolveChildGroups(ctx, parent, input.AllowedGroups)
	if err != nil {
		return nil, nil, err
	}

	concurrency := 5
	if parent.Concurrency > 0 && parent.Concurrency < concurrency {
		concurrency = parent.Concurrency
	}
	if input.Concurrency != nil {
		if *input.Concurrency < 0 {
			return nil, nil, infraerrors.BadRequest("INVALID_CONCURRENCY", "concurrency must be non-negative")
		}
		if parent.Concurrency > 0 && (*input.Concurrency == 0 || *input.Concurrency > parent.Concurrency) {
			return nil, nil, infraerrors.BadRequest("INVALID_CONCURRENCY", "sub-account concurrency cannot exceed parent account limit")
		}
		concurrency = *input.Concurrency
	}
	rpmLimit := parent.RPMLimit
	if rpmLimit < 0 {
		rpmLimit = 0
	}
	if input.RPMLimit != nil {
		if *input.RPMLimit < 0 {
			return nil, nil, infraerrors.BadRequest("INVALID_RPM_LIMIT", "rpm_limit must be non-negative")
		}
		if parent.RPMLimit > 0 && (*input.RPMLimit == 0 || *input.RPMLimit > parent.RPMLimit) {
			return nil, nil, infraerrors.BadRequest("INVALID_RPM_LIMIT", "sub-account rpm_limit cannot exceed parent account limit")
		}
		rpmLimit = *input.RPMLimit
	}

	now := time.Now().UTC()
	parentIDCopy := parent.ID
	child := &User{
		Email:                       email,
		Username:                    strings.TrimSpace(input.Username),
		Notes:                       strings.TrimSpace(input.Notes),
		Role:                        RoleUser,
		Balance:                     0, // Strictly zero public signup bonus.
		TotalRecharged:              0,
		Concurrency:                 concurrency,
		RPMLimit:                    rpmLimit,
		Status:                      StatusActive,
		AllowedGroups:               allowedGroups,
		RestrictPublicGroups:        restrictPublicGroups,
		SignupSource:                "email",
		QACaptureEnabled:            parent.QACaptureEnabled,
		TrustReportEnabled:          false,
		AffiliateEnabled:            false,
		EmailVerificationRequired:   false,
		EmailVerifiedAt:             &now,
		ParentUserID:                &parentIDCopy,
		SubAccountManagementEnabled: false,
	}
	if err := child.SetPassword(input.Password); err != nil {
		return nil, nil, err
	}

	created, transfer, err := s.subAccountRepo.CreateWithInitialTransfer(ctx, parent.ID, child, initialBalance, strings.TrimSpace(input.Notes))
	if err != nil {
		return nil, nil, err
	}

	if transfer != nil {
		s.invalidateUserAuthCache(ctx, parent.ID)
	}
	s.invalidateUserAuthCache(ctx, created.ID)

	item := buildSubAccountItem(created, SubAccountUsageStats{UserID: created.ID})
	return &item, transfer, nil
}

// ListSubAccounts lists every non-deleted child account belonging to parentID with usage stats.
func (s *SubAccountService) ListSubAccounts(ctx context.Context, parentID int64, period string) (*SubAccountListResult, error) {
	parent, err := s.ensureMasterCanManage(ctx, parentID)
	if err != nil {
		return nil, err
	}
	normPeriod, since := resolveSubAccountPeriod(period)
	children, err := s.subAccountRepo.ListByParentID(ctx, parent.ID)
	if err != nil {
		return nil, err
	}

	childIDs := make([]int64, 0, len(children))
	for i := range children {
		childIDs = append(childIDs, children[i].ID)
	}

	var statsByUser map[int64]SubAccountUsageStats
	if len(childIDs) > 0 {
		statsByUser, err = s.subAccountRepo.GetUsageStatsByUserIDs(ctx, childIDs, since)
		if err != nil {
			return nil, err
		}
	}

	items := make([]SubAccountItem, 0, len(children))
	summary := SubAccountListSummary{
		Period:        normPeriod,
		TotalCount:    len(children),
		ParentBalance: parent.Balance,
	}
	for i := range children {
		c := &children[i]
		stats := statsByUser[c.ID]
		stats.UserID = c.ID
		items = append(items, buildSubAccountItem(c, stats))
		if c.Status == StatusActive {
			summary.ActiveCount++
		} else {
			summary.DisabledCount++
		}
		summary.TotalChildBalance += c.Balance
		summary.TotalRequests += stats.RequestCount
		summary.TotalTokens += stats.TotalTokens
		summary.TotalCost += stats.TotalCost
		summary.TotalActualCost += stats.ActualCost
		summary.TotalActiveAPIKeys += stats.ActiveAPIKeys
	}
	summary.TotalChildBalance = math.Round(summary.TotalChildBalance*1e8) / 1e8

	return &SubAccountListResult{
		Summary: summary,
		Items:   items,
	}, nil
}

// GetSubAccount returns a single owned sub-account with aggregated usage stats.
func (s *SubAccountService) GetSubAccount(ctx context.Context, parentID, childID int64, period string) (*SubAccountItem, error) {
	if _, err := s.ensureMasterCanManage(ctx, parentID); err != nil {
		return nil, err
	}
	child, err := s.loadOwnedChild(ctx, parentID, childID)
	if err != nil {
		return nil, err
	}
	_, since := resolveSubAccountPeriod(period)
	statsByUser, err := s.subAccountRepo.GetUsageStatsByUserIDs(ctx, []int64{child.ID}, since)
	if err != nil {
		return nil, err
	}
	stats := statsByUser[child.ID]
	stats.UserID = child.ID
	item := buildSubAccountItem(child, stats)
	return &item, nil
}

// UpdateSubAccount updates mutable profile fields and/or narrows allowed_groups on an owned child account.
func (s *SubAccountService) UpdateSubAccount(ctx context.Context, parentID, childID int64, input UpdateSubAccountInput) (*SubAccountItem, error) {
	parent, err := s.ensureMasterCanManage(ctx, parentID)
	if err != nil {
		return nil, err
	}
	child, err := s.loadOwnedChild(ctx, parentID, childID)
	if err != nil {
		return nil, err
	}

	var fields UserUpdateFields
	if input.Username != nil {
		child.Username = strings.TrimSpace(*input.Username)
		fields.Username = true
	}
	if input.Notes != nil {
		child.Notes = strings.TrimSpace(*input.Notes)
		fields.Notes = true
	}
	if input.Concurrency != nil {
		if *input.Concurrency < 0 {
			return nil, infraerrors.BadRequest("INVALID_CONCURRENCY", "concurrency must be non-negative")
		}
		if parent.Concurrency > 0 && (*input.Concurrency == 0 || *input.Concurrency > parent.Concurrency) {
			return nil, infraerrors.BadRequest("INVALID_CONCURRENCY", "sub-account concurrency cannot exceed parent account limit")
		}
		child.Concurrency = *input.Concurrency
		fields.Concurrency = true
	}
	if input.RPMLimit != nil {
		if *input.RPMLimit < 0 {
			return nil, infraerrors.BadRequest("INVALID_RPM_LIMIT", "rpm_limit must be non-negative")
		}
		if parent.RPMLimit > 0 && (*input.RPMLimit == 0 || *input.RPMLimit > parent.RPMLimit) {
			return nil, infraerrors.BadRequest("INVALID_RPM_LIMIT", "sub-account rpm_limit cannot exceed parent account limit")
		}
		child.RPMLimit = *input.RPMLimit
		fields.RPMLimit = true
	}
	if input.AllowedGroups != nil {
		allowedGroups, restrictPublicGroups, err := s.resolveChildGroups(ctx, parent, input.AllowedGroups)
		if err != nil {
			return nil, err
		}
		child.AllowedGroups = allowedGroups
		child.RestrictPublicGroups = restrictPublicGroups
		fields.AllowedGroups = true
		fields.RestrictPublicGroups = true
	}

	if !fields.IsEmpty() {
		if err := s.userRepo.Update(ctx, child, fields); err != nil {
			return nil, err
		}
		s.invalidateUserAuthCache(ctx, child.ID)
	}

	item := buildSubAccountItem(child, SubAccountUsageStats{UserID: child.ID})
	return &item, nil
}

// SetSubAccountStatus toggles an owned child account between active and disabled.
// Disabling immediately evicts API key auth caches and revokes active sessions.
func (s *SubAccountService) SetSubAccountStatus(ctx context.Context, parentID, childID int64, status string) (*SubAccountItem, error) {
	if _, err := s.ensureMasterCanManage(ctx, parentID); err != nil {
		return nil, err
	}
	normStatus := strings.ToLower(strings.TrimSpace(status))
	if normStatus != StatusActive && normStatus != StatusDisabled {
		return nil, infraerrors.BadRequest("INVALID_STATUS", "status must be active or disabled")
	}
	child, err := s.loadOwnedChild(ctx, parentID, childID)
	if err != nil {
		return nil, err
	}
	if child.Status != normStatus {
		child.Status = normStatus
		if err := s.userRepo.Update(ctx, child, UserUpdateFields{Status: true}); err != nil {
			return nil, err
		}
	}
	s.invalidateSubAccountCacheAndSessions(ctx, child.ID, normStatus == StatusDisabled)
	item := buildSubAccountItem(child, SubAccountUsageStats{UserID: child.ID})
	return &item, nil
}

// ResetSubAccountPassword replaces an owned child account's password hash and revokes active sessions.
func (s *SubAccountService) ResetSubAccountPassword(ctx context.Context, parentID, childID int64, newPassword string) error {
	if _, err := s.ensureMasterCanManage(ctx, parentID); err != nil {
		return err
	}
	if err := validateSubAccountPassword(newPassword); err != nil {
		return err
	}
	child, err := s.loadOwnedChild(ctx, parentID, childID)
	if err != nil {
		return err
	}
	if err := child.SetPassword(newPassword); err != nil {
		return err
	}
	if err := s.userRepo.Update(ctx, child, UserUpdateFields{PasswordHash: true}); err != nil {
		return err
	}
	s.invalidateSubAccountCacheAndSessions(ctx, child.ID, true)
	return nil
}

// TransferBalance atomically moves funds from master to an owned child account.
func (s *SubAccountService) TransferBalance(ctx context.Context, parentID, childID int64, amount float64, notes string) (*SubAccountTransferResult, error) {
	if _, err := s.ensureMasterCanManage(ctx, parentID); err != nil {
		return nil, err
	}
	if _, err := s.loadOwnedChild(ctx, parentID, childID); err != nil {
		return nil, err
	}
	validated, err := validateSubAccountAmount(amount, false)
	if err != nil {
		return nil, err
	}
	res, err := s.subAccountRepo.TransferAtomic(ctx, parentID, childID, SubAccountTransferToChild, validated, false, strings.TrimSpace(notes))
	if err != nil {
		return nil, err
	}
	s.invalidateUserAuthCache(ctx, parentID)
	s.invalidateUserAuthCache(ctx, childID)
	return res, nil
}

// ReclaimBalance atomically moves funds from an owned child account back to master.
// When reclaimAll is true, the child's entire current balance is reclaimed under row lock.
func (s *SubAccountService) ReclaimBalance(ctx context.Context, parentID, childID int64, amount float64, reclaimAll bool, notes string) (*SubAccountTransferResult, error) {
	if _, err := s.ensureMasterCanManage(ctx, parentID); err != nil {
		return nil, err
	}
	if _, err := s.loadOwnedChild(ctx, parentID, childID); err != nil {
		return nil, err
	}
	var validated float64
	if !reclaimAll {
		var err error
		validated, err = validateSubAccountAmount(amount, false)
		if err != nil {
			return nil, err
		}
	}
	res, err := s.subAccountRepo.TransferAtomic(ctx, parentID, childID, SubAccountTransferFromChild, validated, reclaimAll, strings.TrimSpace(notes))
	if err != nil {
		return nil, err
	}
	s.invalidateUserAuthCache(ctx, parentID)
	s.invalidateUserAuthCache(ctx, childID)
	return res, nil
}

// GetUsageSummary returns the rolled-up summary across all owned sub-accounts for the given period.
func (s *SubAccountService) GetUsageSummary(ctx context.Context, parentID int64, period string) (*SubAccountListSummary, error) {
	list, err := s.ListSubAccounts(ctx, parentID, period)
	if err != nil {
		return nil, err
	}
	return &list.Summary, nil
}

func buildSubAccountItem(u *User, stats SubAccountUsageStats) SubAccountItem {
	var parentID int64
	if u.ParentUserID != nil {
		parentID = *u.ParentUserID
	}
	allowed := append([]int64(nil), u.AllowedGroups...)
	if allowed == nil {
		allowed = []int64{}
	}
	return SubAccountItem{
		ID:                   u.ID,
		ParentUserID:         parentID,
		Email:                u.Email,
		Username:             u.Username,
		Notes:                u.Notes,
		Status:               u.Status,
		Balance:              u.Balance,
		FrozenBalance:        u.FrozenBalance,
		Concurrency:          u.Concurrency,
		RPMLimit:             u.RPMLimit,
		AllowedGroups:        allowed,
		RestrictPublicGroups: u.RestrictPublicGroups,
		LastLoginAt:          u.LastLoginAt,
		LastActiveAt:         u.LastActiveAt,
		CreatedAt:            u.CreatedAt,
		UpdatedAt:            u.UpdatedAt,
		Usage:                stats,
	}
}
