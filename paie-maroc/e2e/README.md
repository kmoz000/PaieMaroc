# Radex Paie & RH end-to-end suite (local only)

Full-stack tests on this Mac: the real Go backend, a fresh bundled PostgreSQL
17 cluster per instance, the React UI driven in headless Chrome, the sync relay
Worker run locally, and a fake update server. Nothing touches
`~/Library/Application Support/PaieMaroc` (or `RadexPaieRH`), the launchd service or the network.

## Run

```sh
cd paie-maroc
make e2e                      # everything (about 45 minutes with the sync matrix 33–36, build included)
make e2e SPEC=sync-matrix     # only the sync matrix (specs 33–36, about 30 minutes)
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

Layout gate (`specs/95-layout.test.mjs`, part of `make e2e`): the inspector
(`frontend/scripts/layout-inspect.mjs`) runs on the real-backend screens and,
through `npm run audit:layout`, on every page and open state of the browser
demo, at 1024×640, 1100×700, 1120×720 (main.go minimum), 1280×800, 1366×768,
1440×900, 1920×1080, OS scaling 125 % / 150 % (smaller CSS viewport and
devicePixelRatio), in French and Arabic, light and dark,
sidebar open and collapsed. It fails on: horizontal page scroll (or vertical
scroll of the signed-in shell), anything sticking out of the window where
nothing scrolls, clipped controls, controls spilling out of their panel,
dialogs larger than the window or whose header / actions scroll away,
floating layers (lists, calendars, menus, bubbles, toasts) outside the window
or cut by a scrolling box, ellipsized text with no full value (title, label or
the shared hover title of `truncation-title.ts`), tables taller than their
scroller without a sticky header, and text below 12 px. At 1024×640 and
1440×900 it also opens the first, last, lowest and inline-end-most date
picker, select, combobox and info bubble of each screen. `--no-sweep` skips
that in a quick demo run. The demo audit runs French and Arabic in two pages
at once, measures dark mode on the same opened state (at 1024×640 and
1440×900) and measures a state whose screen is identical to an earlier one only
once (about 12 minutes; the whole spec about 25).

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
| `PAIEMAROC_E2E_DIALOG_DIR` | file dialogs answer without a human: `next-save` / `next-open` files hold the next answer (`next-open` may list several paths, one per line, for multi-file pickers such as « Ajouter un document »; every picker goes through `App.PickFiles`, so specs answer it with `app.answerOpen(path)` and click the button); saves default to `<dir>/<default file name>`. `PAIEMAROC_E2E_NATIVE_DIALOGS=1` shows the real dialogs instead (e2e/native) |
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
| `specs/33-sync-matrix-clones.test.mjs` | sync matrix 1/4 (about 11 minutes): three clones of one site (one with its clock in Pacific/Kiritimati, UTC+14) through the local relay behind `lib/proxy.mjs`. Every synced kind created, edited and deleted from every poste: employees, photos, navette (half-day codes P/ABS, P/CGE, P/CGS, P/MAL included, same counts and prorated pay everywhere), months (create, pay variables, close, read-only, reopen, delete) and payroll totals, sites, site logo and identity, letterhead logo / stamp / signatures, templates, settings, numbering scheme, leaves, talents and onboarding, annual reminders, punches, accounts by owner order; seeded history (leaves and punches from before the group); last writer wins on the UTC origin time in both directions; the same fields on three postes at once; field-level merge; delete against edit; a 330-edit burst; hourly pay (`HourlyPayStatus` open once every poste said `verify.poste_hello`, an hourly employee's gross equal everywhere, blocked while a poste whose hellos the proxy swallows is in the group) |
| `specs/34-sync-matrix-sites.test.mjs` | sync matrix 2/4 (about 7 minutes): a Siège and two branch sites (AGADIR, MARRAKECH), then a clone of the Agadir branch. Each branch holds exactly the Siège's data projected on its site plus the common domain (no record of another branch); Siège edits reach one branch only; branch writes reach the Siège; writes outside the branch's site refused; an employee moved between branches (old branch keeps its closed payslips, same gross, preview and PDF), no quarantined change; letterhead, templates (edited by branch admins, also at the same moment), settings, site identities, months closed with each site's pays; last writer wins across ranks; field merge between Siège, branch and clone; a 300-edit burst |
| `specs/35-sync-matrix-resilience.test.mjs` | sync matrix 3/4 (about 5 minutes): a poste switched off with queued edits while another makes 150 edits; the relay restarted in the middle of a 300-edit stream; a poste killed (kill -9) while it receives; edits queued on two postes with sync off (merge, newer same-field edit wins, compaction); restore of a backup or snapshot refused in a group; join with « Migrer »; leave, restore outside the group, rejoin with « Repartir »; a late joiner receiving closed, reopened and re-closed months |
| `specs/36-sync-matrix-faults.test.mjs` | sync matrix 4/4 (about 6 minutes), through `lib/proxy.mjs`: the answer to POST …/events lost after the relay took it (month close / reopen applied once); a poste closed (SIGTERM) and killed (kill -9) while receiving a large letterhead cut into blob.chunk slices (complete after a restart); a poste whose clock is 5 minutes behind then ahead (`lib/clock-skew.c`, a `DYLD_INSERT_LIBRARIES` interposer built with clang at run time; skipped without clang) syncs or names the clock |
| `specs/37-sync-mcp.test.mjs` | sync driven through MCP (`make e2e SPEC=37-sync-mcp`): two postes on the local relay (B joins by device ID), MCP over HTTPS with each instance's own CA (`lib/mcp-client.mjs`: JSON-RPC, bearer key, Retry-After on 429), admin / write / read keys. Through the MCP tools of A and B, alternating and concurrently: settings (field merge, seniority default), sites, employees (create, edit, move, delete), primes and variables, navette with half days, leaves, months created / closed / reopened / deleted, templates, employee documents (PDF, PNG), hourly and daily pay and the « Aucun » rest day; same-field conflicts (last writer wins), relay restart, B restarted (MCP refused until signed in). Each step settles through the OTHER poste's read key, with no quarantined change and no sync error. Security: missing / invalid / revoked key, Origin and Host, TLS only, read key cannot write, write key cannot manage, admin accounts refused, files confined to the MCP folders, exports identical on both |
| `specs/50-documents-pdf.test.mjs` | every HR document type, one payslip, the month batch and the ZIP saved as PDF through the dialog hook (valid header, trailer, page count); « Enregistrer en PDF » from the Documents RH page |
| `specs/40-updater.test.mjs` | tampered manifest refused, expired manifest « périmé », signed newer version « prête » (staged bundle checked, never installed) |
| `specs/55-exports-letterhead.test.mjs` | seeder `year` (3 sites, 12 closed months) + an open month: « Contrôler et exporter » in every format for all sites and one site (scope, files saved, status message, cancel); « En-tête et pied de page » editor (image, text box with a field, save) used by a generated PDF. `RADEX_SHOTS=<dir>` copies the screenshots and the PDF there |
| `specs/60-rebrand-migration.test.mjs` | a pre-rename `<config>/PaieMaroc` (cluster left running) is moved to `<config>/RadexPaieRH` on start; login, employee count and an edited record survive |
| `specs/65-new-features.test.mjs` | seeder `year` + open 2027-01: Talents & stagiaires (talent and stagiaire with convention dates, edit, onboarding step, report cards, attestation de fin de stage and lettre de recommandation saved as PDF, « Passer collaborateur » with a chosen matricule, second conversion refused, delete with confirmation); Paramètres › Modifications (rows or empty note, filter, « Actualiser », layout checks); SIMT 500 « Partie du mois » 1–15 (`J01A15`, lower total), Bordereau CNSS ignores the slice, 16 → 15 refused; top bar boxes unchanged on site/period switch at 1366×768 and payroll row actions inside the table at 1280×720 / 1366×768; busy button width; sidebar sign-out circle logs out |
| `specs/67-site-payroll.test.mjs` | seeder `year` + open 2027-01 + an empty site: « Préparer la paie » follows the site picker (counter, search, tiles, « Paie de … · site », empty site, « Tous les sites »; close-scope line without moving the buttons; « Contrôler »); payslip « Partie du mois » 15 jours from the 16th → 16–31 and 7 jours from the 8th → 8–14 (PreviewPayslip figures, 1–15 + 16–31 = monthly net); « Mois & clôtures » « Ouvrir les exports » / « Préparer la paie » open the selected month |
| `specs/66-pointeuse-discover.test.mjs` | a fake ZKTeco terminal (TCP framing in Node) behind `PAIEMAROC_E2E_DISCOVER_HOSTS`: `DiscoverAttendanceDevices` returns its serial number and model; « Rechercher sur le réseau » keeps its width, lists it, fills « Nouvelle pointeuse » without saving, then shows « Déjà ajoutée » after « Enregistrer » |
| `specs/70-perf.test.mjs` | performance (only `make e2e-perf`, see below) |
| `specs/80-resilience.test.mjs` | crashes, outages, soak (only `make e2e-resilience`, see below) |

Sync matrix (33–36): every step ends with `settle` (`lib/sync-matrix.mjs`):
every poste online, sync on, nothing pending, at the relay head, then a full
dump of each poste (every synced kind, images hashed, poste-local fields left
out; a branch compared with the Siège's dump projected on its sites) equal and
unchanged for 8–10 s. A failure prints the diverging lines, each poste's sync
state and the end of its log. They run in `make e2e`; `lib/proxy.mjs` can also
swallow one kind of signal (`dropSignals`) or the answer to an event post
(`dropEventAnswers`).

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

## Upgrade safety (`make upgrade-audit`)

Every release must pass it against the previous release before tagging: it
proves an update cannot break postes already running at clients. N is the
working tree (built as `UPGRADE_NEW_VERSION`, default N-1 + 1 patch), N-1 the
newest `v*` tag (`UPGRADE_PREV`), N-2 the tag before (`UPGRADE_PREV2`, `none`
skips it). Old versions are built from their tag with `git archive` (the tree
is never touched) as `-tags dev,e2e` binaries, never from the downloaded
release (a production build would use the real data folder, Keychain and
update bucket); they serve the working tree's frontend and are driven through
their own Go bindings.

```sh
cd paie-maroc
make upgrade-audit                     # all four parts (about 7 minutes, builds included)
make upgrade-audit-db                  # 1. data dirs of past releases
make upgrade-audit-mixed               # 2. mixed-version sync group
make upgrade-audit-update              # 4. auto-update N-1 → N
make upgrade-audit-package UPGRADE_TAG=v0.5.33   # 3. release packages (no build)
make upgrade-fixtures VERSIONS="0.5.34"           # after a release: its fixture
```

The fixtures stay local (git-ignored: they hold throwaway test passwords and
keys). On a fresh checkout run `make upgrade-fixtures` once (0.5.28 onwards).

Options: `UPGRADE_KEEP_BUILDS=1` keeps `$TMPDIR/radex-upgrade-builds` for the
next run, `UPGRADE_FIXTURES=0.5.31,0.5.33` limits part 1, `E2E_KEEP=1`.
Everything else is deleted at the end (run dir, builds, own `GOCACHE`).

1. **DB upgrade** (`upgrade/specs/1-db.test.mjs`). `upgrade/fixtures/<v>.tar.xz`
   is the data dir a poste of version `<v>` leaves (made once by
   `upgrade/fixture.mjs` with that version's binary and seeder: admin
   `upg.admin` and manager `upg.gestion`, 3 sites and 12 closed months of
   2026, 2026-12 reopened with navette codes and a changed pay, a modified
   template, letterhead with logo / stamp / signature, a site logo and
   identity, an employee photo, settings, a leave, a talent, a punch, a sync
   group on the local relay then sync paused; the cluster stopped cleanly and its recycled WAL
   segments dropped, 5–6 MB each, about 32 MB for 0.5.28–0.5.33) and `<v>.expected.json.gz` what that
   version read from it. The new build opens each in place and must: not show
   the first-run screen, take the pre-upgrade backup and move the version
   marker, accept both logins, keep users/roles/sites, the sync membership and
   cursor (`relay_cursor`, read by `seeder inspect`), every record (fields
   added since are allowed), tables added since answering, the payroll totals
   per month and site (2026-12 recomputed, closed months frozen) and the
   SIMT 500 / ISO 20022 / CSV files of 2026-06 and 2026-12 byte for byte
   (their dates come from the execution date, the 28th, not the clock). A difference that is intended goes in `upgrade/accepted-diffs.json`
   with its reason (`version`: `"0.5.30"`, `"<=0.5.32"` or `"*"`; `section`,
   `kind`, `match` regex); never regenerate a fixture to get green.
2. **Mixed versions** (`2-mixed.test.mjs`): N-1 owns a group on the local
   relay, N and N-2 join; employees, photo, navette, pay, site with logo and
   identity, settings, template, letterhead with logo / stamp / signature,
   leave, talent and punch changed from each version in turn,
   months created / closed / reopened from each; after every round all postes
   at the relay head, the same dump, no sync error, no quarantined change
   (`RelayQuarantinedCount`, from 0.5.33). Then N uploads two employee
   documents, one of 2 MB (kinds the old postes do not know:
   `employee_document.save`, `blob.site_chunk`): they pass them without error
   or quarantine; N-1 is then « updated » (its binary swapped for N on the
   same data dir) and must catch both up (same size and sha256). Not covered
   across versions: matricule scheme, reminders, onboarding, month delete,
   accounts (sync matrix 33–36 covers them within one version).
3. **Packages** (`upgrade/package-check.sh`, read only, nothing launched):
   `--local build/bin/RadexPaieRH.app` (`make build` has no Postgres archive:
   a warning), `--installed "/Applications/Radex Paie & RH.app"`, and with
   `UPGRADE_TAG` the GitHub assets: SHA256SUMS, the .dmg mounted read-only
   (Info.plist version = tag, version string in the executable, complete
   `Contents/Resources/postgres/postgres-darwin.txz` (bin/postgres, initdb,
   pg_ctl, postgres.bki), `codesign --verify --deep --strict`), the .deb
   (control version, `/usr/lib/radex-paierh/postgres/postgres-linux-x86_64.txz`),
   the Windows Setup.exe (Authenticode block present; its NSIS content only
   with 7-Zip `7zz`; signature validity only on Windows). `--manifest
   <dist/stable/manifest.json>` checks the signature with the embedded key,
   version = tag, and that the macOS entry's sha256/size equal the canonical
   tar of the .app inside the .dmg; `--payload-dir` checks every referenced
   file. The live update bucket is never read.
4. **Auto-update** (`4-update.test.mjs`): N-1 runs from a temp
   `Radex Paie & RH.app` with a temp data dir; `e2e/updateserver -payload-exe
   <N binary>` offers N signed with a throwaway key; N-1's updater downloads,
   verifies and stages it; N-1's own `Swapper.ApplyPending` (`upgrade/swaptool`,
   compiled from N-1's tag) applies it. Only the relaunch is not the real one:
   `open -n` (LaunchServices) would start the bundle without the test
   environment, on the real data folder (and LaunchServices refuses agent
   sessions, error -54), so the suite starts the swapped executable itself.
   Then: same data and users, no first run, settings kept, PostgreSQL up,
   `updates/state.json` applied + healthy, pre-upgrade backup present.

Mac only: parts 1, 2 and 4 drive macOS builds; Windows (MSIX / NSIS update,
WebView2) is covered by `make e2e-windows` on the PC. Not in release CI: the
suite needs old builds, the local relay (wrangler + workerd) and a Mac.

## Mac ↔ Windows (real cross-machine sync)

`e2e/cross/run.sh` syncs a COPY of a real backup from this Mac into a clean dev
install on the Windows test PC, through a local relay on the LAN, and drives
both apps with developer tools.

```sh
cd paie-maroc
e2e/cross/run.sh dry                                   # Mac side only + PC preflight (no PC change)
WIN_HOST=10.255.255.55 WIN_USER=argon WIN_PASSWORD=… e2e/cross/run.sh full
e2e/cross/run.sh clean                                 # screenshots/report, dead run dirs, the PC's dev profile
```

Options: `WIN_HOST` (10.255.255.55), `WIN_USER` (argon), `WIN_PASSWORD` (optional, key auth
otherwise; given to ssh/scp through `SSH_ASKPASS` only), `CROSS_BACKUP` (default
`~/Downloads/RadexPaieRH-sauvegarde-2026-12-19.paiebak`), `CROSS_LAN_IP` (default: the Mac's
address on the route to `WIN_HOST`), `CROSS_RELAY_PORT` (8790), `CROSS_SETTLE_MIN` (15),
`CROSS_KEEP=1` (keep logs, never data), `CROSS_KEEP_WIN=1` (keep the PC's dev profile),
`WINCTL_TOKEN_FILE` (`~/.radexpaierh-winctl-token`). It re-runs itself under `e2e/heavy.sh`.

What it does:

1. **Run dir** `$TMPDIR/radex-cross.XXXXXX` (0700): the backup is copied there first and only the
   copy is restored. Everything with data (copy, restored cluster, relay state, safety backups,
   join token) is deleted on exit. The scenario prints counts, states and timings only, never a
   record. Screenshots and `report.txt` go to `$TMPDIR/cross` (screenshots show data;
   `run.sh clean` deletes them).
2. **Builds** from an rsync snapshot of the tree (own `GOCACHE`, deleted after): frontend with
   Vite, Mac binary `go build -tags dev,e2e`, Windows binary
   `wails build -platform windows/amd64 -tags e2e -devtools -s -skipbindings` (embedded assets,
   real WebView2 window; `dev` is not used for Windows, it conflicts with Wails' `production`
   tag), `winctl.exe`, and the pinned `postgres-windows-x86_64.txz`
   (`scripts/fetchpostgres`, cached in `$TMPDIR/radex-cross-pgwin`).
3. **App release proof**: a throwaway Ed25519 release key is generated per run and injected into
   both builds (`-X internal/relaysync.releaseKid/releaseSeed`); its public key goes into the local
   D1 `app_releases` and `app_proof_required` is set to 1, so the local relay checks the proof as
   production would.
4. **Relay** (`cross/relay-lan.mjs`): `wrangler dev --local --ip <LAN IP> --port 8790
   --local-upstream <LAN IP>:8790 --persist-to <run>/relay/state`. Never `--remote`, no Cloudflare
   credentials. The relay URL needs no new override: the group is created with
   `RelayCreateGroup({ relayUrl })` (the « Relais » field of the UI) and the join token carries it
   to the PC (`checkSyncTransport` accepts `http://` on private addresses).
   **Firewall**: the macOS application firewall is on; `workerd` must accept incoming connections
   (allow it in the prompt, or System Settings › Network › Firewall › Options). The PC preflight
   (`cross.ps1 -Action probe`) checks that the PC reaches the relay.
