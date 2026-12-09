package pgembed

import (
	"fmt"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres/v2"
)

const Version = embeddedpostgres.V18

type Options struct {
	DataDir string
	Fast    bool
}

type Server struct {
	pg *embeddedpostgres.EmbeddedPostgres
}

func Start(opts Options) (*Server, error) {
	cfg := embeddedpostgres.DefaultConfig().Version(Version).Port(0).Database("app")
	if opts.DataDir != "" {
		cfg = cfg.DataPath(opts.DataDir)
	}
	if opts.Fast {
		cfg = cfg.StartParameters(map[string]string{
			"fsync":              "off",
			"synchronous_commit": "off",
			"full_page_writes":   "off",
		})
	}
	pg := embeddedpostgres.NewDatabase(cfg)
	if err := pg.Start(); err != nil {
		return nil, fmt.Errorf("start embedded postgres %s: %w", Version, err)
	}
	return &Server{pg: pg}, nil
}

func (s *Server) URL() string {
	return s.pg.ConnectionURL()
}

func (s *Server) Stop() error {
	return s.pg.Close()
}
