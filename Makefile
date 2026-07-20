.PHONY: help up down build test lint smoke-test generate-token clean

# Default target
help:
	@echo ""
	@echo "  Distributed Rate Limiter + API Gateway"
	@echo ""
	@echo "  make up            — build images and start all services"
	@echo "  make down          — stop all services and remove containers"
	@echo "  make build         — build gateway binary locally"
	@echo "  make test          — run unit tests"
	@echo "  make lint          — run golangci-lint"
	@echo "  make smoke-test    — run curl smoke tests against a running stack"
	@echo "  make generate-token— generate a demo JWT for manual testing"
	@echo "  make clean         — remove build artefacts"
	@echo ""

# ── Docker ────────────────────────────────────────────────────────────────────

up:
	docker compose up --build -d
	@echo ""
	@echo "✓ Stack is up. Gateway listening on http://localhost:8080"
	@echo ""
	@echo "  Quick test:"
	@echo "    curl http://localhost:8080/healthz"
	@echo "    curl http://localhost:8080/api/products"
	@echo ""
	@echo "  Run the full smoke suite:"
	@echo "    make smoke-test"

down:
	docker compose down --remove-orphans

logs:
	docker compose logs -f gateway

# ── Local build ───────────────────────────────────────────────────────────────

build:
	go build -o bin/gateway ./cmd/gateway
	go build -o bin/mockserver ./cmd/mockserver
	@echo "✓ Binaries written to bin/"

# ── Tests ─────────────────────────────────────────────────────────────────────

test:
	go test -race -count=1 ./...

lint:
	golangci-lint run ./...

# ── Smoke tests (requires a running stack: make up) ────────────────────────────
# Each section tests a different scenario. A 429 in the rate-limit burst test
# is the expected and correct response.

smoke-test:
	@echo ""
	@echo "═══════════════════════════════════════════════"
	@echo "  Smoke Tests — Distributed Rate Limiter Gateway"
	@echo "═══════════════════════════════════════════════"

	@echo "\n[1] Health check"
	@curl -sf http://localhost:8080/healthz | python3 -m json.tool

	@echo "\n[2] Anonymous product list (should succeed with X-RateLimit-* headers)"
	@curl -si http://localhost:8080/api/products | grep -E "HTTP|X-RateLimit|Content-Type" | head -10

	@echo "\n[3] API key authenticated request (higher limits)"
	@curl -si -H "X-API-Key: ak_mobile_app_12345" http://localhost:8080/api/users | grep -E "HTTP|X-RateLimit"

	@echo "\n[4] JWT authenticated request"
	@TOKEN=$$(make -s generate-token); \
	curl -si -H "Authorization: Bearer $$TOKEN" http://localhost:8080/api/users | grep -E "HTTP|X-RateLimit"

	@echo "\n[5] Rate limit burst test — fire 15 rapid requests at /api/orders (burst_size=10)"
	@echo "    Expecting some 429s after the burst capacity is exhausted..."
	@for i in $$(seq 1 15); do \
		STATUS=$$(curl -s -o /dev/null -w "%{http_code}" -H "X-API-Key: ak_test_harness_abcde" http://localhost:8080/api/orders); \
		echo "    Request $$i → HTTP $$STATUS"; \
	done

	@echo "\n[6] Verify Redis keys were created"
	@docker exec rl-redis redis-cli KEYS "*" | head -20

	@echo "\n✓ Smoke tests complete"

# ── JWT generation (for manual testing) ───────────────────────────────────────
# Requires: go run ./tools/generate_token  (or inline with jwt-cli if installed)

generate-token:
	@go run ./tools/generate_token

# ── Cleanup ────────────────────────────────────────────────────────────────────

clean:
	rm -rf bin/
