---
name: the-gate
description: >-
  Full maintenance pass for The Gate (edge control plane: Traefik, CrowdSec,
  Coraza/CRS, gate-api, gate-ui, nginx, Postgres). Runs coherence checks,
  runtime smoke, dependency/pin updates, improvement scan, and live CVE review
  for stack components, then applies safe fixes. Use when the user says
  "the-gate", "check The Gate", "aggiorna The Gate", "CVE Gate", "manutenzione
  Gate", or asks to verify/update/harden the Gate project.
---

# The Gate — maintenance skill

Canonical git tree: `c:\the-gate`  
Desktop mirror: `C:\Users\info\Desktop\CURSOR PROJECTS\The Gate` (sync non-secrets per project rule)  
Remotes on `origin`: **GitHub** + **Gitea** (dual push URLs)

Follow project rules `release-docs-coherence.mdc` and `sync-desktop-copy.mdc`.  
**Exception for this skill:** do **not** commit/push until the user confirms the summary (step 8).

## Checklist

Copy and track:

```
Gate pass:
- [ ] 0. git fetch/pull (stash if dirty)
- [ ] 1. Coherence (Pass A)
- [ ] 2. Runtime smoke (Pass B)
- [ ] 3. Pin/update scan + apply safe bumps only (defer risky)
- [ ] 4. Improvements (implement clear P0/P1 or list P2+)
- [ ] 5. Live CVE check + remediate
- [ ] 6. README + semver if shipping
- [ ] 7. Desktop sync
- [ ] 8. Summary → wait for OK → commit + push both remotes
```

## 0. Git sync first

```powershell
cd c:\the-gate
git fetch origin
git status -sb
```

- If behind: `git pull --ff-only` (or stash → pull → stash pop if local WIP).
- Never `push --force` to master.
- Do not commit `.env`, keys, or `data/`.

## 1. Coherence (Pass A)

Verify and fix drift:

| Check | Where |
|-------|--------|
| Version lockstep | `backend/internal/api/version.go`, `frontend/package.json`, `backend/Dockerfile` `GATE_VERSION`, README version / What’s new |
| Env parity | code ↔ `.env.example` ↔ README env table |
| Compose pins | `docker-compose.yml`, `traefik/traefik.yml` plugins, `crs-version.txt` |
| Edge path | `gate-check` → `/internal/check`; deny groups enforced |
| CrowdSec writes | machine creds mount (`GATE_CROWDSEC_CREDENTIALS`), not bouncer-only for delete |

## 2. Runtime smoke (Pass B)

When Docker is up:

```powershell
docker compose -f c:\the-gate\docker-compose.yml ps
docker exec gate-api wget -qO- http://127.0.0.1:8080/api/health
docker exec gate-api wget -qO- http://127.0.0.1:8080/api/version
docker exec gate-ui nginx -v
docker exec gate-errors nginx -v
```

Also smoke the touched path (login via HTTPS UI if auth/decisions changed). Rebuild `gate-api`/`gate-ui` after code or pin changes.

## 3. Updates (apply safe ones)

Inventory and check current vs latest **stable/patched** tags (see [reference.md](reference.md)):

- Images: Traefik, CrowdSec, Postgres, nginx (gate-ui Dockerfile + gate-errors)
- Plugins in `traefik/traefik.yml`
- OWASP CRS via `crs-version.txt` (+ Go fallback / `fetch-crs`)
- Go toolchain in `go.mod` / Dockerfile; Node major used by CI/UI

**Apply** only patch/security bumps that do not break the stack after a local smoke. Prefer **mitigate + defer** over a risky upgrade.

### Risky updates — default to defer

Treat as **risky** (document in riepilogo, do **not** ship in the same pass unless the user explicitly asks):

- Traefik minor/major that needs Yaegi/WASM plugin retuning (known: `v3.7.20` / `v3.8.x` crash-loop with CrowdSec bouncer + Coraza)
- CrowdSec minor/major (esp. `1.6` → `1.8`) without AppSec + decisions retest
- Plugin major bumps (bouncer / Coraza) without matching Traefik proof
- CRS jumps with breaking setup (e.g. pipe-format `allowed_*`) or large FP risk (`v4.31+`) when LTS already covers the advisories
- Node/Vite/Go toolchain majors; npm majors beyond high/critical easy patches
- Any bump that fails Pass B (crash loop, middleware missing, WAF not loading) → **revert immediately**, note deferred with reason

Safe by default: nginx/Postgres patch tags within the pinned major, Go module security patches, CRS LTS security when fetch + smoke succeed.

