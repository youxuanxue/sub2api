//go:build unit

package service

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

type fakeSubAccountUserRepo struct {
	UserRepository
	users   map[int64]*User
	updated []UserUpdateFields
}

func (f *fakeSubAccountUserRepo) GetByID(_ context.Context, id int64) (*User, error) {
	u, ok := f.users[id]
	if !ok {
		return nil, ErrUserNotFound
	}
	cp := *u
	cp.AllowedGroups = append([]int64(nil), u.AllowedGroups...)
	return &cp, nil
}

func (f *fakeSubAccountUserRepo) Update(_ context.Context, u *User, fields UserUpdateFields) error {
	cp := *u
	cp.AllowedGroups = append([]int64(nil), u.AllowedGroups...)
	f.users[u.ID] = &cp
	f.updated = append(f.updated, fields)
	return nil
}

type fakeSubAccountGroupRepo struct {
	GroupRepository
	groups map[int64]*Group
}

func (f *fakeSubAccountGroupRepo) GetByID(_ context.Context, id int64) (*Group, error) {
	g, ok := f.groups[id]
	if !ok {
		return nil, ErrGroupNotFound
	}
	cp := *g
	return &cp, nil
}

type fakeSubAccountRepo struct {
	users      map[int64]*User
	nextID     int64
	usageStats map[int64]SubAccountUsageStats
	lastSince  *time.Time
	lastTx     struct {
		parentID   int64
		childID    int64
		direction  SubAccountTransferDirection
		amount     float64
		reclaimAll bool
		notes      string
	}
}

func (f *fakeSubAccountRepo) ListByParentID(_ context.Context, parentID int64) ([]User, error) {
	var out []User
	for _, u := range f.users {
		if u.ParentUserID != nil && *u.ParentUserID == parentID && u.DeletedAt == nil {
			out = append(out, *u)
		}
	}
	return out, nil
}

func (f *fakeSubAccountRepo) CreateWithInitialTransfer(_ context.Context, parentID int64, child *User, initialBalance float64, notes string) (*User, *SubAccountTransferResult, error) {
	parent := f.users[parentID]
	if parent == nil {
		return nil, nil, ErrUserNotFound
	}
	if parent.ParentUserID != nil {
		return nil, nil, ErrSubAccountNestingForbidden
	}
	if !parent.SubAccountManagementEnabled {
		return nil, nil, ErrSubAccountManagementDisabled
	}
	if initialBalance > 0 && parent.Balance < initialBalance {
		return nil, nil, ErrSubAccountInsufficientBalance
	}

	f.nextID++
	created := *child
	created.ID = f.nextID
	created.Balance = 0
	created.CreatedAt = time.Now().UTC()
	created.UpdatedAt = created.CreatedAt
	f.users[created.ID] = &created

	var transfer *SubAccountTransferResult
	if initialBalance > 0 {
		parent.Balance = math.Round((parent.Balance-initialBalance)*1e8) / 1e8
		created.Balance = initialBalance
		f.users[created.ID] = &created
		transfer = &SubAccountTransferResult{
			Direction:     SubAccountTransferToChild,
			ParentUserID:  parentID,
			ChildUserID:   created.ID,
			Amount:        initialBalance,
			ParentBalance: parent.Balance,
			ChildBalance:  created.Balance,
			Notes:         notes,
		}
	}
	cp := created
	return &cp, transfer, nil
}

