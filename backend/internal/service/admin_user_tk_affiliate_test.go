//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type batchAffiliateUserRepoStub struct {
	*userRepoStub
	lastIDs     []int64
	lastEnabled bool
	affected    int
}

func (s *batchAffiliateUserRepoStub) BatchUpdateAffiliateEnabled(_ context.Context, userIDs []int64, enabled bool) (int, error) {
	s.lastIDs = append([]int64(nil), userIDs...)
	s.lastEnabled = enabled
	return s.affected, nil
}

func TestAdminService_BatchUpdateAffiliateEnabled_DelegatesToRepoBatcher(t *testing.T) {
	repo := &batchAffiliateUserRepoStub{
		userRepoStub: &userRepoStub{},
		affected:     2,
	}
	svc := &adminServiceImpl{userRepo: repo}

	affected, err := svc.BatchUpdateAffiliateEnabled(context.Background(), []int64{101, 202}, false)
	require.NoError(t, err)
	require.Equal(t, 2, affected)
	require.Equal(t, []int64{101, 202}, repo.lastIDs)
	require.False(t, repo.lastEnabled)
}
