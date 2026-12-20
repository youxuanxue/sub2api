//go:build unit

package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type fakeQuotaRepoForAdmin struct {
	service.UserPlatformQuotaRepository
	records         []service.UserPlatformQuotaRecord
	recordsByUserID map[int64][]service.UserPlatformQuotaRecord
	batchCalledIDs  []int64
	batchCallCount  int
	err             error
}

func (f *fakeQuotaRepoForAdmin) ListByUser(_ context.Context, _ int64) ([]service.UserPlatformQuotaRecord, error) {
	return f.records, f.err
}

func (f *fakeQuotaRepoForAdmin) ListByUserIDs(_ context.Context, userIDs []int64) (map[int64][]service.UserPlatformQuotaRecord, error) {
	f.batchCallCount++
	f.batchCalledIDs = append([]int64(nil), userIDs...)
	if f.err != nil {
		return nil, f.err
	}
	if f.recordsByUserID != nil {
		return f.recordsByUserID, nil
	}
	return map[int64][]service.UserPlatformQuotaRecord{}, nil
}

func newAdminQuotaTestContext(w *httptest.ResponseRecorder) *gin.Context {
	c, _ := gin.CreateTestContext(w)
	req, _ := http.NewRequest(http.MethodGet, "/", nil)
	c.Request = req
	return c
}

