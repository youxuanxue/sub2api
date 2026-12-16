package repository

import (
	entsql "entgo.io/ent/dialect/sql"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

// tkAccountEffectiveExpiresAtOrder sorts accounts by their effective expiration
// timestamp:
//  1. accounts.expires_at
//  2. safe-parsed accounts.credentials->>'subscription_expires_at'
//  3. safe-parsed parent account's credentials->>'subscription_expires_at' (when parent_account_id is set)
//
// Both ASC and DESC place accounts without an effective expiration at the end
// (NULLS LAST), tie-broken deterministically by id ASC / id DESC.
func tkAccountEffectiveExpiresAtOrder(sortOrder string) []func(*entsql.Selector) {
	direction := "ASC"
	tieOrder := entsql.Asc
	if sortOrder == pagination.SortOrderDesc {
		direction = "DESC"
		tieOrder = entsql.Desc
	}
	return []func(*entsql.Selector){func(s *entsql.Selector) {
		expression := tkAccountEffectiveExpiresAtSortExpression(s)
		s.OrderExpr(entsql.Expr(expression + " " + direction + " NULLS LAST"))
		s.OrderBy(tieOrder(s.C(dbaccount.FieldID)))
	}}
}

func tkAccountEffectiveExpiresAtSortExpression(s *entsql.Selector) string {
	expiresAtCol := s.C(dbaccount.FieldExpiresAt)
	credentialsCol := s.C(dbaccount.FieldCredentials)
	parentAccountIDCol := s.C(dbaccount.FieldParentAccountID)

	selfSubExpr := tkParseSubscriptionExpiresAtTimestamptzSQL(credentialsCol + "->>'subscription_expires_at'")
	parentSubExpr := "CASE WHEN " + parentAccountIDCol + " IS NOT NULL THEN (" +
		"SELECT " + tkParseSubscriptionExpiresAtTimestamptzSQL("parent_acc."+dbaccount.FieldCredentials+"->>'subscription_expires_at'") +
		" FROM " + dbaccount.Table + " AS parent_acc" +
		" WHERE parent_acc." + dbaccount.FieldID + " = " + parentAccountIDCol +
		" AND parent_acc.deleted_at IS NULL" +
		") END"

	return "COALESCE(" + expiresAtCol + ", " + selfSubExpr + ", " + parentSubExpr + ")"
}

// tkParseSubscriptionExpiresAtTimestamptzSQL safely parses an ISO-8601 / RFC3339
// date or timestamp string from JSONB into timestamptz, failing open to NULL on
// malformed strings or impossible calendar dates (e.g. 2026-02-30) via jsonpath
// silent mode rather than a bare ::timestamptz cast.
func tkParseSubscriptionExpiresAtTimestamptzSQL(rawExpr string) string {
	trimmed := "btrim(" + rawExpr + ")"
	dateOnly := "(" +
		"jsonb_path_query_first_tz(to_jsonb(" + trimmed + " || 'T00:00:00+00:00'), '$.datetime()', '{}'::jsonb, true) #>> '{}'" +
		")::timestamptz"
	dateTimeNoTZ := "(" +
		"jsonb_path_query_first_tz(" +
		"to_jsonb(replace(regexp_replace(" + trimmed + ", '(\\.[0-9]{6})[0-9]+$', '\\1'), ' ', 'T') || '+00:00'), " +
		"'$.datetime()', '{}'::jsonb, true" +
		") #>> '{}'" +
		")::timestamptz"
	dateTimeWithTZ := "(" +
		"jsonb_path_query_first_tz(" +
		"to_jsonb(" +
		"regexp_replace(" +
		"regexp_replace(" +
		"regexp_replace(" +
		"replace(" +
		"regexp_replace(" + trimmed + ", '(\\.[0-9]{6})[0-9]+([Zz]|[+-][0-9]{2}(:?[0-9]{2})?)$', '\\1\\2'), " +
		"' ', 'T'" +
		"), " +
		"'[Zz]$', '+00:00'" +
		"), " +
		"'([+-][0-9]{2})([0-9]{2})$', '\\1:\\2'" +
		"), " +
		"'([+-][0-9]{2})$', '\\1:00'" +
		")" +
		"), " +
		"'$.datetime()', '{}'::jsonb, true" +
		") #>> '{}'" +
		")::timestamptz"

	return "CASE WHEN " + trimmed + " ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}' THEN (" +
		"CASE " +
		"WHEN " + trimmed + " ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}$' THEN " + dateOnly + " " +
		"WHEN " + trimmed + " ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}[T ][0-9]{2}:[0-9]{2}:[0-9]{2}(\\.[0-9]+)?$' THEN " + dateTimeNoTZ + " " +
		"WHEN " + trimmed + " ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}[T ][0-9]{2}:[0-9]{2}:[0-9]{2}(\\.[0-9]+)?([Zz]|[+-][0-9]{2}(:?[0-9]{2})?)$' THEN " + dateTimeWithTZ + " " +
		"END" +
		") END"
}
