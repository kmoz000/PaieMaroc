#!/bin/bash
# Builds the binary of the native smoke: the same `-tags dev,e2e` build as
# make e2e (cheap, no `wails build`, no production bundle), with the frontend
# built into <out>/dist and served with -assetdir. The shared tree's
# frontend/dist, build/bin and wailsjs are never written.
#
#   e2e/native/build.sh <out-dir>   -> <out-dir>/RadexPaieRH-e2e, <out-dir>/dist
#
# Reuse: an existing <out-dir>/RadexPaieRH-e2e is kept unless NATIVE_REBUILD=1.
set -euo pipefail
OUT="${1:?usage: build.sh <out-dir>}"
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
BIN="$OUT/RadexPaieRH-e2e"
if [ -x "$BIN" ] && [ -f "$OUT/dist/index.html" ] && [ "${NATIVE_REBUILD:-}" != "1" ]; then
  echo "native: reusing $BIN"
  exit 0
fi
export GOCACHE="$OUT/gocache"
mkdir -p "$OUT"
echo "native: frontend (vite build into $OUT/dist)"
(cd "$ROOT/frontend" && npx vite build --logLevel warn --outDir "$OUT/dist" --emptyOutDir)
# main.go embeds frontend/dist under every tag; the binary serves -assetdir.
placeholder=""
if [ ! -d "$ROOT/frontend/dist" ]; then
  placeholder="$ROOT/frontend/dist"
  mkdir -p "$placeholder" && echo '<!doctype html><title>e2e</title>' > "$placeholder/index.html"
fi
echo "native: go build -tags dev,e2e"
(cd "$ROOT" && CGO_CFLAGS="-mmacosx-version-min=10.13" \
  CGO_LDFLAGS="-framework UniformTypeIdentifiers -mmacosx-version-min=10.13" \
  go build -tags dev,e2e -o "$BIN" . 2>&1 | grep -v 'ld: warning' || true)
[ -n "$placeholder" ] && rm -rf "$placeholder"
rm -rf "$GOCACHE"
[ -x "$BIN" ] || { echo "native: build failed" >&2; exit 1; }
echo "native: built $BIN"
