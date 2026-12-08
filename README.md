# Bidbox

A Go service that extracts structured data from construction bid invites with an LLM, stores it in PostgreSQL and
exposes it through a REST API with a human review queue. Portfolio project; all data is synthetic.

See [SPEC.md](SPEC.md) for the specification and phase plan.

## Status

Phase 1 (skeleton): config, health endpoints, middleware, graceful shutdown.

## Prerequisites

- Go (version in `go.mod`)
- GNU make
- [golangci-lint](https://golangci-lint.run/) v2
- Docker (for integration tests, from phase 2)

## Run locally

```sh
cp .env.example .env   # then edit as needed
make run
curl -i localhost:8080/healthz   # 200 when the process is up
curl -i localhost:8080/readyz    # 200 when PostgreSQL is reachable, 503 otherwise
```

Stop with Ctrl+C; the server finishes in-flight requests (up to `SHUTDOWN_TIMEOUT`) and logs `shutdown complete`.

## Checks

```sh
make lint   # go vet + golangci-lint
make test   # unit tests
```

## Decisions

- [001 — Configuration from environment variables](docs/decisions/001-config-from-env.md)