func (f *fakeSubAccountRepo) TransferAtomic(_ context.Context, parentID, childID int64, direction SubAccountTransferDirection, amount float64, reclaimAll bool, notes string) (*SubAccountTransferResult, error) {
	f.lastTx.parentID = parentID
	f.lastTx.childID = childID
	f.lastTx.direction = direction
	f.lastTx.amount = amount
	f.lastTx.reclaimAll = reclaimAll
	f.lastTx.notes = notes

	parent := f.users[parentID]
	child := f.users[childID]
	if parent == nil || child == nil || child.ParentUserID == nil || *child.ParentUserID != parentID {
		return nil, ErrSubAccountNotFound
	}
	effective := amount
	if direction == SubAccountTransferToChild {
		if parent.Balance < effective {
			return nil, ErrSubAccountInsufficientBalance
		}
		parent.Balance = math.Round((parent.Balance-effective)*1e8) / 1e8
		child.Balance = math.Round((child.Balance+effective)*1e8) / 1e8
	} else {
		if reclaimAll {
			effective = math.Round(child.Balance*1e8) / 1e8
			if effective <= 0 {
				return nil, ErrSubAccountInsufficientBalance
			}
			child.Balance = 0
		} else {
			if child.Balance < effective {
				return nil, ErrSubAccountInsufficientBalance
			}
			child.Balance = math.Round((child.Balance-effective)*1e8) / 1e8
		}
		parent.Balance = math.Round((parent.Balance+effective)*1e8) / 1e8
	}
	return &SubAccountTransferResult{
		Direction:     direction,
		ParentUserID:  parentID,
		ChildUserID:   childID,
		Amount:        effective,
		ParentBalance: parent.Balance,
		ChildBalance:  child.Balance,
		Notes:         notes,
	}, nil
}

func (f *fakeSubAccountRepo) GetUsageStatsByUserIDs(_ context.Context, userIDs []int64, since *time.Time) (map[int64]SubAccountUsageStats, error) {
	f.lastSince = since
	out := make(map[int64]SubAccountUsageStats, len(userIDs))
	for _, id := range userIDs {
		if s, ok := f.usageStats[id]; ok {
			out[id] = s
		}
	}
	return out, nil
}

type fakeSubAccountAPIKeyRepo struct {
	APIKeyRepository
	keysByUser map[int64][]APIKey
}

func (f *fakeSubAccountAPIKeyRepo) ListByUserID(_ context.Context, userID int64, _ pagination.PaginationParams, _ APIKeyListFilters) ([]APIKey, *pagination.PaginationResult, error) {
	keys := f.keysByUser[userID]
	return keys, &pagination.PaginationResult{Total: int64(len(keys))}, nil
}

type fakeSubAccountCacheInvalidator struct {
	invalidatedUsers []int64
	invalidatedKeys  []string
}

func (f *fakeSubAccountCacheInvalidator) InvalidateAuthCacheByKey(_ context.Context, key string) {
	f.invalidatedKeys = append(f.invalidatedKeys, key)
}

func (f *fakeSubAccountCacheInvalidator) InvalidateAuthCacheByUserID(_ context.Context, userID int64) {
	f.invalidatedUsers = append(f.invalidatedUsers, userID)
}

func (f *fakeSubAccountCacheInvalidator) InvalidateAuthCacheByGroupID(_ context.Context, _ int64) {}

type fakeSessionRevoker struct {
	revokedUsers []int64
}

func (f *fakeSessionRevoker) RevokeAllUserTokens(_ context.Context, userID int64) error {
	f.revokedUsers = append(f.revokedUsers, userID)
	return nil
}

