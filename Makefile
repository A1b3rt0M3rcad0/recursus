GO_IMAGE := golang:1.27.4-bookworm
PROJECT_NAME ?= recursos
SMOKE_PROJECT_NAME ?= recursos-smoke
API_PORT ?= 8084
WEB_PORT ?= 5173
POSTGRES_PORT ?= 5433
SMOKE_API_PORT ?= 18084
SMOKE_WEB_PORT ?= 15173
SMOKE_POSTGRES_PORT ?= 15433
ENV_FILE ?= $(if $(wildcard .env),.env,.env.example)
GO_MOD_CACHE ?= $(CURDIR)/.cache/go-mod
GO_BUILD_CACHE ?= $(CURDIR)/.cache/go-build
GO_DOCKER_ARGS ?=
NPM_CACHE := $(CURDIR)/.cache/npm
GO_RUN = docker run --rm $(GO_DOCKER_ARGS) --user "$$(id -u):$$(id -g)" -e GOPATH=/tmp/go -e GOMODCACHE=/go/pkg/mod -e GOCACHE=/go/cache -v "$(CURDIR):/workspace" -v "$(GO_MOD_CACHE):/go/pkg/mod" -v "$(GO_BUILD_CACHE):/go/cache" -w /workspace $(GO_IMAGE)
COMPOSE = docker compose --env-file $(ENV_FILE)

export API_PORT WEB_PORT POSTGRES_PORT

.PHONY: dev down smoke geography-migration-test schema-migration-test go-deps go-lint go-test go-build web-deps web-lint web-test web-build web-audit docs-check lint test build ci

dev:
	$(COMPOSE) --project-name $(PROJECT_NAME) up --build

down:
	$(COMPOSE) --project-name $(PROJECT_NAME) down

smoke:
	@set -eu; \
	trap 'API_PORT=$(SMOKE_API_PORT) WEB_PORT=$(SMOKE_WEB_PORT) POSTGRES_PORT=$(SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(SMOKE_PROJECT_NAME) down --volumes --remove-orphans' EXIT; \
	API_PORT=$(SMOKE_API_PORT) WEB_PORT=$(SMOKE_WEB_PORT) POSTGRES_PORT=$(SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(SMOKE_PROJECT_NAME) up --detach --build; \
	API_PORT=$(SMOKE_API_PORT) WEB_PORT=$(SMOKE_WEB_PORT) sh ./scripts/app-smoke.sh

geography-migration-test:
	sh ./scripts/geography-migration-test.sh

schema-migration-test:
	sh ./scripts/geography-migration-test.sh

go-deps:
	@mkdir -p "$(GO_MOD_CACHE)" "$(GO_BUILD_CACHE)"

go-lint: go-deps
	$(GO_RUN) sh -c 'test -z "$$(gofmt -l cmd internal)"'
	$(GO_RUN) go vet ./cmd/... ./internal/...

go-test: go-deps
	$(GO_RUN) go test -race ./cmd/... ./internal/...

go-build: go-deps
	$(GO_RUN) go build -o /tmp/recursus-api ./cmd/api

web-deps:
	@mkdir -p .cache/npm
	npm --cache "$(NPM_CACHE)" --prefix web ci --no-audit --no-fund

web-lint: web-deps
	npm --cache "$(NPM_CACHE)" --prefix web run lint

web-test: web-deps
	npm --cache "$(NPM_CACHE)" --prefix web test

web-build: web-deps
	npm --cache "$(NPM_CACHE)" --prefix web run build

web-audit: web-deps
	npm --cache "$(NPM_CACHE)" --prefix web audit --audit-level=high

docs-check:
	python3 docs/sources/validate_discovery.py
	python3 -m unittest discover -s docs/sources -p 'test_*.py' -v

lint: go-lint web-lint

test: go-test web-test

build: go-build web-build

ci: lint test build web-audit docs-check schema-migration-test
