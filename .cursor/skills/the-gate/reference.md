# The Gate — pins & CVE sources

## Component inventory

| Component | Pin location | Typical check |
|-----------|--------------|---------------|
| Traefik | `docker-compose.yml` `traefik:v3.x` | Docker Hub / GitHub releases + security advisories |
| CrowdSec | `docker-compose.yml` `crowdsecurity/crowdsec:v…` | GitHub releases + CrowdSec security |
| Postgres | `postgres:16-alpine` | Docker Hub; stay on major 16 unless planned |
| nginx (errors + UI base) | `docker-compose.yml` + `frontend/Dockerfile` | Must be ≥ patched NGINX2Root line (historically ≥ 1.30.7 / 1.31.9) |
| CrowdSec bouncer plugin | `traefik/traefik.yml` | Match Traefik major |
| Coraza WASM plugin | `traefik/traefik.yml` | Match Traefik major |
| OWASP CRS | `crs-version.txt` | GitHub `coreruleset/coreruleset` tags |
| gate-api | Go in `backend/go.mod` + `backend/Dockerfile` | `govulncheck` if Go available; else rebuild + advisories |
| gate-ui | `frontend/package.json` + Node 22 in CI | `npm audit` high/critical |
| Alpine runtime | API final stage / nginx alpine | Base image CVEs via newer tags |

## Suggested live queries

Run WebSearch (or vendor pages) each pass — do not rely on cached CVE knowledge:

- `nginx security advisory` / `NGINX2Root` / current stable alpine tag
- `Traefik v3 security release`
- `CrowdSec security advisory` + AppSec collections
- `OWASP CRS latest release`
- `postgres 16 alpine docker CVE` when bumping
- Go advisories matching `go.mod` version

## Safe vs careful bumps

| Usually safe | Needs care |
|--------------|------------|
| nginx patch within patched branch | Traefik minor (re-check plugins) |
| Postgres 16.x patch | CrowdSec minor |
| CRS patch/minor within v4 | Plugin major |
| gate-api/ui code + patch semver | Traefik/CrowdSec major |

## Dual remotes

```
origin  (fetch) GitHub
origin  (push)  GitHub
origin  (push)  Gitea https://git.overthecloud.it/Karlo/the-gate.git
```

`git push origin HEAD` updates both.
