#!/bin/sh
# Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
# SPDX-License-Identifier: LicenseRef-TheGate-EULA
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

  # Same fault, second file: CrowdSec writes local_api_credentials.yaml
  # root-owned 600, so uid ${GATE_UID} could not read the machine login and
  # "Unblock" failed with "crowdsec machine credentials missing" (bouncer keys
  # can only read decisions). The mount is read-only and the file is
  # CrowdSec's, so copy it instead of adopting it: a private 600 copy owned by
  # the API user, on the /tmp tmpfs, pointed to by GATE_CROWDSEC_CREDENTIALS.
  # The password is stable across CrowdSec restarts ("Local agent already
  # registered"); only a wiped CrowdSec database changes it, and then a
  # gate-api restart picks the new one up. Explicit CROWDSEC_MACHINE_ID /
  # CROWDSEC_MACHINE_PASSWORD still take precedence in the server.
  CS_CREDS="${GATE_CROWDSEC_CREDENTIALS:-/crowdsec/local_api_credentials.yaml}"
  if [ -f "$CS_CREDS" ]; then
    CS_COPY_DIR=/tmp/gate-crowdsec
    # Subshell: the umask must not leak into the server, whose files (error
    # pages, Traefik config) other containers need to read.
    if ( umask 077 && mkdir -p "$CS_COPY_DIR" && cp "$CS_CREDS" "$CS_COPY_DIR/credentials.yaml" &&
         chown -R "${GATE_UID}:${GATE_GID}" "$CS_COPY_DIR" && chmod 700 "$CS_COPY_DIR" &&
         chmod 600 "$CS_COPY_DIR/credentials.yaml" ) 2>/dev/null; then
      export GATE_CROWDSEC_CREDENTIALS="$CS_COPY_DIR/credentials.yaml"
    else
      echo "entrypoint: could not prepare CrowdSec machine credentials from $CS_CREDS (unblock will fail)" >&2
    fi
  fi

  exec su-exec "${GATE_UID}:${GATE_GID}" /app/gate "$@"
fi

# Already unprivileged (explicit `user:` in compose): run as-is.
exec /app/gate "$@"
