# Bidbox — Specification

Bidbox is a small Go service that ingests construction **bid invites** (the text of an invitation to bid sent by a
general contractor), uses an LLM to extract structured data from them, stores the result in PostgreSQL and exposes it
through a REST API. Extractions the model is unsure about go to a human review queue.

It is a portfolio project. All documents are **synthetic**; no real companies, people or projects.

Implement it **one phase at a time**. Each phase ends with its acceptance criteria met, all checks green, and a
commit. Do not start the next phase until the current one is reviewed.

---

## Goals

- Idiomatic, production-style Go: clear package boundaries, wrapped errors, `context` everywhere, tests.
- PostgreSQL used properly: constraints, indexes for real queries, safe migrations, a job queue in the database.
- An LLM feature built responsibly: schema-validated output, a fallback when the model is wrong, cost tracking and a
  budget, and a reproducible eval suite.
- One-command local setup (`docker compose up`) and CI on every push.

## Non-goals

- Authentication and multi-tenancy (single local user).
- PDF parsing or file uploads: input is plain text.
- Production hosting.

---

## Tech stack

| Area | Choice |
| --- | --- |
| Language | Go (latest stable), modules |
| HTTP | standard library `net/http` with Go 1.22+ method/path patterns; no web framework |
| Database | PostgreSQL 16, driver `github.com/jackc/pgx/v5` (`pgxpool`) |
| Queries | `sqlc` generating typed Go from SQL in `internal/store/queries/` |
| Migrations | `goose`, SQL files in `migrations/` |
| LLM | Anthropic Go SDK (`github.com/anthropics/anthropic-sdk-go`) behind an `Extractor` interface |
| Logging | `log/slog` (JSON in Docker, text locally) |
| Tests | `testing`, `net/http/httptest`, `testcontainers-go` for PostgreSQL |
| Lint | `go vet`, `golangci-lint` |
| Packaging | multi-stage Dockerfile, `docker-compose.yml` |
| CI | GitHub Actions |
| UI (optional, phase 6) | React + TypeScript (Vite), in `web/` |

Verify current versions of every library before adding it. Ask before adding any dependency not listed here.

---

## Project layout

```text
bidbox/
  cmd/
    api/main.go            # HTTP server + worker
    eval/main.go           # eval runner
  internal/
    config/                # env -> Config struct, validated at startup
    httpapi/               # router, handlers, middleware, error responses
    store/                 # sqlc output, queries/, transaction helpers
    extract/               # Extractor interface, anthropic.go, fake.go, schema, validation
    bids/                  # domain logic: statuses, transitions, review rules
    worker/                # job polling and processing
    budget/                # daily LLM spend tracking
  migrations/
  testdata/bids/           # NN-name.txt + NN-name.expected.json
  docs/decisions/          # short ADRs: decision + trade-offs
  web/                     # optional UI (phase 6)
  Makefile
  Dockerfile
  docker-compose.yml
  .env.example
  CLAUDE.md
  SPEC.md
  README.md
```

Dependency direction: `httpapi` and `worker` → `bids` → `store` / `extract` / `budget`. `store` and `extract` never
import `httpapi`.

---

## Domain model

### Bid statuses

```text
new ──► extracting ──► extracted
              │   └──► needs_review ──(PATCH + approve)──► extracted
              └──► failed ──(retry)──► new
```

- `new`: created, extraction job queued.
- `extracting`: a worker holds the job.
- `extracted`: all required fields present and valid, or approved by a human.
- `needs_review`: the model returned something, but a required field is missing, invalid or low-confidence.
- `failed`: the model call or validation failed after retries. Stores the reason.

Transitions live in `internal/bids` and are enforced there, not in handlers.

### Extracted fields

| Field | Required | Notes |
| --- | --- | --- |
| `project_name` | yes | |
| `general_contractor` | yes | company inviting the bid |
| `bid_due_at` | yes | timestamp with time zone; reject dates in the past relative to the document date if one is given |
| `project_location` | no | city/state free text |
| `contacts[]` | no | `name`, `role`, `email`, `phone`; validate email format |
| `scope_items[]` | no | `trade` (enum: `hvac`, `plumbing`, `piping`, `sheet_metal`, `electrical`, `fire_protection`, `other`) + `description` |
| `confidence` | yes | model's self-reported `high` / `medium` / `low` per required field |

