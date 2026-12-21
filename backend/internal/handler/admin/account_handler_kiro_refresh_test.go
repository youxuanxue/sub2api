//go:build unit

package admin

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type kiroRefreshStub struct {
	account *service.Account
	creds   map[string]any
	err     error
	calls   int
}

func (s *kiroRefreshStub) Refresh(_ context.Context, account *service.Account) (map[string]any, error) {
	s.calls++
	s.account = account
	if s.err != nil {
		return nil, s.err
	}
	return s.creds, nil
}

type kiroRefreshAdminService struct {
	*stubAdminService
	updatedCredentials map[string]any
}

func (s *kiroRefreshAdminService) UpdateAccount(_ context.Context, id int64, input *service.UpdateAccountInput) (*service.Account, error) {
	s.updatedCredentials = input.Credentials
	return &service.Account{
		ID:          id,
		Platform:    service.PlatformKiro,
		Type:        service.AccountTypeOAuth,
		Status:      service.StatusActive,
		Credentials: input.Credentials,
	}, nil
}

func TestRefreshSingleAccountRoutesKiroThroughKiroRefresher(t *testing.T) {
	t.Parallel()

	adminSvc := &kiroRefreshAdminService{stubAdminService: newStubAdminService()}
	kiroRefresher := &kiroRefreshStub{creds: map[string]any{
		"access_token":  "new-kiro-access",
		"refresh_token": "new-kiro-refresh",
		"expires_at":    "1800000000",
		"auth_method":   "idc",
		"region":        "us-east-1",
	}}
	handler := NewAccountHandler(
		adminSvc,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,
	)
	handler.kiroTokenRefresher = kiroRefresher

	account := &service.Account{
		ID:       9001,
		Platform: service.PlatformKiro,
		Type:     service.AccountTypeOAuth,
		Credentials: map[string]any{
			"access_token":  "old-kiro-access",
			"refresh_token": "old-kiro-refresh",
			"expires_at":    "1700000000",
			"auth_method":   "idc",
			"region":        "us-east-1",
		},
	}

	updated, warning, err := handler.refreshSingleAccount(context.Background(), account)
	require.NoError(t, err)
	require.Empty(t, warning)
	require.Equal(t, 1, kiroRefresher.calls)
	require.Same(t, account, kiroRefresher.account)
	require.Equal(t, "new-kiro-access", adminSvc.updatedCredentials["access_token"])
	require.Equal(t, "new-kiro-refresh", adminSvc.updatedCredentials["refresh_token"])
	require.Equal(t, "1800000000", adminSvc.updatedCredentials["expires_at"])
	require.Equal(t, "idc", adminSvc.updatedCredentials["auth_method"])
	require.Equal(t, adminSvc.updatedCredentials, updated.Credentials)
}
