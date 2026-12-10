package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const (
	tkTrafficProfileBurstKeyPrefix  = "tk:route:burst:"
	tkTrafficProfileBypassKeyPrefix = "tk:route:bypass_kiro:"
)

// Atomic INCR + EXPIRE on first hit (or when key has no TTL) so a burst counter
// cannot leak a permanent key if the process crashes between INCR and EXPIRE.
var tkTrafficProfileBurstIncrScript = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 or redis.call('TTL', KEYS[1]) < 0 then
	redis.call('EXPIRE', KEYS[1], tonumber(ARGV[1]))
end
return count
`)

type trafficProfileCache struct {
	rdb *redis.Client
}

// NewTrafficProfileCache builds the Redis-backed TrafficProfileCache.
// Nil-safe: if rdb is nil, all operations fail-open as no-ops.
func NewTrafficProfileCache(rdb *redis.Client) service.TrafficProfileCache {
	if rdb == nil {
		return nil
	}
	return &trafficProfileCache{rdb: rdb}
}

func tkTrafficProfileBurstKey(apiKeyID int64) string {
	return fmt.Sprintf("%s%d", tkTrafficProfileBurstKeyPrefix, apiKeyID)
}

func tkTrafficProfileBypassKey(apiKeyID int64) string {
	return fmt.Sprintf("%s%d", tkTrafficProfileBypassKeyPrefix, apiKeyID)
}

func (c *trafficProfileCache) IncrBurst(ctx context.Context, apiKeyID int64, windowSec int) (int64, error) {
	if c == nil || c.rdb == nil || apiKeyID <= 0 {
		return 0, nil
	}
	if windowSec <= 0 {
		return 0, fmt.Errorf("invalid burst window: %d", windowSec)
	}
	key := tkTrafficProfileBurstKey(apiKeyID)
	count, err := tkTrafficProfileBurstIncrScript.Run(ctx, c.rdb, []string{key}, windowSec).Int64()
	if err != nil {
		return 0, fmt.Errorf("incr traffic profile burst: %w", err)
	}
	return count, nil
}

func (c *trafficProfileCache) IsKiroBypassed(ctx context.Context, apiKeyID int64) (bool, error) {
	if c == nil || c.rdb == nil || apiKeyID <= 0 {
		return false, nil
	}
	n, err := c.rdb.Exists(ctx, tkTrafficProfileBypassKey(apiKeyID)).Result()
	if err != nil {
		return false, fmt.Errorf("check traffic profile kiro bypass: %w", err)
	}
	return n > 0, nil
}

func (c *trafficProfileCache) SetKiroBypass(ctx context.Context, apiKeyID int64, ttlSec int) error {
	if c == nil || c.rdb == nil || apiKeyID <= 0 {
		return nil
	}
	if ttlSec <= 0 {
		return fmt.Errorf("invalid bypass ttl: %d", ttlSec)
	}
	if err := c.rdb.SetEx(ctx, tkTrafficProfileBypassKey(apiKeyID), "1", time.Duration(ttlSec)*time.Second).Err(); err != nil {
		return fmt.Errorf("set traffic profile kiro bypass: %w", err)
	}
	return nil
}
