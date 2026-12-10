//go:build unit

package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type newAPIGeminiCaptureUpstream struct {
	service.HTTPUpstream
	responseBody string
	urls         []string
	apiKeys      []string
	bodies       [][]byte
}

func (u *newAPIGeminiCaptureUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	raw, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	u.urls = append(u.urls, req.URL.String())
	u.apiKeys = append(u.apiKeys, req.Header.Get("x-goog-api-key"))
	u.bodies = append(u.bodies, raw)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(u.responseBody)),
	}, nil
}

func (u *newAPIGeminiCaptureUpstream) DoWithTLS(req *http.Request, proxy string, account int64, concurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxy, account, concurrency)
}

func TestNewAPIGeminiChannel24_V1BetaAndImagesGenerationsForwardNatively(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var pngBytes bytes.Buffer
	require.NoError(t, png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	encodedPNG := base64.StdEncoding.EncodeToString(pngBytes.Bytes())
	upstreamBody := `{"candidates":[{"content":{"role":"model","parts":[{"inlineData":{"mimeType":"image/png","data":"` + encodedPNG + `"}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":9,"candidatesTokenCount":1120,"totalTokenCount":1129,"candidatesTokensDetails":[{"modality":"IMAGE","tokenCount":1120}]}}`

	for _, direct := range []bool{false, true} {
		mode := "universal"
		if direct {
			mode = "direct"
		}
		for _, endpoint := range []string{"v1beta", "images"} {
			t.Run(mode+"/"+endpoint, func(t *testing.T) {
				upstream := &newAPIGeminiCaptureUpstream{responseBody: upstreamBody}
				cfg := &config.Config{RunMode: config.RunModeSimple}
				group := service.Group{
					ID:                   740,
					Platform:             service.PlatformNewAPI,
					Status:               service.StatusActive,
					Hydrated:             true,
					RateMultiplier:       1,
					AllowImageGeneration: true,
				}
				wsState := &candidateWSSocketState{
					user:   service.User{ID: 1, Status: service.StatusActive, Balance: 100, Concurrency: 4},
					groups: []service.Group{group},
				}
				userRepo := candidateWSUserRepo{state: wsState}
				groupRepo := candidateWSGroupRepo{state: wsState}
				subRepo := candidateWSSubscriptionRepo{state: wsState}

				account := service.Account{
					ID:          653,
					Name:        "tokensea/nano-as",
					Platform:    service.PlatformNewAPI,
					Type:        service.AccountTypeAPIKey,
					ChannelType: newapiconstant.ChannelTypeGemini,
					Status:      service.StatusActive,
					Schedulable: true,
					Concurrency: 10,
					GroupIDs:    []int64{group.ID},
					Credentials: map[string]any{
						"api_key":  "sk-tokensea-channel24",
						"base_url": "https://agent.tokensea.ai",
						"model_mapping": map[string]any{
							"gemini-3.1-flash-image": "gemini-3.1-flash-image",
						},
					},
				}
				attachHandlerTestProtocolCapability(t, &account, protocolrouter.ProtocolGeminiGenerateContent)

				repo := &geminiImagesIngressRepo{candidateNativeRepo: candidateNativeRepo{accounts: []service.Account{account}}}
				usage := &responsesIngressUsageRepo{}
				billing := service.NewBillingCacheService(nil, userRepo, subRepo, nil, nil, nil, cfg, nil)
				defer billing.Stop()
				gateway := service.NewGatewayService(repo, groupRepo, usage, nil, userRepo, subRepo, nil, nil, cfg, nil, nil, service.NewBillingService(cfg, nil), nil, billing, nil, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
				gemini := service.NewGeminiMessagesCompatService(repo, groupRepo, nil, nil, nil, nil, upstream, nil, cfg)
				h := NewGatewayHandler(gateway, nil, gemini, nil, nil, service.NewConcurrencyService(nil), billing, nil, nil, nil, nil, nil, nil, cfg, nil)
				h.SetProtocolRouter(service.NewProtocolRouter())

				keys := service.NewAPIKeyService(nil, userRepo, groupRepo, subRepo, nil, nil, cfg)
				service.ProvideTKUniversalModelsProvider(keys, gateway, nil, &service.OpenAIGatewayService{}, h.protocolRouter)

				key := &service.APIKey{
					ID:     638,
					UserID: 1,
					User:   &wsState.user,
				}
				if direct {
					key.RoutingMode = service.RoutingModeDirect
					key.GroupID = &group.ID
					key.Group = &group
				} else {
					key.RoutingMode = service.RoutingModeUniversal
				}

				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Set(string(middleware.ContextKeyAPIKey), key)
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})

				if endpoint == "v1beta" {
					body := `{"contents":[{"role":"user","parts":[{"text":"Draw a small green triangle"}]}],"generationConfig":{"responseModalities":["TEXT","IMAGE"]}}`
					path := "/v1beta/models/gemini-3.1-flash-image:generateContent"
					c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)).WithContext(context.Background())
					c.Params = gin.Params{{Key: "modelAction", Value: "gemini-3.1-flash-image:generateContent"}}
					_, err := keys.UniversalResolver().PrepareCandidateIngress(c, key, service.ShapeGemini, path, "gemini-3.1-flash-image", []byte(body), "")
					require.NoError(t, err)
					h.GeminiV1BetaModels(c)

					require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
					require.Equal(t, encodedPNG, gjson.Get(rec.Body.String(), "candidates.0.content.parts.0.inlineData.data").String())
				} else {
					body := `{"model":"gemini-3.1-flash-image","prompt":"Draw a small green triangle","aspect_ratio":"16:9"}`
					path := "/v1/images/generations"
					c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)).WithContext(context.Background())
					_, err := keys.UniversalResolver().PrepareCandidateIngress(c, key, service.ShapeOpenAIImages, path, "gemini-3.1-flash-image", []byte(body), "")
					require.NoError(t, err)
					c.Request = c.Request.WithContext(service.WithGeminiImagesExecution(c.Request.Context()))
					require.True(t, service.CandidateUsesNativeGeminiImages(c.Request.Context()))
					h.GeminiImageGenerations(c)

					require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
					require.Equal(t, encodedPNG, gjson.Get(rec.Body.String(), "data.0.b64_json").String())
					require.Equal(t, "16:9", gjson.GetBytes(upstream.bodies[0], "generationConfig.imageConfig.aspectRatio").String())
				}

				require.Len(t, upstream.urls, 1)
				require.Equal(t, "https://agent.tokensea.ai/v1beta/models/gemini-3.1-flash-image:generateContent", upstream.urls[0])
				require.Equal(t, "sk-tokensea-channel24", upstream.apiKeys[0])
				require.Len(t, usage.logs, 1)
				require.Equal(t, 1120, usage.logs[0].ImageOutputTokens)
			})
		}
	}
}
