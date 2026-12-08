# Load settings from .env if it exists, and export them to every command below.
# Write values without quotes: make keeps quotes as part of the value.
-include .env
export

GO ?= go

.PHONY: run test test-integration lint migrate-up migrate-down sqlc eval

## run: start the API server (and, from phase 4, the worker)
run:
	$(GO) run ./cmd/api

## test: unit tests only; no network, no database
test:
	$(GO) test ./...

## test-integration: unit tests plus tests tagged "integration" (PostgreSQL via testcontainers, needs Docker)
test-integration:
	$(GO) test -tags=integration ./...

## lint: go vet + golangci-lint
lint:
	$(GO) vet ./...
	golangci-lint run ./...

migrate-up migrate-down sqlc:
	@echo "$@: available from phase 2 (goose and sqlc are not wired up yet)" && exit 1

eval:
	@echo "eval: available from phase 5" && exit 1