After image bumps: `docker compose pull` / `up -d --build` as needed.

## 4. Improvements

Scan for concrete gaps (examples: unenforced UI features, hot-path cost, missing validation, ops UX).  
Implement clear **P0/P1** in the same pass when safe; list larger items in the summary without blocking the release.

## 5. Live CVE / security review

Search **current** advisories (WebSearch / vendor feeds), not memory:

- nginx (esp. HTTP/2 / NGINX2Root-class)
- Traefik, CrowdSec, Coraza, OWASP CRS
- Go / Alpine base images used in Dockerfiles
- Postgres 16 Alpine
- npm deps in `frontend/package.json` (high/critical only unless easy)

Remediate by bumping pins or config mitigations. Document operator-visible risk in README/SECURITY when relevant.

## 6. Docs + version (README always in scope)

Treat README alignment as **mandatory** when the pass changes anything operator-visible — not optional polish.

Update [`README.md`](README.md) when any of these apply:

- New/changed feature, UI control, API, or Traefik/CrowdSec/Coraza behavior
- Pin bumps (images, plugins, CRS) or CVE remediations operators must know
- New/renamed env vars or compose overlays
- Maintenance/process changes (this skill, CI, Renovate) worth documenting under CI/ops
- Keep **What you get**, env table, **Current pins**, and **What’s new** coherent with reality

Also update `SECURITY.md` when auth, secrets, or exposure model changes.  
Bump semver together (patch for fixes/CVE/pins/docs process; minor for features) in:

- `backend/internal/api/version.go`
- `frontend/package.json`
- `backend/Dockerfile` `ARG GATE_VERSION`
- README version line + What’s new

## 7. Desktop sync

Mirror changed **non-secret** project files to the Desktop `The Gate` tree. Never copy `.env`, `data/`, logs, plugin caches, or credentials into the mirror as “source”.

## 8. Summary → confirm → commit + push

**Before** commit/push, show a short riepilogo:

```markdown
## The Gate — riepilogo
- Coerenza: …
- Runtime: …
- Aggiornamenti applicati: …
- CVE: … (fatti / deferred — risky bumps left out)
- Improvements: …
- Versione: x.y.z → …
- File toccati: … (solo project files; nessun secret)
Chiedo OK per commit + push su GitHub e Gitea.
```

### Git hygiene — never stage or push

Before `git add` / commit / push, review `git status` and **refuse** anything sensitive or not required for the product. Prefer explicit paths over `git add -A` / `.`.

**Never commit (even if untracked or “useful locally”):**

| Kind | Examples |
|------|----------|
| Secrets / env | `.env`, `.env.*` (except committed `.env.example`), `*.pem` / `*.key` / `*.crt` / `*.p12`, `credentials.json`, `secrets/`, CrowdSec `local_api_credentials.yaml`, bouncer/API keys, JWT/session secrets |
| Runtime state | `data/` (Postgres, CrowdSec, Let’s Encrypt `acme.json`, Traefik plugin cache under `data/traefik/plugins`) |
| Logs / dumps | `logs/`, `*.log`, backups, `*.sql` / dumps |
| Generated edge | `traefik/dynamic/app-*.yml`, live `middlewares.yml` if it embeds real keys (keep templates / generators only) |
| Bulky CRS cache | full `coraza/rules/*` download except the few files tracked in `.gitignore` exceptions; `.data` / `.map` stay local via `fetch-crs` |
| Build / IDE junk | `node_modules/`, `dist/`, binaries, `.idea/`, local overrides with `docker.sock` (`docker-compose.override.yml`) |

If a needed change accidentally touches a secret file, **leave it unstaged**, warn in the riepilogo, and never push it. Do not “fix” by rewriting history on shared `master`.

Only after the user confirms:

```powershell
cd c:\the-gate
git add <explicit project files>   # never secrets / data / logs
git status   # re-check staged set
git commit -m @"
<imperative subject>

<why, 1-2 sentences>
"@
git push origin HEAD
```

`origin` already has **two push URLs** (GitHub + Gitea). In the reply state hash, subject, and that **both** remotes updated (or which failed).

## Out of scope

- Force-push, rewriting shared history
- Mounting `docker.sock` without user intent (hub-update overlay is opt-in)
- Committing runtime `data/`, logs, `.env`, credentials, plugin caches, or other non-essential local artifacts
- Shipping risky Traefik/CrowdSec/plugin/CRS majors that fail smoke or lack an explicit operator ask
