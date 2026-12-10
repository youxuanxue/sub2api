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

func newAutoRoutingTestCache(t *testing.T) (*autoRoutingStickyCache, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return &autoRoutingStickyCache{rdb: rdb}, mr
}

func TestAutoRoutingStickyCache_SetGetAndExpire(t *testing.T) {
	cache, mr := newAutoRoutingTestCache(t)
	ctx := context.Background()

	model, err := cache.GetStickyModel(ctx, "auto:42:sess-abc")
	require.NoError(t, err)
	require.Empty(t, model)

	require.NoError(t, cache.SetStickyModel(ctx, "auto:42:sess-abc", "claude-sonnet-5-5", 900))
	require.True(t, mr.Exists("tk:auto_route:sticky:auto:42:sess-abc"))
	ttl := mr.TTL("tk:auto_route:sticky:auto:42:sess-abc")
	require.InDelta(t, float64(900*time.Second), float64(ttl), float64(2*time.Second))

	model, err = cache.GetStickyModel(ctx, "auto:42:sess-abc")
	require.NoError(t, err)
	require.Equal(t, "claude-sonnet-5-5", model)

	mr.FastForward(901 * time.Second)
	model, err = cache.GetStickyModel(ctx, "auto:42:sess-abc")
	require.NoError(t, err)
	require.Empty(t, model)
}

func TestAutoRoutingStickyCache_NilAndInvalidArgs(t *testing.T) {
	require.Nil(t, NewAutoRoutingStickyCache(nil))

	var nilCache *autoRoutingStickyCache
	model, err := nilCache.GetStickyModel(context.Background(), "k")
	require.NoError(t, err)
	require.Empty(t, model)
	require.NoError(t, nilCache.SetStickyModel(context.Background(), "k", "claude-sonnet-5-5", 60))

	cache, _ := newAutoRoutingTestCache(t)
	model, err = cache.GetStickyModel(context.Background(), "   ")
	require.NoError(t, err)
	require.Empty(t, model)
	require.NoError(t, cache.SetStickyModel(context.Background(), "  ", "claude-sonnet-5-5", 60))

	require.Error(t, cache.SetStickyModel(context.Background(), "k", "", 60))
	require.Error(t, cache.SetStickyModel(context.Background(), "k", "claude-sonnet-5-5", 0))
}
