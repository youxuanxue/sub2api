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
	const scope = "729:opus"
	check := func(session string) string { return run(scope, session, "", "check") }
	run(scope, "a", "1", "refusal")
	run(scope, "a", "2", "refusal")
	run(scope, "a", "3", "success")
	run(scope, "a", "4", "refusal")
	run(scope, "a", "5", "refusal")
	require.Equal(t, "duplicate", run(scope, "a", "5", "refusal"))
	require.Equal(t, "allow", check("a"))
	run(scope, "a", "6", "refusal")
	require.Equal(t, "session-blocked", check("a"))
	require.Equal(t, "allow", check("b"))
	advance(time.Second)
	require.Equal(t, "recorded", run(scope, "a", "7", "refusal"))
	require.Equal(t, "recorded", run(scope, "a", "8", "success"))
	advance(298 * time.Second)
	require.Equal(t, "session-blocked", check("a"))
	advance(time.Second)
	require.Equal(t, "allow", check("a"))

	// The first three refusals pause the session; the remaining requests
	// were already dispatched and must still count toward the key threshold.
	for i := range 20 {
		outcome := "refusal"
		if i >= 3 && i < 7 {
			outcome = "success"
		}
		result := run("burst", "a", fmt.Sprint(i), outcome)
		if i == 19 {
			require.Equal(t, "alert:16/20", result)
		}
	}
	require.Equal(t, "key-blocked", run("burst", "b", "", "check"))

	run(scope, "", "old", "success")
	advance(30 * time.Second)
	for i := range 19 {
		outcome := "refusal"
		if i < 4 {
			outcome = "success"
		}
		require.Equal(t, "recorded", run(scope, "", fmt.Sprint(i), outcome))
	}
	// 15/20 does not trip. The oldest success expires exactly at 60s.
	require.Equal(t, "allow", check(""))
	advance(30 * time.Second)
	var wg sync.WaitGroup
	results := make(chan string, 12)
	for i := range cap(results) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- run(scope, "", fmt.Sprintf("new%d", i), "refusal")
		}()
	}
	wg.Wait()
	close(results)
	counts := map[string]int{}
	for result := range results {
		counts[result]++
	}
	require.Equal(t, map[string]int{"alert:16/20": 1, "key-blocked": 11}, counts)
	require.Equal(t, "key-blocked", check("b"))
	require.Equal(t, "allow", run("730:opus", "", "", "check"))
	require.Equal(t, "allow", run("729:sonnet", "", "", "check"))
	advance(299 * time.Second)
	require.Equal(t, "key-blocked", run(scope, "", "late", "refusal"))
	advance(time.Second)
	require.Equal(t, "allow", check(""))
}
