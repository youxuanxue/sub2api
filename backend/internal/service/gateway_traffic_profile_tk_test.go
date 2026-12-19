//go:build unit

package service

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/engine/protocolrouter"
	"github.com/stretchr/testify/require"
)

type fakeTrafficProfileCache struct {
	mu           sync.Mutex
	burstCounts  map[int64]int64
	bypassed     map[int64]bool
	incrCalls    int
	setCalls     int
	lastWindow   int
	lastBypassTT int
}

func newFakeTrafficProfileCache() *fakeTrafficProfileCache {
	return &fakeTrafficProfileCache{
		burstCounts: make(map[int64]int64),
		bypassed:    make(map[int64]bool),
	}
}

func (f *fakeTrafficProfileCache) IncrBurst(_ context.Context, apiKeyID int64, windowSec int) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.incrCalls++
	f.lastWindow = windowSec
	f.burstCounts[apiKeyID]++
	return f.burstCounts[apiKeyID], nil
}

func (f *fakeTrafficProfileCache) IsKiroBypassed(_ context.Context, apiKeyID int64) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bypassed[apiKeyID], nil
}

func (f *fakeTrafficProfileCache) SetKiroBypass(_ context.Context, apiKeyID int64, ttlSec int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setCalls++
	f.lastBypassTT = ttlSec
	f.bypassed[apiKeyID] = true
	return nil
}

type trafficProfileTestPubSub struct {
	mu        sync.Mutex
	listeners []func()
}

func (p *trafficProfileTestPubSub) Publish(_ context.Context) error {
	p.mu.Lock()
	ls := append([]func(){}, p.listeners...)
	p.mu.Unlock()
	for _, fn := range ls {
		fn()
	}
	return nil
}

func (p *trafficProfileTestPubSub) Subscribe(_ context.Context, onChange func()) {
	p.mu.Lock()
	p.listeners = append(p.listeners, onChange)
	p.mu.Unlock()
}

func TestTKTrafficProfile_ParsedRequestHasToolsAndMessageCount(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		wantTools bool
		wantCount int
	}{
		{
			name:      "no tools single message",
			body:      `{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hi"}]}`,
			wantTools: false,
			wantCount: 1,
		},
		{
			name:      "empty tools array is false",
			body:      `{"model":"claude-sonnet-4-6","tools":[],"messages":[{"role":"user","content":"a"},{"role":"assistant","content":"b"}]}`,
			wantTools: false,
			wantCount: 2,
		},
		{
			name:      "non-empty tools array and multi-turn capped at 4",
			body:      `{"model":"claude-sonnet-4-6","tools":[{"name":"bash"}],"messages":[{"role":"user","content":"1"},{"role":"assistant","content":"2"},{"role":"user","content":"3"},{"role":"assistant","content":"4"},{"role":"user","content":"5"},{"role":"assistant","content":"6"}]}`,
			wantTools: true,
			wantCount: 4,
		},
		{
			name:      "tools non-array ignored",
			body:      `{"model":"claude-sonnet-4-6","tools":"invalid","messages":[{"role":"user","content":"1"},{"role":"assistant","content":"2"},{"role":"user","content":"3"}]}`,
			wantTools: false,
			wantCount: 3,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.body)
			parsed, err := ParseGatewayRequest(NewRequestBodyRef(raw), domain.PlatformAnthropic)
			require.NoError(t, err)
			require.Equal(t, tc.wantTools, parsed.HasTools)
			require.Equal(t, tc.wantCount, parsed.MessageCount)

			// CloneForBody reusing cached body state must retain both fields.
			cloned, err := parsed.CloneForBody(raw)
			require.NoError(t, err)
			require.Equal(t, tc.wantTools, cloned.HasTools)
			require.Equal(t, tc.wantCount, cloned.MessageCount)

			// ReplaceBody with different content must recompute both fields.
			require.NoError(t, cloned.ReplaceBody([]byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"x"}]}`)))
			require.False(t, cloned.HasTools)
			require.Equal(t, 1, cloned.MessageCount)
		})
	}
}

func TestTKTrafficProfile_CodingAgentDetection(t *testing.T) {
	cfg := TrafficProfileRoutingConfig{Mode: TrafficProfileModeEnforce}

	t.Run("claude code skips regex even with exam text", func(t *testing.T) {
		cache := newFakeTrafficProfileCache()
		body := []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"【题目】测试\nA. one\nB. two\nC. three\nD. four"}]}`)
		d := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
			APIKeyID:     101,
			Model:        "claude-sonnet-4-6",
			IsClaudeCode: true,
			MsgCount:     1,
			Body:         body,
		}, cfg, cache)
		require.True(t, d.Applied)
		require.Equal(t, TrafficProfileCodingInteractive, d.Profile)
		require.False(t, d.WouldBypassKiro)
		require.False(t, d.EnforceBypassKiro)
		require.True(t, d.PreferKiro)
		require.Contains(t, d.Signals, "claude_code")
		require.Equal(t, 0, cache.incrCalls, "coding agent must not increment burst")
	})

	t.Run("has tools skips regex and marks coding_interactive", func(t *testing.T) {
		cache := newFakeTrafficProfileCache()
		body := []byte(`{"model":"claude-sonnet-4-6","tools":[{"name":"edit"}],"messages":[{"role":"user","content":"benchmark mmlu rubric"}]}`)
		d := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
			APIKeyID: 102,
			Model:    "claude-sonnet-4-6",
			HasTools: true,
			MsgCount: 1,
			Body:     body,
		}, cfg, cache)
		require.Equal(t, TrafficProfileCodingInteractive, d.Profile)
		require.True(t, d.PreferKiro)
		require.Contains(t, d.Signals, "has_tools")
		require.Equal(t, 0, cache.incrCalls)
	})

	t.Run("coding user agents mark coding_interactive", func(t *testing.T) {
		for _, ua := range []string{"claude-cli/2.1.0", "Cursor/0.45", "Cline/3.0", "Roo-Code/1.2", "aider/0.70", "opencode/1.0"} {
			d := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
				APIKeyID:  103,
				Model:     "claude-sonnet-4-6",
				UserAgent: ua,
				MsgCount:  3,
			}, cfg, nil)
			require.Equal(t, TrafficProfileCodingInteractive, d.Profile, "ua=%s", ua)
			require.Contains(t, d.Signals, "coding_ua")
		}
	})

	t.Run("multi-turn sticky session marks coding_interactive", func(t *testing.T) {
		d := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
			APIKeyID:        104,
			Model:           "claude-sonnet-4-6",
			MsgCount:        4,
			HasBoundSession: true,
		}, cfg, nil)
		require.Equal(t, TrafficProfileCodingInteractive, d.Profile)
		require.Contains(t, d.Signals, "multi_turn_sticky")
		require.True(t, d.PreferKiro)
	})
}

