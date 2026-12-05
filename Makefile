.PHONY: install-web web build test race vet fmt

install-web:
	npm --prefix web ci --no-fund

web:
	npm --prefix web run build

build: web
	mkdir -p bin
	CGO_ENABLED=1 go build -trimpath -o bin/tinydot ./cmd/tinydot

test: web
	CGO_ENABLED=1 go test ./...

race: web
	CGO_ENABLED=1 go test -race ./...

vet: web
	CGO_ENABLED=1 go vet ./...

fmt:
	gofmt -w cmd internal web/embed.go
