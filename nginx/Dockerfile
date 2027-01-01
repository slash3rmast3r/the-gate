# Shared, patched nginx base for the stack's two static responders:
# gate-errors (the branded error pages) and waf-sink (the fixed 200 the
# ModSecurity sidecars proxy a cleared request to).
#
# Both used the upstream nginx:1.30.9-alpine image directly, which Trivy
# reports with 9 HIGH findings — three busybox CVEs counted once each across
# busybox, busybox-binsh and ssl_client (CVE-2026-124747, CVE-2026-140044,
# CVE-2026-38754, fixed in 1.37.0-r35).
#
# nginx itself is already on the patched 1.30.9 line; what trails is the Alpine
# package set of the last upstream rebuild, dated 2026-12-14, which predates
# those fixes. There is no newer nginx alpine tag to move to, so the upgrade
# has to happen in a layer of ours — the same thing frontend/Dockerfile and
# backend/Dockerfile already do, for the same reason.
FROM nginx:1.30.9-alpine
# upgrade before any add: pulling packages first would pin them to the stale
# index from the base image.
RUN apk upgrade --no-cache
