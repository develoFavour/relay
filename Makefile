.PHONY: up down dev build test test-race fmt vet check clean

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

fmt:
	gofmt -w .

vet:
	go vet ./...

# What CI runs.
check: fmt vet test-race

clean:
	rm -rf bin
