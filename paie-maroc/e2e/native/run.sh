#!/bin/bash
# Native smoke (macOS): the app in the real WKWebView, driven through
# Accessibility like a user. Everything the e2e suite cannot see because it
# runs in Playwright's Chromium and jsdom: native open/save sheets, the
# <input type=file> picker.
#
#   make e2e-native                      build (dev,e2e, like make e2e) and run the flows
#   NATIVE_BUILD_DIR=<dir> make e2e-native   reuse/keep the build there (deleted otherwise)
#   NATIVE_KEEP=1                        keep logs and screenshots on success too
#
# The binary is the cheap `-tags dev,e2e` build serving -assetdir, with
# PAIEMAROC_E2E_SHOW_WINDOW=1 (native window) and
# PAIEMAROC_E2E_NATIVE_DIALOGS=1 (real AppKit sheets instead of the scripted
# e2e answers). Isolation: throwaway data dir, its own PostgreSQL cluster
# (PAIEMAROC_E2E_PG_PORT, process mode), PostgreSQL binaries used read-only,
# no Keychain (e2e build), no update check, telemetry off, addressed by PID
# only. Cleanup kills the app, stops its cluster and deletes the work dir.
set -uo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
HERE="$ROOT/e2e/native"
TMP="${TMPDIR:-/tmp}"
WORK="$(mktemp -d "${TMP%/}/radex-native.XXXXXX")"
BUILD="${NATIVE_BUILD_DIR:-$WORK/build}"
PG_BIN="${PAIEMAROC_PG_BIN:-$TMP/radex-e2e-pg/bin}"
APP_PID=""
FAILS=0
RESULTS=()

[ "$(uname)" = "Darwin" ] || { echo "native: macOS only"; exit 2; }
[ -x "$PG_BIN/pg_ctl" ] || { echo "native: PostgreSQL binaries missing ($PG_BIN); run make e2e once or set PAIEMAROC_PG_BIN"; exit 2; }

cleanup() {
  local status=$?
  if [ -n "$APP_PID" ] && kill -0 "$APP_PID" 2>/dev/null; then
    kill "$APP_PID" 2>/dev/null
    for _ in 1 2 3 4 5 6 7 8 9 10; do kill -0 "$APP_PID" 2>/dev/null || break; sleep 0.5; done
    kill -9 "$APP_PID" 2>/dev/null
  fi
  find "$WORK/data" -name postmaster.pid -maxdepth 4 2>/dev/null | while read -r pidfile; do
    "$PG_BIN/pg_ctl" stop -D "$(dirname "$pidfile")" -m fast >/dev/null 2>&1
  done
  if [ "$FAILS" -gt 0 ] || [ "${NATIVE_KEEP:-}" = "1" ]; then
    [ -z "${NATIVE_BUILD_DIR:-}" ] && rm -rf "$WORK/build"
    echo "native: logs and screenshots kept in $WORK"
  else
    rm -rf "$WORK"
  fi
  exit $status
}
trap cleanup EXIT INT TERM

echo "native: compiling the Accessibility helper"
swiftc -O -o "$WORK/ax" "$HERE/ax.swift" 2>&1 | grep -E 'error' && exit 2
AX="$WORK/ax"

"$HERE/build.sh" "$BUILD" || exit 1
BIN="$BUILD/RadexPaieRH-e2e"
free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()'; }

mkdir -p "$WORK/data" "$WORK/shots"
# A bare executable gets no open/save panel on recent macOS (AppKit cancels it
# within ~50 ms: no bundle identifier for the remote panel service), so the
# binary runs from a minimal ad hoc signed bundle with its own identifier
# (WebKit storage and TCC stay apart from the installed app).
APPDIR="$WORK/RadexPaieRH-native.app/Contents"
mkdir -p "$APPDIR/MacOS"
cp "$BIN" "$APPDIR/MacOS/RadexPaieRH"
cat >"$APPDIR/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>RadexPaieRH</string>
<key>CFBundleIdentifier</key><string>ma.radex.paierh.nativesmoke</string>
<key>CFBundleName</key><string>Radex Paie native smoke</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>1.0.0</string>
<key>NSHighResolutionCapable</key><true/>
</dict></plist>
PLIST
codesign --force -s - "$WORK/RadexPaieRH-native.app" >/dev/null 2>&1 || { echo "native: codesign failed"; exit 2; }
BIN="$APPDIR/MacOS/RadexPaieRH"
PAIEMAROC_DATA_DIR="$WORK/data" PAIEMAROC_PG_MODE=process RADEXPAIERH_PG_MODE=process PAIEMAROC_PG_BIN="$PG_BIN" \
  PAIEMAROC_E2E_PG_PORT="$(free_port)" PAIEMAROC_E2E_SHOW_WINDOW=1 PAIEMAROC_E2E_NATIVE_DIALOGS=1 \
  PAIEMAROC_TELEMETRY=0 RADEXPAIERH_TELEMETRY=0 \
  "$BIN" -assetdir "$BUILD/dist" -devserver "127.0.0.1:$(free_port)" -loglevel Warning >"$WORK/app.log" 2>&1 &
APP_PID=$!
echo "native: app PID $APP_PID, data $WORK/data"

shot() { screencapture -x "$WORK/shots/$1.png" 2>/dev/null; }

step() { # step <name> <command…>
  local name="$1"; shift
  if out="$("$@" 2>&1)"; then
    RESULTS+=("PASS  $name${out:+  ($out)}")
  else
    FAILS=$((FAILS + 1))
    RESULTS+=("FAIL  $name  ${out}")
    shot "fail-$(echo "$name" | tr -c 'a-zA-Z0-9' '-')"
  fi
}