func newTestSubAccountFixture() (*SubAccountService, *fakeSubAccountUserRepo, *fakeSubAccountRepo, *fakeSubAccountCacheInvalidator, *fakeSessionRevoker) {
	parentID := int64(10)
	otherParentID := int64(20)
	childID := int64(101)
	otherChildID := int64(201)

	users := map[int64]*User{
		parentID: {
			ID:                          parentID,
			Email:                       "master@corp.test",
			Role:                        RoleUser,
			Status:                      StatusActive,
			Balance:                     100,
			Concurrency:                 20,
			AllowedGroups:               []int64{1, 2},
			RestrictPublicGroups:        true,
			SubAccountManagementEnabled: true,
		},
		otherParentID: {
			ID:                          otherParentID,
			Email:                       "other@corp.test",
			Role:                        RoleUser,
			Status:                      StatusActive,
			Balance:                     50,
			SubAccountManagementEnabled: true,
		},
		childID: {
			ID:                   childID,
			ParentUserID:         &parentID,
			Email:                "alice@corp.test",
			Role:                 RoleUser,
			Status:               StatusActive,
			Balance:              12.5,
			AllowedGroups:        []int64{1},
			RestrictPublicGroups: true,
		},
		otherChildID: {
			ID:           otherChildID,
			ParentUserID: &otherParentID,
			Email:        "mallory@other.test",
			Role:         RoleUser,
			Status:       StatusActive,
			Balance:      5,
		},
		30: {
			ID:                          30,
			Email:                       "retail@corp.test",
			Role:                        RoleUser,
			Status:                      StatusActive,
			Balance:                     10,
			SubAccountManagementEnabled: false,
		},
		31: {
			ID:                          31,
			ParentUserID:                &parentID,
			Email:                       "nested-attempt@corp.test",
			Role:                        RoleUser,
			Status:                      StatusActive,
			SubAccountManagementEnabled: true, // Even if misconfigured, must still reject nesting!
		},
		32: {
			ID:                          32,
			Email:                       "disabled-master@corp.test",
			Role:                        RoleUser,
			Status:                      StatusDisabled,
			SubAccountManagementEnabled: true,
		},
	}

	userRepo := &fakeSubAccountUserRepo{users: users}
	groupRepo := &fakeSubAccountGroupRepo{groups: map[int64]*Group{
		1: {ID: 1, Name: "group-1", Status: StatusActive, IsExclusive: true},
		2: {ID: 2, Name: "group-2", Status: StatusActive, IsExclusive: false},
		3: {ID: 3, Name: "group-3", Status: StatusActive, IsExclusive: true},
		4: {ID: 4, Name: "group-4-inactive", Status: StatusDisabled, IsExclusive: false},
	}}
	subRepo := &fakeSubAccountRepo{
		users:  users,
		nextID: 1000,
		usageStats: map[int64]SubAccountUsageStats{
			childID: {UserID: childID, RequestCount: 15, TotalTokens: 4200, TotalCost: 1.5, ActualCost: 0.45, ActiveAPIKeys: 2},
		},
	}
	keyRepo := &fakeSubAccountAPIKeyRepo{keysByUser: map[int64][]APIKey{
		childID: {{ID: 1, Key: "sk-child-key-1"}, {ID: 2, Key: "sk-child-key-2"}},
	}}
	invalidator := &fakeSubAccountCacheInvalidator{}
	revoker := &fakeSessionRevoker{}
	svc := &SubAccountService{
		userRepo:             userRepo,
		groupRepo:            groupRepo,
		subAccountRepo:       subRepo,
		apiKeyRepo:           keyRepo,
		authCacheInvalidator: invalidator,
		sessionRevoker:       revoker,
	}
	return svc, userRepo, subRepo, invalidator, revoker
}

func TestSubAccountService_SingleLevelGuards(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, _ := newTestSubAccountFixture()

	_, err := svc.ListSubAccounts(ctx, 30, "month")
	require.True(t, errors.Is(err, ErrSubAccountManagementDisabled))

	_, _, err = svc.CreateSubAccount(ctx, 31, CreateSubAccountInput{Email: "grandchild@corp.test", Password: "password123"})
	require.True(t, errors.Is(err, ErrSubAccountNestingForbidden))

	_, err = svc.ListSubAccounts(ctx, 32, "month")
	require.True(t, errors.Is(err, ErrSubAccountParentInactive))
}

