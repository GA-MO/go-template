package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"

	"github.com/GA-MO/go-template/internal/note"
)

type NoteSearcher interface {
	Search(ctx context.Context, query string, limit int) ([]note.Note, error)
}

type tool struct {
	description string
	parameters  map[string]any
	run         func(ctx context.Context, args []byte) (any, error)
}

type toolset map[string]tool

type argError struct{ msg string }

func (e argError) Error() string { return e.msg }

func newToolset(notes NoteSearcher) toolset {
	return toolset{
		"search_notes": searchNotes(notes),
	}
}

func (ts toolset) params() []openai.ChatCompletionToolUnionParam {
	out := make([]openai.ChatCompletionToolUnionParam, 0, len(ts))
	for _, name := range slices.Sorted(maps.Keys(ts)) {
		t := ts[name]
		out = append(out, openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
			Name:        name,
			Description: openai.String(t.description),
			Parameters:  t.parameters,
			Strict:      openai.Bool(true),
		}))
	}
	return out
}

func (ts toolset) run(ctx context.Context, name, args string) (string, error) {
	t, ok := ts[name]
	if !ok {
		return toolError(fmt.Sprintf("unknown tool %q", name)), nil
	}
	result, err := t.run(ctx, []byte(args))
	var bad argError
	switch {
	case err == nil:
	case errors.As(err, &bad):
		return toolError(bad.msg), nil
	default:
		return "", fmt.Errorf("tool %s: %w", name, err)
	}
	out, err := json.Marshal(result)
	if err != nil {
		return "", fmt.Errorf("tool %s: encode result: %w", name, err)
	}
	return string(out), nil
}

func toolError(msg string) string {
	out, _ := json.Marshal(map[string]string{"error": msg})
	return string(out)
}

func decodeArgs(args []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return argError{"arguments must be a JSON object matching the schema: " + err.Error()}
	}
	return nil
}

type noteHit struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}

func searchNotes(notes NoteSearcher) tool {
	return tool{
		description: "Find the user's notes whose title or body contains the query text, newest first.",
		parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "Text to look for, case-insensitive. One or two words work best.",
				},
			},
			"required":             []string{"query"},
			"additionalProperties": false,
		},
		run: func(ctx context.Context, raw []byte) (any, error) {
			var args struct {
				Query string `json:"query"`
			}
			if err := decodeArgs(raw, &args); err != nil {
				return nil, err
			}
			query := strings.TrimSpace(args.Query)
			if query == "" || utf8.RuneCountInString(query) > 200 || strings.ContainsRune(query, 0) {
				return nil, argError{"query must be 1 to 200 characters of text"}
			}
			found, err := notes.Search(ctx, query, 5)
			if err != nil {
				return nil, err
			}
			hits := make([]noteHit, len(found))
			for i, n := range found {
				hits[i] = noteHit{ID: n.ID.String(), Title: n.Title, Snippet: snippet(n.Body, 200)}
			}
			return hits, nil
		},
	}
}

func snippet(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit]) + "…"
}
