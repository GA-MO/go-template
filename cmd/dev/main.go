package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/GA-MO/go-template/internal/aifake"
	"github.com/GA-MO/go-template/internal/app"
	"github.com/GA-MO/go-template/internal/pgembed"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	env := func(key string) string { return strings.TrimSpace(os.Getenv(key)) }
	overrides := map[string]string{}
	if env("APP_ENV") == "" {
		overrides["APP_ENV"] = "development"
	}

	if env("DATABASE_URL") == "" {
		dataDir, err := filepath.Abs(".data/postgres")
		if err != nil {
			return err
		}
		pg, err := pgembed.Start(pgembed.Options{DataDir: dataDir})
		if err != nil {
			return err
		}
		defer func() {
			if err := pg.Stop(); err != nil {
				fmt.Fprintln(os.Stderr, "stop embedded postgres:", err)
			}
		}()
		overrides["DATABASE_URL"] = pg.URL()
		fmt.Println("dev: embedded Postgres", pgembed.Version, "with data in", dataDir)
	}

	if env("AI_API_KEY") == "" {
		url, closeFake, err := serveFakeAI(ctx)
		if err != nil {
			return err
		}
		defer closeFake()
		overrides["AI_BASE_URL"] = url
		overrides["AI_API_KEY"] = "fake"
		fmt.Println("dev: AI_API_KEY not set, POST /chat uses the built-in fake model (no cost)")
	}

	return app.Run(ctx, func(key string) string {
		if v, ok := overrides[key]; ok {
			return v
		}
		return os.Getenv(key)
	}, os.Stdout)
}

func serveFakeAI(ctx context.Context) (string, func(), error) {
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	srv := &http.Server{Handler: &aifake.Server{Delay: 120 * time.Millisecond}, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(l) }()
	return "http://" + l.Addr().String() + "/v1", func() { _ = srv.Close() }, nil
}
