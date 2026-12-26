#!/usr/bin/env bash
# Local end-to-end suite: build once, run the specs, always tear down.
# Usage: e2e/run.sh [spec-file-filter]       (see e2e/README.md)
set -uo pipefail

E2E_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$E2E_DIR/.." && pwd)"
TMP="${TMPDIR:-/tmp}"
TMP="${TMP%/}"
# PostgreSQL 17 binaries: PAIEMAROC_PG_BIN when it holds pg_ctl, otherwise a
# cache under $TMPDIR extracted once from the pinned archive (build/postgres,
# `make postgres`) or, failing that, from the installed app bundle. Never the
# data folder of a real installation.
pg_cache="$TMP/radex-e2e-pg"
if [ -z "${PAIEMAROC_PG_BIN:-}" ] || [ ! -x "$PAIEMAROC_PG_BIN/pg_ctl" ]; then
  if [ ! -x "$pg_cache/bin/pg_ctl" ]; then
    archive=""
    for candidate in "$ROOT/build/postgres/postgres-darwin.txz" \
      "/Applications/Radex Paie & RH.app/Contents/Resources/postgres/postgres-darwin.txz"; do
      [ -f "$candidate" ] && { archive="$candidate"; break; }
    done
    if [ -z "$archive" ]; then
      echo "e2e: no PostgreSQL archive found: run \`make postgres\` (or set PAIEMAROC_PG_BIN)"; exit 1
    fi
    echo "e2e: extracting PostgreSQL from $archive into $pg_cache"
    rm -rf "$pg_cache.tmp" && mkdir -p "$pg_cache.tmp" && tar -xJf "$archive" -C "$pg_cache.tmp" \
      && rm -rf "$pg_cache" && mv "$pg_cache.tmp" "$pg_cache" || { rm -rf "$pg_cache.tmp"; echo "e2e: PostgreSQL extraction failed"; exit 1; }
  fi
  PAIEMAROC_PG_BIN="$pg_cache/bin"
