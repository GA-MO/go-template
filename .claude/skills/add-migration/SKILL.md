---
name: add-migration
description: Add or change a Postgres table in this Go template with goose and sqlc. Use when asked to add a table, column, index or constraint.
---

# Add a migration

1. Run `make migration name=add_tags`. goose creates `internal/postgres/migrations/NNNNN_add_tags.sql` with the next sequential number.
2. Write `-- +goose Up` and `-- +goose Down` sections. Use `uuid primary key default uuidv7()` for IDs, `timestamptz not null default now()` for times, and `check` constraints that match the API limits.
3. Never edit a migration that has reached a shared branch. Add a new one.
4. Run `make sqlc`. sqlc reads the migrations folder as the schema, so generated structs follow the new columns.
5. Run `make test`. `pgtest` applies every migration to a template database, so a broken migration fails every database test.

The app applies pending migrations at startup under a Postgres advisory lock, so several replicas starting together apply each migration once.