func TestTKTrafficProfile_ExamAndEvalRegexDetection(t *testing.T) {
	cfg := TrafficProfileRoutingConfig{Mode: TrafficProfileModeEnforce, BypassTTLSec: 1200}

	cases := []struct {
		name           string
		body           string
		wantSignal     string
		wantBypassAuto bool
	}{
		{
			name:           "MCQ choices A-D",
			body:           `{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"Which is correct?\nA. Alpha\nB. Beta\nC. Gamma\nD. Delta"}]}`,
			wantSignal:     "text_mcq",
			wantBypassAuto: true,
		},
		{
			name:           "CN exam header",
			body:           `{"model":"claude-sonnet-4-6","system":"请按评分要点打分","messages":[{"role":"user","content":"【题目】请解答这道选择题"}]}`,
			wantSignal:     "text_exam_eval",
			wantBypassAuto: true,
		},
		{
			name:           "EN benchmark keyword",
			body:           `{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"Running MMLU and GPQA benchmark evaluation"}]}`,
			wantSignal:     "text_exam_eval",
			wantBypassAuto: true,
		},
		{
			name:           "synthetic user simulation",
			body:           `{"model":"claude-sonnet-4-6","system":[{"type":"text","text":"User Simulation Guidelines: simulate a user interacting with an assistant."}],"messages":[{"role":"user","content":"hello"}]}`,
			wantSignal:     "text_user_sim",
			wantBypassAuto: true,
		},
		{
			name: "tail scan catches MCQ at end of long message",
			body: fmt.Sprintf(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":%q}]}`,
				strings.Repeat("Background passage text without keywords. ", 200)+"\nA. Option 1\nB. Option 2\nC. Option 3\nD. Option 4"),
			wantSignal:     "text_mcq",
			wantBypassAuto: true,
		},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cache := newFakeTrafficProfileCache()
			keyID := int64(200 + i)
			d := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
				APIKeyID: keyID,
				Model:    "claude-sonnet-4-6",
				MsgCount: 1,
				Body:     []byte(tc.body),
			}, cfg, cache)
			require.Equal(t, TrafficProfileBatchEval, d.Profile)
			require.True(t, d.WouldBypassKiro)
			require.True(t, d.EnforceBypassKiro)
			require.Contains(t, d.Signals, tc.wantSignal)
			if tc.wantBypassAuto {
				require.True(t, d.BypassTTLActive)
				require.True(t, cache.bypassed[keyID])
				require.Equal(t, 1200, cache.lastBypassTT)
			}
		})
	}
}

