# 0006. openai-go against any OpenAI-compatible API, OpenRouter by default

Status: accepted, 2026-12-10

## Decision

`internal/chat` uses `github.com/openai/openai-go/v3`, built with `openai.NewChatCompletionService(option.WithBaseURL(...), option.WithAPIKey(...), option.WithHTTPClient(...))`. It calls the Chat Completions streaming API, which OpenRouter and most providers implement. Tools are a map from name to `{description, JSON Schema, parse}` in `internal/chat/tools.go`. `parse` validates the model's arguments and returns a value whose `run` does the work.

`internal/chat` emits typed events (`StepStarted`, `TextDelta`, `ToolCalled`, `Finished` and so on). `internal/http` turns them into the AI SDK UI message stream ([ADR 0012](0012-ai-sdk-ui-message-stream.md)).

## Why

- The owner's rule: models are swappable. One base URL switches between OpenRouter, OpenAI, a local server and the test fake.
- The official SDK handles SSE parsing, retries and tool-call assembly (`ChatCompletionAccumulator`), so `chat.go` stays under 400 lines with the history conversion and the step loop.
- `openai.NewClient` starts from `DefaultClientOptions()`, which reads `OPENAI_BASE_URL`, `OPENAI_API_KEY`, `OPENAI_ORG_ID`, `OPENAI_PROJECT_ID` and `OPENAI_CUSTOM_HEADERS` from the process environment (openai-go v3.111.0 `client.go`). A developer with `OPENAI_ORG_ID` exported would send that header to OpenRouter on every request. `NewChatCompletionService` takes only the options passed in (a plain `http.Client`, so the request context is the only time limit and a client that disconnects stops the model call), so `internal/config` stays the one place that reads the environment. `TestClientIgnoresOpenAIEnvironment` sets those variables and checks that no such header reaches the fake server.
- A registry instead of a `switch` makes a new tool one map entry (`.claude/skills/add-ai-tool`).
- Bad tool arguments go back to the model as `{"error": ...}` so it can retry, and the client sees a `tool-input-error` chunk. A tool that fails (the database is down) is logged, the model is told it failed without the cause, and the client sees `tool-output-error`. The client sees the same chunks as the AI SDK's `streamText` sends. The model side differs on purpose: the SDK passes the failure's message to the model, and Go does not ([ADR 0012](0012-ai-sdk-ui-message-stream.md)).
- The loop stops after 5 model steps, as the bun template's `stopWhen: isStepCount(5)`, so a model that keeps calling tools cannot run forever. The stream then finishes with `finishReason: tool-calls`.
- Tool names and shapes match the bun template: `searchNotes` takes `{query, limit}` and returns `{total, notes: [{id, title, excerpt}]}`, so a frontend renders `tool-searchNotes` parts the same way against either backend.

## Testing without paying

`internal/aifake` is a scripted OpenAI-compatible server: on the first call it asks for the first tool with the last word of the user's message, on the second it streams a reply word by word. Fields script the other cases tests need: a different tool name or arguments, a model that keeps calling tools, and a connection that drops mid-answer. Tests point `AI_BASE_URL` at it. `make dev` starts it automatically when `AI_API_KEY` is empty, so `/chat` works on a fresh clone at no cost.

## Measured

- `openai-go` symbols add up to 6.2 MB of the 44 MB binary (`go tool nm -size`), the largest single dependency. Calling the HTTP API by hand would save that, at the cost of owning SSE parsing and tool-call assembly. Not worth it for this template.

Rejected: the Responses API (Chat Completions is the API that OpenAI-compatible providers share), a multi-provider framework (more surface than one base URL needs).
