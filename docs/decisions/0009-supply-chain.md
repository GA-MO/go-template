# 0009. Supply chain checks and the 7-day hold

Status: accepted, 2026-12-10

## Decision

`make check` runs:

- `go mod verify` in both modules: downloaded code matches `go.sum`.
- `go mod tidy -diff`: `go.mod` lists exactly what the code uses.
- `govulncheck ./...`: known vulnerabilities in code the app actually calls, including the standard library of the pinned toolchain.

`make check:latest` (`tools/checklatest`) prints every direct dependency, every tool and the Go toolchain against what is published, with the check date, flags new major versions, and rewrites the same table in `README.md`.

## The 7-day hold

A version published less than 7 days ago is never recommended, and neither is a retracted one. The tool reads the `retract` directives from the newest version's `go.mod` and drops every retracted version before choosing, so a release its maintainer pulled is never suggested even after it turns 7 days old. The table says when it becomes eligible (`wait: v2.16.0 is 0 days old, update after 2026-12-16`). The week gives maintainers and scanners time to spot and pull a bad release before it reaches a new project, and a template loses nothing by waiting.

Exception: Go patch releases within the minor already in use (go1.27.4 to go1.27.5). They come from the Go team and carry security fixes that govulncheck reports against the standard library. go1.27.5 (published 2026-12-04) fixed vulnerabilities in `encoding/json`, `mime/multipart` and `net/http` ([release history](https://go.dev/doc/devel/release)); staying on go1.27.4 would leave those open. A new minor (go1.28.0) waits 7 days like everything else.

## Applied on 2026-12-10

- golangci-lint v2.16.0 was published on 2026-12-09, so the template pins v2.15.0.
- `golang.org/x/mod` (used by `checklatest`) v0.44.0 was published on 2026-12-09, so `tools/go.mod` pins v0.43.0.
- `openai-go/v4` exists, but its first release (v4.0.0, 2026-12-02) was hours short of 7 days when this template was built, and four more v4 releases followed within a week. The template stays on v3.111.0; `make check:latest` reports when v4 is eligible.
- `embedded-postgres/v2` v2.0.1 (2026-10-19) replaced v1 (ADR 0004).
- Every other dependency was at its latest version and older than 7 days.
