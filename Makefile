# Build the web interface, then the binary that embeds it. The web build
# needs Node; without it, the binary serves only the API.

.PHONY: all ui factory test docs clean

all: ui factory

ui:
	cd web && npm ci && npm run build
	cd docs && npm install --no-audit --no-fund && DOCS_BASE=/docs/ npx vitepress build --outDir ../internal/server/docs/dist

VERSION ?= $(shell git describe --always --dirty 2>/dev/null || echo dev)

factory:
	CGO_ENABLED=0 go build -ldflags "-X main.buildVersion=$(VERSION)" -o bin/factory ./cmd/factory

test:
	go vet ./...
	go test -race ./...

# The documentation website, as static HTML in docs/.vitepress/dist.
docs:
	cd docs && npm install --no-audit --no-fund && npm run build

clean:
	rm -rf bin internal/server/ui/dist internal/server/docs/dist docs/.vitepress/dist docs/.vitepress/cache
