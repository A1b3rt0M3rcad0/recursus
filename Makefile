GO_IMAGE := golang:1.27.4-bookworm
PROJECT_NAME ?= recursos
SMOKE_PROJECT_NAME ?= recursos-smoke
API_PORT ?= 8084
WEB_PORT ?= 5173
POSTGRES_PORT ?= 5433
SMOKE_API_PORT ?= 18084
SMOKE_WEB_PORT ?= 15173
SMOKE_POSTGRES_PORT ?= 15433
SOURCE_SMOKE_PROJECT_NAME ?= recursos-source-smoke
SOURCE_SMOKE_API_PORT ?= 18085
SOURCE_SMOKE_WEB_PORT ?= 15185
SOURCE_SMOKE_POSTGRES_PORT ?= 15435
SOURCE_SMOKE_OIDC_PORT ?= 19085
SOURCE_SMOKE_MAX_BYTES ?= 4096
CANONICAL_SMOKE_PROJECT_NAME ?= recursos-canonical-smoke
CANONICAL_SMOKE_POSTGRES_PORT ?= 15436
FINANCIAL_SMOKE_PROJECT_NAME ?= recursos-financial-smoke
FINANCIAL_SMOKE_POSTGRES_PORT ?= 15437
IDENTITY_SMOKE_PROJECT_NAME ?= recursos-identity-smoke
IDENTITY_SMOKE_POSTGRES_PORT ?= 15438
RECONCILIATION_SMOKE_PROJECT_NAME ?= recursos-reconciliation-smoke
RECONCILIATION_SMOKE_POSTGRES_PORT ?= 15440
QUERY_SMOKE_PROJECT_NAME ?= recursos-query-smoke
QUERY_SMOKE_POSTGRES_PORT ?= 15439
ENV_FILE ?= $(if $(wildcard .env),.env,.env.example)
GO_MOD_CACHE ?= $(CURDIR)/.cache/go-mod
GO_BUILD_CACHE ?= $(CURDIR)/.cache/go-build
QUERY_SMOKE_BINARY ?= $(GO_BUILD_CACHE)/recursus-query-smoke
GO_DOCKER_ARGS ?=
NPM_CACHE := $(CURDIR)/.cache/npm
PLAYWRIGHT_BROWSERS_CACHE := $(CURDIR)/.cache/playwright
export GO_MOD_CACHE GO_BUILD_CACHE QUERY_SMOKE_BINARY
GO_RUN = docker run --rm $(GO_DOCKER_ARGS) --user "$$(id -u):$$(id -g)" -e GOPATH=/tmp/go -e GOMODCACHE=/go/pkg/mod -e GOCACHE=/go/cache -v "$(CURDIR):/workspace" -v "$(GO_MOD_CACHE):/go/pkg/mod" -v "$(GO_BUILD_CACHE):/go/cache" -w /workspace $(GO_IMAGE)
QUERY_GO_RUN = docker run --rm $(GO_DOCKER_ARGS) --user "$$(id -u):$$(id -g)" -e GOPATH=/tmp/go -e GOMODCACHE=/go/pkg/mod -e GOCACHE=/go/cache -e CGO_ENABLED=0 -v "$(CURDIR):/workspace" -v "$(GO_MOD_CACHE):/go/pkg/mod" -v "$(GO_BUILD_CACHE):/go/cache" -w /workspace golang:1.27.4-alpine
COMPOSE = docker compose --env-file $(ENV_FILE) -f compose.yaml
SOURCE_SMOKE_COMPOSE = $(COMPOSE) -f compose.source-smoke.yaml

export API_PORT WEB_PORT POSTGRES_PORT
export SOURCE_SMOKE_PROJECT_NAME SOURCE_SMOKE_OIDC_PORT SOURCE_SMOKE_MAX_BYTES

.PHONY: dev down smoke health-smoke source-smoke scheduler-smoke canonical-smoke financial-smoke identity-smoke reconciliation-smoke query-smoke geography-migration-test schema-migration-test go-deps go-lint go-test go-build web-deps web-lint web-test web-build web-audit docs-check lint test build ci

dev:
	$(COMPOSE) --project-name $(PROJECT_NAME) up --build

down:
	$(COMPOSE) --project-name $(PROJECT_NAME) down

