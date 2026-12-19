.PHONY: test lint sqlc web build run migrate

test:
	go test ./...

lint:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; echo "gofmt: files need formatting"; exit 1; }
	go vet ./...
	go tool staticcheck ./...

sqlc:
	go tool sqlc generate

web:
	cd web && npm ci && npm run build

build:
	go build -o bin/veta ./cmd/veta

run:
	go run ./cmd/veta serve

migrate:
	go run ./cmd/veta migrate up
