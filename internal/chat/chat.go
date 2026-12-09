package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"

	"github.com/GA-MO/go-template/internal/config"
)

var (
	ErrModelRequest = errors.New("model request failed")
	functionName    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

const (
	instructions = "You help the user find and summarise their notes. Call searchNotes before answering questions about notes. Answer in the language the user writes."
	MaxSteps     = 5
)

type Role string

const (
	User      Role = "user"
	Assistant Role = "assistant"
)

type Message struct {
	Role  Role
	Parts []Part
}

type Part interface{ part() }

type Text struct{ Text string }

type File struct {
	MediaType string
	Filename  string
	URL       string
}

type StepBoundary struct{}

type ToolUse struct {
	CallID string
	Name   string
	Input  json.RawMessage
	Result ToolResult
}

type ToolResult interface{ toolResult() }

type ToolOutput struct{ JSON json.RawMessage }

type ToolError struct{ Text string }

func (Text) part()         {}
func (File) part()         {}
func (StepBoundary) part() {}
func (ToolUse) part()      {}

func (ToolOutput) toolResult() {}
func (ToolError) toolResult()  {}

type FinishReason string

const (
	FinishStop          FinishReason = "stop"
	FinishLength        FinishReason = "length"
	FinishContentFilter FinishReason = "content-filter"
	FinishToolCalls     FinishReason = "tool-calls"
	FinishOther         FinishReason = "other"
)

type Event interface{ event() }

type StepStarted struct{}

type TextStarted struct{ ID string }

type TextDelta struct{ ID, Text string }

type TextEnded struct{ ID string }

type ToolInputStarted struct{ CallID, Name string }

type ToolInputDelta struct{ CallID, Text string }

type ToolCalled struct {
	CallID, Name string
	Input        json.RawMessage
}

type ToolInputRejected struct {
	CallID, Name string
	Input        json.RawMessage
	KnownTool    bool
}

type ToolReturned struct {
	CallID string
	Output json.RawMessage
}

type ToolFailed struct{ CallID string }

type StepFinished struct{}

type Finished struct{ Reason FinishReason }

func (StepStarted) event()       {}
func (TextStarted) event()       {}
func (TextDelta) event()         {}
func (TextEnded) event()         {}
func (ToolInputStarted) event()  {}
func (ToolInputDelta) event()    {}
func (ToolCalled) event()        {}
func (ToolInputRejected) event() {}
func (ToolReturned) event()      {}
func (ToolFailed) event()        {}
func (StepFinished) event()      {}
func (Finished) event()          {}

type Client struct {
	completions openai.ChatCompletionService
	model       string
	notes       NoteSearcher
	logger      *slog.Logger
}

func New(cfg config.AI, notes NoteSearcher, logger *slog.Logger) *Client {
	return &Client{
		completions: openai.NewChatCompletionService(
			option.WithBaseURL(cfg.BaseURL),
			option.WithAPIKey(cfg.APIKey),
			option.WithHTTPClient(&http.Client{}),
		),
		model:  cfg.Model,
		notes:  notes,
		logger: logger,
	}
}

func (c *Client) Stream(ctx context.Context, history []Message, emit func(Event) error) error {
	params := openai.ChatCompletionNewParams{
		Model:    c.model,
		Messages: toParams(history),
		Tools:    toolParams(),
	}
	for step := range MaxSteps {
		reply, reason, err := c.streamStep(ctx, step, params, emit)
		if err != nil {
			return err
		}
		if len(reply.ToolCalls) == 0 {
			if err := emit(StepFinished{}); err != nil {
				return err
			}
			return emit(Finished{Reason: reason})
		}
		params.Messages = append(params.Messages, reply.ToParam())
		for _, call := range reply.ToolCalls {
			result, err := c.callTool(ctx, call, emit)
			if err != nil {
				return err
			}
			params.Messages = append(params.Messages, openai.ToolMessage(result, call.ID))
		}
		if err := emit(StepFinished{}); err != nil {
			return err
		}
	}
	return emit(Finished{Reason: FinishToolCalls})
}

func (c *Client) streamStep(ctx context.Context, step int, params openai.ChatCompletionNewParams, emit func(Event) error) (openai.ChatCompletionMessage, FinishReason, error) {
	stream := c.completions.NewStreaming(ctx, params)
	defer stream.Close()
	if err := stream.Err(); err != nil {
		return openai.ChatCompletionMessage{}, "", fmt.Errorf("%w: %w", ErrModelRequest, err)
	}
	if err := emit(StepStarted{}); err != nil {
		return openai.ChatCompletionMessage{}, "", err
	}

	textID := fmt.Sprintf("text-%d", step)
	textOpen := false
	callIDs := map[int64]string{}
	var acc openai.ChatCompletionAccumulator
	for stream.Next() {
		chunk := stream.Current()
		acc.AddChunk(chunk)
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta
		if delta.Content != "" {
			if !textOpen {
				textOpen = true
				if err := emit(TextStarted{ID: textID}); err != nil {
					return openai.ChatCompletionMessage{}, "", err
				}
			}
			if err := emit(TextDelta{ID: textID, Text: delta.Content}); err != nil {
				return openai.ChatCompletionMessage{}, "", err
			}
		}
		for _, tc := range delta.ToolCalls {
			id, started := callIDs[tc.Index]
			if !started {
				id = tc.ID
				if id == "" {
					id = fmt.Sprintf("call-%d-%d", step, tc.Index)
				}
				callIDs[tc.Index] = id
				if err := emit(ToolInputStarted{CallID: id, Name: tc.Function.Name}); err != nil {
					return openai.ChatCompletionMessage{}, "", err
				}
			}
			if tc.Function.Arguments != "" {
				if err := emit(ToolInputDelta{CallID: id, Text: tc.Function.Arguments}); err != nil {
					return openai.ChatCompletionMessage{}, "", err
				}
			}
		}
	}
	if err := stream.Err(); err != nil {
		return openai.ChatCompletionMessage{}, "", fmt.Errorf("model stream: %w", err)
	}
	if len(acc.Choices) == 0 {
		return openai.ChatCompletionMessage{}, "", errors.New("model stream ended without a reply")
	}
	if textOpen {
		if err := emit(TextEnded{ID: textID}); err != nil {
			return openai.ChatCompletionMessage{}, "", err
		}
	}
	reply := acc.Choices[0].Message
	for i := range reply.ToolCalls {
		if id, ok := callIDs[int64(i)]; ok {
			reply.ToolCalls[i].ID = id
		}
	}
	return reply, finishReason(acc.Choices[0].FinishReason), nil
}

func (c *Client) callTool(ctx context.Context, call openai.ChatCompletionMessageToolCallUnion, emit func(Event) error) (string, error) {
	name, raw := call.Function.Name, call.Function.Arguments
	if strings.TrimSpace(raw) == "" {
		raw = "{}"
	}
	t, known := tools[name]
	var in toolInput
	err := fmt.Errorf("no tool named %q", name)
	if known {
		in, err = t.parse([]byte(raw))
	}
	if err != nil {
		input := json.RawMessage(raw)
		if !json.Valid(input) {
			input, _ = json.Marshal(raw)
		}
		if err := emit(ToolInputRejected{CallID: call.ID, Name: name, Input: input, KnownTool: known}); err != nil {
			return "", err
		}
		return errorJSON(err.Error()), nil
	}

	normalized, err := json.Marshal(in)
	if err != nil {
		return "", fmt.Errorf("tool %s: encode input: %w", name, err)
	}
	if err := emit(ToolCalled{CallID: call.ID, Name: name, Input: normalized}); err != nil {
		return "", err
	}
	out, err := in.run(ctx, c.notes)
	if err == nil {
		var encoded []byte
		if encoded, err = json.Marshal(out); err == nil {
			return string(encoded), emit(ToolReturned{CallID: call.ID, Output: encoded})
		}
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	c.logger.ErrorContext(ctx, "tool failed", "tool", name, "err", err)
	if err := emit(ToolFailed{CallID: call.ID}); err != nil {
		return "", err
	}
	return errorJSON("the tool failed, tell the user to try again later"), nil
}

func errorJSON(msg string) string {
	out, _ := json.Marshal(map[string]string{"error": msg})
	return string(out)
}

func finishReason(r string) FinishReason {
	switch r {
	case "stop":
		return FinishStop
	case "length":
		return FinishLength
	case "content_filter":
		return FinishContentFilter
	case "tool_calls", "function_call":
		return FinishToolCalls
	}
	return FinishOther
}

func toParams(history []Message) []openai.ChatCompletionMessageParamUnion {
	msgs := []openai.ChatCompletionMessageParamUnion{openai.SystemMessage(instructions)}
	for _, m := range history {
		switch m.Role {
		case User:
			msgs = append(msgs, userParam(m.Parts))
		case Assistant:
			msgs = append(msgs, assistantParams(m.Parts)...)
		}
	}
	return msgs
}

func userParam(parts []Part) openai.ChatCompletionMessageParamUnion {
	if len(parts) == 1 {
		if t, ok := parts[0].(Text); ok {
			return openai.UserMessage(t.Text)
		}
	}
	var content []openai.ChatCompletionContentPartUnionParam
	for _, p := range parts {
		switch p := p.(type) {
		case Text:
			content = append(content, openai.TextContentPart(p.Text))
		case File:
			if strings.HasPrefix(p.MediaType, "image/") {
				content = append(content, openai.ImageContentPart(openai.ChatCompletionContentPartImageImageURLParam{URL: p.URL}))
			} else {
				content = append(content, openai.FileContentPart(openai.ChatCompletionContentPartFileFileParam{
					FileData: openai.String(p.URL),
					Filename: openai.String(p.Filename),
				}))
			}
		}
	}
	return openai.UserMessage(content)
}

func assistantParams(parts []Part) []openai.ChatCompletionMessageParamUnion {
	var out []openai.ChatCompletionMessageParamUnion
	var text strings.Builder
	var uses []ToolUse
	flush := func() {
		if text.Len() == 0 && len(uses) == 0 {
			return
		}
		msg := openai.ChatCompletionAssistantMessageParam{}
		if text.Len() > 0 {
			msg.Content.OfString = openai.String(text.String())
		}
		for _, u := range uses {
			args := string(u.Input)
			if args == "" {
				args = "{}"
			}
			msg.ToolCalls = append(msg.ToolCalls, openai.ChatCompletionMessageToolCallUnionParam{
				OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
					ID:       u.CallID,
					Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{Name: u.Name, Arguments: args},
				},
			})
		}
		out = append(out, openai.ChatCompletionMessageParamUnion{OfAssistant: &msg})
		for _, u := range uses {
			switch r := u.Result.(type) {
			case ToolOutput:
				out = append(out, openai.ToolMessage(string(r.JSON), u.CallID))
			case ToolError:
				out = append(out, openai.ToolMessage(errorJSON(r.Text), u.CallID))
			}
		}
		text.Reset()
		uses = nil
	}
	for _, p := range parts {
		switch p := p.(type) {
		case StepBoundary:
			flush()
		case Text:
			text.WriteString(p.Text)
		case ToolUse:
			if p.Result != nil && functionName.MatchString(p.Name) {
				uses = append(uses, p)
			}
		}
	}
	flush()
	return out
}
