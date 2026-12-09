package chat

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"

	"github.com/GA-MO/go-template/internal/config"
)

const (
	systemPrompt = "You are the assistant inside a notes app. Use search_notes before answering anything about the user's notes. Answer in the user's language and keep it short."
	maxRounds    = 4
)

type Role string

const (
	User      Role = "user"
	Assistant Role = "assistant"
)

type Message struct {
	Role    Role
	Content string
}

type Event interface{ event() }

type Delta struct{ Text string }

type ToolCall struct {
	Name      string
	Arguments string
}

type Done struct{}

func (Delta) event()    {}
func (ToolCall) event() {}
func (Done) event()     {}

type Client struct {
	completions openai.ChatCompletionService
	model       string
	tools       toolset
}

func New(cfg config.AI, notes NoteSearcher) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = time.Minute
	return &Client{
		completions: openai.NewChatCompletionService(
			option.WithBaseURL(cfg.BaseURL),
			option.WithAPIKey(cfg.APIKey),
			option.WithHTTPClient(&http.Client{Transport: transport}),
		),
		model: cfg.Model,
		tools: newToolset(notes),
	}
}

func (c *Client) Stream(ctx context.Context, history []Message, emit func(Event) error) error {
	params := openai.ChatCompletionNewParams{
		Model:    c.model,
		Messages: toParams(history),
		Tools:    c.tools.params(),
	}

	for range maxRounds {
		reply, err := c.streamRound(ctx, params, emit)
		if err != nil {
			return err
		}
		if len(reply.ToolCalls) == 0 {
			return emit(Done{})
		}
		params.Messages = append(params.Messages, reply.ToParam())
		for _, call := range reply.ToolCalls {
			if err := emit(ToolCall{Name: call.Function.Name, Arguments: call.Function.Arguments}); err != nil {
				return err
			}
			result, err := c.tools.run(ctx, call.Function.Name, call.Function.Arguments)
			if err != nil {
				return err
			}
			params.Messages = append(params.Messages, openai.ToolMessage(result, call.ID))
		}
	}
	return fmt.Errorf("model still calling tools after %d rounds", maxRounds)
}

func (c *Client) streamRound(ctx context.Context, params openai.ChatCompletionNewParams, emit func(Event) error) (openai.ChatCompletionMessage, error) {
	stream := c.completions.NewStreaming(ctx, params)
	defer stream.Close()

	var acc openai.ChatCompletionAccumulator
	for stream.Next() {
		chunk := stream.Current()
		acc.AddChunk(chunk)
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
			if err := emit(Delta{Text: chunk.Choices[0].Delta.Content}); err != nil {
				return openai.ChatCompletionMessage{}, err
			}
		}
	}
	if err := stream.Err(); err != nil {
		return openai.ChatCompletionMessage{}, fmt.Errorf("model stream: %w", err)
	}
	if len(acc.Choices) == 0 {
		return openai.ChatCompletionMessage{}, errors.New("model stream ended without a reply")
	}
	return acc.Choices[0].Message, nil
}

func toParams(history []Message) []openai.ChatCompletionMessageParamUnion {
	msgs := make([]openai.ChatCompletionMessageParamUnion, 0, len(history)+1)
	msgs = append(msgs, openai.SystemMessage(systemPrompt))
	for _, m := range history {
		switch m.Role {
		case User:
			msgs = append(msgs, openai.UserMessage(m.Content))
		case Assistant:
			msgs = append(msgs, openai.AssistantMessage(m.Content))
		}
	}
	return msgs
}
