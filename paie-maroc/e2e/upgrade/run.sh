#!/usr/bin/env bash
# Upgrade-safety suite: proves that the next release cannot break postes
# already running at clients (e2e/README.md, « Upgrade safety »).
#   e2e/upgrade/run.sh [all|db|mixed|package|update]    (make upgrade-audit[-<part>])
#   e2e/upgrade/run.sh fixtures 0.5.28 0.5.29 …         (re-make fixtures, once per released version)
# Env: UPGRADE_PREV (N-1, default: newest v* tag), UPGRADE_PREV2 (N-2, default:
# the tag before; "none" skips it), UPGRADE_NEW_VERSION (version given to the
# working-tree build, default: N-1 with patch + 1), UPGRADE_TAG (package part:
# also check that release's GitHub assets), UPGRADE_KEEP_BUILDS=1 (keep
# $TMPDIR/radex-upgrade-builds for the next run), E2E_KEEP=1.
# Run it through e2e/heavy.sh (the make targets do).
set -uo pipefail
UPGRADE_DIR="$(cd "$(dirname "$0")" && pwd)"
E2E_DIR="$(cd "$UPGRADE_DIR/.." && pwd)"
ROOT="$(cd "$E2E_DIR/.." && pwd)"
TMP="${TMPDIR:-/tmp}"; TMP="${TMP%/}"
part="${1:-all}"; shift || true

tags() { git -C "$ROOT" tag --list 'v*' | sed 's/^v//' | grep -E '^[0-9]+\.[0-9]+\.[0-9]+$' | sort -t. -k1,1n -k2,2n -k3,3n; }
PREV="${UPGRADE_PREV:-$(tags | tail -1)}"
PREV2="${UPGRADE_PREV2:-$(tags | grep -B1 -x "$PREV" | head -1)}"
[ "$PREV2" = "$PREV" ] && PREV2=none
NEW="${UPGRADE_NEW_VERSION:-$(echo "$PREV" | awk -F. '{print $1"."$2"."$3+1}')}"
export UPGRADE_NEW_VERSION="$NEW"

if [ "$part" = "package" ]; then
  exec "$UPGRADE_DIR/package-check.sh" ${UPGRADE_TAG:+--tag "$UPGRADE_TAG"} --local "$ROOT/build/bin/RadexPaieRH.app" --installed "/Applications/Radex Paie & RH.app" "$@"
fi

# PostgreSQL binaries: the same cache as e2e/run.sh.
pg_cache="$TMP/radex-e2e-pg"
if [ -z "${PAIEMAROC_PG_BIN:-}" ] || [ ! -x "$PAIEMAROC_PG_BIN/pg_ctl" ]; then
  if [ ! -f "$pg_cache/share/postgresql/postgres.bki" ]; then
    archive="$ROOT/build/postgres/postgres-darwin.txz"
    [ -f "$archive" ] || { echo "upgrade: run \`make postgres\` first"; exit 1; }
    rm -rf "$pg_cache.tmp" && mkdir -p "$pg_cache.tmp" && tar -xJf "$archive" -C "$pg_cache.tmp" \
      && rm -rf "$pg_cache" && mv "$pg_cache.tmp" "$pg_cache" || { rm -rf "$pg_cache.tmp"; exit 1; }
  fi
  PAIEMAROC_PG_BIN="$pg_cache/bin"
