.DEFAULT_GOAL := help
.PHONY: help setup dev dev-api dev-web build sidecar generate lint lint-go lint-web lint-rust lint-docs fix test test-go test-api test-web test-rust test-e2e up down status shot docs docs-serve

TAURI := frontend/src-tauri
ZENSICAL := uvx zensical@0.1.7
DEV_ENV := root="$(CURDIR)" && . scripts/dev-env.sh

help: ## List the commands
	@grep -hE '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F ':.*## ' '{printf "  make %-10s %s\n", $$1, $$2}'

setup: ## Install the frontend's dependencies and the test browser
	cd frontend && pnpm install && pnpm exec playwright install webkit

dev: sidecar ## Run the desktop app
	$(DEV_ENV) && cd frontend && pnpm tauri dev

dev-api: ## Run the API alone with reload, on 127.0.0.1:1441 (needs air)
	$(DEV_ENV) && cd backend && air

dev-web: ## Run the UI in a browser, on localhost:1440 (needs dev-api)
	cd frontend && pnpm dev

up: ## Start this worktree's own API and UI in the background, or restart them
	scripts/stack.sh up

down: ## Stop them
	scripts/stack.sh down

status: ## Show their URLs, health, and log files
	scripts/stack.sh status

shot: ## Save a screenshot of the running UI (PAGE=/#/settings OUT=file.png)
	scripts/stack.sh shot "$(PAGE)" "$(OUT)"

build: ## Build the packaged app
	cd frontend && pnpm tauri build

sidecar: ## Build the API where Tauri looks for it
	scripts/build-sidecar.sh

generate: ## Write openapi.json and the TypeScript types from the Go API
	cd backend && go run ./cmd/export-openapi > ../openapi/openapi.json
	cd frontend && pnpm generate:api

lint: lint-go lint-web lint-rust lint-docs ## Check formatting, lints, and types

lint-go:
	cd backend && golangci-lint run

lint-web:
	cd frontend && pnpm lint && pnpm check

lint-rust: sidecar frontend/dist
	cd $(TAURI) && cargo fmt --check && cargo clippy --all-targets -- -D warnings

lint-docs: docs
	node scripts/check-docs.mjs

fix: ## Apply formatting and lint fixes
	cd backend && golangci-lint run --fix
	cd frontend && pnpm lint:fix
	cd $(TAURI) && cargo fmt

test: test-go test-web test-rust test-e2e ## Run every test

test-go:
	cd backend && go vet -tags fakeagent ./...
	cd backend && go test -race ./...

test-api: ## Run only the API tests
	cd backend && go test ./tests/api

test-web:
	cd frontend && pnpm test

test-rust: sidecar frontend/dist
	cd $(TAURI) && cargo test

test-e2e: ## Run the end-to-end tests (ARGS="-g connects")
	cd frontend && pnpm test:e2e $(ARGS)

docs: ## Build the book into site/, and check its links (needs uv)
	$(ZENSICAL) build --clean --strict

docs-serve: ## Serve the book on localhost:8000, with reload
	$(ZENSICAL) serve

# Tauri does not compile without its frontendDist folder.
frontend/dist:
	cd frontend && pnpm build
