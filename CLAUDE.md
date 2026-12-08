# CLAUDE.md

Rules for AI coding agents in this repository. Read this and `SPEC.md` before planning any change.

## Project

Bidbox: a Go service that extracts structured data from construction bid invites with an LLM, stores it in
PostgreSQL, and exposes it via a REST API with a human review queue. Portfolio project; all data is synthetic.
The full specification and phase plan are in `SPEC.md`. Work on **one phase at a time**.

## About the developer

I'm an experienced TypeScript/React engineer who is learning Go through this project. I must be able to explain
every line in an interview. So:

- Write **idiomatic, simple Go**. Prefer the standard library. No clever abstractions, no generics unless they
  clearly remove duplication.
- In every change summary, add a short **"Go notes"** section explaining any idiom I may not know
  (error wrapping, `context` usage, interfaces, goroutine/channel patterns, `defer`, pgx transactions).
- For database work (migrations, queries, the job queue) and the worker, **propose the design first and wait** —
  I want to write or walk through these parts with you, not receive them finished.

## Commands

| Command | When |
| --- | --- |
| `make lint` | After every change (`go vet` + `golangci-lint`) |
| `make test` | After every change (unit tests, fake extractor, no network) |
| `make test-integration` | Any change touching `internal/store`, migrations, the worker or API flows (PostgreSQL via testcontainers; needs Docker) |
| `make sqlc` | After editing SQL in `internal/store/queries/`; commit the generated code |
| `make migrate-up` / `make migrate-down` | Apply / roll back migrations locally |
| `make eval` | After changing the prompt, schema or validation in `internal/extract` |
| `make run` | Local server + worker |

## Workflow

1. **Plan first.** List files to touch, the approach, and which checks prove it works. Wait for approval on
   anything beyond a small fix.
2. **Small diffs**, one concern each. No unrelated refactors or reformatting.
3. **Tests with every change.** Table-driven tests where cases vary. Use the fake extractor; never call the real
   LLM API from tests.
4. **Verify before saying done.** Run the matching commands above and report what ran and the result.
   Never claim a check passed without running it.
5. Non-obvious decisions get a short record in `docs/decisions/NNN-title.md` (decision + trade-offs).
6. **Stop and ask** if the spec is ambiguous, a dependency is needed, or a test fails for an unclear reason.

## Go conventions

- Errors: wrap with context, `fmt.Errorf("load bid %s: %w", id, err)`; check with `errors.Is` / `errors.As`.
  Define sentinel or typed domain errors in the package that owns them. Never ignore an error; never `panic` in
  request paths.
- `context.Context` is the first parameter of anything that does I/O, and it is passed down, not stored in structs.
- Accept interfaces, return structs. Define interfaces where they are **consumed** (e.g. the worker defines what it
  needs from the store), and keep them small.
- Dependencies are passed explicitly through constructors (`NewServer(cfg, store, extractor, logger)`).
  No global state, no `init()` side effects.
- Logging with `log/slog`, structured key-value pairs; include `request_id` / `bid_id` / `job_id`. Never log
  document bodies, API keys or full model responses at info level.
- Every goroutine has a clear owner and a way to stop (context cancellation + `WaitGroup`).
- `gofmt`/`goimports` formatting; exported identifiers have doc comments.

## Architecture rules

- Package dependencies: `httpapi`, `worker` → `bids` → `store`, `extract`, `budget`. Lower packages never import
  higher ones.
- Status transitions are enforced only in `internal/bids`. Handlers and the worker call it; they don't set statuses
  directly.
- Handlers stay thin: decode → validate → call domain → encode. Error responses use the shared helper and the
  `{ "error": { "code", "message" } }` shape. Never return raw database or model errors to clients.
- Model name, prices, budget and limits come from config. Nothing is hardcoded.

## Database rules

- Schema changes only via **new** goose migrations; never edit a migration that is already committed to `main`.
  Every migration has a working `down`.
- Use constraints (`NOT NULL`, `CHECK`, foreign keys) so the database protects invariants too.
- Large data changes: batch them, avoid long locks, create indexes `CONCURRENTLY` (in a migration without a
  transaction).
- All SQL lives in `internal/store/queries/` and goes through sqlc. No string-built SQL.
- Multi-step writes (create bid + job, apply extraction) run in one transaction via `WithTx`.

## LLM rules

- All model output is untrusted: validate against the schema and in Go before storing.
- Every model call writes an `extractions` row (tokens, cost, duration, error), including failed calls.
- Respect the daily budget and per-call timeout. Follow the "model is wrong" plan in `SPEC.md` exactly.
- Prompt or schema changes require `make eval` and an updated results table in README.

## Never

- Add a dependency without asking.
- Skip, disable or weaken a test to make it pass.
- Call the real LLM API from tests or CI.
- Commit `.env`, API keys or real company/person data. Fixtures are synthetic.
- Push to `main` directly; work on a branch and open a PR.
