.PHONY: build test lint clean run dev docker-build docker-up docker-down fmt test-one \
       check install-hooks docker-logs docker-restart verify-deps release seed test-integration

BINARY_NAME=foundry
VERSION?=0.1.0
GO=go
GOFLAGS=-trimpath -ldflags "-s -w -X main.version=$(VERSION)"

build:
	$(GO) build $(GOFLAGS) -o bin/$(BINARY_NAME) ./cmd/foundry

test:
	$(GO) test -race -count=1 ./...

test-coverage:
	$(GO) test -race -coverprofile=coverage.out ./...
	$(GO) tool cover -html=coverage.out -o coverage.html

lint:
	golangci-lint run ./...

fmt:
	gofmt -w -s .
	goimports -w .

clean:
	rm -rf bin/ coverage.out coverage.html foundry.db

test-one:
	$(GO) test -race -count=1 -run $(RUN) $(PKG)

run: build
	./bin/$(BINARY_NAME)

dev:
	@which air > /dev/null 2>&1 || (echo "Installing air..." && go install github.com/air-verse/air@latest)
	air

docker-build:
	docker build -t foundry:$(VERSION) .

docker-up:
	docker compose up -d

docker-down:
	docker compose down -v

check: fmt lint test

install-hooks:
	@mkdir -p .git/hooks
	@printf '#!/bin/sh\nmake fmt && make lint\n' > .git/hooks/pre-commit
	@chmod +x .git/hooks/pre-commit
	@echo "pre-commit hook installed"

docker-logs:
	docker compose logs -f

docker-restart:
	docker compose down -v && docker compose up -d

verify-deps:
	$(GO) mod verify
	$(GO) mod tidy -diff

release:
	@which goreleaser > /dev/null 2>&1 || (echo "goreleaser not found, install from https://goreleaser.com" && exit 1)
	goreleaser release --clean

seed:
	@echo "Seeding Foundry with example workflows..."
	@for f in examples/*.yaml; do \
		echo "  → Deploying $$f"; \
		curl -s -X POST http://localhost:8080/api/v1/workflows \
			-H "Content-Type: application/json" \
			-d "{\"definition\": $$(cat "$$f" | python3 -c 'import sys,json; print(json.dumps(sys.stdin.read()))')}" \
			| python3 -c 'import sys,json; r=json.load(sys.stdin); print("    ID:", r.get("id","?"), " Name:", r.get("name","?"))' 2>/dev/null || echo "    (failed)"; \
	done
	@echo "Seed complete."

test-integration:
	@echo "Starting PostgreSQL via docker-compose..."
	docker compose up -d postgres
	@echo "Waiting for PostgreSQL to be healthy..."
	@for i in $$(seq 1 30); do \
		docker compose exec -T postgres pg_isready -U foundry > /dev/null 2>&1 && break; \
		sleep 1; \
	done
	FOUNDRY_DATABASE_URL="postgres://foundry:foundry@localhost:5432/foundry?sslmode=disable" \
		$(GO) test -tags integration -race -count=1 ./internal/store/... -v; \
	EXIT_CODE=$$?; \
	docker compose down -v; \
	exit $$EXIT_CODE

.DEFAULT_GOAL := build
