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
	require.Equal(t, "session-opened", run(scope, "b", "2", "refusal"))
	require.Equal(t, "allow", check("c"))
	advance(1799 * time.Second)
	require.Equal(t, "session-blocked", check("a"))
	advance(time.Second)
	require.Equal(t, "allow", check("a"))

	// Graduated decay cooldown on cross-model key strikes (3 refusals in 10m):
	// Strike 1 -> 1h, Strike 2 (within 24h) -> 6h, Strike 3+ -> 24h; resets after 24h clean.
	const keyScope = "key:900"
	require.Equal(t, "session-opened", run(keyScope, "s1", "r1", "refusal"))
	require.Equal(t, "recorded", run(keyScope, "s2", "ok1", "success"))
	require.Equal(t, "session-opened", run(keyScope, "s2", "r2", "refusal"))
	require.Equal(t, "allow", run(keyScope, "s3", "", "check"))
	advance(9 * time.Minute)
	require.Equal(t, "alert:1h:3/4", run(keyScope, "s3", "r3", "refusal"))
	require.Equal(t, "key-blocked", run(keyScope, "s4", "", "check"))
	require.Equal(t, "allow", run("key:901", "s4", "", "check"))
	// Strike 1 holds at 59m59s and heals at 1h.
	advance(3599 * time.Second)
	require.Equal(t, "key-blocked", run(keyScope, "s4", "late1", "refusal"))
	advance(time.Second)
	require.Equal(t, "allow", run(keyScope, "s4", "", "check"))

	// Strike 2 within 24h -> 6h cooldown.
	require.Equal(t, "session-opened", run(keyScope, "t1", "x1", "refusal"))
	require.Equal(t, "session-opened", run(keyScope, "t2", "x2", "refusal"))
	require.Equal(t, "alert:6h:3/3", run(keyScope, "t3", "x3", "refusal"))
	advance(21599 * time.Second)
	require.Equal(t, "key-blocked", run(keyScope, "t4", "late2", "refusal"))
	advance(time.Second)
	require.Equal(t, "allow", run(keyScope, "t4", "", "check"))

	// Strike 3 within 24h -> 24h cooldown; after 24h clean, strike counter expires -> resets to 1h.
	require.Equal(t, "session-opened", run(keyScope, "u1", "y1", "refusal"))
	require.Equal(t, "session-opened", run(keyScope, "u2", "y2", "refusal"))
	require.Equal(t, "alert:24h:3/3", run(keyScope, "u3", "y3", "refusal"))
	advance(86399 * time.Second)
	require.Equal(t, "key-blocked", run(keyScope, "u4", "late3", "refusal"))
	advance(time.Second)
	require.Equal(t, "allow", run(keyScope, "u4", "", "check"))
	require.Equal(t, "session-opened", run(keyScope, "v1", "z1", "refusal"))
	require.Equal(t, "session-opened", run(keyScope, "v2", "z2", "refusal"))
	require.Equal(t, "alert:1h:3/3", run(keyScope, "v3", "z3", "refusal"))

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
	require.Equal(t, map[string]int{"alert:1h:3/3": 1, "key-blocked": 9}, counts)
}
