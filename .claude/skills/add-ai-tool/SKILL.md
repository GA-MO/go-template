---
name: add-ai-tool
description: Add a tool the AI chat model can call in this Go template. Use when asked to let the assistant look something up, act on data, or call another service.
---

# Add an AI tool

Tools live in `internal/chat/tools.go` as entries in the `tools` map. The map key is the tool name the model and the frontend see: the frontend renders it as a `tool-<name>` part, so use the same camelCase name as the bun template when both templates have the tool.

1. Write an input type with JSON tags and a `run(ctx, notes NoteSearcher) (any, error)` method, like `searchNotesInput`. Its JSON encoding is what the client sees in `tool-input-available`, so include defaults you filled in.
2. Write a `parse` function, like `parseSearchNotes`:
   - Decode the arguments yourself. Unknown fields are ignored, as zod's `z.object` does in the bun template.
   - Trim and check every field. Return an error wrapping `ErrInvalidToolInput` for anything outside the schema. The model gets the message back and can retry; the client gets a `tool-input-error` chunk.
3. Add the map entry: `description` (one sentence on what it returns and when to use it), `parameters` (a JSON Schema object with `"additionalProperties": false`, limits and defaults written out), and `parse`.
4. If the tool needs another feature, declare a small interface for it in `tools.go` (as `NoteSearcher`) and pass the real service in `chat.New` from `internal/app/app.go`.
5. Errors from `run` are logged and the client sees `tool-output-error`. Never put the cause in the output: the model and the user would both see it.
6. Add cases to `internal/chat/tools_test.go`: malformed JSON, not an object, missing field, wrong type, blank, too long, NUL, out-of-range numbers, fractions, `null`.
7. If the fake model in `internal/aifake` needs a new script to exercise the tool, add a field there. Never call a paid API from tests.
8. Run `make check`. `make contract` proves `useChat` still reads the stream.

Keep results small: return IDs, titles and short excerpts, not whole records, so the next model call stays cheap.