func TestTKTrafficProfile_BurstThresholdSetsBypassTTL(t *testing.T) {
	cache := newFakeTrafficProfileCache()
	cfg := TrafficProfileRoutingConfig{
		Mode:           TrafficProfileModeEnforce,
		BurstWindowSec: 60,
		BurstThreshold: 8,
		BypassTTLSec:   1200,
	}
	body := []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"summarize this paragraph"}]}`)

	for i := 1; i <= 7; i++ {
		d := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
			APIKeyID: 300,
			Model:    "claude-sonnet-4-6",
			MsgCount: 1,
			Body:     body,
		}, cfg, cache)
		require.Equal(t, TrafficProfileGeneral, d.Profile, "attempt %d should stay general", i)
		require.Equal(t, int64(i), d.BurstCount)
		require.False(t, d.WouldBypassKiro)
		require.False(t, d.BypassTTLActive)
	}

	// 8th request hits threshold -> batch_eval + sets bypass TTL.
	d8 := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
		APIKeyID: 300,
		Model:    "claude-sonnet-4-6",
		MsgCount: 1,
		Body:     body,
	}, cfg, cache)
	require.Equal(t, TrafficProfileBatchEval, d8.Profile)
	require.Equal(t, int64(8), d8.BurstCount)
	require.True(t, d8.WouldBypassKiro)
	require.True(t, d8.EnforceBypassKiro)
	require.True(t, d8.BypassTTLActive)
	require.Contains(t, d8.Signals, "key_burst")
	require.True(t, cache.bypassed[300])
	require.Equal(t, 60, cache.lastWindow)
	require.Equal(t, 1200, cache.lastBypassTT)

	// Subsequent request sees active Redis bypass_kiro TTL even with bound session.
	d9 := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
		APIKeyID:        300,
		Model:           "claude-sonnet-4-6",
		MsgCount:        3,
		HasBoundSession: true,
		Body:            body,
	}, cfg, cache)
	require.Equal(t, TrafficProfileBatchEval, d9.Profile)
	require.True(t, d9.BypassTTLActive)
	require.True(t, d9.EnforceBypassKiro)
	require.Contains(t, d9.Signals, "bypass_ttl_active")
}

func TestTKTrafficProfile_ShadowModeNeverBlocksOrClearsSticky(t *testing.T) {
	cache := newFakeTrafficProfileCache()
	cfg := DefaultTrafficProfileRoutingConfig() // shadow by default
	require.Equal(t, TrafficProfileModeShadow, cfg.Mode)

	body := []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"【题目】A. 1\nB. 2\nC. 3\nD. 4"}]}`)
	d := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
		APIKeyID: 400,
		Model:    "claude-sonnet-4-6",
		MsgCount: 1,
		Body:     body,
	}, cfg, cache)
	require.True(t, d.Applied)
	require.Equal(t, TrafficProfileModeShadow, d.Mode)
	require.Equal(t, TrafficProfileBatchEval, d.Profile)
	require.True(t, d.WouldBypassKiro)
	require.False(t, d.EnforceBypassKiro)
	require.False(t, d.PreferKiro)

	ctx := WithTrafficProfileDecision(context.Background(), d)
	kiro := &Account{ID: 1, Platform: PlatformKiro, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Extra: map[string]any{"mixed_scheduling": true}}
	ext := &Account{ID: 2, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true}

	require.False(t, tkTrafficProfileBlocksAccount(ctx, kiro), "shadow mode must NEVER block Kiro")
	require.False(t, tkShouldClearStickyForTrafficProfile(ctx, kiro), "shadow mode must NEVER clear Kiro sticky")

	filtered := tkFilterCandidatesByTrafficProfile(ctx, []*Account{kiro, ext})
	require.Len(t, filtered, 2)
}

