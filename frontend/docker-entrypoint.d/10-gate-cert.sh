#!/bin/sh
# Copyright (c) 2026-2027 Carlo Savino — info@savinocarlo.it — www.savinocarlo.it
# SPDX-License-Identifier: LicenseRef-TheGate-EULA
#
# Generate the admin-UI self-signed certificate at first start.
#
# It used to be baked into the image at build time, which meant every
# deployment pulling the same published tag from GHCR shared one private key.
# Generating it here gives each installation its own key, and mounting
# /etc/nginx/certs on a volume keeps it stable across restarts.
set -eu

CERT_DIR="${GATE_CERT_DIR:-/etc/nginx/certs}"
CERT="${CERT_DIR}/gate.crt"
KEY="${CERT_DIR}/gate.key"
CN="${GATE_CERT_CN:-the-gate}"

mkdir -p "$CERT_DIR"

if [ -s "$CERT" ] && [ -s "$KEY" ]; then
  echo "gate-ui: reusing existing certificate in ${CERT_DIR}"
else
  echo "gate-ui: generating self-signed certificate for CN=${CN}"
  openssl req -x509 -nodes -days 3650 -newkey rsa:2048 \
    -keyout "$KEY" -out "$CERT" \
    -subj "/CN=${CN}" \
    -addext "subjectAltName=DNS:${CN},DNS:localhost,IP:127.0.0.1" >/dev/null 2>&1
  chmod 600 "$KEY"
  chmod 644 "$CERT"
fi

# nginx workers run as the nginx user and must be able to read the key.
chown nginx:nginx "$CERT" "$KEY" 2>/dev/null || true
