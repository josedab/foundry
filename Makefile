.PHONY: build test lint clean run dev docker-build docker-up docker-down fmt test-one \
       check install-hooks docker-logs docker-restart verify-deps release seed test-integration help docs setup docker-dev lint-install doctor bench test-verbose api-docs changelog \
       test-pkg coverage-summary lint-fix test-watch api-check

BINARY_NAME=foundry
VERSION?=0.1.0
GO=go
GOFLAGS=-trimpath -ldflags "-s -w -X main.version=$(VERSION)"

help: ## Show this help message
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2}'

build: ## Build the foundry binary into bin/
	$(GO) build $(GOFLAGS) -o bin/$(BINARY_NAME) ./cmd/foundry

test: ## Run all tests with race detection (-race flag enabled)
	$(GO) test -race -count=1 ./...

bench: ## Run all benchmarks
	$(GO) test -bench=. -benchmem ./...

test-verbose: ## Run all tests with verbose output (includes race detection)
	$(GO) test -race -count=1 -v ./...

test-coverage: ## Run tests with coverage report (HTML output)
	$(GO) test -race -coverprofile=coverage.out ./...
	$(GO) tool cover -html=coverage.out -o coverage.html

coverage-summary: ## Run tests with coverage and print summary to terminal
	$(GO) test -race -coverprofile=coverage.out ./...
	$(GO) tool cover -func=coverage.out | tail -1

lint-install: ## Install golangci-lint if not already installed
	@which golangci-lint > /dev/null 2>&1 || (echo "Installing golangci-lint..." && go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest)
	@echo "golangci-lint is installed"

lint: lint-install ## Run golangci-lint
	golangci-lint run ./...

lint-fix: lint-install ## Auto-fix lint issues where possible
	golangci-lint run --fix ./...

fmt: ## Format code with gofmt and goimports
	@which goimports > /dev/null 2>&1 || (echo "Installing goimports..." && go install golang.org/x/tools/cmd/goimports@latest)
	gofmt -w -s .
	goimports -w .

clean: ## Remove build artifacts, coverage files, and dev database
	rm -rf bin/ foundry sdk coverage.out coverage.html coverage_analysis.out foundry.db
	rm -f *.test

test-one: ## Run a single test (usage: make test-one RUN=TestName PKG=./path)
	$(GO) test -race -count=1 -run $(RUN) $(PKG)

test-pkg: ## Run all tests in a single package (usage: make test-pkg PKG=./internal/api)
	$(GO) test -race -count=1 $(PKG)

run: build ## Build and run the foundry server
	@if [ -f .env ]; then set -a; . ./.env; set +a; fi; ./bin/$(BINARY_NAME)

dev: ## Run with hot-reload via air (installs air if missing)
	@which $(shell go env GOPATH)/bin/air > /dev/null 2>&1 || (echo "Installing air..." && go install github.com/air-verse/air@latest)
	@if [ -f .env ]; then set -a; . ./.env; set +a; fi; $(shell go env GOPATH)/bin/air

docker-build: ## Build the Docker image
	docker build -t foundry:$(VERSION) .

docker-up: ## Start all services via docker compose
	docker compose up -d

docker-down: ## Stop all services and remove volumes
	docker compose down -v

check: fmt lint test ## Run fmt, lint, and test in sequence

install-hooks: ## Install git pre-commit hook (runs fmt + lint)
	@mkdir -p .git/hooks
	@printf '#!/bin/sh\nmake fmt && make lint\n' > .git/hooks/pre-commit
	@chmod +x .git/hooks/pre-commit
	@echo "pre-commit hook installed"

docker-logs: ## Tail docker compose logs
	docker compose logs -f

docker-restart: ## Restart all docker compose services
	docker compose down -v && docker compose up -d

docker-dev: ## Start dev environment with docker-compose + hot-reload (no local Go needed)
	docker compose up -d postgres
	@echo "Waiting for PostgreSQL to be healthy..."
	@for i in $$(seq 1 30); do \
		docker compose exec -T postgres pg_isready -U foundry > /dev/null 2>&1 && break; \
		sleep 1; \
	done
	FOUNDRY_DATABASE_URL="postgres://foundry:foundry@localhost:5432/foundry?sslmode=disable" $(MAKE) dev

verify-deps: ## Verify and tidy Go module dependencies
	$(GO) mod verify
	$(GO) mod tidy -diff

release: ## Create a release with goreleaser
	@which goreleaser > /dev/null 2>&1 || (echo "goreleaser not found, install from https://goreleaser.com" && exit 1)
	goreleaser release --clean