func TestAdminGetUserPlatformQuotas_IncludesWindowStart(t *testing.T) {
	start := time.Now().Add(-1 * time.Hour)
	repo := &fakeQuotaRepoForAdmin{records: []service.UserPlatformQuotaRecord{{
		UserID: 99, Platform: "anthropic",
		DailyUsageUSD: 1.0, DailyWindowStart: &start,
	}}}
	h := &UserHandler{userPlatformQuotaRepo: repo, adminService: newStubAdminService()}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c := newAdminQuotaTestContext(w)
	c.Params = []gin.Param{{Key: "id", Value: "99"}}
	h.GetUserPlatformQuotas(c)

	if w.Code != 200 {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"daily_window_start"`) {
		t.Errorf("admin response missing daily_window_start, got: %s", w.Body.String())
	}
}

func TestAdminGetUserPlatformQuotas_InvalidIDReturns400(t *testing.T) {
	h := &UserHandler{userPlatformQuotaRepo: &fakeQuotaRepoForAdmin{}}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c := newAdminQuotaTestContext(w)
	c.Params = []gin.Param{{Key: "id", Value: "abc"}}
	h.GetUserPlatformQuotas(c)
	if w.Code < 400 || w.Code >= 500 {
		t.Errorf("invalid id should yield 4xx, got %d", w.Code)
	}
}

func TestAdminGetUserPlatformQuotas_EmptyReturnsEmptyArray(t *testing.T) {
	repo := &fakeQuotaRepoForAdmin{records: nil}
	h := &UserHandler{userPlatformQuotaRepo: repo, adminService: newStubAdminService()}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c := newAdminQuotaTestContext(w)
	c.Params = []gin.Param{{Key: "id", Value: "99"}}
	h.GetUserPlatformQuotas(c)
	if w.Code != 200 {
		t.Errorf("empty list should be 200, got %d", w.Code)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	data, ok := body["data"].(map[string]any)
	if !ok {
		t.Fatalf("response missing data object: %v", body)
	}
	quotas, ok := data["platform_quotas"].([]any)
	if !ok {
		t.Fatalf("data.platform_quotas missing or wrong type: %v", data)
	}
	if len(quotas) != 0 {
		t.Errorf("expected empty platform_quotas, got %d entries: %v", len(quotas), quotas)
	}
}

func TestAdminGetUserPlatformQuotas_NilRepoReturnsEmpty(t *testing.T) {
	h := &UserHandler{userPlatformQuotaRepo: nil}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c := newAdminQuotaTestContext(w)
	c.Params = []gin.Param{{Key: "id", Value: "1"}}
	h.GetUserPlatformQuotas(c)
	if w.Code != 200 {
		t.Errorf("nil repo should return 200 empty, got %d", w.Code)
	}
}

// TestAdminGetUserPlatformQuotas_UserNotFoundReturns404 验证 GET 在用户不存在时返回 404
// （与 PUT / POST reset 端点行为一致；review fix：原实现返回空数组会让 admin 界面误判用户存在）
func TestAdminGetUserPlatformQuotas_UserNotFoundReturns404(t *testing.T) {
	adminSvc := newStubAdminService()
	adminSvc.getUserErr = infraerrors.NotFound("USER_NOT_FOUND", "user not found")
	repo := &fakeQuotaRepoForAdmin{records: nil}
	h := &UserHandler{userPlatformQuotaRepo: repo, adminService: adminSvc}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c := newAdminQuotaTestContext(w)
	c.Params = []gin.Param{{Key: "id", Value: "999"}}
	h.GetUserPlatformQuotas(c)
	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404 for non-existent user, got %d: %s", w.Code, w.Body.String())
	}
}

func newAdminQuotaBatchContext(w *httptest.ResponseRecorder, body string) *gin.Context {
	c, _ := gin.CreateTestContext(w)
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/admin/users/platform-quotas/batch", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	c.Request = req
	return c
}

func TestAdminBatchGetUsersPlatformQuotas_EmptyReturnsEmptyMapWithoutRepoCall(t *testing.T) {
	repo := &fakeQuotaRepoForAdmin{}
	h := &UserHandler{userPlatformQuotaRepo: repo}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c := newAdminQuotaBatchContext(w, `{"user_ids":[]}`)

	h.BatchGetUsersPlatformQuotas(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if repo.batchCallCount != 0 {
		t.Fatalf("expected 0 repo calls for empty user_ids, got %d", repo.batchCallCount)
	}
	var resp struct {
		Data struct {
			Quotas map[string][]map[string]any `json:"quotas"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(resp.Data.Quotas) != 0 {
		t.Fatalf("expected empty quotas map, got %+v", resp.Data.Quotas)
	}
}

func TestAdminBatchGetUsersPlatformQuotas_MultiUserDedupAndWindowStart(t *testing.T) {
	now := time.Now().UTC()
	activeStart := now.Add(-1 * time.Hour)
	expiredStart := now.Add(-72 * time.Hour)
	limit := 50.0
	repo := &fakeQuotaRepoForAdmin{
		recordsByUserID: map[int64][]service.UserPlatformQuotaRecord{
			10: {{
				UserID:           10,
				Platform:         "anthropic",
				DailyLimitUSD:    &limit,
				DailyUsageUSD:    12.5,
				DailyWindowStart: &activeStart,
			}},
			20: {{
				UserID:           20,
				Platform:         "openai",
				DailyLimitUSD:    &limit,
				DailyUsageUSD:    9.0,
				DailyWindowStart: &expiredStart, // expired -> lazy-zeroed to 0
			}},
		},
	}
	h := &UserHandler{userPlatformQuotaRepo: repo}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	// Include duplicates, unsorted order, and non-positive IDs.
	c := newAdminQuotaBatchContext(w, `{"user_ids":[30, 10, 0, -5, 20, 10]}`)

	h.BatchGetUsersPlatformQuotas(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if repo.batchCallCount != 1 {
		t.Fatalf("expected 1 batched repo call, got %d", repo.batchCallCount)
	}
	if len(repo.batchCalledIDs) != 3 || repo.batchCalledIDs[0] != 10 || repo.batchCalledIDs[1] != 20 || repo.batchCalledIDs[2] != 30 {
		t.Fatalf("expected deduplicated sorted positive IDs [10 20 30], got %v", repo.batchCalledIDs)
	}

	var resp struct {
		Data struct {
			Quotas map[string][]map[string]any `json:"quotas"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if len(resp.Data.Quotas["10"]) != 1 {
		t.Fatalf("expected 1 quota for user 10, got %+v", resp.Data.Quotas["10"])
	}
	if _, hasWindowStart := resp.Data.Quotas["10"][0]["daily_window_start"]; !hasWindowStart {
		t.Fatalf("expected daily_window_start in admin batch response: %+v", resp.Data.Quotas["10"][0])
	}
	if len(resp.Data.Quotas["20"]) != 1 {
		t.Fatalf("expected 1 quota for user 20, got %+v", resp.Data.Quotas["20"])
	}
	if usage, _ := resp.Data.Quotas["20"][0]["daily_usage_usd"].(float64); usage != 0 {
		t.Fatalf("expected expired daily_usage_usd to lazy-zero to 0, got %v", usage)
	}
	// User 30 has no quota rows -> empty slice []
	if items, ok := resp.Data.Quotas["30"]; !ok || len(items) != 0 {
		t.Fatalf("expected empty slice for user 30, got ok=%v items=%+v", ok, items)
	}
}

func TestAdminBatchGetUsersPlatformQuotas_RejectsOverMaxIDs(t *testing.T) {
	ids := make([]int64, maxBatchUserPlatformQuotaIDs+1)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	raw, _ := json.Marshal(map[string]any{"user_ids": ids})

	repo := &fakeQuotaRepoForAdmin{}
	h := &UserHandler{userPlatformQuotaRepo: repo}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c := newAdminQuotaBatchContext(w, string(raw))

	h.BatchGetUsersPlatformQuotas(c)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when user_ids exceeds %d, got %d: %s", maxBatchUserPlatformQuotaIDs, w.Code, w.Body.String())
	}
	if repo.batchCallCount != 0 {
		t.Fatalf("repo must not be called when limit exceeded, got %d calls", repo.batchCallCount)
	}
}

func TestAdminBatchGetUsersPlatformQuotas_NilRepoAndRepoError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// Nil repo returns 200 with empty map (matches GetUserPlatformQuotas)
	hNil := &UserHandler{userPlatformQuotaRepo: nil}
	wNil := httptest.NewRecorder()
	hNil.BatchGetUsersPlatformQuotas(newAdminQuotaBatchContext(wNil, `{"user_ids":[1,2]}`))
	if wNil.Code != http.StatusOK {
		t.Fatalf("expected 200 for nil repo, got %d", wNil.Code)
	}

	// Repo error surfaces as 5xx
	hErr := &UserHandler{userPlatformQuotaRepo: &fakeQuotaRepoForAdmin{err: errors.New("db down")}}
	wErr := httptest.NewRecorder()
	hErr.BatchGetUsersPlatformQuotas(newAdminQuotaBatchContext(wErr, `{"user_ids":[1,2]}`))
	if wErr.Code < 500 {
		t.Fatalf("expected 5xx on repo error, got %d: %s", wErr.Code, wErr.Body.String())
	}
}

func TestAdminBatchGetUsersPlatformQuotas_RestrictedAdminPermission(t *testing.T) {
	const route = "/api/v1/admin/users/platform-quotas/batch"
	if adminaccess.RouteAllowed(adminaccess.Policy{}, http.MethodPost, route) {
		t.Fatal("empty policy must not allow batch platform quotas route")
	}
	if adminaccess.RouteAllowed(adminaccess.Policy{GlobalPermissions: []string{"users.read"}}, http.MethodPost, route) {
		t.Fatal("users.read must not implicitly allow batch platform quotas route")
	}
	if !adminaccess.RouteAllowed(adminaccess.Policy{GlobalPermissions: []string{"users.quotas.read"}}, http.MethodPost, route) {
		t.Fatal("users.quotas.read must allow batch platform quotas route")
	}
}
