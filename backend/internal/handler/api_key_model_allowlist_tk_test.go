package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGatewayModels_PerAPIKeyModelAllowlist_IntersectionAndNeverWidens(t *testing.T) {
	gin.SetMode(gin.TestMode)

	groupID := int64(32)
	h := newGatewayModelsHandlerForTest(
		&gatewayModelsAccountRepoStub{
			byGroup: map[int64][]service.Account{
				groupID: {
					{
						ID:       1,
						Platform: service.PlatformOpenAI,
						Credentials: map[string]any{
							"model_mapping": map[string]any{
								"gpt-5.4":      "gpt-5.4",
								"gpt-6.2":      "gpt-6.2",
								"gpt-6.2-mini": "gpt-6.2-mini",
								"o3-pro":       "o3-pro",
							},
						},
					},
				},
			},
		},
	)

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	c.Set(string(middleware2.ContextKeyAPIKey), &service.APIKey{
		RoutingMode: service.RoutingModeDirect,
		ModelAllowlist: service.GroupModelAllowlist{
			Enabled: true,
			// Includes o3-pro which is NOT in group allowlist — must never widen!
			Models: []string{"gpt-6.2*", "o3-pro"},
		},
		Group: &service.Group{
			ID:       groupID,
			Platform: service.PlatformOpenAI,
			ModelAllowlist: service.GroupModelAllowlist{
				Enabled: true,
				Models:  []string{"gpt-5.4", "gpt-6.2", "gpt-6.2-mini"},
			},
		},
	})

	h.Models(c)

	require.Equal(t, http.StatusOK, rec.Code)
	var got gatewayModelsResponseForTest
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.Equal(t, []string{"gpt-6.2", "gpt-6.2-mini"}, modelIDsForTest(got.Data))
}

func TestDirectCustomCapabilityIDs_UniversalKeyRespectsAPIKeyModelAllowlist(t *testing.T) {
	universalKey := &service.APIKey{
		RoutingMode: service.RoutingModeUniversal,
		ModelAllowlist: service.GroupModelAllowlist{
			Enabled: true,
			Models:  []string{"gpt-6.2", "claude-sonnet-*"},
		},
	}

	got := directCustomCapabilityIDs(universalKey, []string{
		"gpt-5.4",
		"gpt-6.2",
		"claude-sonnet-4-6",
		"claude-opus-4-6",
		"gemini-3-pro",
	})
	require.Equal(t, []string{"gpt-6.2", "claude-sonnet-4-6"}, got)
}

func TestAntigravityModels_PerAPIKeyModelAllowlistFiltersUniversalKey(t *testing.T) {
	gin.SetMode(gin.TestMode)

	h := &GatewayHandler{}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/antigravity/models", nil)
	c.Set(string(middleware2.ContextKeyAPIKey), &service.APIKey{
		RoutingMode: service.RoutingModeDirect,
		ModelAllowlist: service.GroupModelAllowlist{
			Enabled: true,
			Models:  []string{"gemini-2.5-pro"},
		},
	})

	h.AntigravityModels(c)
	require.Equal(t, http.StatusOK, rec.Code)

	var got struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	for _, m := range got.Data {
		require.Equal(t, "gemini-2.5-pro", m.ID)
	}
}

func TestGeminiV1BetaListModels_PerAPIKeyModelAllowlistFiltersFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)

	repo := &geminiAllowlistAccountRepoStub{gatewayModelsAccountRepoStub: gatewayModelsAccountRepoStub{
		byGroup: map[int64][]service.Account{
			42: {{ID: 2, Platform: service.PlatformAntigravity, Status: service.StatusActive, Schedulable: true}},
		},
	}}
	h := &GatewayHandler{
		geminiCompatService: service.NewGeminiMessagesCompatService(repo, nil, nil, nil, nil, nil, nil, nil, nil),
	}

	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1beta/models", nil)
	geminiGroupID := int64(42)
	c.Set(string(middleware2.ContextKeyAPIKey), &service.APIKey{
		GroupID: &geminiGroupID,
		ModelAllowlist: service.GroupModelAllowlist{
			Enabled: true,
			Models:  []string{"gemini-3.8-flash"},
		},
		Group: &service.Group{
			ID:       geminiGroupID,
			Platform: service.PlatformGemini,
			ModelAllowlist: service.GroupModelAllowlist{
				Enabled: true,
				Models:  []string{"gemini-3*"},
			},
		},
	})

	h.GeminiV1BetaListModels(c)

	require.Equal(t, http.StatusOK, rec.Code)
	var got struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	names := make([]string, 0, len(got.Models))
	for _, model := range got.Models {
		names = append(names, model.Name)
	}
	require.Equal(t, []string{"models/gemini-3.8-flash"}, names)
}

