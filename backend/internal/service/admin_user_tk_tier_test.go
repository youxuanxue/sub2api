package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type tierTestUserRepoStub struct {
	UserRepository
	countsReqFilters UserListFilters
	countsResp       *UserTierCounts
	batchReqIDs      []int64
	batchReqStatus   string
	batchUpdatedIDs  []int64
	batchSkippedAdm  int
}

func (s *tierTestUserRepoStub) CountUsersByTier(_ context.Context, filters UserListFilters) (*UserTierCounts, error) {
	s.countsReqFilters = filters
	return s.countsResp, nil
}

func (s *tierTestUserRepoStub) BatchUpdateUserStatus(_ context.Context, userIDs []int64, status string) ([]int64, int, error) {
	s.batchReqIDs = append([]int64(nil), userIDs...)
	s.batchReqStatus = status
	return s.batchUpdatedIDs, s.batchSkippedAdm, nil
}

type tierTestAuthInvalidator struct {
	invalidatedUserIDs []int64
	ctxErrOnCall       []error
}

func (a *tierTestAuthInvalidator) InvalidateAuthCacheByKey(context.Context, string) {}
func (a *tierTestAuthInvalidator) InvalidateAuthCacheByUserID(ctx context.Context, userID int64) {
	a.invalidatedUserIDs = append(a.invalidatedUserIDs, userID)
	a.ctxErrOnCall = append(a.ctxErrOnCall, ctx.Err())
}
func (a *tierTestAuthInvalidator) InvalidateAuthCacheByGroupID(context.Context, int64) {}

func TestNormalizeUserTier(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{"", UserTierAll, false},
		{"all", UserTierAll, false},
		{" ALL ", UserTierAll, false},
		{"active_paid", UserTierActivePaid, false},
		{"trial_watch", UserTierTrialWatch, false},
		{"dormant", UserTierDormant, false},
		{"unknown", "", true},
	} {
		got, err := NormalizeUserTier(tc.raw)
		if tc.wantErr {
			require.Error(t, err, "raw=%q", tc.raw)
		} else {
			require.NoError(t, err, "raw=%q", tc.raw)
			require.Equal(t, tc.want, got)
		}
	}
}

func TestAdminService_GetUserTierCounts_StripsTierFilterForCrossTabBadges(t *testing.T) {
	repo := &tierTestUserRepoStub{
		countsResp: &UserTierCounts{
			All:        120,
			ActivePaid: 18,
			TrialWatch: 12,
			Dormant:    90,
		},
	}
	svc := &adminServiceImpl{userRepo: repo}

	got, err := svc.GetUserTierCounts(context.Background(), UserListFilters{
		Search:         "acme",
		Role:           RoleUser,
		Tier:           UserTierActivePaid,
		IncludeDeleted: true,
	})
	require.NoError(t, err)
	require.Equal(t, int64(120), got.All)
	require.Equal(t, int64(18), got.ActivePaid)
	require.Equal(t, int64(12), got.TrialWatch)
	require.Equal(t, int64(90), got.Dormant)
	require.Equal(t, "", repo.countsReqFilters.Tier)
	require.False(t, repo.countsReqFilters.IncludeDeleted)
	require.Equal(t, "acme", repo.countsReqFilters.Search)
}

func TestAdminService_BulkUpdateUserStatus_DedupsSkipsAdminAndInvalidatesDetachedAuthCache(t *testing.T) {
	repo := &tierTestUserRepoStub{
		batchUpdatedIDs: []int64{101, 202},
		batchSkippedAdm: 1,
	}
	authInv := &tierTestAuthInvalidator{}
	svc := &adminServiceImpl{
		userRepo:             repo,
		authCacheInvalidator: authInv,
	}

	reqCtx, cancel := context.WithCancel(context.Background())
	cancel() // simulate caller context cancellation right as DB commit finishes

	res, err := svc.BulkUpdateUserStatus(reqCtx, []int64{1, 101, 202, 101, -5, 0}, " disabled ", 9)
	require.NoError(t, err)
	require.Equal(t, []int64{1, 101, 202}, repo.batchReqIDs)
	require.Equal(t, StatusDisabled, repo.batchReqStatus)
	require.Equal(t, 3, res.Requested)
	require.Equal(t, 2, res.Affected)
	require.Equal(t, 1, res.SkippedAdmin)
	require.Equal(t, []int64{101, 202}, res.UpdatedIDs)

	require.Equal(t, []int64{101, 202}, authInv.invalidatedUserIDs)
	for _, callErr := range authInv.ctxErrOnCall {
		require.NoError(t, callErr, "auth cache invalidation must use detached context")
	}

	// Reject invalid status
	_, err = svc.BulkUpdateUserStatus(context.Background(), []int64{101}, "archived", 9)
	require.Error(t, err)

	// Reject > MaxBulkUpdateUserStatus
	tooMany := make([]int64, MaxBulkUpdateUserStatus+1)
	for i := range tooMany {
		tooMany[i] = int64(i + 1)
	}
	_, err = svc.BulkUpdateUserStatus(context.Background(), tooMany, StatusDisabled, 9)
	require.Error(t, err)
}
