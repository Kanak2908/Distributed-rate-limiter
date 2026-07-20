-- Sliding Window Counter Rate Limiting Algorithm
--
-- Uses a Redis sorted set where:
--   - member = unique request ID (prevents collisions within same millisecond)
--   - score  = request timestamp in milliseconds
--
-- KEYS[1]  = sorted set key (e.g. "sw:route_id:user_id")
-- ARGV[1]  = now_ms          (current unix timestamp in milliseconds)
-- ARGV[2]  = window_ms       (window size in milliseconds, e.g. 60000 for 1 min)
-- ARGV[3]  = limit           (max requests allowed in window)
-- ARGV[4]  = request_id      (unique ID for this request — prevents ZADD collision)
--
-- Returns: {allowed (0|1), remaining, reset_in_ms}
--
-- Why sorted sets: ZREMRANGEBYSCORE atomically prunes old entries, and ZCARD
-- gives the exact count — no approximation, no fixed-window boundary spike.

local key        = KEYS[1]
local now_ms     = tonumber(ARGV[1])
local window_ms  = tonumber(ARGV[2])
local limit      = tonumber(ARGV[3])
local request_id = ARGV[4]

-- Prune requests older than the window
local cutoff = now_ms - window_ms
redis.call('ZREMRANGEBYSCORE', key, '-inf', cutoff)

-- Count how many requests are in the current window
local count = tonumber(redis.call('ZCARD', key))

local allowed = 0
if count < limit then
    -- Add this request to the window
    redis.call('ZADD', key, now_ms, request_id)
    allowed = 1
    count   = count + 1
end

-- Set TTL on the key so Redis GC cleans it up
redis.call('PEXPIRE', key, window_ms)

local remaining = math.max(0, limit - count)

-- reset_in_ms: time until the oldest entry leaves the window
local reset_in_ms = window_ms  -- conservative default
local oldest = redis.call('ZRANGE', key, 0, 0, 'WITHSCORES')
if #oldest >= 2 then
    local oldest_ts = tonumber(oldest[2])
    reset_in_ms = math.max(0, (oldest_ts + window_ms) - now_ms)
end

return {allowed, remaining, reset_in_ms}
