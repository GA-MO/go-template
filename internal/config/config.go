package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
)

type Env string

const (
	Development Env = "development"
	Production  Env = "production"
)

type AI struct {
	BaseURL string
	APIKey  string
	Model   string
}

type Config struct {
	Env         Env
	Port        int
	DatabaseURL string
	LogLevel    slog.Level
	AI          AI
}

const (
	DefaultAIBaseURL = "https://openrouter.ai/api/v1"
	DefaultAIModel   = "anthropic/claude-haiku-5.5"
)

func Parse(getenv func(string) string) (Config, error) {
	get := func(key, fallback string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return fallback
	}

	var errs []error
	cfg := Config{
		AI: AI{
			APIKey: get("AI_API_KEY", ""),
			Model:  get("AI_MODEL", DefaultAIModel),
		},
	}

	switch env := Env(get("APP_ENV", string(Production))); env {
	case Development, Production:
		cfg.Env = env
	default:
		errs = append(errs, fmt.Errorf("APP_ENV must be %q or %q, got %q", Development, Production, env))
	}

	port, err := strconv.Atoi(get("PORT", "8080"))
	if err != nil || port < 1 || port > 65535 {
		errs = append(errs, fmt.Errorf("PORT must be a number from 1 to 65535, got %q", getenv("PORT")))
	}
	cfg.Port = port

	cfg.DatabaseURL = get("DATABASE_URL", "")
	if err := checkURL(cfg.DatabaseURL, "postgres", "postgresql"); err != nil {
		errs = append(errs, fmt.Errorf("DATABASE_URL %w, for example postgres://user:pass@localhost:5432/app", err))
	}

	if err := cfg.LogLevel.UnmarshalText([]byte(get("LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, fmt.Errorf("LOG_LEVEL must be debug, info, warn or error, got %q", getenv("LOG_LEVEL")))
	}

	cfg.AI.BaseURL = get("AI_BASE_URL", DefaultAIBaseURL)
	if err := checkURL(cfg.AI.BaseURL, "http", "https"); err != nil {
		errs = append(errs, fmt.Errorf("AI_BASE_URL %w", err))
	}

	if err := errors.Join(errs...); err != nil {
		return Config{}, fmt.Errorf("invalid environment:\n%w", err)
	}
	return cfg, nil
}

func checkURL(raw string, schemes ...string) error {
	if raw == "" {
		return errors.New("is required")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("must be an absolute URL")
	}
	for _, s := range schemes {
		if u.Scheme == s {
			return nil
		}
	}
	return fmt.Errorf("must start with %s://", strings.Join(schemes, ":// or "))
}
