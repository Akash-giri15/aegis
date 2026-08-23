-- Sliding window counter rate limiter (RFC-002 section 4.3).
--
-- KEYS[1] = current window key   (e.g. "{client-key}:1699999940")
-- KEYS[2] = previous window key  (e.g. "{client-key}:1699999880")
-- ARGV[1] = limit             (max requests allowed per window)
-- ARGV[2] = elapsed_fraction  (0..1 -- how far into the current window "now" is)
-- ARGV[3] = requested         (requests this call costs, usually 1)
-- ARGV[4] = ttl               (seconds; current-window key expiry)
--
-- Unlike Token Bucket, this doesn't track continuous state per key -- it
-- approximates a true sliding window by blending the previous fixed
-- window's count (weighted by how much of it is still "in view") with the
-- current window's count:
--
--   estimated = prev_count * (1 - elapsed_fraction) + curr_count
--
-- This is what stops a naive reset-to-zero-at-the-boundary problem: a
-- client that maxed out window N is still mostly constrained for the first
-- moments of window N+1, not instantly granted a fresh full burst.

local curr_key = KEYS[1]
local prev_key = KEYS[2]
local limit = tonumber(ARGV[1])
local elapsed_fraction = tonumber(ARGV[2])
local requested = tonumber(ARGV[3])
local ttl = tonumber(ARGV[4])

local curr_count = tonumber(redis.call("GET", curr_key)) or 0
local prev_count = tonumber(redis.call("GET", prev_key)) or 0

local estimated = prev_count * (1 - elapsed_fraction) + curr_count

-- Small tolerance to absorb float64 imprecision in elapsed_fraction (it's
-- derived from a nanosecond timestamp on the Go side, converted to
-- seconds). Without this, requests that land on an exact boundary can be
-- wrongly denied by a fraction of a float ULP -- caught by
-- TestSlidingWindow_SmoothsAcrossWindowBoundary, which deliberately
-- constructs an exact-boundary case.
local epsilon = 0.0001

local allowed = 0
if estimated + requested <= limit + epsilon then
  allowed = 1
  redis.call("INCRBY", curr_key, requested)
  redis.call("EXPIRE", curr_key, ttl)
  estimated = estimated + requested
end

local remaining = limit - estimated
if remaining < 0 then remaining = 0 end

return {allowed, remaining}
