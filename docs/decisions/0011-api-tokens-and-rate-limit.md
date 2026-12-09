# 0011. Static API tokens and an in-memory rate limit for `/chat`

Status: accepted, 2026-12-10

## Decision

`POST /chat` requires `Authorization: Bearer <token>`, where the token is one of `API_TOKENS`, and allows each token `CHAT_RATE_LIMIT` requests per minute. `internal/http/auth.go` owns both. Any route gets the same protection with one line before it registers:

```go
guard.protect(api, &op, perMinute)
```

`protect` adds the check as the first middleware, adds the `bearer` security requirement and the 401 and 429 responses to the OpenAPI operation, and gives that route its own buckets. A route cannot declare the security scheme without enforcing it, or enforce a rate limit without knowing the caller.

## Contract

The bun template follows the same contract so a frontend can switch backends without code changes.

| Case | Response |
|---|---|
| No `Authorization` header, a scheme other than `Bearer`, an empty token, or a token not in `API_TOKENS` | 401 `application/problem+json` with `WWW-Authenticate: Bearer realm="api"`. The detail is the same sentence for every case and never contains a token. |
| More than the limit for this token | 429 `application/problem+json` with `Retry-After: <seconds>` (whole seconds, rounded up, at least 1). The detail repeats the number of seconds. |
| `API_TOKENS` empty and `APP_ENV=production` | The server does not start. The error names `API_TOKENS` and how to generate a token. |
| `API_TOKENS` empty and `APP_ENV=development` | Requests need no token. One warning at startup. The rate limit still applies, with all callers sharing one bucket. |

Both error bodies are exactly `{"title","status","detail"}`, as Huma writes them, with no `type` or `instance`.

Checks run in this order, and the first failure answers:

1. Token: 401.
2. Rate limit: 429.
3. Everything else the route does, such as body validation (422) or "AI chat is not set up" (503).

So a caller without a token always gets 401, whatever its body. Every request that passes the token check uses up one request from the bucket, whatever its outcome, including a 422 or a 503. A rejected 429 uses up nothing.

Each protected route has its own buckets. A token's requests to `/chat` do not count against another route protected with `protect`.

Parsing rules for `API_TOKENS`, in `config.Parse`:

- Comma-separated. Spaces around each entry are trimmed, empty entries are skipped, and duplicates count once.
- Every entry must be at least 16 characters of printable ASCII with no spaces. Otherwise startup fails and names the entry by position, never by value.
- The scheme name is case-insensitive (`bearer` works), per [RFC 9110 section 11.1](https://www.rfc-editor.org/rfc/rfc9110#section-11.1). Spaces before the scheme, between the scheme and the token, and after the token are ignored. Only spaces separate the scheme from the token: `Bearer<TAB>token` is a 401.

`CHAT_RATE_LIMIT` is a whole number of requests per minute from 1 to 10000. The default is 10. Each token starts with a full bucket of that many requests and regains one every `60 / CHAT_RATE_LIMIT` seconds.

## Why

- **Static tokens fit the callers this template has.** The API sits behind something the owner controls: a Next.js or Vite app's server, another service, or an AI worker. Those callers can keep a secret, so a shared token from the environment is enough, and it needs no database table, no login flow, and no token issuer.
- **Constant-time comparison.** The presented token and every configured token are hashed with SHA-256, and the 32-byte digests are compared with `crypto/subtle.ConstantTimeCompare` over the whole list without stopping at a match. Hashing first means the comparison time does not depend on how long the configured tokens are. Measured with `go test -run '^$' -bench Identify ./internal/http/`: one token costs 79 ns per request, 10 tokens cost 178 ns, and 100 tokens cost 1.1 µs. Those numbers are noise next to an AI call.
- **The same 401 for every failure.** A caller that guesses tokens learns nothing from the response. The server logs each request's status and nothing about the token.
- **Token bucket from `golang.org/x/time/rate` (v0.16.0, published 2026-08-19).** It is maintained by the Go team, has no dependencies, and is safe for concurrent use. `retryAfter` calls `AllowN`, and on a refusal computes the wait from `TokensAt` and the refill rate, so `Retry-After` is the real time until one request fits. A scan of every limit from 1 to 10000 per minute matched `ceil(60 / limit)` and allowed the request after exactly that wait. The first version reserved a request and cancelled it on refusal. Under concurrent refusals `Reservation.CancelAt` returns nothing once a later reservation exists, so 16,000 refused requests from 8 goroutines pushed the bucket thousands of requests into debt and locked the token out for about 8 hours. `TestRejectedRequestsDoNotUseUpTokens` guards against that.
- **10 requests per minute by default.** One chat request can call the model up to 4 times (the tool loop in `internal/chat`), so the default caps one token at 40 model calls a minute. A person chatting sends a message every few seconds at most, so 10 covers a quick burst of follow-ups. Raise it for server-to-server callers that batch requests.
- **Buckets live in a fixed slice, one per configured token.** The set of tokens is known at startup, so memory never grows with traffic, and nothing needs cleaning up.
- **Production refuses to start without tokens.** A forgotten variable fails closed. A server that started open would spend the AI key for anyone who finds the URL.

## Limits

- **One instance only.** Each process keeps its own buckets. Two instances behind a load balancer let each token through twice as often, and a restart refills every bucket. When you run more than one instance, move the limit to a shared store (Redis with a token bucket script, or Postgres if traffic is low) or to the gateway in front (Cloudflare, an API gateway, Envoy). Keep the same 429 and `Retry-After` contract.
- **Tokens rotate by restart.** Add the new token, deploy, move callers, remove the old token, deploy again. There is no revocation endpoint.
- **A token identifies a caller, not a person.** Every user behind one frontend shares its token and its bucket. Per-user limits need per-user identity (see below).
- **Never ship a token to a browser.** Anything in client-side JavaScript is public. Browser apps call their own server, which adds the token.

## Why the template has no user login

Login is product work, and every project chooses it differently: a hosted provider (Clerk, Auth0, Supabase), the client's SSO, sessions in Postgres, or the frontend framework's own auth. Each choice changes the schema, the routes and the frontend. A template that picks one is wrong for most projects and costs more to remove than to add. Static tokens protect the one route that spends money from day one and stay useful after a project adds login, for its service-to-service calls.

Rejected:

- JWT verification. It needs an issuer that the template would also have to choose, so it is the login decision in another form.
- A per-IP limit. Every caller behind one proxy or NAT shares an IP, and the real caller is the token holder.
- A rate limit library such as `go-chi/httprate`. It adds a dependency for what `x/time/rate` plus 15 lines already does here.
