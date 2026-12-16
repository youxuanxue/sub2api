package repository

import (
	"context"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

func TestAccountListOrder_ExpiresAtEffectiveSQLAndNullsLast(t *testing.T) {
	t.Run("asc_places_nulls_last_and_ties_by_id_asc", func(t *testing.T) {
		selector := entsql.Dialect(dialect.Postgres).Select("*").From(entsql.Table(dbaccount.Table))
		for _, order := range accountListOrder(pagination.PaginationParams{
			SortBy:    "expires_at",
			SortOrder: "asc",
		}) {
			order(selector)
		}

		query, args := selector.Query()
		require.Empty(t, args)
		normalized := normalizeSQLWhitespace(query)
		require.Contains(t, normalized, `COALESCE("accounts"."expires_at",`)
		require.Contains(t, normalized, `"accounts"."credentials"->>'subscription_expires_at'`)
		require.Contains(t, normalized, `~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}'`)
		require.Contains(t, normalized, `jsonb_path_query_first_tz`)
		require.Contains(t, normalized, `WHEN "accounts"."parent_account_id" IS NOT NULL THEN`)
		require.Contains(t, normalized, `parent_acc.credentials->>'subscription_expires_at'`)
		require.Contains(t, normalized, `parent_acc.deleted_at IS NULL`)
		require.Contains(t, normalized, `ASC NULLS LAST, "accounts"."id" ASC`)
	})

	t.Run("desc_places_nulls_last_and_ties_by_id_desc", func(t *testing.T) {
		selector := entsql.Dialect(dialect.Postgres).Select("*").From(entsql.Table(dbaccount.Table))
		for _, order := range accountListOrder(pagination.PaginationParams{
			SortBy:    "expires_at",
			SortOrder: "desc",
		}) {
			order(selector)
		}

		query, args := selector.Query()
		require.Empty(t, args)
		normalized := normalizeSQLWhitespace(query)
		require.Contains(t, normalized, `COALESCE("accounts"."expires_at",`)
		require.Contains(t, normalized, `DESC NULLS LAST, "accounts"."id" DESC`)
	})
}

func TestAccountRepositoryListWithFiltersAndLite_ExpiresAtSortQuery(t *testing.T) {
	for _, tc := range []struct {
		name      string
		lite      bool
		sortOrder string
		wantTail  string
	}{
		{
			name:      "full_asc",
			lite:      false,
			sortOrder: "asc",
			wantTail:  `ASC NULLS LAST, "accounts"."id" ASC LIMIT $1 OFFSET $2`,
		},
		{
			name:      "lite_desc",
			lite:      true,
			sortOrder: "desc",
			wantTail:  `DESC NULLS LAST, "accounts"."id" DESC LIMIT $1 OFFSET $2`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })

			drv := entsql.OpenDB(dialect.Postgres, db)
			client := dbent.NewClient(dbent.Driver(drv))
			t.Cleanup(func() { _ = client.Close() })
			repo := newAccountRepositoryWithSQL(client, db, nil, nil)

			mock.ExpectQuery(`SELECT COUNT\(`).
				WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
			mock.ExpectQuery(`SELECT .* FROM "accounts" WHERE "accounts"\."deleted_at" IS NULL ORDER BY COALESCE\("accounts"\."expires_at",.*` + regexpQuoteOrderTail(tc.sortOrder) + ` LIMIT 20`).
				WillReturnRows(sqlmock.NewRows([]string{"id"}))

			params := pagination.PaginationParams{
				Page:      1,
				PageSize:  20,
				SortBy:    "expires_at",
				SortOrder: tc.sortOrder,
			}
			if tc.lite {
				accounts, result, err := repo.ListWithFiltersLite(context.Background(), params, "", "", "", "", 0, "", 0)
				require.NoError(t, err)
				require.Empty(t, accounts)
				require.Equal(t, int64(0), result.Total)
			} else {
				accounts, result, err := repo.ListWithFilters(context.Background(), params, "", "", "", "", 0, "", 0)
				require.NoError(t, err)
				require.Empty(t, accounts)
				require.Equal(t, int64(0), result.Total)
			}

			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func regexpQuoteOrderTail(sortOrder string) string {
	if sortOrder == "desc" {
		return `DESC NULLS LAST, "accounts"\."id" DESC`
	}
	return `ASC NULLS LAST, "accounts"\."id" ASC`
}