changelog: ## Generate CHANGELOG.md from conventional commits (requires git-cliff)
	@which git-cliff > /dev/null 2>&1 || (echo "git-cliff not found, install from https://git-cliff.org" && exit 1)
	git-cliff -o CHANGELOG.md
	@echo "CHANGELOG.md updated"

seed: ## Seed example workflows into a running server (requires jq)
	@command -v jq >/dev/null 2>&1 || { echo "Error: jq is required for seeding. Install it: brew install jq (macOS) or apt-get install jq (Linux)"; exit 1; }
	@echo "Seeding Foundry with example workflows..."
	@for f in examples/*.yaml; do \
		echo "  → Deploying $$f"; \
		curl -s -X POST http://localhost:8080/api/v1/workflows \
			-H "Content-Type: application/json" \
			-d "$$(jq -n --arg def "$$(cat "$$f")" '{definition: $$def}')" \
			| jq -r '"    ID: \(.id // "?")  Name: \(.name // "?")"' 2>/dev/null || echo "    (failed)"; \
	done
	@echo "Seed complete."

test-integration: ## Run integration tests against PostgreSQL (starts via docker)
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

docs: ## Build the documentation website
	cd website && npm run build

api-docs: ## Generate API reference docs from Go source using gomarkdoc
	@which gomarkdoc > /dev/null 2>&1 || (echo "Installing gomarkdoc..." && go install github.com/princjef/gomarkdoc/cmd/gomarkdoc@latest)
	@mkdir -p docs/api
	gomarkdoc --output docs/api/pkg.md ./pkg/...
	gomarkdoc --output docs/api/internal.md ./internal/...
	@echo "API docs generated in docs/api/"

doctor: ## Check development environment prerequisites
	@echo "Checking development prerequisites..."
	@echo ""
	@printf "  Go 1.25+:          "; \
		if command -v go >/dev/null 2>&1; then \
			ver=$$(go version | grep -oE 'go[0-9]+\.[0-9]+' | sed 's/go//'); \
			echo "✓ ($$(go version))"; \
		else echo "✗ not found (install from https://go.dev/dl/)"; fi
	@printf "  CGO enabled:       "; \
		if [ "$$(go env CGO_ENABLED 2>/dev/null)" = "1" ]; then \
			echo "✓"; \
		else echo "✗ (CGO_ENABLED=0; SQLite requires CGO)"; fi
	@printf "  golangci-lint:     "; \
		if command -v golangci-lint >/dev/null 2>&1; then \
			echo "✓ ($$(golangci-lint --version 2>&1 | head -1))"; \
		else echo "✗ not found (run: make lint-install)"; fi
	@printf "  goimports:         "; \
		if command -v goimports >/dev/null 2>&1; then \
			echo "✓"; \
		else echo "- not found (make fmt will install it automatically)"; fi
	@printf "  air (hot-reload):  "; \
		if command -v air >/dev/null 2>&1 || [ -f "$$(go env GOPATH)/bin/air" ]; then \
			echo "✓"; \
		else echo "- not found (optional; make dev will install it)"; fi
	@printf "  Docker:            "; \
		if command -v docker >/dev/null 2>&1; then \
			echo "✓ ($$(docker --version 2>&1 | head -1))"; \
		else echo "- not found (optional; needed for docker-dev and integration tests)"; fi
	@printf "  Docker Compose:    "; \
		if docker compose version >/dev/null 2>&1; then \
			echo "✓ ($$(docker compose version 2>&1))"; \
		elif command -v docker-compose >/dev/null 2>&1; then \
			echo "✓ ($$(docker-compose --version 2>&1))"; \
		else echo "- not found (optional; needed for docker-dev)"; fi
	@echo ""
	@echo "Done."

.DEFAULT_GOAL := build

setup: ## One-command project bootstrap (env + hooks + build)
	@if [ ! -f .env ]; then cp .env.example .env && echo ".env created from .env.example"; else echo ".env already exists"; fi
	@$(MAKE) install-hooks
	@$(MAKE) build
	@echo "Setup complete! Run 'make run' or 'make dev' to start the server."

test-watch: ## Watch .go files and re-run tests on change (installs watchexec if missing)
	@command -v watchexec >/dev/null 2>&1 || { echo "watchexec not found. Install: brew install watchexec (macOS) or cargo install watchexec-cli"; exit 1; }
	watchexec -e go -- $(GO) test -race -count=1 ./...

api-check: ## Check public SDK API for backwards-incompatible changes
	@which gorelease > /dev/null 2>&1 || (echo "Installing gorelease..." && go install golang.org/x/exp/cmd/gorelease@latest)
	gorelease
