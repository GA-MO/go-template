package chat

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/openai/openai-go/v3"

	"github.com/GA-MO/go-template/internal/note"
)

type searchFunc func(ctx context.Context, query string, limit int) (note.SearchResult, error)

func (f searchFunc) Search(ctx context.Context, query string, limit int) (note.SearchResult, error) {
	return f(ctx, query, limit)
}

func TestSearchNotesInput(t *testing.T) {
	valid := map[string]string{
		`{"query":" milk "}`:                           `{"query":"milk","limit":5}`,
		`{"query":"milk","limit":10}`:                  `{"query":"milk","limit":10}`,
		`{"query":"milk","limit":2.0}`:                 `{"query":"milk","limit":2}`,
		`{"query":"milk","extra":true}`:                `{"query":"milk","limit":5}`,
		`{"query":"` + strings.Repeat("ก", 100) + `"}`: `{"query":"` + strings.Repeat("ก", 100) + `","limit":5}`,
	}
	for raw, want := range valid {
		in, err := parseSearchNotes([]byte(raw))
		got, _ := json.Marshal(in)
		if err != nil || string(got) != want {
			t.Errorf("%s: got %s, %v; want %s", raw, got, err, want)
		}
	}
	invalid := []string{
		`{"query":`, `"milk"`, `[]`, `null`, `{}`, `{"query":null}`, `{"query":42}`, `{"query":"   "}`,
		`{"query":"mi\u0000lk"}`, `{"query":"` + strings.Repeat("a", 101) + `"}`,
		`{"query":"a","limit":0}`, `{"query":"a","limit":11}`, `{"query":"a","limit":-1}`, `{"query":"a","limit":2.5}`,
		`{"query":"a","limit":"5"}`, `{"query":"a","limit":null}`, `{"query":"a"} {"query":"b"}`,
	}
	for _, raw := range invalid {
		if _, err := parseSearchNotes([]byte(raw)); !errors.Is(err, ErrInvalidToolInput) {
			t.Errorf("%s: err = %v, want ErrInvalidToolInput", raw, err)
		}
	}
}

func TestSearchNotesOutputCutsExcerptsByCharacter(t *testing.T) {
	body := strings.Repeat("ข", excerptLength+5)
	out, err := searchNotesInput{Query: "ข", Limit: 1}.run(context.Background(), searchFunc(func(context.Context, string, int) (note.SearchResult, error) {
		return note.SearchResult{Notes: []note.Note{{Title: "t", Body: body}}, Total: 7}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	got := out.(searchNotesOutput)
	if got.Total != 7 || got.Notes[0].Excerpt != strings.Repeat("ข", excerptLength) {
		t.Errorf("got total %d excerpt of %d bytes", got.Total, len(got.Notes[0].Excerpt))
	}
}

func TestToolFailureIsReportedAndHiddenFromTheModel(t *testing.T) {
	c := &Client{logger: slog.New(slog.DiscardHandler), notes: searchFunc(func(context.Context, string, int) (note.SearchResult, error) {
		return note.SearchResult{}, errors.New("db password=hunter2 refused")
	})}
	var events []Event
	call := openai.ChatCompletionMessageToolCallUnion{ID: "c1", Function: openai.ChatCompletionMessageFunctionToolCallFunction{Name: "searchNotes", Arguments: `{"query":"milk"}`}}
	result, err := c.callTool(context.Background(), call, func(e Event) error { events = append(events, e); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[1] != (ToolFailed{CallID: "c1"}) {
		t.Errorf("events = %#v", events)
	}
	if strings.Contains(result, "hunter2") || !strings.Contains(result, `"error"`) {
		t.Errorf("model was told %s", result)
	}
}

func TestBlankArgumentsCountAsAnEmptyObject(t *testing.T) {
	c := &Client{logger: slog.New(slog.DiscardHandler)}
	var events []Event
	call := openai.ChatCompletionMessageToolCallUnion{ID: "c1", Function: openai.ChatCompletionMessageFunctionToolCallFunction{Name: "searchNotes", Arguments: "  "}}
	if _, err := c.callTool(context.Background(), call, func(e Event) error { events = append(events, e); return nil }); err != nil {
		t.Fatal(err)
	}
	if r, ok := events[0].(ToolInputRejected); !ok || string(r.Input) != "{}" {
		t.Errorf("events = %#v, want a rejection whose input is {}", events)
	}
}

func TestFinishReasons(t *testing.T) {
	cases := map[string]FinishReason{
		"stop": FinishStop, "length": FinishLength, "content_filter": FinishContentFilter,
		"tool_calls": FinishToolCalls, "function_call": FinishToolCalls, "": FinishOther, "weird": FinishOther,
	}
	for in, want := range cases {
		if got := finishReason(in); got != want {
			t.Errorf("finishReason(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestQueryLengthCountsLikeZod(t *testing.T) {
	if _, err := parseSearchNotes([]byte(`{"query":"` + strings.Repeat("😀", 50) + `"}`)); err != nil {
		t.Errorf("50 emoji are 100 UTF-16 units: %v", err)
	}
	if _, err := parseSearchNotes([]byte(`{"query":"` + strings.Repeat("😀", 51) + `"}`)); !errors.Is(err, ErrInvalidToolInput) {
		t.Errorf("51 emoji are 102 UTF-16 units: err = %v", err)
	}
}
