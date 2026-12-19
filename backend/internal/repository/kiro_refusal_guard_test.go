package repository

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestKiroRefusalGuard(t *testing.T) {
	server := miniredis.RunT(t)
	now := time.Unix(1800000000, 0)
	server.SetTime(now)
	advance := func(d time.Duration) {
		now = now.Add(d)
		server.FastForward(d)
		server.SetTime(now)
	}
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	run := func(scope, session, id, outcome string) string {
		result, err := (&gatewayCache{rdb: client}).KiroRefusalGuard(context.Background(), scope, session, id, outcome)
		if err != nil {
			t.Errorf("script: %v", err)
		}
		return result
	}

	// Session pauses immediately on the 1st refusal (30m) to stop rotating onto other Kiro accounts.
	const scope = "key:729"
	check := func(session string) string { return run(scope, session, "", "check") }
	require.Equal(t, "session-opened", run(scope, "a", "1", "refusal"))
	require.Equal(t, "duplicate", run(scope, "a", "1", "refusal"))
	require.Equal(t, "session-blocked", check("a"))
	require.Equal(t, "allow", check("b"))
	// Key has only 1 refusal so far; another session is still allowed until 3 refusals in 10m.
	require.Equal(t, "session-opened", run(scope, "b", "2", "refusal"))
	require.Equal(t, "allow", check("c"))
	// 29m59s later session "a" is still paused; 1s later it expires.
	advance(1799 * time.Second)
	require.Equal(t, "session-blocked", check("a"))
	// Wait past 10m window for refusals 1 and 2? No, advance 1s clears session "a" pause only;
	// verify 10m sliding window expiry cleanly on a fresh scope below.
	advance(time.Second)
	require.Equal(t, "allow", check("a"))

	// Cross-model key-level block trips on the 3rd refusal within 10m (24h cooldown)
	// even if interleaved with successes.
	const keyScope = "key:900"
	require.Equal(t, "session-opened", run(keyScope, "s1", "r1", "refusal"))
	require.Equal(t, "recorded", run(keyScope, "s2", "ok1", "success"))
	require.Equal(t, "session-opened", run(keyScope, "s2", "r2", "refusal"))
	require.Equal(t, "allow", run(keyScope, "s3", "", "check"))
	// Advance 9 minutes (still within 10m window): 3rd refusal trips 24h key block!
	advance(9 * time.Minute)
	require.Equal(t, "alert:3/4", run(keyScope, "s3", "r3", "refusal"))
	require.Equal(t, "key-blocked", run(keyScope, "s4", "", "check"))
	require.Equal(t, "allow", run("key:901", "s4", "", "check"))

	// 24h block holds at 23h59m59s and clears at 24h.
	advance(86399 * time.Second)
	require.Equal(t, "key-blocked", run(keyScope, "s4", "late", "refusal"))
	advance(time.Second)
	require.Equal(t, "allow", run(keyScope, "s4", "", "check"))

	// Refusals older than 10m age out cleanly.
	const winScope = "key:902"
	require.Equal(t, "recorded", run(winScope, "", "old1", "refusal"))
	require.Equal(t, "recorded", run(winScope, "", "old2", "refusal"))
	advance(601 * time.Second)
	require.Equal(t, "recorded", run(winScope, "", "new1", "refusal"))
	require.Equal(t, "allow", run(winScope, "", "", "check"))

	// Concurrent 3rd refusal emits exactly one alert.
	const concScope = "key:903"
	require.Equal(t, "recorded", run(concScope, "", "c0", "refusal"))
	require.Equal(t, "recorded", run(concScope, "", "c1", "refusal"))
	var wg sync.WaitGroup
	results := make(chan string, 10)
	for i := range cap(results) {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results <- run(concScope, "", fmt.Sprintf("burst%d", idx), "refusal")
		}(i)
	}
	wg.Wait()
	close(results)
	counts := map[string]int{}
	for result := range results {
		counts[result]++
	}
	require.Equal(t, map[string]int{"alert:3/3": 1, "key-blocked": 9}, counts)
}
