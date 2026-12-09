# 0004. Embedded Postgres for tests and dev, no Docker

Status: accepted, 2026-12-10

## Decision

Tests and `make dev` run a real Postgres 18.6 from `github.com/fergusstrange/embedded-postgres/v2` (v2.0.1). The library downloads checksummed PostgreSQL binaries and a small supervisor once, caches them, and runs Postgres as a child process.

- `internal/pgembed` holds the one shared setup: Postgres version, a free port, the `app` database, and `fsync=off` for tests.
- `internal/pgtest` starts one server per test package, migrates a template database once, and gives every test its own copy with `CREATE DATABASE ... TEMPLATE`.
- `make dev` keeps data in `.data/postgres` (git-ignored) unless `DATABASE_URL` is set.

## Why

The owner's rule: no Docker on the laptop. Options compared:

| Option | Needs | Verdict |
|---|---|---|
| testcontainers-go | Docker | Ruled out |
| pgtestdb or a shared local Postgres | A Postgres the developer installs and keeps running | Setup on every machine and CI runner |
| sqlmock | Nothing | Tests SQL strings, not behaviour |
| embedded-postgres v1 | Network once | Works, but see below |
| embedded-postgres v2 | Network once | Chosen |

Why v2 over v1, both measured on 2026-12-10:

| | v1.34.0 | v2.0.1 |
|---|---|---|
| Runtime dependencies | lib/pq, xz | none ("The production Go packages have zero third-party dependencies", v2 README) |
| Port | chosen by the caller | `Port(0)` picks a free one |
| Binary cache | re-extracts the archive on every start unless the caller sets `BinariesPath` | shared extracted cache |
| Parent killed with `kill -9` | Postgres keeps running, next start fails | a supervisor process watches the owner and stops Postgres |
| Postgres versions | 10 to 18 (Maven, zonky builds) | 15 to 18 (theseus-rs builds, sha256 in the library's manifest) |

## Measured (2026-12-10, darwin/arm64, Go 1.27.5)

| Step | Time or size |
|---|---|
| First `go test ./internal/note/` on an empty cache (download Postgres and supervisor) | 25.9 s |
| Same package with the cache warm, including server start and 5 tests | 1.35 s |
| New test database from the migrated template | 45 to 70 ms |
| `go test -race -count=1 ./...`, 4 packages, 3 of them on Postgres | 7.0 s |
| Cache in `~/Library/Caches/embedded-postgres` | 266 MB |

For comparison, v1 started in 8.8 s per run with its default settings and 0.62 s with a cached `BinariesPath`; its download cache was 68 MB.

## Limits

- The Postgres patch version is the one the library pins (`embeddedpostgres.V18`, 18.6.1 in v2.0.1). Production may run a newer patch; that only matters for a bug fixed between the two. Bumping the library bumps Postgres.
- Running as root on Unix needs `RunAs` with a non-root user (library rule). CI images that run as root must set it or use a non-root user.
- Offline machines need the cache filled once while online.
