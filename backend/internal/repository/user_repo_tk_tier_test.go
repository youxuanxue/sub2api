package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func newTierEntUserRepo(t *testing.T) (*userRepository, *dbent.Client, *sql.DB) {
	t.Helper()

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared&_fk=1", strings.NewReplacer("/", "_", " ", "_").Replace(t.Name()))
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(10)

	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)

	drv := entsql.OpenDB(dialect.SQLite, db)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(drv)))
	t.Cleanup(func() { _ = client.Close() })

	// Create mcp_oauth_grants table (managed by SQL migration 249_mcp_oauth.sql in prod)
	// so BatchUpdateUserStatus MCP grant revocation is exercised end-to-end.
	_, err = db.Exec(`
CREATE TABLE IF NOT EXISTS mcp_oauth_grants (
	id TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL,
	revoked_at TIMESTAMP NULL
)`)
	require.NoError(t, err)

	return newUserRepositoryWithSQL(client, db), client, db
}

func TestBuildUserTierCountsSQL_SinglePassCountFilterShape(t *testing.T) {
	refNow := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	query, args := buildUserTierCountsSQL(dialect.Postgres, refNow)

	require.Contains(t, query, `COUNT(*) AS all_count`)
	require.Contains(t, query, `COUNT(*) FILTER (WHERE `)
	require.Contains(t, query, `) AS active_paid_count`)
	require.Contains(t, query, `) AS trial_watch_count`)
	require.Contains(t, query, `) AS dormant_count`)
	require.Contains(t, query, `COALESCE("users"."balance", 0) > 1.0`)
	require.Contains(t, query, `COALESCE("users"."total_recharged", 0) > 0`)
	require.Contains(t, query, `FROM "api_keys" AS k`)
	require.Contains(t, query, `FROM "user_subscriptions" AS sub`)
	require.NotEmpty(t, args)
}

