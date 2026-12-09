# 0001. Feature packages with one HTTP layer, not full Clean Architecture

Status: accepted, 2026-12-10

## Decision

Code lives in `internal/<feature>` (types, logic, SQL, generated queries) and `internal/http` (the only package that imports the web framework). There are no `handlers/`, `services/` and `repositories/` folders, no interface per layer, and no mocks.

## Why

The old `golang-template` split every feature across three layers with a mock for each. Its testing standard required tests for "ALL THREE LAYERS", with `testify/mock` and `sqlmock`. That costs three files and two mocks per feature, and the sqlmock tests check SQL strings rather than what the database does.

- Go's own layout guide puts server logic in `internal` and commands in `cmd`: "it's recommended to keep the Go packages implementing the server's logic in the `internal` directory" and "it's a good idea to keep all Go commands together in a `cmd` directory" ([go.dev/doc/modules/layout](https://go.dev/doc/modules/layout), "Server project").
- Go code review guidance: "Go interfaces generally belong in the package that uses values of the interface type", "Do not define interfaces on the implementor side of an API 'for mocking'" and "Do not define interfaces before they are used" ([CodeReviewComments, Interfaces](https://go.dev/wiki/CodeReviewComments#interfaces)).
- Mat Ryer tests by running the real program: "I would rather call the `run` function to execute the whole program as close to how it will run in production as possible" ([Grafana, 2024](https://grafana.com/blog/2024/02/09/how-i-write-http-services-in-go-after-13-years/)). `app.Run(ctx, getenv, stdout)` follows his `run` signature.
- Three Dots Labs, who advocate Clean Architecture in Go, say "apply Clean Architecture where it makes sense" and call the extra code "an investment in loose coupling that will pay off as the project grows" ([threedots.tech, 2020](https://threedots.tech/post/introducing-clean-architecture/)). Most projects started from this template are client APIs and AI backends of modest size, where that investment does not pay back.

What we keep from Clean Architecture is the one boundary that matters: the framework stays at the edge. depguard enforces it (ADR 0008).

## When to revisit

A feature whose domain logic outgrows its SQL (complex rules, several storage backends) can add its own inner package. Do it in that feature, not across the template.

## Measured

- `go test -race -count=1 ./...` with real Postgres: 7.0 s with compiled packages cached, 36 s on a cold build cache.
- A new feature following `.claude/skills/add-feature`: one migration, one `query.sql`, one `service.go`, one `internal/http/<feature>.go`, two test files.
