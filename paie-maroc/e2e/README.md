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
make e2e-clean                # leftovers of runs killed with SIGKILL (live runs are skipped)
make shot PAGE=hrdocs ARGS="--sidebar=closed --lang=fr,ar --click=.some-button"
make audit-layout ARGS="--only=hrdocs"
```

Watch the tests: `E2E_HEADED=1` (any of `make e2e`, `make shot`,
`make audit-layout`; `--headed` for `shot.mjs`) opens a visible Chromium
window and slows each action (`E2E_SLOWMO`, default 250 ms).

Every heavy job goes through `e2e/heavy.sh <command>` (the make targets do it):
one job at a time on the machine (`$TMPDIR/radex-heavy.lock`, shared with the
manual `mkdir` loop; owner PID recorded, a dead owner's lock is taken over),
started only when enough memory is available (`E2E_MIN_FREE_MB`, default
1500), lock released on exit or Ctrl-C.

`e2e/shot.mjs` is the quick visual check: Vite on a free port, one page
(`--page=<nav id>`), optional clicks to reach a state (`--click=<css>`,
repeatable), `--sidebar=closed`, `--widths`, `--lang`, `--theme`, `--full`;
prints each screenshot path and the layout inspector's findings.

Requirements:

- PostgreSQL 17 binaries: `PAIEMAROC_PG_BIN` (directory with `initdb`,
  `pg_ctl` and `postgres`) when set; otherwise `run.sh` extracts them once into
  `$TMPDIR/radex-e2e-pg` from `build/postgres/postgres-darwin.txz`
  (`make postgres`) or, failing that, from the installed
  `/Applications/Radex Paie & RH.app`. Never from a real data folder.
- Go, Node, the frontend `node_modules`, the relay `node_modules` (installed by
  `npm ci` in `../relay` if missing; `wrangler` runs with `--local` only).
- A headless browser, found by `lib/browser.mjs` for every script (harness,
  layout audit, shot): `E2E_CHROME`, else any cached Playwright headless shell
  (newest version first; no browser is downloaded), else Chromium, Chrome,
  Edge or Brave in `/Applications`.

Options: `E2E_KEEP=1` keeps the run dir (logs, screenshots) on success;
`E2E_REUSE_BUILD=<dir>` reuses a previous build (`<dir>/bin`, `<dir>/dist`,
or the run dir of an `E2E_KEEP=1` run, whose `build/` is kept).
A run refuses to start when less than `E2E_MIN_FREE_MB` (1500) of memory is
available (free + inactive + purgeable pages; the swap total is not used, it
stays high long after the pressure is gone). `E2E_IGNORE_SWAP=1` skips the check.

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
| `PAIEMAROC_E2E_DISCOVER_HOSTS` | « Rechercher sur le réseau » (pointeuses) tries only these `host:port` addresses (comma-separated, one port) instead of the local /24 networks |

Release builds never contain these overrides: the updater still uses the
embedded key and `https://paie-updates.radex.ma/`.

Teardown (also on failure or Ctrl-C) closes the browser, stops each app,
`pg_ctl stop -m fast` on every cluster, kills wrangler/workerd and the update
server (PIDs recorded in `<run>/pids`), deletes the run dir and the Go cache.
Failed runs keep logs and `screenshots/` (one PNG per open page and failed test).

## Specs

