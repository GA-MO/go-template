package pgtest

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/GA-MO/go-template/internal/pgembed"
	"github.com/GA-MO/go-template/internal/postgres"
)

const template = "app_template"

var (
	serverURL string
	counter   atomic.Int64
)

func Main(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
	srv, err := pgembed.Start(pgembed.Options{Fast: true})
	if err != nil {
		fmt.Fprintln(os.Stderr, "pgtest:", err)
		return 1
	}
	defer func() {
		if err := srv.Stop(); err != nil {
			fmt.Fprintln(os.Stderr, "pgtest: stop:", err)
		}
	}()
	serverURL = srv.URL()

	if err := buildTemplate(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "pgtest:", err)
		return 1
	}
	return m.Run()
}

func buildTemplate(ctx context.Context) error {
	admin, err := pgx.Connect(ctx, serverURL)
	if err != nil {
		return err
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, "create database "+template); err != nil {
		return err
	}

	pool, err := postgres.Connect(ctx, databaseURL(template))
	if err != nil {
		return err
	}
	defer pool.Close()
	_, err = postgres.Migrate(ctx, pool)
	return err
}

func Pool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	if serverURL == "" {
		t.Fatal("pgtest: call pgtest.Main(m) from TestMain in this package")
	}
	ctx := context.Background()
	name := fmt.Sprintf("test_%d", counter.Add(1))

	admin, err := pgx.Connect(ctx, serverURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, "create database "+name+" template "+template); err != nil {
		t.Fatal(err)
	}

	pool, err := postgres.Connect(ctx, databaseURL(name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func databaseURL(name string) string {
	cfg, err := pgx.ParseConfig(serverURL)
	if err != nil {
		panic(err)
	}
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cfg.User, cfg.Password),
		Host:     net.JoinHostPort(cfg.Host, strconv.Itoa(int(cfg.Port))),
		Path:     name,
		RawQuery: "sslmode=disable",
	}
	return u.String()
}
