-- Token Bucket Rate Limiting Algorithm
--
-- KEYS[1]  = bucket key (e.g. "tb:route_id:user_id")
-- ARGV[1]  = capacity        (max tokens the bucket can hold)
-- ARGV[2]  = refill_rate     (tokens added per second)
-- ARGV[3]  = now_ms          (current unix timestamp in milliseconds)
-- ARGV[4]  = tokens_requested (cost of this request, usually 1)
--
-- Returns: {allowed (0|1), remaining_tokens, retry_after_ms}
--
-- This script runs atomically in Redis, eliminating race conditions
-- without needing distributed locks.

local key           = KEYS[1]
local capacity      = tonumber(ARGV[1])
local refill_rate   = tonumber(ARGV[2])  -- tokens / second
local now_ms        = tonumber(ARGV[3])
local requested     = tonumber(ARGV[4])

-- Load existing bucket state (tokens, last_refill timestamp)
local data       = redis.call('HMGET', key, 'tokens', 'last_refill_ms')
local tokens     = tonumber(data[1])
local last_ms    = tonumber(data[2])

-- First request: initialise bucket to full capacity
if tokens == nil then
    tokens  = capacity
    last_ms = now_ms
end

-- Refill: add tokens proportional to elapsed time
local elapsed_ms     = math.max(0, now_ms - last_ms)
local refill_amount  = (elapsed_ms / 1000.0) * refill_rate
tokens = math.min(capacity, tokens + refill_amount)

-- Decide
local allowed = 0
if tokens >= requested then
    tokens  = tokens - requested
    allowed = 1
end

-- Persist updated bucket; TTL = 2× the time needed to fully refill
local ttl_ms = math.ceil((capacity / refill_rate) * 1000 * 2)
redis.call('HMSET', key, 'tokens', tokens, 'last_refill_ms', now_ms)
redis.call('PEXPIRE', key, ttl_ms)

-- retry_after_ms: how long until 1 token is available again
local retry_after_ms = 0
if allowed == 0 then
    -- tokens_needed - tokens_available = deficit; time to refill deficit
    local deficit    = requested - tokens
    retry_after_ms   = math.ceil((deficit / refill_rate) * 1000)
end

return {allowed, math.floor(tokens), retry_after_ms}