| File | Scenarios |
| --- | --- |
| `specs/10-core.test.mjs` | first run, company, sites, restricted user (server-side checks), employees (form, validation, CSV), payroll month (variables, net→brut, navette, payslip/print, close/reopen/copy), every export format, HR documents/templates/STC, dashboard totals, settings pages without console errors |
| `specs/15-guide.test.mjs` | fresh instance with first-visit tours opted in (`app.open({ guideTours: true })`; every other spec gets `radex.guide.autoTours = "off"`): wizard, overview tour from Suivant to Terminer (shown once), « Configuration de l’entreprise » progress, a site sub-checklist ticked from its CNSS affiliate and RIB, a manual step, the Sites page entry |
| `specs/20-backup-migration.test.mjs` | SQLite → PostgreSQL import at first start, `.paiebak` backup and restore (UI), legacy `.db` restore |
| `specs/30-sync.test.mjs` | relay group, 3-use join token, two-way sync (employees, settings, navette, monthly variables), revocation |
| `specs/32-sync-challenge.test.mjs` | three postes through the local relay (`make e2e SPEC=challenge`, about 6 minutes): document models and site identities set before the group, live refresh of an open list, five rounds of simultaneous edits of the same employees / settings / navette cell, months and leaves (deletes included), a letterhead logo far above one event, templates, site logo and site identity, deletes racing edits, a poste switched off and restarted, a relay restart on the same state, 250 employees and a full month of navette, a poste joining with its own data while the group is busy, a site created then removed, a member revoked. Each step waits for the postes to agree and, on failure, prints the diverging values and each poste's sync state |
| `specs/50-documents-pdf.test.mjs` | every HR document type, one payslip, the month batch and the ZIP saved as PDF through the dialog hook (valid header, trailer, page count); « Enregistrer en PDF » from the Documents RH page |
| `specs/40-updater.test.mjs` | tampered manifest refused, expired manifest « périmé », signed newer version « prête » (staged bundle checked, never installed) |
| `specs/55-exports-letterhead.test.mjs` | seeder `year` (3 sites, 12 closed months) + an open month: « Contrôler et exporter » in every format for all sites and one site (scope, files saved, status message, cancel); « En-tête et pied de page » editor (image, text box with a field, save) used by a generated PDF. `RADEX_SHOTS=<dir>` copies the screenshots and the PDF there |
| `specs/60-rebrand-migration.test.mjs` | a pre-rename `<config>/PaieMaroc` (cluster left running) is moved to `<config>/RadexPaieRH` on start; login, employee count and an edited record survive |
| `specs/65-new-features.test.mjs` | seeder `year` + open 2027-01: Talents & stagiaires (talent and stagiaire with convention dates, edit, onboarding step, report cards, attestation de fin de stage and lettre de recommandation saved as PDF, « Passer collaborateur » with a chosen matricule, second conversion refused, delete with confirmation); Paramètres › Modifications (rows or empty note, filter, « Actualiser », layout checks); SIMT 500 « Partie du mois » 1–15 (`J01A15`, lower total), Bordereau CNSS ignores the slice, 16 → 15 refused; top bar boxes unchanged on site/period switch at 1366×768 and payroll row actions inside the table at 1280×720 / 1366×768; busy button width; sidebar sign-out circle logs out |
| `specs/67-site-payroll.test.mjs` | seeder `year` + open 2027-01 + an empty site: « Préparer la paie » follows the site picker (counter, search, tiles, « Paie de … · site », empty site, « Tous les sites »; close-scope line without moving the buttons; « Contrôler »); payslip « Partie du mois » 15 jours from the 16th → 16–31 and 7 jours from the 8th → 8–14 (PreviewPayslip figures, 1–15 + 16–31 = monthly net); « Mois & clôtures » « Ouvrir les exports » / « Préparer la paie » open the selected month |
| `specs/66-pointeuse-discover.test.mjs` | a fake ZKTeco terminal (TCP framing in Node) behind `PAIEMAROC_E2E_DISCOVER_HOSTS`: `DiscoverAttendanceDevices` returns its serial number and model; « Rechercher sur le réseau » keeps its width, lists it, fills « Nouvelle pointeuse » without saving, then shows « Déjà ajoutée » after « Enregistrer » |
| `specs/70-perf.test.mjs` | performance (only `make e2e-perf`, see below) |
| `specs/80-resilience.test.mjs` | crashes, outages, soak (only `make e2e-resilience`, see below) |

## Performance & résilience

Two extra suites drive the same e2e build but are **not** part of `make e2e`
(run.sh skips `*-perf` / `*-resilience` specs unless their name is given):

```sh
cd paie-maroc
make e2e-perf                       # specs/70-perf.test.mjs (about 5 minutes + build)
make e2e-resilience                 # specs/80-resilience.test.mjs (about 9.5 minutes + build, 5-minute soak included)
SOAK_MINUTES=30 make e2e-resilience # longer soak (0 skips it)
PERF_UPDATE_BUDGETS=1 make e2e-perf # re-derive budgets.json from this run (× 1.5)
```