fi
export PAIEMAROC_PG_BIN
export GOCACHE="${E2E_GOCACHE:-$TMP/paie-gocache-e2e}"
if [ "${1:-}" = "--cleanup" ]; then
  # Leftovers of a run killed with SIGKILL (no trap): processes then clusters.
  # Only runs whose run.sh is gone: a live run (another session or agent)
  # is never touched.
  for run in "$TMP"/paie-e2e-run.*; do
    [ -d "$run" ] || continue
    owner="$(cat "$run/run.pid" 2>/dev/null || true)"
    if [ -n "$owner" ] && kill -0 "$owner" 2>/dev/null; then
      echo "e2e: $run is live (run.sh pid $owner), skipped"; continue
    fi
    # A kept run dir that a live run reuses as its build (E2E_REUSE_BUILD).
    in_use=""
    for other in "$TMP"/paie-e2e-run.*; do
      [ "$other" != "$run" ] && [ -f "$other/reuse" ] || continue
      opid="$(cat "$other/run.pid" 2>/dev/null || true)"
      [ -n "$opid" ] && kill -0 "$opid" 2>/dev/null || continue
      case "$(cat "$other/reuse")" in "$run"|"$run"/*) in_use="$other" ;; esac
    done
    [ -n "$in_use" ] && { echo "e2e: $run is reused by live run $in_use, skipped"; continue; }
    for pidfile in "$run"/pids/*.pid; do
      [ -f "$pidfile" ] && { pkill -TERM -P "$(cat "$pidfile")" 2>/dev/null; kill -TERM "$(cat "$pidfile")" 2>/dev/null; }
    done
    [ -f "$run/ramdisks.list" ] && while read -r dev; do hdiutil detach "$dev" -force >/dev/null 2>&1; done < "$run/ramdisks.list"
    [ -f "$run/pgdata.list" ] && while read -r pgdata; do
      [ -f "$pgdata/postmaster.pid" ] && "$PAIEMAROC_PG_BIN/pg_ctl" -D "$pgdata" -m fast -w -t 30 stop >/dev/null 2>&1
    done < "$run/pgdata.list"
    echo "e2e: cleaned $run"; rm -rf "$run"
  done
  exit 0
fi
KEEP="${E2E_KEEP:-0}"         # 1: keep the run dir (logs, screenshots) on success
REUSE="${E2E_REUSE_BUILD:-}"   # dir of a previous build (bin/, dist/) to skip building
# A kept run dir (E2E_KEEP=1) holds its build in build/: accept either path.
[ -n "$REUSE" ] && [ -d "$REUSE/build/bin" ] && REUSE="$REUSE/build"
if [ -n "$REUSE" ] && [ ! -x "$REUSE/bin/RadexPaieRH" ]; then
  echo "e2e: E2E_REUSE_BUILD must be the dir of a previous build or of an E2E_KEEP=1 run dir (no bin/RadexPaieRH in $REUSE)"; exit 1
fi

export E2E_RUN_DIR="$(mktemp -d "$TMP/paie-e2e-run.XXXXXX")"
echo $$ > "$E2E_RUN_DIR/run.pid"   # --cleanup skips the dirs of live runs
[ -n "$REUSE" ] && echo "$REUSE" > "$E2E_RUN_DIR/reuse"   # and the dirs they reuse
BUILD_DIR="${REUSE:-$E2E_RUN_DIR/build}"
export E2E_BIN="$BUILD_DIR/bin/RadexPaieRH"
export E2E_ASSETS="$BUILD_DIR/dist"
export E2E_UPDATESERVER="$BUILD_DIR/bin/updateserver"
export E2E_SEEDER="$BUILD_DIR/bin/seeder"
STATUS=1

cleanup() {
  # Kill every process the specs recorded (apps, wrangler, update server),
  # then stop every PostgreSQL cluster they created.
  for pidfile in "$E2E_RUN_DIR"/pids/*.pid; do
    [ -f "$pidfile" ] || continue
    pid="$(cat "$pidfile")"
    kill -TERM "$pid" 2>/dev/null && sleep 1 && kill -KILL "$pid" 2>/dev/null
    # wrangler/workerd children
    pkill -TERM -P "$pid" 2>/dev/null
  done
  # RAM disks of the resilience spec (disk-full scenario).
  [ -f "$E2E_RUN_DIR/ramdisks.list" ] && while read -r dev; do
    hdiutil detach "$dev" -force >/dev/null 2>&1
  done < "$E2E_RUN_DIR/ramdisks.list"
  if [ -f "$E2E_RUN_DIR/pgdata.list" ]; then
    while read -r pgdata; do
      [ -f "$pgdata/postmaster.pid" ] && "$PAIEMAROC_PG_BIN/pg_ctl" -D "$pgdata" -m fast -w -t 30 stop >/dev/null 2>&1
    done < "$E2E_RUN_DIR/pgdata.list"
  fi
  if [ "$STATUS" -ne 0 ] || [ "$KEEP" = "1" ]; then
    echo "e2e: run dir kept for inspection: $E2E_RUN_DIR (screenshots/, */app.log)"
    # Drop the heavy parts, keep logs and screenshots; E2E_KEEP=1 also keeps
    # build/ so that E2E_REUSE_BUILD=<this run dir> can reuse it.
    [ "$KEEP" = "1" ] || rm -rf "$E2E_RUN_DIR/build"
    rm -rf "$E2E_RUN_DIR"/*/data/postgres "$E2E_RUN_DIR"/*/app/*.app "$E2E_RUN_DIR"/*/config/*/postgres
  else
    rm -rf "$E2E_RUN_DIR"
  fi
  [ -z "$REUSE" ] && rm -rf "$GOCACHE"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

[ -x "$PAIEMAROC_PG_BIN/pg_ctl" ] || { echo "e2e: PostgreSQL binaries not found in $PAIEMAROC_PG_BIN (set PAIEMAROC_PG_BIN)"; exit 1; }
# Memory gate: what macOS can hand out without swapping (free + inactive +
# purgeable + speculative pages). The swap total is not a signal: it stays
# high long after the pressure is gone. E2E_MIN_FREE_MB (default 1500);
# E2E_IGNORE_SWAP=1 (old name) or E2E_IGNORE_MEMORY=1 skips the check.
if [ "${E2E_IGNORE_SWAP:-}${E2E_IGNORE_MEMORY:-}" = "" ] && command -v vm_stat >/dev/null 2>&1; then
  avail_mb="$(vm_stat | awk '
    /page size of/ { for (i = 1; i <= NF; i++) if ($i ~ /^[0-9]+$/) size = $i }
    /Pages (free|inactive|purgeable|speculative):/ { gsub("\\.", "", $NF); n += $NF }
    END { if (!size) size = 16384; printf "%d", n * size / 1048576 }')"
  if [ "${avail_mb:-0}" -lt "${E2E_MIN_FREE_MB:-1500}" ]; then
    echo "e2e: only ${avail_mb} MB of memory available (< ${E2E_MIN_FREE_MB:-1500} MB): close something or run through e2e/heavy.sh, which waits"; exit 1
  fi
fi
(cd "$E2E_DIR" && node --input-type=module -e 'const m = await import("./lib/browser.mjs"); if (!m.findChrome()) { console.error("e2e: no headless browser found: install Chromium or Chrome, or set E2E_CHROME"); process.exit(1); }') || exit 1

if [ -z "$REUSE" ]; then
  echo "e2e: building frontend and app (-tags dev,e2e) into $BUILD_DIR"
  mkdir -p "$BUILD_DIR/bin"
  (cd "$ROOT/frontend" && npx tsc && npx vite build --logLevel warn --outDir "$E2E_ASSETS" --emptyOutDir) || exit 1
  # main.go embeds frontend/dist under every tag; the e2e binary serves <build>/dist
  # instead, so a placeholder is enough when the tree has no frontend build.
  placeholder=""
  if [ ! -d "$ROOT/frontend/dist" ]; then
    placeholder="$ROOT/frontend/dist"
    mkdir -p "$placeholder" && echo '<!doctype html><title>e2e</title>' > "$placeholder/index.html"
  fi
  (cd "$ROOT" && CGO_CFLAGS="-mmacosx-version-min=10.13" \
    CGO_LDFLAGS="-framework UniformTypeIdentifiers -mmacosx-version-min=10.13" \
    go build -tags dev,e2e -ldflags "-X main.version=1.0.0" -o "$E2E_BIN" . 2>&1 | grep -v "ld: warning" )
  [ -n "$placeholder" ] && rm -rf "$placeholder"
  [ -x "$E2E_BIN" ] || exit 1
  (cd "$ROOT" && go build -o "$E2E_UPDATESERVER" ./e2e/updateserver) || exit 1
  (cd "$ROOT" && go build -o "$E2E_SEEDER" ./e2e/seeder) || exit 1
fi
(cd "$E2E_DIR" && [ -d node_modules/playwright-core ] || PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm ci --no-audit --no-fund) || exit 1
(cd "$E2E_DIR/../../relay" && [ -d node_modules/wrangler ] || npm ci --no-audit --no-fund) || exit 1

started=$(date +%s)
# The perf and resilience specs (7x/8x) only run when asked for by name
# (make e2e-perf / make e2e-resilience), never in the default suite; nor
# does 90-screens (screenshots for design reviews: make e2e SPEC=screens).
# 95-layout (layout audit: real-backend screens + the demo audit) is part of
# the default suite, so a layout overflow fails the build.
specs=()
for spec in "$E2E_DIR"/specs/*${1:-}*.test.mjs; do
  case "$(basename "$spec")" in
    *-perf.test.mjs|*-resilience.test.mjs|*-screens.test.mjs) [ -n "${1:-}" ] || continue ;;
  esac
  specs+=("$spec")
done
(cd "$E2E_DIR" && node --test --test-concurrency=1 --test-reporter=spec "${specs[@]}")
STATUS=$?
echo "e2e: finished in $(( $(date +%s) - started ))s (status $STATUS)"
exit $STATUS
