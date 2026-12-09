---
name: add-feature
description: Add a new feature package with database queries and HTTP endpoints to this Go template. Use when asked to add a resource, entity, CRUD endpoints or a new domain area.
---

# Add a feature

Copy the shape of `internal/note`. The steps below use `tag` as the example name.

1. Add the table. Follow `.claude/skills/add-migration/SKILL.md`.
2. Write queries in `internal/tag/query.sql` with sqlc annotations (`-- name: CreateTag :one`). Use `@name` parameters. For search, use `strpos(lower(col), lower(@query::text)) > 0` instead of `like`, so `%` and `_` in user input stay literal.
3. Register the package in `sqlc.yaml`: copy the `note` entry, change `queries`, `package` and `out`. Keep the `uuid` and `timestamptz` overrides. Run `make sqlc`.
4. Write `internal/tag/service.go`: a `Service` over the generated `Queries`, an exported `ErrNotFound`, and `pgx.ErrNoRows` mapped to it. Normalise values here (trim titles). No Huma, no `net/http`.
5. Test the service in `internal/tag/service_test.go` with `func TestMain(m *testing.M) { pgtest.Main(m) }` and `pgtest.Pool(t)`. Each test gets its own database.
6. Add `internal/http/tags.go`: request and response structs with Huma tags (`minLength`, `maxLength`, `minimum`, `doc`, `example`), a `Resolve` method for rules tags cannot express, and a `registerTags(api, deps)` call in `register` in `api.go`. Map `tag.ErrNotFound` to `huma.Error404NotFound` with a sentence a person can act on; send every other error through `internalError`.
7. Add the service to `Deps` in `internal/http/api.go` and construct it in `internal/app/app.go`.
8. Add end-to-end cases to `internal/http/api_test.go`: the happy path and every bad input (empty, blank, too long, wrong type, NUL, unknown field, bad ID, out-of-range limit).
9. Run `make openapi` and commit `api/openapi.yaml`.
10. Run `make check`.

Done when `make check` passes and `curl` against `make dev` shows the new routes and a problem+json body for bad input.