---

## Phases

### Phase 1 — Skeleton

- Go module, layout above, `cmd/api/main.go`.
- `internal/config`: read env (`DATABASE_URL`, `HTTP_ADDR`, `LOG_FORMAT`, `ANTHROPIC_API_KEY`, `ANTHROPIC_MODEL`,
  `EXTRACTOR` = `anthropic|fake`, `LLM_INPUT_PRICE_PER_MTOK`, `LLM_OUTPUT_PRICE_PER_MTOK`, `LLM_DAILY_BUDGET_USD`,
  `MAX_DOCUMENT_BYTES`, `WORKER_CONCURRENCY`). Fail fast with a clear message on invalid config.
  Model name and prices come from config; nothing is hardcoded.
- `GET /healthz` (process up) and `GET /readyz` (database reachable).
- Middleware: request ID, structured access log, panic recovery.
- Graceful shutdown on `SIGINT`/`SIGTERM` with a timeout.
- `Makefile`: `run`, `test`, `test-integration`, `lint`, `migrate-up`, `migrate-down`, `sqlc`, `eval`.
- `.env.example`, `.gitignore` (excludes `.env`).

**Done when:** `make run` serves `/healthz`; `make lint` and `make test` pass; shutdown logs a clean exit.

### Phase 2 — Database

Migrations (one concern per file):

1. `bids`: `id uuid pk`, `status text` with a `CHECK` on allowed values, `project_name`, `general_contractor`,
   `bid_due_at timestamptz`, `project_location`, `failure_reason`, `created_at`, `updated_at`.
2. `bid_documents`: `bid_id` fk, `body text`, `byte_size int`, `created_at`.
3. `contacts` and `scope_items`: fk to `bids` with `ON DELETE CASCADE`; `trade` with a `CHECK`.
4. `extractions`: `bid_id`, `model`, `raw_response jsonb`, `input_tokens`, `output_tokens`, `cost_usd numeric(10,6)`,
   `duration_ms`, `error`, `created_at`.
5. `jobs`: `id`, `bid_id`, `kind`, `status` (`queued|running|done|failed`), `attempts`, `run_after timestamptz`,
   `locked_at`, `last_error`, `created_at`. Index supporting "next runnable job".
6. Indexes for the list endpoint: filter by `status`, order/filter by `bid_due_at`, cursor on `(created_at, id)`.
7. **Live-data migration example:** add `general_contractor_normalized text` (lowercase, trimmed, suffixes like
   "Inc", "LLC" removed), backfill **in batches** without one long transaction, then add the index
   `CONCURRENTLY`. Document the approach and why it avoids long locks in `docs/decisions/`.

- `sqlc` queries for everything phases 3–4 need; a `WithTx(ctx, fn)` helper.
- A seed command or SQL that inserts ~1,000 synthetic bids so query plans are realistic.
- `docs/queries.md`: `EXPLAIN ANALYZE` of the list query before and after its index.

**Done when:** `make migrate-up` and `make migrate-down` both work from scratch; integration tests for the store run
against PostgreSQL in testcontainers.

### Phase 3 — REST API

| Method and route | Purpose |
| --- | --- |
| `POST /bids` | body `{ "document": "..." }`; creates a bid (`new`) and a job in **one transaction**; 201 |
| `GET /bids` | filters `status`, `due_before`, `due_after`, `gc`; cursor pagination `cursor`, `limit` (max 100) |
| `GET /bids/{id}` | bid with contacts, scope items and extraction history |
| `PATCH /bids/{id}` | human correction of extracted fields; allowed in `needs_review` and `extracted` |
| `POST /bids/{id}/approve` | `needs_review` → `extracted`; 409 if required fields are still missing |
| `POST /bids/{id}/retry` | `failed` → `new`, queues a new job |

- JSON in and out; reject unknown fields (`DisallowUnknownFields`); enforce `MAX_DOCUMENT_BYTES` (413).
- Error body: `{ "error": { "code": "UPPER_SNAKE_CASE", "message": "..." } }`. Map domain errors with
  `errors.Is/As`; never return raw database errors. Invalid transitions → 409.
