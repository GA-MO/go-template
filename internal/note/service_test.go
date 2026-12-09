package note_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/GA-MO/go-template/internal/note"
	"github.com/GA-MO/go-template/internal/pgtest"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

func TestCreateGetUpdateDelete(t *testing.T) {
	ctx := context.Background()
	notes := note.NewService(pgtest.Pool(t))

	created, err := notes.Create(ctx, note.Draft{Title: "  Groceries  ", Body: "milk"})
	if err != nil {
		t.Fatal(err)
	}
	if created.Title != "Groceries" {
		t.Errorf("title = %q, want surrounding spaces trimmed", created.Title)
	}

	got, err := notes.Get(ctx, created.ID)
	if err != nil || got.Body != "milk" {
		t.Fatalf("get = %+v, %v", got, err)
	}

	updated, err := notes.Update(ctx, created.ID, note.Draft{Title: "Shopping", Body: "milk, eggs"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Title != "Shopping" || !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Errorf("update = %+v", updated)
	}

	if err := notes.Delete(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := notes.Get(ctx, created.ID); !errors.Is(err, note.ErrNotFound) {
		t.Errorf("get after delete = %v, want ErrNotFound", err)
	}
}

func TestMissingNoteIsNotFound(t *testing.T) {
	ctx := context.Background()
	notes := note.NewService(pgtest.Pool(t))
	id := uuid.NewV7()

	if _, err := notes.Get(ctx, id); !errors.Is(err, note.ErrNotFound) {
		t.Errorf("get: %v", err)
	}
	if _, err := notes.Update(ctx, id, note.Draft{Title: "x"}); !errors.Is(err, note.ErrNotFound) {
		t.Errorf("update: %v", err)
	}
	if err := notes.Delete(ctx, id); !errors.Is(err, note.ErrNotFound) {
		t.Errorf("delete: %v", err)
	}
}

func TestListPagesNewestFirst(t *testing.T) {
	ctx := context.Background()
	notes := note.NewService(pgtest.Pool(t))
	for _, title := range []string{"a", "b", "c", "d", "e"} {
		if _, err := notes.Create(ctx, note.Draft{Title: title}); err != nil {
			t.Fatal(err)
		}
	}

	var titles []string
	var after *uuid.UUID
	pages := 0
	for {
		page, err := notes.List(ctx, after, 2)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, n := range page.Notes {
			titles = append(titles, n.Title)
		}
		if page.Next == nil {
			break
		}
		after = page.Next
	}
	if got := len(titles); got != 5 || pages != 3 {
		t.Fatalf("got %d notes in %d pages", got, pages)
	}
	if titles[0] != "e" || titles[4] != "a" {
		t.Errorf("order = %v, want newest first", titles)
	}
}

func TestListRejectsZeroLimit(t *testing.T) {
	notes := note.NewService(pgtest.Pool(t))
	if _, err := notes.List(context.Background(), nil, 0); err == nil {
		t.Error("want error for limit 0")
	}
}

func TestSearchMatchesTitleOrBodyLiterally(t *testing.T) {
	ctx := context.Background()
	notes := note.NewService(pgtest.Pool(t))
	for _, d := range []note.Draft{
		{Title: "Groceries", Body: "Milk and eggs"},
		{Title: "Ideas", Body: "100% done"},
		{Title: "Trip", Body: "Chiang Mai"},
	} {
		if _, err := notes.Create(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	cases := map[string]int{"milk": 1, "IDEA": 1, "%": 1, "_": 0, "chiang mai": 1, "nothing": 0}
	for query, want := range cases {
		got, err := notes.Search(ctx, query, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Notes) != want || got.Total != want {
			t.Errorf("Search(%q) = %d notes, total %d, want %d", query, len(got.Notes), got.Total, want)
		}
	}
}

func TestSearchCountsMatchesBeyondTheLimit(t *testing.T) {
	ctx := context.Background()
	notes := note.NewService(pgtest.Pool(t))
	for _, title := range []string{"milk 1", "milk 2", "milk 3", "bread"} {
		if _, err := notes.Create(ctx, note.Draft{Title: title}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := notes.Search(ctx, "milk", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Notes) != 2 || got.Total != 3 || got.Notes[0].Title != "milk 3" {
		t.Errorf("got %d notes, total %d, first %q", len(got.Notes), got.Total, got.Notes[0].Title)
	}
}
