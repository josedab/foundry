.PHONY: build test lint run dev clean docker docker-up docker-down tidy check

BINARY := foundry
MODULE := github.com/foundry-ai/foundry

build:
	go build -o bin/$(BINARY) ./cmd/foundry

test:
	go test ./... -v -race

lint:
	go vet ./...

run: build
	./bin/$(BINARY)

dev: build
	./bin/$(BINARY) --dev

clean:
	rm -rf bin/ foundry.db

docker:
	docker build -t foundry:latest .

docker-up:
	docker compose up -d

docker-down:
	docker compose down

tidy:
	go mod tidy

check: lint test build
	@echo "All checks passed"
