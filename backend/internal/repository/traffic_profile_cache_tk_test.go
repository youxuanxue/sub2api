//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func newTrafficProfileTestCache(t *testing.T) (*trafficProfileCache, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return &trafficProfileCache{rdb: rdb}, mr
}

func TestTrafficProfileCache_IncrBurstAndTTL(t *testing.T) {
	cache, mr := newTrafficProfileTestCache(t)
	ctx := context.Background()

	for i := 1; i <= 3; i++ {
		count, err := cache.IncrBurst(ctx, 42, 60)
		require.NoError(t, err)
		require.Equal(t, int64(i), count)
	}
	require.True(t, mr.Exists("tk:route:burst:42"))
	ttl := mr.TTL("tk:route:burst:42")
	require.InDelta(t, float64(60*time.Second), float64(ttl), float64(2*time.Second))

	mr.FastForward(61 * time.Second)
	count, err := cache.IncrBurst(ctx, 42, 60)
	require.NoError(t, err)
	require.Equal(t, int64(1), count, "burst counter must reset after window expires")
}

func TestTrafficProfileCache_SetAndIsKiroBypassed(t *testing.T) {
	cache, mr := newTrafficProfileTestCache(t)
	ctx := context.Background()

	bypassed, err := cache.IsKiroBypassed(ctx, 99)
	require.NoError(t, err)
	require.False(t, bypassed)

	require.NoError(t, cache.SetKiroBypass(ctx, 99, 1200))
	require.True(t, mr.Exists("tk:route:bypass_kiro:99"))
	ttl := mr.TTL("tk:route:bypass_kiro:99")
	require.InDelta(t, float64(1200*time.Second), float64(ttl), float64(2*time.Second))

	bypassed, err = cache.IsKiroBypassed(ctx, 99)
	require.NoError(t, err)
	require.True(t, bypassed)

	mr.FastForward(1201 * time.Second)
	bypassed, err = cache.IsKiroBypassed(ctx, 99)
	require.NoError(t, err)
	require.False(t, bypassed)
}

func TestTrafficProfileCache_NilAndInvalidArgs(t *testing.T) {
	require.Nil(t, NewTrafficProfileCache(nil))

	var nilCache *trafficProfileCache
	count, err := nilCache.IncrBurst(context.Background(), 1, 60)
	require.NoError(t, err)
	require.Equal(t, int64(0), count)
	bypassed, err := nilCache.IsKiroBypassed(context.Background(), 1)
	require.NoError(t, err)
	require.False(t, bypassed)
	require.NoError(t, nilCache.SetKiroBypass(context.Background(), 1, 60))

	cache, _ := newTrafficProfileTestCache(t)
	_, err = cache.IncrBurst(context.Background(), 1, 0)
	require.Error(t, err)
	require.Error(t, cache.SetKiroBypass(context.Background(), 1, 0))
}
