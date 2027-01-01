FROM golang:1.26-alpine AS build
WORKDIR /src
ENV GOTOOLCHAIN=auto
RUN apk add --no-cache git ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG GATE_VERSION=0.6.3
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
  -ldflags="-s -w -X github.com/overthecloud/the-gate/internal/api.Version=${GATE_VERSION}" \
  -o /out/gate ./cmd/gate

# Opt-in image for the CrowdSec Hub update button, which shells out to
# `docker exec` and therefore needs the CLI plus the docker socket.
# Build with: docker build --target hub-update ./backend
# It stays root by design — socket access is equivalent to host root, so use it
# only with docker-compose.hub-update.yml on a host you fully trust.
FROM alpine:3.23 AS hub-update
# upgrade before add: the base image carries whatever package versions existed
# when upstream last rebuilt it, which lagged behind the 3.23 branch by several
# releases (busybox, and OpenSSL via libcrypto3/libssl3 — not a gap to keep in
# a control plane).
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates wget docker-cli su-exec
COPY --from=build /out/gate /app/gate
COPY entrypoint.sh /entrypoint.sh
RUN adduser -D -u 10001 -h /app gate && chmod +x /entrypoint.sh
WORKDIR /app
EXPOSE 8080
ENTRYPOINT ["/entrypoint.sh"]

# Default runtime (last stage = default build target): no docker-cli, and the
# server process drops to an unprivileged user via the entrypoint.
FROM alpine:3.23 AS runtime
# See the note on the hub-update stage: upgrade the base packages first.
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates wget su-exec
COPY --from=build /out/gate /app/gate
COPY entrypoint.sh /entrypoint.sh
RUN adduser -D -u 10001 -h /app gate && chmod +x /entrypoint.sh
WORKDIR /app
EXPOSE 8080
ENTRYPOINT ["/entrypoint.sh"]