type stubAPIKeyCapabilityKeySource struct {
	key *service.APIKey
}

func (s *stubAPIKeyCapabilityKeySource) GetByID(_ context.Context, _ int64) (*service.APIKey, error) {
	return s.key, nil
}

type stubAPIKeyCapabilitySource struct {
	models []service.UniversalCapability
}

func (s *stubAPIKeyCapabilitySource) List(_ context.Context, _ *service.APIKey, _ service.UniversalProtocol) ([]service.UniversalCapability, error) {
	return s.models, nil
}

func TestAPIKeyHandler_GetCapabilities_FiltersByAPIKeyModelAllowlist(t *testing.T) {
	gin.SetMode(gin.TestMode)

	h := &APIKeyHandler{}
	h.SetCapabilityService(
		&stubAPIKeyCapabilityKeySource{
			key: &service.APIKey{
				ID:          55,
				UserID:      7,
				RoutingMode: service.RoutingModeUniversal,
				ModelAllowlist: service.GroupModelAllowlist{
					Enabled: true,
					Models:  []string{"gpt-6.2", "claude-sonnet-*"},
				},
			},
		},
		&stubAPIKeyCapabilitySource{
			models: []service.UniversalCapability{
				{ID: "gpt-6.2"},
				{ID: "claude-sonnet-4-6"},
				{ID: "claude-opus-4-6"},
				{ID: "gemini-3-pro"},
			},
		},
	)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 7})
		c.Next()
	})
	router.GET("/api/v1/keys/:id/capabilities", h.GetCapabilities)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/keys/55/capabilities", nil)
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	var resp struct {
		Data APIKeyCapabilitiesResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	ids := make([]string, 0, len(resp.Data.Models))
	for _, m := range resp.Data.Models {
		ids = append(ids, m.ID)
	}
	require.Equal(t, []string{"gpt-6.2", "claude-sonnet-4-6"}, ids)
}

