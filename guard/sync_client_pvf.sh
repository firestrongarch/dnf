#!/usr/bin/env bash
# After the server PVF changes, refresh the guard's client download copy,
# expected hash, and restart the guard service.
set -euo pipefail

SRC="${SRC:-/home/fy/ws/dnf-server/data/Script.pvf}"
GUARD_DIR="${GUARD_DIR:-/home/fy/ws/dnf-server/pvf-guard}"
DST="$GUARD_DIR/client/Script.pvf"

mkdir -p "$(dirname "$DST")"
cp -f "$SRC" "$DST.tmp"
mv -f "$DST.tmp" "$DST"
sha256sum "$DST" | awk '{print $1}' > "$GUARD_DIR/expected_sha256"
sudo systemctl restart dnf-pvf-guard
echo "client PVF synced: $(cat "$GUARD_DIR/expected_sha256")"
