# Build the web interface, then the binary that embeds it. The web build
# needs Node; without it, the binary serves only the API.

.PHONY: all ui factory test clean

all: ui factory

ui:
	cd web && npm ci && npm run build

factory:
	CGO_ENABLED=0 go build -o bin/factory ./cmd/factory

test:
	go vet ./...
	go test -race ./...

clean:
	rm -rf bin internal/server/ui/dist
