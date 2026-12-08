# 001 — Configuration from environment variables

## Decision

- All settings come from environment variables, read once at startup by `config.Load(getenv)` into a `Config`
  struct that is passed explicitly to whoever needs it.
- No dotenv library. For local runs the Makefile does `-include .env` + `export`, so `make run` sees `.env`.
  In Docker, Compose passes the variables.
- `Load` takes `getenv func(string) string` instead of calling `os.Getenv`, so tests pass a map and never touch
  the real environment.
- Validation collects **every** problem and returns them together with `errors.Join`, so one failed start shows
  everything to fix.
- Requirements are conditional: `ANTHROPIC_API_KEY`, `ANTHROPIC_MODEL`, positive prices and a positive budget are
  required only when `EXTRACTOR=anthropic`. The default `EXTRACTOR=fake` runs with just `DATABASE_URL`.
- Error messages never include the API key value.
- `SHUTDOWN_TIMEOUT` (Go duration, default `10s`) was added beyond the spec's variable list.
- Two short transport timeouts stay as named constants, not config: the HTTP `ReadHeaderTimeout` (5s) and the
  `/readyz` ping timeout (2s). They are protocol safeguards, not product limits.

## Trade-offs

- No dependency and fully testable, but `.env` is only honoured through `make`; `go run ./cmd/api` directly needs
  the variables exported in the shell.
- Make reads `.env` literally, so values must not be quoted.
- Failing at startup on bad config means a typo stops the service instead of silently using a default.
