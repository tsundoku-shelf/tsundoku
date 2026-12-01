.PHONY: web build run test dev-web

web:
	cd web && npm ci && npm run build

build: web
	CGO_ENABLED=0 go build -o bin/tsundoku ./cmd/tsundoku

run: build
	./bin/tsundoku

test:
	go vet ./... && go test ./...

# Vite dev server with hot reload; proxies /api to the Go server on :8080.
dev-web:
	cd web && npm run dev
