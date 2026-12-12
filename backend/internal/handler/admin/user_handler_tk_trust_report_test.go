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

type batchTrustReportAdminStub struct {
	stubAdminService
	lastUserIDs []int64
	lastEnabled bool
	affected    int
}

func (s *batchTrustReportAdminStub) BatchUpdateTrustReportEnabled(_ context.Context, userIDs []int64, enabled bool) (int, error) {
	s.lastUserIDs = append([]int64(nil), userIDs...)
	s.lastEnabled = enabled
	return s.affected, nil
}

func TestUserHandler_BatchUpdateTrustReport(t *testing.T) {
	gin.SetMode(gin.TestMode)

	stub := &batchTrustReportAdminStub{affected: 3}
	h := NewUserHandler(stub, nil, nil, nil, nil, nil, nil)
	r := gin.New()
	r.POST("/api/v1/admin/users/batch-trust-report", h.BatchUpdateTrustReport)

	// Missing trust_report_enabled -> 400
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/batch-trust-report", bytes.NewBufferString(`{"user_ids":[1,2]}`))
	reqBad.Header.Set("Content-Type", "application/json")
	recBad := httptest.NewRecorder()
	r.ServeHTTP(recBad, reqBad)
	require.Equal(t, http.StatusBadRequest, recBad.Code)

	// Valid whitelist enable -> 200
	reqOK := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/admin/users/batch-trust-report",
		bytes.NewBufferString(`{"user_ids":[11,22,33],"trust_report_enabled":true}`),
	)
	reqOK.Header.Set("Content-Type", "application/json")
	recOK := httptest.NewRecorder()
	r.ServeHTTP(recOK, reqOK)
	require.Equal(t, http.StatusOK, recOK.Code)
	require.Equal(t, []int64{11, 22, 33}, stub.lastUserIDs)
	require.True(t, stub.lastEnabled)

	var resp struct {
		Data struct {
			Affected int `json:"affected"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recOK.Body.Bytes(), &resp))
	require.Equal(t, 3, resp.Data.Affected)
}