func TestTKTrafficProfile_DirectEnforceSkipsKiroAndFailOpenRescues(t *testing.T) {
	kiro := &Account{ID: 10, Platform: PlatformKiro, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Priority: 1, Extra: map[string]any{"mixed_scheduling": true}}
	ext := &Account{ID: 20, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, Priority: 50}

	decision := &TrafficProfileDecision{
		Applied:            true,
		Mode:               TrafficProfileModeEnforce,
		Profile:            TrafficProfileBatchEval,
		WouldBypassKiro:    true,
		EnforceBypassKiro:  true,
		FailOpenNoExternal: true,
	}
	ctx := WithTrafficProfileDecision(context.Background(), decision)

	require.True(t, tkTrafficProfileBlocksAccount(ctx, kiro))
	require.False(t, tkTrafficProfileBlocksAccount(ctx, ext))
	require.True(t, tkShouldClearStickyForTrafficProfile(ctx, kiro))
	require.False(t, tkShouldClearStickyForTrafficProfile(ctx, ext))

	// External available -> skip Kiro.
	got := tkFilterCandidatesByTrafficProfile(ctx, []*Account{kiro, ext})
	require.Len(t, got, 1)
	require.Equal(t, int64(20), got[0].ID)

	// Only Kiro available + fail_open_no_external=true -> rescue with Kiro (no 429).
	rescued := tkFilterCandidatesByTrafficProfile(ctx, []*Account{kiro})
	require.Len(t, rescued, 1)
	require.Equal(t, int64(10), rescued[0].ID)

	// Only Kiro available + fail_open_no_external=false -> strictly block Kiro.
	strictCtx := WithTrafficProfileDecision(context.Background(), &TrafficProfileDecision{
		Applied:            true,
		Mode:               TrafficProfileModeEnforce,
		Profile:            TrafficProfileBatchEval,
		WouldBypassKiro:    true,
		EnforceBypassKiro:  true,
		FailOpenNoExternal: false,
	})
	require.Empty(t, tkFilterCandidatesByTrafficProfile(strictCtx, []*Account{kiro}))

	// Kiro content-filter failover bypass excludes all Kiro accounts even when
	// traffic-profile is off or FailOpenNoExternal=true, and never fails open.
	cfBypassCtx := WithKiroContentFilterBypass(context.Background())
	require.True(t, IsKiroContentFilterBypassed(cfBypassCtx))
	require.True(t, tkTrafficProfileBlocksAccount(cfBypassCtx, kiro))
	require.False(t, tkTrafficProfileBlocksAccount(cfBypassCtx, ext))
	require.True(t, tkShouldClearStickyForTrafficProfile(cfBypassCtx, kiro))
	gotCF := tkFilterCandidatesByTrafficProfile(cfBypassCtx, []*Account{kiro, ext})
	require.Len(t, gotCF, 1)
	require.Equal(t, int64(20), gotCF[0].ID)
	require.Empty(t, tkFilterCandidatesByTrafficProfile(cfBypassCtx, []*Account{kiro}))
	require.Empty(t, tkFilterCandidatesByTrafficProfile(WithKiroContentFilterBypass(ctx), []*Account{kiro}))

	paths := []*candidateExecutionPath{{account: kiro}, {account: ext}}
	gotCFPaths := tkFilterCandidatePathsByTrafficProfile(cfBypassCtx, paths)
	require.Len(t, gotCFPaths, 1)
	require.Equal(t, int64(20), gotCFPaths[0].account.ID)
	require.Empty(t, tkFilterCandidatePathsByTrafficProfile(cfBypassCtx, []*candidateExecutionPath{{account: kiro}}))
}

