//go:build unit

package service

import (
	"context"
	"testing"

	newapiconstant "github.com/QuantumNous/new-api/constant"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/stretchr/testify/require"
)

func newAPIGeminiChannel24ImageOnlyAccount(groupID int64) Account {
	account := Account{
		ID:          653,
		Name:        "tokensea/nano-as",
		Platform:    PlatformNewAPI,
		Type:        AccountTypeAPIKey,
		ChannelType: newapiconstant.ChannelTypeGemini,
		Status:      StatusActive,
		Schedulable: true,
		Concurrency: 10,
		GroupIDs:    []int64{groupID},
		Credentials: map[string]any{
			"api_key":                               "sk-tokensea-gemini-image",
			"base_url":                              "https://agent.tokensea.ai",
			ProtocolEndpointsExclusiveCredentialKey: true,
			"api_base_urls": map[string]any{
				APIProtocolChatCompletions: "https://agent.tokensea.ai",
			},
			"model_mapping": map[string]any{
				"gemini-3.1-flash-image": "gemini-3.1-flash-image",
				"gemini-3-pro-image":     "gemini-3-pro-image",
			},
		},
	}
	attachTestNativeDeclaredCapability(&account)
	return account
}

func TestIsNewAPIGeminiAPIKeyAndProtocolGovernance(t *testing.T) {
	imgAccount := newAPIGeminiChannel24ImageOnlyAccount(740)
	require.True(t, imgAccount.IsNewAPIGeminiAPIKey())
	require.True(t, protocolRoutingAccountHasNoTextModels(&imgAccount), "fixture must represent an image-only account")
	require.True(t, protocolRoutingGovernsAccount(&imgAccount), "image-only newapi channel_type=24 must stay governed")
	require.Equal(t, protocolrouter.GeminiEndpointNativeAPIKey, protocolGeminiEndpointProfile(&imgAccount))
	require.True(t, universalOpenAICompatAccountSupportsShape(&imgAccount, ShapeGemini))
	require.True(t, usesNativeGeminiImages(&imgAccount))

	identity, governed, err := BuildProtocolEndpointIdentity(&imgAccount)
	require.NoError(t, err)
	require.True(t, governed)
	require.Equal(t, string(protocolrouter.GeminiEndpointNativeAPIKey), identity.EndpointProfile)
	require.Equal(t, "24", identity.ChannelType)
	require.Equal(t, map[protocolrouter.Protocol]ProtocolEndpoint{
		protocolrouter.ProtocolGeminiGenerateContent: {
			URL:        "https://agent.tokensea.ai/v1beta/models/{model}:{action}",
			APIVersion: "v1beta",
		},
	}, identity.ProtocolEndpoints)
	require.Equal(t, []protocolrouter.Protocol{protocolrouter.ProtocolGeminiGenerateContent}, NativeDeclaredProtocolContract(identity))

	// Non-Gemini newapi accounts must NOT gain Gemini profile, ShapeGemini, or native Gemini images.
	for _, tc := range []struct {
		name        string
		account     Account
		wantGovern  bool
		wantShape   bool
		wantNativeI bool
	}{
		{
			name: "newapi openai image-only",
			account: Account{
				ID:          701,
				Platform:    PlatformNewAPI,
				Type:        AccountTypeAPIKey,
				ChannelType: newapiconstant.ChannelTypeOpenAI,
				Credentials: map[string]any{
					"api_key":       "sk-openai",
					"base_url":      "https://api.example.invalid",
					"model_mapping": map[string]any{"gemini-3.1-flash-image": "gemini-3.1-flash-image"},
				},
			},
			wantGovern:  false,
			wantShape:   false,
			wantNativeI: false,
		},
		{
			name: "newapi anthropic text",
			account: Account{
				ID:          702,
				Platform:    PlatformNewAPI,
				Type:        AccountTypeAPIKey,
				ChannelType: newapiconstant.ChannelTypeAnthropic,
				Credentials: map[string]any{
					"api_key":       "sk-anthropic",
					"base_url":      "https://api.example.invalid",
					"model_mapping": map[string]any{"claude-sonnet-4-6": "claude-sonnet-4-6"},
				},
			},
			wantGovern:  true,
			wantShape:   false,
			wantNativeI: false,
		},
		{
			name: "newapi vertex service account stays vertex not apikey",
			account: Account{
				ID:          703,
				Platform:    PlatformNewAPI,
				Type:        AccountTypeServiceAccount,
				ChannelType: newapiconstant.ChannelTypeVertexAi,
			},
			wantGovern:  true,
			wantShape:   true,
			wantNativeI: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			acc := tc.account
			require.False(t, acc.IsNewAPIGeminiAPIKey())
			require.Equal(t, tc.wantGovern, protocolRoutingGovernsAccount(&acc))
			require.Equal(t, tc.wantShape, universalOpenAICompatAccountSupportsShape(&acc, ShapeGemini))
			require.Equal(t, tc.wantNativeI, usesNativeGeminiImages(&acc))
			if acc.ChannelType != newapiconstant.ChannelTypeVertexAi {
				require.Equal(t, protocolrouter.GeminiEndpointNone, protocolGeminiEndpointProfile(&acc))
			}
		})
	}
}

