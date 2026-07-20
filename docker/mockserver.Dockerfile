FROM golang:1.22-alpine AS builder

WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-s -w" \
    -o /mockserver \
    ./cmd/mockserver

FROM alpine:3.19

RUN apk --no-cache add ca-certificates

WORKDIR /app
COPY --from=builder /mockserver /app/mockserver

# PORT and SERVICE_NAME are set by docker-compose
EXPOSE 8081 8082 8083

ENTRYPOINT ["/app/mockserver"]
