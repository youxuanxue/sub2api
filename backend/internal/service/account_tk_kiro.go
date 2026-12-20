package service

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	kiroproto "github.com/Wei-Shaw/sub2api/internal/integration/kiro"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
)

// IsKiro reports whether the account is a Kiro (sixth platform) account.
// Kiro speaks the CodeWhisperer EventStream protocol (vendored in
// internal/integration/kiro) and is exposed through the native Anthropic
// /v1/messages path; it schedules in its own isolated pool and is
// intentionally NOT an OpenAI-compat member.
func (a *Account) IsKiro() bool {
	return a.Platform == PlatformKiro
}

const KiroDefaultTestModel = "claude-sonnet-4-5"

// KiroAdminTestModels returns the empirically-servable client-facing Claude model
// IDs for admin account tests and mapping presets. Dated Anthropic snapshot IDs
// (e.g. claude-haiku-4-5-20251001) are normalized by the Kiro translator before
// upstream; this list intentionally exposes the short undated IDs operators should
// pick in the admin UI. Live probe sources: ops/stage0/probe_kiro_claude_models.sh,
// ops/stage0/probe_kiro_upstream_models.sh, and ops/stage0/probe_kiro_upstream_thinking_fields.sh.
// Opus 5 returned HTTP 200 on independent us3/us4/us5/us6 OAuth accounts on 2026-07-26.
func KiroAdminTestModels() []claude.Model {
	return []claude.Model{
		{
			ID:          KiroDefaultTestModel,
			Type:        "model",
			DisplayName: "Claude Sonnet 4.5",
			CreatedAt:   "",
		},
		{
			ID:          "claude-haiku-4-5",
			Type:        "model",
			DisplayName: "Claude Haiku 4.5",
			CreatedAt:   "",
		},
		{
			ID:          "claude-haiku-5-5",
			Type:        "model",
			DisplayName: "Claude Haiku 5.5",
			CreatedAt:   "",
		},
		{
			ID:          "claude-sonnet-4-6",
			Type:        "model",
			DisplayName: "Claude Sonnet 4.6",
			CreatedAt:   "",
		},
		{
			ID:          "claude-sonnet-5",
			Type:        "model",
			DisplayName: "Claude Sonnet 5",
			CreatedAt:   "",
		},
		// Sonnet 5.5: gateway ID stays hyphenated (claude-sonnet-5-5); Kiro wire
		// MapModel rewrites to dotted claude-sonnet-5.5. Upstream 200 on us4
		// OAuth (edge-us-4) with model_id=claude-sonnet-5.5 on 2026-10-03.
		{
			ID:          "claude-sonnet-5-5",
			Type:        "model",
			DisplayName: "Claude Sonnet 5.5",
			CreatedAt:   "",
		},
		{
			ID:          "claude-opus-4-5",
			Type:        "model",
			DisplayName: "Claude Opus 4.5",
			CreatedAt:   "",
		},
		{
			ID:          "claude-opus-4-6",
			Type:        "model",
			DisplayName: "Claude Opus 4.6",
			CreatedAt:   "",
		},
		{
			ID:          "claude-opus-4-7",
			Type:        "model",
			DisplayName: "Claude Opus 4.7",
			CreatedAt:   "",
		},
		{
			ID:          "claude-opus-4-8",
			Type:        "model",
			DisplayName: "Claude Opus 4.8",
			CreatedAt:   "",
		},
		{
			ID:          "claude-opus-5",
			Type:        "model",
			DisplayName: "Claude Opus 5",
			CreatedAt:   "",
		},
		// Opus 5.5: gateway ID stays hyphenated (claude-opus-5-5); Kiro wire
		// MapModel rewrites to dotted claude-opus-5.5. Upstream 200 on us4
		// OAuth (edge-us-4) with model_id=claude-opus-5.5 on 2026-09-28.
		{
			ID:          "claude-opus-5-5",
			Type:        "model",
			DisplayName: "Claude Opus 5.5",
			CreatedAt:   "",
		},
		// Non-Claude GPT-5.6 models exposed natively by Kiro (verified on prod
		// account #320 via ops/stage0/probe_kiro_upstream_models.sh on 2026-12-20:
		// catalog_snapshot + HTTP 200 servable on gpt-5.6-sol).
		{
			ID:          "gpt-5.6-sol",
			Type:        "model",
			DisplayName: "GPT 5.6 Sol",
			CreatedAt:   "",
		},
		{
			ID:          "gpt-5.6-terra",
			Type:        "model",
			DisplayName: "GPT 5.6 Terra",
			CreatedAt:   "",
		},
		{
			ID:          "gpt-5.6-luna",
			Type:        "model",
			DisplayName: "GPT 5.6 Luna",
			CreatedAt:   "",
		},
	}
}

