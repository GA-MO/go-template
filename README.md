# go-template

Starter for Go HTTP APIs: client projects and AI backends. Copy it, rename the module, and you have CRUD with Postgres, a streaming AI chat endpoint, an OpenAPI file for the frontend, and one command that checks everything.

- Go 1.27 · Huma v2 on `net/http` · pgx v5 + sqlc + goose · Postgres 18 · `log/slog`
- OpenAI-compatible chat (OpenRouter by default) with a tool registry, streamed in the AI SDK UI message stream protocol so `useChat` from `@ai-sdk/react` works with no adapter
- Real Postgres in tests and dev without Docker
- Lint rule that keeps the web framework out of feature code
- Every choice explained in [`docs/decisions`](docs/decisions/README.md). For AI agents: [`AGENTS.md`](AGENTS.md).

## Requirements

- Go 1.24 or newer on the PATH. The `toolchain` line in `go.mod` downloads Go 1.27.5 automatically.
- [Bun](https://bun.sh) 1.4 or newer, for `make contract` only: it runs the real AI SDK against `POST /chat`. The API itself does not need it.
- Internet on the first run (Go modules, tool builds, Postgres binaries, the AI SDK for `make contract`). Nothing else: no Docker, no Postgres install.

## Start a new project

```sh
git clone git@github.com:GA-MO/go-template.git my-api
cd my-api
rm -rf .git && git init
NEW=github.com/GA-MO/my-api
go mod edit -module $NEW
grep -rl github.com/GA-MO/go-template --include='*.go' --include='*.yml' --include='*.md' . \
  | xargs sed -i '' "s#github.com/GA-MO/go-template#$NEW#g"
make check
```

On Linux use `sed -i` without `''`. Then rename the API title in `internal/http/api.go` (`huma.DefaultConfig("go-template API", ...)`), run `make openapi`, and replace the `note` example with your first feature (`.claude/skills/add-feature/SKILL.md`). Keep `note` until your own feature has tests: it is the reference for every pattern.

Before you write code, fill in the Goals and the Users and success sections of [`docs/design.md`](docs/design.md).

## Run it

```sh
make dev
```

`make dev` starts an embedded Postgres (data in `.data/postgres`) and, when `AI_API_KEY` is empty, a fake AI model that streams a scripted answer at no cost. Set `DATABASE_URL` or `AI_API_KEY` to use real ones. API docs: http://localhost:8080/docs (development only). With `API_TOKENS` unset, `make dev` lets `POST /chat` through without a token and logs a warning; set it to try the production behaviour.

```sh
curl -s localhost:8080/notes -H 'content-type: application/json' -d '{"title":"Groceries","body":"milk"}'
curl -s 'localhost:8080/notes?limit=20'
curl -N localhost:8080/chat -H 'content-type: application/json' -d '{"messages":[{"id":"m1","role":"user","parts":[{"type":"text","text":"find milk"}]}]}'
```

Bad input returns RFC 9457 problem details:

```json
{"title":"Unprocessable Entity","status":422,"detail":"validation failed","errors":[{"message":"title must contain at least one visible character","location":"body.title","value":"   "}]}
```

## Commands

| Command | Does |
|---|---|
| `make dev` | Run the API with embedded Postgres and the fake AI model |
| `make build` | Build `bin/api` |
| `make test` | All tests with the race detector, against real Postgres |
| `make lint` | golangci-lint on the app and `tools/` |
| `make check` | verify + lint + layer proof + spec and sqlc drift + test + AI SDK contract + govulncheck. Run before every push. |
| `make contract` | Check `POST /chat` against the AI SDK pinned in `tools/uistream`: the recorded fixtures still match it, and its `Chat` (what `useChat` wraps) reads two turns from the server |
| `make fixtures` | Re-record `internal/http/testdata/aisdk` from the pinned AI SDK after bumping it |
| `make check:latest` | Compare every dependency with what is published and rewrite the table below |
| `make openapi` | Regenerate `api/openapi.yaml` after changing routes |
| `make sqlc` | Regenerate query code after changing `query.sql` or migrations |
| `make migration name=x` | New SQL migration |

## Environment

| Variable | Default | Notes |
|---|---|---|
| `APP_ENV` | `production` | `development` turns on `/docs` and `/openapi.json` |
| `PORT` | `8080` | |
| `DATABASE_URL` | none | Required outside `make dev` |
| `LOG_LEVEL` | `info` | |
| `AI_API_KEY` | empty | Empty makes `POST /chat` answer 503 |
| `AI_BASE_URL` | `https://openrouter.ai/api/v1` | Any OpenAI-compatible API |
| `AI_MODEL` | `anthropic/claude-haiku-5.5` | |
| `API_TOKENS` | empty | Comma-separated tokens for `Authorization: Bearer <token>`. Required in production. Generate one with `openssl rand -hex 32` |
| `CHAT_RATE_LIMIT` | `10` | `POST /chat` requests per minute per token. Over it: 429 with `Retry-After` |

## Before production

`POST /chat` needs a token from `API_TOKENS` and allows `CHAT_RATE_LIMIT` requests per minute per token. Production refuses to start without tokens. The limit lives in memory, so it holds for one instance only. Before you run two or more, move it to Redis or your gateway. Keep tokens on servers: a browser app calls its own backend, which adds the token. Why, and what the template leaves out (user login): [ADR 0011](docs/decisions/0011-api-tokens-and-rate-limit.md).

## Frontend types

```sh
npx openapi-typescript <path-to-this-repo>/api/openapi.yaml -o src/api/schema.d.ts
```

`make check` fails if `api/openapi.yaml` is older than the code, so the file in git is always the real contract.

## Versions

<!-- versions:start -->
Checked 2026-12-09 (UTC) against go.dev and proxy.golang.org. Releases younger than 7 days and retracted versions are never recommended. Go patch releases are the exception to the 7 days: they carry the standard library's security fixes.

| Package | In use | Latest | Published | Action |
|---|---|---|---|---|
| Go toolchain | go1.27.5 | go1.27.5 | 2026-12-04 | up to date |
| github.com/danielgtaylor/huma/v2 | v2.41.0 | v2.41.0 | 2026-11-17 | up to date |
| github.com/fergusstrange/embedded-postgres/v2 | v2.0.1 | v2.0.1 | 2026-10-19 | up to date |
| github.com/jackc/pgx/v5 | v5.13.0 | v5.13.0 | 2026-11-11 | up to date |
| github.com/openai/openai-go/v3 | v3.111.0 | v3.111.0 | 2026-12-01 | up to date; new major github.com/openai/openai-go/v4 (latest v4.4.0; v4.0.0 is old enough), read its migration guide first |
| github.com/pressly/goose/v3 | v3.30.2 | v3.30.2 | 2026-11-25 | up to date |
| golang.org/x/time | v0.16.0 | v0.16.0 | 2026-08-19 | up to date |
| golang.org/x/mod (tools/go.mod) | v0.43.0 | v0.44.0 | 2026-12-09 | wait: v0.44.0 is 0 days old, update after 2026-12-16 |
| github.com/golangci/golangci-lint/v2 (tools/go.mod) | v2.15.0 | v2.16.0 | 2026-12-09 | wait: v2.16.0 is 0 days old, update after 2026-12-16 |
| github.com/pressly/goose/v3 (tools/go.mod) | v3.30.2 | v3.30.2 | 2026-11-25 | up to date |
| github.com/sqlc-dev/sqlc (tools/go.mod) | v1.31.1 | v1.31.1 | 2026-04-22 | up to date |
| golang.org/x/vuln (tools/go.mod) | v1.10.0 | v1.10.0 | 2026-11-17 | up to date |
<!-- versions:end -->

## Bump dependencies

1. Run `make check:latest`. It prints the table and rewrites the one above. Versions published less than 7 days ago are held back ([ADR 0009](docs/decisions/0009-supply-chain.md)).
2. For each row that says `update to`:
   - App modules: `go get <module>@<version>`, then `go mod tidy`.
   - Tools: `cd tools && go get -tool <module>/<cmd path>@<version> && go mod tidy`.
   - Go: `go mod edit -toolchain=go1.27.x`, and the same in `tools/go.mod`.
   - Postgres in dev and tests follows `embedded-postgres/v2`; bumping it bumps Postgres. A new Postgres major cannot open old dev data: delete `.data/postgres` after that bump.
3. Read the changelog of anything that moved a minor or major version. A row that says `new major` needs its migration guide.
4. The AI SDK in `tools/uistream/package.json` (`ai`, `@ai-sdk/provider`, `zod`) follows the bun template, not this table: bump it to the version the bun template uses, run `cd tools/uistream && bun install`, then `make fixtures` and review the diff in `internal/http/testdata/aisdk`. A changed chunk means `internal/http/chat.go` must change too ([ADR 0012](docs/decisions/0012-ai-sdk-ui-message-stream.md)).
5. Run `make sqlc openapi`, then `make check`.
6. Run `make check:latest` again so the table records the new versions, and commit.
