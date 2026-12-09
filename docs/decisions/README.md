# Decisions

One file per decision. Each says what was chosen, what was rejected, and the evidence. Numbers marked "measured" were taken on 2026-12-10 on an Apple Silicon Mac (darwin/arm64) with Go 1.27.5.

| ADR | Decision |
|---|---|
| [0001](0001-feature-packages-not-clean-architecture.md) | Feature packages with one HTTP layer, not full Clean Architecture |
| [0002](0002-huma-on-net-http.md) | Huma v2 on `net/http` |
| [0003](0003-pgx-sqlc-goose.md) | pgx v5, sqlc and goose for Postgres |
| [0004](0004-embedded-postgres-for-tests.md) | Embedded Postgres for tests and dev, no Docker |
| [0005](0005-config-from-env.md) | Hand-written env parsing at startup |
| [0006](0006-openai-go-for-ai.md) | openai-go against any OpenAI-compatible API, OpenRouter by default |
| [0007](0007-openapi-file-is-the-contract.md) | Committed OpenAPI file as the frontend contract |
| [0008](0008-lint-and-tools.md) | golangci-lint v2 with depguard, tools pinned in `tools/go.mod` |
| [0009](0009-supply-chain.md) | Supply chain checks and the 7-day hold |
| [0010](0010-slog.md) | `log/slog` for logs |
| [0011](0011-api-tokens-and-rate-limit.md) | Static API tokens and an in-memory rate limit for `/chat`, no user login |
| [0012](0012-ai-sdk-ui-message-stream.md) | `POST /chat` speaks the AI SDK UI message stream, the same as the bun template |
