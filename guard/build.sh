#!/usr/bin/env bash
# Build the PVF guard server (Linux) and client (Windows).
# The client embeds the HMAC secret so it can sign requests.
set -euo pipefail
cd "$(dirname "$0")"

SECRET="${DNF_PVF_SECRET:-}"
if [ -z "$SECRET" ] && [ -f hmac_secret ]; then
  SECRET="$(tr -d '[:space:]' < hmac_secret)"
fi
if [ -z "$SECRET" ]; then
  echo "error: missing HMAC secret" >&2
  echo "  create hmac_secret first: openssl rand -hex 32 > hmac_secret" >&2
  echo "  or set DNF_PVF_SECRET" >&2
  exit 1
fi

mkdir -p bin

CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" \
  -o bin/dnf-pvf-guard ./server

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath \
  -ldflags "-s -w -X main.hmacSecretHex=${SECRET}" \
  -o bin/dnf-pvf-guard.exe ./client

echo "built:"
ls -lh bin/dnf-pvf-guard bin/dnf-pvf-guard.exe