fi
export PAIEMAROC_PG_BIN
# Builds carry real version numbers: telemetry goes to a closed local port, never to the real Worker.
export RADEXPAIERH_TELEMETRY_URL="http://127.0.0.1:9/" PAIEMAROC_TELEMETRY_URL="http://127.0.0.1:9/"
export GOCACHE="${E2E_GOCACHE:-$TMP/radex-upgrade-gocache}"
BUILDS="$TMP/radex-upgrade-builds"
export E2E_RUN_DIR="$(mktemp -d "$TMP/paie-e2e-run.XXXXXX")"
echo $$ > "$E2E_RUN_DIR/run.pid"
STATUS=1
cleanup() {
  for pidfile in "$E2E_RUN_DIR"/pids/*.pid; do
    [ -f "$pidfile" ] || continue
    pid="$(cat "$pidfile")"
    kill -TERM "$pid" 2>/dev/null && sleep 1 && kill -KILL "$pid" 2>/dev/null
    pkill -TERM -P "$pid" 2>/dev/null
  done
  [ -f "$E2E_RUN_DIR/pgdata.list" ] && while read -r pgdata; do
    [ -f "$pgdata/postmaster.pid" ] && "$PAIEMAROC_PG_BIN/pg_ctl" -D "$pgdata" -m fast -w -t 30 stop >/dev/null 2>&1
  done < "$E2E_RUN_DIR/pgdata.list"
  if [ "$STATUS" -ne 0 ] || [ "${E2E_KEEP:-0}" = 1 ]; then
    rm -rf "$E2E_RUN_DIR"/*/data/postgres "$E2E_RUN_DIR"/*/app "$E2E_RUN_DIR"/updateserver*/payload
    echo "upgrade: run dir kept: $E2E_RUN_DIR"
  else
    rm -rf "$E2E_RUN_DIR"
  fi
  [ "${UPGRADE_KEEP_BUILDS:-0}" = 1 ] || rm -rf "$BUILDS"
  rm -rf "$GOCACHE"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

build() { # build <version|WORKTREE> <dir>
  local t0=$(date +%s)
  "$UPGRADE_DIR/build.sh" "$1" "$2" 2>&1 | tail -3 || return 1
  [ -x "$2/bin/RadexPaieRH" ] || return 1
  echo "upgrade: build $1 in $(( $(date +%s) - t0 ))s"
}
(cd "$E2E_DIR" && [ -d node_modules/playwright-core ] || PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1 npm ci --no-audit --no-fund) >/dev/null || exit 1
(cd "$E2E_DIR/../../relay" && [ -d node_modules/wrangler ] || npm ci --no-audit --no-fund) >/dev/null || exit 1

if [ "$part" = "fixtures" ]; then
  [ $# -gt 0 ] || { echo "usage: run.sh fixtures <version>…"; exit 2; }
  build WORKTREE "$BUILDS/new" || exit 1   # frontend build served to every version
  export E2E_ASSETS="$BUILDS/new/dist"
  STATUS=0
  for v in "$@"; do
    build "$v" "$BUILDS/$v" || { STATUS=1; continue; }
    t0=$(date +%s)
    E2E_BIN="$BUILDS/$v/bin/RadexPaieRH" E2E_SEEDER="$BUILDS/$v/bin/seeder" \
      node "$UPGRADE_DIR/fixture.mjs" "$v" || STATUS=1
    echo "upgrade: fixture $v in $(( $(date +%s) - t0 ))s"
  done
  ls -l "$UPGRADE_DIR/fixtures" | awk 'NR>1 {print "  "$5"  "$9}'
  exit $STATUS
fi

case "$part" in
  all) specs=(db mixed update) ;;
  db|mixed|update) specs=("$part") ;;
  *) echo "usage: run.sh [all|db|mixed|package|update|fixtures <v>…]"; exit 2 ;;
esac
echo "upgrade: N = working tree as $NEW, N-1 = $PREV, N-2 = $PREV2"
build WORKTREE "$BUILDS/new" || exit 1
export E2E_BIN="$BUILDS/new/bin/RadexPaieRH" E2E_ASSETS="$BUILDS/new/dist" E2E_UPDATESERVER="$BUILDS/new/bin/updateserver" E2E_SEEDER="$BUILDS/new/bin/seeder"
if [[ " ${specs[*]} " == *" mixed "* || " ${specs[*]} " == *" update "* ]]; then
  build "$PREV" "$BUILDS/$PREV" || exit 1
  export E2E_OLD_DIR="$BUILDS/$PREV"
fi
if [[ " ${specs[*]} " == *" mixed "* ]] && [ "$PREV2" != none ]; then
  build "$PREV2" "$BUILDS/$PREV2" || exit 1
  export E2E_OLD2_DIR="$BUILDS/$PREV2"
fi
STATUS=0
for s in "${specs[@]}"; do
  t0=$(date +%s)
  (cd "$E2E_DIR" && node --test --test-concurrency=1 --test-reporter=spec "$UPGRADE_DIR"/specs/*-"$s".test.mjs) || STATUS=1
  echo "upgrade: part $s in $(( $(date +%s) - t0 ))s"
done
if [ "$part" = all ]; then
  t0=$(date +%s)
  "$UPGRADE_DIR/package-check.sh" ${UPGRADE_TAG:+--tag "$UPGRADE_TAG"} --local "$ROOT/build/bin/RadexPaieRH.app" --installed "/Applications/Radex Paie & RH.app" || STATUS=1
  echo "upgrade: part package in $(( $(date +%s) - t0 ))s"
fi
echo "upgrade: status $STATUS"
exit $STATUS
