#!/usr/bin/env bash
# Release package check (upgrade safety, part 3): inspects built artifacts,
# read-only, without launching any of them.
#   e2e/upgrade/package-check.sh [--tag vX.Y.Z] [--local <app>] [--installed <app>]
#                                [--manifest <signed manifest.json> [--payload-dir <dir>]]
#                                [--require-postgres-local]
# --tag        downloads that GitHub release's assets (gh release download) into
#              a temp dir and checks: SHA256SUMS, macOS .dmg (mounted read-only:
#              version, Postgres archive, codesign), Linux .deb (control version,
#              Postgres archive), Windows Setup.exe (Authenticode block, version
#              string; Postgres archive only with 7-Zip installed: `7zz`).
# --local      the `make build` bundle (build/bin/RadexPaieRH.app). `make build`
#              does not bundle Postgres (release CI and the install step do), so
#              its missing archive is a warning unless --require-postgres-local.
# --installed  an installed app, e.g. "/Applications/Radex Paie & RH.app" (read only).
# --manifest   a signed update manifest (release CI dist/stable/manifest.json):
#              signature (embedded key), version = tag, and with --tag the macOS
#              entry's sha256/size = canonical tar of the .app inside the .dmg;
#              --payload-dir also checks every referenced file present there.
# The live update bucket is never read.
set -uo pipefail
UPGRADE_DIR="$(cd "$(dirname "$0")" && pwd)"
ROOT="$(cd "$UPGRADE_DIR/../.." && pwd)"
TMP="${TMPDIR:-/tmp}"; TMP="${TMP%/}"
TAG="" LOCAL="" INSTALLED="" MANIFEST="" PAYLOADS="" REQUIRE_LOCAL_PG=0
while [ $# -gt 0 ]; do
  case "$1" in
    --tag) TAG="$2"; shift 2 ;;
    --local) LOCAL="$2"; shift 2 ;;
    --installed) INSTALLED="$2"; shift 2 ;;
    --manifest) MANIFEST="$2"; shift 2 ;;
    --payload-dir) PAYLOADS="$2"; shift 2 ;;
    --require-postgres-local) REQUIRE_LOCAL_PG=1; shift ;;
    *) echo "package-check: unknown option $1"; exit 2 ;;
  esac
done
WORK="$(mktemp -d "$TMP/radex-pkgcheck.XXXXXX")"
MNT=""
cleanup() {
  [ -n "$MNT" ] && hdiutil detach "$MNT" -force >/dev/null 2>&1
  rm -rf "$WORK"
}
trap cleanup EXIT
FAILS=0 WARNS=0
pass() { printf '  PASS  %s\n' "$*"; }
fail() { printf '  FAIL  %s\n' "$*"; FAILS=$((FAILS + 1)); }
warn() { printf '  WARN  %s\n' "$*"; WARNS=$((WARNS + 1)); }
skip() { printf '  SKIP  %s\n' "$*"; }

# check_txz <archive> <label>: a complete zonky PostgreSQL archive (bin/postgres,
# bin/initdb, bin/pg_ctl, share/postgresql/postgres.bki). A truncated archive
# fails here, not at a client's first start (PG_NO_BINARIES / initdb errors).
check_txz() {
  local archive="$1" label="$2" list
  if ! list="$(tar -tJf "$archive" 2>/dev/null)"; then fail "$label: archive PostgreSQL illisible ($archive)"; return; fi
  local missing=""
  for f in bin/postgres bin/initdb bin/pg_ctl share/postgresql/postgres.bki; do
    grep -Eq "(^|/)$f(\\.exe)?$" <<<"$list" || missing="$missing $f"
  done
  [ -z "$missing" ] && pass "$label: archive PostgreSQL complète ($(du -h "$archive" | cut -f1 | tr -d ' '))" \
    || fail "$label: archive PostgreSQL incomplète, manque$missing"
}

# check_app <bundle> <label> <expected version or ""> <postgres required 0|1>
check_app() {
  local app="$1" label="$2" want="$3" need_pg="$4"
  echo "$label: $app"
  if [ ! -d "$app" ]; then
    # A release asset must hold its app; a local build or install may simply not exist on this Mac.
    if [ -n "$want" ]; then fail "$label: bundle absent"; else warn "$label: absent (rien à vérifier)"; fi
    return
  fi
  local plist="$app/Contents/Info.plist" short exe
  short="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$plist" 2>/dev/null || true)"
  exe="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleExecutable' "$plist" 2>/dev/null || true)"
  if [ -z "$want" ]; then pass "$label: version $short"
  elif [ "$short" = "$want" ]; then pass "$label: version $short = tag"
  else fail "$label: version du bundle « $short » ≠ « $want »"; fi
  if [ -n "$exe" ] && [ -x "$app/Contents/MacOS/$exe" ]; then
    # main.version is set by -ldflags -X: the string is in the binary.
    if [ -n "$want" ]; then
      LC_ALL=C grep -aq -- "$want" "$app/Contents/MacOS/$exe" && pass "$label: chaîne de version $want dans l'exécutable" \
        || fail "$label: version $want absente de l'exécutable"
    fi
  else
    fail "$label: exécutable « $exe » absent"
  fi
  local archive="$app/Contents/Resources/postgres/postgres-darwin.txz"
  if [ -f "$archive" ]; then check_txz "$archive" "$label"
  elif [ "$need_pg" = 1 ]; then fail "$label: Contents/Resources/postgres/postgres-darwin.txz absent (PG_NO_BINARIES au premier démarrage)"
  else warn "$label: pas d'archive PostgreSQL (normal pour \`make build\` ; l'installation et la CI l'ajoutent)"; fi
  local out
  if out="$(codesign --verify --deep --strict "$app" 2>&1)"; then
    pass "$label: signature valide ($(codesign -dv "$app" 2>&1 | grep -E '^(Authority|Signature)=' | head -1))"
  else
    fail "$label: codesign --verify: $(echo "$out" | tail -1)"
  fi
}

