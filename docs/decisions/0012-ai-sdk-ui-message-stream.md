# 0012. `POST /chat` speaks the AI SDK UI message stream

Status: accepted, 2026-12-10

## Decision

`POST /chat` takes the request body that `useChat` from `@ai-sdk/react` sends and streams back the AI SDK UI message stream, protocol `v1`, as `ai` 7.0.187 writes it. The bun template uses the same version (`bun-template` `package.json` on `main` at 5581b59), so one frontend works against either backend with no code change.

`tools/uistream` pins that version (`ai` 7.0.187, `@ai-sdk/provider` 4.0.40, `zod` 4.6.7, the same as the bun template) and holds two scripts:

- `fixtures.ts` runs the real `streamText(...).toUIMessageStreamResponse()` against a scripted mock model for nine cases and records the output in `internal/http/testdata/aisdk`. `TestChatStreamMatchesTheAISDKFixtures` drives the Go server through the same cases with `internal/aifake` and compares every chunk's type, its keys, and the values of `errorText`, `finishReason` and `dynamic`. Ids and text differ by design.
- `chat.ts` subclasses `AbstractChat`, the class `useChat` wraps, with `DefaultChatTransport`, and has a two-turn conversation with the Go server. `TestUseChatReadsTheStream` checks the messages it ends up with, including that the assistant message from turn one is sent back and accepted in turn two.

`make contract` (part of `make check`) checks that the fixtures still match the pinned SDK and runs both tests. It needs Bun.

## Why

- **The frontend should not care which backend it talks to.** Before this change the Go template sent its own `delta`, `tool` and `done` events and the bun template sent the UI message stream. A frontend needed a custom transport for one of them.
- **`useChat` is what the owner's frontends use.** The UI message stream is the protocol `DefaultChatTransport` reads, so the Go server needs no client adapter. Tool calls arrive as typed `tool-searchNotes` parts with `input` and `output`, ready to render.
- **The SDK is the reference, not its docs.** Every rule below was read from `node_modules/ai/dist/index.js` of 7.0.187 and checked by running it:
  - Headers: `UI_MESSAGE_STREAM_HEADERS`, line 2639.
  - Chunk schema: `uiMessageChunkSchema`, line 2838.
  - Message schema and tool part checks: `uiMessagesSchema`, line 8095, and `safeValidateUIMessages`, line 8566.
  - Request body: `HttpChatTransport.sendMessages`, line 17964.

## The stream

`data: <json>\n\n` per chunk, then `data: [DONE]\n\n`. Headers: `content-type: text/event-stream`, `cache-control: no-cache`, `x-vercel-ai-ui-message-stream: v1` and `x-accel-buffering: no`.

| What happens | Chunks |
|---|---|
| Start | `start` |
| Each model step | `start-step` … `finish-step` |
| Text | `text-start {id}`, `text-delta {id, delta}` for each piece, `text-end {id}` |
| The model streams a tool call | `tool-input-start {toolCallId, toolName}`, `tool-input-delta {toolCallId, inputTextDelta}` for each piece. For a tool that does not exist, `tool-input-start` also carries `dynamic: false`. |
| Valid input | `tool-input-available {toolCallId, toolName, input}`, with defaults filled in (`limit: 5`) |
| Input outside the schema, or not JSON | `tool-input-error {…, input, errorText: "The assistant called searchNotes with input outside its schema."}`. Input that is not JSON is sent as the raw string. |
| A tool that does not exist | `tool-input-error {…, dynamic: true, errorText: "The assistant hit an error. Try again."}` |
| Tool result | `tool-output-available {toolCallId, output}` |
| Tool failed | `tool-output-error {toolCallId, errorText: "The assistant hit an error. Try again."}`. The cause is logged, never sent. |
| End | `finish {finishReason}`: `stop`, `length`, `content-filter`, `tool-calls` (also after 5 steps) or `other` |
| The model fails mid-stream | `error {errorText: "The assistant hit an error. Try again."}`, `finish-step` if a step is open, `finish {finishReason: "error"}`. An open text block is left without `text-end`, as the SDK does. |
| The model refuses the request (a 4xx or 5xx, or no connection) | `error` only: no `start-step` for the refused step and no `finish`. After an earlier step, the `error` follows that step's `finish-step`. |

A tool call without an id gets one (`call-<step>-<index>`), and blank arguments count as `{}`, as the SDK's provider code does.

The model sees each failure too. Bad input and unknown tools come back as `{"error": "<what was wrong>"}` so it can retry. A failed tool comes back as a fixed sentence without the cause.

