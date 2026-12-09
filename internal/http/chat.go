package http

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/sse"

	"github.com/GA-MO/go-template/internal/chat"
)

type chatMessage struct {
	Role    chat.Role `json:"role" enum:"user,assistant"`
	Content string    `json:"content" minLength:"1" maxLength:"8000"`
}

type chatRequest struct {
	Messages []chatMessage `json:"messages" minItems:"1" maxItems:"50" doc:"The conversation so far, oldest first. The last message must come from the user."`
}

func (r *chatRequest) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	var errs []error
	for i, m := range r.Messages {
		if m.Content != "" && (strings.TrimSpace(m.Content) == "" || strings.ContainsRune(m.Content, 0)) {
			errs = append(errs, &huma.ErrorDetail{
				Location: prefix.With(fmt.Sprintf("messages[%d].content", i)),
				Message:  "content must contain visible text and no NUL characters",
			})
		}
	}
	if n := len(r.Messages); n > 0 && r.Messages[n-1].Role != chat.User {
		errs = append(errs, &huma.ErrorDetail{
			Location: prefix.With(fmt.Sprintf("messages[%d].role", n-1)),
			Message:  "the last message must have role user",
			Value:    r.Messages[n-1].Role,
		})
	}
	return errs
}

type deltaEvent struct {
	Text string `json:"text" doc:"Next piece of the answer. Append it to what you have."`
}

type toolEvent struct {
	Name      string `json:"name" example:"search_notes"`
	Arguments string `json:"arguments" example:"{\"query\":\"milk\"}" doc:"JSON arguments the model passed to the tool."`
}

type doneEvent struct{}

type errorEvent struct {
	Message string `json:"message"`
}

func registerChat(api huma.API, deps Deps, guard *tokenGuard) {
	op := huma.Operation{
		OperationID: "chat",
		Method:      http.MethodPost,
		Path:        "/chat",
		Summary:     "Chat with the notes assistant",
		Description: "Streams Server-Sent Events. Read delta events until done; an error event means the answer stopped early.",
		Tags:        []string{"AI"},
		Errors:      []int{http.StatusServiceUnavailable},
		Middlewares: huma.Middlewares{func(ctx huma.Context, next func(huma.Context)) {
			if deps.Chat == nil {
				_ = huma.WriteErr(api, ctx, http.StatusServiceUnavailable, "AI chat is not set up on this server. Set AI_API_KEY and restart.")
				return
			}
			next(ctx)
		}},
	}
	guard.protect(api, &op, deps.ChatRateLimit)
	events := map[string]any{
		"delta": deltaEvent{},
		"tool":  toolEvent{},
		"done":  doneEvent{},
		"error": errorEvent{},
	}
	sse.Register(api, op, events, func(ctx context.Context, in *struct{ Body chatRequest }, send sse.Sender) {
		history := make([]chat.Message, len(in.Body.Messages))
		for i, m := range in.Body.Messages {
			history[i] = chat.Message{Role: m.Role, Content: m.Content}
		}
		err := deps.Chat.Stream(ctx, history, func(e chat.Event) error {
			switch e := e.(type) {
			case chat.Delta:
				return send.Data(deltaEvent{Text: e.Text})
			case chat.ToolCall:
				return send.Data(toolEvent{Name: e.Name, Arguments: e.Arguments})
			case chat.Done:
				return send.Data(doneEvent{})
			}
			return nil
		})
		if err != nil && ctx.Err() == nil {
			deps.Logger.ErrorContext(ctx, "chat stream failed", "err", err)
			_ = send.Data(errorEvent{Message: "The assistant stopped before finishing. Send your message again."})
		}
	})
}