- Handler tests with `httptest`; integration tests for create → get → list.

**Done when:** all routes covered by tests; `curl` examples in README work against `docker compose up`.

### Phase 4 — LLM extraction and worker

**Extractor**

```go
type Extractor interface {
    Extract(ctx context.Context, document string) (Result, Usage, error)
}
```

- `anthropic.go`: uses tool use with a JSON schema matching the extracted fields, so the model must return
  structured input to a single tool. Model name from config. Per-call timeout via `context`.
- `fake.go`: deterministic results keyed by test fixtures; used in all unit tests and in CI. CI never calls a real API.
- `Usage` carries input/output tokens; cost = tokens × configured price.

**Validation and the "model is wrong" plan**

1. Response is not valid against the schema → one retry with the validation error appended to the prompt.
   Still invalid → bid `failed` with reason `INVALID_MODEL_OUTPUT`.
2. Valid but a required field is missing, fails Go-side validation (bad date, bad email, unknown trade), or has
   `low` confidence → `needs_review`. Store what was extracted.
3. Everything valid and confident → `extracted`.
4. Every call, successful or not, writes a row to `extractions` (raw response, tokens, cost, duration, error).

**Budget**

- `internal/budget` sums `cost_usd` for the current UTC day. If `LLM_DAILY_BUDGET_USD` would be exceeded, the job is
  rescheduled (`run_after` = next day) and the bid stays `new`. Log it; do not fail the bid.

**Worker**

- `WORKER_CONCURRENCY` goroutines poll `jobs` with
  `SELECT ... FOR UPDATE SKIP LOCKED LIMIT 1` inside a transaction, mark `running`, process, mark `done`/`failed`.
- Transient errors (timeouts, 429, 5xx) → retry with exponential backoff via `run_after`, max 3 attempts.
- Jobs stuck in `running` longer than a timeout are returned to `queued` (crash recovery).
- Worker stops cleanly on shutdown: in-flight jobs finish or are released.

**Done when:** unit tests cover every branch of the validation plan with the fake extractor; an integration test
runs two workers on the same queue and proves no job is processed twice; budget exhaustion is tested.

### Phase 5 — Evals

- `testdata/bids/`: 15–20 synthetic bid invites of varying messiness: plain email, forwarded thread with quoted
  history, table-like text, missing due date, two dates in one document, multiple GCs mentioned, truncated text.
  Each has `NN-name.expected.json` with the correct fields.
- `cmd/eval`: runs the configured extractor over every fixture and prints:
  - per-field accuracy (exact match for dates/emails, normalized match for names, set match for trades);
  - outcome counts: `extracted` / `needs_review` / `failed`;
  - total cost and p50/p95 latency.
- Also writes `evals/results.json` for comparison between prompt versions.
- README section "Evals": the latest results table, the main failure modes found, and what was changed to fix them.

**Done when:** `make eval` runs against the real API with a key and against `fake` without one.

### Phase 6 — Review UI (optional)

- `web/`: React + TypeScript (Vite), talks to the API.
- Bids table: filters by status and due date, cursor pagination, status badges.
- Review screen: document text on the left, editable extracted fields on the right, "Approve" button; shows the
  extraction history with cost per attempt.
- Loading, empty and error states on every view.

**Done when:** a reviewer can take a `needs_review` bid to `extracted` without using `curl`.

### Phase 7 — Delivery

- Multi-stage `Dockerfile` (build in `golang`, run in a minimal image as non-root).
- `docker-compose.yml`: PostgreSQL, migrations, API (+ worker); `EXTRACTOR=fake` by default so it runs without a key.
- GitHub Actions on push and PR: `go vet`, `golangci-lint`, `go test -race ./...` with PostgreSQL, Docker build.
- README: what it is, architecture diagram (Mermaid), one-command quick start, API examples, evals results,
  links to `docs/decisions/`.

**Done when:** a fresh clone runs with `docker compose up` and CI is green.

---

## Definition of done (every phase)

- `make lint` and `make test` pass; integration tests pass when the phase touches the database.
- New behaviour has tests; no test was skipped or weakened.
- No secrets committed; `.env.example` updated for new config.
- A decision record in `docs/decisions/` for any non-obvious choice.
- README updated if setup or usage changed.
