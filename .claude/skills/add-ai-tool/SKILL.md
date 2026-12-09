---
name: add-ai-tool
description: Add a tool the AI chat model can call in this Go template. Use when asked to let the assistant look something up, act on data, or call another service.
---

# Add an AI tool

Tools live in `internal/chat/tools.go` as entries in the `toolset` map returned by `newToolset`.

1. Write a constructor that returns `tool`, like `searchNotes`:
   - `description`: one sentence on what it returns and when to use it.
   - `parameters`: a JSON Schema object with `"additionalProperties": false` and every property in `required`. The model is called with `strict: true`, which needs both.
   - `run`: decode with `decodeArgs` (rejects unknown fields), then validate. Return `argError{...}` for bad arguments: the message goes back to the model so it can retry. Return any other error to stop the stream: the client gets an `error` event and the cause is logged.
2. If the tool needs another feature, declare a small interface for it in `tools.go` (as `NoteSearcher`) and pass the real service in `chat.New` from `internal/app/app.go`.
3. Add the entry to `newToolset`.
4. Add bad-argument cases to `internal/chat/tools_test.go`: malformed JSON, missing field, wrong type, unknown field, blank, too long, NUL.
5. If the fake model in `internal/aifake` needs a new scripted reply to exercise the tool, add it there. Never call a paid API from tests.
6. Run `make check`.

Keep results small: return IDs, titles and short snippets, not whole records, so the next model call stays cheap.
