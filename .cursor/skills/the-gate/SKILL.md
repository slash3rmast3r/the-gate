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
- [ ] 3. Pin/update scan + apply safe bumps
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

**Apply** patch/security bumps that do not break the stack. For minor/major of Traefik/CrowdSec/plugins: prefer apply if release notes look compatible; otherwise note as deferred with reason.  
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

## 6. Docs + version

If anything user/operator-visible shipped: update README (and SECURITY if needed).  
Bump semver together (patch for fixes/CVE/pins; minor for features) in API + UI package + Dockerfile + README.

## 7. Desktop sync

Mirror changed non-secret files to the Desktop `The Gate` tree.

## 8. Summary → confirm → commit + push

**Before** commit/push, show a short riepilogo:

```markdown
## The Gate — riepilogo
- Coerenza: …
- Runtime: …
- Aggiornamenti applicati: …
- CVE: … (fatti / deferred)
- Improvements: …
- Versione: x.y.z → …
- File toccati: …
Chiedo OK per commit + push su GitHub e Gitea.
```

Only after the user confirms:

```powershell
cd c:\the-gate
git add <files>   # no secrets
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
- Committing runtime `data/`, logs, or `.env`
