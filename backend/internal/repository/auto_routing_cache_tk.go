package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const tkAutoRoutingStickyKeyPrefix = "tk:auto_route:sticky:"

type autoRoutingStickyCache struct {
	rdb *redis.Client
}

// NewAutoRoutingStickyCache builds the Redis-backed AutoRoutingStickyCache for
// Layer 0 cache-aware sticky guard. Nil-safe: if rdb is nil, returns nil so
// callers fail-open cleanly.
func NewAutoRoutingStickyCache(rdb *redis.Client) service.AutoRoutingStickyCache {
	if rdb == nil {
		return nil
	}
	return &autoRoutingStickyCache{rdb: rdb}
}

func tkAutoRoutingStickyKey(sessionKey string) string {
	return tkAutoRoutingStickyKeyPrefix + strings.TrimSpace(sessionKey)
}

func (c *autoRoutingStickyCache) GetStickyModel(ctx context.Context, sessionKey string) (string, error) {
	if c == nil || c.rdb == nil || strings.TrimSpace(sessionKey) == "" {
		return "", nil
	}
	val, err := c.rdb.Get(ctx, tkAutoRoutingStickyKey(sessionKey)).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return "", nil
		}
		return "", fmt.Errorf("get auto routing sticky model: %w", err)
	}
	return strings.TrimSpace(val), nil
}

func (c *autoRoutingStickyCache) SetStickyModel(ctx context.Context, sessionKey string, model string, ttlSec int) error {
	if c == nil || c.rdb == nil || strings.TrimSpace(sessionKey) == "" {
		return nil
	}
	model = strings.TrimSpace(model)
	if model == "" {
		return fmt.Errorf("empty sticky model")
	}
	if ttlSec <= 0 {
		return fmt.Errorf("invalid sticky ttl: %d", ttlSec)
	}
	if err := c.rdb.Set(ctx, tkAutoRoutingStickyKey(sessionKey), model, time.Duration(ttlSec)*time.Second).Err(); err != nil {
		return fmt.Errorf("set auto routing sticky model: %w", err)
	}
	return nil
}
