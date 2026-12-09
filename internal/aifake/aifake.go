package aifake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Server struct {
	Delay       time.Duration
	ToolName    string
	Arguments   string
	KeepCalling bool
	FailMidway  bool
	FailRequest int
	OmitCallID  bool

	mu       sync.Mutex
	requests []Request
}

type Request struct {
	Header   http.Header `json:"-"`
	Model    string      `json:"model"`
	Messages []Message   `json:"messages"`
	Tools    []struct {
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	} `json:"tools"`
}

type Message struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCallID string          `json:"tool_call_id"`
	ToolCalls  []struct {
		ID       string `json:"id"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	} `json:"tool_calls"`
}

func (m Message) Text() string {
	var s string
	if json.Unmarshal(m.Content, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(m.Content, &parts) == nil {
		var texts []string
		for _, p := range parts {
			if p.Type == "text" {
				texts = append(texts, p.Text)
			}
		}
		return strings.Join(texts, " ")
	}
	return string(m.Content)
}

func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/chat/completions") {
		http.Error(w, `{"error":{"message":"fake AI only serves POST /chat/completions"}}`, http.StatusNotFound)
		return
	}
	var req Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
		http.Error(w, `{"error":{"message":"invalid request body"}}`, http.StatusBadRequest)
		return
	}
	req.Header = r.Header.Clone()
	s.mu.Lock()
	s.requests = append(s.requests, req)
	n := len(s.requests)
	s.mu.Unlock()
	if n == s.FailRequest {
		http.Error(w, `{"error":{"message":"the fake model refuses this request"}}`, http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	last := req.Messages[len(req.Messages)-1]
	if len(req.Tools) == 0 || last.Role == "tool" && !s.KeepCalling {
		s.reply(w, r, last.Text())
		return
	}
	name, args := s.ToolName, s.Arguments
	if name == "" {
		name = req.Tools[0].Function.Name
	}
	if args == "" {
		b, err := json.Marshal(map[string]any{"query": lastWord(last.Text())})
		if err != nil {
			return
		}
		args = string(b)
	}
	id := fmt.Sprintf("call_%d", len(req.Messages))
	if s.OmitCallID {
		id = ""
	}
	s.callTool(w, r, name, id, args)
}

func (s *Server) callTool(w http.ResponseWriter, r *http.Request, name, id, args string) {
	half := len(args) / 2
	s.send(w, r, map[string]any{"tool_calls": []any{map[string]any{
		"index": 0, "id": id, "type": "function",
		"function": map[string]any{"name": name, "arguments": args[:half]},
	}}}, nil)
	s.send(w, r, map[string]any{"tool_calls": []any{map[string]any{
		"index": 0, "function": map[string]any{"arguments": args[half:]},
	}}}, nil)
	s.finish(w, r, "tool_calls")
}

func (s *Server) reply(w http.ResponseWriter, r *http.Request, toolResult string) {
	text := "This is the fake model. The tool returned: " + toolResult
	sent := 0
	for word := range strings.SplitAfterSeq(text, " ") {
		if s.FailMidway && sent == 3 {
			panic(http.ErrAbortHandler)
		}
		if !s.send(w, r, map[string]any{"content": word}, nil) {
			return
		}
		sent++
	}
	s.finish(w, r, "stop")
}

func (s *Server) finish(w http.ResponseWriter, r *http.Request, reason string) {
	if s.send(w, r, map[string]any{}, &reason) {
		fmt.Fprint(w, "data: [DONE]\n\n")
	}
}

func (s *Server) send(w http.ResponseWriter, r *http.Request, delta map[string]any, finish *string) bool {
	select {
	case <-r.Context().Done():
		return false
	case <-time.After(s.Delay):
	}
	chunk, err := json.Marshal(map[string]any{
		"id": "chatcmpl-fake", "object": "chat.completion.chunk", "created": 0, "model": "fake",
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}},
	})
	if err != nil {
		return false
	}
	fmt.Fprintf(w, "data: %s\n\n", chunk)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	return true
}

func lastWord(s string) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return "note"
	}
	return strings.Trim(words[len(words)-1], "?.!,")
}
