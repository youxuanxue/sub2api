package repository

import (
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestBuildUserVisibleFailureWhere_ExcludesClientSelfAPIKeyQuota429OnlyInClientScope(t *testing.T) {
	now := time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)
	filter := &service.OpsDashboardFilter{
		StartTime: now.Add(-15 * time.Minute),
		EndTime:   now,
	}

	clientWhere, clientArgs, _ := buildUserVisibleFailureWhere(filter, "client", 1)
	require.Len(t, clientArgs, 2)
	require.Contains(t, clientWhere, "COALESCE(error_owner, '') = 'client'")
	require.Contains(t, clientWhere, "AND NOT (COALESCE(status_code, 0) = 429 AND upstream_status_code IS NULL AND COALESCE(upstream_error_message, '') = '' AND COALESCE(error_message, '') ~* '"+opsClientSelfAPIKeyQuotaPrefixSQL+"')")

	systemWhere, systemArgs, _ := buildUserVisibleFailureWhere(filter, "system", 1)
	require.Len(t, systemArgs, 2)
	require.Contains(t, systemWhere, "COALESCE(error_owner, '') IN ('provider', 'platform')")
	require.NotContains(t, systemWhere, opsClientSelfAPIKeyQuotaPrefixSQL)
}

func TestIsClientSelfAPIKeyQuotaExhausted429_CoversEnrichedCoalescedAndLegacyVariants(t *testing.T) {
	cappedKey := &service.APIKey{
		Name:      "test-bot",
		QuotaUsed: 25.00,
		Quota:     25.00,
	}
	excludedMessages := []string{
		service.FormatAPIKeyQuotaExhaustedMessage(cappedKey),
		"[repeated x7999 in the preceding 60s] " + service.FormatAPIKeyQuotaExhaustedMessage(cappedKey),
		service.FormatAPIKeyRateLimitExceededMessage(cappedKey, service.APIKeyQuotaDim5h, 5.0, 5.0),
		"[repeated x120 in the preceding 60s] " + service.FormatAPIKeyRateLimitExceededMessage(cappedKey, service.APIKeyQuotaDim5h, 5.0, 5.0),
		service.FormatAPIKeyRateLimitExceededMessage(cappedKey, service.APIKeyQuotaDim1d, 10.0, 10.0),
		"[repeated x88 in the preceding 60s] " + service.FormatAPIKeyRateLimitExceededMessage(cappedKey, service.APIKeyQuotaDim1d, 10.0, 10.0),
		service.FormatAPIKeyRateLimitExceededMessage(cappedKey, service.APIKeyQuotaDim7d, 50.0, 50.0),
		"[repeated x999 in the preceding 60s] " + service.FormatAPIKeyRateLimitExceededMessage(cappedKey, service.APIKeyQuotaDim7d, 50.0, 50.0),
		service.FormatAPIKeyRateLimitExceededMessage(cappedKey, service.APIKeyQuotaDimMonthly, 100.0, 100.0),
		"API key 额度已用完",
		"api key 额度已用完",
		"api key 5小时限额已用完",
		"api key 日限额已用完",
		"api key 7天限额已用完",
		"API key quota exhausted",
		"api key quota exhausted",
		"[repeated x15 in the preceding 60s] api key quota exhausted",
	}

	for _, msg := range excludedMessages {
		require.True(t, isClientSelfAPIKeyQuotaExhausted429(429, nil, "", msg), "expected client API-key quota 429 exclusion for %q", msg)
	}

	up429 := 429
	retainedCases := []struct {
		name       string
		status     int
		upstream   *int
		upMsg      string
		errMessage string
	}{
		{
			name:       "bad request 400 even with quota text",
			status:     400,
			errMessage: "API key 额度已用完",
		},
		{
			name:       "unsupported model 403",
			status:     403,
			errMessage: "Model claude-9 not in whitelist",
		},
		{
			name:       "account balance exhausted 403",
			status:     403,
			errMessage: "Insufficient account balance",
		},
		{
			name:       "expired key 403",
			status:     403,
			errMessage: "API key 已过期",
		},
		{
			name:       "invalid auth brute force 429",
			status:     429,
			errMessage: "Too many invalid authentication attempts; retry later",
		},
		{
			name:       "user or group RPM 429",
			status:     429,
			errMessage: "User requests-per-minute limit exceeded",
		},
		{
			name:       "platform usage quota 429",
			status:     429,
			errMessage: "Daily usage quota exhausted for this platform.",
		},
		{
			name:       "upstream 429 with upstream status code",
			status:     429,
			upstream:   &up429,
			errMessage: "API key 额度已用完",
		},
		{
			name:       "upstream 429 with upstream error message",
			status:     429,
			upMsg:      "upstream quota exceeded",
			errMessage: "API key 额度已用完",
		},
		{
			name:       "malformed zero repeat prefix must not match",
			status:     429,
			errMessage: "[repeated x0 in the preceding 60s] API key 额度已用完",
		},
		{
			name:       "mid-string mention must not match",
			status:     429,
			errMessage: "Invalid parameter: API key 额度已用完",
		},
	}

	for _, tc := range retainedCases {
		t.Run(tc.name, func(t *testing.T) {
			require.False(t, isClientSelfAPIKeyQuotaExhausted429(tc.status, tc.upstream, tc.upMsg, tc.errMessage))
		})
	}
}

func TestCountUserVisibleFailures_ClientScopeQueryIncludesQuota429Exclusion(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	repo := NewOpsRepository(db)
	now := time.Date(2026, 12, 16, 3, 0, 0, 0, time.UTC)
	filter := &service.OpsDashboardFilter{
		StartTime: now.Add(-15 * time.Minute),
		EndTime:   now,
	}

	mock.ExpectQuery("SELECT COALESCE\\(SUM\\(").
		WithArgs(filter.StartTime, filter.EndTime).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(int64(3)))

	got, err := repo.CountUserVisibleFailures(t.Context(), filter, "client")
	require.NoError(t, err)
	require.EqualValues(t, 3, got)
	require.NoError(t, mock.ExpectationsWereMet())

	where, _, _ := buildUserVisibleFailureWhere(filter, "client", 1)
	require.True(t, strings.Contains(where, "额度已用完|5小时限额已用完|日限额已用完|7天限额已用完|quota exhausted"))
	require.True(t, strings.Contains(where, opsClientEmailVerificationRequiredSQL))
}

func TestIsClientEmailVerificationRequired403_ExcludesOnlyLocalVerificationGate(t *testing.T) {
	require.True(t, isClientEmailVerificationRequired403(403, nil, "", service.UserEmailVerificationRequiredMessage))
	require.True(t, isClientEmailVerificationRequired403(403, nil, "", "[repeated x42 in the preceding 60s] "+service.UserEmailVerificationRequiredMessage))

	up403 := 403
	require.False(t, isClientEmailVerificationRequired403(403, &up403, "", service.UserEmailVerificationRequiredMessage))
	require.False(t, isClientEmailVerificationRequired403(403, nil, "upstream forbidden", service.UserEmailVerificationRequiredMessage))
	require.False(t, isClientEmailVerificationRequired403(403, nil, "", "Insufficient account balance"))
	require.False(t, isClientEmailVerificationRequired403(401, nil, "", service.UserEmailVerificationRequiredMessage))
}
