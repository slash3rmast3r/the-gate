#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

if [[ ! -f .env ]]; then
  cp .env.example .env
  # Distinct secret per purpose: reusing one value meant the admin UI login
  # and the database shared a password.
  KEY="$(openssl rand -hex 32)"
  SECRET="$(openssl rand -hex 32)"
  ADMIN_PASS="$(openssl rand -hex 16)"
  DB_PASS="$(openssl rand -hex 16)"
  sed -i.bak "s/GATE_ADMIN_PASSWORD=.*/GATE_ADMIN_PASSWORD=${ADMIN_PASS}/" .env
  sed -i.bak "s/GATE_SESSION_SECRET=.*/GATE_SESSION_SECRET=${SECRET}/" .env
  sed -i.bak "s/BOUNCER_KEY_TRAEFIK=.*/BOUNCER_KEY_TRAEFIK=${KEY}/" .env
  sed -i.bak "s/POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=${DB_PASS}/" .env
  rm -f .env.bak
  chmod 600 .env 2>/dev/null || true
  echo "Created .env with generated secrets. Edit ACME_EMAIL / DOMAIN before going live."
fi

mkdir -p logs/traefik
chmod +x scripts/*.sh 2>/dev/null || true

if [[ ! -f coraza/rules/REQUEST-920-PROTOCOL-ENFORCEMENT.conf ]]; then
  echo "Fetching OWASP CRS (recommended)..."
  ./scripts/fetch-crs.sh || echo "CRS fetch skipped — starter rules only."
fi

docker compose pull
docker compose build
docker compose up -d

# --- CrowdSec Hub: first refresh and daily schedule --------------------------
#
# The Hub carries the AppSec virtual-patching rules, so it has to keep moving
# after install. gate-api cannot do it without the Docker socket (host root),
# so the job lives here instead. Set GATE_SKIP_HUB_SCHEDULE=1 to opt out.

wait_for_crowdsec() {
  echo "Waiting for CrowdSec to become healthy..."
  for _ in $(seq 1 60); do
    if docker compose exec -T crowdsec cscli version >/dev/null 2>&1; then
      return 0
    fi
    sleep 5
  done
  return 1
}

if [[ "${GATE_SKIP_HUB_SCHEDULE:-0}" != "1" ]]; then
  if wait_for_crowdsec; then
    echo "Running the first CrowdSec Hub update..."
    # Already freshly started by `up -d`, so skip the extra restart here.
    ./scripts/update-hub.sh --no-reload || echo "Hub update skipped — run ./scripts/update-hub.sh later."

    if [[ $EUID -eq 0 ]]; then
      ./scripts/update-hub.sh --install-schedule || \
        echo "Could not install the daily schedule — run: sudo ./scripts/update-hub.sh --install-schedule"
    elif command -v sudo >/dev/null 2>&1 && sudo -n true 2>/dev/null; then
      sudo ./scripts/update-hub.sh --install-schedule || \
        echo "Could not install the daily schedule — run: sudo ./scripts/update-hub.sh --install-schedule"
    else
      echo
      echo "To keep the CrowdSec Hub updated daily, run once:"
      echo "  sudo ./scripts/update-hub.sh --install-schedule"
    fi
  else
    echo "CrowdSec did not become ready in time — run ./scripts/update-hub.sh once it is up."
  fi
fi

echo
echo "The Gate UI: https://$(hostname -f 2>/dev/null || echo localhost):${GATE_PORT:-9444}"
echo "Login: see GATE_ADMIN_USER / GATE_ADMIN_PASSWORD in .env"
echo "Add an Application pointing at http://whoami:80 for a smoke test."