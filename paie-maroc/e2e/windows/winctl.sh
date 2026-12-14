#!/usr/bin/env bash
# winctl client (Mac/Linux): screen + mouse + keyboard of the Windows test PC.
# The winctl server runs in the PC's desktop session on 127.0.0.1:47801; this
# script reaches it through an SSH tunnel (password via SSH_ASKPASS, never on
# the command line) and sends the token from WINCTL_TOKEN_FILE.
#
#   winctl.sh tunnel                 open the tunnel (once; reused)
#   winctl.sh info                   screen size + cursor
#   winctl.sh shot [file] [width]    screenshot PNG (default $TMPDIR/winctl.png; width scales down)
#   winctl.sh jpeg [file] [width] [q]
#   winctl.sh b64 [width]            screenshot as a base64 data URL on stdout
#   winctl.sh click X Y [left|right|middle] [double]
#   winctl.sh move X Y
#   winctl.sh scroll X Y DELTA       wheel notches (negative = down)
#   winctl.sh type "texte"
#   winctl.sh key "ctrl+k"
#   winctl.sh close                  close the tunnel
# Env: WIN_HOST (10.255.255.55), WIN_USER (argon), WIN_PASSWORD, WINCTL_PORT (47801),
#      WINCTL_TOKEN_FILE (~/.radexpaierh-winctl-token)
set -euo pipefail
host="${WIN_HOST:-10.255.255.55}"; user="${WIN_USER:-argon}"; port="${WINCTL_PORT:-47801}"
tokfile="${WINCTL_TOKEN_FILE:-$HOME/.radexpaierh-winctl-token}"
sock="${TMPDIR:-/tmp}/winctl-$user@$host.sock"
base="http://127.0.0.1:$port"

tunnel() {
  if ssh -S "$sock" -O check "$user@$host" 2>/dev/null; then return 0; fi
  local ap="${TMPDIR:-/tmp}/winctl-askpass" opts=()
  if [ -n "${WIN_PASSWORD:-}" ]; then
    # set here, not in a subshell, so ssh inherits it
    printf '#!/bin/sh\nprintf "%%s\\n" "$WIN_PASSWORD"\n' > "$ap"; chmod 700 "$ap"
    export SSH_ASKPASS="$ap" SSH_ASKPASS_REQUIRE=force WIN_PASSWORD
    opts=(-o PreferredAuthentications=password -o PubkeyAuthentication=no)
  fi
  ssh "${opts[@]}" -o ConnectTimeout=15 -o ServerAliveInterval=30 -o ExitOnForwardFailure=yes \
    -M -S "$sock" -f -N -L "$port:127.0.0.1:$port" "$user@$host"
  rm -f "$ap"
}

req() { # method path [json]
  tunnel
  local tok; tok="$(cat "$tokfile")"
  if [ "$1" = POST ]; then
    curl -fsS -X POST -H "X-Token: $tok" -H "Content-Type: application/json" --data "$3" "$base$2"
  else
    curl -fsS -H "X-Token: $tok" "$base$2"
  fi
}

json() { python3 -c 'import json,sys; print(json.dumps(dict(zip(sys.argv[1::2], sys.argv[2::2]))))' "$@"; }

cmd="${1:-}"; shift || true
case "$cmd" in
  tunnel) tunnel; echo "tunnel ok ($base)";;
  close) ssh -S "$sock" -O exit "$user@$host" 2>/dev/null || true;;
  info) req GET /info; echo;;
  shot) out="${1:-${TMPDIR:-/tmp}/winctl.png}"; req GET "/shot?width=${2:-0}" > "$out"; echo "$out";;
  jpeg) out="${1:-${TMPDIR:-/tmp}/winctl.jpg}"; req GET "/shot?format=jpeg&width=${2:-0}&q=${3:-80}" > "$out"; echo "$out";;
  b64) req GET "/shot?b64=1&width=${1:-0}";;
  click) req POST /click "{\"x\":$1,\"y\":$2,\"button\":\"${3:-left}\",\"double\":$([ "${4:-}" = double ] && echo true || echo false)}"; echo;;
  move) req POST /move "{\"x\":$1,\"y\":$2}"; echo;;
  scroll) req POST /scroll "{\"x\":$1,\"y\":$2,\"delta\":$3}"; echo;;
  type) req POST /type "$(json text "$1")"; echo;;
  key) req POST /key "$(json keys "$1")"; echo;;
  *) sed -n '2,20p' "$0"; exit 2;;
esac
