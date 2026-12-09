package http

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GA-MO/go-template/internal/note"
)

type noteBody struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title" example:"Groceries"`
	Body      string    `json:"body" example:"Milk, eggs, rice"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func toNoteBody(n note.Note) noteBody {
	return noteBody{ID: n.ID, Title: n.Title, Body: n.Body, CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt}
}

type noteDraft struct {
	Title string `json:"title" minLength:"1" maxLength:"200" example:"Groceries" doc:"Shown in lists. Spaces around it are trimmed."`
	Body  string `json:"body,omitempty" maxLength:"10000" example:"Milk, eggs, rice"`
}

func (d *noteDraft) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	var errs []error
	if d.Title != "" && strings.TrimSpace(d.Title) == "" {
		errs = append(errs, &huma.ErrorDetail{Location: prefix.With("title"), Message: "title must contain at least one visible character", Value: d.Title})
	}
	for _, f := range [...]struct{ name, value string }{{"title", d.Title}, {"body", d.Body}} {
		if strings.ContainsRune(f.value, 0) {
			errs = append(errs, &huma.ErrorDetail{Location: prefix.With(f.name), Message: f.name + " must not contain NUL characters"})
		}
	}
	return errs
}

func (d noteDraft) toDraft() note.Draft {
	return note.Draft{Title: d.Title, Body: d.Body}
}

type noteIDPath struct {
	ID uuid.UUID `path:"id" doc:"Note ID from the list or create response."`
}

type noteUpdate struct {
	ID   uuid.UUID `path:"id" doc:"Note ID from the list or create response."`
	Body noteDraft
}

type noteOutput struct {
	Body noteBody
}

func notesError(ctx context.Context, deps Deps, err error) error {
	if errors.Is(err, note.ErrNotFound) {
		return huma.Error404NotFound("No note has this ID. It may have been deleted.")
	}
	return internalError(ctx, deps.Logger, err)
}

func encodeCursor(id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(id[:])
}

func decodeCursor(s string) (*uuid.UUID, error) {
	if s == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(raw) != len(uuid.UUID{}) {
		return nil, huma.Error422UnprocessableEntity("The cursor is not valid.", &huma.ErrorDetail{
			Location: "query.cursor",
			Message:  "pass nextCursor from the previous page unchanged, or leave cursor out for the first page",
			Value:    s,
		})
	}
	id := uuid.UUID(raw)
	return &id, nil
}

func registerNotes(api huma.API, deps Deps) {
	tags := []string{"Notes"}

	huma.Register(api, huma.Operation{
		OperationID:   "create-note",
		Method:        http.MethodPost,
		Path:          "/notes",
		Summary:       "Create a note",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *struct{ Body noteDraft }) (*noteOutput, error) {
		n, err := deps.Notes.Create(ctx, in.Body.toDraft())
		if err != nil {
			return nil, notesError(ctx, deps, err)
		}
		return &noteOutput{Body: toNoteBody(n)}, nil
	})

	type listOutput struct {
		Body struct {
			Items      []noteBody `json:"items"`
			NextCursor string     `json:"nextCursor,omitempty" doc:"Pass as cursor to get the next page. Missing on the last page."`
		}
	}
	huma.Register(api, huma.Operation{
		OperationID: "list-notes",
		Method:      http.MethodGet,
		Path:        "/notes",
		Summary:     "List notes, newest first",
		Tags:        tags,
		Errors:      []int{http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *struct {
		Cursor string `query:"cursor" doc:"nextCursor from the previous page. Leave out for the first page."`
		Limit  int    `query:"limit" minimum:"1" maximum:"100" default:"20"`
	},
	) (*listOutput, error) {
		after, err := decodeCursor(in.Cursor)
		if err != nil {
			return nil, err
		}
		page, err := deps.Notes.List(ctx, after, in.Limit)
		if err != nil {
			return nil, notesError(ctx, deps, err)
		}
		out := &listOutput{}
		out.Body.Items = make([]noteBody, len(page.Notes))
		for i, n := range page.Notes {
			out.Body.Items[i] = toNoteBody(n)
		}
		if page.Next != nil {
			out.Body.NextCursor = encodeCursor(*page.Next)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-note",
		Method:      http.MethodGet,
		Path:        "/notes/{id}",
		Summary:     "Get a note",
		Tags:        tags,
		Errors:      []int{http.StatusNotFound},
	}, func(ctx context.Context, in *noteIDPath) (*noteOutput, error) {
		n, err := deps.Notes.Get(ctx, in.ID)
		if err != nil {
			return nil, notesError(ctx, deps, err)
		}
		return &noteOutput{Body: toNoteBody(n)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "update-note",
		Method:      http.MethodPut,
		Path:        "/notes/{id}",
		Summary:     "Replace a note's title and body",
		Tags:        tags,
		Errors:      []int{http.StatusNotFound},
	}, func(ctx context.Context, in *noteUpdate) (*noteOutput, error) {
		n, err := deps.Notes.Update(ctx, in.ID, in.Body.toDraft())
		if err != nil {
			return nil, notesError(ctx, deps, err)
		}
		return &noteOutput{Body: toNoteBody(n)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "delete-note",
		Method:        http.MethodDelete,
		Path:          "/notes/{id}",
		Summary:       "Delete a note",
		Tags:          tags,
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusNotFound},
	}, func(ctx context.Context, in *noteIDPath) (*struct{}, error) {
		if err := deps.Notes.Delete(ctx, in.ID); err != nil {
			return nil, notesError(ctx, deps, err)
		}
		return nil, nil
	})
}