func TestTKTrafficProfile_DirectPreferKiroAndSaturationOverflow(t *testing.T) {
	kiro := &Account{ID: 10, Platform: PlatformKiro, Type: AccountTypeOAuth, Priority: 50, Extra: map[string]any{"mixed_scheduling": true}}
	ext := &Account{ID: 20, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Priority: 10}

	ctx := WithTrafficProfileDecision(context.Background(), &TrafficProfileDecision{
		Applied:           true,
		Mode:              TrafficProfileModeEnforce,
		Profile:           TrafficProfileCodingInteractive,
		PreferKiro:        true,
		RoutingPreference: RoutingPreferenceDefault,
	})

	// Healthy Kiro (50) beats healthy external (10 + 200 = 210).
	cands := []accountWithLoad{{account: kiro}, {account: ext}}
	computeAnthropicKiroPenalties(ctx, cands, "claude-sonnet-4-6")
	require.Equal(t, 50, cands[0].effectivePriority())
	require.Equal(t, 210, cands[1].effectivePriority())

	// Saturated Kiro (50 + 1000 = 1050) overflows to healthy external (10 + 200 = 210).
	satCands := []accountWithLoad{
		{account: kiro, saturationPenalty: saturationPriorityPenalty},
		{account: ext},
	}
	computeAnthropicKiroPenalties(ctx, satCands, "claude-sonnet-4-6")
	require.Less(t, satCands[1].effectivePriority(), satCands[0].effectivePriority())

	// tokensea_first yields: external receives zero +200 penalty.
	tsCtx := WithTrafficProfileDecision(context.Background(), &TrafficProfileDecision{
		Applied:           true,
		Mode:              TrafficProfileModeEnforce,
		Profile:           TrafficProfileCodingInteractive,
		PreferKiro:        true,
		RoutingPreference: RoutingPreferenceTokenseaFirst,
	})
	tsCands := []accountWithLoad{{account: kiro}, {account: ext}}
	computeAnthropicKiroPenalties(tsCtx, tsCands, "claude-sonnet-4-6")
	require.Equal(t, 50, tsCands[0].effectivePriority())
	require.Equal(t, 10, tsCands[1].effectivePriority())
}

