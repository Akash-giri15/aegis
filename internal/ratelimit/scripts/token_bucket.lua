-- Token bucket rate limiter (RFC-002 section 4.2).
--
-- KEYS[1] = bucket key
-- ARGV[1] = capacity      (max tokens / burst allowance)
-- ARGV[2] = refill_rate   (tokens added per second)
-- ARGV[3] = now           (unix time, seconds, float)
-- ARGV[4] = requested     (tokens this request costs, usually 1)
-- ARGV[5] = ttl           (seconds; key expires this long after last use)
--
-- Returns {allowed (0/1), tokens_remaining, ttl}
--
-- This whole script runs as one atomic unit — Redis executes Lua scripts
-- single-threaded, so two gateway nodes racing to check the same key can
-- never both observe pre-decrement state. That's the entire reason this is
-- a Lua script instead of a GET followed by a SET (RFC-002 section 4.5).

local key         = KEYS[1]
local capacity    = tonumber(ARGV[1])
local refill_rate = tonumber(ARGV[2])
local now         = tonumber(ARGV[3])
local requested    = tonumber(ARGV[4])
local ttl          = tonumber(ARGV[5])

local bucket = redis.call("HMGET", key, "tokens", "ts")
local tokens = tonumber(bucket[1])
local ts     = tonumber(bucket[2])

if tokens == nil then
  -- first time we've seen this key: start full
  tokens = capacity
  ts = now
end

local elapsed = math.max(0, now - ts)
tokens = math.min(capacity, tokens + elapsed * refill_rate)

local allowed = 0
if tokens >= requested then
  tokens = tokens - requested
  allowed = 1
end

redis.call("HMSET", key, "tokens", tokens, "ts", now)
redis.call("EXPIRE", key, ttl)

-- Redis truncates non-integer Lua numbers to integers on the way back to
-- the client — which is what we want, since Remaining is reported as an
-- integer. The full-precision float is preserved in the HASH above.
return {allowed, tokens, ttl}
