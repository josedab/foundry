# Build stage
FROM golang:1.22-alpine AS builder

RUN apk add --no-cache git gcc musl-dev

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=1 go build -o /foundry ./cmd/foundry

# Runtime stage
FROM alpine:3.19

RUN apk add --no-cache ca-certificates tzdata

COPY --from=builder /foundry /usr/local/bin/foundry

EXPOSE 8080 9090

ENTRYPOINT ["/usr/local/bin/foundry"]
