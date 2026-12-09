package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/GA-MO/go-template/internal/chat"
	"github.com/GA-MO/go-template/internal/config"
	apihttp "github.com/GA-MO/go-template/internal/http"
	"github.com/GA-MO/go-template/internal/note"
	"github.com/GA-MO/go-template/internal/postgres"
)

func Run(ctx context.Context, getenv func(string) string, stdout io.Writer) error {
	cfg, err := config.Parse(getenv)
	if err != nil {
		return err
	}
	logger := newLogger(cfg, stdout)

	pool, err := postgres.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	applied, err := postgres.Migrate(ctx, pool)
	if err != nil {
		return err
	}
	logger.Info("database ready", "migrations_applied", applied)

	notes := note.NewService(pool)
	deps := apihttp.Deps{Logger: logger, DB: pool, Notes: notes, APITokens: cfg.APITokens, ChatRateLimit: cfg.ChatRateLimit}
	if len(cfg.APITokens) == 0 {
		logger.Warn("API_TOKENS is empty, POST /chat accepts requests without a token. Production refuses to start like this.")
	}
	if cfg.AI.APIKey != "" {
		deps.Chat = chat.New(cfg.AI, notes, logger)
	} else {
		logger.Warn("AI_API_KEY is empty, POST /chat answers 503")
	}

	srv := &http.Server{
		Addr:              net.JoinHostPort("", strconv.Itoa(cfg.Port)),
		Handler:           apihttp.NewHandler(cfg.Env, deps),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	logger.Info("listening", "addr", "http://localhost:"+strconv.Itoa(cfg.Port), "env", cfg.Env)

	select {
	case err := <-errc:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

func newLogger(cfg config.Config, w io.Writer) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.Env == config.Development {
		return slog.New(slog.NewTextHandler(w, opts))
	}
	return slog.New(slog.NewJSONHandler(w, opts))
}