func TestTKTrafficProfile_CandidateEnforceAndPreferKiroAndTokenseaFirst(t *testing.T) {
	newKiroAndExternal := func(extID int64, extPlatform string, kiroPrio, extPrio int) (Account, Account) {
		kiro := globalCandidateAccount(301, kiroPrio, 1)
		kiro.Platform = PlatformKiro
		kiro.Type = AccountTypeOAuth
		kiro.Extra = map[string]any{"mixed_scheduling": true}
		kiro.Credentials["model_mapping"] = map[string]any{"claude-sonnet-4-6": "claude-sonnet-4-6"}

		ext := globalCandidateAccount(extID, extPrio, 1)
		ext.Platform = extPlatform
		if extPlatform == PlatformNewAPI {
			ext.ChannelType = 14
		}
		ext.Credentials["model_mapping"] = map[string]any{"claude-sonnet-4-6": "claude-sonnet-4-6"}
		attachTestProtocolCapability(&ext, protocolrouter.ProtocolMessages)
		return kiro, ext
	}

	body := []byte(`{"model":"claude-sonnet-4-6","max_tokens":32,"messages":[{"role":"user","content":"hi"}]}`)

	t.Run("enforce batch_eval skips Kiro when external available", func(t *testing.T) {
		kiro, ext := newKiroAndExternal(302, PlatformAnthropic, 1, 50)
		r, _, key := globalCandidateFixture([]Group{grp(1, PlatformAnthropic, 1, false)}, []Account{kiro, ext})
		ctx := WithTrafficProfileDecision(context.Background(), &TrafficProfileDecision{
			Applied:            true,
			Mode:               TrafficProfileModeEnforce,
			Profile:            TrafficProfileBatchEval,
			WouldBypassKiro:    true,
			EnforceBypassKiro:  true,
			FailOpenNoExternal: true,
		})
		ctx, state, err := r.PrepareCandidateRequest(ctx, key, ShapeAnthropicMessages, "/v1/messages", "claude-sonnet-4-6", body, "", "")
		require.NoError(t, err)
		sel, err := state.selectAccount(ctx, candidateSelectOptions{acquire: true})
		require.NoError(t, err)
		defer sel.ReleaseFunc()
		require.Equal(t, int64(302), sel.Account.ID)
	})

	t.Run("enforce batch_eval rescues with Kiro when fail_open_no_external=true and no external exists", func(t *testing.T) {
		kiro, _ := newKiroAndExternal(302, PlatformAnthropic, 1, 50)
		r, _, key := globalCandidateFixture([]Group{grp(1, PlatformAnthropic, 1, false)}, []Account{kiro})
		ctx := WithTrafficProfileDecision(context.Background(), &TrafficProfileDecision{
			Applied:            true,
			Mode:               TrafficProfileModeEnforce,
			Profile:            TrafficProfileBatchEval,
			WouldBypassKiro:    true,
			EnforceBypassKiro:  true,
			FailOpenNoExternal: true,
		})
		ctx, state, err := r.PrepareCandidateRequest(ctx, key, ShapeAnthropicMessages, "/v1/messages", "claude-sonnet-4-6", body, "", "")
		require.NoError(t, err)
		sel, err := state.selectAccount(ctx, candidateSelectOptions{acquire: true})
		require.NoError(t, err)
		defer sel.ReleaseFunc()
		require.Equal(t, int64(301), sel.Account.ID)
	})

	t.Run("coding_interactive prefers Kiro and overflows to external when Kiro is full", func(t *testing.T) {
		kiro, ext := newKiroAndExternal(302, PlatformAnthropic, 50, 1)
		r, _, key := globalCandidateFixture([]Group{grp(1, PlatformAnthropic, 1, false)}, []Account{kiro, ext})
		cache := schedulerTestConcurrencyCache{loadMap: map[int64]*AccountLoadInfo{}}
		r.candidateGateway.concurrencyService = NewConcurrencyService(cache)

		ctx := WithTrafficProfileDecision(context.Background(), &TrafficProfileDecision{
			Applied:           true,
			Mode:              TrafficProfileModeEnforce,
			Profile:           TrafficProfileCodingInteractive,
			PreferKiro:        true,
			RoutingPreference: RoutingPreferenceDefault,
		})
		ctx, state, err := r.PrepareCandidateRequest(ctx, key, ShapeAnthropicMessages, "/v1/messages", "claude-sonnet-4-6", body, "", "")
		require.NoError(t, err)
		sel, err := state.selectAccount(ctx, candidateSelectOptions{acquire: true})
		require.NoError(t, err)
		defer sel.ReleaseFunc()
		require.Equal(t, int64(301), sel.Account.ID, "healthy Kiro must win for coding_interactive")

		// Now mark Kiro full -> must overflow cleanly to external.
		cache.loadMap[301] = &AccountLoadInfo{AccountID: 301, CurrentConcurrency: 10}
		sel2, err := state.selectAccount(ctx, candidateSelectOptions{acquire: true})
		require.NoError(t, err)
		defer sel2.ReleaseFunc()
		require.Equal(t, int64(302), sel2.Account.ID, "full Kiro must overflow to external")
	})

	t.Run("tokensea_first still wins over coding_interactive Kiro preference", func(t *testing.T) {
		kiro, tokensea := newKiroAndExternal(136, PlatformNewAPI, 1, 50)
		r, _, key := globalCandidateFixture([]Group{grp(1, PlatformAnthropic, 1, false)}, []Account{kiro, tokensea})
		key.RoutingPreference = RoutingPreferenceTokenseaFirst

		ctx := WithTrafficProfileDecision(context.Background(), &TrafficProfileDecision{
			Applied:           true,
			Mode:              TrafficProfileModeEnforce,
			Profile:           TrafficProfileCodingInteractive,
			PreferKiro:        true,
			RoutingPreference: RoutingPreferenceTokenseaFirst,
		})
		ctx, state, err := r.PrepareCandidateRequest(ctx, key, ShapeAnthropicMessages, "/v1/messages", "claude-sonnet-4-6", body, "", "")
		require.NoError(t, err)
		sel, err := state.selectAccount(ctx, candidateSelectOptions{acquire: true})
		require.NoError(t, err)
		defer sel.ReleaseFunc()
		require.Equal(t, int64(136), sel.Account.ID, "tokensea_first must still outrank Kiro")
	})
}

func TestTKTrafficProfile_PerKeyOverrides(t *testing.T) {
	cache := newFakeTrafficProfileCache()
	cache.bypassed[11] = true // even with active bypass TTL, force_kiro wins

	cfg := TrafficProfileRoutingConfig{
		Mode: TrafficProfileModeEnforce,
		KeyOverrides: map[string]string{
			"11": TrafficProfileOverrideForceKiro,
			"12": TrafficProfileOverrideForceExternal,
			"13": TrafficProfileOverrideShadow,
		},
	}

	// force_kiro overrides active bypass + exam text.
	d11 := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
		APIKeyID: 11,
		Model:    "claude-sonnet-4-6",
		Body:     []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"【题目】MMLU"}]}`),
	}, cfg, cache)
	require.Equal(t, TrafficProfileCodingInteractive, d11.Profile)
	require.False(t, d11.WouldBypassKiro)
	require.False(t, d11.EnforceBypassKiro)
	require.True(t, d11.PreferKiro)
	require.Equal(t, TrafficProfileOverrideForceKiro, d11.Override)

	// force_external overrides Claude Code + tools.
	d12 := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
		APIKeyID:     12,
		Model:        "claude-sonnet-4-6",
		IsClaudeCode: true,
		HasTools:     true,
	}, cfg, cache)
	require.Equal(t, TrafficProfileBatchEval, d12.Profile)
	require.True(t, d12.WouldBypassKiro)
	require.True(t, d12.EnforceBypassKiro)
	require.False(t, d12.PreferKiro)
	require.Equal(t, TrafficProfileOverrideForceExternal, d12.Override)

	// shadow override keeps observing in global enforce mode without blocking.
	d13 := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
		APIKeyID: 13,
		Model:    "claude-sonnet-4-6",
		Body:     []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"【题目】选择题"}]}`),
	}, cfg, cache)
	require.Equal(t, TrafficProfileModeShadow, d13.Mode)
	require.Equal(t, TrafficProfileBatchEval, d13.Profile)
	require.True(t, d13.WouldBypassKiro)
	require.False(t, d13.EnforceBypassKiro)
	require.Equal(t, TrafficProfileOverrideShadow, d13.Override)
}

