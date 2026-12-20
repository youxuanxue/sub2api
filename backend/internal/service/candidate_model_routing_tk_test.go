//go:build unit

package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCandidateModelRouting_ExactOverridesPriority(t *testing.T) {
	for _, platform := range []string{PlatformOpenAI, PlatformNewAPI, PlatformGemini} {
		t.Run(platform, func(t *testing.T) {
			grp := &Group{
				ID:                  100,
				Platform:            platform,
				ModelRoutingEnabled: true,
				ModelRouting: map[string][]int64{
					"target-model": {99},
				},
			}
			generalLowPrio := &candidateExecutionPath{
				group:   grp,
				model:   "target-model",
				account: &Account{ID: 1, Platform: platform, Priority: 1},
			}
			routedHighPrio := &candidateExecutionPath{
				group:   grp,
				model:   "target-model",
				account: &Account{ID: 99, Platform: platform, Priority: 50},
			}

			require.Equal(t, 0, candidateModelRoutingRank(routedHighPrio))
			require.Equal(t, 1, candidateModelRoutingRank(generalLowPrio))
			require.True(t, candidatePathLess(nil, ShapeOpenAIChat, nil, nil, routedHighPrio, generalLowPrio))
			require.False(t, candidatePathLess(nil, ShapeOpenAIChat, nil, nil, generalLowPrio, routedHighPrio))
		})
	}
}

func TestCandidateModelRouting_WildcardMatches(t *testing.T) {
	cases := []struct {
		pattern string
		model   string
		wantHit bool
	}{
		{"gpt-5.6*", "gpt-5.6-sol", true},
		{"kimi-k3*", "kimi-k3.1-pro", true},
		{"kimi-k3*", "glm-5.3", false},
	}
	for _, tc := range cases {
		grp := &Group{
			ID:                  101,
			Platform:            PlatformNewAPI,
			ModelRoutingEnabled: true,
			ModelRouting: map[string][]int64{
				tc.pattern: {42},
			},
		}
		routed := &candidateExecutionPath{group: grp, model: tc.model, account: &Account{ID: 42, Platform: PlatformNewAPI, Priority: 50}}
		other := &candidateExecutionPath{group: grp, model: tc.model, account: &Account{ID: 7, Platform: PlatformNewAPI, Priority: 1}}

		if tc.wantHit {
			require.True(t, candidatePathLess(nil, ShapeOpenAIChat, nil, nil, routed, other))
			require.False(t, tkCandidatePathSameBandIgnoringSticky(nil, ShapeOpenAIChat, nil, nil, routed, other))
		} else {
			require.Equal(t, 0, candidateModelRoutingRank(routed))
			require.Equal(t, 0, candidateModelRoutingRank(other))
			require.True(t, candidatePathLess(nil, ShapeOpenAIChat, nil, nil, other, routed))
		}
	}
}

func TestCandidateModelRouting_SameBandForMultipleRoutedPeers(t *testing.T) {
	grp := &Group{
		ID:                  102,
		Platform:            PlatformNewAPI,
		ModelRoutingEnabled: true,
		ModelRouting: map[string][]int64{
			"kimi-k3*": {10, 11},
		},
	}
	peerA := &candidateExecutionPath{group: grp, model: "kimi-k3", account: &Account{ID: 10, Platform: PlatformNewAPI, Priority: 10}}
	peerB := &candidateExecutionPath{group: grp, model: "kimi-k3", account: &Account{ID: 11, Platform: PlatformNewAPI, Priority: 10}}
	fallback := &candidateExecutionPath{group: grp, model: "kimi-k3", account: &Account{ID: 99, Platform: PlatformNewAPI, Priority: 1}}

	require.True(t, tkCandidatePathSameBandIgnoringSticky(nil, ShapeOpenAIChat, nil, nil, peerA, peerB))
	require.False(t, tkCandidatePathSameBandIgnoringSticky(nil, ShapeOpenAIChat, nil, nil, peerA, fallback))
	require.True(t, candidatePathLess(nil, ShapeOpenAIChat, nil, nil, peerA, fallback))
}

func TestCandidateModelRouting_DisabledOrUnmatchedKeepsPriority(t *testing.T) {
	grpDisabled := &Group{
		ID:                  103,
		Platform:            PlatformOpenAI,
		ModelRoutingEnabled: false,
		ModelRouting: map[string][]int64{
			"gpt-5.6-sol": {99},
		},
	}
	lowPrio := &candidateExecutionPath{group: grpDisabled, model: "gpt-5.6-sol", account: &Account{ID: 1, Platform: PlatformOpenAI, Priority: 1}}
	highPrio := &candidateExecutionPath{group: grpDisabled, model: "gpt-5.6-sol", account: &Account{ID: 99, Platform: PlatformOpenAI, Priority: 50}}

	require.Equal(t, 0, candidateModelRoutingRank(lowPrio))
	require.Equal(t, 0, candidateModelRoutingRank(highPrio))
	require.True(t, candidatePathLess(nil, ShapeOpenAIChat, nil, nil, lowPrio, highPrio))
}

func TestCandidateModelRouting_FallbackRemainsEligible(t *testing.T) {
	grp := &Group{
		ID:                  104,
		Platform:            PlatformOpenAI,
		ModelRoutingEnabled: true,
		ModelRouting: map[string][]int64{
			"gpt-5.6-sol": {10},
		},
	}
	routed := &candidateExecutionPath{group: grp, model: "gpt-5.6-sol", account: &Account{ID: 10, Platform: PlatformOpenAI, Priority: 20, Concurrency: 1}}
	fallback := &candidateExecutionPath{group: grp, model: "gpt-5.6-sol", account: &Account{ID: 20, Platform: PlatformOpenAI, Priority: 1, Concurrency: 5}}

	require.Equal(t, 0, candidateModelRoutingRank(routed))
	require.Equal(t, 1, candidateModelRoutingRank(fallback))
	// Non-routed fallback stays in the pool (never dropped), only ranked behind tier-0 routed accounts.
	require.True(t, candidatePathLess(nil, ShapeOpenAIChat, nil, nil, routed, fallback))
}
