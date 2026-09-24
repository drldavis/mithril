SHELL := /bin/sh

.PHONY: build dev dev-api dev-web docker-build docker-down docker-up format format-check generate generate-check lint migrate railway-check test typecheck verify

build:
	npm --prefix web run build
	go build -o bin/mithril ./cmd/mithril
	go build -o bin/migrate ./cmd/migrate

dev:
	wt step tether -- $(MAKE) -j2 dev-api dev-web

dev-api:
	go run ./cmd/mithril

dev-web:
	npm --prefix web run dev

docker-build:
	test -n "$(VITE_CLERK_PUBLISHABLE_KEY)"
	docker build --build-arg VITE_CLERK_PUBLISHABLE_KEY="$(VITE_CLERK_PUBLISHABLE_KEY)" -t mithril .

docker-down:
	docker compose --env-file .env.local down

docker-up:
	docker compose --env-file .env.local up -d --wait postgres

format:
	gofmt -w $$(find cmd internal -name '*.go' -type f)
	npm --prefix web run format

format-check:
	test -z "$$(gofmt -l $$(find cmd internal -name '*.go' -type f))"
	npm --prefix web run format:check

generate:
	sqlc generate

generate-check:
	@set -eu; snapshot=$$(mktemp -d); trap 'rm -rf "$$snapshot"' EXIT; \
		cp -R internal/store "$$snapshot/store"; \
		sqlc generate; \
		diff -ru "$$snapshot/store" internal/store

lint:
	go vet ./cmd/... ./internal/...
	npm --prefix web run lint

migrate:
	go run ./cmd/migrate

railway-check:
	npm run railway:check

test:
	go test ./cmd/... ./internal/...
	npm --prefix web run test

typecheck:
	npm --prefix web run typecheck

verify: generate-check format-check lint railway-check typecheck test
	$(MAKE) build VITE_CLERK_PUBLISHABLE_KEY=pk_test_mithril_verification
	$(MAKE) docker-build VITE_CLERK_PUBLISHABLE_KEY=pk_test_mithril_verification
