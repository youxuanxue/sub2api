//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

type stubTrialKeyIssuer struct {
	issuedUserIDs []int64
}

func (s *stubTrialKeyIssuer) IssueTrialKeyIfEnabled(_ context.Context, userID int64) {
	s.issuedUserIDs = append(s.issuedUserIDs, userID)
}

func TestRegisterVerifiedOAuthEmailAccount_AppliesSignupBonusAndTrialKey(t *testing.T) {
	userRepo := &userRepoStub{nextID: 201}
	trialIssuer := &stubTrialKeyIssuer{}

	authService := newOAuthEmailFlowAuthService(
		userRepo,
		nil,
		&refreshTokenCacheStub{},
		map[string]string{
			SettingKeyRegistrationEnabled: "true",
			SettingKeyDefaultBalance:      "0",
			SettingKeySignupBonusEnabled:  "true",
			SettingKeySignupBonusBalance:  "1.00",
		},
		&emailCacheStub{},
		nil,
	)
	authService.SetTrialKeyIssuer(trialIssuer)

	_, user, err := authService.RegisterVerifiedOAuthEmailAccount(
		WithSignupClientIP(context.Background(), "203.0.113.10"),
		"new-google-user@gmail.com",
		"secret-123",
		"",
		"google",
	)

	require.NoError(t, err)
	require.NotNil(t, user)
	require.InDelta(t, 1.0, user.Balance, 1e-6)
	require.Equal(t, "google", user.SignupSource)
	require.Equal(t, []int64{user.ID}, trialIssuer.issuedUserIDs)
}

func TestRegisterVerifiedOAuthEmailAccount_WithholdsBonusWhenIPDailyLimitExceeded(t *testing.T) {
	userRepo := &userRepoStub{nextID: 301}
	counter := &stubSignupBonusIPCounter{}

	authService := newOAuthEmailFlowAuthService(
		userRepo,
		nil,
		&refreshTokenCacheStub{},
		map[string]string{
			SettingKeyRegistrationEnabled:     "true",
			SettingKeyDefaultBalance:          "0",
			SettingKeySignupBonusEnabled:      "true",
			SettingKeySignupBonusBalance:      "1.00",
			SettingKeySignupBonusIPDailyLimit: "1",
		},
		&emailCacheStub{},
		nil,
	)
	authService.SetSignupBonusIPCounter(counter)

	ipCtx := WithSignupClientIP(context.Background(), "198.51.100.42")
	_, u1, err := authService.RegisterVerifiedOAuthEmailAccount(ipCtx, "first@gmail.com", "secret-123", "", "google")
	require.NoError(t, err)
	require.InDelta(t, 1.0, u1.Balance, 1e-6)

	_, u2, err := authService.RegisterVerifiedOAuthEmailAccount(ipCtx, "second@gmail.com", "secret-123", "", "github")
	require.NoError(t, err)
	require.InDelta(t, 0.0, u2.Balance, 1e-6)
}

func TestRegisterOAuthEmailAccount_AppliesSignupBonusAndRespectsDisableFlag(t *testing.T) {
	t.Run("grants bonus when enabled", func(t *testing.T) {
		userRepo := &userRepoStub{nextID: 401}
		emailCache := &emailCacheStub{data: &VerificationCodeData{Code: "123456"}}
		authService := newOAuthEmailFlowAuthService(
			userRepo,
			nil,
			&refreshTokenCacheStub{},
			map[string]string{
				SettingKeyRegistrationEnabled: "true",
				SettingKeyDefaultBalance:      "0",
				SettingKeySignupBonusEnabled:  "true",
				SettingKeySignupBonusBalance:  "1.50",
			},
			emailCache,
			nil,
		)

		_, user, err := authService.RegisterOAuthEmailAccount(
			context.Background(),
			"oauth-pending@example.com",
			"secret-123",
			"123456",
			"",
			"github",
		)
		require.NoError(t, err)
		require.InDelta(t, 1.5, user.Balance, 1e-6)
	})

	t.Run("skips bonus when disabled", func(t *testing.T) {
		userRepo := &userRepoStub{nextID: 402}
		emailCache := &emailCacheStub{data: &VerificationCodeData{Code: "123456"}}
		authService := newOAuthEmailFlowAuthService(
			userRepo,
			nil,
			&refreshTokenCacheStub{},
			map[string]string{
				SettingKeyRegistrationEnabled: "true",
				SettingKeyDefaultBalance:      "0",
				SettingKeySignupBonusEnabled:  "false",
				SettingKeySignupBonusBalance:  "5.00",
			},
			emailCache,
			nil,
		)

		_, user, err := authService.RegisterOAuthEmailAccount(
			context.Background(),
			"oauth-disabled@example.com",
			"secret-123",
			"123456",
			"",
			"google",
		)
		require.NoError(t, err)
		require.InDelta(t, 0.0, user.Balance, 1e-6)
	})
}