func TestUserTierPartitionMathAndListParity(t *testing.T) {
	repo, client, _ := newTierEntUserRepo(t)
	ctx := context.Background()
	refNow := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

	createUser := func(email, role, status string, balance, totalRecharged float64, createdAt time.Time) *dbent.User {
		t.Helper()
		u, err := client.User.Create().
			SetEmail(email).
			SetUsername(strings.Split(email, "@")[0]).
			SetPasswordHash("hash").
			SetRole(role).
			SetStatus(status).
			SetBalance(balance).
			SetTotalRecharged(totalRecharged).
			SetCreatedAt(createdAt.UTC()).
			SetUpdatedAt(createdAt.UTC()).
			Save(ctx)
		require.NoError(t, err)
		return u
	}

	grpA, err := client.Group.Create().SetName("Enterprise-VIP").SetStatus(service.StatusActive).Save(ctx)
	require.NoError(t, err)
	grpSub, err := client.Group.Create().SetName("Sub-Pro").SetStatus(service.StatusActive).Save(ctx)
	require.NoError(t, err)

	// --- 1. active_paid expected users ---
	// 1a) Active admin (0 balance, 0 recharge, 60 days old -> still active_paid)
	uAdmin := createUser("admin@tokenkey.ai", service.RoleAdmin, service.StatusActive, 0, 0, refNow.Add(-60*24*time.Hour))
	// 1b) Recharged customer whose remaining balance is now $0.00 (total_recharged > 0 -> active_paid)
	uRecharged := createUser("recharged@acme.com", service.RoleUser, service.StatusActive, 0, 25.0, refNow.Add(-45*24*time.Hour))
	// 1c) B2B manually deposited / provisioned customer (balance = 50.0 > 1.0, total_recharged = 0, no API call yet, 30 days old -> active_paid!)
	uB2BProvisioned := createUser("b2b-deposit@acme.com", service.RoleUser, service.StatusActive, 50.0, 0, refNow.Add(-30*24*time.Hour))
	// 1d) B2B just above $1.00 threshold (balance = 1.01, 20 days old -> active_paid)
	uAboveDollar := createUser("b2b-edge@acme.com", service.RoleUser, service.StatusActive, 1.01, 0, refNow.Add(-20*24*time.Hour))
	// 1e) Scatter bonus user ($0.85 left, 0 recharge, 30 days old) who HAS used an API key -> active_paid
	uUsedKey := createUser("used-key@dev.io", service.RoleUser, service.StatusActive, 0.85, 0, refNow.Add(-30*24*time.Hour))
	usedAt := refNow.Add(-2 * time.Hour)
	_, err = client.APIKey.Create().
		SetUserID(uUsedKey.ID).
		SetKey("sk-used-active").
		SetName("prod").
		SetGroupID(grpA.ID).
		SetLastUsedAt(usedAt).
		Save(ctx)
	require.NoError(t, err)
	// 1f) Active subscriber (0 balance, 0 recharge, 40 days old, active subscription -> active_paid)
	uSubscriber := createUser("sub-active@acme.com", service.RoleUser, service.StatusActive, 0, 0, refNow.Add(-40*24*time.Hour))
	_, err = client.UserSubscription.Create().
		SetUserID(uSubscriber.ID).
		SetGroupID(grpSub.ID).
		SetStartsAt(refNow.Add(-10 * 24 * time.Hour)).
		SetExpiresAt(refNow.Add(20 * 24 * time.Hour)).
		SetStatus(service.SubscriptionStatusActive).
		Save(ctx)
	require.NoError(t, err)

	// --- 2. trial_watch expected users ---
	// 2a) Scatter $1.00 signup bonus user registered 2 days ago, unused key -> trial_watch
	uTrialRecent := createUser("trial-2d@scatter.io", service.RoleUser, service.StatusActive, 1.00, 0, refNow.Add(-2*24*time.Hour))
	_, err = client.APIKey.Create().
		SetUserID(uTrialRecent.ID).
		SetKey("sk-trial-unused").
		SetName("default").
		SetGroupID(grpA.ID).
		Save(ctx)
	require.NoError(t, err)
	// 2b) Exact 14-day boundary (created_at == refNow - 14d, $0 balance -> trial_watch)
	uTrialBoundary := createUser("trial-14d-exact@scatter.io", service.RoleUser, service.StatusActive, 0, 0, refNow.Add(-14*24*time.Hour))

	// --- 3. dormant expected users ---
	// 3a) Scatter $1.00 signup bonus user registered 14 days + 1 minute ago, never used -> dormant
	uDormantBonus := createUser("dormant-15d@scatter.io", service.RoleUser, service.StatusActive, 1.00, 0, refNow.Add(-14*24*time.Hour-time.Minute))
	// 3b) Old user whose ONLY used API key was soft-deleted -> dormant
	uSoftDeletedKey := createUser("deleted-key@scatter.io", service.RoleUser, service.StatusActive, 1.00, 0, refNow.Add(-25*24*time.Hour))
	akDel, err := client.APIKey.Create().
		SetUserID(uSoftDeletedKey.ID).
		SetKey("sk-deleted-used").
		SetName("old").
		SetLastUsedAt(usedAt).
		Save(ctx)
	require.NoError(t, err)
	require.NoError(t, client.APIKey.DeleteOne(akDel).Exec(ctx))
	// 3c) Old user whose subscription is expired (status = 'expired') -> dormant
	uExpiredSub := createUser("expired-sub@scatter.io", service.RoleUser, service.StatusActive, 0.50, 0, refNow.Add(-30*24*time.Hour))
	_, err = client.UserSubscription.Create().
		SetUserID(uExpiredSub.ID).
		SetGroupID(grpSub.ID).
		SetStartsAt(refNow.Add(-40 * 24 * time.Hour)).
		SetExpiresAt(refNow.Add(-10 * 24 * time.Hour)).
		SetStatus("expired").
		Save(ctx)
	require.NoError(t, err)
	// 3d) Disabled paying user (status = 'disabled', even with total_recharged = 100 -> dormant!)
	uDisabledPaid := createUser("disabled-paid@acme.com", service.RoleUser, service.StatusDisabled, 20.0, 100.0, refNow.Add(-1*24*time.Hour))
	// 3e) Disabled recent trial user (status = 'disabled', 1 day old -> dormant!)
	uDisabledRecent := createUser("disabled-recent@scatter.io", service.RoleUser, service.StatusDisabled, 1.00, 0, refNow.Add(-1*24*time.Hour))

	// --- 4. Soft-deleted user (must be excluded from ALL counts and ALL tiers) ---
	uSoftDeleted := createUser("soft-deleted@acme.com", service.RoleUser, service.StatusActive, 500.0, 500.0, refNow.Add(-1*24*time.Hour))
	require.NoError(t, repo.Delete(ctx, uSoftDeleted.ID))

	// Bind allowed group to two users so GroupName filter parity can also be tested.
	require.NoError(t, repo.AddGroupToAllowedGroups(ctx, uB2BProvisioned.ID, grpA.ID))
	require.NoError(t, repo.AddGroupToAllowedGroups(ctx, uDormantBonus.ID, grpA.ID))

	expectedActivePaid := []int64{
		uAdmin.ID,
		uRecharged.ID,
		uB2BProvisioned.ID,
		uAboveDollar.ID,
		uUsedKey.ID,
		uSubscriber.ID,
	}
	expectedTrialWatch := []int64{
		uTrialRecent.ID,
		uTrialBoundary.ID,
	}
	expectedDormant := []int64{
		uDormantBonus.ID,
		uSoftDeletedKey.ID,
		uExpiredSub.ID,
		uDisabledPaid.ID,
		uDisabledRecent.ID,
	}

	counts, err := repo.countUsersByTierAt(ctx, service.UserListFilters{}, refNow)
	require.NoError(t, err)
	require.Equal(t, int64(len(expectedActivePaid)), counts.ActivePaid)
	require.Equal(t, int64(len(expectedTrialWatch)), counts.TrialWatch)
	require.Equal(t, int64(len(expectedDormant)), counts.Dormant)
	require.Equal(t, counts.ActivePaid+counts.TrialWatch+counts.Dormant, counts.All, "3 tiers must partition all non-deleted users")

	listTierIDs := func(tier string) []int64 {
		t.Helper()
		q := applyUserTierFilter(client.User.Query(), tier, refNow)
		rows, qErr := q.All(ctx)
		require.NoError(t, qErr)
		ids := make([]int64, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		return ids
	}

	require.ElementsMatch(t, expectedActivePaid, listTierIDs(service.UserTierActivePaid))
	require.ElementsMatch(t, expectedTrialWatch, listTierIDs(service.UserTierTrialWatch))
	require.ElementsMatch(t, expectedDormant, listTierIDs(service.UserTierDormant))
	allExpected := append(append([]int64{}, expectedActivePaid...), append(expectedTrialWatch, expectedDormant...)...)
	require.ElementsMatch(t, allExpected, listTierIDs(service.UserTierAll))
	require.ElementsMatch(t, allExpected, listTierIDs(""))

	// Verify ListWithFilters end-to-end (with real time.Now() since relative offsets >> few seconds except exact boundary)
	noSubs := false
	for _, tc := range []struct {
		name    string
		filters service.UserListFilters
	}{
		{name: "unfiltered", filters: service.UserListFilters{IncludeSubscriptions: &noSubs}},
		{name: "search acme", filters: service.UserListFilters{Search: "acme.com", IncludeSubscriptions: &noSubs}},
		{name: "search scatter", filters: service.UserListFilters{Search: "scatter.io", IncludeSubscriptions: &noSubs}},
		{name: "status active", filters: service.UserListFilters{Status: service.StatusActive, IncludeSubscriptions: &noSubs}},
		{name: "status disabled", filters: service.UserListFilters{Status: service.StatusDisabled, IncludeSubscriptions: &noSubs}},
		{name: "role user", filters: service.UserListFilters{Role: service.RoleUser, IncludeSubscriptions: &noSubs}},
		{name: "group name", filters: service.UserListFilters{GroupName: "Enterprise", IncludeSubscriptions: &noSubs}},
		{name: "api key group", filters: service.UserListFilters{APIKeyGroupID: grpA.ID, IncludeSubscriptions: &noSubs}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fc, cErr := repo.CountUsersByTier(ctx, tc.filters)
			require.NoError(t, cErr)
			require.Equal(t, fc.ActivePaid+fc.TrialWatch+fc.Dormant, fc.All)

			for _, tier := range []struct {
				key   string
				count int64
			}{
				{service.UserTierAll, fc.All},
				{service.UserTierActivePaid, fc.ActivePaid},
				{service.UserTierTrialWatch, fc.TrialWatch},
				{service.UserTierDormant, fc.Dormant},
			} {
				f := tc.filters
				f.Tier = tier.key
				_, pageRes, lErr := repo.ListWithFilters(ctx, pagination.PaginationParams{Page: 1, PageSize: 50}, f)
				require.NoError(t, lErr)
				require.Equal(t, tier.count, pageRes.Total, "tier=%s list total must match CountUsersByTier", tier.key)
			}
		})
	}
}

