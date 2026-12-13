package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type batchAffiliateAdminStub struct {
	stubAdminService
	lastUserIDs []int64
	lastEnabled bool
	affected    int
}

func (s *batchAffiliateAdminStub) BatchUpdateAffiliateEnabled(_ context.Context, userIDs []int64, enabled bool) (int, error) {
	s.lastUserIDs = append([]int64(nil), userIDs...)
	s.lastEnabled = enabled
	return s.affected, nil
}

func TestUserHandler_BatchUpdateAffiliate(t *testing.T) {
	gin.SetMode(gin.TestMode)

	stub := &batchAffiliateAdminStub{affected: 3}
	h := NewUserHandler(stub, nil, nil, nil, nil, nil, nil)
	r := gin.New()
	r.POST("/api/v1/admin/users/batch-affiliate", h.BatchUpdateAffiliate)

	// Missing affiliate_enabled -> 400
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/batch-affiliate", bytes.NewBufferString(`{"user_ids":[1,2]}`))
	reqBad.Header.Set("Content-Type", "application/json")
	recBad := httptest.NewRecorder()
	r.ServeHTTP(recBad, reqBad)
	require.Equal(t, http.StatusBadRequest, recBad.Code)

	// Valid enterprise ToB hide (affiliate_enabled=false) -> 200
	reqOK := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/admin/users/batch-affiliate",
		bytes.NewBufferString(`{"user_ids":[11,22,33],"affiliate_enabled":false}`),
	)
	reqOK.Header.Set("Content-Type", "application/json")
	recOK := httptest.NewRecorder()
	r.ServeHTTP(recOK, reqOK)
	require.Equal(t, http.StatusOK, recOK.Code)
	require.Equal(t, []int64{11, 22, 33}, stub.lastUserIDs)
	require.False(t, stub.lastEnabled)

	var resp struct {
		Data struct {
			Affected int `json:"affected"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recOK.Body.Bytes(), &resp))
	require.Equal(t, 3, resp.Data.Affected)
}
