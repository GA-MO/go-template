# 0008. golangci-lint v2 with depguard, tools pinned in tools/go.mod

Status: accepted, 2026-12-10

## Decision

- `.golangci.yml` (v2 format) runs the standard set plus depguard, errorlint, gocritic, revive (defaults minus the doc-comment rules, since the code has no comments), bodyclose, noctx, sloglint, misspell, unconvert, usestdlibvars and nolintlint. gofumpt and goimports format.
- depguard rule `huma-stays-in-http` denies `github.com/danielgtaylor/huma` everywhere except `internal/http`. Rule `features-do-not-import-http` stops features importing `internal/http`.
- golangci-lint, sqlc, goose and govulncheck are `tool` directives in `tools/go.mod` and run with `go tool -modfile=tools/go.mod <name>`.

## Proof that the layer rule fires

`make layers` writes a probe file into `internal/note` that imports and uses Huma, runs the same lint as `make lint`, and passes only if the output names the `huma-stays-in-http` rule. A trap deletes the probe on exit, Ctrl-C or kill. It runs in `make check`, so a config change that silently disables the rule fails the build. Checked on 2026-12-10 with two broken configs, each making `make layers` print "depguard did not block huma in internal/note" and exit 2: the rule's `pkg` changed to `github.com/danielgtaylor/humaX`, and `depguard` removed from `linters.enable`. Lint output when a feature imports Huma:

```
internal/note/bad_import.go:3:8: import 'github.com/danielgtaylor/huma/v2' is not allowed from list 'huma-stays-in-http': Huma belongs in internal/http only. Keep this package framework-free: return plain types and errors here (for example note.ErrNotFound), then add the route and map errors to huma.ErrorXXX in internal/http. See .claude/skills/add-feature/SKILL.md. (depguard)
```

## Why tools in their own module

- One `go.mod` line per tool, checksummed in `tools/go.sum`, same version on every machine. No `brew install`, no curl script.
- golangci-lint is compiled with the project's own Go toolchain, so it understands Go 1.27 syntax.
- A separate module keeps tool dependencies (golangci-lint alone pulls hundreds of modules) out of the app's `go.mod`, `go mod verify` and govulncheck scope.

## Measured

- First `go tool` build of all four tools: 44 s. Cached afterwards.
- `make lint` on both modules: 12.7 s cold, about 4 s for the app module when cached.