[ -n "$LOCAL" ] && check_app "$LOCAL" "build locale" "" "$REQUIRE_LOCAL_PG"
[ -n "$INSTALLED" ] && check_app "$INSTALLED" "installée" "" 1

if [ -n "$TAG" ]; then
  ver="${TAG#v}"
  echo "release $TAG (GitHub)"
  assets="$WORK/assets"; mkdir -p "$assets"
  downloaded=0 to=""
  command -v timeout >/dev/null && to="timeout 900"
  for attempt in 1 2 3; do
    rm -rf "$assets" && mkdir -p "$assets"
    if (cd "$ROOT" && $to gh release download "$TAG" --dir "$assets" >"$WORK/gh.log" 2>&1); then downloaded=1; break; fi
    echo "  (téléchargement $attempt/3 échoué : $(tail -1 "$WORK/gh.log"))"
  done
  if [ "$downloaded" != 1 ]; then
    fail "$TAG: téléchargement des assets impossible (gh release download)"
  else
    if [ -f "$assets/SHA256SUMS.txt" ]; then
      (cd "$assets" && shasum -a 256 -c SHA256SUMS.txt >/dev/null 2>&1) && pass "$TAG: SHA256SUMS.txt correspond à tous les fichiers" \
        || fail "$TAG: SHA256SUMS.txt ne correspond pas"
    else fail "$TAG: SHA256SUMS.txt absent"; fi
    for a in "$assets"/*; do case "$a" in *"$TAG"*|*SHA256SUMS*|*NOTICE*) ;; *) warn "$TAG: fichier sans la version dans son nom: $(basename "$a")" ;; esac; done
    # macOS
    dmg="$(ls "$assets"/*macOS*.dmg 2>/dev/null | head -1)"
    if [ -n "$dmg" ]; then
      codesign --verify --strict "$dmg" >/dev/null 2>&1 && pass "$TAG: .dmg signé" || warn "$TAG: .dmg sans signature vérifiable"
      MNT="$WORK/mnt"; mkdir -p "$MNT"
      if hdiutil attach -readonly -nobrowse -noautoopen -mountpoint "$MNT" "$dmg" >/dev/null 2>&1; then
        app="$(ls -d "$MNT"/*.app 2>/dev/null | head -1)"
        check_app "$app" "$TAG macOS" "$ver" 1
        if [ -n "$MANIFEST" ] && [ -n "$app" ]; then
          (cd "$ROOT" && GOCACHE="$WORK/gocache" go build -o "$WORK/mkupdate" ./scripts/mkupdate) \
            && "$WORK/mkupdate" tar -app "$app" -out "$WORK/app.tar" \
            && echo "$(shasum -a 256 "$WORK/app.tar" | cut -d' ' -f1) $(stat -f %z "$WORK/app.tar")" > "$WORK/app.tar.sum"
        fi
        hdiutil detach "$MNT" -force >/dev/null 2>&1; MNT=""
      else fail "$TAG: montage du .dmg impossible"; MNT=""; fi
    else fail "$TAG: aucun .dmg macOS"; fi
    # Linux
    deb="$(ls "$assets"/*.deb 2>/dev/null | head -1)"
    if [ -n "$deb" ]; then
      d="$WORK/deb"; mkdir -p "$d"
      (cd "$d" && ar x "$deb") 2>/dev/null
      control="$(bsdtar -xOf "$d"/control.tar.* ./control 2>/dev/null || bsdtar -xOf "$d"/control.tar.* control 2>/dev/null)"
      dv="$(sed -n 's/^Version: *//p' <<<"$control")"
      [ "$dv" = "$ver" ] && pass "$TAG .deb: Version $dv = tag" || fail "$TAG .deb: Version « $dv » ≠ « $ver »"
      if bsdtar -xf "$d"/data.tar.* -C "$d" ./usr/lib/radex-paierh/postgres ./usr/bin/radex-paierh 2>/dev/null \
        || bsdtar -xf "$d"/data.tar.* -C "$d" usr/lib/radex-paierh/postgres usr/bin/radex-paierh 2>/dev/null; then
        check_txz "$d/usr/lib/radex-paierh/postgres/postgres-linux-x86_64.txz" "$TAG .deb"
        LC_ALL=C grep -aq -- "$ver" "$d/usr/bin/radex-paierh" && pass "$TAG .deb: chaîne de version dans l'exécutable" || fail "$TAG .deb: version $ver absente de l'exécutable"
      else fail "$TAG .deb: /usr/lib/radex-paierh/postgres/postgres-linux-x86_64.txz absent"; fi
    else fail "$TAG: aucun .deb"; fi
    # Windows (NSIS installer; MSIX goes to the Store, not to the release)
    exe="$(ls "$assets"/*Windows*Setup.exe 2>/dev/null | head -1)"
    if [ -n "$exe" ]; then
      node -e '
        const b = require("fs").readFileSync(process.argv[1]); const v = process.argv[2];
        const pe = b.readUInt32LE(0x3c); const magic = b.readUInt16LE(pe + 24);
        const dir = pe + 24 + (magic === 0x20b ? 112 : 96) + 4 * 8; // IMAGE_DIRECTORY_ENTRY_SECURITY
        const size = b.readUInt32LE(dir + 4);
        console.log(size > 0 ? "SIGNED" : "UNSIGNED");
        console.log(b.includes(Buffer.from(v, "utf16le")) || b.includes(Buffer.from(v)) ? "VERSION" : "NOVERSION");
      ' "$exe" "$ver" > "$WORK/pe.txt" 2>&1
      grep -q '^SIGNED' "$WORK/pe.txt" && pass "$TAG Setup.exe: bloc Authenticode présent (validité vérifiable seulement sous Windows)" || fail "$TAG Setup.exe: non signé"
      grep -q '^VERSION' "$WORK/pe.txt" && pass "$TAG Setup.exe: version $ver présente" || warn "$TAG Setup.exe: version $ver introuvable dans l'en-tête (charge NSIS compressée)"
      if command -v 7zz >/dev/null || command -v 7z >/dev/null; then
        seven="$(command -v 7zz || command -v 7z)"
        "$seven" l "$exe" 2>/dev/null | grep -q 'postgres-windows-x86_64.txz' && pass "$TAG Setup.exe: archive PostgreSQL présente" || fail "$TAG Setup.exe: postgres-windows-x86_64.txz absent"
      else skip "$TAG Setup.exe: contenu NSIS non inspectable sans 7-Zip (brew install sevenzip) ; la CI vérifie l'installation sur Windows"
      fi
    else fail "$TAG: aucun Setup.exe Windows"; fi
  fi
