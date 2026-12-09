package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/GA-MO/go-template/internal/chat"
)

type chatRequest struct {
	ID        string      `json:"id,omitempty" maxLength:"200" doc:"Chat ID that useChat sends. The server does not store chats, so it ignores it."`
	Trigger   string      `json:"trigger,omitempty" enum:"submit-message,regenerate-message" doc:"Sent by useChat. Ignored: the answer always continues the messages as sent."`
	MessageID string      `json:"messageId,omitempty" maxLength:"200" doc:"Sent by useChat when it regenerates a message. Ignored."`
	Messages  []uiMessage `json:"messages" minItems:"1" maxItems:"100" doc:"The messages array that useChat from @ai-sdk/react keeps, oldest first."`

	history []chat.Message
}

type uiMessage struct {
	_        struct{} `json:"-" additionalProperties:"true"`
	ID       string   `json:"id" minLength:"1" maxLength:"100"`
	Role     string   `json:"role" enum:"user,assistant"`
	Metadata any      `json:"metadata,omitempty"`
	Parts    []uiPart `json:"parts" minItems:"1" maxItems:"50"`
}

type uiPart map[string]any

func (uiPart) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type:                 huma.TypeObject,
		Description:          "An AI SDK UI message part. Accepted types: text, reasoning, step-start, file, reasoning-file and tool-<name>. File parts take only a base64 data URL.",
		Properties:           map[string]*huma.Schema{"type": {Type: huma.TypeString, Examples: []any{"text"}}},
		Required:             []string{"type"},
		AdditionalProperties: true,
	}
}

var (
	base64DataURL = regexp.MustCompile(`^data:[\w.+-]+/[\w.+-]+(?:;[\w.+-]+=[^;,]*)*;base64,(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=|[A-Za-z0-9+/]{4})$`)
	toolName      = regexp.MustCompile(`^[\w-]{1,64}$`)
	filePartKeys  = map[string]bool{"type": true, "mediaType": true, "filename": true, "url": true, "providerMetadata": true}
)

const partTypes = "Part type must be text, reasoning, step-start, file, reasoning-file or tool-<name> (name up to 64 letters, digits, _ or -)."

func (r *chatRequest) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	var errs []error
	r.history = make([]chat.Message, 0, len(r.Messages))
	for i, m := range r.Messages {
		msg := chat.Message{Role: chat.Role(m.Role)}
		for j, raw := range m.Parts {
			at := fmt.Sprintf("messages[%d].parts[%d]", i, j)
			fail := func(field, msg string, value any) {
				loc := at
				if field != "" {
					loc += "." + field
				}
				errs = append(errs, &huma.ErrorDetail{Location: prefix.With(loc), Message: msg, Value: value})
			}
			if part, ok := parsePart(raw, fail); ok && part != nil {
				msg.Parts = append(msg.Parts, part)
			}
		}
		r.history = append(r.history, msg)
	}
	return errs
}

func parsePart(p uiPart, fail func(field, msg string, value any)) (chat.Part, bool) {
	typ, _ := p["type"].(string)
	switch {
	case typ == "text":
		text, ok := p["text"].(string)
		if !ok {
			fail("text", "text must be a string", p["text"])
			return nil, false
		}
		return chat.Text{Text: text}, checkTextState(p, fail)
	case typ == "reasoning":
		if _, ok := p["text"].(string); !ok {
			fail("text", "text must be a string", p["text"])
			return nil, false
		}
		return nil, checkTextState(p, fail)
	case typ == "step-start":
		return chat.StepBoundary{}, true
	case typ == "file" || typ == "reasoning-file":
		return parseFile(p, typ, fail)
	case strings.HasPrefix(typ, "tool-") && toolName.MatchString(strings.TrimPrefix(typ, "tool-")):
		return parseTool(p, strings.TrimPrefix(typ, "tool-"), fail)
	case strings.HasPrefix(typ, "tool-") && finished(p) && inventedToolName(strings.TrimPrefix(typ, "tool-")):
		return parseTool(p, strings.TrimPrefix(typ, "tool-"), fail)
	}
	fail("type", partTypes, p["type"])
	return nil, false
}

func finished(p uiPart) bool {
	return p["state"] == "output-available" || p["state"] == "output-error"
}

func inventedToolName(name string) bool {
	n := chat.UTF16Len(name)
	return n >= 1 && n <= 256 && !strings.ContainsFunc(name, unicode.IsControl)
}

func checkTextState(p uiPart, fail func(field, msg string, value any)) bool {
	if state, present := p["state"]; present && state != "streaming" && state != "done" {
		fail("state", "state must be streaming or done", state)
		return false
	}
	return true
}

