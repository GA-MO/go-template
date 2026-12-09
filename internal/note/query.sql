-- name: CreateNote :one
insert into notes (title, body)
values (@title, @body)
returning *;

-- name: GetNote :one
select * from notes
where id = @id;

-- name: ListNotes :many
select * from notes
where id < @before
order by id desc
limit @row_limit;

-- name: UpdateNote :one
update notes
set title = @title, body = @body, updated_at = now()
where id = @id
returning *;

-- name: DeleteNote :execrows
delete from notes
where id = @id;

-- name: SearchNotes :many
select * from notes
where strpos(lower(title || ' ' || body), lower(@query::text)) > 0
order by id desc
limit @row_limit;

-- name: CountSearchNotes :one
select count(*) from notes
where strpos(lower(title || ' ' || body), lower(@query::text)) > 0;
