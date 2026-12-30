FROM node:22-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
# npm ci: reproducible install from the lockfile, and it fails loudly when
# package.json and the lockfile drift apart.
RUN npm ci
COPY . .
RUN npm run build

# Patched through nginx 1.30.9 (NGINX2Root + CVE-2026-141128 TLS keepalive)
FROM nginx:1.30.9-alpine
# upgrade before add: nginx itself is on the patched 1.30.9 line, but the
# Alpine packages around it (busybox and friends) are those of the last
# upstream rebuild, which trailed the branch.
RUN apk upgrade --no-cache && apk add --no-cache openssl
COPY nginx.conf /etc/nginx/nginx.conf
COPY docker-entrypoint.d/10-gate-cert.sh /docker-entrypoint.d/10-gate-cert.sh
COPY --from=build /app/dist /usr/share/nginx/html
RUN chmod +x /docker-entrypoint.d/10-gate-cert.sh \
  && mkdir -p /etc/nginx/certs \
  && chown nginx:nginx /etc/nginx/certs
EXPOSE 8443
# Runs as root only long enough for the entrypoint to generate the per-deployment
# certificate; nginx drops to the nginx user for the worker processes.
