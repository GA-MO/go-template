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
	Delay time.Duration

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
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

func (m Message) Text() string {
	var s string
	if json.Unmarshal(m.Content, &s) == nil {
		return s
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
	s.mu.Unlock()

	w.Header().Set("Content-Type", "text/event-stream")
	last := req.Messages[len(req.Messages)-1]
	if last.Role == "tool" || len(req.Tools) == 0 {
		s.reply(w, r, last.Text())
		return
	}
	s.callTool(w, r, req.Tools[0].Function.Name, last.Text())
}

func (s *Server) callTool(w http.ResponseWriter, r *http.Request, name, query string) {
	args, err := json.Marshal(map[string]any{"query": lastWord(query)})
	if err != nil {
		return
	}
	half := len(args) / 2
	s.send(w, r, map[string]any{"tool_calls": []any{map[string]any{
		"index": 0, "id": "call_1", "type": "function",
		"function": map[string]any{"name": name, "arguments": string(args[:half])},
	}}}, nil)
	s.send(w, r, map[string]any{"tool_calls": []any{map[string]any{
		"index": 0, "function": map[string]any{"arguments": string(args[half:])},
	}}}, nil)
	s.finish(w, r, "tool_calls")
}

func (s *Server) reply(w http.ResponseWriter, r *http.Request, toolResult string) {
	text := "This is the fake model. The tool returned: " + toolResult
	for word := range strings.SplitAfterSeq(text, " ") {
		if !s.send(w, r, map[string]any{"content": word}, nil) {
			return
		}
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