func TestBatchUpdateUserStatus_SkipsAdminRevokesMCPGrantsAndEnables(t *testing.T) {
	repo, client, db := newTierEntUserRepo(t)
	ctx := context.Background()

	mkUser := func(email, role, status string) *dbent.User {
		u, err := client.User.Create().
			SetEmail(email).
			SetPasswordHash("hash").
			SetRole(role).
			SetStatus(status).
			Save(ctx)
		require.NoError(t, err)
		return u
	}

	uAdmin := mkUser("boss@tokenkey.ai", service.RoleAdmin, service.StatusActive)
	uDormant1 := mkUser("d1@scatter.io", service.RoleUser, service.StatusActive)
	uDormant2 := mkUser("d2@scatter.io", service.RoleUser, service.StatusActive)
	uAlreadyDisabled := mkUser("already@scatter.io", service.RoleUser, service.StatusDisabled)
	uDeleted := mkUser("deleted@scatter.io", service.RoleUser, service.StatusActive)
	require.NoError(t, repo.Delete(ctx, uDeleted.ID))

	// Seed active MCP grants for uAdmin and uDormant1
	_, err := db.Exec(`INSERT INTO mcp_oauth_grants (id, user_id, revoked_at) VALUES ('g-admin', ?, NULL), ('g-d1', ?, NULL)`, uAdmin.ID, uDormant1.ID)
	require.NoError(t, err)

	// 1) Bulk disable: skips admin, already-disabled, and soft-deleted; disables d1 & d2; revokes d1 MCP grant
	updatedIDs, skippedAdmin, err := repo.BatchUpdateUserStatus(
		ctx,
		[]int64{uAdmin.ID, uDormant1.ID, uDormant2.ID, uAlreadyDisabled.ID, uDeleted.ID, 999999},
		service.StatusDisabled,
	)
	require.NoError(t, err)
	require.Equal(t, 1, skippedAdmin)
	require.Equal(t, []int64{uDormant1.ID, uDormant2.ID}, updatedIDs)

	gotAdmin, err := repo.GetByID(ctx, uAdmin.ID)
	require.NoError(t, err)
	require.Equal(t, service.StatusActive, gotAdmin.Status)

	for _, id := range []int64{uDormant1.ID, uDormant2.ID} {
		got, gErr := repo.GetByID(ctx, id)
		require.NoError(t, gErr)
		require.Equal(t, service.StatusDisabled, got.Status)
	}

	var adminRevoked, d1Revoked sql.NullTime
	require.NoError(t, db.QueryRow(`SELECT revoked_at FROM mcp_oauth_grants WHERE id = 'g-admin'`).Scan(&adminRevoked))
	require.False(t, adminRevoked.Valid, "skipped admin MCP grant must remain active")
	require.NoError(t, db.QueryRow(`SELECT revoked_at FROM mcp_oauth_grants WHERE id = 'g-d1'`).Scan(&d1Revoked))
	require.True(t, d1Revoked.Valid, "disabled user MCP grant must be revoked")

	// 2) Bulk enable: re-enables d1, d2, and already-disabled; skips admin; keeps revoked MCP grant revoked
	enabledIDs, skippedAdmin2, err := repo.BatchUpdateUserStatus(
		ctx,
		[]int64{uAdmin.ID, uDormant1.ID, uDormant2.ID, uAlreadyDisabled.ID},
		service.StatusActive,
	)
	require.NoError(t, err)
	require.Equal(t, 1, skippedAdmin2)
	require.Equal(t, []int64{uDormant1.ID, uDormant2.ID, uAlreadyDisabled.ID}, enabledIDs)

	for _, id := range []int64{uDormant1.ID, uDormant2.ID, uAlreadyDisabled.ID} {
		got, gErr := repo.GetByID(ctx, id)
		require.NoError(t, gErr)
		require.Equal(t, service.StatusActive, got.Status)
	}
	require.NoError(t, db.QueryRow(`SELECT revoked_at FROM mcp_oauth_grants WHERE id = 'g-d1'`).Scan(&d1Revoked))
	require.True(t, d1Revoked.Valid, "re-enabling user must not revive previously revoked MCP grant")
}
