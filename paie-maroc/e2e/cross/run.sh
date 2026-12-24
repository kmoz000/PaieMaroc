#!/usr/bin/env bash
# Mac ↔ Windows cross-machine sync rig (see e2e/README.md « Mac ↔ Windows »).
#   e2e/cross/run.sh dry     Mac side only: builds (Mac + Windows), LAN relay, restored copy, group; PC preflight
#   e2e/cross/run.sh full    + the Windows dev build on the PC (wipe, install, join, edits, file dialog, restart)
#   e2e/cross/run.sh clean   deletes $TMPDIR/cross (screenshots/report), dead run dirs, and the PC's dev profile
# Env: WIN_HOST (10.255.255.55), WIN_USER (argon), WIN_PASSWORD (optional; SSH_ASKPASS only),
#      CROSS_BACKUP (~/Downloads/RadexPaieRH-sauvegarde-2026-12-19.paiebak, copied, never opened in place),
#      CROSS_LAN_IP (default: the Mac's address on the route to WIN_HOST), CROSS_RELAY_PORT (8790),
#      CROSS_SETTLE_MIN (15), CROSS_KEEP=1 (keep logs, never the data), CROSS_KEEP_WIN=1 (keep the PC profile),
#      WINCTL_TOKEN_FILE (~/.radexpaierh-winctl-token).
# Heavy: runs under e2e/heavy.sh (one heavy job at a time, memory gate).
set -uo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
E2E_DIR="$(cd "$HERE/.." && pwd)"
ROOT="$(cd "$E2E_DIR/.." && pwd)"
TMP="${TMPDIR:-/tmp}"; TMP="${TMP%/}"
MODE="${1:-dry}"
export WIN_HOST="${WIN_HOST:-10.255.255.55}" WIN_USER="${WIN_USER:-argon}"
SHOTS="$TMP/cross"

case "$MODE" in
  dry|full) ;;
  clean)
    for run in "$TMP"/radex-cross.*; do
      [ -d "$run" ] || continue
      owner="$(cat "$run/run.pid" 2>/dev/null || true)"
      if [ -n "$owner" ] && kill -0 "$owner" 2>/dev/null; then echo "cross: $run is live, skipped"; continue; fi
      rm -rf "$run" && echo "cross: removed $run"
    done
    rm -rf "$SHOTS" && echo "cross: removed $SHOTS"
    priv="$(mktemp -d "$TMP/radex-cross-clean.XXXXXX")"
    (cd "$E2E_DIR" && CROSS_PRIV="$priv" node --input-type=module -e '
      const { windowsPC } = await import("./lib/windows.mjs");
      const pc = windowsPC({ host: process.env.WIN_HOST, user: process.env.WIN_USER, privateDir: process.env.CROSS_PRIV });
      if (!pc.reachable()) { console.log(`cross: ${pc.host} unreachable, its dev profile was not wiped`); process.exit(0); }
      pc.pushScript(); console.log(pc.ps("wipe").join("\n")); pc.closeTunnels();')
    rm -rf "$priv"
    exit 0 ;;
  *) sed -n '2,12p' "$0"; exit 2 ;;
esac

# One heavy job at a time on this Mac (builds + PostgreSQL + wrangler + browser).
if [ -z "${CROSS_UNDER_HEAVY:-}" ]; then
  CROSS_UNDER_HEAVY=1 exec "$E2E_DIR/heavy.sh" "$0" "$@"
fi

BACKUP="${CROSS_BACKUP:-$HOME/Downloads/RadexPaieRH-sauvegarde-2026-12-19.paiebak}"
[ -f "$BACKUP" ] || { echo "cross: backup not found: $BACKUP (CROSS_BACKUP)"; exit 1; }
if [ -z "${CROSS_LAN_IP:-}" ]; then
  iface="$(route -n get "$WIN_HOST" 2>/dev/null | awk '/interface:/ { print $2 }')"
  CROSS_LAN_IP="$(ipconfig getifaddr "${iface:-en0}" 2>/dev/null || true)"
fi
[ -n "$CROSS_LAN_IP" ] || { echo "cross: no LAN address found (set CROSS_LAN_IP)"; exit 1; }
case "$CROSS_LAN_IP" in 10.*|192.168.*|172.1[6-9].*|172.2[0-9].*|172.3[01].*) ;; *) echo "cross: $CROSS_LAN_IP is not a private address"; exit 1 ;; esac

