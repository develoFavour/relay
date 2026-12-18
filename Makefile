.PHONY: up down dev build test test-race test-chaos bench fmt vet check clean

# Start local Postgres.
up:
	docker compose up -d db

down:
	docker compose down

# Run the engine + API with the example workflows registered.
dev: up
	go run ./cmd/relayd

build:
	go build -o bin/relayd ./cmd/relayd

test:
	go test ./...

test-race:
	go test -race ./...

# Resilience suite against the real Postgres + worker pool. Needs
# TEST_DATABASE_URL (the docker compose db by default on CI).
test-chaos:
	go test -count=1 -v -run Chaos ./internal/store/postgres

# Engine and Postgres benchmarks. The Postgres benchmarks skip when
# TEST_DATABASE_URL is unset.
bench:
	go test -run '^$$' -bench . -benchmem -benchtime=1s ./internal/engine ./internal/store/postgres

fmt:
	gofmt -w .

vet:
	go vet ./...

# What CI runs.
check: fmt vet test-race

clean:
	rm -rf bin
