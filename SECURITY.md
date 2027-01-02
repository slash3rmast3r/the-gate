# Security Policy

## Supported versions

The Gate is released under a proprietary End User License Agreement (free for personal, non-commercial use). Use the latest `main` / tagged `v*` release for production. Security fixes land on `main` first.

## Reporting a vulnerability

Please report security issues privately to **Over The Cloud**:

- Web: [https://overthecloud.it](https://overthecloud.it)
- Prefer coordinated disclosure; do not open a public GitHub issue for unpatched vulnerabilities.

Include: affected version/commit, reproduction steps, impact, and (if possible) a suggested fix.

## Operational hardening (operators)

1. Never commit a real `.env`. Use `.env.example` and generate strong secrets.
2. Do not expose Postgres or `gate-api` on the public Internet. Publish only the admin UI port (`GATE_PORT`, default `9444`) and Traefik `80`/`443` as needed.
3. Prefer VPN / allowlists for the admin UI in production.
4. Keep protections current: the OWASP CRS arrives with the `owasp/modsecurity-crs` image tag (bump it in compose), the CrowdSec Hub via `scripts/update-hub.*` (daily job registered by bootstrap) and every CrowdSec restart. Use **Test the WAF** in Settings to confirm each profile still blocks.
5. Never mount `docker.sock` into `gate-api` (or any container of the stack): it is host root, and nothing in The Gate needs it.
6. Rotate `BOUNCER_KEY_TRAEFIK` (and optional `BOUNCER_KEY_API` / `CROWDSEC_LAPI_KEY`), `GATE_SESSION_SECRET`, and DB/admin passwords if leaked. Prefer a dedicated LAPI key for `gate-api` instead of reusing the Traefik bouncer key.
7. Runtime Traefik files under `traefik/dynamic/app-*.yml` and rendered `middlewares.yml` may contain secrets — they are gitignored; do not publish them.
8. Admin session cookies use `Secure` + `SameSite=Strict`. CSRF for state-changing API calls relies on that cookie policy (no separate CSRF token).
9. Login lockouts persist in Postgres (`login_lockouts`); in-memory counters still reset on restart but active locks survive.
10. Deny IP groups are enforced in the unified Traefik `forwardAuth` (`/internal/check`), not via a Traefik native deny-list.
11. Configure Traefik/access log rotation on the host; retention prunes rotated files but does not truncate live `access.log` / `traefik.log`.

## Third-party components

Traefik, CrowdSec, ModSecurity, OWASP CRS, and plugins retain their own licenses and security processes — see [`NOTICE`](./NOTICE).