func parseFile(p uiPart, typ string, fail func(field, msg string, value any)) (chat.Part, bool) {
	var extra []string
	for k := range p {
		if !filePartKeys[k] {
			extra = append(extra, k)
		}
	}
	if len(extra) > 0 {
		fail("", "File parts accept only type, mediaType, filename, url and providerMetadata. Remove "+strings.Join(extra, ", ")+".", nil)
		return nil, false
	}
	ok := true
	mediaType, isString := p["mediaType"].(string)
	if !isString || mediaType == "" || chat.UTF16Len(mediaType) > 255 {
		fail("mediaType", "mediaType must be 1 to 255 characters, such as image/png", p["mediaType"])
		ok = false
	}
	filename, isString := p["filename"].(string)
	if v, present := p["filename"]; present && (!isString || chat.UTF16Len(filename) > 255) {
		fail("filename", "filename must be text of up to 255 characters", v)
		ok = false
	}
	url, isString := p["url"].(string)
	if !isString || !base64DataURL.MatchString(url) {
		fail("url", "url must be a base64 data URL such as data:image/png;base64,iVBORw0KGgo=. Remote URLs are not accepted.", nil)
		ok = false
	}
	if v, present := p["providerMetadata"]; present {
		if _, isObject := v.(map[string]any); !isObject {
			fail("providerMetadata", "providerMetadata must be an object", v)
			ok = false
		}
	}
	if !ok || typ == "reasoning-file" {
		return nil, ok
	}
	return chat.File{MediaType: mediaType, Filename: filename, URL: url}, true
}

func parseTool(p uiPart, name string, fail func(field, msg string, value any)) (chat.Part, bool) {
	callID, isString := p["toolCallId"].(string)
	if !isString || callID == "" {
		fail("toolCallId", "toolCallId must be a non-empty string", p["toolCallId"])
		return nil, false
	}
	state, _ := p["state"].(string)
	terminal := state == "output-available" || state == "output-error"
	if state != "input-streaming" && state != "input-available" && !terminal {
		fail("state", "state must be input-streaming, input-available, output-available or output-error. This server has no tools that need approval.", p["state"])
		return nil, false
	}
	errorText, isString := p["errorText"].(string)
	if state == "output-error" && !isString {
		fail("errorText", "errorText must be a string when state is output-error", p["errorText"])
		return nil, false
	}

	rawInput, hasInput := p["input"]
	input, _ := json.Marshal(rawInput)
	if !chat.IsTool(name) && !terminal {
		fail("type", fmt.Sprintf("No tool schema found for tool part %s", name), p["type"])
		return nil, false
	}
	if chat.IsTool(name) && state != "input-streaming" && (state != "output-error" || hasInput) {
		keptAsHistory := state == "output-error" || state == "output-available" && string(input) == "{}"
		if err := chat.CheckToolInput(name, input); err != nil && !keptAsHistory {
			fail("input", err.Error(), rawInput)
			return nil, false
		}
	}

	use := chat.ToolUse{CallID: callID, Name: name}
	if hasInput {
		use.Input = input
	}
	switch state {
	case "output-available":
		output, _ := json.Marshal(p["output"])
		use.Result = chat.ToolOutput{JSON: output}
	case "output-error":
		use.Result = chat.ToolError{Text: errorText}
	}
	return use, true
}

const (
	chatErrorText      = "The assistant hit an error. Try again."
	streamProtocolNote = "AI SDK UI message stream (x-vercel-ai-ui-message-stream: v1). Read it with useChat from @ai-sdk/react, or readUIMessageStream from ai."
)

type uiChunk struct {
	Type           string          `json:"type"`
	ID             string          `json:"id,omitempty"`
	ToolCallID     string          `json:"toolCallId,omitempty"`
	ToolName       string          `json:"toolName,omitempty"`
	Input          json.RawMessage `json:"input,omitempty"`
	Dynamic        *bool           `json:"dynamic,omitempty"`
	InputTextDelta string          `json:"inputTextDelta,omitempty"`
	Delta          string          `json:"delta,omitempty"`
	Output         json.RawMessage `json:"output,omitempty"`
	ErrorText      string          `json:"errorText,omitempty"`
	FinishReason   string          `json:"finishReason,omitempty"`
}

