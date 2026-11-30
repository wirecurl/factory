# Build the web interface, then the binary that embeds it. The web build
# needs Node; without it, the binary serves only the API.

.PHONY: all ui factory dist test test-ui docs clean

# One after the other, also under "make -j": the binary embeds what the web
# build wrote, so it must not be built beside it.
.NOTPARALLEL:

all: ui factory

ui:
	cd web && npm ci && npm run build
	cd docs && npm install --no-audit --no-fund && DOCS_BASE=/docs/ npx vitepress build --outDir ../internal/server/docs/dist

VERSION ?= $(shell git describe --always --dirty 2>/dev/null || echo dev)

factory:
	CGO_ENABLED=0 go build -ldflags "-X main.buildVersion=$(VERSION)" -o bin/factory ./cmd/factory

# The same binary, built in Docker: no Go or Node needed here.
dist:
	docker build -f build/Dockerfile --build-arg VERSION=$(VERSION) --target go -t factory-build .
	mkdir -p bin
	id=$$(docker create factory-build) && docker cp $$id:/out/factory bin/factory && docker rm $$id >/dev/null

test:
	go vet ./...
	go test -race ./...

# The tests of the web interface's own logic. They need Node 24 or newer,
# which runs TypeScript as it is; nothing is installed for them.
test-ui:
	cd web && npm test

# The documentation website, as static HTML in docs/.vitepress/dist.
docs:
	cd docs && npm install --no-audit --no-fund && npm run build

clean:
	rm -rf bin internal/server/ui/dist internal/server/docs/dist docs/.vitepress/dist docs/.vitepress/cache
