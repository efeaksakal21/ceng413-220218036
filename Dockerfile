# syntax=docker/dockerfile:1
# Multi-stage build: compile with the Go toolchain, run on a pinned minimal Alpine.
# No secrets or environment-specific config here; everything comes from env at runtime.

FROM golang:1.26-alpine AS build
WORKDIR /src
# Dependency manifests first so this layer caches across source edits.
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .
ENV CGO_ENABLED=0
# The image is only built when vet and the unit tests pass. Database tests skip
# here (no TEST_DATABASE_URL); run them locally as described in the README.
RUN go vet ./... && go test ./...
RUN GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server .

FROM alpine:3.21@sha256:bc21487101ae47172509130ee1092cc273a831968d64b617776d1f69c81e42ab
# Pull security fixes published after the pinned base image (e.g. busybox, zlib CVEs).
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates
COPY --from=build /out/server /app/server
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -q -O /dev/null "http://127.0.0.1:${PORT:-8080}/healthz" || exit 1
ENTRYPOINT ["/app/server"]
