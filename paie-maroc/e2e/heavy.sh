#!/usr/bin/env bash
# Runs one heavy job (e2e, layout audit, vitest, wails/go build) at a time on
# this Mac, shared by every session and agent:
#   e2e/heavy.sh ./e2e/run.sh layout
#   e2e/heavy.sh npm --prefix frontend run audit:layout -- --only=hrdocs
# - Waits for $TMPDIR/radex-heavy.lock (the same lock as the manual
#   `mkdir "$TMPDIR/radex-heavy.lock"` loop, so both kinds of callers exclude
#   each other). The owner PID is written inside; a lock whose owner died is
#   taken over instead of blocking forever.
# - Waits until enough memory is available (free + inactive + purgeable +
#   speculative pages, i.e. what macOS can hand out without swapping):
#   E2E_MIN_FREE_MB, default 1500. The swap total is not used: on this Mac it
#   stays high long after the pressure is gone.
# - Releases the lock on exit, Ctrl-C or kill.
set -uo pipefail
[ $# -gt 0 ] || { echo "usage: e2e/heavy.sh <command> [args…]"; exit 2; }

TMP="${TMPDIR:-/tmp}"
LOCK="${TMP%/}/radex-heavy.lock"
MIN_MB="${E2E_MIN_FREE_MB:-1500}"
WAIT_MAX="${E2E_LOCK_WAIT_MAX:-3600}" # seconds

available_mb() {
  if command -v vm_stat >/dev/null 2>&1; then
    vm_stat | awk '
      /page size of/ { for (i = 1; i <= NF; i++) if ($i ~ /^[0-9]+$/) size = $i }
      /Pages (free|inactive|purgeable|speculative):/ { gsub("\\.", "", $NF); n += $NF }
      END { if (!size) size = 16384; printf "%d\n", n * size / 1048576 }'
  elif [ -r /proc/meminfo ]; then
    awk '/MemAvailable/ { printf "%d\n", $2 / 1024 }' /proc/meminfo
  else
    echo 999999
  fi
}

if [ "${RADEX_HEAVY_LOCK_HELD:-}" != 1 ]; then
  waited=0
  said=""
  until mkdir "$LOCK" 2>/dev/null; do
    owner="$(cat "$LOCK/owner" 2>/dev/null || true)"
    pid="${owner%% *}"
    if [ -n "$pid" ] && ! kill -0 "$pid" 2>/dev/null; then
      # Atomic takeover: only one waiter can rename the dead owner's lock away;
      # it is deleted only if it still names that dead owner.
      stale="$LOCK.stale.$$"
      if mv "$LOCK" "$stale" 2>/dev/null; then
        if [ "$(cat "$stale/owner" 2>/dev/null || true)" = "$owner" ]; then
          echo "heavy: lock owner $pid is gone, taking the lock over"
          rm -rf "$stale"
        else
          # Someone live took it over meanwhile: put it back (never inside a new lock).
          if [ ! -e "$LOCK" ]; then mv "$stale" "$LOCK"; else rm -rf "$stale"; fi
        fi
      fi
      continue
    fi
    if [ -z "$said" ]; then
      echo "heavy: waiting for the lock (${owner:-held by a manual mkdir caller})"
      said=1
    fi
    sleep 5
    waited=$((waited + 5))
    [ "$waited" -lt "$WAIT_MAX" ] || { echo "heavy: lock still held after ${WAIT_MAX}s: $owner"; exit 75; }
  done
  echo "$$ $(date +%H:%M:%S) $*" > "$LOCK/owner"
  # Release only our own lock (never one another process took over).
  trap '[ "$(cut -d" " -f1 "$LOCK/owner" 2>/dev/null)" = "$$" ] && rm -rf "$LOCK"' EXIT
  trap 'exit 130' INT TERM
  export RADEX_HEAVY_LOCK_HELD=1
fi

waited=0
while :; do
  mb="$(available_mb)"
  [ "$mb" -ge "$MIN_MB" ] && break
  [ "$waited" -eq 0 ] && echo "heavy: ${mb} MB available < ${MIN_MB} MB, waiting"
  sleep 15
  waited=$((waited + 15))
  [ "$waited" -lt "$WAIT_MAX" ] || { echo "heavy: memory still low after ${WAIT_MAX}s (${mb} MB)"; exit 75; }
done

"$@"
