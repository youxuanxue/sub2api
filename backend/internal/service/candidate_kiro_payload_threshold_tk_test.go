//go:build unit

package service

import (
	"bytes"
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/stretchr/testify/require"
)

func kiroThresholdTestAccount(id int64, platform, accountType string, priority int, groupIDs ...int64) Account {
	a := Account{
		ID:          id,
		Platform:    platform,
		Type:        accountType,
		Status:      StatusActive,
		Schedulable: true,
		Priority:    priority,
		Concurrency: 10,
		GroupIDs:    groupIDs,
		Credentials: map[string]any{
			"api_key":  "test-only",
			"base_url": "https://upstream.example.test",
		},
		Extra: map[string]any{},
	}
	if platform == PlatformKiro {
		a.Credentials = map[string]any{
			"access_token": "test-kiro-token",
			"profile_arn":  "arn:aws:codewhisperer:us-east-1:000000000000:profile/test",
		}
	} else if platform == PlatformOpenAI && accountType == AccountTypeOAuth {
		a.Credentials = map[string]any{
			"access_token":       "test-openai-oauth-token",
			"chatgpt_account_id": "acct_test",
		}
	} else if platform == PlatformAnthropic && accountType == AccountTypeOAuth {
		a.Credentials = map[string]any{
			"access_token": "test-anthropic-oauth-token",
		}
	}
	if platform == PlatformNewAPI {
		a.ChannelType = 14
	}
	return a
}

func makePayloadWithExactLen(model string, totalLen int, isResponses bool) []byte {
	var prefix, suffix []byte
	if isResponses {
		prefix = []byte(`{"model":"` + model + `","input":"`)
		suffix = []byte(`"}`)
	} else {
		prefix = []byte(`{"model":"` + model + `","max_tokens":16,"messages":[{"role":"user","content":"`)
		suffix = []byte(`"}]}`)
	}
	padLen := totalLen - len(prefix) - len(suffix)
	if padLen < 0 {
		padLen = 0
	}
	out := make([]byte, 0, len(prefix)+padLen+len(suffix))
	out = append(out, prefix...)
	out = append(out, bytes.Repeat([]byte("a"), padLen)...)
	out = append(out, suffix...)
	return out
}

func TestCandidateKiroPayloadRankExactBoundary(t *testing.T) {
	kiro := &Account{ID: 1, Platform: PlatformKiro, Type: AccountTypeOAuth}
	openai := &Account{ID: 2, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	anthropic := &Account{ID: 3, Platform: PlatformAnthropic, Type: AccountTypeOAuth}
	newapi := &Account{ID: 4, Platform: PlatformNewAPI, Type: AccountTypeAPIKey}

	require.Equal(t, 0, candidateKiroPayloadRank(0, kiro))
	require.Equal(t, 0, candidateKiroPayloadRank(tkKiroCandidateSafeBodyBytes, kiro))
	require.Equal(t, 1, candidateKiroPayloadRank(tkKiroCandidateSafeBodyBytes+1, kiro))
	require.Equal(t, 1, candidateKiroPayloadRank(1400*1024, kiro))

	require.Equal(t, 0, candidateKiroPayloadRank(tkKiroCandidateSafeBodyBytes, openai))
	require.Equal(t, 0, candidateKiroPayloadRank(tkKiroCandidateSafeBodyBytes+1, openai))
	require.Equal(t, 0, candidateKiroPayloadRank(1400*1024, anthropic))
	require.Equal(t, 0, candidateKiroPayloadRank(1400*1024, newapi))
	require.Equal(t, 0, candidateKiroPayloadRank(1400*1024, nil))
}

func TestCandidateKiroPayloadThresholdGPT56Sol(t *testing.T) {
	const model = "gpt-5.6-sol"
	for _, tc := range []struct {
		name        string
		path        string
		isResponses bool
		bodyLen     int
		wantID      int64
	}{
		{
			name:        "responses_at_threshold_keeps_sticky_kiro",
			path:        "/v1/responses",
			isResponses: true,
			bodyLen:     tkKiroCandidateSafeBodyBytes,
			wantID:      1,
		},
		{
			name:        "responses_900KB_prefers_openai_oauth",
			path:        "/v1/responses",
			isResponses: true,
			bodyLen:     900 * 1024,
			wantID:      2,
		},
		{
			name:        "responses_1.4MB_prefers_openai_oauth",
			path:        "/v1/responses",
			isResponses: true,
			bodyLen:     1400 * 1024,
			wantID:      2,
		},
		{
			name:        "chat_completions_at_threshold_keeps_sticky_kiro",
			path:        "/v1/chat/completions",
			isResponses: false,
			bodyLen:     tkKiroCandidateSafeBodyBytes,
			wantID:      1,
		},
		{
			name:        "chat_completions_900KB_prefers_openai_oauth",
			path:        "/v1/chat/completions",
			isResponses: false,
			bodyLen:     900 * 1024,
			wantID:      2,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kiroGroup := grp(10, PlatformKiro, 1, false)
			openaiGroup := grp(20, PlatformOpenAI, 2, false)
			kiroAcc := kiroThresholdTestAccount(1, PlatformKiro, AccountTypeOAuth, 1, 10)
			kiroAcc.Credentials["model_mapping"] = map[string]any{model: model}
			openaiAcc := kiroThresholdTestAccount(2, PlatformOpenAI, AccountTypeOAuth, 10, 20)
			openaiAcc.Credentials["model_mapping"] = map[string]any{model: model}
			attachTestProtocolCapability(&openaiAcc, protocolrouter.ProtocolResponses)

			r, _, key := globalCandidateFixture([]Group{kiroGroup, openaiGroup}, []Account{kiroAcc, openaiAcc})
			r.candidateGateway.cache = &stubGatewayCache{sessionBindings: map[string]int64{"sticky-kiro": kiroAcc.ID}}
			body := makePayloadWithExactLen(model, tc.bodyLen, tc.isResponses)
			require.Equal(t, tc.bodyLen, len(body))

			_, state, err := r.PrepareCandidateRequest(context.Background(), key, ShapeOpenAIChat, tc.path, model, body, "sticky-kiro", "")
			require.NoError(t, err)
			require.Len(t, state.admissionPaths, 2, "both kiro and openai peers must be eligible candidates (diag=%+v)", state.capacityDiag)
			require.Equal(t, tc.wantID, state.current.account.ID)
		})
	}
}

