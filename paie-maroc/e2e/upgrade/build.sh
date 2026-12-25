#!/usr/bin/env bash
# Builds one version of the app for the upgrade-safety suite (e2e/upgrade):
#   e2e/upgrade/build.sh 0.5.33 <out>     source of tag v0.5.33 (git archive, the tree is untouched)
#   e2e/upgrade/build.sh WORKTREE <out>   the working tree, as the next version (UPGRADE_NEW_VERSION)
# Output: <out>/bin/RadexPaieRH (-tags dev,e2e, -X main.version=<version>),
# <out>/bin/seeder, <out>/bin/swaptool (old tags: the version's own updater
# Swapper), <out>/bin/updateserver and <out>/dist (working tree only).
# Old versions are driven through their Go bindings only: they serve the
# working tree's frontend build (window.go comes from the binary).
# GOCACHE: the caller's (run.sh sets its own and deletes it).
set -euo pipefail
ver="$1"; out="$2"
UPGRADE_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$UPGRADE_DIR/../.." && pwd)"
CGO_ENV=(CGO_CFLAGS="-mmacosx-version-min=10.13" CGO_LDFLAGS="-framework UniformTypeIdentifiers -mmacosx-version-min=10.13")
mkdir -p "$out/bin"
# Tag builds are cached (UPGRADE_KEEP_BUILDS=1); the working tree is always rebuilt.
if [ "$ver" != "WORKTREE" ] && [ -x "$out/bin/RadexPaieRH" ] && [ -f "$out/version" ]; then
  echo "upgrade: build of $(cat "$out/version") already in $out"; exit 0
fi

if [ "$ver" = "WORKTREE" ]; then
  version="${UPGRADE_NEW_VERSION:?UPGRADE_NEW_VERSION}"
  src="$ROOT"
  (cd "$ROOT/frontend" && npx vite build --logLevel warn --outDir "$out/dist" --emptyOutDir)
  placeholder=""
  if [ ! -d "$ROOT/frontend/dist" ]; then
    placeholder="$ROOT/frontend/dist"
    mkdir -p "$placeholder" && echo '<!doctype html><title>e2e</title>' > "$placeholder/index.html"
  fi
  (cd "$src" && env "${CGO_ENV[@]}" go build -tags dev,e2e -ldflags "-X main.version=$version" -o "$out/bin/RadexPaieRH" . 2>&1 | grep -v "ld: warning" || true)
  [ -n "$placeholder" ] && rm -rf "$placeholder"
  (cd "$src" && go build -o "$out/bin/updateserver" ./e2e/updateserver)
else
  version="$ver"
  git -C "$ROOT" rev-parse -q --verify "refs/tags/v$version" >/dev/null || { echo "upgrade: no tag v$version"; exit 1; }
  rm -rf "$out/src" && mkdir -p "$out/src"
  # Repo root of the tag, paie-maroc only: the working tree is never touched.
  git -C "$ROOT/.." archive "v$version" paie-maroc | tar -x -C "$out/src"
  src="$out/src/paie-maroc"
  mkdir -p "$src/frontend/dist" && echo '<!doctype html><title>e2e</title>' > "$src/frontend/dist/index.html"
  # The swap tool is compiled against this version's own internal/updater.
  mkdir -p "$src/e2e/upgrade/swaptool" && cp "$UPGRADE_DIR/swaptool/main.go" "$src/e2e/upgrade/swaptool/main.go"
  (cd "$src" && env "${CGO_ENV[@]}" go build -tags dev,e2e -ldflags "-X main.version=$version" -o "$out/bin/RadexPaieRH" . 2>&1 | grep -v "ld: warning" || true)
  (cd "$src" && go build -o "$out/bin/swaptool" ./e2e/upgrade/swaptool)
fi
(cd "$src" && go build -o "$out/bin/seeder" ./e2e/seeder)
[ -x "$out/bin/RadexPaieRH" ] || { echo "upgrade: build of $version failed"; exit 1; }
rm -rf "$out/src"
echo "$version" > "$out/version"
echo "upgrade: built $version into $out"