// supportedKiroCatalogModels is the set projection of KiroAdminTestModels.
// KiroAdminTestModels remains the owner; routing, account mapping, and the
// Claude public-catalog projection consume this derived set instead of keeping
// parallel Kiro model lists.
var supportedKiroCatalogModels = func() map[string]struct{} {
	models := KiroAdminTestModels()
	out := make(map[string]struct{}, len(models))
	for _, model := range models {
		if id := strings.TrimSpace(model.ID); id != "" {
			out[id] = struct{}{}
		}
	}
	return out
}()

// kiroSupportsModel checks the native Kiro model catalog.
func kiroSupportsModel(requestedModel string) bool {
	requestedModel = strings.TrimSpace(requestedModel)
	if requestedModel == "" {
		return true
	}
	// CC clients often send dated snapshot IDs (claude-haiku-4-5-20251001) while the
	// Kiro catalog lists short IDs (claude-haiku-4-5). NormalizeModelID only expands
	// short→dated; DenormalizeModelID collapses dated→short — both must be checked.
	candidates := []string{
		requestedModel,
		claude.NormalizeModelID(requestedModel),
		claude.DenormalizeModelID(requestedModel),
	}
	for _, candidate := range candidates {
		if _, ok := supportedKiroCatalogModels[candidate]; ok {
			return true
		}
	}
	return false
}

// kiroSupportsNonClaudeModel reports whether requestedModel is a non-Claude
// model explicitly present in Kiro's native catalog (e.g. gpt-5.6-sol/terra/luna).
func kiroSupportsNonClaudeModel(requestedModel string) bool {
	trimmed := strings.TrimSpace(requestedModel)
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "claude-") {
		return false
	}
	return kiroSupportsModel(trimmed)
}

// CanonicalKiroTLSProfileName is the sole Kiro TLS identity, captured from real
// kiro-cli traffic and seeded by the current forward migration. It remains
// distinct from the Claude Code canonical profile because the TLS stacks differ.
const CanonicalKiroTLSProfileName = "tk_canonical_kiro_cli"

// isKiroTLSFingerprintEnabled reports whether TLS fingerprint masking is active for
// this Kiro account. It is default-on: Kiro egresses to AWS CodeWhisperer where a
// Go-default ClientHello stands out and raises the ban risk (the community-observed
// failure mode). Operators can opt out per-account by setting
// extra.enable_tls_fingerprint=false. The profile is resolved by name in
// TLSFingerprintProfileService.ResolveTLSProfile when no explicit
// extra.tls_fingerprint_profile_id is bound.
func (a *Account) isKiroTLSFingerprintEnabled() bool {
	if a.Extra != nil {
		if v, ok := a.Extra["enable_tls_fingerprint"]; ok {
			if enabled, ok := v.(bool); ok {
				return enabled
			}
		}
	}
	return true
}

// IsKiroFileToolChunkingEnabled is an explicit per-account opt-in. Never coerce
// strings/numbers into true: additional client turns can increase cost.
func (a *Account) IsKiroFileToolChunkingEnabled() bool {
	if a == nil || !a.IsKiro() {
		return false
	}
	enabled, _ := a.Extra["kiro_file_tool_chunking"].(bool)
	return enabled
}

