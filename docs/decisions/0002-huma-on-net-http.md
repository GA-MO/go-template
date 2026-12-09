# 0002. Huma v2 on net/http

Status: accepted, 2026-12-10 (owner decision, 10 Dec)

## Decision

HTTP uses Huma v2 (`github.com/danielgtaylor/huma/v2`) with the `humago` adapter on the standard library `http.ServeMux`.

## Why

- OpenAPI from code: "Described by OpenAPI 3.1 & JSON Schema" ([huma.rocks](https://huma.rocks/)). The frontend contract (ADR 0007) comes for free.
- Validation from struct tags: "Go struct tags are used to annotate inputs/output structs with information that gets turned into JSON Schema" ([Request Validation](https://huma.rocks/features/request-validation/)). The tests in `internal/http/api_test.go` show `minLength`, `maximum`, `enum`, `format: uuid` and unknown-field rejection working with no handler code.
- Errors follow RFC 9457: "Errors use RFC 9457 Problem Details for HTTP APIs with a content type like `application/problem+json`" ([Response Errors](https://huma.rocks/features/response-errors/)).
- Streaming works through `huma.StreamResponse`, which hands the handler the raw writer. `POST /chat` uses it to write the AI SDK UI message stream ([ADR 0012](0012-ai-sdk-ui-message-stream.md)). Huma's own `sse` package names every event (`event: delta`), which that protocol does not use.
- Router-agnostic: adapters for BunRouter, chi, Echo, Fiber, gin, `http.ServeMux`, gorilla/mux and httprouter ([BYOR](https://huma.rocks/features/bring-your-own-router/)). Starting on `net/http` keeps the option open.
- Huma code in the binary is small: its symbols add up to 0.26 MB of the 44 MB binary (measured with `go tool nm -size`).

Rejected: Fiber (the old template). It runs on fasthttp instead of `net/http` and has no OpenAPI generation.

## Things to know

- `/docs`, `/openapi.json` and `/schemas` are on only when `APP_ENV=development` (`newConfig` in `internal/http/api.go`). Huma serves docs publicly by default.
- A plain `error` returned from a handler becomes a 500 whose body includes the error text. Handlers send unknown errors through `internalError`, which logs the cause and returns a generic message.
- Embedding a struct that holds a `path:` field did not bind the path parameter in v2.41.0 (the update route returned 404 until `noteUpdate` declared `ID` directly). Declare path fields on the input struct itself.
- `huma.DefaultArrayNullable = false`, so generated TypeScript gets `Note[]`, not `Note[] | null`.
- The `$schema` link transformer is removed (`cfg.CreateHooks = nil`) so responses carry only their own fields.
- Defaults the template relies on: 1 MB request body limit, duplicate JSON keys rejected with 400.
