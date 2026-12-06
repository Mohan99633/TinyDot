.PHONY: install-web web build package-linux test race vet fmt

install-web:
	npm --prefix web ci --no-fund

web:
	npm --prefix web run build

build: web
	mkdir -p bin
	CGO_ENABLED=1 go build -trimpath -o bin/tinydot ./cmd/tinydot

package-linux: export TINYDOT_PACKAGE_VERSION = $(VERSION)
package-linux: web
	bash scripts/package-linux.sh "$$TINYDOT_PACKAGE_VERSION"

test: web
	CGO_ENABLED=1 go test ./...

race: web
	CGO_ENABLED=1 go test -race ./...

vet: web
	CGO_ENABLED=1 go vet ./...

fmt:
	gofmt -w cmd internal web/embed.go