func TestUsageEndpoints_EchoAPIKeyModelAllowlist(t *testing.T) {
	gin.SetMode(gin.TestMode)

	allowlist := service.GroupModelAllowlist{
		Enabled: true,
		Models:  []string{"gpt-6.2", "claude-sonnet-*"},
	}

	t.Run("usageQuotaLimited echoes model_allowlist when enabled", func(t *testing.T) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/v1/usage", nil)

		h := &GatewayHandler{}
		h.usageQuotaLimited(
			c,
			context.Background(),
			&service.APIKey{
				ID:             1,
				Quota:          100,
				QuotaUsed:      12.5,
				ModelAllowlist: allowlist,
			},
			nil,
			nil,
			nil,
		)

		require.Equal(t, http.StatusOK, rec.Code)
		var resp struct {
			Mode           string                       `json:"mode"`
			ModelAllowlist *service.GroupModelAllowlist `json:"model_allowlist"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Equal(t, "quota_limited", resp.Mode)
		require.NotNil(t, resp.ModelAllowlist)
		require.Equal(t, allowlist, *resp.ModelAllowlist)
	})

	t.Run("usageUnrestricted echoes model_allowlist when enabled and omits when disabled", func(t *testing.T) {
		h := &GatewayHandler{}

		rec1 := httptest.NewRecorder()
		c1, _ := gin.CreateTestContext(rec1)
		c1.Request = httptest.NewRequest(http.MethodGet, "/v1/usage", nil)
		h.usageUnrestricted(
			c1,
			context.Background(),
			&service.APIKey{
				ID:             2,
				User:           &service.User{ID: 7, Balance: 50},
				ModelAllowlist: allowlist,
			},
			middleware2.AuthSubject{UserID: 7},
			nil,
			nil,
			nil,
		)
		require.Equal(t, http.StatusOK, rec1.Code)
		var resp1 struct {
			ModelAllowlist *service.GroupModelAllowlist `json:"model_allowlist"`
		}
		require.NoError(t, json.Unmarshal(rec1.Body.Bytes(), &resp1))
		require.NotNil(t, resp1.ModelAllowlist)
		require.Equal(t, allowlist, *resp1.ModelAllowlist)

		rec2 := httptest.NewRecorder()
		c2, _ := gin.CreateTestContext(rec2)
		c2.Request = httptest.NewRequest(http.MethodGet, "/v1/usage", nil)
		h.usageUnrestricted(
			c2,
			context.Background(),
			&service.APIKey{
				ID:   3,
				User: &service.User{ID: 7, Balance: 50},
			},
			middleware2.AuthSubject{UserID: 7},
			nil,
			nil,
			nil,
		)
		require.Equal(t, http.StatusOK, rec2.Code)
		require.NotContains(t, rec2.Body.String(), "model_allowlist")
	})
}

func TestOpenAIResponsesWebSocket_PerAPIKeyModelAllowlist_FirstFrameAndSubsequentTurn(t *testing.T) {
	t.Run("first frame blocked by per-key allowlist closes with api key message", func(t *testing.T) {
		runOpenAIResponsesWebSocketUsageLogCase(t, openAIResponsesWSUsageLogCase{
			firstPayload: `{"type":"response.create","model":"gpt-4.1","stream":false}`,
			apiKeyModelAllowlist: service.GroupModelAllowlist{
				Enabled: true,
				Models:  []string{"gpt-5.4"},
			},
			ingressMode:             service.OpenAIWSIngressModePassthrough,
			firstFrameCloseExpected: true,
			closeReason:             `Model "gpt-4.1" is not allowed for this API key`,
		})
	})

	t.Run("universal key first frame blocked by per-key allowlist", func(t *testing.T) {
		runOpenAIResponsesWebSocketUsageLogCase(t, openAIResponsesWSUsageLogCase{
			firstPayload:      `{"type":"response.create","model":"gpt-4.1","stream":false}`,
			apiKeyRoutingMode: service.RoutingModeUniversal,
			apiKeyModelAllowlist: service.GroupModelAllowlist{
				Enabled: true,
				Models:  []string{"gpt-5.4"},
			},
			ingressMode:             service.OpenAIWSIngressModePassthrough,
			firstFrameCloseExpected: true,
			closeReason:             `Model "gpt-4.1" is not allowed for this API key`,
		})
	})

	t.Run("subsequent turn switching outside per-key allowlist closes connection", func(t *testing.T) {
		runOpenAIResponsesWebSocketUsageLogCase(t, openAIResponsesWSUsageLogCase{
			firstPayload:  `{"type":"response.create","model":"gpt-5.4","stream":false}`,
			secondPayload: `{"type":"response.create","model":"gpt-4.1","stream":false}`,
			apiKeyModelAllowlist: service.GroupModelAllowlist{
				Enabled: true,
				Models:  []string{"gpt-5.4"},
			},
			ingressMode:             service.OpenAIWSIngressModePassthrough,
			secondTurnCloseExpected: true,
			closeReason:             `Model "gpt-4.1" is not allowed for this API key`,
		})
	})

	t.Run("allowed model on per-key allowlist proceeds", func(t *testing.T) {
		got := runOpenAIResponsesWebSocketUsageLogCase(t, openAIResponsesWSUsageLogCase{
			firstPayload: `{"type":"response.create","model":"gpt-5.4","stream":false}`,
			apiKeyModelAllowlist: service.GroupModelAllowlist{
				Enabled: true,
				Models:  []string{"gpt-5.*"},
			},
		})
		require.Len(t, got.clientEvents, 1)
	})
}

func TestDTOAPIKeyFromService_MapsModelAllowlist(t *testing.T) {
	src := &service.APIKey{
		ID:     11,
		UserID: 3,
		Name:   "scoped",
		ModelAllowlist: service.GroupModelAllowlist{
			Enabled: true,
			Models:  []string{"gpt-6.2", "claude-sonnet-*"},
		},
	}
	got := dto.APIKeyFromService(src)
	require.NotNil(t, got)
	require.Equal(t, src.ModelAllowlist, got.ModelAllowlist)
}
