# 0007. Committed OpenAPI file as the frontend contract

Status: accepted, 2026-12-10

## Decision

`make openapi` writes `api/openapi.yaml` from the registered Huma routes. The file is committed. `make drift` (part of `make check`) runs `go run ./cmd/openapi -check` and fails when the file and the code disagree.

The frontend generates types from it:

```sh
npx openapi-typescript <path-to-backend>/api/openapi.yaml -o src/api/schema.d.ts
```

## Why

- A file in git makes API changes show up in code review, where the frontend developer sees them.
- The spec does not depend on the running server or its environment, so production can turn `/openapi.json` off (ADR 0002) without breaking type generation.
- `SpecYAML` builds the API with empty dependencies, so no database is needed to export it.
