package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyRepository_GetByKeyForAuth_HydratesUserEmailVerificationFields_SQLite(t *testing.T) {
	apiKeyRepo, client := newAPIKeyRepoSQLite(t)
	userRepo := NewUserRepository(client, nil)
	ctx := context.Background()

	user := &service.User{
		Email:                     "gate-hydrate@acme.com",
		PasswordHash:              "hashed-pw",
		Role:                      service.RoleUser,
		Status:                    service.StatusActive,
		Concurrency:               5,
		EmailVerificationRequired: true,
	}
	require.NoError(t, userRepo.Create(ctx, user))
	require.True(t, user.EmailVerificationRequired)
	require.Nil(t, user.EmailVerifiedAt)

	key := &service.APIKey{
		UserID: user.ID,
		Key:    "sk-email-verify-hydration-test",
		Name:   "Email Gate Key",
		Status: service.StatusActive,
	}
	require.NoError(t, apiKeyRepo.Create(ctx, key))

	gotLocked, err := apiKeyRepo.GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.NotNil(t, gotLocked.User)
	require.True(t, gotLocked.User.EmailVerificationRequired)
	require.Nil(t, gotLocked.User.EmailVerifiedAt)
	require.True(t, gotLocked.User.NeedsEmailVerificationGate())

	verifiedAt := time.Date(2026, 12, 16, 6, 30, 0, 0, time.UTC)
	user.EmailVerifiedAt = &verifiedAt
	require.NoError(t, userRepo.Update(ctx, user, service.UserUpdateFields{EmailVerifiedAt: true}))

	gotVerified, err := apiKeyRepo.GetByKeyForAuth(ctx, key.Key)
	require.NoError(t, err)
	require.NotNil(t, gotVerified.User)
	require.True(t, gotVerified.User.EmailVerificationRequired)
	require.NotNil(t, gotVerified.User.EmailVerifiedAt)
	require.True(t, gotVerified.User.IsEmailVerified())
	require.False(t, gotVerified.User.NeedsEmailVerificationGate())
}
