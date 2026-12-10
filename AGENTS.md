# AGENTS.md

Go 1.27 HTTP API template: Huma v2 on `net/http`, Postgres through pgx + sqlc + goose, an OpenAI-compatible chat endpoint. Read this map before editing.

## Map

| Path | Owns |
|---|---|
| `cmd/api` | Production entry point. Calls `app.Run`. |
| `cmd/dev` | `make dev`: embedded Postgres and a fake AI model when env vars are missing, then `app.Run`. |
| `cmd/openapi` | Writes `api/openapi.yaml`, or checks it with `-check`. |
| `internal/app` | `Run(ctx, getenv, stdout)`: config, database, migrations, HTTP server, graceful shutdown. |
| `internal/config` | Parses every env var once, at startup. Nothing else reads the environment. |
| `internal/http` | The only package that imports Huma. Routes, request and response shapes, error mapping. |
| `internal/<feature>` | One feature: domain types, logic, `query.sql` and the sqlc code generated from it. Example: `internal/note`. |
| `internal/chat` | AI example: streaming chat with a tool registry (`tools.go`). |
| `internal/postgres` | Pool, embedded migrations (`migrations/`), goose runner. |
| `internal/pgembed` | Embedded Postgres settings shared by tests and `make dev`. |
| `internal/pgtest` | Real Postgres for tests (embedded, no Docker). |
| `internal/aifake` | Scripted OpenAI-compatible streaming server for tests and `make dev`. |
| `api/openapi.yaml` | Generated contract for the frontend. Commit it. |
| `tools/` | Separate module that pins golangci-lint, sqlc, goose, govulncheck and `checklatest`. |
| `tools/uistream` | Bun project pinning the AI SDK the bun template uses. `make contract` runs its `Chat` against `POST /chat`; `make fixtures` records `internal/http/testdata/aisdk`. |
| `docs/design.md` | What the product is, who it is for and how it works. |
| `docs/decisions` | Why each library and pattern was chosen. Read before swapping one. |

## Rules

- Features never import Huma or `internal/http`. depguard fails the lint if they do, and `make layers` proves that rule still fires.
- Declare an interface in the package that uses it, only when it has a second implementation or crosses a feature boundary (`chat.NoteSearcher`). No mocks: tests run against real Postgres with `pgtest` and fake servers such as `aifake`.
- Validate input at the boundary (Huma tags and `Resolve` in `internal/http`, `config.Parse` for env). Inside, trust the types.
- Protect a route with `guard.protect(api, &op, perMinute)` before registering it (see `registerChat`). It enforces `API_TOKENS`, rate-limits per token, and documents both in the OpenAPI file.
- Unknown errors become a 500 through `internalError`, which logs the cause and hides it from the client. Never return a raw error from a handler: Huma would put its text in the response.
- No comments in code. Names and tests carry the meaning. Generated files and directives (`//go:build`, `//go:embed`, goose annotations) are the exception.
- JSON field names are camelCase so the generated TypeScript types read naturally.
- `POST /chat` speaks the AI SDK UI message stream (ADR 0012). Any change to its request or stream must keep `make contract` green; never hand-edit `internal/http/testdata/aisdk`.
- A change to a flow, an entity or a boundary updates `docs/design.md` in the same commit.
- Conventions for names and tests: `docs/conventions.md`.

## Commands

`make dev` · `make test` · `make lint` · `make check` (everything CI should run) · `make check:latest` · `make openapi` · `make sqlc` · `make migration name=...`

## Task skills

- Add a feature with CRUD endpoints: `.claude/skills/add-feature/SKILL.md`
- Add or change a table: `.claude/skills/add-migration/SKILL.md`
- Add a tool the AI model can call: `.claude/skills/add-ai-tool/SKILL.md`