ax() { "$AX" "$APP_PID" "$@"; }

# Flow 1: the window comes up from wails:// with the bundled assets.
step "window shows the first-run wizard" ax wait AXHeading "Bienvenue dans Radex Paie & RH" 120

# Flow 2: first-run wizard by keyboard and mouse (Nouvelle entreprise).
wizard() {
  ax click AXRadioButton "Nouvelle entreprise" || return 1
  ax click AXButton "Suivant" || return 1
  ax type AXTextField "Raison sociale" "Societe Native SARL" || return 1
  ax click AXButton "Suivant" || return 1
  ax wait AXTextField "Nom du site" 15 || return 1
  ax click AXButton "Suivant" || return 1
  ax type AXTextField "Nom complet" "Admin Native" || return 1
  ax type AXTextField "Identifiant" "native.admin" || return 1
  ax type AXTextField "Mot de passe" "Native-Paie!2026-secure" || return 1
  ax type AXTextField "Confirmer le mot de passe" "Native-Paie!2026-secure" || return 1
  ax click AXButton "Suivant" || return 1
  # Demo data: an employee for the documents picker (flow 8).
  ax click AXCheckBox "Charger des données de démonstration" || return 1
  ax click AXButton "Créer mon espace" || return 1
  ax click AXButton "Continuer vers l’application" 60 >/dev/null 2>&1 || true
  # The first-visit guide is an aria-modal dialog: WebKit then exposes only
  # the dialog to Accessibility. Close it, then turn automatic tours off
  # (Paramètres › Aide) so no later page opens one.
  close_guide 20
  ax click AXButton "Paramètres société" 30 || return 1
  close_guide 3
  ax click "*" "Aide" || return 1
  ax click AXCheckBox "Visite guidée à la première ouverture" || return 1
  ax wait AXButton "Paramètres société" 10
}
close_guide() { ax click AXButton "Fermer le guide" "${1:-3}" >/dev/null 2>&1 || true; }
step "first-run wizard reaches the workspace" wizard

# Flow 3: Go save dialog (runtime.SaveFileDialog) -> NSSavePanel sheet; Cancel is quiet.
save_sheet() {
  ax click AXButton "Paramètres société" || return 1
  ax click "*" "Sauvegarde & données" || return 1
  ax click AXButton "Sauvegarder maintenant" || return 1
  ax sheet 10 || return 1
  ax cancel && ax nosheet 5
}
step "backup: native save sheet opens and cancels" save_sheet

# Flow 4: Go open dialog (runtime.OpenFileDialog) -> NSOpenPanel sheet.
open_sheet() {
  ax click AXButton "Restaurer une sauvegarde" || return 1
  ax sheet 10 || return 1
  ax cancel && ax nosheet 5
}
step "restore: native open sheet opens and cancels" open_sheet

# Pickers (logos, photos, cachet, signatures, documents) never use an
# <input type=file> in the app: Go opens the dialog (App.PickFiles ->
# runtime.OpenFileDialog / OpenMultipleFilesDialog, NSOpenPanel sheet), so
# each flow below proves a click opens the sheet and Cancel stays quiet (the
# window keeps working, no error line, no crash).
quiet_after_cancel() { # the window still answers and shows no error alert
  ax wait AXButton "Paramètres société" 5 >/dev/null || return 1
  ! grep -qE 'NSInternalInconsistencyException|Completion handler passed' "$WORK/app.log"
}

# Flow 5: document to sign (PickFiles "sign-document").
sign_document() {
  ax click AXButton "Signer un document" || return 1
  ax click "*" "Ouvrir un document" || return 1
  ax sheet 10 || return 1
  ax cancel && ax nosheet 5 && quiet_after_cancel
}
step "signature: « Ouvrir un document » opens the native picker" sign_document

# Flow 6: site logo (PictureField, PickFiles "image").
site_logo() {
  ax click AXButton "Multi-Sites & Synchro" || return 1
  ax click AXButton "Fermer le guide" 3 >/dev/null 2>&1 || true
  ax click "*" "Modifier Siège principal" || return 1
  ax click AXButton "Choisir une image" || return 1
  ax sheet 10 || return 1
  ax cancel && ax nosheet 5 && quiet_after_cancel
}
step "site logo: « Choisir une image » opens the native picker" site_logo

# Flow 7: cachet (letterhead assets, PickFiles "image").
cachet() {
  ax click AXButton "Paramètres société" || return 1
  ax click "*" "Société & comptabilité" || return 1
  ax click AXButton "Choisir un cachet" || return 1
  ax sheet 10 || return 1
  ax cancel && ax nosheet 5 && quiet_after_cancel
}
step "cachet: « Choisir un cachet » opens the native picker" cachet

# Flow 8: employee documents (PickFiles "document", several files).
employee_document() {
  ax click AXButton "Collaborateurs" || return 1
  ax click AXButton "Fermer le guide" 3 >/dev/null 2>&1 || true
  # First employee of the demo data (internal/demo, fixed seed).
  ax click AXButton "${NATIVE_EMPLOYEE:-Abdelilah Ait Mansour}" 15 || return 1
  ax click AXRadioButton "Documents" 15 || return 1
  ax click AXButton "Ajouter un document" 15 || return 1
  ax sheet 10 || return 1
  ax cancel && ax nosheet 5 && quiet_after_cancel
}
step "employee documents: « Ajouter un document » opens the native picker" employee_document

shot final
echo
echo "native smoke results (log: app.log):"
printf '  %s\n' "${RESULTS[@]}"
grep -iE 'panic|fatal' "$WORK/app.log" | head -5
[ "$FAILS" -eq 0 ]
