package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type userTierHandlerAdminStub struct {
	stubAdminService
	lastListFilters   service.UserListFilters
	lastCountsFilters service.UserListFilters
	countsResp        *service.UserTierCounts
	bulkIDs           []int64
	bulkStatus        string
	bulkResp          *service.BulkUpdateUserStatusResult
}

func (s *userTierHandlerAdminStub) ListUsers(
	_ context.Context,
	_, _ int,
	filters service.UserListFilters,
	_, _ string,
) ([]service.User, int64, error) {
	s.lastListFilters = filters
	return []service.User{
		{ID: 7, Email: "vip@acme.com", Role: service.RoleUser, Status: service.StatusActive, Balance: 50},
	}, 1, nil
}

func (s *userTierHandlerAdminStub) GetUserTierCounts(
	_ context.Context,
	filters service.UserListFilters,
) (*service.UserTierCounts, error) {
	s.lastCountsFilters = filters
	return s.countsResp, nil
}

func (s *userTierHandlerAdminStub) BulkUpdateUserStatus(
	_ context.Context,
	userIDs []int64,
	status string,
	_ int64,
) (*service.BulkUpdateUserStatusResult, error) {
	s.bulkIDs = append([]int64(nil), userIDs...)
	s.bulkStatus = status
	return s.bulkResp, nil
}

func TestUserHandler_ListWithTierAndTierCounts(t *testing.T) {
	gin.SetMode(gin.TestMode)

	stub := &userTierHandlerAdminStub{
		countsResp: &service.UserTierCounts{
			All:        240,
			ActivePaid: 35,
			TrialWatch: 25,
			Dormant:    180,
		},
	}
	h := NewUserHandler(stub, nil, nil, nil, nil, nil, nil)
	r := gin.New()
	r.GET("/api/v1/admin/users", h.List)
	r.GET("/api/v1/admin/users/tier-counts", h.GetTierCounts)

	// 1) Default empty tier -> normalized to "all"
	reqDefault := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users?page=1&page_size=20", nil)
	recDefault := httptest.NewRecorder()
	r.ServeHTTP(recDefault, reqDefault)
	require.Equal(t, http.StatusOK, recDefault.Code)
	require.Equal(t, service.UserTierAll, stub.lastListFilters.Tier)

	// 2) Explicit tier=active_paid -> forwarded
	reqPaid := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users?tier=active_paid&search=acme", nil)
	recPaid := httptest.NewRecorder()
	r.ServeHTTP(recPaid, reqPaid)
	require.Equal(t, http.StatusOK, recPaid.Code)
	require.Equal(t, service.UserTierActivePaid, stub.lastListFilters.Tier)
	require.Equal(t, "acme", stub.lastListFilters.Search)

	// 3) Invalid tier -> 400
	reqInvalid := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users?tier=invalid_tier", nil)
	recInvalid := httptest.NewRecorder()
	r.ServeHTTP(recInvalid, reqInvalid)
	require.Equal(t, http.StatusBadRequest, recInvalid.Code)

	// 4) GET /tier-counts forwards search, status, role, group_name, api_key_group_id, attr[...]
	reqCounts := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/admin/users/tier-counts?status=active&role=user&search=acme&group_name=VIP&api_key_group_id=12&attr[3]=enterprise",
		nil,
	)
	recCounts := httptest.NewRecorder()
	r.ServeHTTP(recCounts, reqCounts)
	require.Equal(t, http.StatusOK, recCounts.Code)
	require.Equal(t, "active", stub.lastCountsFilters.Status)
	require.Equal(t, "user", stub.lastCountsFilters.Role)
	require.Equal(t, "acme", stub.lastCountsFilters.Search)
	require.Equal(t, "VIP", stub.lastCountsFilters.GroupName)
	require.Equal(t, int64(12), stub.lastCountsFilters.APIKeyGroupID)
	require.Equal(t, "enterprise", stub.lastCountsFilters.Attributes[3])

	var countsResp struct {
		Data service.UserTierCounts `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recCounts.Body.Bytes(), &countsResp))
	require.Equal(t, int64(240), countsResp.Data.All)
	require.Equal(t, int64(35), countsResp.Data.ActivePaid)
	require.Equal(t, int64(25), countsResp.Data.TrialWatch)
	require.Equal(t, int64(180), countsResp.Data.Dormant)
}

func TestUserHandler_BulkUpdateStatus(t *testing.T) {
	gin.SetMode(gin.TestMode)

	stub := &userTierHandlerAdminStub{
		bulkResp: &service.BulkUpdateUserStatusResult{
			Status:       service.StatusDisabled,
			Requested:    3,
			Affected:     2,
			SkippedAdmin: 1,
			UpdatedIDs:   []int64{11, 22},
		},
	}
	h := NewUserHandler(stub, nil, nil, nil, nil, nil, nil)
	r := gin.New()
	r.POST("/api/v1/admin/users/bulk-status", h.BulkUpdateStatus)

	// Empty user_ids -> 400
	reqEmpty := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/bulk-status", bytes.NewBufferString(`{"user_ids":[],"status":"disabled"}`))
	reqEmpty.Header.Set("Content-Type", "application/json")
	recEmpty := httptest.NewRecorder()
	r.ServeHTTP(recEmpty, reqEmpty)
	require.Equal(t, http.StatusBadRequest, recEmpty.Code)

	// Invalid status -> 400
	reqBadStatus := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/bulk-status", bytes.NewBufferString(`{"user_ids":[11],"status":"deleted"}`))
	reqBadStatus.Header.Set("Content-Type", "application/json")
	recBadStatus := httptest.NewRecorder()
	r.ServeHTTP(recBadStatus, reqBadStatus)
	require.Equal(t, http.StatusBadRequest, recBadStatus.Code)

	// Valid bulk disable -> 200
	reqOK := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/admin/users/bulk-status",
		bytes.NewBufferString(`{"user_ids":[1,11,22],"status":"disabled"}`),
	)
	reqOK.Header.Set("Content-Type", "application/json")
	recOK := httptest.NewRecorder()
	r.ServeHTTP(recOK, reqOK)
	require.Equal(t, http.StatusOK, recOK.Code)
	require.Equal(t, []int64{1, 11, 22}, stub.bulkIDs)
	require.Equal(t, service.StatusDisabled, stub.bulkStatus)

	var resp struct {
		Data service.BulkUpdateUserStatusResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recOK.Body.Bytes(), &resp))
	require.Equal(t, 2, resp.Data.Affected)
	require.Equal(t, 1, resp.Data.SkippedAdmin)
	require.Equal(t, []int64{11, 22}, resp.Data.UpdatedIDs)
}