func TestSubAccountService_CreateZeroBonusAndGroupNarrowing(t *testing.T) {
	ctx := context.Background()
	svc, userRepo, _, invalidator, _ := newTestSubAccountFixture()

	// Exceeding parent's allowed_groups must fail.
	groups := []int64{1, 3}
	_, _, err := svc.CreateSubAccount(ctx, 10, CreateSubAccountInput{
		Email:         "bob@corp.test",
		Password:      "secret123",
		AllowedGroups: &groups,
	})
	require.ErrorIs(t, err, ErrSubAccountGroupNotAllowed)

	// Valid narrowed subset with deduplication + initial balance transfer.
	validGroups := []int64{1, 1}
	item, transfer, err := svc.CreateSubAccount(ctx, 10, CreateSubAccountInput{
		Email:          "BOB@CORP.TEST",
		Password:       "secret123",
		Username:       "Bob",
		Notes:          "R&D seat",
		AllowedGroups:  &validGroups,
		InitialBalance: 25.5,
	})
	require.NoError(t, err)
	require.NotNil(t, item)
	require.NotNil(t, transfer)
	require.Equal(t, "bob@corp.test", item.Email)
	require.Equal(t, int64(10), item.ParentUserID)
	require.Equal(t, []int64{1}, item.AllowedGroups)
	require.True(t, item.RestrictPublicGroups)
	require.Equal(t, 25.5, item.Balance)
	require.Equal(t, 74.5, transfer.ParentBalance)

	created := userRepo.users[item.ID]
	require.False(t, created.AffiliateEnabled)
	require.False(t, created.TrustReportEnabled)
	require.False(t, created.SubAccountManagementEnabled)
	require.Equal(t, 0.0, created.TotalRecharged)
	require.True(t, created.CheckPassword("secret123"))
	require.Contains(t, invalidator.invalidatedUsers, int64(10))
	require.Contains(t, invalidator.invalidatedUsers, item.ID)

	// Zero initial balance creates strictly 0-balance child (no signup bonus).
	zeroItem, zeroTx, err := svc.CreateSubAccount(ctx, 10, CreateSubAccountInput{
		Email:    "zero@corp.test",
		Password: "secret123",
	})
	require.NoError(t, err)
	require.Nil(t, zeroTx)
	require.Equal(t, 0.0, zeroItem.Balance)
	require.Equal(t, []int64{1, 2}, zeroItem.AllowedGroups)
	require.True(t, zeroItem.RestrictPublicGroups)
}

func TestSubAccountService_CrossTenantIsolation(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, _ := newTestSubAccountFixture()

	_, err := svc.GetSubAccount(ctx, 10, 201, "month")
	require.ErrorIs(t, err, ErrSubAccountNotFound)

	_, err = svc.GetSubAccount(ctx, 10, 10, "month")
	require.ErrorIs(t, err, ErrSubAccountNotFound)

	_, err = svc.TransferBalance(ctx, 10, 201, 5, "")
	require.ErrorIs(t, err, ErrSubAccountNotFound)

	_, err = svc.ReclaimBalance(ctx, 10, 201, 1, false, "")
	require.ErrorIs(t, err, ErrSubAccountNotFound)

	_, err = svc.SetSubAccountStatus(ctx, 10, 201, StatusDisabled)
	require.ErrorIs(t, err, ErrSubAccountNotFound)

	err = svc.ResetSubAccountPassword(ctx, 10, 201, "newpass123")
	require.ErrorIs(t, err, ErrSubAccountNotFound)
}

func TestSubAccountService_TransferAndReclaimValidation(t *testing.T) {
	ctx := context.Background()
	svc, _, subRepo, invalidator, _ := newTestSubAccountFixture()

	_, err := svc.TransferBalance(ctx, 10, 101, 0, "")
	require.Error(t, err)
	_, err = svc.TransferBalance(ctx, 10, 101, math.NaN(), "")
	require.Error(t, err)
	_, err = svc.TransferBalance(ctx, 10, 101, 999, "")
	require.ErrorIs(t, err, ErrSubAccountInsufficientBalance)

	txOut, err := svc.TransferBalance(ctx, 10, 101, 10, "monthly topup")
	require.NoError(t, err)
	require.Equal(t, 90.0, txOut.ParentBalance)
	require.Equal(t, 22.5, txOut.ChildBalance)
	require.Contains(t, invalidator.invalidatedUsers, int64(10))
	require.Contains(t, invalidator.invalidatedUsers, int64(101))

	txIn, err := svc.ReclaimBalance(ctx, 10, 101, 0, true, "end of project")
	require.NoError(t, err)
	require.True(t, subRepo.lastTx.reclaimAll)
	require.Equal(t, 22.5, txIn.Amount)
	require.Equal(t, 112.5, txIn.ParentBalance)
	require.Equal(t, 0.0, txIn.ChildBalance)
}

