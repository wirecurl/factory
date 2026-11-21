# Builds the factory binary with nothing but Docker on the machine:
#   make dist
# The result is bin/factory, a static Linux binary with the web interface
# and the documentation inside. With BuildKit, also:
#   docker build -f build/Dockerfile --output bin .

FROM node:24-bookworm-slim AS web
WORKDIR /src
COPY web/package.json web/package-lock.json web/
RUN cd web && npm ci --no-audit --no-fund
COPY docs/package.json docs/
RUN cd docs && npm install --no-audit --no-fund
COPY web web
COPY docs docs
COPY design design
RUN mkdir -p internal/server/ui internal/server/docs \
    && cd web && npm run build \
    && cd ../docs && DOCS_BASE=/docs/ npx vitepress build --outDir ../internal/server/docs/dist

FROM golang:1.26-bookworm AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/internal/server/ui/dist internal/server/ui/dist
COPY --from=web /src/internal/server/docs/dist internal/server/docs/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.buildVersion=${VERSION}" -o /out/factory ./cmd/factory

FROM scratch
COPY --from=go /out/factory /factory
