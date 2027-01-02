#!/usr/bin/env bash
# Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
# SPDX-License-Identifier: LicenseRef-TheGate-EULA
#
# Refresh the CrowdSec Hub (parsers, scenarios, AppSec virtual-patching rules).
#
# This is the "intelligence" feed that keeps virtual patching current; CRS is
# updated separately by gate-api. Running it from here means the control plane
# never needs the Docker socket, which would be equivalent to host root.
#
# Works against a compose stack, a standalone container, or a CrowdSec
# installed directly on the host (auto-detected, override with --mode).
#
#   ./scripts/update-hub.sh                     # update + reload
#   ./scripts/update-hub.sh --dry-run           # show what would run
#   ./scripts/update-hub.sh --no-reload         # update without restarting
#   sudo ./scripts/update-hub.sh --install-schedule    # daily, systemd or cron
#   sudo ./scripts/update-hub.sh --uninstall-schedule

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

SERVICE="crowdsec"
CONTAINER="${GATE_CROWDSEC_CONTAINER:-gate-crowdsec}"
UNIT_NAME="the-gate-hub-update"
LOG_DIR="$ROOT/logs"
LOCK_FILE="$LOG_DIR/.hub-update.lock"

MODE="auto"
RELOAD=1
QUIET=0
DRY_RUN=0
ACTION="update"

usage() {
  cat <<'EOF'
Refresh the CrowdSec Hub (parsers, scenarios, AppSec virtual-patching rules).

This is the "intelligence" feed that keeps virtual patching current; CRS is
updated separately by gate-api. Running it from here means the control plane
never needs the Docker socket, which would be equivalent to host root.

Works against a compose stack, a standalone container, or a CrowdSec installed
directly on the host (auto-detected, override with --mode).

Usage:
  ./scripts/update-hub.sh                            # update + reload
  ./scripts/update-hub.sh --dry-run                  # show what would run
  ./scripts/update-hub.sh --no-reload                # update without restarting
  sudo ./scripts/update-hub.sh --install-schedule    # daily, systemd or cron
  sudo ./scripts/update-hub.sh --uninstall-schedule

Options:
  --mode auto|compose|container|host   Where CrowdSec runs (default: auto)
  --no-reload                          Do not restart/reload CrowdSec afterwards
  --dry-run                            Print the commands without running them
  --quiet                              Only report warnings and errors
  --install-schedule                   Install a daily job (systemd timer, else cron)
  --uninstall-schedule                 Remove the scheduled job
  -h, --help                           This text

Exit codes: 0 success, 1 error, 2 CrowdSec not found, 3 another run in progress.
EOF
}

log()  { [ "$QUIET" -eq 1 ] || printf '%s  %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$*"; }
warn() { printf '%s  WARNING: %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$*" >&2; }
# $1 is the message, $2 the optional exit code — use "$1", not "$*", or the
# exit code ends up printed as part of the message.
die()  { printf '%s  ERROR: %s\n' "$(date '+%Y-%m-%d %H:%M:%S')" "$1" >&2; exit "${2:-1}"; }

# run executes a command, or just prints it under --dry-run.
run() {
  if [ "$DRY_RUN" -eq 1 ]; then
    printf '  would run: %s\n' "$*"
    return 0
  fi
  "$@"
}

have() { command -v "$1" >/dev/null 2>&1; }

# compose_cmd resolves `docker compose` (v2) or legacy `docker-compose`.
compose_cmd() {
  if have docker && docker compose version >/dev/null 2>&1; then
    echo "docker compose"
  elif have docker-compose; then
    echo "docker-compose"
  else
    echo ""
  fi
}

detect_mode() {
  local dc
  dc="$(compose_cmd)"

  if [ -n "$dc" ] && [ -f "$ROOT/docker-compose.yml" ]; then
    # Only claim compose mode when the service actually has a running container.
    # Here-strings instead of pipes: under `set -o pipefail`, `cmd | grep -q`
    # has a racy exit status (SC2337).
    if grep -qx "$SERVICE" <<<"$($dc ps --status running --services 2>/dev/null)"; then
      echo "compose"
      return
    fi
  fi
  if have docker && grep -qx "$CONTAINER" <<<"$(docker ps --format '{{.Names}}' 2>/dev/null)"; then
    echo "container"
    return
  fi
  if have cscli; then
    echo "host"
    return
  fi
  echo "none"
}

# validate_mode makes an explicit --mode fail fast with a clear message instead
# of letting docker/cscli report something cryptic halfway through.
validate_mode() {
  local dc
  case "$1" in
    compose)
      dc="$(compose_cmd)"
      [ -n "$dc" ] || die "docker compose not available" 2
      grep -qx "$SERVICE" <<<"$($dc ps --status running --services 2>/dev/null)" ||
        die "compose service '$SERVICE' is not running (start the stack first)" 2
      ;;
    container)
      have docker || die "docker not available" 2
      grep -qx "$CONTAINER" <<<"$(docker ps --format '{{.Names}}' 2>/dev/null)" ||
        die "container '$CONTAINER' is not running (set GATE_CROWDSEC_CONTAINER to override)" 2
      ;;
    host)
      have cscli || die "cscli not found in PATH" 2
      ;;
    *)
      die "unknown mode: $1 (expected auto, compose, container or host)"
      ;;
  esac
}