func TestSubAccountService_DisableAndResetPasswordInvalidateCacheAndSessions(t *testing.T) {
	ctx := context.Background()
	svc, userRepo, _, invalidator, revoker := newTestSubAccountFixture()

	item, err := svc.SetSubAccountStatus(ctx, 10, 101, StatusDisabled)
	require.NoError(t, err)
	require.Equal(t, StatusDisabled, item.Status)
	require.ElementsMatch(t, []string{"sk-child-key-1", "sk-child-key-2"}, invalidator.invalidatedKeys)
	require.Contains(t, invalidator.invalidatedUsers, int64(101))
	require.Contains(t, revoker.revokedUsers, int64(101))

	err = svc.ResetSubAccountPassword(ctx, 10, 101, "rotated-password")
	require.NoError(t, err)
	require.True(t, userRepo.users[101].CheckPassword("rotated-password"))
	require.Len(t, revoker.revokedUsers, 2)
}

func TestSubAccountService_ListSummary(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, _ := newTestSubAccountFixture()

	res, err := svc.ListSubAccounts(ctx, 10, "week")
	require.NoError(t, err)
	require.Equal(t, "week", res.Summary.Period)
	require.Equal(t, 2, res.Summary.TotalCount) // 101 + 31
	require.Equal(t, 100.0, res.Summary.ParentBalance)
	require.Equal(t, 12.5, res.Summary.TotalChildBalance)
	require.Equal(t, int64(15), res.Summary.TotalRequests)
	require.Equal(t, int64(4200), res.Summary.TotalTokens)
	require.Equal(t, int64(2), res.Summary.TotalActiveAPIKeys)
}

