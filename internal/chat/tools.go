package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/shared"

	"github.com/GA-MO/go-template/internal/note"
)

type NoteSearcher interface {
	Search(ctx context.Context, query string, limit int) (note.SearchResult, error)
}

var ErrInvalidToolInput = errors.New("tool input does not match its schema")

type toolInput interface {
	run(ctx context.Context, notes NoteSearcher) (any, error)
}

type tool struct {
	description string
	parameters  map[string]any
	parse       func(raw []byte) (toolInput, error)
}

var tools = map[string]tool{
	"searchNotes": {
		description: "Search the user notes by words in the title or body. Returns the newest matches first.",
		parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"minLength":   1,
					"maxLength":   maxQueryLength,
					"description": "Words to look for in note titles and bodies",
				},
				"limit": map[string]any{
					"type":        "integer",
					"minimum":     1,
					"maximum":     maxSearchLimit,
					"default":     defaultSearchLimit,
					"description": "How many notes to return, 1 to 10",
				},
			},
			"required":             []string{"query"},
			"additionalProperties": false,
		},
		parse: parseSearchNotes,
	},
}

func IsTool(name string) bool {
	_, ok := tools[name]
	return ok
}

func CheckToolInput(name string, input json.RawMessage) error {
	t, ok := tools[name]
	if !ok {
		return fmt.Errorf("no tool named %q", name)
	}
	_, err := t.parse(input)
	return err
}

func toolParams() []openai.ChatCompletionToolUnionParam {
	out := make([]openai.ChatCompletionToolUnionParam, 0, len(tools))
	for _, name := range slices.Sorted(maps.Keys(tools)) {
		t := tools[name]
		out = append(out, openai.ChatCompletionFunctionTool(shared.FunctionDefinitionParam{
			Name:        name,
			Description: openai.String(t.description),
			Parameters:  t.parameters,
		}))
	}
	return out
}

const (
	maxQueryLength     = 100
	maxSearchLimit     = 10
	defaultSearchLimit = 5
	excerptLength      = 280
)

type searchNotesInput struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

type foundNote struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Excerpt string `json:"excerpt"`
}

type searchNotesOutput struct {
	Total int         `json:"total"`
	Notes []foundNote `json:"notes"`
}

func parseSearchNotes(raw []byte) (toolInput, error) {
	var args struct {
		Query *string         `json:"query"`
		Limit json.RawMessage `json:"limit"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&args); err != nil || dec.More() {
		return nil, fmt.Errorf("%w: arguments must be one JSON object", ErrInvalidToolInput)
	}
	if args.Query == nil {
		return nil, fmt.Errorf("%w: query is required", ErrInvalidToolInput)
	}
	in := searchNotesInput{Query: strings.TrimSpace(*args.Query), Limit: defaultSearchLimit}
	if n := UTF16Len(in.Query); n < 1 || n > maxQueryLength || strings.ContainsRune(in.Query, 0) {
		return nil, fmt.Errorf("%w: query must be 1 to %d characters of text", ErrInvalidToolInput, maxQueryLength)
	}
	if args.Limit != nil {
		var l float64
		if err := json.Unmarshal(args.Limit, &l); err != nil || string(args.Limit) == "null" || l != math.Trunc(l) || l < 1 || l > maxSearchLimit {
			return nil, fmt.Errorf("%w: limit must be a whole number from 1 to %d", ErrInvalidToolInput, maxSearchLimit)
		}
		in.Limit = int(l)
	}
	return in, nil
}

func (in searchNotesInput) run(ctx context.Context, notes NoteSearcher) (any, error) {
	found, err := notes.Search(ctx, in.Query, in.Limit)
	if err != nil {
		return nil, err
	}
	out := searchNotesOutput{Total: found.Total, Notes: make([]foundNote, len(found.Notes))}
	for i, n := range found.Notes {
		out.Notes[i] = foundNote{ID: n.ID.String(), Title: n.Title, Excerpt: excerpt(n.Body)}
	}
	return out, nil
}

func UTF16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

func excerpt(s string) string {
	if utf8.RuneCountInString(s) <= excerptLength {
		return s
	}
	return string([]rune(s)[:excerptLength])
}
