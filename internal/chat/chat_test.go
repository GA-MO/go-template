package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GA-MO/go-template/internal/aifake"
	"github.com/GA-MO/go-template/internal/chat"
	"github.com/GA-MO/go-template/internal/config"
	"github.com/GA-MO/go-template/internal/note"
	"github.com/GA-MO/go-template/internal/pgtest"
)

func TestMain(m *testing.M) { pgtest.Main(m) }

func newClient(t *testing.T, fake *aifake.Server) (*chat.Client, *note.Service) {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	notes := note.NewService(pgtest.Pool(t))
	c := chat.New(config.AI{BaseURL: srv.URL + "/v1", APIKey: "test", Model: "fake/model"}, notes, slog.New(slog.DiscardHandler))
	return c, notes
}

func asks(text string) []chat.Message {
	return []chat.Message{{Role: chat.User, Parts: []chat.Part{chat.Text{Text: text}}}}
}

func collect(t *testing.T, c *chat.Client, history []chat.Message) []chat.Event {
	t.Helper()
	var events []chat.Event
	err := c.Stream(context.Background(), history, func(e chat.Event) error {
		events = append(events, e)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return events
}

func kinds(events []chat.Event) string {
	var out []string
	for i, e := range events {
		name := strings.TrimPrefix(fmt.Sprintf("%T", e), "chat.")
		if i > 0 && name == "TextDelta" && out[len(out)-1] == "TextDelta+" {
			continue
		}
		if name == "TextDelta" {
			name = "TextDelta+"
		}
		out = append(out, name)
	}
	return strings.Join(out, " ")
}

func TestStreamCallsSearchNotesThenAnswersInSteps(t *testing.T) {
	fake := &aifake.Server{}
	c, notes := newClient(t, fake)
	if _, err := notes.Create(context.Background(), note.Draft{Title: "Groceries", Body: "milk and eggs"}); err != nil {
		t.Fatal(err)
	}

	events := collect(t, c, asks("what should I buy? milk"))

	want := "StepStarted ToolInputStarted ToolInputDelta ToolInputDelta ToolCalled ToolReturned StepFinished " +
		"StepStarted TextStarted TextDelta+ TextEnded StepFinished Finished"
	if got := kinds(events); got != want {
		t.Fatalf("events:\n got %s\nwant %s", got, want)
	}
	called := events[4].(chat.ToolCalled)
	if called.Name != "searchNotes" || string(called.Input) != `{"query":"milk","limit":5}` {
		t.Errorf("tool call = %+v %s", called, called.Input)
	}
	var out struct {
		Total int `json:"total"`
		Notes []struct{ Title, Excerpt string }
	}
	if err := json.Unmarshal(events[5].(chat.ToolReturned).Output, &out); err != nil || out.Total != 1 || out.Notes[0].Excerpt != "milk and eggs" {
		t.Errorf("tool output = %s", events[5].(chat.ToolReturned).Output)
	}
	if f := events[len(events)-1].(chat.Finished); f.Reason != chat.FinishStop {
		t.Errorf("finish = %q", f.Reason)
	}

	reqs := fake.Requests()
	if len(reqs) != 2 || reqs[0].Model != "fake/model" || reqs[0].Messages[0].Role != "system" {
		t.Fatalf("requests = %+v", reqs)
	}
	toolMsg := reqs[1].Messages[len(reqs[1].Messages)-1]
	if toolMsg.Role != "tool" || !strings.Contains(toolMsg.Text(), `"total":1`) {
		t.Errorf("tool result sent to model = %+v", toolMsg)
	}
}

func TestHistorySendsEachStepAndToolResultToTheModel(t *testing.T) {
	fake := &aifake.Server{}
	c, _ := newClient(t, fake)
	history := []chat.Message{
		{Role: chat.User, Parts: []chat.Part{
			chat.Text{Text: "what is in this?"},
			chat.File{MediaType: "image/png", URL: "data:image/png;base64,iVBORw0KGgo="},
		}},
		{Role: chat.Assistant, Parts: []chat.Part{
			chat.StepBoundary{},
			chat.ToolUse{CallID: "c1", Name: "searchNotes", Input: json.RawMessage(`{"query":"milk"}`), Result: chat.ToolOutput{JSON: json.RawMessage(`{"total":0,"notes":[]}`)}},
			chat.ToolUse{CallID: "c2", Name: "searchNotes", Input: json.RawMessage(`{"query":"x"}`)},
			chat.StepBoundary{},
			chat.Text{Text: "Nothing "},
			chat.Text{Text: "found."},
		}},
		{Role: chat.User, Parts: []chat.Part{chat.Text{Text: "ok bread"}}},
	}

	collect(t, c, history)

	msgs := fake.Requests()[0].Messages
	var roles []string
	for _, m := range msgs {
		roles = append(roles, m.Role)
	}
	if got := strings.Join(roles, ","); got != "system,user,assistant,tool,assistant,user" {
		t.Fatalf("roles = %s", got)
	}
	if !strings.Contains(string(msgs[1].Content), `"image_url"`) || msgs[1].Text() != "what is in this?" {
		t.Errorf("user content = %s", msgs[1].Content)
	}
	if len(msgs[2].ToolCalls) != 1 || msgs[2].ToolCalls[0].ID != "c1" || msgs[3].ToolCallID != "c1" {
		t.Errorf("tool step = %+v then %+v; the call without a result must be left out", msgs[2], msgs[3])
	}
	if msgs[4].Text() != "Nothing found." {
		t.Errorf("answer step = %s", msgs[4].Content)
	}
}

func TestBadToolCallsAreReportedAndTheModelContinues(t *testing.T) {
	cases := []struct {
		name, tool, args string
		known            bool
		input            string
	}{
		{"input outside the schema", "searchNotes", `{"query":"","limit":500}`, true, `{"query":"","limit":500}`},
		{"arguments that are not JSON", "searchNotes", `{"query":`, true, `"{\"query\":"`},
		{"a tool that does not exist", "deleteEverything", `{}`, false, `{}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &aifake.Server{ToolName: tc.tool, Arguments: tc.args}
			c, _ := newClient(t, fake)
			events := collect(t, c, asks("hi"))
			rejected, ok := events[4].(chat.ToolInputRejected)
			if !ok || rejected.KnownTool != tc.known || string(rejected.Input) != tc.input {
				t.Fatalf("events = %s, fifth = %+v", kinds(events), events[4])
			}
			if got := kinds(events[5:]); !strings.HasPrefix(got, "StepFinished StepStarted TextStarted") {
				t.Errorf("after the rejection: %s", got)
			}
			toolMsg := fake.Requests()[1].Messages
			if last := toolMsg[len(toolMsg)-1]; last.Role != "tool" || !strings.Contains(last.Text(), `"error"`) {
				t.Errorf("model was told %+v", last)
			}
		})
	}
}

func TestStepLimitEndsWithToolCalls(t *testing.T) {
	fake := &aifake.Server{KeepCalling: true}
	c, _ := newClient(t, fake)
	events := collect(t, c, asks("loop"))
	if f, ok := events[len(events)-1].(chat.Finished); !ok || f.Reason != chat.FinishToolCalls {
		t.Errorf("last event = %#v", events[len(events)-1])
	}
	if n := len(fake.Requests()); n != chat.MaxSteps {
		t.Errorf("model called %d times, want %d", n, chat.MaxSteps)
	}
}

func TestStreamReportsAModelThatStopsMidAnswer(t *testing.T) {
	fake := &aifake.Server{FailMidway: true}
	c, _ := newClient(t, fake)
	var events []chat.Event
	err := c.Stream(context.Background(), asks("hi"), func(e chat.Event) error {
		events = append(events, e)
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "model stream") {
		t.Fatalf("err = %v", err)
	}
	if got := kinds(events); !strings.HasSuffix(got, "StepStarted TextStarted TextDelta+") {
		t.Errorf("events = %s, want the partial answer and no TextEnded", got)
	}
}

func TestClientIgnoresOpenAIEnvironment(t *testing.T) {
	t.Setenv("OPENAI_ORG_ID", "org-leak")
	t.Setenv("OPENAI_PROJECT_ID", "proj-leak")
	t.Setenv("OPENAI_CUSTOM_HEADERS", "X-Leak: yes")
	t.Setenv("OPENAI_BASE_URL", "http://127.0.0.1:1/v1")
	fake := &aifake.Server{}
	c, _ := newClient(t, fake)

	collect(t, c, asks("hi"))

	h := fake.Requests()[0].Header
	for _, name := range []string{"OpenAI-Organization", "OpenAI-Project", "X-Leak"} {
		if v := h.Get(name); v != "" {
			t.Errorf("request sent %s: %s from the OPENAI_* environment", name, v)
		}
	}
	if got := h.Get("Authorization"); got != "Bearer test" {
		t.Errorf("Authorization = %q, want the key from config", got)
	}
}

func TestStreamStopsWhenEmitFails(t *testing.T) {
	c, _ := newClient(t, &aifake.Server{})
	stop := errors.New("client went away")
	err := c.Stream(context.Background(), asks("hi"), func(chat.Event) error { return stop })
	if !errors.Is(err, stop) {
		t.Errorf("err = %v, want emit error", err)
	}
}

func TestStreamReportsUnreachableModel(t *testing.T) {
	notes := note.NewService(pgtest.Pool(t))
	c := chat.New(config.AI{BaseURL: "http://127.0.0.1:1/v1", APIKey: "test", Model: "m"}, notes, slog.New(slog.DiscardHandler))
	err := c.Stream(context.Background(), asks("hi"), func(chat.Event) error { return nil })
	if !errors.Is(err, chat.ErrModelRequest) {
		t.Errorf("err = %v, want ErrModelRequest", err)
	}
}

func TestToolCallWithoutAnIDGetsOne(t *testing.T) {
	fake := &aifake.Server{OmitCallID: true}
	c, _ := newClient(t, fake)
	events := collect(t, c, asks("milk"))
	started := events[1].(chat.ToolInputStarted)
	called := events[4].(chat.ToolCalled)
	if started.CallID == "" || called.CallID != started.CallID {
		t.Fatalf("start %+v, call %+v", started, called)
	}
	msgs := fake.Requests()[1].Messages
	asked, answered := msgs[len(msgs)-2], msgs[len(msgs)-1]
	if len(asked.ToolCalls) != 1 || asked.ToolCalls[0].ID != started.CallID || answered.ToolCallID != started.CallID {
		t.Errorf("model got call %+v and result for %q, want both %q", asked.ToolCalls, answered.ToolCallID, started.CallID)
	}
}

func TestRefusedRequestStartsNoStep(t *testing.T) {
	for _, n := range []int{1, 2} {
		c, _ := newClient(t, &aifake.Server{FailRequest: n})
		var events []chat.Event
		err := c.Stream(context.Background(), asks("milk"), func(e chat.Event) error {
			events = append(events, e)
			return nil
		})
		if !errors.Is(err, chat.ErrModelRequest) {
			t.Fatalf("request %d: err = %v, want ErrModelRequest", n, err)
		}
		if len(events) > 0 {
			if _, ok := events[len(events)-1].(chat.StepFinished); !ok {
				t.Errorf("request %d: events end with %s, want the last step closed and no new one", n, kinds(events))
			}
		}
	}
}

func TestUserTextAloneIsSentAsAString(t *testing.T) {
	fake := &aifake.Server{}
	c, _ := newClient(t, fake)
	collect(t, c, asks("milk"))
	if got := string(fake.Requests()[0].Messages[1].Content); got != `"milk"` {
		t.Errorf("user content = %s", got)
	}
}
