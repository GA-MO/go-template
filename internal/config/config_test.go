package config_test

import (
	"log/slog"
	"strings"
	"testing"

	"github.com/GA-MO/go-template/internal/config"
)

func env(pairs map[string]string) func(string) string {
	return func(k string) string { return pairs[k] }
}

const token = "0123456789abcdef0123"

func TestParseDefaults(t *testing.T) {
	cfg, err := config.Parse(env(map[string]string{"DATABASE_URL": "postgres://localhost/app", "API_TOKENS": token}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Env != config.Production {
		t.Errorf("Env = %q, want production so /docs stays off unless asked", cfg.Env)
	}
	if cfg.Port != 8080 || cfg.LogLevel != slog.LevelInfo {
		t.Errorf("got port %d level %v", cfg.Port, cfg.LogLevel)
	}
	if cfg.ChatRateLimit != config.DefaultChatRateLimit {
		t.Errorf("ChatRateLimit = %d", cfg.ChatRateLimit)
	}
	if cfg.AI.BaseURL != config.DefaultAIBaseURL || cfg.AI.Model != config.DefaultAIModel || cfg.AI.APIKey != "" {
		t.Errorf("AI = %+v", cfg.AI)
	}
}

func TestParseTrimsValues(t *testing.T) {
	cfg, err := config.Parse(env(map[string]string{
		"DATABASE_URL": " postgres://localhost/app\n",
		"AI_API_KEY":   "sk-test\n",
		"PORT":         " 9000 ",
		"APP_ENV":      "development",
		"LOG_LEVEL":    "DEBUG",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AI.APIKey != "sk-test" || cfg.Port != 9000 || cfg.Env != config.Development || cfg.LogLevel != slog.LevelDebug {
		t.Errorf("got %+v", cfg)
	}
}

func TestParseRejects(t *testing.T) {
	base := map[string]string{"DATABASE_URL": "postgres://localhost/app", "API_TOKENS": token}
	cases := []struct {
		name string
		key  string
		val  string
		want string
	}{
		{"missing database url", "DATABASE_URL", "", "DATABASE_URL is required"},
		{"mysql database url", "DATABASE_URL", "mysql://localhost/app", "DATABASE_URL must start with postgres://"},
		{"relative database url", "DATABASE_URL", "localhost/app", "DATABASE_URL must be an absolute URL"},
		{"unknown env", "APP_ENV", "prod", `APP_ENV must be "development" or "production", got "prod"`},
		{"port text", "PORT", "eighty", `PORT must be a number from 1 to 65535, got "eighty"`},
		{"port zero", "PORT", "0", "PORT must be a number"},
		{"port negative", "PORT", "-1", "PORT must be a number"},
		{"port too big", "PORT", "70000", "PORT must be a number"},
		{"port fraction", "PORT", "80.5", "PORT must be a number"},
		{"log level", "LOG_LEVEL", "loud", "LOG_LEVEL must be debug, info, warn or error"},
		{"ai base url scheme", "AI_BASE_URL", "ftp://example.com", "AI_BASE_URL must start with http://"},
		{"no tokens in production", "API_TOKENS", "", "API_TOKENS is required in production"},
		{"only commas in production", "API_TOKENS", " , ,", "API_TOKENS is required in production"},
		{"short token", "API_TOKENS", token + ",short", "API_TOKENS entry 2 is shorter than 16 characters"},
		{"space inside token", "API_TOKENS", "0123456789 abcdef0123", "API_TOKENS entry 1 must be printable ASCII with no spaces"},
		{"non-ascii token", "API_TOKENS", "0123456789abcdefโทเคน", "API_TOKENS entry 1 must be printable ASCII"},
		{"control character in token", "API_TOKENS", "0123456789abcdef\x00", "API_TOKENS entry 1 must be printable ASCII"},
		{"rate limit zero", "CHAT_RATE_LIMIT", "0", "CHAT_RATE_LIMIT must be a whole number of requests per minute from 1 to 10000"},
		{"rate limit negative", "CHAT_RATE_LIMIT", "-5", "CHAT_RATE_LIMIT must be a whole number"},
		{"rate limit fraction", "CHAT_RATE_LIMIT", "1.5", "CHAT_RATE_LIMIT must be a whole number"},
		{"rate limit text", "CHAT_RATE_LIMIT", "ten", `got "ten"`},
		{"rate limit too big", "CHAT_RATE_LIMIT", "10001", "CHAT_RATE_LIMIT must be a whole number"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vars := map[string]string{}
			for k, v := range base {
				vars[k] = v
			}
			vars[tc.key] = tc.val
			_, err := config.Parse(env(vars))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestParseReportsEveryProblem(t *testing.T) {
	_, err := config.Parse(env(map[string]string{"PORT": "x", "APP_ENV": "staging"}))
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{"APP_ENV", "PORT", "DATABASE_URL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestParseTokensTrimsAndDropsDuplicates(t *testing.T) {
	other := "fedcba9876543210fedc"
	cfg, err := config.Parse(env(map[string]string{
		"DATABASE_URL": "postgres://localhost/app",
		"API_TOKENS":   " " + token + " ,, " + other + "\n," + token + ",",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(cfg.APITokens, "|") != token+"|"+other {
		t.Errorf("APITokens = %q", cfg.APITokens)
	}
}

func TestParseAllowsNoTokensInDevelopment(t *testing.T) {
	cfg, err := config.Parse(env(map[string]string{"DATABASE_URL": "postgres://localhost/app", "APP_ENV": "development"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.APITokens) != 0 {
		t.Errorf("APITokens = %q", cfg.APITokens)
	}
}

func TestParseErrorsNeverEchoTokens(t *testing.T) {
	secret := "leaked-secret-value-with space"
	_, err := config.Parse(env(map[string]string{"DATABASE_URL": "postgres://localhost/app", "API_TOKENS": secret}))
	if err == nil || strings.Contains(err.Error(), "leaked") {
		t.Errorf("error = %v", err)
	}
}