# cscli_in runs a cscli subcommand in whichever place CrowdSec lives.
cscli_in() {
  local dc
  case "$MODE" in
    compose)
      dc="$(compose_cmd)"
      run $dc exec -T "$SERVICE" cscli "$@"
      ;;
    container)
      run docker exec "$CONTAINER" cscli "$@"
      ;;
    host)
      run cscli "$@"
      ;;
    *)
      die "unsupported mode: $MODE"
      ;;
  esac
}

reload_crowdsec() {
  local dc
  case "$MODE" in
    compose)
      # A restart also re-runs the image entrypoint, which performs its own
      # hub update/upgrade when the hub index and data dir are volumes — as
      # they are in this stack. The explicit pass above keeps the result
      # visible and independent of the entrypoint's 24h index heuristic.
      dc="$(compose_cmd)"
      run $dc restart "$SERVICE"
      ;;
    container)
      run docker restart "$CONTAINER"
      ;;
    host)
      if have systemctl; then
        # reload is not supported by every build; fall back to restart.
        run systemctl reload crowdsec 2>/dev/null || run systemctl restart crowdsec
      else
        warn "no systemctl found — restart CrowdSec manually to load the new items"
        return 0
      fi
      ;;
  esac
}

do_update() {
  log "mode: $MODE"

  # cscli hub update refreshes the catalogue index, hub upgrade pulls new
  # versions of the items already installed. Neither loads them into the
  # running engine: that is what the reload below is for.
  log "refreshing hub index"
  cscli_in hub update

  log "upgrading installed hub items"
  cscli_in hub upgrade

  if [ "$RELOAD" -eq 1 ]; then
    log "reloading CrowdSec to activate the new items"
    reload_crowdsec
  else
    warn "skipping reload (--no-reload): new items stay on disk until CrowdSec restarts"
  fi

  log "done"
}

# ---------------------------------------------------------------- scheduling

require_root() {
  if [ "$(id -u)" -ne 0 ]; then
    die "installing or removing the schedule needs root — re-run with sudo" 1
  fi
}