func TestNewAPIGeminiChannel24ImageOnlyRoutesAcrossAllThreeProtocols(t *testing.T) {
	const model = "gemini-3.1-flash-image"
	const wantEndpoint = "https://agent.tokensea.ai/v1beta/models/gemini-3.1-flash-image:generateContent"

	for _, direct := range []bool{false, true} {
		mode := "universal"
		if direct {
			mode = "direct"
		}
		for _, tc := range []struct {
			name        string
			shape       UniversalShape
			path        string
			body        string
			wantAdapter protocolrouter.RouteAdapterID
			wantImages  bool
		}{
			{
				name:        "gemini_v1beta",
				shape:       ShapeGemini,
				path:        "/v1beta/models/" + model + ":generateContent",
				body:        `{"contents":[{"role":"user","parts":[{"text":"Draw a small green triangle"}]}],"generationConfig":{"responseModalities":["TEXT","IMAGE"]}}`,
				wantAdapter: protocolrouter.AdapterGeminiIdentity,
				wantImages:  false,
			},
			{
				name:        "openai_images_generations",
				shape:       ShapeOpenAIImages,
				path:        "/v1/images/generations",
				body:        `{"model":"gemini-3.1-flash-image","prompt":"Draw a small green triangle","aspect_ratio":"16:9"}`,
				wantAdapter: protocolrouter.AdapterGeminiIdentity,
				wantImages:  true,
			},
			{
				name:        "openai_chat_completions",
				shape:       ShapeOpenAIChat,
				path:        "/v1/chat/completions",
				body:        `{"model":"gemini-3.1-flash-image","messages":[{"role":"user","content":"Draw a small green triangle"}],"stream":false}`,
				wantAdapter: protocolrouter.AdapterChatToGemini,
				wantImages:  false,
			},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				group := grp(740, PlatformNewAPI, 1, false)
				group.AllowImageGeneration = true
				account := newAPIGeminiChannel24ImageOnlyAccount(group.ID)
				resolver, _, key := globalCandidateFixture([]Group{group}, []Account{account})
				if direct {
					key.RoutingMode = RoutingModeDirect
					key.Group = &group
					key.GroupID = &group.ID
				}

				ctx, state, err := resolver.PrepareCandidateRequest(context.Background(), key, tc.shape, tc.path, model, []byte(tc.body), "", "")
				require.NoError(t, err)
				require.NotNil(t, state)
				require.NotNil(t, state.current)
				require.Equal(t, account.ID, state.current.account.ID)
				require.NotNil(t, state.current.plan)
				require.Equal(t, tc.wantAdapter, state.current.plan.AdapterID())
				require.Equal(t, protocolrouter.ProtocolGeminiGenerateContent, state.current.plan.TargetProtocol())
				require.Equal(t, protocolrouter.GeminiEndpointNativeAPIKey, state.current.plan.GeminiProfile())
				require.Equal(t, wantEndpoint, state.current.plan.Endpoint())

				execCtx := WithGeminiImagesExecution(ctx)
				require.Equal(t, tc.wantImages, CandidateUsesNativeGeminiImages(execCtx))
			})
		}
	}
}

func TestNewAPIGeminiChannel24ImagesFailoverStaysNativeAndRejectsOpenAIChannel(t *testing.T) {
	group := grp(740, PlatformNewAPI, 1, false)
	group.AllowImageGeneration = true

	geminiAcc := newAPIGeminiChannel24ImageOnlyAccount(group.ID)
	geminiAcc.Priority = 0

	openAIAcc := globalCandidateAccount(851, 1, group.ID)
	openAIAcc.Platform = PlatformNewAPI
	openAIAcc.ChannelType = newapiconstant.ChannelTypeOpenAI
	openAIAcc.Credentials["model_mapping"] = map[string]any{"gemini-3.1-flash-image": "gemini-3.1-flash-image"}

	resolver, _, key := globalCandidateFixture([]Group{group}, []Account{geminiAcc, openAIAcc})
	body := []byte(`{"model":"gemini-3.1-flash-image","prompt":"Draw a blue cube"}`)
	ctx, state, err := resolver.PrepareCandidateRequest(context.Background(), key, ShapeOpenAIImages, "/v1/images/generations", "gemini-3.1-flash-image", body, "", "")
	require.NoError(t, err)
	require.Equal(t, geminiAcc.ID, state.current.account.ID)

	execCtx := WithGeminiImagesExecution(ctx)
	require.True(t, CandidateUsesNativeGeminiImages(execCtx))

	// Excluding the native Gemini newapi account must NOT fail over to the OpenAI-channel Images provider.
	_, err = state.selectAccount(execCtx, candidateSelectOptions{excluded: map[int64]struct{}{geminiAcc.ID: {}}})
	require.Error(t, err)
}

func TestNewAPIGeminiChannel24DiscoveryProjectsImagesProfile(t *testing.T) {
	group := grp(740, PlatformNewAPI, 1, false)
	group.AllowImageGeneration = true
	account := newAPIGeminiChannel24ImageOnlyAccount(group.ID)

	svc, key := candidateDiscoveryFixture([]Group{group}, []Account{account})
	models, err := svc.List(context.Background(), key, UniversalProtocolOpenAI)
	require.NoError(t, err)

	found := false
	for _, model := range models {
		if model.ID != "gemini-3.1-flash-image" {
			continue
		}
		for _, profile := range model.ImageGeneration {
			if profile.Endpoint == "/v1/images/generations" {
				found = true
				require.Equal(t, []int{1}, profile.Counts)
				require.False(t, profile.InputImage)
				require.True(t, profile.SoftAspectRatio)
			}
		}
	}
	require.True(t, found, "newapi channel_type=24 Gemini image model must advertise /v1/images/generations")
}
