# 0005. Hand-written env parsing at startup

Status: accepted, 2026-12-10

## Decision

`internal/config.Parse(getenv)` reads every variable once, trims spaces, applies defaults, validates, and returns all problems together. Nothing else calls `os.Getenv`.

| Variable | Default | Rule |
|---|---|---|
| `APP_ENV` | `production` | `development` or `production`. Docs pages are on only in `development`. |
| `PORT` | `8080` | 1 to 65535 |
| `DATABASE_URL` | none | `postgres://` or `postgresql://` URL. `make dev` fills it. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `AI_API_KEY` | empty | Empty turns `POST /chat` into a 503 that names this variable. |
| `AI_BASE_URL` | `https://openrouter.ai/api/v1` | `http://` or `https://` URL |
| `AI_MODEL` | `anthropic/claude-haiku-5.5` | Any model ID the base URL serves |
| `API_TOKENS` | empty | Comma-separated tokens, each 16+ printable ASCII characters. Required in production. See [0011](0011-api-tokens-and-rate-limit.md). |
| `CHAT_RATE_LIMIT` | `10` | Requests per minute per token, 1 to 10000 |

## Why

- Nine variables do not need a library. A plain function keeps the module at zero extra dependencies and the error messages in our words (`PORT must be a number from 1 to 65535, got "eighty"`).
- `getenv` as a parameter follows Mat Ryer: "Operating system fundamentals are passed into run as arguments" ([Grafana, 2024](https://grafana.com/blog/2024/02/09/how-i-write-http-services-in-go-after-13-years/)). `cmd/dev` uses it to inject the embedded database URL without touching the real environment.
- Defaulting to `production` means a forgotten variable hides the docs instead of exposing them.
- The default model was the newest small Claude model with tool support in OpenRouter's public model list on 2026-12-10.

Rejected: `caarlos0/env` (struct tags work, but adds a dependency and its errors name struct fields, not what to fix).
