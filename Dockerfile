# syntax=docker/dockerfile:1.7

# Cross-compile any GOOS/GOARCH inside Linux: CGO_ENABLED=0 keeps every
# binary fully static and free of libc / system deps.

FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS builder
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .

ARG VERSION=dev
ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG TARGETVARIANT=

RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    set -e; \
    EXT=""; if [ "$TARGETOS" = "windows" ]; then EXT=".exe"; fi; \
    GOARM=""; case "$TARGETVARIANT" in v6) GOARM=6 ;; v7) GOARM=7 ;; esac; \
    CGO_ENABLED=0 \
    GOOS="$TARGETOS" \
    GOARCH="$TARGETARCH" \
    GOARM="$GOARM" \
    go build \
      -trimpath \
      -ldflags="-s -w -X main.version=${VERSION}" \
      -o "/out/port-killer${EXT}" .

# Default export stage — `docker build --target export --output ./bin .`
# yields the host's native binary in ./bin/.
FROM scratch AS export
COPY --from=builder /out/* /