health-smoke:
	@set -eu; \
	trap 'API_PORT=$(SMOKE_API_PORT) WEB_PORT=$(SMOKE_WEB_PORT) POSTGRES_PORT=$(SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(SMOKE_PROJECT_NAME) down --volumes --remove-orphans' EXIT; \
	API_PORT=$(SMOKE_API_PORT) WEB_PORT=$(SMOKE_WEB_PORT) POSTGRES_PORT=$(SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(SMOKE_PROJECT_NAME) up --detach --build; \
	API_PORT=$(SMOKE_API_PORT) WEB_PORT=$(SMOKE_WEB_PORT) sh ./scripts/app-smoke.sh

source-smoke:
	@set -eu; \
	trap 'API_PORT=$(SOURCE_SMOKE_API_PORT) WEB_PORT=$(SOURCE_SMOKE_WEB_PORT) POSTGRES_PORT=$(SOURCE_SMOKE_POSTGRES_PORT) SOURCE_SMOKE_OIDC_PORT=$(SOURCE_SMOKE_OIDC_PORT) SOURCE_SMOKE_MAX_BYTES=$(SOURCE_SMOKE_MAX_BYTES) $(SOURCE_SMOKE_COMPOSE) --project-name $(SOURCE_SMOKE_PROJECT_NAME) down --volumes --remove-orphans' EXIT; \
	API_PORT=$(SOURCE_SMOKE_API_PORT) WEB_PORT=$(SOURCE_SMOKE_WEB_PORT) POSTGRES_PORT=$(SOURCE_SMOKE_POSTGRES_PORT) SOURCE_SMOKE_OIDC_PORT=$(SOURCE_SMOKE_OIDC_PORT) SOURCE_SMOKE_MAX_BYTES=$(SOURCE_SMOKE_MAX_BYTES) $(SOURCE_SMOKE_COMPOSE) --project-name $(SOURCE_SMOKE_PROJECT_NAME) up --detach --build --wait --wait-timeout 120; \
	$(SOURCE_SMOKE_COMPOSE) --project-name $(SOURCE_SMOKE_PROJECT_NAME) exec -T postgres psql --no-psqlrc -v ON_ERROR_STOP=1 -U recursos_admin -d recursos < scripts/source-smoke-seed.sql; \
	API_PORT=$(SOURCE_SMOKE_API_PORT) SOURCE_SMOKE_OIDC_PORT=$(SOURCE_SMOKE_OIDC_PORT) SOURCE_SMOKE_MAX_BYTES=$(SOURCE_SMOKE_MAX_BYTES) SOURCE_SMOKE_PROJECT_NAME=$(SOURCE_SMOKE_PROJECT_NAME) sh ./scripts/source-artifact-smoke.sh

scheduler-smoke:
	@set -eu; \
	trap '$(COMPOSE) --project-name $(SOURCE_SMOKE_PROJECT_NAME)-scheduler down --volumes --remove-orphans' EXIT; \
	$(COMPOSE) --project-name $(SOURCE_SMOKE_PROJECT_NAME)-scheduler up --detach --build --wait --wait-timeout 120 postgres; \
	$(COMPOSE) --project-name $(SOURCE_SMOKE_PROJECT_NAME)-scheduler exec -T postgres psql --no-psqlrc -v ON_ERROR_STOP=1 -U recursos_admin -d recursos < scripts/sync-smoke-seed.sql; \
	SMOKE_UID=$$(id -u) SMOKE_GID=$$(id -g) $(COMPOSE) --project-name $(SOURCE_SMOKE_PROJECT_NAME)-scheduler run --rm --no-deps scheduler-smoke

canonical-smoke:
	@set -eu; \
	trap 'POSTGRES_PORT=$(CANONICAL_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(CANONICAL_SMOKE_PROJECT_NAME) --profile test down --volumes --remove-orphans' EXIT; \
	POSTGRES_PORT=$(CANONICAL_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(CANONICAL_SMOKE_PROJECT_NAME) --profile test up --detach --build --wait --wait-timeout 120 postgres; \
	POSTGRES_PORT=$(CANONICAL_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(CANONICAL_SMOKE_PROJECT_NAME) exec -T postgres psql --no-psqlrc -v ON_ERROR_STOP=1 -U recursos_admin -d recursos < scripts/canonical-smoke-seed.sql; \
	SMOKE_UID=$$(id -u) SMOKE_GID=$$(id -g) POSTGRES_PORT=$(CANONICAL_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(CANONICAL_SMOKE_PROJECT_NAME) --profile test run --rm --no-deps canonical-smoke

financial-smoke:
	@set -eu; \
	trap 'POSTGRES_PORT=$(FINANCIAL_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(FINANCIAL_SMOKE_PROJECT_NAME) --profile test down --volumes --remove-orphans' EXIT; \
	POSTGRES_PORT=$(FINANCIAL_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(FINANCIAL_SMOKE_PROJECT_NAME) --profile test up --detach --build --wait --wait-timeout 120 postgres; \
	POSTGRES_PORT=$(FINANCIAL_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(FINANCIAL_SMOKE_PROJECT_NAME) --profile test exec -T postgres psql --no-psqlrc -v ON_ERROR_STOP=1 -U recursos_admin -d recursos < scripts/financial-smoke-seed.sql; \
	SMOKE_UID=$$(id -u) SMOKE_GID=$$(id -g) POSTGRES_PORT=$(FINANCIAL_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(FINANCIAL_SMOKE_PROJECT_NAME) --profile test run --rm --no-deps financial-smoke

identity-smoke:
	@set -eu; \
	trap 'POSTGRES_PORT=$(IDENTITY_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(IDENTITY_SMOKE_PROJECT_NAME) --profile test down --volumes --remove-orphans' EXIT; \
	POSTGRES_PORT=$(IDENTITY_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(IDENTITY_SMOKE_PROJECT_NAME) --profile test up --detach --build --wait --wait-timeout 120 postgres; \
	POSTGRES_PORT=$(IDENTITY_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(IDENTITY_SMOKE_PROJECT_NAME) exec -T postgres psql --no-psqlrc -v ON_ERROR_STOP=1 -U recursos_admin -d recursos < scripts/identity-smoke-seed.sql; \
	SMOKE_UID=$$(id -u) SMOKE_GID=$$(id -g) POSTGRES_PORT=$(IDENTITY_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(IDENTITY_SMOKE_PROJECT_NAME) --profile test run --rm --no-deps identity-smoke

reconciliation-smoke: go-deps
	@set -eu; \
	trap 'POSTGRES_PORT=$(RECONCILIATION_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(RECONCILIATION_SMOKE_PROJECT_NAME) --profile test down --volumes --remove-orphans' EXIT; \
	POSTGRES_PORT=$(RECONCILIATION_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(RECONCILIATION_SMOKE_PROJECT_NAME) --profile test up --detach --build --wait --wait-timeout 120 postgres; \
	POSTGRES_PORT=$(RECONCILIATION_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(RECONCILIATION_SMOKE_PROJECT_NAME) exec -T postgres psql --no-psqlrc -v ON_ERROR_STOP=1 -U recursos_admin -d recursos < scripts/reconciliation-smoke-seed.sql; \
	SMOKE_UID=$$(id -u) SMOKE_GID=$$(id -g) POSTGRES_PORT=$(RECONCILIATION_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(RECONCILIATION_SMOKE_PROJECT_NAME) --profile test run --rm --no-deps reconciliation-smoke

query-smoke: go-deps
	$(QUERY_GO_RUN) go build -trimpath -ldflags="-s -w" -o /go/cache/recursus-query-smoke ./cmd/query-smoke
	@set -eu; \
	trap 'POSTGRES_PORT=$(QUERY_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(QUERY_SMOKE_PROJECT_NAME) --profile test down --volumes --remove-orphans; rm -f "$(QUERY_SMOKE_BINARY)"' EXIT; \
	POSTGRES_PORT=$(QUERY_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(QUERY_SMOKE_PROJECT_NAME) --profile test up --detach --build --wait --wait-timeout 120 postgres; \
	POSTGRES_PORT=$(QUERY_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(QUERY_SMOKE_PROJECT_NAME) exec -T postgres psql --no-psqlrc -v ON_ERROR_STOP=1 -U recursos_admin -d recursos < scripts/query-smoke-seed.sql; \
	SMOKE_UID=$$(id -u) SMOKE_GID=$$(id -g) POSTGRES_PORT=$(QUERY_SMOKE_POSTGRES_PORT) $(COMPOSE) --project-name $(QUERY_SMOKE_PROJECT_NAME) --profile test run --rm --no-deps query-smoke

smoke: health-smoke source-smoke canonical-smoke financial-smoke reconciliation-smoke query-smoke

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
	$(GO_RUN) go build -o /tmp/recursus-worker ./cmd/worker
	$(GO_RUN) go build -o /tmp/recursus-sync-smoke ./cmd/sync-smoke
	$(GO_RUN) go build -o /tmp/recursus-canonical-smoke ./cmd/canonical-smoke
	$(GO_RUN) go build -o /tmp/recursus-financial-smoke ./cmd/financial-smoke
	$(GO_RUN) go build -o /tmp/recursus-identity-smoke ./cmd/identity-smoke
	$(GO_RUN) go build -o /tmp/recursus-reconciliation-smoke ./cmd/reconciliation-smoke
	$(GO_RUN) go build -o /tmp/recursus-query-smoke ./cmd/query-smoke

web-deps:
	@mkdir -p "$(NPM_CACHE)"
	npm --cache "$(NPM_CACHE)" --prefix web ci --no-audit --no-fund

web-lint: web-deps
	npm --cache "$(NPM_CACHE)" --prefix web run lint

web-test: web-deps
	@if [ -z "$$PLAYWRIGHT_CHROMIUM_PATH" ]; then PLAYWRIGHT_BROWSERS_PATH="$(PLAYWRIGHT_BROWSERS_CACHE)" npm --cache "$(NPM_CACHE)" --prefix web exec -- playwright install --with-deps chromium; fi
	PLAYWRIGHT_BROWSERS_PATH="$(PLAYWRIGHT_BROWSERS_CACHE)" npm --cache "$(NPM_CACHE)" --prefix web test
	PLAYWRIGHT_BROWSERS_PATH="$(PLAYWRIGHT_BROWSERS_CACHE)" npm --cache "$(NPM_CACHE)" --prefix web run test:e2e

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

ci: lint test build web-audit docs-check schema-migration-test scheduler-smoke canonical-smoke financial-smoke identity-smoke reconciliation-smoke query-smoke
