FROM node:22-alpine AS build
WORKDIR /app
COPY package.json ./
RUN npm install
COPY . .
RUN npx vite build

# Patched through nginx 1.30.9 (NGINX2Root + CVE-2026-141128 TLS keepalive)
FROM nginx:1.30.9-alpine
RUN apk add --no-cache openssl \
  && openssl req -x509 -nodes -days 3650 -newkey rsa:2048 \
    -keyout /etc/nginx/gate.key -out /etc/nginx/gate.crt \
    -subj "/CN=the-gate" \
  && chown -R nginx:nginx /etc/nginx/gate.key /etc/nginx/gate.crt
COPY nginx.conf /etc/nginx/nginx.conf
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 8443
USER nginx
CMD ["nginx", "-g", "daemon off;"]