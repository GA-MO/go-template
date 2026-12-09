package chat_test

import (
	"context"
	"encoding/json"
	"errors"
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

func newClient(t *testing.T) (*chat.Client, *aifake.Server, *note.Service) {
	t.Helper()
	fake := &aifake.Server{}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	notes := note.NewService(pgtest.Pool(t))
	c := chat.New(config.AI{BaseURL: srv.URL + "/v1", APIKey: "test", Model: "fake/model"}, notes)
	return c, fake, notes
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

func TestStreamCallsSearchToolThenStreamsAnswer(t *testing.T) {
	c, fake, notes := newClient(t)
	if _, err := notes.Create(context.Background(), note.Draft{Title: "Groceries", Body: "milk and eggs"}); err != nil {
		t.Fatal(err)
	}

	events := collect(t, c, []chat.Message{{Role: chat.User, Content: "what should I buy? milk"}})

	call, ok := events[0].(chat.ToolCall)
	if !ok || call.Name != "search_notes" || call.Arguments != `{"query":"milk"}` {
		t.Fatalf("first event = %#v, want search_notes tool call", events[0])
	}
	var text strings.Builder
	deltas := 0
	for _, e := range events[1 : len(events)-1] {
		d, ok := e.(chat.Delta)
		if !ok {
			t.Fatalf("unexpected event %#v", e)
		}
		deltas++
		text.WriteString(d.Text)
	}
	if deltas < 5 {
		t.Errorf("got %d deltas, want the answer streamed in many chunks", deltas)
	}
	if !strings.Contains(text.String(), "Groceries") {
		t.Errorf("answer %q does not include the note found by the tool", text.String())
	}
	if _, ok := events[len(events)-1].(chat.Done); !ok {
		t.Errorf("last event = %#v, want Done", events[len(events)-1])
	}

	reqs := fake.Requests()
	if len(reqs) != 2 {
		t.Fatalf("model called %d times, want 2", len(reqs))
	}
	if reqs[0].Model != "fake/model" || reqs[0].Messages[0].Role != "system" {
		t.Errorf("first request = %+v", reqs[0])
	}
	toolMsg := reqs[1].Messages[len(reqs[1].Messages)-1]
	var hits []map[string]string
	if err := json.Unmarshal([]byte(toolMsg.Text()), &hits); err != nil || len(hits) != 1 || hits[0]["title"] != "Groceries" {
		t.Errorf("tool result sent to model = %s", toolMsg.Text())
	}
}

func TestClientIgnoresOpenAIEnvironment(t *testing.T) {
	t.Setenv("OPENAI_ORG_ID", "org-leak")
	t.Setenv("OPENAI_PROJECT_ID", "proj-leak")
	t.Setenv("OPENAI_CUSTOM_HEADERS", "X-Leak: yes")
	t.Setenv("OPENAI_BASE_URL", "http://127.0.0.1:1/v1")
	c, fake, _ := newClient(t)

	collect(t, c, []chat.Message{{Role: chat.User, Content: "hi"}})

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
	c, _, _ := newClient(t)
	stop := errors.New("client went away")
	err := c.Stream(context.Background(), []chat.Message{{Role: chat.User, Content: "hi"}}, func(chat.Event) error { return stop })
	if !errors.Is(err, stop) {
		t.Errorf("err = %v, want emit error", err)
	}
}

func TestStreamReportsModelErrors(t *testing.T) {
	notes := note.NewService(pgtest.Pool(t))
	c := chat.New(config.AI{BaseURL: "http://127.0.0.1:1/v1", APIKey: "test", Model: "m"}, notes)
	err := c.Stream(context.Background(), []chat.Message{{Role: chat.User, Content: "hi"}}, func(chat.Event) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "model stream") {
		t.Errorf("err = %v, want model stream error", err)
	}
}
