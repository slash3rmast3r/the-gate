#!/bin/sh
# Copyright (c) 2026 Carlo Savino — Over The Cloud — https://overthecloud.it
# SPDX-License-Identifier: MIT
#
# gate-api used to run the server as root. It still starts as root so that the
# bind-mounted directories (owned by root on the host) can be adopted, then
# drops to an unprivileged user for the actual process.
set -eu

GATE_UID="${GATE_UID:-10001}"
GATE_GID="${GATE_GID:-10001}"

# Directories the API writes to. Missing or read-only paths are skipped: a
# failure to adjust ownership must not prevent the service from starting.
WRITABLE_DIRS="
${GATE_TRAEFIK_DYNAMIC_DIR:-/traefik-dynamic}
${GATE_CORAZA_DIR:-/coraza}
${GATE_ERRORPAGES_DIR:-/errorpages}
${GATE_LOG_DIR:-/var/log/traefik}
"

if [ "$(id -u)" = "0" ]; then
  for dir in $WRITABLE_DIRS; do
    [ -d "$dir" ] || continue
    chown -R "${GATE_UID}:${GATE_GID}" "$dir" 2>/dev/null || \
      echo "entrypoint: could not chown $dir (continuing)" >&2
  done

  # acme.json is written by Traefik; we only need to read it for the
  # certificates page, so ownership is deliberately left alone.
  exec su-exec "${GATE_UID}:${GATE_GID}" /app/gate "$@"
fi

# Already unprivileged (explicit `user:` in compose): run as-is.
exec /app/gate "$@"