# ---- run dir: everything (customer data included) stays under $TMPDIR and is deleted on exit
RUN="$(mktemp -d "$TMP/radex-cross.XXXXXX")"; chmod 700 "$RUN"
echo $$ > "$RUN/run.pid"
PRIVATE="$RUN/private"; mkdir -m 700 "$PRIVATE"
BUILD="$RUN/build"; mkdir -p "$BUILD/mac" "$BUILD/win"
export E2E_RUN_DIR="$RUN/e2e"; mkdir -p "$E2E_RUN_DIR"
export E2E_BIN="$BUILD/mac/RadexPaieRH" E2E_ASSETS="$BUILD/dist"
export GOCACHE="$RUN/gocache" GOFLAGS="${GOFLAGS:--p=4}"
STATUS=1

cleanup() {
  for pidfile in "$E2E_RUN_DIR"/pids/*.pid; do
    [ -f "$pidfile" ] || continue
    pid="$(cat "$pidfile")"
    pkill -TERM -P "$pid" 2>/dev/null; kill -TERM "$pid" 2>/dev/null; sleep 1; kill -KILL "$pid" 2>/dev/null
  done
  if [ -f "$E2E_RUN_DIR/pgdata.list" ] && [ -n "${PAIEMAROC_PG_BIN:-}" ]; then
    while read -r pgdata; do
      [ -f "$pgdata/postmaster.pid" ] && "$PAIEMAROC_PG_BIN/pg_ctl" -D "$pgdata" -m fast -w -t 30 stop >/dev/null 2>&1
    done < "$E2E_RUN_DIR/pgdata.list"
  fi
  # Customer data (backup copy, restored cluster, relay state, safety backups) never survives the run.
  if [ "${CROSS_KEEP:-0}" = 1 ]; then
    rm -rf "$PRIVATE" "$BUILD" "$GOCACHE" "$RUN/relay/state" "$E2E_RUN_DIR"/*/data "$E2E_RUN_DIR"/*/dialogs
    echo "cross: logs kept in $RUN (no data)"
  else
    rm -rf "$RUN"
  fi
  echo "cross: screenshots and report in $SHOTS (they show customer data: e2e/cross/run.sh clean deletes them)"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

cp "$BACKUP" "$PRIVATE/backup.paiebak" && chmod 600 "$PRIVATE/backup.paiebak" || exit 1

# ---- PostgreSQL 17 for the Mac instance (same cache as e2e/run.sh)
pg_cache="$TMP/radex-e2e-pg"
if [ -z "${PAIEMAROC_PG_BIN:-}" ] || [ ! -x "$PAIEMAROC_PG_BIN/pg_ctl" ]; then
  if [ ! -x "$pg_cache/bin/pg_ctl" ]; then
    archive=""
    for candidate in "$ROOT/build/postgres/postgres-darwin.txz" "/Applications/Radex Paie & RH.app/Contents/Resources/postgres/postgres-darwin.txz"; do
      [ -f "$candidate" ] && { archive="$candidate"; break; }
    done
    [ -n "$archive" ] || { echo "cross: no PostgreSQL archive (make postgres)"; exit 1; }
    rm -rf "$pg_cache.tmp" && mkdir -p "$pg_cache.tmp" && tar -xJf "$archive" -C "$pg_cache.tmp" && rm -rf "$pg_cache" && mv "$pg_cache.tmp" "$pg_cache" || exit 1
  fi
  PAIEMAROC_PG_BIN="$pg_cache/bin"
fi
export PAIEMAROC_PG_BIN

# ---- throwaway app release key (relay/PROTOCOL.md V3.8), injected into both builds
(cd "$E2E_DIR" && node --input-type=module -e '
  import { generateKeyPairSync, createHash } from "node:crypto";
  import { writeFileSync } from "node:fs";
  const { privateKey, publicKey } = generateKeyPairSync("ed25519");
  const d = privateKey.export({ format: "jwk" }).d, x = publicKey.export({ format: "jwk" }).x;
  const kid = createHash("sha256").update(Buffer.from(x, "base64url")).digest("hex").slice(0, 32);
  writeFileSync(process.argv[1], `${kid}\n${x}\n${d}\n`, { mode: 0o600 });' "$PRIVATE/release-key") || exit 1
{ read -r REL_KID; read -r REL_PUB; read -r REL_SEED; } < "$PRIVATE/release-key"
RS="github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
LDFLAGS="-X main.version=1.0.0 -X $RS.releaseKid=$REL_KID -X $RS.releaseSeed=$REL_SEED"

# ---- builds, from a snapshot of the tree (other sessions keep editing it)
echo "cross: building into $BUILD"
rsync -a --exclude node_modules --exclude .git --exclude 'build/bin' --exclude 'frontend/dist' --exclude 'e2e/perf/results' "$ROOT/" "$BUILD/src/" || exit 1
(cd "$ROOT/frontend" && npx vite build --logLevel warn --outDir "$E2E_ASSETS" --emptyOutDir) || exit 1
cp -R "$E2E_ASSETS" "$BUILD/src/frontend/dist"
(cd "$BUILD/src" && CGO_CFLAGS="-mmacosx-version-min=10.13" CGO_LDFLAGS="-framework UniformTypeIdentifiers -mmacosx-version-min=10.13" \
  go build -tags dev,e2e -ldflags "$LDFLAGS" -o "$E2E_BIN" . 2>&1 | grep -v "ld: warning")
[ -x "$E2E_BIN" ] || { echo "cross: Mac build failed"; exit 1; }
(cd "$BUILD/src" && go build -o "$BUILD/mac/sandboxadmin" ./e2e/cross/sandboxadmin) || exit 1
# Windows: embedded assets + a real WebView2 window (no -devserver), e2e hooks
# (updater disabled, PG port, shown window), devtools enabled.
(cd "$BUILD/src" && wails build -platform windows/amd64 -tags e2e -devtools -s -skipbindings -m -nosyncgomod -trimpath \
  -o RadexPaieRH-dev.exe -ldflags "$LDFLAGS" > "$RUN/wails-build.log" 2>&1) \
  || { tail -15 "$RUN/wails-build.log"; echo "cross: Windows build failed"; exit 1; }
mv "$BUILD/src/build/bin/RadexPaieRH-dev.exe" "$BUILD/win/" || exit 1
(cd "$BUILD/src" && GOOS=windows GOARCH=amd64 go build -o "$BUILD/win/winctl.exe" ./e2e/windows/winctl) || exit 1
pgwin="$TMP/radex-cross-pgwin"
if [ ! -f "$pgwin/postgres-windows-x86_64.txz" ]; then
  (cd "$BUILD/src" && go run ./scripts/fetchpostgres -platform windows-amd64 -out "$pgwin") || exit 1
fi
rm -rf "$BUILD/src" "$GOCACHE"
echo "cross: Windows build $(du -h "$BUILD/win/RadexPaieRH-dev.exe" | cut -f1) ($(file -b "$BUILD/win/RadexPaieRH-dev.exe" | cut -d, -f1))"

(cd "$E2E_DIR" && [ -d node_modules/playwright-core ] || PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm ci --no-audit --no-fund) || exit 1
(cd "$ROOT/../relay" && [ -d node_modules/wrangler ] || npm ci --no-audit --no-fund) || exit 1

mkdir -p "$SHOTS"
export CROSS_MODE="$MODE" CROSS_RUN="$RUN" CROSS_PRIVATE="$PRIVATE" CROSS_SHOTS="$SHOTS" CROSS_LAN_IP \
  CROSS_RELAY_PORT="${CROSS_RELAY_PORT:-8790}" CROSS_BACKUP_COPY="$PRIVATE/backup.paiebak" \
  CROSS_RELEASE_KID="$REL_KID" CROSS_RELEASE_PUB="$REL_PUB" CROSS_SANDBOXADMIN="$BUILD/mac/sandboxadmin" \
  CROSS_WIN_EXE="$BUILD/win/RadexPaieRH-dev.exe" CROSS_WINCTL_EXE="$BUILD/win/winctl.exe" \
  CROSS_WIN_PG_ARCHIVE="$pgwin/postgres-windows-x86_64.txz"
unset REL_SEED
(cd "$E2E_DIR" && node cross/mac-windows.mjs)
STATUS=$?
exit $STATUS
