# Conventions

Carried over from the old `golang-template` (`Naming-conventions.md`, `Testing-standard.md`) where they still hold, and changed where they do not.

## Names

- Packages and folders: short, lowercase, one word, singular (`note`, not `notes` or `note_service`). Avoid `util`, `common`, `misc`, `types`, `models`.
- No stutter: `note.Service`, not `note.NoteService`.
- Exported names in CamelCase, unexported in camelCase, initialisms in one case (`ID`, `URL`, `HTTP`).
- Booleans read as a question: `isReady`, `hasMore`.
- Functions are verbs: `Create`, `List`, `decodeCursor`.
- Receivers are one or two letters of the type (`s *Service`), never `this` or `self`.
- Files are named after what they hold: `service.go`, `tools.go`, `notes.go`. Tests sit next to them as `_test.go`.
- Env vars are UPPER_SNAKE_CASE and are read only in `internal/config`.
- JSON fields are camelCase.

## Tests

What changed from the old standard: no mocks and no sqlmock. Every test that touches the database runs against real Postgres from `internal/pgtest`, and HTTP tests run the real handler with `httptest`.

- Test behaviour a caller can see: the HTTP status and body, the rows a service returns, the events a stream emits. Do not assert which internal function was called.
- Table-driven tests for input cases, one `t.Run` per case with a readable name (`"blank title"`).
- Each feature with input gets a bad-input table: empty, blank, too long, wrong type, NUL byte, unknown field, malformed JSON, bad ID, zero, negative, fractional and huge numbers.
- Use `pgtest.Pool(t)` for a fresh database per test (45 to 70 ms each). Add `func TestMain(m *testing.M) { pgtest.Main(m) }` once per package.
- AI tests use `internal/aifake`. Tests never call a paid API.
- A small in-test fake that satisfies a consumer interface (`searchFunc` in `internal/chat/tools_test.go`) is fine when the test is about the consumer's handling of a failure the real dependency cannot easily produce.