func TestCandidateKiroPayloadThresholdClaudeOpus55PrefersNonKiro(t *testing.T) {
	const model = "claude-opus-5-5"
	for _, peer := range []struct {
		name     string
		platform string
		accType  string
	}{
		{name: "anthropic", platform: PlatformAnthropic, accType: AccountTypeOAuth},
		{name: "newapi", platform: PlatformNewAPI, accType: AccountTypeAPIKey},
	} {
		t.Run(peer.name, func(t *testing.T) {
			kiroGroup := grp(10, PlatformKiro, 1, false)
			peerGroup := grp(20, peer.platform, 2, false)
			kiroAcc := kiroThresholdTestAccount(1, PlatformKiro, AccountTypeOAuth, 1, 10)
			kiroAcc.Credentials["model_mapping"] = map[string]any{model: model}
			peerAcc := kiroThresholdTestAccount(2, peer.platform, peer.accType, 10, 20)
			peerAcc.Credentials["model_mapping"] = map[string]any{model: model}
			attachTestProtocolCapability(&peerAcc, protocolrouter.ProtocolMessages)

			r, _, key := globalCandidateFixture([]Group{kiroGroup, peerGroup}, []Account{kiroAcc, peerAcc})
			r.candidateGateway.cache = &stubGatewayCache{sessionBindings: map[string]int64{"sticky-claude": kiroAcc.ID}}
			body := makePayloadWithExactLen(model, 900*1024, false)

			_, state, err := r.PrepareCandidateRequest(context.Background(), key, ShapeAnthropicMessages, "/v1/messages", model, body, "sticky-claude", "")
			require.NoError(t, err)
			require.Len(t, state.admissionPaths, 2, "both kiro and non-kiro peers must be eligible candidates (diag=%+v)", state.capacityDiag)
			require.Equal(t, peerAcc.ID, state.current.account.ID)
		})
	}
}

func TestCandidateKiroPayloadThresholdOnlyKiroRemainsSelectable(t *testing.T) {
	const model = "gpt-5.6-sol"
	kiroGroup := grp(10, PlatformKiro, 1, false)
	kiroAcc := kiroThresholdTestAccount(1, PlatformKiro, AccountTypeOAuth, 1, 10)
	kiroAcc.Credentials["model_mapping"] = map[string]any{model: model}

	r, _, key := globalCandidateFixture([]Group{kiroGroup}, []Account{kiroAcc})
	key.RoutingMode, key.GroupID, key.Group = "direct", &kiroGroup.ID, &kiroGroup
	body := makePayloadWithExactLen(model, 1400*1024, true)

	_, state, err := r.PrepareCandidateRequest(context.Background(), key, ShapeOpenAIChat, "/v1/responses", model, body, "", "")
	require.NoError(t, err)
	require.Equal(t, kiroAcc.ID, state.current.account.ID)
}