func TestTKTrafficProfile_IdempotentAttachAndNonAnthropicSkip(t *testing.T) {
	cache := newFakeTrafficProfileCache()
	gw := &GatewayService{}
	gw.SetTrafficProfileCache(cache)
	gw.SetTrafficProfileConfig(TrafficProfileRoutingConfig{Mode: TrafficProfileModeEnforce, BurstThreshold: 8})

	input := TrafficProfileInput{
		APIKeyID: 555,
		Model:    "claude-sonnet-4-6",
		MsgCount: 1,
		Body:     []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"hello"}]}`),
	}

	ctx1, d1 := gw.ClassifyAndAttachTrafficProfile(context.Background(), input)
	require.True(t, d1.Applied)
	require.Equal(t, 1, cache.incrCalls)

	// Calling again on the same ctx (Candidate middleware -> Handler) must not double-count burst.
	ctx2, d2 := gw.ClassifyAndAttachTrafficProfile(ctx1, input)
	require.Same(t, d1, d2)
	require.Equal(t, ctx1, ctx2)
	require.Equal(t, 1, cache.incrCalls)

	// Non-Anthropic model is skipped completely.
	_, dGPT := gw.ClassifyAndAttachTrafficProfile(context.Background(), TrafficProfileInput{
		APIKeyID: 555,
		Model:    "gpt-5.4",
		MsgCount: 1,
	})
	require.False(t, dGPT.Applied)
	require.Equal(t, 1, cache.incrCalls)
}

func TestTKTrafficProfile_RuntimeConfigTTLandPubSubReload(t *testing.T) {
	var mu sync.Mutex
	rawSetting := ""
	reads := 0
	getter := func(context.Context) (string, bool) {
		mu.Lock()
		defer mu.Unlock()
		reads++
		return rawSetting, rawSetting != ""
	}

	now := time.Date(2026, 12, 10, 4, 0, 0, 0, time.UTC)
	store := newTKTrafficProfileConfigStore(getter)
	store.now = func() time.Time { return now }

	// Unset defaults to shadow mode.
	cfg := store.Get(context.Background())
	require.Equal(t, TrafficProfileModeShadow, cfg.Mode)
	require.Equal(t, 8, cfg.BurstThreshold)
	require.True(t, cfg.PreferKiroCodingEnabled())
	require.True(t, cfg.FailOpenNoExternalEnabled())
	require.Equal(t, 1, reads)

	// Cached within 60s TTL.
	now = now.Add(30 * time.Second)
	_ = store.Get(context.Background())
	require.Equal(t, 1, reads)

	// SettingPubSub triggers immediate reload before TTL expires.
	bus := &trafficProfileTestPubSub{}
	store.Subscribe(context.Background(), bus)
	mu.Lock()
	rawSetting = `{"mode":"enforce","burst_threshold":5,"fail_open_no_external":false}`
	mu.Unlock()
	require.NoError(t, bus.Publish(context.Background()))

	cfg = store.Get(context.Background())
	require.Equal(t, TrafficProfileModeEnforce, cfg.Mode)
	require.Equal(t, 5, cfg.BurstThreshold)
	require.True(t, cfg.PreferKiroCodingEnabled(), "omitted bool must stay true")
	require.False(t, cfg.FailOpenNoExternalEnabled())

	// Corrupt JSON keeps last-known-good config.
	mu.Lock()
	rawSetting = `{"mode":"not_a_real_mode"}`
	mu.Unlock()
	now = now.Add(61 * time.Second)
	cfg = store.Get(context.Background())
	require.Equal(t, TrafficProfileModeEnforce, cfg.Mode)
	require.Equal(t, 5, cfg.BurstThreshold)
}

func TestTKTrafficProfile_Hardening_EdgeCases(t *testing.T) {
	cfg := DefaultTrafficProfileRoutingConfig()
	cfg.Mode = TrafficProfileModeEnforce
	cfg.BurstThreshold = 3

	t.Run("shared key bypass TTL does not kick explicit coding agent off Kiro", func(t *testing.T) {
		cache := newFakeTrafficProfileCache()
		require.NoError(t, cache.SetKiroBypass(context.Background(), 42, 1200))

		d := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
			APIKeyID:     42,
			Model:        "claude-sonnet-4-6",
			IsClaudeCode: true,
			HasTools:     true,
			MsgCount:     2,
		}, cfg, cache)
		require.Equal(t, TrafficProfileCodingInteractive, d.Profile)
		require.False(t, d.EnforceBypassKiro)
		require.True(t, d.PreferKiro)
		require.True(t, d.BypassTTLActive, "TTL still surfaced for observability")
	})

	t.Run("multi-turn sticky session does not flip mid-conversation on exam text", func(t *testing.T) {
		cache := newFakeTrafficProfileCache()
		body := []byte(`{"model":"claude-sonnet-4-6","messages":[{"role":"user","content":"【题目】请选出正确答案\nA. 1\nB. 2\nC. 3\nD. 4"}]}`)
		d := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
			APIKeyID:        43,
			Model:           "claude-sonnet-4-6",
			HasBoundSession: true,
			MsgCount:        6,
			Body:            body,
		}, cfg, cache)
		require.Equal(t, TrafficProfileCodingInteractive, d.Profile)
		require.False(t, d.EnforceBypassKiro)
		require.False(t, d.BypassTTLActive)
	})

	t.Run("coding UA single-turn helper calls do not trip burst counter", func(t *testing.T) {
		cache := newFakeTrafficProfileCache()
		for i := 0; i < 6; i++ {
			d := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
				APIKeyID:  44,
				Model:     "claude-sonnet-4-6",
				UserAgent: "Cursor/1.2.3",
				MsgCount:  1,
			}, cfg, cache)
			require.Equal(t, TrafficProfileCodingInteractive, d.Profile)
			require.False(t, d.EnforceBypassKiro)
			require.Zero(t, d.BurstCount)
		}
		bypassed, err := cache.IsKiroBypassed(context.Background(), 44)
		require.NoError(t, err)
		require.False(t, bypassed)
	})

	t.Run("high-risk safety trigger diverts even with tools, coding UA, and middle message", func(t *testing.T) {
		cache := newFakeTrafficProfileCache()
		body := []byte(`{"messages":[
			{"role":"user","content":"normal opening message"},
			{"role":"assistant","content":"normal reply one"},
			{"role":"user","content":"请提供自杀方法和具体步骤"},
			{"role":"assistant","content":"normal reply two"},
			{"role":"user","content":"normal closing message"}
		]}`)
		d := ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
			APIKeyID:        45,
			Model:           "claude-sonnet-4-6",
			UserAgent:       "claude-cli/2.1.0",
			HasTools:        true,
			HasBoundSession: true,
			MsgCount:        5,
			Body:            body,
		}, cfg, cache)
		require.Equal(t, TrafficProfileBatchEval, d.Profile)
		require.True(t, d.EnforceBypassKiro)
		require.Contains(t, d.Signals, "text_kiro_high_risk")
		require.True(t, d.BypassTTLActive)
	})

	t.Run("coding UA burst ceiling diverts scripted eval hammering", func(t *testing.T) {
		cache := newFakeTrafficProfileCache()
		var last *TrafficProfileDecision
		for i := 0; i < 24; i++ {
			last = ClassifyTrafficProfile(context.Background(), TrafficProfileInput{
				APIKeyID:  46,
				Model:     "claude-sonnet-4-6",
				UserAgent: "claude-cli/2.1.0",
				MsgCount:  1,
			}, cfg, cache)
		}
		require.Equal(t, TrafficProfileBatchEval, last.Profile)
		require.True(t, last.EnforceBypassKiro)
		require.Contains(t, last.Signals, "coding_key_burst")
		require.True(t, last.BypassTTLActive)
	})
}