fi

if [ -n "$MANIFEST" ]; then
  echo "manifest: $MANIFEST"
  (cd "$ROOT" && GOCACHE="$WORK/gocache" go build -o "$WORK/mkupdate" ./scripts/mkupdate) || fail "manifest: mkupdate"
  if out="$("$WORK/mkupdate" verify -in "$MANIFEST" 2>&1)"; then pass "manifest: $out"; else fail "manifest: $out"; fi
  node -e '
    const env = JSON.parse(require("fs").readFileSync(process.argv[1], "utf8"));
    const m = JSON.parse(Buffer.from(env.payload, "base64").toString("utf8"));
    console.log("VERSION " + m.version);
    for (const [k, p] of Object.entries(m.platforms || {})) console.log(`ENTRY ${k} ${p.full?.url} ${p.full?.sha256 || p.sha256} ${p.full?.size || p.size} ${p.sha256} ${p.size}`);
  ' "$MANIFEST" > "$WORK/manifest.txt" 2>&1 || fail "manifest: illisible"
  mv_="$(sed -n 's/^VERSION //p' "$WORK/manifest.txt")"
  if [ -n "$TAG" ]; then [ "$mv_" = "${TAG#v}" ] && pass "manifest: version $mv_ = tag" || fail "manifest: version « $mv_ » ≠ « ${TAG#v} »"; fi
  while read -r _ platform url fsha fsize sha size; do
    [ -n "$url" ] || continue
    if [ -n "$PAYLOADS" ]; then
      f="$PAYLOADS/$url"
      if [ -f "$f" ]; then
        [ "$(shasum -a 256 "$f" | cut -d' ' -f1)" = "$fsha" ] && [ "$(stat -f %z "$f")" = "$fsize" ] \
          && pass "manifest $platform: $url sha256 et taille" || fail "manifest $platform: $url sha256/taille ≠ fichier"
      else fail "manifest $platform: $url absent de $PAYLOADS"; fi
    fi
    if [[ "$platform" == darwin* ]] && [ -f "$WORK/app.tar.sum" ]; then
      read -r tsha tsize < "$WORK/app.tar.sum"
      [ "$sha" = "$tsha" ] && [ "$size" = "$tsize" ] && pass "manifest $platform: paquet = .app du .dmg (sha256, taille)" \
        || fail "manifest $platform: le paquet de mise à jour n'est pas l'.app du .dmg ($sha/$size ≠ $tsha/$tsize)"
    fi
  done < <(grep '^ENTRY' "$WORK/manifest.txt")
else
  skip "manifest de mise à jour : aucun fichier donné (--manifest) ; le bucket réel n'est jamais lu"
fi

echo "package-check: $FAILS échec(s), $WARNS avertissement(s)"
[ "$FAILS" -eq 0 ]
