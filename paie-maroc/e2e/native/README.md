# Native smoke (macOS, local only)

`make e2e` drives the UI in Playwright's Chromium and vitest uses jsdom. Neither
is the webview the users run (WKWebView on macOS, WebView2 on Windows), so a
picker that never opens, a refused `mailto:` or a missing JS built-in can pass
every test. This smoke runs the real app in the real WKWebView and clicks
through it the way a user does.

```sh
make e2e-native                                   # build (dev,e2e) and run the flows
NATIVE_BUILD_DIR=$TMPDIR/radex-native-build make e2e-native   # reuse one build across runs
NATIVE_KEEP=1 make e2e-native                     # keep logs and screenshots on success too
```

It is not part of `make e2e` or the release yet. When you are done, delete
`NATIVE_BUILD_DIR`.

## What it builds

`build.sh` produces the same cheap `-tags dev,e2e` binary as `make e2e`.
`vite build` goes into `<build>/dist`, which the binary serves with
`-assetdir`. There is no `wails build` and no production bundle, and the
shared `frontend/dist`, `build/bin` and `wailsjs` stay untouched. Two e2e
switches make it native:

- `PAIEMAROC_E2E_SHOW_WINDOW=1` shows the native window.
- `PAIEMAROC_E2E_NATIVE_DIALOGS=1` (in `e2e_hooks_on.go`) calls the real
  `runtime.SaveFileDialog` / `OpenFileDialog` instead of the scripted
  answers.

The window is the real WKWebView. Two things differ from a release build: the
Wails debug runtime JS (context menu, inspector) and the dev asset server. A
release artifact still needs a manual check before the tag.

## Flows (each one PASS/FAIL, screenshot on failure)

| Flow | What it proves |
| --- | --- |
| Window shows the first-run wizard | The bundled assets load in WKWebView and the CSP lets the app start |
| First-run wizard reaches the workspace | Typing into WKWebView fields and the bindings work |
| Backup: native save sheet opens and cancels | `runtime.SaveFileDialog` (NSSavePanel sheet), and Cancel stays quiet |
| Restore: native open sheet opens and cancels | `runtime.OpenFileDialog` (NSOpenPanel sheet) |
| Signature « Ouvrir un document », site logo « Choisir une image », « Choisir un cachet », employee « Ajouter un document »: the sheet opens and Cancel stays quiet | `App.PickFiles` → `runtime.OpenFileDialog` / `OpenMultipleFilesDialog` (NSOpenPanel sheet). The app has no `<input type=file>` (file-pick.ts): Wails v2.15 `WailsContext.m` `runOpenPanelWithParameters` never calls WebKit's completion handler when the panel cannot run, so the picker did nothing or the app aborted |

The binary runs from a minimal ad hoc signed bundle (`ma.radex.paierh.nativesmoke`): a bare executable gets every open/save panel cancelled by AppKit within ~50 ms on recent macOS.

`ax.swift` is a small Accessibility driver. It finds elements by role and
visible name in the process given by PID. It clicks with real mouse events,
because a file input needs a real user gesture, and it reads the sheets AppKit
attaches to the window.

## Requirements

- macOS, Xcode command-line tools (`swiftc`).
- Accessibility permission for the terminal (Réglages Système › Confidentialité
  et sécurité › Accessibilité). Without it, `ax` exits with code 3.
- PostgreSQL 17 binaries: `PAIEMAROC_PG_BIN`, or `$TMPDIR/radex-e2e-pg/bin`
  left by `make e2e`.
- The window takes the focus for about a minute: don't type meanwhile.
- The screen must be awake and unlocked. With a locked screen, Accessibility
  sees no window and every flow fails.

## Isolation

- Throwaway data dir (`PAIEMAROC_DATA_DIR=<work>/data`). The e2e build never
  uses the Keychain.
- Its own PostgreSQL cluster on a free port (`PAIEMAROC_E2E_PG_PORT`,
  `PAIEMAROC_PG_MODE=process`, no launchd).
- The PostgreSQL binaries in `$TMPDIR/radex-e2e-pg/bin` are only read, never
  rebuilt.
- The update URL points at a closed port. Telemetry is off.
- The app is addressed by PID only, never by name.
- Teardown kills the app, runs `pg_ctl stop` on its cluster and deletes the
  work dir (and the build, unless `NATIVE_BUILD_DIR` is set).

## Not covered (yet)

- Windows/WebView2: no driver here. The same flows could use
  `winapp ui` / UI Automation on the PC of `make e2e-windows`.
- Printing: the app prints through the backend (`internal/printing`, CUPS `lp`)
  to a printer picked in its own dialog. No native print sheet is involved.
- Drag and drop of files, clipboard paste, and `mailto:`. These are guarded at
  source level by `frontend/src/native-webview.test.ts`.
