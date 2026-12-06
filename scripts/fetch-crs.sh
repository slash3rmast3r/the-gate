#!/usr/bin/env bash
# Download OWASP CRS into coraza/rules for Coraza WASM
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

if [[ -z "${CRS_VER:-}" && -f "$ROOT/crs-version.txt" ]]; then
  CRS_VER="$(tr -d '[:space:]' < "$ROOT/crs-version.txt")"
fi
CRS_VER="${CRS_VER:-v4.25.2}"
echo "Fetching OWASP CRS ${CRS_VER}..."

curl -fsSL "https://github.com/coreruleset/coreruleset/archive/refs/tags/${CRS_VER}.tar.gz" \
  | tar -xz -C "$TMP"

SRC="$(echo "$TMP"/coreruleset-* )"
DEST="$ROOT/coraza"

if [[ -f "$SRC/crs-setup.conf.example" ]]; then
  cp "$SRC/crs-setup.conf.example" "$DEST/crs-setup.conf"
fi

rm -rf "$DEST/rules"
mkdir -p "$DEST/rules"
# .conf rules + .data / .map / supporting lists referenced by SecRule
cp -a "$SRC/rules/"*.conf "$DEST/rules/" 2>/dev/null || true
cp -a "$SRC/rules/"*.data "$DEST/rules/" 2>/dev/null || true
cp -a "$SRC/rules/"*.map "$DEST/rules/" 2>/dev/null || true
# Some CRS releases nest data under rules/ subdirs — copy tree excluding tests
if [[ -d "$SRC/rules" ]]; then
  find "$SRC/rules" -type f \( -name '*.data' -o -name '*.map' -o -name '*.conf' \) \
    -exec cp -a {} "$DEST/rules/" \;
fi

echo "CRS installed under coraza/rules ($(ls "$DEST/rules" | wc -l) files)"
echo "Tip: start with DetectionOnly if you get too many 403:"
echo "  set SecRuleEngine DetectionOnly in traefik/dynamic/middlewares.yml.template for coraza-crs"