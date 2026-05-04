# syntax=docker/dockerfile:1

# --- Build stage ---
# Compiles the Go binary in an Alpine container with CGO disabled
# for a fully static binary that runs on minimal runtime images.
FROM golang:1.25-alpine AS builder

RUN apk add --no-cache git

WORKDIR /app

# Cache dependency downloads separately from source changes
COPY go.mod go.sum ./
RUN go mod download

# Build a statically-linked binary with stripped debug symbols (-s -w)
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w" -o /foundry ./cmd/foundry

# --- Runtime stage ---
# Minimal Alpine image with only the compiled binary.
# ca-certificates: required for HTTPS calls to LLM providers.
# tzdata: enables timezone-aware scheduling.
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata

COPY --from=builder /foundry /usr/local/bin/foundry

# Run as non-root for security
RUN addgroup -S foundry && adduser -S foundry -G foundry
USER foundry

# 8080: HTTP/REST API, 9090: gRPC API
EXPOSE 8080 9090

HEALTHCHECK --interval=10s --timeout=3s --retries=3 \
  CMD wget -qO- http://localhost:8080/api/v1/health || exit 1

ENTRYPOINT ["foundry"]
