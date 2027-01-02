# The Gate

**Self-hosted edge control plane** — reverse proxy + WAF + bot/IP intelligence, managed from a web UI.

| | |
|---|---|
| **Version** | **0.6.6** |
| **Author** | Carlo Savino — [info@savinocarlo.it](mailto:info@savinocarlo.it) — [www.savinocarlo.it](https://www.savinocarlo.it) |
| **Company** | [Over The Cloud](https://overthecloud.it) |
| **License** | [Proprietary EULA](./LICENSE) — free for personal, non-commercial use; no modification, no commercial use |
| **Security** | [SECURITY.md](./SECURITY.md) |

The Gate is **not** a binary fork of SafeLine. It orchestrates open components (Traefik, CrowdSec, ModSecurity/OWASP CRS) with an application-centric admin UI.

---

## What you get

- **Dashboard** — health, apps, decisions, certs, protections, recent audit
- **Applications** — public host → upstream, WAF mode, rate limit, auth, geo-block, TLS
- **Traefik v3** — routing, Let’s Encrypt, middlewares
- **CrowdSec** — decisions + AppSec (with Hub updates)
- **ModSecurity + OWASP CRS** — WAF engine and rule set, in `owasp/modsecurity-crs` sidecars (one per profile; the CRS version is the image tag)
- **Unified edge check** — one Traefik `forwardAuth` (`gate-check` → `/internal/check`) for deny groups, geo, antibot, DNSBL, security rules (cached)
- **Security rules** — Cloudflare-style conditions (per-app or global); regex validated server-side
- **Antibot JS challenge**, **DNSBL** (IPv4 + best-effort IPv6), **bad-behavior auto-ban** (CrowdSec)
- **WWW redirect**, custom request/response headers, WebSocket sticky cookie
- **Allow / Deny** IP groups (deny enforced at the edge + CrowdSec decisions), traffic sparklines, decisions (**Sblocca** / **Sblocca tutto**), audit filters, certificates UI
- **Bulk actions** on selected applications; import reports skipped apps
- **RBAC** — local admin; OIDC users default to **viewer** unless listed in `GATE_ADMIN_USERS`
- **i18n** EN/IT, panel themes, custom error pages

```text
Internet  →  Traefik :80 / :443
               │  middleware order (outermost first):
               ├─ secure-headers → gate-errors   (cover blocked responses too)
               ├─ CrowdSec ban → rate-limit      (cheapest rejections first)
               ├─ IP allowlist → basic / SSO auth
               ├─ gate-check (deny / geo / antibot / DNSBL / rules)
               ├─ ModSecurity CRS sidecar (WAF, most expensive, last)
               └─ your upstreams

Admin UI  →  https://<host>:9444   (gate-ui → gate-api → Postgres)
```

---

## Requirements

- Docker Engine + Compose v2 (Docker Desktop on Windows)
- Free ports: `80`, `443`, and admin UI (default `9444`)
- For public TLS: DNS A/AAAA pointing at the host
- Optional: Authentik for SSO; MaxMind GeoLite2 for country blocking

---

## Quick start

### Windows (PowerShell)

```powershell
git clone https://github.com/slash3rmast3r/the-gate.git
cd the-gate
.\scripts\bootstrap.ps1
```

Open **https://localhost:9444** (self-signed cert — accept the warning).  
Login credentials are in `.env` (`GATE_ADMIN_USER` / `GATE_ADMIN_PASSWORD`).

### Linux

```bash
git clone https://github.com/slash3rmast3r/the-gate.git
cd the-gate
chmod +x scripts/*.sh
./scripts/bootstrap.sh
```

Open **https://\<host\>:9444**. Credentials in `.env`.

### Manual (any OS)

```bash
cp .env.example .env   # PowerShell: Copy-Item .env.example .env
# Edit secrets: GATE_ADMIN_PASSWORD, GATE_SESSION_SECRET, BOUNCER_KEY_TRAEFIK, POSTGRES_PASSWORD, ACME_EMAIL
docker compose up -d --build
```

Bootstrap creates `.env` (if missing), builds and starts the stack. The OWASP CRS
is no longer downloaded: it ships inside the `owasp/modsecurity-crs` sidecars.

**Smoke test:** Applications → Add → host with DNS/hosts entry → upstream `http://waf-sink` → `curl -vk https://<host>/`.

---

## Stack services

| Service | Role |
|---------|------|
| `traefik` | Edge proxy, ACME, plugins |
| `crowdsec` | Ban decisions + AppSec |
| `gate-api` | Control plane API + Traefik sync |
| `gate-ui` | Admin HTTPS UI |
| `postgres` | Control-plane DB |
| `gate-errors` | Custom error pages |
| `waf-crs` | ModSecurity + CRS, blocking, request bodies inspected |
| `waf-light` | Same rules, blocking, request bodies not parsed |
| `waf-audit` | Same rules in DetectionOnly: logs, never blocks |
| `waf-sink` | Fixed 200 the sidecars proxy a cleared request to |

Useful commands:

```bash
docker compose ps
docker compose logs -f gate-api traefik crowdsec
docker compose up -d --build
docker compose down
```

---

## Configuration (`.env`)

Copy from [`.env.example`](./.env.example). Never commit a real `.env`.

| Variable | Purpose |
|----------|---------|
| `GATE_PORT` | Admin UI HTTPS port (default `9444`) |
| `GATE_ADMIN_USER` / `GATE_ADMIN_PASSWORD` | Local login (password re-synced from env on API start) |
| `GATE_ADMIN_USERS` | Comma list of admin usernames/emails (OIDC); others get **viewer** |
| `GATE_SESSION_SECRET` | Session cookie secret (`Secure` + `SameSite=Strict`) |
| `GATE_TRUSTED_PROXIES` | CIDRs/IPs allowed to set forwarded client-IP headers (default: compose network). **Widening this lets those sources declare any client IP.** |
| `GATE_REAL_IP_HEADER` | Vendor header with the real client IP (e.g. `Cf-Connecting-Ip`), honoured **only** from `GATE_TRUSTED_PROXIES`. Empty = off |
| `GATE_AUTH_MODE` | `local` \| `oidc` \| `both` |
| `GATE_OIDC_*` | Authentik/OIDC for admin UI |
| `AUTHENTIK_FORWARD_URL` | Outpost URL for app SSO |
| `BOUNCER_KEY_TRAEFIK` | CrowdSec ↔ Traefik bouncer key (read decisions) |
| `BOUNCER_KEY_API` / `CROWDSEC_LAPI_KEY` | Optional dedicated read key (falls back to bouncer key) |
| `GATE_CROWDSEC_CREDENTIALS` | Path to CrowdSec `local_api_credentials.yaml` (machine JWT for **Sblocca** / write) |
| `POSTGRES_PASSWORD` | Database password |
| `ACME_EMAIL` | Let’s Encrypt contact |
| `GATE_AUTO_UPDATE_PROTECTIONS` | Periodic WAF self-test (the Hub is refreshed by `scripts/update-hub.*`) |
| `GATE_WAF_SIDECARS` | `name=url` pairs for the ModSecurity profiles probed by the self-test |
| `GATE_AUTO_UPDATE_HOURS` | WAF self-test interval (hours) |
| `GATE_GEOIP_DB` | Path to GeoLite2 Country DB inside API container |
| `SUBNET_PREFIX` / `TZ` | Docker network prefix / timezone |

---

## Backups

There are **two** backup paths:

### 1) UI — control-plane ZIP (download)

**Settings → Backup now** calls `POST /api/backup` and downloads  
`the-gate-backup-YYYYMMDD-HHMMSS.zip` to your browser.

Contents: applications, settings (redacted), IP groups, recent audit, Traefik dynamic YAML.  
`middlewares.yml` is deliberately excluded — it carries the CrowdSec bouncer key
in clear text and is regenerated from `.env` on every boot.  
Good for config export; **not** a full disaster-recovery image.

### 2) Script — full host backup (recommended for DR)

```bash
./scripts/backup.sh
# optional custom dir:
./scripts/backup.sh ./backups/my-snapshot
```

Default output: **`./backups/gate-<timestamp>/`** (gitignored), including:

| Path | Content |
|------|---------|
| `gate.sql` | Postgres dump |
| `traefik-dynamic/` | Generated Traefik app YAML |
| `traefik-letsencrypt/` | ACME / certs storage |
| `crowdsec/` | CrowdSec data/config |
| `env.snapshot` | Copy of `.env` (sensitive!) |

On Windows PowerShell without bash:

```powershell
docker compose exec -T postgres pg_dump -U gate gate > backup.sql
```

Keep `./backups/` off public shares and out of git.

---

## Keeping The Gate updated

Updates are **layered**. Do not use `:latest` on Traefik/CrowdSec/Postgres in production.

| Layer | What | How |
|-------|------|-----|
| **A — Intelligence** | OWASP CRS | Bump the `owasp/modsecurity-crs` tag in compose (Renovate groups the three sidecars) |
| **A — Intelligence** | CrowdSec Hub | [`scripts/update-hub.sh`](./scripts/update-hub.sh), scheduled daily by bootstrap |
| **B — Images** | Traefik, CrowdSec, Postgres, nginx | Pin bump in `docker-compose.yml` + `pull` / `up -d` |
| **C — Plugins** | CrowdSec bouncer + ModSecurity forwarder | Versions in `traefik/traefik.yml` |
| **D — Product** | gate-api / gate-ui | `git pull` + `compose build` or GHCR tags |

#### CrowdSec Hub updates

The Hub carries the AppSec **virtual-patching rules**, so it has to keep moving
after install — it is the CrowdSec counterpart of the CRS feed. There are three
ways to refresh it, in order of preference:

**1. `scripts/update-hub.sh` (recommended).** No Docker socket, works for
compose, a standalone container, or CrowdSec installed on the host:

```bash
./scripts/update-hub.sh              # update + reload
./scripts/update-hub.sh --dry-run    # show what it would do

# Windows
.\scripts\update-hub.ps1
```

`bootstrap.sh` / `bootstrap.ps1` run it once at the end of a fresh install and
register a **daily job** (systemd timer, else cron; Scheduled Task on Windows).
Set `GATE_SKIP_HUB_SCHEDULE=1` to opt out, or manage it later with:

```bash
sudo ./scripts/update-hub.sh --install-schedule
sudo ./scripts/update-hub.sh --uninstall-schedule
```

**2. Restarting CrowdSec.** Because this stack mounts both the hub index and the
data directory as volumes, the official entrypoint runs its own
`hub update` + `hub upgrade` on every start, so `docker compose restart crowdsec`
already refreshes the Hub. The script does it explicitly so the outcome is
visible in the log and does not depend on the entrypoint's 24h index heuristic.

**There is no UI button for this.** Refreshing the Hub means running `cscli` in
the CrowdSec container, which from gate-api would need the Docker socket, i.e.
host root for the control plane. Until 0.6.5 an opt-in override provided that
for a Settings button; 0.6.6 removed the button, the override and the root
image stage, since options 1 and 2 cover the need without it. WAF updates never
needed it: they are an image tag bump.

> **Note:** `cscli hub upgrade` does not load the new items into the running
> engine: CrowdSec has to restart. The script does that for you unless you pass
> `--no-reload`.
>
> `GATE_AUTO_UPDATE_PROTECTIONS=true` runs the **WAF self-test** on each cycle
> and notifies on failure. It does not touch the Hub (use the script) and the
> CRS itself is no longer downloaded on a timer.

### “Break-free” upgrade guidance

Components are **coupled**. Safe vs risky:

| Change | Usually safe | Needs care |
|--------|--------------|------------|
| WAF sidecar / Hub only | Yes — independent of Traefik image | Test WAF false positives |
| Postgres `16.x` patch | Yes within major 16 | Backup first |
| nginx patch (gate-errors) | Yes | Low risk |
| CrowdSec `v1.7.x` patch | Usually yes with same Traefik plugin | Smoke AppSec + decisions |
| Traefik `v3.8.x` patch | Usually yes with **same** plugin pins | Smoke HTTPS + middlewares |
| Traefik → next minor | — | Re-test both Yaegi plugins in an isolated stack first; see the 0.5.6 notes for the procedure |
| CrowdSec minor (`1.7` → `1.8`) | — | Check AppSec + bouncer plugin requirements (bot detection needs CrowdSec ≥1.8) |
| Traefik / CrowdSec **major** | — | Staging only; treat as a project upgrade |
| Plugin major (bouncer / ModSecurity) | — | Must match Traefik major; never bump alone blindly |

**Current pins (see compose / `traefik.yml`):**

- `traefik:v3.8.3` + plugins `crowdsec-bouncer-traefik-plugin` **v1.8.5** / `traefik-modsecurity-plugin` **v1.7.1** (forwards to the sidecars; holds no engine of its own)
- `crowdsecurity/crowdsec:v1.8.3` (paired with bouncer plugin 1.8.5, which is what the bot-detection path required)
- `postgres:16-alpine`; nginx `1.30.9-alpine` as the base of `the-gate-nginx:local` (built from [`nginx/Dockerfile`](./nginx/Dockerfile) so `gate-errors` and `waf-sink` get the busybox patches; patched through CVE-2026-141128 and related 1.30.9 CVEs; do not use 1.27.x)
- `owasp/modsecurity-crs:4.32.0-apache-alpine-202612290212` on all three WAF sidecars (engine + rule set; keep the tags identical)
- Go **1.26** builder + `golang.org/x/net` / `x/text` security bumps; `pgx/v5` remains on the patched 5.9.2 line (`govulncheck`: clean)
- Frontend **React 18**, **react-router-dom 7**, **Vite 8**, **TypeScript 7** (`npm audit`: 0 vulnerabilities)
- Product images report version **0.6.6** (`/api/version`, Dashboard)

**Practical cadence:** weekly intelligence (A); monthly image/plugin review (B+C); rebuild product when you change code (D).  
After any image bump: backup → deploy → check `docker compose ps`, admin login, Dashboard, one HTTPS app, WAF/rules, certificates page.

### What's new in 0.6.6 - the Hub button is gone, and so is the Docker socket path

**Removed**

- **The Settings "Update CrowdSec Hub" button**, its endpoint
  `POST /api/protections/update-crowdsec` (now `404`), the opt-in
  `docker-compose.hub-update.yml` override and the root `hub-update` stage of
  the gate-api Dockerfile, the only image that carried `docker-cli`. All of it
  existed to let the control plane run `docker exec` through the Docker socket,
  which is host root; on a default install the button could only fail.
- **The Hub step of the auto-update loop**, which needed the same socket. The
  loop now runs the WAF self-test only, so Settings labels it "WAF self-test"
  instead of "auto-update", and `GATE_AUTO_UPDATE_*` are documented as such.
- `hub_update_via_api` and `crowdsec_container` from `protections/status`, and
  `GATE_CROWDSEC_CONTAINER` from the gate-api environment (the host scripts
  still honour it).

The CrowdSec Hub is still kept current: `scripts/update-hub.sh` /
`update-hub.ps1` (daily job) and every CrowdSec restart. Settings says so.

**Checked for side effects**: Go build, vet and tests; frontend typecheck and
build; `docker compose config`; actionlint; the release workflow builds the
default (now only) `runtime` stage, so published images are unchanged in kind.
On the rebuilt stack: no `docker-cli` and no socket in gate-api, server as uid
10001, every dashboard and settings endpoint `200`, WAF self-test passing on
all three profiles, Unblock working on a test decision, the removed endpoint
`404`.
### What's new in 0.6.5 - Unblock could not log in to CrowdSec

**Fixes**

- **"Unblock" failed with `crowdsec machine credentials missing`.** The same
  fault as `acme.json` in 0.6.3, on a second file: CrowdSec writes
  `local_api_credentials.yaml` root-owned with mode `600`, so the unprivileged
  server could not read the machine login, and bouncer keys can only read
  decisions. The mount is read-only and the file belongs to CrowdSec, so the
  entrypoint now copies it to a private `600` file owned by the API user on the
  `/tmp` tmpfs and points `GATE_CROWDSEC_CREDENTIALS` at it. The password is
  stable across CrowdSec restarts; explicit `CROWDSEC_MACHINE_ID` /
  `CROWDSEC_MACHINE_PASSWORD` still take precedence. Verified by adding a test
  decision on `192.0.2.123` and removing it through the API.
- **Disabled buttons looked enabled.** There was no `:disabled` style, so the
  Hub button from 0.6.4 looked clickable and a click did nothing. Disabled
  buttons are now dimmed with a not-allowed cursor.

> Unblocking a **CAPI** (community blocklist) decision removes it locally, but
> CrowdSec brings it back on the next community pull while the IP is still on
> the list. To let an IP through permanently, allowlist it in CrowdSec.

### What's new in 0.6.4 - the Hub button no longer promises what it cannot do

**Fixes**

- **"Update CrowdSec Hub" always failed with `docker.sock not mounted`.** The
  button needs the opt-in `docker-compose.hub-update.yml` (Docker socket, i.e.
  host root), which the default stack deliberately leaves off, yet the UI
  offered it anyway. `/api/protections/status` now reports
  `hub_update_via_api`; when it is false the button is disabled and Settings
  explains how the Hub is actually refreshed. The endpoint answers `409` with
  the same explanation instead of a `500`.
- **The auto-update loop alerted on every cycle.** Without the socket it sent
  "The Gate auto-update failed" to every notification channel each day, for a
  configuration that is intentional. It now writes one `skipped:` audit line
  and notifies nobody. Real failures with the socket mounted still alert.
- **`update-hub.ps1 -InstallSchedule` never installed anything.** The random
  delay was assigned as a TimeSpan, which serialises as `02:00:00` instead of
  `PT2H`; Task Scheduler rejected the XML and the script reported success
  regardless. It now passes the delay to the cmdlet, stops on error, and
  checks the task exists before saying so. It does **not** need an elevated
  shell: it registers a task for the current user.
- **The scheduled job would not start on battery.** On a laptop host the task
  stayed `Queued`; it is now allowed on battery (it runs for seconds).
- **Scheduled runs left no trace.** The script now appends to
  `logs/update-hub.log` (gitignored), including the output of `cscli`.

Verified by running the registered task from Task Scheduler: index refreshed,
items upgraded, CrowdSec restarted and healthy, the Traefik bouncer still
validated.

### What's new in 0.6.3 - the dashboard could not read the certificate store

**Fixes**

- **`open /letsencrypt/acme.json: permission denied`.** Traefik creates
  `acme.json` root-owned with mode `600`. gate-api used to run as root, so it
  could read it; since the server drops to uid 10001 it could not, and the
  entrypoint deliberately left the file alone on the grounds that the API "only
  needs to read it" — which, for a `600` file owned by someone else, is exactly
  what it cannot do. Force-renew writes to it as well.

  The entrypoint now hands that single file to uid 10001 and pins it to `600`.
  That is safe for Traefik: it runs as root with the default capabilities, so
  ownership does not stop it, both processes rewrite the file in place (which
  keeps the owner), and `600` is the mode Traefik requires anyway. Verified by
  restarting Traefik afterwards: the ACME provider starts cleanly and the file
  keeps its owner.

- **One failing source blanked the whole dashboard.** It loaded six
  independent endpoints with `Promise.all`, so the unreadable certificate store
  made the API look down and the version unknown while both were answering.
  It now uses `Promise.allSettled`: each card shows what it received, and the
  banner names which source failed.

This was not introduced by the recent releases, but it should have been caught
by them: their smoke tests checked that the UI answered 200, which the static
shell always does, rather than calling the endpoints the dashboard depends on
with an authenticated session.

### What's new in 0.6.2 - the demo upstream is gone

- **`traefik/whoami` removed from compose.** It was pinned to `v1.10`, which
  Trivy reports with **30 HIGH/CRITICAL** findings — Go stdlib, `x/net` and
  `grpc`, because upstream builds the image with an old toolchain. It was never
  in the data path; it existed so that a first-time operator had something to
  point an Application at. Running it permanently on an edge host was a poor
  trade for that.

  The smoke test now targets **`waf-sink`**, which is already in the stack,
  patched, and answers 200 to any path — exactly what proving a route needs.
  `bootstrap.sh` / `bootstrap.ps1` say so too.

  *Correction to the 0.6.1 notes:* they listed this image as `v1.12.0` with 22
  findings. That was the tag used in an isolated test stack, not the one compose
  pinned. The shipped pin was `v1.10`, and the count was 30.

- **The service table was out of date.** It still described the pre-0.6.0
  stack; the four WAF containers are now listed.

### What's new in 0.6.1 - patched nginx base, and an ACME default that lied

**Security**

- **The two static responders ran an unpatched nginx.** `gate-errors` and the
  new `waf-sink` pulled `nginx:1.30.9-alpine` directly, which Trivy reports with
  9 HIGH findings: three busybox CVEs (CVE-2026-124747, CVE-2026-140044,
  CVE-2026-38754, fixed in `1.37.0-r35`) counted once each across `busybox`,
  `busybox-binsh` and `ssl_client`. nginx itself is on the patched 1.30.9 line;
  what trailed was the Alpine package set of the last upstream rebuild
  (2026-12-14), and there is no newer nginx alpine tag to move to.

  Both now build from `nginx/Dockerfile`, which does `apk upgrade --no-cache` —
  the same thing `frontend/Dockerfile` and `backend/Dockerfile` already did,
  and which is why `the-gate-ui` measured 0 while its own base measured 9.
  Re-measured after the change: **9 HIGH to 0**, busybox at `1.37.0-r35`.

- **`ACME_EMAIL=admin@example.com` could never work.** Let's Encrypt rejects
  that domain at account creation with *"contact email has forbidden domain"*,
  so a deployment left on the default got no certificate and was told only in
  `traefik.log`. It reads as "TLS is broken", not "set your email". The
  placeholder in `.env.example` now follows the file's own `CHANGE_ME`
  convention, and the compose fallback is `ACME_EMAIL-is-not-set@invalid`:
  an unset variable should look unset rather than plausible.

**Post-quantum TLS: deliberately unchanged**

Traefik logs a warning that the default TLS options "can use a key exchange
that is not post-quantum". It is tempting to silence it by setting
`curvePreferences`. **Do not.** Setting that option *replaces* the Go defaults,
which already include the hybrid exchanges. Measured on this edge:

```
Negotiated TLS1.3 group: X25519MLKEM768
```

Post-quantum is already in use for clients that support it. The warning only
reports that classical exchanges remain possible as well, and removing that
would lock out every client without ML-KEM. Going post-quantum *only* requires
`minVersion: VersionTLS13` plus a PQ-only curve list, which is a compatibility
decision, not a hardening default. A future pass that "fixes" this warning with
a partial curve list would silently turn post-quantum off.

**Upstream images, measured and declared**

Not fixable from this repo; listed so the numbers are not mistaken for ours:

| Image | HIGH/CRITICAL | Why |
|---|---|---|
| `crowdsecurity/crowdsec:v1.8.3` | 69 | 45 in the Go stdlib: built with an older toolchain. The CrowdSec *source* is clean on OSV — the gap is the build, not the code |
| `postgres:16-alpine` | 33 | `gosu`, a dated Go binary |
| `owasp/modsecurity-crs:4.32.0-apache-alpine-202612290212` | 2 | `sqlite-libs`; no newer CRS image build yet |
| `traefik:v3.8.3` | 3 | one busybox CVE; Traefik itself runs as a static binary |
| `traefik/whoami:v1.10` | 30 | demo upstream only; removed from compose in 0.6.2 |

`govulncheck`, `npm audit` and OSV on Traefik 3.8.3 / CrowdSec 1.8.3 are all
clean, which is precisely why these had to be measured separately: a clean
source scan says nothing about the packages in the image around it.

### What's new in 0.6.0 - the WAF engine moves out of Traefik

**Security**

- **The Coraza plugin was current and three years stale at the same time.**
  `jcchavezs/coraza-http-wasm-traefik v0.3.0` was the latest upstream release,
  so every pin check called it up to date. It is a wrapper: the `.wasm` it
  loads is built in a different repository whose last commit is October 2024,
  and it embeds `corazawaf/coraza/v3 v3.2.1`. OSV reports **12 advisories on
  that version, 2 of them HIGH**, fixed in 3.3.3 / 3.8.x — mostly ways to slip
  a payload past body inspection. None of them were reachable from here: the
  upstream no longer publishes, and its README now recommends the commercial
  native integration instead.

  Comparing a pin against `releases/latest` cannot see this. The question to
  ask a plugin is not "is this the newest tag" but "what library is actually
  inside it, and who still maintains that".

- **The WAF is now a sidecar.** The Traefik plugin
  (`madebymode/traefik-modsecurity-plugin v1.7.1`) only mirrors each request to
  `owasp/modsecurity-crs` containers and relays the verdict. The engine and the
  rule set live in an image built by the CRS project, so patching either is a
  tag bump that Renovate proposes and CI tests, instead of a WASM module nobody
  rebuilds.

  Three profiles, three sidecars — with ModSecurity the engine mode is
  process-wide, so it cannot vary per middleware the way Coraza directives
  could. `waf-crs` blocks with body inspection, `waf-light` blocks without it,
  `waf-audit` runs DetectionOnly. Cost is roughly 50 MiB each. Traefik waits
  for all three to report healthy before it serves, and the plugin answers 502
  if one dies later: a WAF outage is a refusal, never a silent pass-through.

- **The CRS downloader is gone, and with it a whole failure mode.** There is no
  `crs-version.txt`, no `fetch-crs` script, no unpacking of a remote tarball
  into a bind mount by the process that terminates TLS, and no second source of
  truth to drift from the first. The `untarGz` path that CodeQL flagged for zip
  slip went with it.

- **"Update CRS" became "Test the WAF".** The old button reported a version
  string and asked to be believed — which is precisely how the 0.5.9 downgrade
  stayed invisible for a day. The new one probes every profile with a request
  the Core Rule Set must reject and reports what each one actually did:

  ```
  crs: clean request allowed, SQL injection blocked with 403
  light: SQL injection was NOT blocked (HTTP 200) — this profile is not protecting anything
  audit: detection only: attack passed through with HTTP 200, as configured
  ```

  The same check runs on the auto-update cycle and notifies on failure, so a
  WAF that quietly stops inspecting now raises an alarm instead of looking
  healthy.

**Known, not hidden**

- `owasp/modsecurity-crs:4.32.0-apache-alpine-202612290212` carries **2 HIGH**
  CVEs in `sqlite-libs` (CVE-2026-154739 / -154740, fixed in Alpine
  `3.54.1-r2`, which is newer than this image build). Rebuilding the image
  locally to `apk upgrade` it would put the WAF engine back under this repo's
  maintenance, which is the arrangement 0.6.0 exists to end. Renovate watches
  the dated tags; the fix arrives with the next CRS image build.
- `traefik/whoami`, the demo upstream shipped in compose, carries a large
  number of HIGH CVEs (Go stdlib, `x/net`, `grpc`) because upstream builds it
  with an old toolchain. It is a sample target, not part of the data path, but
  it is worth deleting from `docker-compose.yml` on any real deployment — which
  0.6.2 does. The WAF sink deliberately uses `nginx` instead for that reason.

**Upgrading**

`docker compose up -d` pulls four new containers. `GATE_CORAZA_DIR` is no
longer read; `GATE_WAF_SIDECARS` replaces it and has a working default. The
`POST /api/protections/update-crs` endpoint is replaced by
`POST /api/protections/waf-selftest`. Delete the `coraza/` directory after
upgrading — nothing reads it any more.

**Why not the native Coraza integration:** it exists, but only in Traefik Hub
API Gateway. It needs a paid licence, the gateway must reach `api.traefik.io`
to validate its token, and gateways stop when the licence lapses. For software
that is published for other people to self-host, that would push a commercial
dependency onto every deployment.

### What's new in 0.5.9 - the CRS pin is finally the single source

**Security**

- **The auto-updater was downgrading the rule set.** `crs-version.txt` is
  described as the single source for the CRS pin, but nothing mounted it into
  `gate-api`. With `GATE_CORAZA_DIR=/coraza` the lookup tried `/crs-version.txt`
  and three other paths, found none, and fell back to a hardcoded constant. So
  every auto-update cycle reinstalled that constant over whatever was on disk.

  The constant still said `v4.25.3`, so within hours of the 0.5.7 bump the WAF
  was back on 4.25.3 — reopening the four rule-bypass advisories that 0.5.7 had
  closed. The audit trail recorded it plainly twice a day; nobody was reading it:

  ```
  2026-12-31 09:27 | coraza | OWASP CRS v4.25.3 installed (48 rule files)
  2026-12-31 16:46 | coraza | OWASP CRS v4.25.3 installed (48 rule files)
  ```

  Three changes, because one was not enough:
  - the pin is now mounted read-only at `/crs-version.txt`, and the lookup also
    checks inside `GATE_CORAZA_DIR`;
  - the fallback constant is `v4.32.0`, with a test that fails the build when it
    and `crs-version.txt` disagree;
  - the audit message now names where the version came from, so
    `version from built-in fallback` is visible instead of silent.

A bump in the repo means nothing until the component that acts on it can read
it. Verifying that the WAF loaded 4.32.0 right after deploying was not enough:
the regression needed one update cycle to appear.

### What's new in 0.5.8 - patched base images

**Security**

- **`apk upgrade` before `apk add` in both Dockerfiles.** A base image ships the
  package versions that existed when upstream last rebuilt it, which is not the
  same as the current state of the branch. Scanning the running images showed
  the gap:

  | Image | HIGH before | after |
  |---|---|---|
  | `the-gate-api` (alpine 3.23.8) | 13 | **0** |
  | `the-gate-ui` (nginx 1.30.9-alpine) | 9 | **0** |

  The API image carried OpenSSL (`libcrypto3`/`libssl3`) two patch levels
  behind, now `3.5.10-r0`, plus busybox at `1.37.0-r34`. Nothing was wrong with
  the pins: `nginx` is on the patched 1.30.9 line and Postgres on 16.16. The
  drift was in the packages *around* them.

Verified independently in the same scan: the Traefik and `gate-api` binaries
report **zero** vulnerabilities, which confirms the 0.5.6 upgrade from the
outside.

Checks worth repeating, since no tool covers them all: `govulncheck` sees only
gate-api's Go code, `npm audit` only the UI dependencies, OSV the image
components, and a container scanner the OS packages. A clean result from one
says nothing about the others.

### What's new in 0.5.7 - WAF rules, CrowdSec 1.8, alias headers

**Security**

- **OWASP CRS `v4.25.3` → `v4.32.0`.** Not the false-positive soak it was
  deferred for: 4.32.0 carries four advisories where padding pushes a rule past
  the PCRE match limit, so the rule stops matching and the request goes through
  — a WAF bypass, not a performance issue.

  | Advisory | Rules |
  |---|---|
  | GHSA-xf3w-pvhr-9rj8 | Unix/Windows command prefixes (932125, 932220, 932230-932239, 932250, 932260, 932340-932380) |
  | GHSA-4j35-h5q6-mfc4 | SQLi start-of-rule quantifiers (942330, 942360-942362) |
  | GHSA-c45g-2f24-mj29 | HTML tag prefix (941160) |
  | GHSA-xx7v-85hc-25x7 | Template tag (934200) |

- **`aliasHeadersStrategy: delete` on both entrypoints.** Traefik 3.8 started
  warning that a header aliasing one it manages (`X_Forwarded_For` for
  `X-Forwarded-For`) is forwarded untouched under the default `keep`. Backends
  that derive variable names from header names — CGI, WSGI, PHP, nginx, which is
  what The Gate fronts — read the alias as the real header, letting a client
  spoof what the edge decided. This closes the GHSA-x677 / GHSA-rf44 class at
  the entrypoint instead of relying on each backend.

- **CrowdSec `v1.7.8` → `v1.8.3`**, now that the bouncer plugin is on 1.8.5.
  The two were coupled: the bot-detection path needs both.

### What's new in 0.5.6 - Traefik off a dead-end branch

**Security**

- **Traefik `v3.3.7` → `v3.8.3`.** The 3.3 line receives no security fixes: none
  of the advisories below were backported below 3.6.x, so the pin was a dead
  end rather than a conservative choice. The ones that applied to this stack hit
  the middlewares The Gate is built on:

  | Advisory | Severity | Affects | Fixed in |
  |---|---|---|---|
  | GHSA-5m6w-wvh7-57vm | High | Pre-auth decision bypass via forwarded alias spoofing (`forwardAuth` = `gate-check`) | 3.6.14 |
  | GHSA-6384-m2mw-rf54 | High | Spoofed `X-Forwarded-Prefix` bypasses auth even with `trustForwardHeader=false` | 3.6.14 |
  | GHSA-x677-9fxg-v5c5 | High | Identity spoofing via underscore header-field variants | 3.6.22 |
  | GHSA-hrpp-p4fc-wwf8 | High | ForwardAuth connection reuse enables cross-client impersonation | 3.7.16 |
  | GHSA-4hjq-9h5c-252j | High | HTTP/2 frames panic the server (edge DoS) | 3.6.10 |
  | GHSA-p6hg-qh38-555r | Moderate | `errors` middleware forwards `Authorization`/`Cookie` to `gate-errors` | 3.6.15 |
  | GHSA-fw45-f5q2-2p4x | Moderate | Unbounded read of the auth server response (OOM via `gate-check`) | 3.6.9 |
  | GHSA-qr99-7898-vr7c | Moderate | BasicAuth identity spoofing via non-canonical header fields | 3.6.x |

  The first two matter most: 0.5.5 hardened client-IP handling *inside*
  `gate-check`, but those bypass the decision upstream, so the hardened check
  could be skipped entirely.

  Not applicable here: the `ReplacePathRegex` traversal (Critical) and the
  `StripPrefix` bypasses — The Gate generates neither middleware — and the HTTP/3
  issues, since no HTTP/3 entrypoint is configured.

- **CrowdSec bouncer plugin `v1.4.4` → `v1.8.5`**, bumped together with Traefik.
  Also fixes the plugin forwarding a truncated request body after an AppSec read.

The upgrade was blocked on a reported Yaegi crash (split stack / fault) on
v3.7.20 / v3.8.0. It does not reproduce on v3.8.3 with plugin v1.8.5, verified
in an isolated stack before changing the pin: both plugins load, a clean request
returns 200, SQLi and path traversal are blocked by CRS, and the bouncer
registers against a v1.7.8 LAPI. Repeat that check before the next minor.

**Maintenance**

- CI now lints the scripts and itself: ShellCheck and `bash -n` over every
  `.sh`, a PowerShell parse of every `.ps1`, a guard that keeps `.ps1` files
  ASCII (non-ASCII silently breaks parsing under Windows PowerShell 5.1), and
  actionlint over the workflows.
- `smoke` reuses the images `docker-build` already put in the layer cache
  instead of compiling both a second time.
- `release.yml` strips the `v` from the tag before passing `GATE_VERSION`, so a
  released image no longer reports a version no source file agrees with, and
  fails early when the tag, `version.go` and `package.json` disagree.
- Renovate's custom managers were inert: `fileMatch` has been removed from the
  schema in favour of `managerFilePatterns`, so the Traefik plugin and CRS pins
  were never being checked. Fixed — which is how the pins above drifted unseen.
- `GATE_DB_URL` documented in `.env.example`.

### What's new in 0.5.5 - security and reliability pass

**Breaking / action required**

- **Trusted proxies are now explicit.** `gate-check` no longer sets
  `trustForwardHeader`, and the API only believes forwarded client-IP headers
  from `GATE_TRUSTED_PROXIES` (defaults to the compose network). Previously a
  client could send `X-Real-Ip` and bypass deny groups, geo-blocking, DNSBL and
  ip-scoped rules. Behind a CDN, set `GATE_TRUSTED_PROXIES` **and**
  `GATE_REAL_IP_HEADER` (e.g. `Cf-Connecting-Ip`).
- **Admin-UI certificate is generated on first start** into
  `./data/gate-ui/certs` instead of being baked into the image, so deployments
  no longer share the private key published with the GHCR tag. The browser will
  warn once more about a new self-signed cert.
- **`gate-api` runs unprivileged and without `docker-cli`.** The CrowdSec Hub
  button now requires the `hub-update` image target, which
  `docker-compose.hub-update.yml` selects automatically.
- **Error pages: 401 is no longer intercepted**, otherwise the basic-auth
  browser prompt would be replaced by an HTML page. 403 and 429 now *are*
  covered (they were not before).
- Backups no longer contain `middlewares.yml` (it held the CrowdSec bouncer key
  in clear text and is rebuilt from `.env` on every boot).

**Fixes**

- Middleware order reworked: `secure-headers` and `gate-errors` are outermost,
  CrowdSec and rate limiting run before the control-plane forwardAuth, and the
  WAF runs last. Blocked responses now carry security headers and branded error
  pages, and banned IPs no longer cost a round-trip into `gate-api`.
- Geo-blocking opened (and never closed) the MaxMind database on every request —
  a file-descriptor leak. The resolver is now opened once.
- Security-rule hit counters are buffered and flushed every 15s instead of one
  `UPDATE` per matched request; regexes are compiled once and cached.
- DNSBL verdicts are cached (5–10 min) instead of one DNS lookup, plus a
  settings read, per request.
- `PUT /api/ip-groups/:id` withdrew the group's CrowdSec bans *before*
  validating the payload, leaving IPs unblocked when the request was rejected.
- Import and update now run the same validation as create (upstream scheme,
  enums, path prefix); deleting an application also deletes its security rules.
- `POST /api/backup` builds the archive before sending headers, so a failure
  returns a JSON error instead of a truncated ZIP under HTTP 200.
- HTTP server timeouts (`ReadHeaderTimeout`) and graceful shutdown.
- Expired login lockouts are pruned; the lockout key is no longer spoofable.
- `bootstrap.sh` / `bootstrap.ps1` no longer reuse one password for both the
  admin UI and Postgres.

**Maintenance**

- New `scripts/update-hub.sh` / `.ps1` keep the CrowdSec Hub current without
  granting the control plane Docker-socket (host root) access. Bootstrap runs it
  once and schedules it daily; `GATE_SKIP_HUB_SCHEDULE=1` opts out.
- Frontend: `react-router-dom` 7 (fixes open-redirect, constructor-injection
  and ReDoS advisories), Vite 8, TypeScript 7 — `npm audit` reports 0
  vulnerabilities. A `package-lock.json` is now committed and CI uses `npm ci`.
- `npm run build` runs `tsc --noEmit` first, so type errors fail the build.
- CI adds `govulncheck`, `go test -race`, `npm audit` and a typecheck step.
- Admin UI serves CSP, `X-Frame-Options`, `Referrer-Policy` and related headers.
- Removed the superseded `/internal/{geo,rules,antibot,dnsbl}-check` endpoints
  and their middlewares; `gate-check` has covered all of them since 0.5.0.
- New tests cover client-IP resolution, deny-group matching, rule operators,
  antibot tokens, application validation and the middleware order.

### What’s new in 0.5.4

- nginx **1.30.9** (TLS 1.3 keepalive / request-body UAF and related CVEs)
- OWASP CRS **v4.25.3 LTS** (ReDoS, upload bypass, SQLi tautology backports)
- CrowdSec **v1.7.8** (AppSec chunked/HTTP-2 body inspection + LAPI gzip cap)
- gate-api builds on **Go 1.26**; Alpine runtime **3.23**; `x/net` / `x/text` govulncheck fixes
- Windows `fetch-crs.ps1` now reads `crs-version.txt` and copies `.data`/`.map` like the bash script
- Traefik **v3.7.23 / v3.8.3** + CrowdSec **1.8.x** + bouncer **v1.8.x** still deferred (Yaegi/plugin soak)

### What’s new in 0.5.3

- Cursor skill **`the-gate`**: coherence + runtime smoke, pin/CVE updates, improvements, README/semver lockstep; commit/push to GitHub **and** Gitea only after an operator summary confirmation
- OWASP CRS **v4.25.2 LTS** (path RCE / charset / multipart bypass fixes); fetch copies `.data`/`.map` too
- Coraza WASM: Traefik plugin `settings.mounts` for host CRS bind-mount
- Go dependency security bumps (`x/crypto`, `x/net`, `pgx`)
- Traefik **v3.7.20 / v3.8.0** + bouncer **v1.8.x** deferred (Yaegi crash); CVE risk lowered by no Compress middleware + file provider only

### What’s new in 0.5.2

- Dashboard recent-audit card: compact timestamps, table stays inside the card (no overflow)
- Traffic: **Live on/off** toggle (10s auto-refresh, preference kept in the browser)

### What’s new in 0.5.1

- Decisions: **Unblock all** (`DELETE /api/decisions?all=1`) with confirm; machine JWT already required for writes
- Agent routine: always refresh README for operator-visible changes, bump semver on ship, double coherence check (static + runtime)

### What’s new in 0.5.0

- Deny IP groups actually enforced (`/internal/check` + CrowdSec decisions)
- Single `gate-check` middleware (cached apps/rules) instead of four separate forwardAuth hops
- Dashboard home, audit filters/pagination, traffic series for sparklines
- Admin/viewer RBAC, persisted login lockouts, optional separate CrowdSec LAPI key
- CrowdSec **Sblocca** via machine credentials (`GATE_CROWDSEC_CREDENTIALS`), not bouncer key
- nginx **1.30.8** (NGINX2Root-patched), CI smoke + GitHub Release on `v*` tags

---

## CI / CD and Renovate

| Piece | Status | Path |
|-------|--------|------|
| **CI pipeline** | Present | [`.github/workflows/ci.yml`](./.github/workflows/ci.yml) — Gitleaks, Go vet/build/test, frontend build, Compose validate, Docker build, compose smoke |
| **Release** | Present | [`.github/workflows/release.yml`](./.github/workflows/release.yml) — tag `v*` → GHCR + GitHub Release notes |
| **Renovate** | Present | [`renovate.json`](./renovate.json) — Compose/Dockerfile, Go/npm, Actions, Traefik plugin pins, `crs-version.txt` |
| **Agent skill `the-gate`** | Local only | Cursor skill/rules under `.cursor/` (gitignored) — maintenance pass; not shipped on GitHub/Gitea |

Enable the **Renovate GitHub App** on the repository so dependency PRs are opened automatically. Majors for Docker/plugins require approval (no blind `:latest`).

In Cursor, invoke the skill when you want a full Gate health/update/security pass (`the-gate`, “aggiorna The Gate”, “CVE Gate”). The skill keeps this README aligned whenever operator-visible pins, features, or env vars change.

---

## Authentik SSO (two separate integrations)

The Gate supports Authentik in **two independent ways**. You can use one, both, or neither.

### A) Admin UI login (OIDC)

Protects **only** the Gate panel (`https://<host>:9444`).

1. In Authentik create an **OIDC / OAuth2** application.
2. Redirect URI: `https://<gate-host>:9444/api/auth/oidc/callback`
3. In `.env`:

```env
GATE_AUTH_MODE=both
GATE_OIDC_ISSUER=https://auth.example.com/application/o/the-gate/
GATE_OIDC_CLIENT_ID=...
GATE_OIDC_CLIENT_SECRET=...
GATE_OIDC_REDIRECT_URL=https://gate.example.com:9444/api/auth/oidc/callback
```

4. `docker compose up -d` and use **Sign in with Authentik / OIDC** on the login page.

`local` = password only · `oidc` = Authentik only · `both` = either.

### B) Per-application SSO (Traefik forward-auth) — already built-in

Protects **each selected Application** (public host → upstream), not the admin UI.

| Piece | Where |
|-------|--------|
| Outpost URL (global) | `.env` → `AUTHENTIK_FORWARD_URL` |
| SSO on/off per app | UI → Applications → **Access auth** → **Authentik SSO** |

Default:

```env
AUTHENTIK_FORWARD_URL=http://authentik-server:9000/outpost.goauthentik.io/auth/traefik
```

**Setup checklist**

1. Authentik (and its Traefik/Proxy **Outpost**) must be reachable from The Gate Docker network.
2. In Authentik: Application + Provider (forward-auth / proxy) for the **public hostnames** of your Gate apps (e.g. `app.example.com`).
3. Attach that Application to the Outpost; set access policies (groups) in Authentik.
4. In The Gate: edit the app → Access auth → **Authentik SSO** → Save (Traefik sync attaches `authentik-forward`).

Flow: browser → Traefik → Authentik outpost → if allowed → upstream.  
Headers such as `X-authentik-username` / `groups` / `email` are forwarded.

**Notes**

- Auth modes per app: `none` | `basic` | `authentik` (mutually exclusive on that app).
- One shared `AUTHENTIK_FORWARD_URL` for all apps; policies/domains live in Authentik.
- Admin OIDC and per-app forward-auth do **not** replace each other.

---

## Project layout

```text
docker-compose.yml            # full stack
backend/                      # gate-api (Go)
frontend/                     # gate-ui (React)
traefik/                      # static + dynamic (API-managed)
crowdsec/                     # acquis / AppSec wiring
errorpages/                   # custom error HTML
scripts/                      # bootstrap, backup, update-hub
.github/workflows/            # CI + release
renovate.json                 # dependency updates
```

---

## Operational notes

1. Without a full CRS fetch, WAF mode `full` is nearly empty — run bootstrap / `fetch-crs` / Settings update.
2. Do not publish Postgres or `gate-api` publicly; restrict admin UI (firewall/VPN).
3. Cloudflare orange-cloud can break HTTP-01 Let’s Encrypt — grey-cloud during issue or use DNS-01.
4. Host upstreams: `http://host.docker.internal:<port>` (configured on Traefik).
5. Geo-block needs GeoLite2 under `./data/geoip` (see `GATE_GEOIP_DB`).
6. After deploy with RBAC, **re-login** so sessions carry `role`. OIDC non-admins need `GATE_ADMIN_USERS` to write.
7. Prefer host logrotate for Traefik `access.log` / `traefik.log` (retention does not truncate live files).
8. Do not widen `GATE_TRUSTED_PROXIES` beyond real proxies: every source listed there can declare an arbitrary client IP and thereby bypass deny groups, geo-blocking, DNSBL and ip-scoped rules.
9. Custom error pages cover 403/404/429/5xx. 401 is intentionally left untouched so basic-auth prompts keep working.
8. Never commit secrets; see [`SECURITY.md`](./SECURITY.md).

---

## License & copyright

```text
The Gate
Copyright (c) 2026-2027 Carlo Savino
info@savinocarlo.it — www.savinocarlo.it
SPDX-License-Identifier: LicenseRef-TheGate-EULA
```

Released under the [The Gate End User License Agreement](./LICENSE). **This software is not open source.** It is free to download, install and use for personal, non-commercial purposes. Redistribution is allowed only free of charge and in unmodified form, keeping the copyright notice, the license text and the notices displayed by the software. Modification, derivative works and any commercial or for-profit use require the author's prior written permission (info@savinocarlo.it).
Third-party components keep their own licenses — [`NOTICE`](./NOTICE).

**Over The Cloud** — [https://overthecloud.it](https://overthecloud.it)
