TOOL := go tool -modfile=tools/go.mod
PROBE := internal/note/zz_layer_probe.go

.PHONY: dev build test lint fmt check check\:latest openapi sqlc migration verify vuln drift layers

dev:
	go run ./cmd/dev

build:
	go build -trimpath -ldflags='-s -w' -o bin/api ./cmd/api

test:
	go test -race ./...

lint:
	$(TOOL) golangci-lint run ./...
	cd tools && go tool golangci-lint run ./...

fmt:
	$(TOOL) golangci-lint fmt ./...

openapi:
	go run ./cmd/openapi

sqlc:
	$(TOOL) sqlc generate

migration:
	@test -n "$(name)" || (echo 'usage: make migration name=add_tags_to_notes' && exit 1)
	$(TOOL) goose -dir internal/postgres/migrations -s create $(name) sql

verify:
	go mod verify
	go mod tidy -diff
	cd tools && go mod verify && go mod tidy -diff

vuln:
	$(TOOL) govulncheck ./...

drift:
	go run ./cmd/openapi -check
	$(TOOL) sqlc diff

layers:
	@printf 'package note\n\nimport _ "github.com/danielgtaylor/huma/v2"\n' > $(PROBE)
	@if $(TOOL) golangci-lint run ./internal/note/ > /dev/null 2>&1; then \
		rm -f $(PROBE); echo "depguard let internal/note import huma: check .golangci.yml"; exit 1; \
	fi; rm -f $(PROBE); echo "layers: depguard blocks huma outside internal/http"

check: verify lint layers drift test vuln

check\:latest:
	cd tools && go run ./checklatest -root .. -readme ../README.md
