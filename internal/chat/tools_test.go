package chat

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/GA-MO/go-template/internal/note"
)

type searchFunc func(ctx context.Context, query string, limit int) ([]note.Note, error)

func (f searchFunc) Search(ctx context.Context, query string, limit int) ([]note.Note, error) {
	return f(ctx, query, limit)
}

func TestSearchNotesRejectsBadArgumentsBackToTheModel(t *testing.T) {
	var searched []string
	ts := newToolset(searchFunc(func(_ context.Context, q string, _ int) ([]note.Note, error) {
		searched = append(searched, q)
		return nil, nil
	}))
	cases := map[string]string{
		"malformed json": `{"query":`,
		"not an object":  `"milk"`,
		"missing query":  `{}`,
		"wrong type":     `{"query":42}`,
		"unknown field":  `{"query":"milk","limit":5}`,
		"blank query":    `{"query":"   "}`,
		"nul byte":       `{"query":"mi\u0000lk"}`,
		"too long":       `{"query":"` + strings.Repeat("a", 201) + `"}`,
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			out, err := ts.run(context.Background(), "search_notes", args)
			if err != nil {
				t.Fatalf("err = %v, want the problem returned to the model", err)
			}
			if !strings.HasPrefix(out, `{"error":`) {
				t.Errorf("result = %s, want an error object", out)
			}
		})
	}
	if len(searched) != 0 {
		t.Errorf("searched %v, want no search for bad arguments", searched)
	}
}

func TestUnknownToolIsReportedToTheModel(t *testing.T) {
	out, err := newToolset(nil).run(context.Background(), "drop_tables", `{}`)
	if err != nil || out != `{"error":"unknown tool \"drop_tables\""}` {
		t.Errorf("got %s, %v", out, err)
	}
}

func TestSearchFailureAbortsTheStream(t *testing.T) {
	boom := errors.New("db down")
	ts := newToolset(searchFunc(func(context.Context, string, int) ([]note.Note, error) { return nil, boom }))
	if _, err := ts.run(context.Background(), "search_notes", `{"query":"milk"}`); !errors.Is(err, boom) {
		t.Errorf("err = %v, want the search error", err)
	}
}

func TestSnippetCutsByRune(t *testing.T) {
	if got := snippet("สวัสดีครับ", 3); got != "สวั…" {
		t.Errorf("snippet = %q", got)
	}
	if got := snippet("short", 10); got != "short" {
		t.Errorf("snippet = %q", got)
	}
}
