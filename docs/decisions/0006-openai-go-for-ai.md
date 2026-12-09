# 0006. openai-go against any OpenAI-compatible API, OpenRouter by default

Status: accepted, 2026-12-10

## Decision

`internal/chat` uses `github.com/openai/openai-go/v3`, built with `openai.NewChatCompletionService(option.WithBaseURL(...), option.WithAPIKey(...), option.WithHTTPClient(...))`. It calls the Chat Completions streaming API, which OpenRouter and most providers implement. Tools are a map from name to `{description, JSON Schema, run}` in `internal/chat/tools.go`, sent with `strict: true`.

`POST /chat` streams Server-Sent Events: `tool`, then many `delta`, then `done`, or `error` if the stream fails midway.

## Why

- The owner's rule: models are swappable. One base URL switches between OpenRouter, OpenAI, a local server and the test fake.
- The official SDK handles SSE parsing, retries and tool-call assembly (`ChatCompletionAccumulator`), so `chat.go` is 125 lines.
- `openai.NewClient` starts from `DefaultClientOptions()`, which reads `OPENAI_BASE_URL`, `OPENAI_API_KEY`, `OPENAI_ORG_ID`, `OPENAI_PROJECT_ID` and `OPENAI_CUSTOM_HEADERS` from the process environment (openai-go v3.111.0 `client.go`). A developer with `OPENAI_ORG_ID` exported would send that header to OpenRouter on every request. `NewChatCompletionService` takes only the options passed in (a plain `http.Client`, so the request context is the only time limit and a client that disconnects stops the model call), so `internal/config` stays the one place that reads the environment. `TestClientIgnoresOpenAIEnvironment` sets those variables and checks that no such header reaches the fake server.
- A registry instead of a `switch` makes a new tool one map entry (`.claude/skills/add-ai-tool`).
- Bad tool arguments go back to the model as `{"error": ...}` so it can retry. Database failures stop the stream and the client sees a plain `error` event.
- The loop stops after 4 model rounds so a model that keeps calling tools cannot run forever.

## Testing without paying

`internal/aifake` is a scripted OpenAI-compatible server: on the first call it asks for `search_notes`, on the second it streams a reply word by word. Tests point `AI_BASE_URL` at it. `make dev` starts it automatically when `AI_API_KEY` is empty, so `/chat` works on a fresh clone at no cost.

## Measured

- `openai-go` symbols add up to 6.2 MB of the 44 MB binary (`go tool nm -size`), the largest single dependency. Calling the HTTP API by hand would save that, at the cost of owning SSE parsing and tool-call assembly. Not worth it for this template.

Rejected: the Responses API (Chat Completions is the API that OpenAI-compatible providers share), a multi-provider framework (more surface than one base URL needs).
