package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func setupAPIKeyHandler(adminSvc service.AdminService, creators ...adminUserAPIKeyCreator) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	var creator adminUserAPIKeyCreator
	if len(creators) > 0 {
		creator = creators[0]
	}
	h := NewAdminAPIKeyHandler(adminSvc, nil)
	if creator != nil {
		h.apiKeyCreator = creator
	}
	router.PUT("/api/v1/admin/api-keys/:id", h.UpdateGroup)
	router.POST("/api/v1/admin/users/:id/api-keys", h.CreateForUser)
	return router
}

func TestAdminAPIKeyHandler_UpdateGroup_InvalidID(t *testing.T) {
	router := setupAPIKeyHandler(newStubAdminService())
	body := `{"group_id": 2}`

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/abc", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "Invalid API key ID")
}

func TestAdminAPIKeyHandler_UpdateGroup_InvalidJSON(t *testing.T) {
	router := setupAPIKeyHandler(newStubAdminService())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(`{bad json`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	// 安全审计 P2-1：绑定失败统一返回通用 "invalid request"，不透出 validator 字段/框架细节。
	// 这条经真实端点（bind 失败）兜住调用点，防上游合并把 "Invalid request: "+err.Error() 改回来。
	body := rec.Body.String()
	require.Contains(t, body, "invalid request")
	for _, leak := range []string{"Field validation", "Error:Field", "tag", "Request.", "Key:"} {
		require.NotContains(t, body, leak, "绑定失败响应不得泄露 validator/框架内部细节")
	}
}

func TestAdminAPIKeyHandler_UpdateGroup_KeyNotFound(t *testing.T) {
	router := setupAPIKeyHandler(newStubAdminService())
	body := `{"group_id": 2}`

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/999", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	// ErrAPIKeyNotFound maps to 404
	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestAdminAPIKeyHandler_UpdateGroup_BindGroup(t *testing.T) {
	router := setupAPIKeyHandler(newStubAdminService())
	body := `{"group_id": 2}`

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)

	var resp struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Equal(t, 0, resp.Code)

	var data struct {
		APIKey struct {
			ID      int64  `json:"id"`
			GroupID *int64 `json:"group_id"`
		} `json:"api_key"`
		AutoGrantedGroupAccess bool `json:"auto_granted_group_access"`
	}
	require.NoError(t, json.Unmarshal(resp.Data, &data))
	require.Equal(t, int64(10), data.APIKey.ID)
	require.NotNil(t, data.APIKey.GroupID)
	require.Equal(t, int64(2), *data.APIKey.GroupID)
}

func TestAdminAPIKeyHandler_UpdateGroup_Unbind(t *testing.T) {
	svc := newStubAdminService()
	gid := int64(2)
	svc.apiKeys[0].GroupID = &gid
	router := setupAPIKeyHandler(svc)
	body := `{"group_id": 0}`

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)

	var resp struct {
		Data struct {
			APIKey struct {
				GroupID *int64 `json:"group_id"`
			} `json:"api_key"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Nil(t, resp.Data.APIKey.GroupID)
}

func TestAdminAPIKeyHandler_ResetRateLimitUsage(t *testing.T) {
	svc := newStubAdminService()
	now := time.Now()
	svc.apiKeys[0].Usage5h = 1.2
	svc.apiKeys[0].Usage1d = 3.4
	svc.apiKeys[0].Usage7d = 5.6
	svc.apiKeys[0].Window5hStart = &now
	svc.apiKeys[0].Window1dStart = &now
	svc.apiKeys[0].Window7dStart = &now
	router := setupAPIKeyHandler(svc)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(`{"reset_rate_limit_usage":true}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)

	var resp struct {
		Data struct {
			APIKey struct {
				Usage5h       float64    `json:"usage_5h"`
				Usage1d       float64    `json:"usage_1d"`
				Usage7d       float64    `json:"usage_7d"`
				Window5hStart *time.Time `json:"window_5h_start"`
				Window1dStart *time.Time `json:"window_1d_start"`
				Window7dStart *time.Time `json:"window_7d_start"`
			} `json:"api_key"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Zero(t, resp.Data.APIKey.Usage5h)
	require.Zero(t, resp.Data.APIKey.Usage1d)
	require.Zero(t, resp.Data.APIKey.Usage7d)
	require.Nil(t, resp.Data.APIKey.Window5hStart)
	require.Nil(t, resp.Data.APIKey.Window1dStart)
	require.Nil(t, resp.Data.APIKey.Window7dStart)
}

func TestAdminAPIKeyHandler_UpdateGroup_ServiceError(t *testing.T) {
	svc := &failingUpdateGroupService{
		stubAdminService: newStubAdminService(),
		err:              errors.New("internal failure"),
	}
	router := setupAPIKeyHandler(svc)
	body := `{"group_id": 2}`

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

// H2: empty body → group_id is nil → no-op, returns original key
func TestAdminAPIKeyHandler_UpdateGroup_EmptyBody_NoChange(t *testing.T) {
	router := setupAPIKeyHandler(newStubAdminService())

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(`{}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)

	var resp struct {
		Code int `json:"code"`
		Data struct {
			APIKey struct {
				ID int64 `json:"id"`
			} `json:"api_key"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Equal(t, 0, resp.Code)
	require.Equal(t, int64(10), resp.Data.APIKey.ID)
}

// M2: service returns GROUP_NOT_ACTIVE → handler maps to 400
func TestAdminAPIKeyHandler_UpdateGroup_GroupNotActive(t *testing.T) {
	svc := &failingUpdateGroupService{
		stubAdminService: newStubAdminService(),
		err:              infraerrors.BadRequest("GROUP_NOT_ACTIVE", "target group is not active"),
	}
	router := setupAPIKeyHandler(svc)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(`{"group_id": 5}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "GROUP_NOT_ACTIVE")
}

// M2: service returns INVALID_GROUP_ID → handler maps to 400
func TestAdminAPIKeyHandler_UpdateGroup_NegativeGroupID(t *testing.T) {
	svc := &failingUpdateGroupService{
		stubAdminService: newStubAdminService(),
		err:              infraerrors.BadRequest("INVALID_GROUP_ID", "group_id must be non-negative"),
	}
	router := setupAPIKeyHandler(svc)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(`{"group_id": -5}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "INVALID_GROUP_ID")
}

// failingUpdateGroupService overrides AdminUpdateAPIKeyGroupID to return an error.
type failingUpdateGroupService struct {
	*stubAdminService
	err error
}

func (f *failingUpdateGroupService) AdminUpdateAPIKeyGroupID(_ context.Context, _ int64, _ *int64) (*service.AdminUpdateAPIKeyGroupIDResult, error) {
	return nil, f.err
}

type apiKeyCreatorStub struct {
	key *service.APIKey
	err error
}

func (s *apiKeyCreatorStub) CreateAsAdmin(_ context.Context, userID int64, req service.CreateAPIKeyRequest) (*service.APIKey, error) {
	if s.err != nil {
		return nil, s.err
	}
	if s.key != nil {
		clone := *s.key
		return &clone, nil
	}
	return &service.APIKey{
		ID:     42,
		UserID: userID,
		Key:    "tk_test_relay_key",
		Name:   req.Name,
		Status: service.StatusActive,
	}, nil
}

func TestAdminAPIKeyHandler_CreateForUser_InvalidUserID(t *testing.T) {
	router := setupAPIKeyHandler(newStubAdminService(), &apiKeyCreatorStub{})
	body := `{"name":"relay-us6","group_id":1,"routing_mode":"direct"}`

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/abc/api-keys", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "Invalid user ID")
}

func TestAdminAPIKeyHandler_CreateForUser_Success(t *testing.T) {
	router := setupAPIKeyHandler(newStubAdminService(), &apiKeyCreatorStub{})
	body := `{"name":"relay-us6","group_id":1,"routing_mode":"direct"}`

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/1/api-keys", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "tk_test_relay_key")
	require.Contains(t, rec.Body.String(), "relay-us6")
}

func TestAdminAPIKeyHandler_CreateForUser_UserNotFound(t *testing.T) {
	svc := &failingGetUserService{stubAdminService: newStubAdminService(), err: service.ErrUserNotFound}
	router := setupAPIKeyHandler(svc, &apiKeyCreatorStub{})
	body := `{"name":"relay-us6"}`

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/404/api-keys", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusNotFound, rec.Code)
}

type failingGetUserService struct {
	*stubAdminService
	err error
}

func (f *failingGetUserService) GetUser(_ context.Context, _ int64) (*service.User, error) {
	return nil, f.err
}

type apiKeyUpdaterStub struct {
	lastReq service.UpdateAPIKeyRequest
	key     *service.APIKey
	err     error
}

func (s *apiKeyUpdaterStub) Update(_ context.Context, id int64, userID int64, req service.UpdateAPIKeyRequest) (*service.APIKey, error) {
	s.lastReq = req
	if s.err != nil {
		return nil, s.err
	}
	out := &service.APIKey{
		ID:     id,
		UserID: userID,
		Status: service.StatusActive,
	}
	if s.key != nil {
		clone := *s.key
		out = &clone
	}
	if req.ModelAllowlist != nil {
		out.ModelAllowlist = *req.ModelAllowlist
	}
	return out, nil
}

func TestAdminAPIKeyHandler_CreateAndUpdateModelAllowlist(t *testing.T) {
	t.Run("create forwards model_allowlist and echoes in DTO", func(t *testing.T) {
		var captured service.CreateAPIKeyRequest
		creator := &apiKeyCreatorCaptureStub{
			onCreate: func(req service.CreateAPIKeyRequest) { captured = req },
		}
		router := setupAPIKeyHandler(newStubAdminService(), creator)
		body := `{"name":"scoped-key","routing_mode":"universal","model_allowlist":{"enabled":true,"models":["gpt-6.2","claude-sonnet-*"]}}`

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/1/api-keys", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.NotNil(t, captured.ModelAllowlist)
		require.True(t, captured.ModelAllowlist.Enabled)
		require.Equal(t, []string{"gpt-6.2", "claude-sonnet-*"}, captured.ModelAllowlist.Models)
		require.Contains(t, rec.Body.String(), `"model_allowlist":{"enabled":true,"models":["gpt-6.2","claude-sonnet-*"]}`)
	})

	t.Run("update forwards model_allowlist and echoes in DTO", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		updater := &apiKeyUpdaterStub{}
		h := NewAdminAPIKeyHandler(newStubAdminService(), nil)
		h.apiKeyUpdater = updater
		router := gin.New()
		router.PUT("/api/v1/admin/api-keys/:id", h.UpdateGroup)

		body := `{"model_allowlist":{"enabled":true,"models":["gpt-6.2"]}}`
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		require.NotNil(t, updater.lastReq.ModelAllowlist)
		require.True(t, updater.lastReq.ModelAllowlist.Enabled)
		require.Equal(t, []string{"gpt-6.2"}, updater.lastReq.ModelAllowlist.Models)
		require.Contains(t, rec.Body.String(), `"model_allowlist":{"enabled":true,"models":["gpt-6.2"]}`)
	})
}

type apiKeyCreatorCaptureStub struct {
	onCreate func(req service.CreateAPIKeyRequest)
}

func (s *apiKeyCreatorCaptureStub) CreateAsAdmin(_ context.Context, userID int64, req service.CreateAPIKeyRequest) (*service.APIKey, error) {
	if s.onCreate != nil {
		s.onCreate(req)
	}
	out := &service.APIKey{
		ID:     43,
		UserID: userID,
		Key:    "tk_test_scoped_key",
		Name:   req.Name,
		Status: service.StatusActive,
	}
	if req.ModelAllowlist != nil {
		out.ModelAllowlist = *req.ModelAllowlist
	}
	return out, nil
}
