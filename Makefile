# Developer tasks. Run `make` or `make help` for the list.

# Local settings (ADMIN_PASSWORD, STORAGE_BOOTSTRAP_TOKEN, ...) come from .env, see .env.example.
ifneq (,$(wildcard .env))
include .env
export
endif

ifeq ($(OS),Windows_NT)
EXE := .exe
endif

BINARY      := .local/allure-portal-hub$(EXE)
STATICCHECK := honnef.co/go/tools/cmd/staticcheck@v0.8.2
PRETTIER    := npx prettier "**/*.{js,mjs,css}"
# Skip ignored folders such as .local, and preserve spaces in source paths.
GOFMT       = git ls-files -zco --exclude-standard "*.go" | xargs -0 gofmt

# The app keeps its SQLite registry here when run locally.
export DATA_DIR ?= .local/data
# `make storage` publishes Report Storage on this address.
export STORAGE_URL ?= http://localhost:3000
STORAGE_CONTAINER := allure-portal-hub-dev-storage

.DEFAULT_GOAL := help

.PHONY: help
help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-z-]+:.*## / {printf "  %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

## Run

.PHONY: run
run: ## Run the hub with .env (needs Storage, see `make storage`)
	go run ./cmd/allure-portal-hub

.PHONY: storage
storage: ## Start Report Storage from compose.yaml on localhost:3000
	docker compose run -d --rm --name $(STORAGE_CONTAINER) -p 127.0.0.1:3000:3000 storage

.PHONY: storage-stop
storage-stop: ## Stop the local Report Storage
	docker stop $(STORAGE_CONTAINER)

.PHONY: up
up: ## Run the full stack with Docker Compose
	docker compose up --build

.PHONY: build
build: ## Build the hub binary into .local/
	go build -trimpath -o $(BINARY) ./cmd/allure-portal-hub

.PHONY: deps
deps: ## Install the pinned Node publisher and tooling
	npm ci --ignore-scripts

.PHONY: openapi
openapi: ## Regenerate internal/api/api.gen.go from internal/api/openapi.yaml
	go generate ./internal/api

.PHONY: openapi-check
openapi-check: openapi ## Fail if internal/api/api.gen.go is out of date
	git diff --exit-code -- internal/api

## Code quality

.PHONY: fmt
fmt: ## Format Go and JS/CSS
	$(GOFMT) -w
	$(PRETTIER) --write

.PHONY: fmt-check
fmt-check: ## Fail if any file needs formatting
	@files="$$($(GOFMT) -l)" || exit $$?; \
		test -z "$$files" || { echo "gofmt needed:"; printf '%s\n' "$$files"; exit 1; }
	$(PRETTIER) --check

.PHONY: vet
vet: ## Run go vet
	go vet ./...

.PHONY: lint
lint: vet ## Run go vet and staticcheck
	go run $(STATICCHECK) ./...

## Tests

.PHONY: test
test: ## Run Go and JS unit tests
	go test ./... -count=1
	npm test

.PHONY: cover
cover: ## Run Go tests and print coverage across packages (profile in .local/cover.out)
	@mkdir -p .local
	go test ./... -count=1 -coverpkg=./... -coverprofile=.local/cover.out
	go tool cover -func=.local/cover.out | tail -n 1

.PHONY: test-race
test-race: ## Run Go tests with the race detector (needs cgo)
	CGO_ENABLED=1 go test -race ./... -count=1 -timeout 10m

# Runs each `func FuzzXxx` in a *_test.go file; failing inputs land in its package's testdata/fuzz/.
FUZZTIME ?= 30s
.PHONY: fuzz
fuzz: ## Fuzz every Go fuzz target for FUZZTIME each (default 30s)
	@files=$$(git grep -l '^func Fuzz' -- '*_test.go') || { echo "No Go fuzz targets found" >&2; exit 1; }; \
	for file in $$files; do \
		for target in $$(sed -n 's/^func \(Fuzz[A-Za-z0-9_]*\).*/\1/p' "$$file"); do \
			echo "Fuzzing $$target in $$file"; \
			go test -run '^$$' -fuzz "^$$target\$$" -fuzztime "$(FUZZTIME)" "./$$(dirname "$$file")" || exit 1; \
		done; \
	done

.PHONY: test-integration
test-integration: build ## Publish real reports to a built Storage checkout (see README)
	npm run test:integration

.PHONY: test-browser
test-browser: ## Click through the UI in Chromium (needs Docker)
	npm run test:browser

.PHONY: test-containers
test-containers: ## Verify the Docker images and Compose deployment end to end
	npm run test:containers

## Bundles

.PHONY: fast
fast: fmt-check openapi-check lint test ## Quick pre-commit gate: formatting, linters, unit tests

.PHONY: check
check: fast test-integration ## Everything that runs without Docker

.PHONY: clean
clean: ## Remove build output and local app data
	rm -rf $(BINARY) $(DATA_DIR)
