//go:build integration

package repository

import (
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (s *AccountRepoSuite) TestList_DefaultSortByNameAsc() {
	mustCreateAccount(s.T(), s.client, &service.Account{Name: "z-account"})
	mustCreateAccount(s.T(), s.client, &service.Account{Name: "a-account"})

	accounts, _, err := s.repo.List(s.ctx, pagination.PaginationParams{Page: 1, PageSize: 10})
	s.Require().NoError(err)
	s.Require().Len(accounts, 2)
	s.Require().Equal("a-account", accounts[0].Name)
	s.Require().Equal("z-account", accounts[1].Name)
}

func (s *AccountRepoSuite) TestListWithFilters_SortByPriorityDesc() {
	mustCreateAccount(s.T(), s.client, &service.Account{Name: "low-priority", Priority: 10})
	mustCreateAccount(s.T(), s.client, &service.Account{Name: "high-priority", Priority: 90})

	accounts, _, err := s.repo.ListWithFilters(s.ctx, pagination.PaginationParams{
		Page:      1,
		PageSize:  10,
		SortBy:    "priority",
		SortOrder: "desc",
	}, "", "", "", "", 0, "", 0)
	s.Require().NoError(err)
	s.Require().Len(accounts, 2)
	s.Require().Equal("high-priority", accounts[0].Name)
	s.Require().Equal("low-priority", accounts[1].Name)
}

func (s *AccountRepoSuite) TestListWithFilters_SortByUpstreamBillingRateWithMissingLast() {
	makeAccount := func(name, status string, rate any) {
		extra := map[string]any{}
		if rate != nil {
			extra[service.UpstreamBillingProbeExtraKey] = map[string]any{
				"status": status,
				"data":   map[string]any{"effective_rate_multiplier": rate},
			}
		}
		mustCreateAccount(s.T(), s.client, &service.Account{Name: name, Extra: extra})
	}
	makeAccount("high-rate", service.UpstreamBillingProbeStatusOK, 0.8)
	makeAccount("low-rate", service.UpstreamBillingProbeStatusOK, 0.03)
	makeAccount("missing-rate", "", nil)
	makeAccount("unsupported-with-retained-rate", service.UpstreamBillingProbeStatusUnsupported, 0.01)

	for _, tc := range []struct {
		order string
		want  []string
	}{
		{order: "asc", want: []string{"low-rate", "high-rate", "missing-rate", "unsupported-with-retained-rate"}},
		{order: "desc", want: []string{"high-rate", "low-rate", "unsupported-with-retained-rate", "missing-rate"}},
	} {
		accounts, _, err := s.repo.ListWithFilters(s.ctx, pagination.PaginationParams{
			Page: 1, PageSize: 10, SortBy: "upstream_billing_rate", SortOrder: tc.order,
		}, "", "", "", "", 0, "", 0)
		s.Require().NoError(err)
		s.Require().Len(accounts, 4)
		for i, name := range tc.want {
			s.Require().Equal(name, accounts[i].Name)
		}
	}
}

func (s *AccountRepoSuite) TestListWithFilters_SortByCurrentUpstreamBillingRateDuringPeak() {
	now := time.Now()
	locations := []string{"UTC", "Asia/Shanghai", "America/New_York", "Europe/London"}
	var timezone string
	var minute int
	for _, name := range locations {
		location, err := time.LoadLocation(name)
		s.Require().NoError(err)
		local := now.In(location)
		candidate := local.Hour()*60 + local.Minute()
		if candidate >= 2 && candidate <= 1436 {
			timezone = name
			minute = candidate
			break
		}
	}
	s.Require().NotEmpty(timezone)

	peakStart := fmt.Sprintf("%02d:%02d", (minute-2)/60, (minute-2)%60)
	peakEnd := fmt.Sprintf("%02d:%02d", (minute+3)/60, (minute+3)%60)
	mustCreateAccount(s.T(), s.client, &service.Account{
		Name: "current-peak-rate",
		Extra: map[string]any{
			service.UpstreamBillingProbeExtraKey: map[string]any{
				"status": service.UpstreamBillingProbeStatusOK,
				"data": map[string]any{
					"billing_scope":             "token",
					"resolved_rate_multiplier":  1.0,
					"effective_rate_multiplier": 1.0,
					"peak_rate_enabled":         true,
					"peak_start":                peakStart,
					"peak_end":                  peakEnd,
					"peak_rate_multiplier":      10.0,
					"timezone":                  timezone,
				},
			},
		},
	})
	mustCreateAccount(s.T(), s.client, &service.Account{
		Name: "current-off-peak-rate",
		Extra: map[string]any{
			service.UpstreamBillingProbeExtraKey: map[string]any{
				"status": service.UpstreamBillingProbeStatusOK,
				"data": map[string]any{
					"effective_rate_multiplier": 5.0,
				},
			},
		},
	})

	for _, tc := range []struct {
		order string
		want  []string
	}{
		{order: "asc", want: []string{"current-off-peak-rate", "current-peak-rate"}},
		{order: "desc", want: []string{"current-peak-rate", "current-off-peak-rate"}},
	} {
		accounts, _, err := s.repo.ListWithFilters(s.ctx, pagination.PaginationParams{
			Page: 1, PageSize: 10, SortBy: "upstream_billing_rate", SortOrder: tc.order,
		}, "", "", "", "", 0, "", 0)
		s.Require().NoError(err)
		s.Require().Len(accounts, 2)
		for i, name := range tc.want {
			s.Require().Equal(name, accounts[i].Name)
		}
	}
}

func (s *AccountRepoSuite) TestListWithFilters_SortByExpiresAtEffectiveAndNullsLast() {
	directSoon := mustCreateAccount(s.T(), s.client, &service.Account{
		Name: "direct-expires-soon",
		Credentials: map[string]any{
			// Direct accounts.expires_at must win over credentials.subscription_expires_at.
			"subscription_expires_at": "2028-06-01T00:00:00Z",
		},
	})
	_, err := s.client.Account.UpdateOneID(directSoon.ID).
		SetExpiresAt(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)).
		Save(s.ctx)
	s.Require().NoError(err)

	oauthParent := mustCreateAccount(s.T(), s.client, &service.Account{
		Name:     "oauth-parent-dec17",
		Platform: service.PlatformOpenAI,
		Type:     service.AccountTypeOAuth,
		Credentials: map[string]any{
			"subscription_expires_at": "2026-12-17T05:34:23+00:00",
		},
	})
	mustCreateAccount(s.T(), s.client, &service.Account{
		Name:            "oauth-shadow-inherits-dec17",
		Platform:        service.PlatformOpenAI,
		Type:            service.AccountTypeOAuth,
		ParentAccountID: &oauthParent.ID,
		QuotaDimension:  "spark",
	})
	mustCreateAccount(s.T(), s.client, &service.Account{
		Name:     "oauth-jan05-tz-offset",
		Platform: service.PlatformOpenAI,
		Type:     service.AccountTypeOAuth,
		Credentials: map[string]any{
			"subscription_expires_at": "2027-01-05T13:34:23.987654321+08:00",
		},
	})
	directFar := mustCreateAccount(s.T(), s.client, &service.Account{
		Name: "direct-expires-far",
	})
	_, err = s.client.Account.UpdateOneID(directFar.ID).
		SetExpiresAt(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)).
		Save(s.ctx)
	s.Require().NoError(err)

	mustCreateAccount(s.T(), s.client, &service.Account{
		Name: "null-no-expiry",
	})
	mustCreateAccount(s.T(), s.client, &service.Account{
		Name: "null-malformed-text",
		Credentials: map[string]any{
			"subscription_expires_at": "not-a-timestamp",
		},
	})
	mustCreateAccount(s.T(), s.client, &service.Account{
		Name: "null-impossible-feb30",
		Credentials: map[string]any{
			"subscription_expires_at": "2026-02-30T00:00:00Z",
		},
	})

	wantAsc := []string{
		"direct-expires-soon",
		"oauth-parent-dec17",
		"oauth-shadow-inherits-dec17",
		"oauth-jan05-tz-offset",
		"direct-expires-far",
		"null-no-expiry",
		"null-malformed-text",
		"null-impossible-feb30",
	}
	wantDesc := []string{
		"direct-expires-far",
		"oauth-jan05-tz-offset",
		"oauth-shadow-inherits-dec17",
		"oauth-parent-dec17",
		"direct-expires-soon",
		"null-impossible-feb30",
		"null-malformed-text",
		"null-no-expiry",
	}

	for _, lite := range []bool{false, true} {
		for _, tc := range []struct {
			order string
			want  []string
		}{
			{order: "asc", want: wantAsc},
			{order: "desc", want: wantDesc},
		} {
			params := pagination.PaginationParams{
				Page:      1,
				PageSize:  20,
				SortBy:    "expires_at",
				SortOrder: tc.order,
			}
			var accounts []service.Account
			if lite {
				accounts, _, err = s.repo.ListWithFiltersLite(s.ctx, params, "", "", "", "", 0, "", 0)
			} else {
				accounts, _, err = s.repo.ListWithFilters(s.ctx, params, "", "", "", "", 0, "", 0)
			}
			s.Require().NoError(err)
			s.Require().Len(accounts, len(tc.want))
			for i, wantName := range tc.want {
				s.Require().Equal(wantName, accounts[i].Name, "lite=%v order=%s index=%d", lite, tc.order, i)
			}
		}
	}
}