install_systemd_timer() {
  local svc="/etc/systemd/system/${UNIT_NAME}.service"
  local tmr="/etc/systemd/system/${UNIT_NAME}.timer"

  cat >"$svc" <<EOF
[Unit]
Description=The Gate — CrowdSec Hub update
Documentation=https://overthecloud.it
After=docker.service
Wants=network-online.target

[Service]
Type=oneshot
WorkingDirectory=${ROOT}
ExecStart=${ROOT}/scripts/update-hub.sh --quiet
# The update is best-effort: a failed run must not disable the timer.
SuccessExitStatus=0 2
EOF

  cat >"$tmr" <<EOF
[Unit]
Description=The Gate — daily CrowdSec Hub update

[Timer]
OnCalendar=daily
# Spread load across installations and avoid hammering the Hub at midnight.
RandomizedDelaySec=2h
# Catch up after the host was powered off.
Persistent=true

[Install]
WantedBy=timers.target
EOF

  systemctl daemon-reload
  systemctl enable --now "${UNIT_NAME}.timer"
  log "installed systemd timer ${UNIT_NAME}.timer (daily)"
  log "check with: systemctl list-timers ${UNIT_NAME}.timer"
}

install_cron_job() {
  local cron_file="/etc/cron.d/${UNIT_NAME}"
  mkdir -p "$LOG_DIR"

  cat >"$cron_file" <<EOF
# The Gate — daily CrowdSec Hub update
# Managed by scripts/update-hub.sh --install-schedule
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
SHELL=/bin/bash
17 4 * * * root cd ${ROOT} && ./scripts/update-hub.sh --quiet >> ${LOG_DIR}/hub-update.log 2>&1
EOF
  chmod 644 "$cron_file"
  log "installed cron job $cron_file (daily at 04:17)"
  log "output goes to ${LOG_DIR}/hub-update.log"
}

install_schedule() {
  require_root
  if have systemctl && [ -d /etc/systemd/system ]; then
    install_systemd_timer
  elif [ -d /etc/cron.d ]; then
    install_cron_job
  else
    die "neither systemd nor /etc/cron.d found — schedule $ROOT/scripts/update-hub.sh manually"
  fi
}

uninstall_schedule() {
  require_root
  local removed=0
  if have systemctl && grep -q "^${UNIT_NAME}.timer" <<<"$(systemctl list-unit-files 2>/dev/null)"; then
    systemctl disable --now "${UNIT_NAME}.timer" >/dev/null 2>&1 || true
    rm -f "/etc/systemd/system/${UNIT_NAME}.timer" "/etc/systemd/system/${UNIT_NAME}.service"
    systemctl daemon-reload
    log "removed systemd timer ${UNIT_NAME}.timer"
    removed=1
  fi
  if [ -f "/etc/cron.d/${UNIT_NAME}" ]; then
    rm -f "/etc/cron.d/${UNIT_NAME}"
    log "removed cron job /etc/cron.d/${UNIT_NAME}"
    removed=1
  fi
  [ "$removed" -eq 1 ] || log "nothing scheduled to remove"
}

# -------------------------------------------------------------------- parsing

while [ $# -gt 0 ]; do
  case "$1" in
    --mode)                MODE="${2:-auto}"; shift 2 ;;
    --mode=*)              MODE="${1#*=}"; shift ;;
    --no-reload)           RELOAD=0; shift ;;
    --dry-run)             DRY_RUN=1; shift ;;
    --quiet)               QUIET=1; shift ;;
    --install-schedule)    ACTION="install-schedule"; shift ;;
    --uninstall-schedule)  ACTION="uninstall-schedule"; shift ;;
    -h|--help)             usage; exit 0 ;;
    *)                     die "unknown option: $1 (try --help)" ;;
  esac
done

case "$ACTION" in
  install-schedule)   install_schedule; exit 0 ;;
  uninstall-schedule) uninstall_schedule; exit 0 ;;
esac

if [ "$MODE" = "auto" ]; then
  MODE="$(detect_mode)"
  if [ "$MODE" = "none" ]; then
    die "CrowdSec not found (no compose service, no container '$CONTAINER', no cscli in PATH)" 2
  fi
else
  validate_mode "$MODE"
fi

# Serialise runs: the scheduled job and a manual one must not overlap, since a
# restart in the middle of an upgrade can leave the hub half-applied.
mkdir -p "$LOG_DIR"
if [ "$DRY_RUN" -eq 0 ] && have flock; then
  exec 9>"$LOCK_FILE"
  flock -n 9 || die "another update-hub run is in progress" 3
fi

do_update
