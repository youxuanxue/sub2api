//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubUserAffiliateRepo struct {
	service.AffiliateRepository
	summary *service.AffiliateSummary
}

func (s *stubUserAffiliateRepo) ThawFrozenQuota(_ context.Context, _ int64) (float64, error) {
	return 0, nil
}

func (s *stubUserAffiliateRepo) EnsureUserAffiliate(_ context.Context, userID int64) (*service.AffiliateSummary, error) {
	if s.summary != nil {
		return s.summary, nil
	}
	return &service.AffiliateSummary{UserID: userID, AffCode: "TESTCODE"}, nil
}

func (s *stubUserAffiliateRepo) ListInvitees(_ context.Context, _ int64, _ int) ([]service.AffiliateInvitee, error) {
	return []service.AffiliateInvitee{}, nil
}

func TestUserHandler_AffiliateEndpoints_PerUserGate(t *testing.T) {
	gin.SetMode(gin.TestMode)

	repo := &userHandlerRepoStub{}
	userSvc := service.NewUserService(repo, nil, nil, nil)
	affSvc := service.NewAffiliateService(&stubUserAffiliateRepo{}, nil, nil, nil)
	uh := NewUserHandler(userSvc, nil, nil, nil, affSvc, nil)

	callEndpoint := func(method, path string, handlerFn gin.HandlerFunc, u *service.User, authenticated bool) *httptest.ResponseRecorder {
		repo.user = u
		r := gin.New()
		r.Handle(method, path, func(c *gin.Context) {
			if authenticated && u != nil {
				c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: u.ID})
			}
			handlerFn(c)
		})
		req := httptest.NewRequest(method, path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	// 1) Enterprise ToB user with AffiliateEnabled=false -> 403 on both GET /aff and POST /aff/transfer
	tobUser := &service.User{
		ID:               10,
		Email:            "ict@example.com",
		Role:             service.RoleUser,
		Status:           service.StatusActive,
		AffiliateEnabled: false,
	}
	require.Equal(t, http.StatusForbidden, callEndpoint(http.MethodGet, "/api/v1/user/aff", uh.GetAffiliate, tobUser, true).Code)
	require.Equal(t, http.StatusForbidden, callEndpoint(http.MethodPost, "/api/v1/user/aff/transfer", uh.TransferAffiliateQuota, tobUser, true).Code)

	// 2) Regular user with AffiliateEnabled=true -> 200 on GET /aff
	regularUser := &service.User{
		ID:               20,
		Email:            "user@example.com",
		Role:             service.RoleUser,
		Status:           service.StatusActive,
		AffiliateEnabled: true,
	}
	require.Equal(t, http.StatusOK, callEndpoint(http.MethodGet, "/api/v1/user/aff", uh.GetAffiliate, regularUser, true).Code)

	// 3) Admin -> 200 even if AffiliateEnabled=false
	adminUser := &service.User{
		ID:               30,
		Email:            "admin@example.com",
		Role:             service.RoleAdmin,
		Status:           service.StatusActive,
		AffiliateEnabled: false,
	}
	require.Equal(t, http.StatusOK, callEndpoint(http.MethodGet, "/api/v1/user/aff", uh.GetAffiliate, adminUser, true).Code)
}
