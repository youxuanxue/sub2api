//go:build unit

package service

import (
	"context"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestModelLaunchEmailSkinsAndBuiltInDrafts(t *testing.T) {
	skins := ListModelLaunchEmailSkins()
	require.Len(t, skins, 5)
	ids := []string{skins[0].ID, skins[1].ID, skins[2].ID, skins[3].ID, skins[4].ID}
	require.Equal(t, []string{"00", "01", "02", "04", "05"}, ids)

	drafts := BuiltInModelLaunchEmailDrafts()
	require.GreaterOrEqual(t, len(drafts), 3)

	// Every built-in preset must render cleanly in all 5 skins under the 30KB email limit
	// and never leak internal supplier or dark-theme tokens.
	for _, draft := range drafts {
		for _, skin := range skins {
			d := draft
			d.SkinID = skin.ID
			rendered, err := RenderModelLaunchEmail(d, "TokenKey", "https://tokenkey.dev", "https://tokenkey.dev/api/v1/settings/email-unsubscribe?token=abc")
			require.NoError(t, err)
			require.NotEmpty(t, rendered.Subject)
			require.Less(t, rendered.ByteLength, notificationEmailMaxHTMLLength)
			require.Contains(t, rendered.HTML, skin.Primary)
			require.Contains(t, rendered.HTML, "email-unsubscribe?token=abc")
			for _, forbidden := range []string{"Token Plan", "tokensea", "kiro", "火山", "阿里"} {
				require.NotContains(t, rendered.HTML, forbidden)
			}
		}
	}
}

func TestModelLaunchEmailRenderEscapesXSSAndRejectsUnsafeURLs(t *testing.T) {
	draft := ModelLaunchEmailDraft{
		SkinID:   "04",
		Locale:   "en",
		Headline: `<script>alert("xss")</script>`,
		Intro:    `Safe intro`,
		CTAURL:   `javascript:alert(1)`,
		Models: []ModelLaunchCardItem{
			{
				ModelID:     "minimax-m4",
				DisplayName: `<b>MiniMax</b>`,
				InputPer1M:  "$0.80",
				OutputPer1M: "$3.10",
			},
		},
	}
	rendered, err := RenderModelLaunchEmail(draft, "CallModel", "https://api.galaxywaveai.com", "javascript:evil()")
	require.NoError(t, err)
	require.NotContains(t, rendered.HTML, `<script>alert("xss")</script>`)
	require.Contains(t, rendered.HTML, `&lt;script&gt;alert(&#34;xss&#34;)&lt;/script&gt;`)
	require.NotContains(t, rendered.HTML, "javascript:")
	require.Contains(t, rendered.HTML, "https://api.galaxywaveai.com/models")
}

func TestModelLaunchUnsubscribeRoundTripAndRecipientFiltering(t *testing.T) {
	ctx := context.Background()
	repo := newNotificationEmailMemorySettingRepo()
	notifSvc := NewNotificationEmailService(repo, nil)
	settingSvc := NewSettingService(repo, &config.Config{})

	// 1) Verify native 1-click unsubscribe token round-trip for product.model_release
	// even when api_base_url includes a /v1 path suffix.
	require.NoError(t, repo.Set(ctx, SettingKeyAPIBaseURL, "https://api.tokenkey.dev/v1"))
	unsubURL, err := notifSvc.BuildModelReleaseUnsubscribeURL(ctx, "optout@gmail.com", "https://tokenkey.dev")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(unsubURL, "https://api.tokenkey.dev/api/v1/settings/email-unsubscribe?token="))
	token := strings.TrimPrefix(unsubURL, "https://api.tokenkey.dev/api/v1/settings/email-unsubscribe?token=")
	token = strings.ReplaceAll(token, "%2E", ".")

	res, err := notifSvc.Unsubscribe(ctx, token)
	require.NoError(t, err)
	require.True(t, res.Done)
	require.Equal(t, NotificationEmailEventModelRelease, res.Event)

	// 2) Add blacklisted email
	_, _, err = settingSvc.SetRegistrationEmailBlacklist(ctx, []string{"blocked@gmail.com"})
	require.NoError(t, err)

	users := []User{
		{ID: 1, Email: "admin@gmail.com", Role: RoleAdmin, Status: StatusActive},
		{ID: 2, Email: "enterprise1@tk.com", Role: RoleUser, Status: StatusActive},
		{
			ID:                 3,
			Email:              "enterprise2@tk.com",
			Username:           "AcmeCorp",
			Role:               RoleUser,
			Status:             StatusActive,
			TotalRecharged:     200,
			TrustReportEnabled: true,
			BalanceNotifyExtraEmails: []NotifyEmailEntry{
				{Email: "ops@acmecorp.io", Verified: true, Disabled: false},
				{Email: "unverified@acmecorp.io", Verified: false, Disabled: false},
			},
		},
		{ID: 4, Email: "disposable@2fa.vc", Role: RoleUser, Status: StatusActive},
		{ID: 5, Email: "optout@gmail.com", Role: RoleUser, Status: StatusActive, TotalRecharged: 50, TrustReportEnabled: true},
		{ID: 6, Email: "blocked@gmail.com", Role: RoleUser, Status: StatusActive, TotalRecharged: 50},
		{ID: 7, Email: "dev@gmail.com", Username: "DevUser", Role: RoleUser, Status: StatusActive, TotalRecharged: 20, TrustReportEnabled: false},
		{ID: 8, Email: "DEV@gmail.com", Username: "DupCase", Role: RoleUser, Status: StatusActive},
		{ID: 9, Email: "deadmx@bad-domain.xyz", Role: RoleUser, Status: StatusActive},
		{ID: 10, Email: "disabled@gmail.com", Role: RoleUser, Status: "disabled"},
	}

	stubMX := func(_ context.Context, domain string) (bool, error) {
		return domain != "bad-domain.xyz", nil
	}

	recipients, audit := ResolveModelLaunchRecipients(ctx, users, ModelLaunchRecipientFilterInput{
		Audience: ModelLaunchAudienceAllCustomers,
		CheckMX:  true,
	}, settingSvc, notifSvc, stubMX)

	require.Equal(t, 2, len(recipients))
	require.Equal(t, "dev@gmail.com", strings.ToLower(recipients[0].Email))
	require.Equal(t, "ops@acmecorp.io", strings.ToLower(recipients[1].Email))
	require.Equal(t, 1, audit.FilteredAdminCount)
	require.Equal(t, 3, audit.FilteredPlaceholderCount) // enterprise1@tk.com, enterprise2@tk.com, disposable@2fa.vc
	require.Equal(t, 1, audit.FilteredUnsubscribedCount)
	require.Equal(t, 1, audit.FilteredBlacklistedCount)
	require.Equal(t, 1, audit.FilteredInvalidOrMXCount)
	require.GreaterOrEqual(t, audit.ConsoleOnlyUsersCount, 1)

	// Audience: trust_whitelisted_only excludes non-whitelisted relay/regular accounts
	whitelistedRecs, wlAudit := ResolveModelLaunchRecipients(ctx, users, ModelLaunchRecipientFilterInput{
		Audience: ModelLaunchAudienceTrustWhitelisted,
	}, settingSvc, notifSvc, stubMX)
	require.Len(t, whitelistedRecs, 1)
	require.Equal(t, "ops@acmecorp.io", whitelistedRecs[0].Email)
	require.Equal(t, 1, wlAudit.EligibleCount)
}

func TestModelLaunchDraftSaveOverrideAndReset(t *testing.T) {
	ctx := context.Background()
	repo := newNotificationEmailMemorySettingRepo()
	settingSvc := NewSettingService(repo, &config.Config{})

	initial, err := settingSvc.GetModelLaunchEmailDrafts(ctx)
	require.NoError(t, err)
	require.Len(t, initial, 3)

	// Save a new custom draft
	afterAdd, saved, err := settingSvc.SaveModelLaunchEmailDraft(ctx, ModelLaunchEmailDraft{
		Name:   "Claude Opus 5.5 预备稿",
		SkinID: "04",
		Models: []ModelLaunchCardItem{{ModelID: "claude-opus-5-5", InputPer1M: "$5.00", OutputPer1M: "$25.00"}},
	})
	require.NoError(t, err)
	require.NotEmpty(t, saved.ID)
	require.Len(t, afterAdd, 4)

	// Delete custom draft
	afterDel, err := settingSvc.DeleteModelLaunchEmailDraft(ctx, saved.ID)
	require.NoError(t, err)
	require.Len(t, afterDel, 3)
}