func toChunk(e chat.Event) uiChunk {
	switch e := e.(type) {
	case chat.StepStarted:
		return uiChunk{Type: "start-step"}
	case chat.TextStarted:
		return uiChunk{Type: "text-start", ID: e.ID}
	case chat.TextDelta:
		return uiChunk{Type: "text-delta", ID: e.ID, Delta: e.Text}
	case chat.TextEnded:
		return uiChunk{Type: "text-end", ID: e.ID}
	case chat.ToolInputStarted:
		c := uiChunk{Type: "tool-input-start", ToolCallID: e.CallID, ToolName: e.Name}
		if !chat.IsTool(e.Name) {
			c.Dynamic = new(false)
		}
		return c
	case chat.ToolInputDelta:
		return uiChunk{Type: "tool-input-delta", ToolCallID: e.CallID, InputTextDelta: e.Text}
	case chat.ToolCalled:
		return uiChunk{Type: "tool-input-available", ToolCallID: e.CallID, ToolName: e.Name, Input: e.Input}
	case chat.ToolInputRejected:
		if e.KnownTool {
			return uiChunk{Type: "tool-input-error", ToolCallID: e.CallID, ToolName: e.Name, Input: e.Input, ErrorText: fmt.Sprintf("The assistant called %s with input outside its schema.", e.Name)}
		}
		return uiChunk{Type: "tool-input-error", ToolCallID: e.CallID, ToolName: e.Name, Input: e.Input, Dynamic: new(true), ErrorText: chatErrorText}
	case chat.ToolReturned:
		return uiChunk{Type: "tool-output-available", ToolCallID: e.CallID, Output: e.Output}
	case chat.ToolFailed:
		return uiChunk{Type: "tool-output-error", ToolCallID: e.CallID, ErrorText: chatErrorText}
	case chat.StepFinished:
		return uiChunk{Type: "finish-step"}
	case chat.Finished:
		return uiChunk{Type: "finish", FinishReason: string(e.Reason)}
	}
	panic(fmt.Sprintf("no UI chunk for chat event %T", e))
}

type uiStream struct {
	w        io.Writer
	rc       *http.ResponseController
	stepOpen bool
}

func (s *uiStream) send(c uiChunk) error {
	switch c.Type {
	case "start-step":
		s.stepOpen = true
	case "finish-step":
		s.stepOpen = false
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(s.w, "data: %s\n\n", b); err != nil {
		return err
	}
	return s.rc.Flush()
}

func (s *uiStream) fail(err error) {
	_ = s.send(uiChunk{Type: "error", ErrorText: chatErrorText})
	if errors.Is(err, chat.ErrModelRequest) {
		return
	}
	if s.stepOpen {
		_ = s.send(uiChunk{Type: "finish-step"})
	}
	_ = s.send(uiChunk{Type: "finish", FinishReason: "error"})
}

func registerChat(api huma.API, deps Deps, guard *tokenGuard) {
	op := huma.Operation{
		OperationID: "chat",
		Method:      http.MethodPost,
		Path:        "/chat",
		Summary:     "Chat with an assistant that can search notes",
		Description: "Streams an AI SDK UI message stream as Server-Sent Events. Send the messages array that useChat from @ai-sdk/react keeps.",
		Tags:        []string{"AI"},
		Errors:      []int{http.StatusServiceUnavailable},
		Responses: map[string]*huma.Response{
			"200": {
				Description: streamProtocolNote,
				Headers: map[string]*huma.Param{"x-vercel-ai-ui-message-stream": {
					Description: "Stream protocol version. Always v1.",
					Schema:      &huma.Schema{Type: huma.TypeString, Enum: []any{"v1"}},
				}},
				Content: map[string]*huma.MediaType{"text/event-stream": {Schema: &huma.Schema{
					Type:        huma.TypeString,
					Description: "data: lines, each one JSON UI message chunk, ending with data: [DONE].",
				}}},
			},
		},
		Middlewares: huma.Middlewares{func(ctx huma.Context, next func(huma.Context)) {
			if deps.Chat == nil {
				_ = huma.WriteErr(api, ctx, http.StatusServiceUnavailable, "AI chat is not set up on this server. Set AI_API_KEY and restart.")
				return
			}
			next(ctx)
		}},
	}
	guard.protect(api, &op, deps.ChatRateLimit)
	huma.Register(api, op, func(_ context.Context, in *struct{ Body chatRequest }) (*huma.StreamResponse, error) {
		history := in.Body.history
		return &huma.StreamResponse{Body: func(hctx huma.Context) {
			for k, v := range map[string]string{
				"Content-Type":                  "text/event-stream",
				"Cache-Control":                 "no-cache",
				"X-Vercel-AI-UI-Message-Stream": "v1",
				"X-Accel-Buffering":             "no",
			} {
				hctx.SetHeader(k, v)
			}
			hctx.SetStatus(http.StatusOK)
			_, rw := humago.Unwrap(hctx)
			w := hctx.BodyWriter()
			s := &uiStream{w: w, rc: http.NewResponseController(rw)}
			ctx := hctx.Context()
			if s.send(uiChunk{Type: "start"}) != nil {
				return
			}
			err := deps.Chat.Stream(ctx, history, func(e chat.Event) error { return s.send(toChunk(e)) })
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				deps.Logger.ErrorContext(ctx, "chat stream failed", "err", err)
				s.fail(err)
			}
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
			_ = s.rc.Flush()
		}}, nil
	})
}
