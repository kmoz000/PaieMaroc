# Radex Paie & RH end-to-end suite (local only)

Full-stack tests on this Mac: the real Go backend, a fresh bundled PostgreSQL
17 cluster per instance, the React UI driven in headless Chrome, the sync relay
Worker run locally, and a fake update server. Nothing touches
`~/Library/Application Support/PaieMaroc` (or `RadexPaieRH`), the launchd service or the network.

## Run

```sh
cd paie-maroc
make e2e                      # everything (about 2.5 minutes, build included)
make e2e SPEC=core            # only specs/*core*.test.mjs
make e2e-clean                # leftovers of a run killed with SIGKILL
```

Requirements:

- `PAIEMAROC_PG_BIN`: directory with PostgreSQL 17 `initdb`, `pg_ctl` and
  `postgres` (default `$TMPDIR/pgbin/x/bin`).
- Go, Node, the frontend `node_modules`, the relay `node_modules` (installed by
  `npm ci` in `../relay` if missing; `wrangler` runs with `--local` only).
- The cached Playwright headless shell
  `~/Library/Caches/ms-playwright/chromium_headless_shell-1254` (matches the
  pinned `playwright-core` 1.65.0; no browser is downloaded). Override with
  `E2E_CHROME`.

Options: `E2E_KEEP=1` keeps the run dir (logs, screenshots) on success;
`E2E_REUSE_BUILD=<dir>` reuses a previous build (`<dir>/bin`, `<dir>/dist`).
A run refuses to start when swap use is above 2.5 GB.

## How it works

`run.sh` builds once into a temp run dir:

- the frontend (`vite build --outDir <run>/build/dist`; `frontend/dist` is untouched),
- the app with `go build -tags dev,e2e -ldflags "-X main.version=1.0.0"`,
- `e2e/updateserver` (the fake update bucket).

Each spec starts the binary as many times as it needs. A `dev`-tagged Wails
binary serves the UI and the Go bindings over HTTP/WebSocket on
`-devserver 127.0.0.1:<free port>` (what `wails dev` does, without Vite or a
rebuild per instance), so two instances only need distinct ports and data dirs.
Every instance gets `PAIEMAROC_DATA_DIR=<run>/<name>/data`,
`PAIEMAROC_PG_MODE=process` and its own PostgreSQL port.

The `e2e` build tag (`e2e_hooks_on.go`; production uses `e2e_hooks_off.go`)
adds test-only hooks, all driven by environment variables:

| Variable | Effect (e2e build only) |
| --- | --- |
| `PAIEMAROC_E2E_PG_PORT` | PostgreSQL port of the instance |
| `PAIEMAROC_E2E_DIALOG_DIR` | file dialogs answer without a human: `next-save` / `next-open` files hold the next answer; saves default to `<dir>/<default file name>` |
| `PAIEMAROC_E2E_UPDATE_URL`, `PAIEMAROC_E2E_UPDATE_PUBKEY` | update bucket and public key (default: a closed local port, so no real check) |
| `PAIEMAROC_E2E_SHOW_WINDOW=1` | show the native window (hidden by default) |
| `PAIEMAROC_E2E_CONFIG_DIR` | replaces the user configuration directory, so the data-folder migration (`<config>/PaieMaroc` → `<config>/RadexPaieRH`, spec 60) runs on a sandbox; the harness sets it with `startInstance(name, { configDir })` and clears the data-dir override |

Release builds never contain these overrides: the updater still uses the
embedded key and `https://updates.valorisystems.com/`.

Teardown (also on failure or Ctrl-C) closes the browser, stops each app,
`pg_ctl stop -m fast` on every cluster, kills wrangler/workerd and the update
server (PIDs recorded in `<run>/pids`), deletes the run dir and the Go cache.
Failed runs keep logs and `screenshots/` (one PNG per open page and failed test).

## Specs

| File | Scenarios |
| --- | --- |
| `specs/10-core.test.mjs` | first run, company, sites, restricted user (server-side checks), employees (form, validation, CSV), payroll month (variables, net→brut, navette, payslip/print, close/reopen/copy), every export format, HR documents/templates/STC, dashboard totals, settings pages without console errors |
| `specs/20-backup-migration.test.mjs` | SQLite → PostgreSQL import at first start, `.paiebak` backup and restore (UI), legacy `.db` restore |
| `specs/30-sync.test.mjs` | relay group, 3-use join token, two-way sync (employees, settings, navette, monthly variables), revocation |
| `specs/50-documents-pdf.test.mjs` | every HR document type, one payslip, the month batch and the ZIP saved as PDF through the dialog hook (valid header, trailer, page count); « Enregistrer en PDF » from the Documents RH page |
| `specs/40-updater.test.mjs` | tampered manifest refused, expired manifest « périmé », signed newer version « prête » (staged bundle checked, never installed) |
| `specs/60-rebrand-migration.test.mjs` | a pre-rename `<config>/PaieMaroc` (cluster left running) is moved to `<config>/RadexPaieRH` on start; login, employee count and an edited record survive |

Known noise ignored by the console check: the Wails dev overlay error
`Cannot read properties of null (reading 'nodes')`.
