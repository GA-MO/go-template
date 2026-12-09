-- +goose Up
create table notes (
    id uuid primary key default uuidv7(),
    title text not null check (char_length(title) between 1 and 200),
    body text not null default '' check (char_length(body) <= 10000),
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now()
);

-- +goose Down
drop table notes;
