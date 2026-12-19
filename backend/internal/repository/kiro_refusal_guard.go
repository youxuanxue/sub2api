package repository

import (
	"context"
	"github.com/redis/go-redis/v9"
)

// KEYS are scoped cross-model to an API key, plus an optional explicit session.
// Only the caller receiving "alert" owns the notification.
// Hardened graduated-decay policy:
//   - Session: 1 refusal pauses that session from Kiro for 30m (1800s),
//     preventing poison-rotation onto other Kiro accounts.
//   - Key (cross-model): 3 refusals within a 10m (600s) sliding window trigger
//     a graduated cooldown (1st strike -> 1h, 2nd -> 6h, 3rd+ -> 24h).
//     The strike counter expires after 24h clean so keys automatically heal.
var kiroRefusalGuard = redis.NewScript(`
local all, refused, blocked, strikes, streak, paused = unpack(KEYS)
if redis.call('EXISTS', blocked) == 1 then return 'key-blocked' end
local id, outcome = unpack(ARGV)
if paused and redis.call('EXISTS', paused) == 1 then
  if outcome == 'check' then return 'session-blocked' end
  -- In-flight results still count toward the key without renewing the session.
  streak = nil
end
if outcome == 'check' then return 'allow' end
local clock = redis.call('TIME')
local now = tonumber(clock[1])*1000 + math.floor(tonumber(clock[2])/1000)
local function trim(k)
  redis.call('ZREMRANGEBYSCORE', k, '-inf', now-600000)
end
local function add(k)
  redis.call('ZADD', k, now, id)
  redis.call('EXPIRE', k, 600)
end
trim(all)
if redis.call('ZSCORE', all, id) then return 'duplicate' end
add(all)
trim(refused)
local result = 'recorded'
if outcome == 'refusal' then
  add(refused)
  if streak then
    trim(streak)
    add(streak)
    if redis.call('ZCARD', streak) >= 1 then
      redis.call('SET', paused, 1, 'EX', 1800)
      result = 'session-opened'
    end
  end
elseif streak then
  redis.call('DEL', streak)
end
local n = redis.call('ZCARD', all)
local r = redis.call('ZCARD', refused)
if r >= 3 then
  local s = redis.call('INCR', strikes)
  redis.call('EXPIRE', strikes, 86400)
  redis.call('DEL', all, refused)
  local ttl, label = 3600, '1h'
  if s == 2 then
    ttl, label = 21600, '6h'
  elseif s >= 3 then
    ttl, label = 86400, '24h'
  end
  redis.call('SET', blocked, 1, 'EX', ttl)
  return 'alert:' .. label .. ':' .. r .. '/' .. n
end
return result
`)

func (c *gatewayCache) KiroRefusalGuard(ctx context.Context, scope, session, id, outcome string) (string, error) {
	base := "kiro:refusal:{" + scope + "}"
	keys := []string{base + ":all", base + ":refused", base + ":blocked", base + ":strikes"}
	if session != "" {
		keys = append(keys, base+":streak:"+session, base+":paused:"+session)
	}
	return kiroRefusalGuard.Run(ctx, c.rdb, keys, id, outcome).Text()
}
