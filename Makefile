VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: web build run test dev-web

web:
	cd web && npm ci && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags "-X github.com/tsundoku-shelf/tsundoku/internal/version.Version=$(VERSION)" -o bin/tsundoku ./cmd/tsundoku

run: build
	./bin/tsundoku

test:
	go vet ./... && go test ./...

# Vite dev server with hot reload; proxies /api to the Go server on :8080.
dev-web:
	cd web && npm run dev
