package service

import (
	"log/slog"
	"strings"
)

// tokensea / NewAPI content-policy 403 (prod 2026-12-04, accounts 136/218).
//
// Upstream body (Anthropic-shaped) looks like:
//
//	{"type":"error","error":{"message":"该请求被上游内容策略拒绝，或当前用户标识已被限制。请调整请求内容；…"}}
//
// The message mentions identity restriction as an OR-clause, but the action
// advice is "调整请求内容" — this is a REQUEST-scoped content-policy reject,
// not account-standing death. handle403's generic non-OpenAI branch used to
// call handleAuthError → SetError, which emptied the tokensea-only fable pool
// and turned follow-up traffic into "Unsupported model" 404s.
//
// Match tightly on the content-policy phrasing. Do NOT widen to bare
// "Access forbidden" / identity-only bans; those still belong on the account
// penalty ladder.
var upstreamContentPolicy403Markers = []string{
	"内容策略拒绝",
	"请调整请求内容",
	"blocked by content policy",
	"blocked by our content policy",
	"content_policy_violation",
}

// tkIsUpstreamContentPolicy403 reports whether a 403 body/message is an
// upstream content-policy rejection that must not SetError / cool the account.
func tkIsUpstreamContentPolicy403(upstreamMsg string, responseBody []byte) bool {
	hay := strings.ToLower(upstreamMsg)
	if len(responseBody) > 0 {
		hay += " " + strings.ToLower(string(responseBody))
	}
	if hay == "" {
		return false
	}
	for _, m := range upstreamContentPolicy403Markers {
		if strings.Contains(hay, strings.ToLower(m)) {
			return true
		}
	}
	return false
}

// tkSkipContentPolicy403AccountPenalty logs and returns the handle403 outcome
// for a content-policy 403: no account mutation, shouldDisable=false so the
// gateway does not treat this as an account-level failover signal.
func tkSkipContentPolicy403AccountPenalty(account *Account, upstreamMsg string) (shouldDisable bool) {
	accountID := int64(0)
	platform := ""
	if account != nil {
		accountID = account.ID
		platform = account.Platform
	}
	slog.Info("upstream_content_policy_403_skip_account_penalty",
		"account_id", accountID,
		"platform", platform,
		"upstream_msg", upstreamMsg)
	return false
}