## The request

The body is `{messages, id?, trigger?, messageId?}`, at most 1 MiB (Huma's default `MaxBodyBytes`, the same limit as the bun template's `maxBodyBytes`). Other keys are rejected. The rules follow the bun template's `src/modules/chat/model.ts` and the SDK's `safeValidateUIMessages`:

- 1 to 100 messages. Each has `id` (1 to 100 characters), `role` `user` or `assistant`, and 1 to 50 parts. Other message keys, such as `metadata`, are allowed and ignored.
- `text` and `reasoning` parts need a string `text`. `state`, if present, is `streaming` or `done`. `step-start` splits an assistant message into steps.
- `file` and `reasoning-file` parts are strict. They accept only `type`, `mediaType` (1 to 255 characters), `filename` (up to 255), `url` and `providerMetadata`. `url` must be a base64 data URL; remote URLs are refused, so the server never fetches a URL a client chose.
- `tool-<name>` parts need a name of 1 to 64 letters, digits, `_` or `-`, a `toolCallId`, and a `state`. A finished part may have any name of 1 to 256 characters without control characters, because models invent names such as `multi_tool_use.parallel` and the client stores the part under that name. For a tool the server has, the input is checked against the tool's schema. The SDK's exceptions apply: an `output-error` part, or an `output-available` part whose input is `{}`, is kept even with bad input. For a tool the server does not have, only finished parts (`output-available`, `output-error`) are accepted. That is how a turn with a hallucinated tool can still be sent back.
- Any other part type (`data-*`, `dynamic-tool`, `source-url` and so on) is a 422.

Each problem is a 422 with its location, such as `body.messages[0].parts[1].url`.

The model receives:

- User text as text parts, image files as `image_url`, and other files as `file` with the data URL.
- Each assistant step as one assistant message with its tool calls, followed by one tool message per finished call.
- Nothing for reasoning parts, for tool calls that never finished, or for calls whose name the Chat Completions API would refuse (anything outside `^[A-Za-z0-9_-]{1,64}$`): the API has no field for the first, rejects a call without a result, and rejects the request for the third.

## Where this differs from the bun template, on purpose

- **`id`, `trigger` and `messageId` are accepted.** `DefaultChatTransport` sends `{id, messages, trigger, messageId}` (line 17988 of the SDK). The bun template's body schema is `z.strictObject({ messages })`. Parsing the body that transport sends with that schema in zod 4.6.7 fails with `unrecognized_keys: id, trigger`. So the bun template answers 422 to a default `useChat` and needs a `prepareSendMessagesRequest` that sends only `messages`. Go accepts both forms. The bun template should allow those three keys.
- **Approval states are refused.** No tool here needs approval, so `approval-requested`, `approval-responded` and `output-denied` parts are a 422 that says so. The bun template defers to the SDK, which accepts them.
- **Problem bodies keep the Go shape.** Errors are Huma's `{title, status, detail, errors[{location, message}]}`, while the bun template sends `type: urn:problem:*` and JSON pointers. `useChat` shows the body text of any non-2xx response as `error.message` and does not parse it, so this does not break the frontend. Aligning problem bodies across templates is separate work.
- **Invented tool names do not lock the chat.** The bun template applies its tool name pattern to every `tool-` part. After a model calls `multi_tool_use.parallel`, the client keeps a `tool-multi_tool_use.parallel` part and every later request from that chat is a 422 until the user clears it. Go accepts such a part once it is finished and leaves it out of the model history. The bun template should do the same.
- **A failed tool tells the model less.** The SDK sends the error's message to the model as the tool result. Go sends a fixed sentence and logs the cause, so a database error never reaches the model or, through it, the user.
- **No `connection: keep-alive` header.** `net/http` manages the connection, and the header is forbidden in HTTP/2.
- **Excerpts are cut by character.** Limits on `query`, `mediaType`, `filename` and invented tool names count UTF-16 units, as zod does. The 280-character excerpt is cut by Unicode code point, so it never splits an emoji, where `String.slice` in the bun template can.

## Rejected

- Keeping the custom events and writing a custom `ChatTransport` for the frontend. Every frontend would carry the adapter, and tool parts would need rendering of their own.
- The AI SDK text stream protocol. It carries text only, so no tool parts and no error chunk.
- Generating the Go chunk types from the SDK's zod schema. The chunk set is small and the fixture test catches drift. Codegen would add a build step for about 15 structs' worth of fields.
