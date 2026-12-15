package repository

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

type apiKeyQuotaNotifyDedupCache struct {
	rdb *redis.Client
}

// NewAPIKeyQuotaNotifyDedupCache creates a Redis-backed SetNX deduplicator for
// per-API-key quota notifications across replicas. Returns nil if rdb is nil so
// BalanceNotifyService falls back cleanly to in-memory dedup.
func NewAPIKeyQuotaNotifyDedupCache(rdb *redis.Client) service.APIKeyQuotaNotifyDedupCache {
	if rdb == nil {
		return nil
	}
	return &apiKeyQuotaNotifyDedupCache{rdb: rdb}
}

func (c *apiKeyQuotaNotifyDedupCache) SetNX(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if c == nil || c.rdb == nil {
		return true, nil
	}
	return c.rdb.SetNX(ctx, key, "1", ttl).Result()
}