func TestAdminUpdateUser_RejectsEnablingSubAccountManagementOnChild(t *testing.T) {
	parentID := int64(10)
	childID := int64(101)
	repo := &fakeSubAccountUserRepo{users: map[int64]*User{
		childID: {ID: childID, ParentUserID: &parentID, Email: "child@corp.test", Role: RoleUser, Status: StatusActive},
	}}
	adminSvc := &adminServiceImpl{userRepo: repo}
	enable := true
	_, err := adminSvc.UpdateUser(context.Background(), childID, &UpdateUserInput{
		SubAccountManagementEnabled: &enable,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "sub-accounts cannot enable sub-account management")
}

func TestSubAccountService_ParentRateAndConcurrencyCapsEnforced(t *testing.T) {
	ctx := context.Background()
	svc, userRepo, _, _, _ := newTestSubAccountFixture()
	userRepo.users[10].Concurrency = 10
	userRepo.users[10].RPMLimit = 60

	// Unlimited concurrency (0) or exceeding parent concurrency must be rejected.
	zero := 0
	tooHighConc := 11
	_, _, err := svc.CreateSubAccount(ctx, 10, CreateSubAccountInput{
		Email:       "cap1@corp.test",
		Password:    "secret123",
		Concurrency: &zero,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "concurrency")

	_, _, err = svc.CreateSubAccount(ctx, 10, CreateSubAccountInput{
		Email:       "cap2@corp.test",
		Password:    "secret123",
		Concurrency: &tooHighConc,
	})
	require.Error(t, err)

	// Unlimited RPM (0) or exceeding parent RPM must be rejected.
	tooHighRPM := 61
	_, _, err = svc.CreateSubAccount(ctx, 10, CreateSubAccountInput{
		Email:    "cap3@corp.test",
		Password: "secret123",
		RPMLimit: &zero,
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "rpm_limit")

	_, _, err = svc.CreateSubAccount(ctx, 10, CreateSubAccountInput{
		Email:    "cap4@corp.test",
		Password: "secret123",
		RPMLimit: &tooHighRPM,
	})
	require.Error(t, err)

	// Omitting RPM inherits parent's RPM cap rather than becoming unlimited.
	created, _, err := svc.CreateSubAccount(ctx, 10, CreateSubAccountInput{
		Email:    "cap-ok@corp.test",
		Password: "secret123",
	})
	require.NoError(t, err)
	require.Equal(t, 5, created.Concurrency)
	require.Equal(t, 60, created.RPMLimit)

	// UpdateSubAccount enforces the exact same caps.
	_, err = svc.UpdateSubAccount(ctx, 10, created.ID, UpdateSubAccountInput{Concurrency: &tooHighConc})
	require.Error(t, err)
	_, err = svc.UpdateSubAccount(ctx, 10, created.ID, UpdateSubAccountInput{RPMLimit: &zero})
	require.Error(t, err)

	okConc := 8
	okRPM := 30
	updated, err := svc.UpdateSubAccount(ctx, 10, created.ID, UpdateSubAccountInput{
		Concurrency: &okConc,
		RPMLimit:    &okRPM,
	})
	require.NoError(t, err)
	require.Equal(t, 8, updated.Concurrency)
	require.Equal(t, 30, updated.RPMLimit)
}

func TestSubAccountService_UnrestrictedParentGroupNarrowingAndUpdate(t *testing.T) {
	ctx := context.Background()
	svc, userRepo, _, invalidator, _ := newTestSubAccountFixture()
	// Parent 20 is NOT RestrictPublicGroups, and holds exclusive group 1.
	userRepo.users[20].RestrictPublicGroups = false
	userRepo.users[20].AllowedGroups = []int64{1}

	// Can grant public group 2 + owned exclusive group 1.
	valid := []int64{1, 2}
	item, _, err := svc.CreateSubAccount(ctx, 20, CreateSubAccountInput{
		Email:         "mixed@other.test",
		Password:      "secret123",
		AllowedGroups: &valid,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{1, 2}, item.AllowedGroups)
	require.True(t, item.RestrictPublicGroups)

	// Cannot grant unowned exclusive group 3 or inactive group 4.
	unowned := []int64{3}
	_, _, err = svc.CreateSubAccount(ctx, 20, CreateSubAccountInput{
		Email:         "unowned@other.test",
		Password:      "secret123",
		AllowedGroups: &unowned,
	})
	require.ErrorIs(t, err, ErrSubAccountGroupNotAllowed)

	inactive := []int64{4}
	_, err = svc.UpdateSubAccount(ctx, 20, item.ID, UpdateSubAccountInput{AllowedGroups: &inactive})
	require.ErrorIs(t, err, ErrSubAccountGroupNotAllowed)

	// Narrowing via update succeeds and invalidates child's auth cache.
	narrowed := []int64{2}
	updated, err := svc.UpdateSubAccount(ctx, 20, item.ID, UpdateSubAccountInput{AllowedGroups: &narrowed})
	require.NoError(t, err)
	require.Equal(t, []int64{2}, updated.AllowedGroups)
	require.Contains(t, invalidator.invalidatedUsers, item.ID)

	// Sibling / child isolation: child 101 cannot list or inspect sibling 31 or parent 10.
	_, err = svc.ListSubAccounts(ctx, 101, "month")
	require.ErrorIs(t, err, ErrSubAccountNestingForbidden)
	_, err = svc.GetSubAccount(ctx, 101, 31, "month")
	require.ErrorIs(t, err, ErrSubAccountNestingForbidden)
}