// IsKiroAutoModeTranscriptTrimEnabled is an explicit per-account opt-in
// (docs/approved/kiro-auto-mode-transcript-trim.md). The path ships with the
// gateway; missing/non-bool Extra stays off.
func (a *Account) IsKiroAutoModeTranscriptTrimEnabled() bool {
	if a == nil || !a.IsKiro() {
		return false
	}
	enabled, _ := a.Extra["kiro_auto_mode_transcript_trim"].(bool)
	return enabled
}

// ---- Typed credential getters (Kiro) ----

// GetKiroAccessToken returns the Kiro OAuth access token.
func (a *Account) GetKiroAccessToken() string { return a.GetCredential("access_token") }

// GetKiroRefreshToken returns the Kiro OAuth refresh token.
func (a *Account) GetKiroRefreshToken() string { return a.GetCredential("refresh_token") }

// GetKiroProfileArn returns the Kiro CodeWhisperer profile ARN (optional).
func (a *Account) GetKiroProfileArn() string { return a.GetCredential("profile_arn") }

// GetKiroRegion returns the Kiro AWS region credential (may be empty).
func (a *Account) GetKiroRegion() string { return a.GetCredential("region") }

// GetKiroAuthMethod returns the Kiro auth method: "social" or "idc".
func (a *Account) GetKiroAuthMethod() string { return a.GetCredential("auth_method") }

// GetKiroMachineID returns the Kiro machine id (optional).
func (a *Account) GetKiroMachineID() string { return a.GetCredential("machine_id") }

// GetKiroClientID returns the Kiro IdC client id (required when auth_method=="idc").
func (a *Account) GetKiroClientID() string { return a.GetCredential("client_id") }

// GetKiroClientSecret returns the Kiro IdC client secret (required when auth_method=="idc").
func (a *Account) GetKiroClientSecret() string { return a.GetCredential("client_secret") }

// GetKiroExpiresAt returns the Kiro access-token expiry, or nil if unset/unparseable.
func (a *Account) GetKiroExpiresAt() *time.Time { return a.GetCredentialAsTime("expires_at") }

// kiroDefaultRegion is the fallback AWS region used when the account has no
// explicit region credential.
const kiroDefaultRegion = "us-east-1"

// PersistKiroProfileArnIfChanged writes a freshly resolved profile_arn back to account
// credentials so subsequent usage/gateway calls do not repeat ListAvailableProfiles or
// keep sending a stale ARN that triggers HTTP 400 Invalid profileArn.
func PersistKiroProfileArnIfChanged(ctx context.Context, repo AccountRepository, account *Account, kiroAcct *kiroproto.Account) {
	if repo == nil || account == nil || kiroAcct == nil {
		return
	}
	resolved := strings.TrimSpace(kiroAcct.ProfileArn)
	if resolved == "" || resolved == account.GetKiroProfileArn() {
		return
	}
	merged := MergeCredentials(account.Credentials, map[string]any{"profile_arn": resolved})
	if err := persistAccountCredentials(ctx, repo, account, merged); err != nil {
		slog.Warn("persist_kiro_profile_arn_failed", "account_id", account.ID, "error", err)
	}
}

// toKiroProtoAccount maps the business Account onto the vendored kiroproto.Account
// shape consumed by internal/integration/kiro. The vendored ID field is a string,
// so the numeric account id is formatted as decimal. Region falls back to
// kiroDefaultRegion when empty.
func (a *Account) toKiroProtoAccount() *kiroproto.Account {
	if a == nil {
		return nil
	}
	region := a.GetKiroRegion()
	if region == "" {
		region = kiroDefaultRegion
	}
	proxyURL := ""
	if a.ProxyID != nil && a.Proxy != nil {
		proxyURL = a.Proxy.URL()
	}
	return &kiroproto.Account{
		ID:           strconv.FormatInt(a.ID, 10),
		AccessToken:  a.GetKiroAccessToken(),
		RefreshToken: a.GetKiroRefreshToken(),
		ProfileArn:   a.GetKiroProfileArn(),
		Region:       region,
		MachineId:    a.GetKiroMachineID(),
		AuthMethod:   a.GetKiroAuthMethod(),
		ClientID:     a.GetKiroClientID(),
		ClientSecret: a.GetKiroClientSecret(),
		ProxyURL:     proxyURL,
		Enabled:      true,
	}
}
