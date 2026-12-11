//go:build unit

package repository

import (
	"context"
	"encoding/json"
	"regexp"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	newapiconstant "github.com/QuantumNous/new-api/constant"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSchedulerMetadataAccount_PreservesSupplierSingleAccountDynamicPriority(t *testing.T) {
	account := &service.Account{
		ID:       136,
		Platform: service.PlatformNewAPI,
		Type:     service.AccountTypeAPIKey,
		Priority: 100,
		Extra: map[string]any{
			service.SupplierSourceIDExtraKey:          int64(14),
			service.SupplierDiscountBandExtraKey:      1,
			service.SupplierSingleAccountModeExtraKey: true,
			service.SupplierModelRatiosExtraKey: map[string]float64{
				"claude-opus-4-6":   0.18,
				"claude-sonnet-4-6": 0.35,
			},
			"unrelated": "drop-me",
		},
	}

	got := buildSchedulerMetadataAccount(*account)
	require.NotContains(t, got.Extra, service.SupplierSourceIDExtraKey)
	require.NotContains(t, got.Extra, "unrelated")
	require.Equal(t, true, got.Extra[service.SupplierSingleAccountModeExtraKey])

	// Simulate Redis JSON round-trip (turns map[string]float64 into map[string]any).
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	var decoded service.Account
	require.NoError(t, json.Unmarshal(raw, &decoded))

	require.True(t, decoded.IsSupplierSingleAccountMode())
	require.Equal(t, 118, decoded.EffectivePriorityForModel("claude-opus-4-6"))
	require.Equal(t, 135, decoded.EffectivePriorityForModel("claude-sonnet-4-6"))
	require.Equal(t, 100, decoded.EffectivePriorityForModel("unknown-model"))
}

func TestUpdateSupplierProjection_PersistsSingleAccountModeAndModelRatios(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	t.Cleanup(func() { _ = client.Close() })
	repo := newAccountRepositoryWithSQL(client, db, nil, nil)

	credentials := map[string]any{
		"api_key":                      "secret",
		"base_url":                     "https://www.fmgo.top",
		"protocol_endpoints_exclusive": true,
		"model_mapping": map[string]any{
			"doubao-seedance-2-0-260128": "feimiao-v2-431-720p-15s",
		},
	}
	credJSON, err := json.Marshal(credentials)
	require.NoError(t, err)

	account := &service.Account{
		ID: 41, Name: "FMGo/seedance",
		Platform: service.PlatformNewAPI, Type: service.AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeDoubaoVideo,
		Credentials: credentials,
		Extra: map[string]any{
			service.SupplierSourceIDExtraKey:          int64(10),
			service.SupplierDiscountBandExtraKey:      1,
			service.SupplierSingleAccountModeExtraKey: true,
			service.SupplierModelRatiosExtraKey: map[string]float64{
				"doubao-seedance-2-0-260128": 0.24,
			},
		},
		Priority: 100, Status: service.StatusActive, Schedulable: true, Concurrency: 1000,
	}

	wantExtraJSON := `{"supplier_discount_band":1,"supplier_model_ratios":{"doubao-seedance-2-0-260128":0.24},"supplier_single_account_mode":true,"supplier_source_id":10}`

	mock.ExpectBegin()
	mock.ExpectExec(`(?s)UPDATE accounts\s+SET\s+name = \$1,\s+platform = \$2,\s+type = \$3,\s+channel_type = \$4,\s+credentials = \$5::jsonb,\s+extra = COALESCE\(extra, '\{\}'::jsonb\) \|\| \$6::jsonb,\s+priority = \$7,\s+status = \$8,\s+schedulable = \$9,\s+concurrency = \$10,\s+updated_at = NOW\(\)\s+WHERE id = \$11 AND deleted_at IS NULL`).
		WithArgs(
			account.Name, account.Platform, account.Type, account.ChannelType,
			string(credJSON), wantExtraJSON,
			account.Priority, account.Status, account.Schedulable, account.Concurrency, account.ID,
		).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?s)SELECT id, platform, type, credentials, extra, channel_type, protocol_endpoint_capability_id.*FOR UPDATE`).
		WithArgs(account.ID).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "platform", "type", "credentials", "extra", "channel_type", "protocol_endpoint_capability_id",
		}).AddRow(
			account.ID, account.Platform, account.Type, string(credJSON),
			wantExtraJSON, account.ChannelType, nil,
		))
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO scheduler_outbox")).
		WithArgs(service.SchedulerOutboxEventAccountChanged, account.ID, nil, nil, sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	err = repo.UpdateSupplierProjection(context.Background(), account, true)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}
