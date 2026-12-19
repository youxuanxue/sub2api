//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCandidateKiroIdleLRUAndSpillover(t *testing.T) {
	t0 := time.Unix(1800000000, 0)
	tOld := t0.Add(-60 * time.Second)
	tNew := t0.Add(-5 * time.Second)

	accSticky := &Account{ID: 1, Platform: PlatformKiro, Type: AccountTypeOAuth, Priority: 1, Concurrency: 3, LastUsedAt: &tNew}
	accIdleOld := &Account{ID: 2, Platform: PlatformKiro, Type: AccountTypeOAuth, Priority: 1, Concurrency: 3, LastUsedAt: &tOld}
	accIdleNil := &Account{ID: 3, Platform: PlatformKiro, Type: AccountTypeOAuth, Priority: 1, Concurrency: 3, LastUsedAt: nil}

	// Single-stream coding (inFlight=1 on sticky) keeps sticky affinity for Prompt Cache.
	pool := []*candidateExecutionPath{
		{account: accSticky, sticky: true, model: "claude-sonnet-5"},
		{account: accIdleOld, model: "claude-sonnet-5"},
		{account: accIdleNil, model: "claude-sonnet-5"},
	}
	loads := map[int64]*AccountLoadInfo{
		1: {CurrentConcurrency: 1},
		2: {CurrentConcurrency: 0},
		3: {CurrentConcurrency: 0},
	}
	r := &CandidateRequest{key: &APIKey{ID: 10}}
	r.tkOrderKiroPoolByIdleAndLRU(context.Background(), pool, loads, nil, nil)
	require.Equal(t, int64(1), pool[0].account.ID, "single-stream session must stay sticky")
	require.Equal(t, int64(3), pool[1].account.ID, "never-used peer precedes older peer")
	require.Equal(t, int64(2), pool[2].account.ID)

	// Concurrent burst (inFlight=2 on sticky while peers are idle) spills onto idle/LRU peers.
	loads[1].CurrentConcurrency = 2
	r.tkOrderKiroPoolByIdleAndLRU(context.Background(), pool, loads, nil, nil)
	require.Equal(t, int64(3), pool[0].account.ID, "burst must spill to idle never-used peer first")
	require.Equal(t, int64(2), pool[1].account.ID)
	require.Equal(t, int64(1), pool[2].account.ID)
}
