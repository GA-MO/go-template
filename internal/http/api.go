package http

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"

	"github.com/GA-MO/go-template/internal/chat"
	"github.com/GA-MO/go-template/internal/config"
	"github.com/GA-MO/go-template/internal/note"
)

type Pinger interface {
	Ping(ctx context.Context) error
}

type Deps struct {
	Logger        *slog.Logger
	DB            Pinger
	Notes         *note.Service
	Chat          *chat.Client
	APITokens     []string
	ChatRateLimit int
	Now           func() time.Time
}

func NewHandler(env config.Env, deps Deps) http.Handler {
	mux := http.NewServeMux()
	api := humago.New(mux, newConfig(env))
	register(api, deps)
	return logRequests(deps.Logger, mux)
}

func SpecYAML() ([]byte, error) {
	api := humago.New(http.NewServeMux(), newConfig(config.Production))
	register(api, Deps{ChatRateLimit: config.DefaultChatRateLimit})
	return api.OpenAPI().YAML()
}

func init() {
	huma.DefaultArrayNullable = false
}

func newConfig(env config.Env) huma.Config {
	cfg := huma.DefaultConfig("go-template API", "0.1.0")
	cfg.CreateHooks = nil
	cfg.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		bearerScheme: {Type: "http", Scheme: "bearer", Description: "One of the tokens listed in the API_TOKENS environment variable."},
	}
	if env != config.Development {
		cfg.DocsPath = ""
		cfg.OpenAPIPath = ""
		cfg.SchemasPath = ""
	}
	return cfg
}

func register(api huma.API, deps Deps) {
	oapi := api.OpenAPI()
	oapi.OnAddOperation = append(oapi.OnAddOperation, documentRetryAfter)
	registerHealth(api, deps)
	registerNotes(api, deps)
	registerChat(api, deps, newTokenGuard(deps.APITokens, deps.Now))
}

func internalError(ctx context.Context, logger *slog.Logger, err error) error {
	logger.ErrorContext(ctx, "request failed", "err", err)
	return huma.Error500InternalServerError("Something went wrong on our side. Try again in a moment.")
}

func registerHealth(api huma.API, deps Deps) {
	type healthOutput struct {
		Body struct {
			Status string `json:"status" example:"ok"`
		}
	}
	huma.Register(api, huma.Operation{
		OperationID: "health",
		Method:      http.MethodGet,
		Path:        "/healthz",
		Summary:     "Check that the API and its database are up",
		Tags:        []string{"System"},
		Errors:      []int{http.StatusServiceUnavailable},
	}, func(ctx context.Context, _ *struct{}) (*healthOutput, error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if err := deps.DB.Ping(ctx); err != nil {
			deps.Logger.ErrorContext(ctx, "health check failed", "err", err)
			return nil, huma.Error503ServiceUnavailable("The database is not reachable.")
		}
		out := &healthOutput{}
		out.Body.Status = "ok"
		return out, nil
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func logRequests(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		level := slog.LevelInfo
		if rec.status >= http.StatusInternalServerError {
			level = slog.LevelError
		}
		logger.LogAttrs(r.Context(), level, "http request",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", rec.status),
			slog.Duration("duration", time.Since(start)),
		)
	})
}
