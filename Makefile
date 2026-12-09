TOOL := go tool -modfile=tools/go.mod
PROBE := internal/note/zz_layer_probe.go

.NOTPARALLEL:

.PHONY: dev build test lint fmt check check\:latest openapi sqlc migration verify vuln drift layers contract fixtures

dev:
	go run ./cmd/dev

build:
	go build -trimpath -ldflags='-s -w' -o bin/api ./cmd/api

test:
	go test -race ./...
	cd tools && go test ./...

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
	@trap 'rm -f $(PROBE)' EXIT; trap 'exit 130' INT; trap 'exit 143' TERM; \
	printf 'package note\n\nimport "github.com/danielgtaylor/huma/v2"\n\nvar _ = huma.Error404NotFound\n' > $(PROBE); \
	out=$$($(TOOL) golangci-lint run ./internal/note/ 2>&1); \
	if echo "$$out" | grep -q huma-stays-in-http; then \
		echo "layers: depguard blocks huma outside internal/http"; \
	else \
		echo "$$out"; echo "layers: depguard did not block huma in internal/note. Check the huma-stays-in-http rule in .golangci.yml"; exit 1; \
	fi

contract:
	@command -v bun >/dev/null || (echo "contract: install bun (https://bun.sh). It runs the AI SDK against POST /chat." && exit 1)
	cd tools/uistream && bun install --frozen-lockfile && bun fixtures.ts --check
	REQUIRE_AI_SDK=1 go test -count=1 -run 'TestUseChatReadsTheStream|TestChatStreamMatchesTheAISDKFixtures' ./internal/http/

fixtures:
	cd tools/uistream && bun install --frozen-lockfile && bun fixtures.ts

check: verify lint layers drift test contract vuln

check\:latest:
	cd tools && go run ./checklatest -root .. -readme ../README.md
