FROM golang:1.26-alpine AS build
WORKDIR /src
ENV GOTOOLCHAIN=auto
RUN apk add --no-cache git ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG GATE_VERSION=0.6.6
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
  -ldflags="-s -w -X github.com/overthecloud/the-gate/internal/api.Version=${GATE_VERSION}" \
  -o /out/gate ./cmd/gate

# Runtime: no docker-cli, and the server process drops to an unprivileged user
# via the entrypoint. (A root `hub-update` stage with docker-cli used to sit
# here for the Settings "Update CrowdSec Hub" button; both were removed in
# 0.6.6 — the Hub is refreshed by scripts/update-hub.* and CrowdSec restarts.)
FROM alpine:3.23 AS runtime
# upgrade before add: the base image carries whatever package versions existed
# when upstream last rebuilt it, which lagged behind the 3.23 branch by several
# releases (busybox, and OpenSSL via libcrypto3/libssl3 — not a gap to keep in
# a control plane).
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates wget su-exec
COPY --from=build /out/gate /app/gate
COPY entrypoint.sh /entrypoint.sh
RUN adduser -D -u 10001 -h /app gate && chmod +x /entrypoint.sh
WORKDIR /app
EXPOSE 8080
ENTRYPOINT ["/entrypoint.sh"]
