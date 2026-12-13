#!/usr/bin/env bash
# Run the Windows test matrix on a remote PC over SSH (OpenSSH for Windows).
#   WIN_HOST=10.255.255.55 WIN_USER=argon WIN_PASSWORD=… ./run.sh [matrix|profile|install|update] [scenario,…]
# WIN_EXE=/path/RadexPaieRH.exe tests an unreleased build (copied to %TEMP%, removed afterwards);
# otherwise the installed application is tested. WIN_INSTALL=1 also copies WIN_EXE over the
# installed RadexPaieRH.exe (per-user install, writable).
# WIN_REUSE=1 caches the first-run baseline on the PC per build: later runs skip it.
# WIN_PASSWORD is optional (key auth otherwise); it is passed via SSH_ASKPASS, never on the command line.
set -euo pipefail
: "${WIN_HOST:?WIN_HOST}" "${WIN_USER:?WIN_USER}"
here="$(cd "$(dirname "$0")" && pwd)"; phase="${1:-matrix}"; scenarios="${2:-}"
opts=(-o ConnectTimeout=15 -o ServerAliveInterval=30)
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
if [ -n "${WIN_PASSWORD:-}" ]; then
  printf '#!/bin/sh\nprintf "%%s\\n" "$WIN_PASSWORD"\n' > "$tmp/askpass"; chmod 700 "$tmp/askpass"
  export SSH_ASKPASS="$tmp/askpass" SSH_ASKPASS_REQUIRE=force WIN_PASSWORD
  opts+=(-o PreferredAuthentications=password -o PubkeyAuthentication=no)
fi
remote() { ssh "${opts[@]}" "$WIN_USER@$WIN_HOST" "$@"; }
scp -q "${opts[@]}" "$here/smoke.ps1" "$WIN_USER@$WIN_HOST:radex-smoke.ps1"
args="-Phase $phase"
[ "${WIN_REUSE:-}" = 1 ] && args="$args -Reuse"
if [ -n "${WIN_EXE:-}" ]; then
  scp -q "${opts[@]}" "$WIN_EXE" "$WIN_USER@$WIN_HOST:radex-test.exe"
  if [ "${WIN_INSTALL:-}" = 1 ]; then
    remote 'powershell -NoProfile -Command "Get-Process RadexPaieRH -ErrorAction SilentlyContinue | Stop-Process -Force; Start-Sleep 2; Copy-Item radex-test.exe (Join-Path $env:LOCALAPPDATA ''Programs\RadexPaieRH\RadexPaieRH.exe'') -Force"'
  fi
  args="$args -Exe radex-test.exe"
fi
[ -n "$scenarios" ] && args="$args -Scenario $scenarios"
log="${TMPDIR:-/tmp}/radex-windows-matrix.log"
remote "powershell -NoProfile -ExecutionPolicy Bypass -File radex-smoke.ps1 $args" > "$log" 2>&1 || true
grep -E '^RESULT' "$log" || { tail -20 "$log"; exit 1; }
remote 'cmd /c "del radex-smoke.ps1 & del radex-test.exe 2>nul & rmdir /s /q %TEMP%\radex-matrix 2>nul"' >/dev/null 2>&1 || true
! grep -q '^RESULT .* FAIL' "$log"
