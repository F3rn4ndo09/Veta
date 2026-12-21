.PHONY: test lint sqlc web web-test build run migrate smoke shellcheck

test:
	go test ./...

lint:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; echo "gofmt: files need formatting"; exit 1; }
	go vet ./...
	go tool staticcheck ./...

sqlc:
	go tool sqlc generate

# The SPA is compiled into internal/web/dist and embedded in the binary.
# `go test`/`go vet` do not need it: dist/.gitkeep keeps the embed valid and
# the handler then serves a "make web" notice.
web:
	cd web && npm ci && npm run build

web-test:
	cd web && npm test

build: web
	go build -o bin/veta ./cmd/veta

run: web
	go run ./cmd/veta serve

migrate:
	go run ./cmd/veta migrate up

# End-to-end deployment test: compose up, admin via CLI, healthz through
# Caddy, backup.sh full, restore-test.sh (prints RESTORE OK). Needs Docker.
# Behind a TLS-intercepting proxy: make smoke SMOKE_BUILD_CA=/path/to/ca.pem
SMOKE_BUILD_CA ?=
smoke:
	SMOKE_BUILD_CA="$(SMOKE_BUILD_CA)" deploy/scripts/smoke.sh

shellcheck:
	shellcheck deploy/scripts/*.sh deploy/postgres/*.sh
