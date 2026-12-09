package note

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"uuid"

	"github.com/jackc/pgx/v5"
)

var ErrNotFound = errors.New("note not found")

type Draft struct {
	Title string
	Body  string
}

type Page struct {
	Notes []Note
	Next  *uuid.UUID
}

type Service struct {
	q *Queries
}

func NewService(db DBTX) *Service {
	return &Service{q: New(db)}
}

func (s *Service) Create(ctx context.Context, d Draft) (Note, error) {
	n, err := s.q.CreateNote(ctx, CreateNoteParams{Title: strings.TrimSpace(d.Title), Body: d.Body})
	if err != nil {
		return Note{}, fmt.Errorf("create note: %w", err)
	}
	return n, nil
}

func (s *Service) Get(ctx context.Context, id uuid.UUID) (Note, error) {
	n, err := s.q.GetNote(ctx, id)
	return n, notFound(err, "get note")
}

func (s *Service) List(ctx context.Context, after *uuid.UUID, limit int) (Page, error) {
	if limit < 1 {
		return Page{}, fmt.Errorf("list notes: limit must be at least 1, got %d", limit)
	}
	before := uuid.Max()
	if after != nil {
		before = *after
	}
	notes, err := s.q.ListNotes(ctx, ListNotesParams{Before: before, RowLimit: int32(limit + 1)})
	if err != nil {
		return Page{}, fmt.Errorf("list notes: %w", err)
	}
	if len(notes) <= limit {
		return Page{Notes: notes}, nil
	}
	notes = notes[:limit]
	next := notes[limit-1].ID
	return Page{Notes: notes, Next: &next}, nil
}

func (s *Service) Update(ctx context.Context, id uuid.UUID, d Draft) (Note, error) {
	n, err := s.q.UpdateNote(ctx, UpdateNoteParams{ID: id, Title: strings.TrimSpace(d.Title), Body: d.Body})
	return n, notFound(err, "update note")
}

func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	rows, err := s.q.DeleteNote(ctx, id)
	if err != nil {
		return fmt.Errorf("delete note: %w", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

type SearchResult struct {
	Notes []Note
	Total int
}

func (s *Service) Search(ctx context.Context, query string, limit int) (SearchResult, error) {
	notes, err := s.q.SearchNotes(ctx, SearchNotesParams{Query: query, RowLimit: int32(limit)})
	if err != nil {
		return SearchResult{}, fmt.Errorf("search notes: %w", err)
	}
	total := int64(len(notes))
	if len(notes) == limit {
		if total, err = s.q.CountSearchNotes(ctx, query); err != nil {
			return SearchResult{}, fmt.Errorf("count notes: %w", err)
		}
	}
	return SearchResult{Notes: notes, Total: int(total)}, nil
}

func notFound(err error, op string) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pgx.ErrNoRows):
		return ErrNotFound
	default:
		return fmt.Errorf("%s: %w", op, err)
	}
}
