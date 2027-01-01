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
${GATE_ERRORPAGES_DIR:-/errorpages}
${GATE_LOG_DIR:-/var/log/traefik}
"

if [ "$(id -u)" = "0" ]; then
  for dir in $WRITABLE_DIRS; do
    [ -d "$dir" ] || continue
    chown -R "${GATE_UID}:${GATE_GID}" "$dir" 2>/dev/null || \
      echo "entrypoint: could not chown $dir (continuing)" >&2
  done

  # acme.json used to be left alone on the grounds that the API "only needs
  # to read it". That was wrong: Traefik creates it root-owned with mode 600,
  # which nobody but root can read, so once this process stopped running as
  # root the certificates page — and, through it, the whole dashboard — failed
  # with "open /letsencrypt/acme.json: permission denied". Force-renew also
  # writes to it.
  #
  # Handing the single file to the API user is safe for Traefik: it runs as
  # root with the default capabilities, so ownership does not stop it, and
  # both processes rewrite the file in place, which keeps the owner. The mode
  # is pinned to 600 because that is what Traefik insists on; anything wider
  # makes it refuse the store. Never touch the directory or other files here.
  ACME_FILE="${GATE_ACME_STORAGE:-/letsencrypt/acme.json}"
  if [ -f "$ACME_FILE" ]; then
    if ! { chown "${GATE_UID}:${GATE_GID}" "$ACME_FILE" && chmod 600 "$ACME_FILE"; } 2>/dev/null; then
      echo "entrypoint: could not hand $ACME_FILE to ${GATE_UID} (certificates page will fail)" >&2
    fi
  fi

  exec su-exec "${GATE_UID}:${GATE_GID}" /app/gate "$@"
fi

# Already unprivileged (explicit `user:` in compose): run as-is.
exec /app/gate "$@"
