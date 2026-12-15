package repository

import (
	"context"
	"github.com/redis/go-redis/v9"
)

// KEYS are scoped to a key/model, plus an optional explicit session.
// Only the caller receiving "alert" owns the notification.
var kiroRefusalGuard = redis.NewScript(`
local all, refused, blocked, streak, paused = unpack(KEYS)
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
  redis.call('ZREMRANGEBYSCORE', k, '-inf', now-60000)
end
local function add(k)
  redis.call('ZADD', k, now, id)
  redis.call('EXPIRE', k, 60)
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
    if redis.call('ZCARD', streak) >= 3 then
      redis.call('SET', paused, 1, 'EX', 300)
      result = 'session-opened'
    end
  end
elseif streak then
  redis.call('DEL', streak)
end
local n = redis.call('ZCARD', all)
local r = redis.call('ZCARD', refused)
if n >= 20 and r*5 >= n*4 then
  redis.call('SET', blocked, 1, 'EX', 300)
  return 'alert:' .. r .. '/' .. n
end
return result
`)

func (c *gatewayCache) KiroRefusalGuard(ctx context.Context, scope, session, id, outcome string) (string, error) {
	base := "kiro:refusal:{" + scope + "}"
	keys := []string{base + ":all", base + ":refused", base + ":blocked"}
	if session != "" {
		keys = append(keys, base+":streak:"+session, base+":paused:"+session)
	}
	return kiroRefusalGuard.Run(ctx, c.rdb, keys, id, outcome).Text()
}
