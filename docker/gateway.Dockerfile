# Multi-stage build for minimal final image
# Stage 1: build the binary
FROM golang:1.22-alpine AS builder

WORKDIR /build

# Download dependencies first (cached layer)
COPY go.mod go.sum ./
RUN go mod download

# Copy source
COPY . .

# Build with optimizations: strip debug info, disable CGO for static binary
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-s -w" \
    -o /gateway \
    ./cmd/gateway

# Stage 2: minimal runtime image
FROM alpine:3.19

# Add CA certs for HTTPS upstream connections
RUN apk --no-cache add ca-certificates tzdata

WORKDIR /app

COPY --from=builder /gateway /app/gateway
# Lua scripts are embedded into the binary via go:embed — no separate copy needed.
# Only the YAML config is mounted at runtime (for hot-reload via docker-compose volume).
COPY config/ /app/config/

EXPOSE 8080

ENTRYPOINT ["/app/gateway"]
