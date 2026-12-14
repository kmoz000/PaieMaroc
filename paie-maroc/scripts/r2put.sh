#!/usr/bin/env bash
# Upload release files to the radex-paierh R2 bucket through the private
# publish Worker (publish/ in the repo). Needs PUBLISH_TOKEN; PUBLISH_URL (workers.dev: the radex.ma zone challenges CI runners)
# defaults to https://paie-publish.radex.ma.
#   r2put.sh file <path> <key> <cache-control>
#   r2put.sh tree <dir> <key-prefix> <cache-control>   (recursive)
# Cache values accepted by the Worker: "no-cache", "public, max-age=300",
# "public, max-age=31536000, immutable".
set -euo pipefail
: "${PUBLISH_TOKEN:?PUBLISH_TOKEN manquant}"
base="${PUBLISH_URL:-https://radex-paierh-publish.karim-659.workers.dev}"
chunk=$((50 * 1024 * 1024))

urlencode() { python3 -c 'import sys,urllib.parse;print(urllib.parse.quote(sys.argv[1],safe=""))' "$1"; }

call() { # method url [curl args...] — retries transient failures, prints body
  local method="$1" url="$2"; shift 2
  local attempt out code
  for attempt in 1 2 3 4; do
    out="$(mktemp)"
    code="$(curl -sS -o "$out" -w '%{http_code}' -X "$method" -H "Authorization: Bearer $PUBLISH_TOKEN" "$@" "$url" || echo 000)"
    if [ "$code" = 200 ]; then cat "$out"; rm -f "$out"; return 0; fi
    if [ "$code" = 409 ] || [ "$code" = 403 ] || [ "$code" = 401 ] || [ "$code" = 400 ]; then
      echo "r2put: HTTP $code for $url: $(cat "$out")" >&2; rm -f "$out"; return 1
    fi
    echo "r2put: HTTP $code (essai $attempt/4), nouvel essai…" >&2; rm -f "$out"; sleep $((attempt * 5))
  done
  return 1
}

sha256_of() { if command -v sha256sum >/dev/null; then sha256sum "$1" | cut -d' ' -f1; else shasum -a 256 "$1" | cut -d' ' -f1; fi; }

put_file() {
  local path="$1" key="$2" cache="$3" size enc q sha remote
  size=$(wc -c < "$path" | tr -d ' ')
  enc="$(urlencode "$key")"; q="cache=$(urlencode "$cache")"
  sha="$(sha256_of "$path")"
  # Idempotent re-runs: an object already stored with the same content is kept
  # (versioned keys are immutable, so a re-run would otherwise stop with 409).
  remote="$(curl -sS -f -H "Authorization: Bearer $PUBLISH_TOKEN" "$base/sum/$enc" 2>/dev/null \
    | python3 -c 'import sys,json;print(json.load(sys.stdin).get("sha256",""))' 2>/dev/null || true)"
  if [ -n "$remote" ] && [ "$remote" = "$sha" ]; then echo "r2put: $key déjà publié (identique)"; return 0; fi
  if [ "$size" -le $((90 * 1024 * 1024)) ]; then
    call PUT "$base/o/$enc?$q" --data-binary @"$path" -H "Content-Type: application/octet-stream" -H "x-content-sha256: $sha" >/dev/null
  else
    local id parts dir n=0 piece etag
    id="$(call POST "$base/mpu/$enc?action=create&$q" -H "x-content-sha256: $sha" | python3 -c 'import sys,json;print(json.load(sys.stdin)["uploadId"])')"
    dir="$(mktemp -d)"; split -b "$chunk" -a 4 "$path" "$dir/part."
    parts="["
    for piece in "$dir"/part.*; do
      n=$((n + 1))
      etag="$(call PUT "$base/mpu/$enc?action=part&uploadId=$(urlencode "$id")&part=$n" --data-binary @"$piece" \
        | python3 -c 'import sys,json;print(json.load(sys.stdin)["etag"])')" || {
        call POST "$base/mpu/$enc?action=abort&uploadId=$(urlencode "$id")" >/dev/null || true; rm -rf "$dir"; return 1; }
      parts="$parts{\"partNumber\":$n,\"etag\":\"$etag\"},"
    done
    parts="${parts%,}]"; rm -rf "$dir"
    call POST "$base/mpu/$enc?action=complete&uploadId=$(urlencode "$id")" -H "Content-Type: application/json" \
      --data "{\"parts\":$parts}" >/dev/null
  fi
  echo "r2put: $key ($size octets)"
}

case "${1:-}" in
  file) put_file "$2" "$3" "$4" ;;
  tree)
    dir="${2%/}"; prefix="${3%/}"
    find "$dir" -type f | sort | while read -r f; do put_file "$f" "$prefix/${f#"$dir"/}" "$4"; done ;;
  *) echo "usage: r2put.sh file|tree …" >&2; exit 2 ;;
esac