Both use their own Go cache (`$TMPDIR/paie-gocache-perf`, deleted at the end),
one browser, at most two app instances at a time, and accept the usual
options (`E2E_KEEP`, `E2E_REUSE_BUILD`, `E2E_IGNORE_SWAP=1` to bypass the memory
guard). Other knobs: `PERF_REPS` (repetitions, default 3), `PERF_SCALE`
(dataset factor; by default 1, or 0.5 / 0.25 when less than 2.5 GB / 1.2 GB of
memory is available — logged and written in the results), `E2E_PERF_RESULTS`
(results dir).

What is measured (`specs/70-perf.test.mjs`), with p50/p95 over the repetitions
and the RSS of the app and of PostgreSQL (postmaster + backends):

- cold start (app and cluster stopped → « Se connecter »; login → dashboard) at 0, 2000 and 5000 employees, first run (initdb);
- employees page (first row, all rows, search, scroll to the end, open/save a record);
- payroll: CalculatePayroll (2000 / 5000), ListPeriods, GetDashboard over 12 months, close/reopen, copy month, create a month;
- navette: SaveNavetteBulk 2000 × 26, list, apply to payroll; grid render, 100 keyboard moves and a 2000 × 26 paste on the rows the grid shows (500: `ListNavette` is capped, the results say so);
- 100 000 punches (seeded in SQL), journal page and month summary;
- exports (SIMT500, ISO 20022, Sage i7, CNSS control, livre, CNSS e-BDS), livre PDF, payslips PDF and ZIP (500 / 2000), 100 HR documents;
- `.paiebak` backup (time, size) and restore at 5000 employees;
- sync: 2000-employee initial push through the local relay (convergence time, events/s, upload KB/s, token bucket check: accepted bytes ≤ 5 × rate + rate × t, Retry-After honoured);
- UI: long tasks per page opened, interaction latency (Event Timing, per interaction, page opening included), JS heap (after a forced GC) and app RSS growth after visiting every page 10 times.

Each run writes `perf/results/<date>-perf.json` and `.md` (`<date>-resilience.*` for the other suite) (a table with the
budget, the previous run's value and the change in %; a same-day earlier run
is kept as `<date>-perf.previous.json`). Budgets live in `perf/budgets.json`,
keyed `<metric>@<dataset size>` so a scaled-down run is only compared with
budgets of its own size; they were derived from the maximum of three
calibration runs × 1.5 (floors 100 ms / 1 s / 10 MB; RSS varies by ±50 % between
runs with Go's GC). Throughput, counts and ratios are recorded without budget. The last test fails when a budget is exceeded.

`specs/80-resilience.test.mjs` (results in `perf/results/<date>-resilience.*`,
one line per scenario: pass / fail / gap):

| Scenario | Checks |
| --- | --- |
| kill -9 mid-save / mid-close-month (30 % and 70 % of its duration) / mid-CSV-import (12 000 rows) | restart works on the same data dir; no half-written record; a closed month has every snapshot; payroll totals unchanged; import keeps whole 5 000-row batches and a re-import completes |
| power loss (app and postmaster killed) | stale `postmaster.pid` does not block the next start |
| kill -9 PostgreSQL while the app runs | error text, app alive, whether it recovers without restart; restart recovers committed data |
| two instances on one data dir; writer holding locks during a start | no corruption; start not blocked by row locks (schema DDL skipped) |
| full export volume (8 MB RAM disk, `hdiutil`, detached in teardown; the data dir stays on the normal disk) and read-only data dir | readable error, no crash, no partial backup |
| relay down / 800 ms latency / flapping / wrangler restarted / 429 with Retry-After (fault-injecting proxy `lib/proxy.mjs`) | offline queue grows then drains, convergence, no duplicates, retry not before Retry-After |
| update server garbage / 500 / reset / never answers | error state, bindings stay fast, status shown in Paramètres |
| soak (`SOAK_MINUTES`) | random edits, navette, navigation, dashboard; every 30 s: Mois & clôtures total = calculation = dashboard, no console error, SQL consistency, app RSS growth bounded |

Helpers: `lib/perf.mjs` (timings, RSS, scaling, results/budgets), `lib/proxy.mjs`
(HTTP + WebSocket proxy: down, latency, injected 429, bytes per instance),
`seeder/` (Go, built by run.sh: bulk punches, one-site navette volume, a held
writer transaction, SQL consistency facts; it only connects to the cluster of
the data dir it is given).

Known noise ignored by the console check: the Wails dev overlay error
`Cannot read properties of null (reading 'nodes')`.