5. **Mac instance** (the usual harness: real Go backend, its own PostgreSQL in the run dir, UI in
   Chromium; WKWebView cannot be driven over CDP): `RestoreDatabase` of the copy, then
   `cross/sandboxadmin` (refuses any data dir outside `$TMPDIR/…radex-cross…`) adds the
   `cross.mac` admin with a per-run random password, because the backup's own passwords are not
   known, and disables time clocks in the copy. MCP is switched off in the copy, telemetry goes
   to a closed local port (`RADEXPAIERH_TELEMETRY_URL`), the updater is off (`e2e` tag).
6. **PC dev profile** (`windows/cross.ps1`, copied each run), never a real install:
   `%LOCALAPPDATA%\RadexPaieRH-dev\` with `app\RadexPaieRH-dev.exe` (+ `app\postgres\` archive),
   `data\` (`RADEXPAIERH_DATA_DIR`: the cluster stays inside), `webview\`
   (`WEBVIEW2_USER_DATA_FOLDER`), `inbox\` (images for the file dialog), `winctl\`. PostgreSQL on
   port 55491. « Clean » = stop the processes whose path is under that folder, then delete it
   (plus `%APPDATA%\RadexPaieRH-dev.exe`). The app is started by a scheduled task with `/IT`
   (`launch.cmd`) so it runs on the signed-in user's desktop. A process started from SSH would not
   be visible to the screen or to winctl. Its env includes
   `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=--remote-debugging-port=9222` and
   `PAIEMAROC_E2E_SHOW_WINDOW=1`.
7. **Driving the PC** (`lib/windows.mjs`): SSH tunnel `127.0.0.1:19222 → PC:9222`,
   `chromium.connectOverCDP`, and a view with the harness API (`call`, `nav`, `reload`, `shot`),
   so `lib/sync-matrix.mjs` `dump()` runs on both sides. winctl (`windows/winctl.sh`) handles the
   native dialogs. If no winctl server answers, the rig copies `winctl.exe` and the token into the
   dev profile and starts it on the desktop through a scheduled task.

Scenario (`cross/mac-windows.mjs`), every step PASS/FAIL in `report.txt`:

- the relay checks the app proof; the Mac restores the copy, signs in as `cross.mac`, creates the PC's
  account `cross.win`, checks the cachet/signature UI flow (`setInputFiles`), then creates the group on
  the LAN relay and issues a join token. The device-ID join (`/v1/devices/claim`, `relaysync.ClaimDevice`)
  has no App binding yet, so the rig joins with the token;
- `full` only: wipes and installs the PC profile; launches the app; first-run admin `cross.winlocal`;
  `RelayJoin` (mode `replace` « Repartir » when `RelayJoinPreview.needsChoice`); both postes quiet at
  the same head and full dumps equal for 6 s (differences are reported as section names and counts);
- employee created and edited on each side, checked on the other;
- on the PC, « Paramètres société › Cachet et signatures »: a cachet PNG and a new signatory's
  signature JPG picked through the **real Windows file dialog** (CDP click on the label, winctl types the
  path and Enter, desktop screenshot of the dialog); the same image digests must reach the Mac;
- 30 employees created on the Mac, the PC app stopped after the 10th and relaunched; all 30 present
  and dumps equal;
- final full-dump convergence; the PC's dev profile is wiped (unless `CROSS_KEEP_WIN=1`).
- clock skew PC − Mac is measured over SSH at the start and the end. The relay drops signed requests
  more than ±120 s off (silent 404), and sync ordering is last-writer-wins on UTC timestamps, so the
  report explains the impact (fix with `w32tm /resync` on the PC). Preflight fails above 60 s.

Requirements on the PC: OpenSSH server reachable from the Mac, a user signed in on the desktop,
WebView2 runtime, and the Mac's LAN IP reachable on the relay port. The preflight reports each one.
