# Distributed Rate Limiter + API Gateway

A production-quality API gateway written in Go, featuring Redis-backed distributed rate limiting with support for **Token Bucket** and **Sliding Window Counter** algorithms — selectable per route.

---

## Why This Architecture?

Rate limiting is one of the most common system design interview questions. This project builds it from scratch without leaning on a library, so you can explain every decision:

| Design Choice | Why |
|---|---|
| **Redis Lua scripts** | Atomicity without distributed locks. EVALSHA avoids resending script text on every call — same pattern as Kong/Envoy |
| **Token Bucket vs. Sliding Window** | Different tradeoffs: burst vs. smoothness, fixed memory vs. O(N per window) — see below |
| **`sync/atomic` config swap** | Zero-downtime hot-reload. In-flight requests see old config; new requests see new config |
| **Fail open on Redis errors** | During a Redis outage, availability beats strict limiting — a deliberate tradeoff with a log |
| **Two-level identity** | Per-user AND per-API-key limits; API-key requests also check per-user limits to prevent key proliferation abuse |

---

## Algorithm Tradeoffs

### Token Bucket
```
Bucket capacity:  10 tokens
Refill rate:       5 tokens/sec

t=0s:   [██████████] 10 tokens — burst of 10 succeeds instantly ✓
t=0s:   [          ]  0 tokens — next request must wait 200ms
t=0.2s: [█         ]  1 token  — 1 token refilled ✓
```
- ✅ Handles burst traffic (checkout flows, app launch spikes)
- ✅ Constant memory: 2 fields per identity (`tokens`, `last_refill_ms`)
- ⚠️ A single client can consume the entire burst capacity instantly

### Sliding Window Counter
```
Window: 60s, Limit: 5 requests

t=0s:   [req1 req2 req3 req4 req5] — full, next rejected ✗
t=30s:  [req3 req4 req5 ]          — req1,2 fell off the window → 2 slots free ✓
```
- ✅ No boundary spike (unlike fixed-window counter)
- ✅ Exact count at every moment
- ⚠️ Memory: O(N) per identity (one sorted-set member per request)

---

## Project Structure

```
rate-limiter-gateway/
├── cmd/
│   ├── gateway/          # Main binary
│   └── mockserver/       # Simulates all 3 backend services
├── internal/
│   ├── config/           # YAML loading + fsnotify hot-reload watcher
│   ├── auth/             # JWT + API-key authentication
│   ├── ratelimit/        # Token bucket, sliding window, factory, result
│   ├── proxy/            # Reverse proxy (httputil.ReverseProxy)
│   ├── middleware/        # HTTP middleware: logger, auth, rate-limiter
│   └── store/            # Redis client + SCRIPT LOAD / EVALSHA setup
├── scripts/lua/           # Atomic Lua scripts (embedded into binary)
├── config/gateway.yaml    # Runtime config (hot-reloadable)
├── tools/generate_token/  # JWT generator for manual testing
├── docker/                # Dockerfiles
├── docker-compose.yml
└── Makefile
```

---

## Quick Start

**Prerequisites:** Docker, Docker Compose, Go 1.22+

```bash
# Start the full stack
make up

# Run smoke tests
make smoke-test

# Generate a demo JWT
make generate-token

# Watch gateway logs
make logs
```

---

## Manual Testing

### 1. Health Check
```bash
curl http://localhost:8080/healthz
# → {"status":"ok","service":"rate-limiter-gateway"}
```

### 2. Anonymous Request (IP-based limiting)
```bash
curl -i http://localhost:8080/api/products
# Response headers:
# X-RateLimit-Limit: 200
# X-RateLimit-Remaining: 199
# X-RateLimit-Algorithm: sliding_window
```

### 3. API Key Authentication (higher limits)
```bash
curl -i -H "X-API-Key: ak_mobile_app_12345" http://localhost:8080/api/users
# X-RateLimit-Limit: 300  ← per_api_key limit applies
```

### 4. JWT Authentication
```bash
TOKEN=$(make generate-token)
curl -i -H "Authorization: Bearer $TOKEN" http://localhost:8080/api/users
# X-RateLimit-Limit: 120  ← per_user limit applies
```

### 5. Trigger a 429 (rate limit exceeded)
```bash
# Hit the orders endpoint rapidly — burst_size=10, so after 10 you'll see 429s
for i in $(seq 1 15); do
  curl -s -o /dev/null -w "Request $i → HTTP %{http_code}\n" \
    -H "X-API-Key: ak_test_harness_abcde" \
    http://localhost:8080/api/orders
done
```

### 6. Hot-Reload Config
```bash
# Change the orders burst_size to 20 in config/gateway.yaml — no restart needed
# The gateway will log "config reloaded successfully"
```

### 7. Inspect Redis State
```bash
# See all rate-limit keys
docker exec rl-redis redis-cli KEYS "*"

# Inspect a token bucket
docker exec rl-redis redis-cli HGETALL "tb:orders:apikey:test-harness"

# Inspect a sliding window sorted set
docker exec rl-redis redis-cli ZRANGE "sw:users:user:u_demo_user" 0 -1 WITHSCORES
```

---

## Response Headers

Every rate-limited response includes:

| Header | Meaning |
|---|---|
| `X-RateLimit-Limit` | Max requests allowed in window |
| `X-RateLimit-Remaining` | Requests left in current window |
| `X-RateLimit-Reset` | Unix timestamp when window resets |
| `X-RateLimit-Algorithm` | Which algorithm is active (`token_bucket` / `sliding_window`) |
| `Retry-After` | Seconds to wait (only on 429 responses) |

---

## Config Reference (`config/gateway.yaml`)

```yaml
routes:
  - id: "users"
    path: "/api/users"
    target: "http://users-service:8081"
    strip_prefix: true
    rate_limit:
      algorithm: sliding_window   # or token_bucket
      requests: 60                # route-wide (anonymous/IP fallback)
      window: 1m
      per_user:                   # overrides route-wide for JWT users
        requests: 120
        window: 1m
      per_api_key:                # overrides route-wide for API-key callers
        requests: 300
        window: 1m
```

**Hot-reload**: Edit and save `config/gateway.yaml` — limits take effect on the next request without restarting the gateway.

---

## Stack

| Component | Choice | Reason |
|---|---|---|
| Language | Go 1.22 | What real gateways (Caddy, Traefik, Kong) are written in |
| Router | chi | Lightweight, idiomatic, zero-dependency |
| Redis client | go-redis/v9 | First-class EVALSHA support |
| JWT | golang-jwt/jwt v5 | Standard library, no vulnerabilities in recent versions |
| Logging | uber-go/zap | Structured, zero-allocation logging |
| Config watch | fsnotify | Cross-platform file watcher |
| Infra | Docker Compose | One command to run everything |
