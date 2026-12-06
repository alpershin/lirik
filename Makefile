.PHONY: build web check dev test

build: web
	go build -o bin/lirik ./cmd/lirik

web:
	cd web && npm ci --silent && npm run build

check:
	test -z "$$(gofmt -l .)"
	go vet ./...
	go test ./...
	cd web && npm run check

test:
	go test ./...

dev:
	go run ./cmd/lirik serve --data ./data --addr 127.0.0.1:8740 --trust 127.0.0.1/32
