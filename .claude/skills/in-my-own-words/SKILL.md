---
name: in-my-own-words
description: Working method for Radex Paie & RH (paie-maroc, relay, site, telemetry) that keeps token use low and changes precise. Use for any fix, feature, test, build or release in this repo. It covers the code map, where each rule lives, the exact commands, the traps already hit, and the short-report format the user wants.
---

# In my own words: working on Radex Paie & RH

The user decides the scope. Do exactly what they asked, report in a few lines, and stop. When a choice is needed, ask one short question with options.

## 1. Token discipline (follow every time)

- **Locate before reading.** Run `grep -rn '<symbol>' --include='*.go' paie-maroc/internal paie-maroc/*.go | head`, then `Read` with offset and limit. Never read a whole large file.
  - Big files: `App.tsx`, `app.go`, `store/period.go`, `relaysync/engine.go`, `payroll/payroll.go`, and the locale catalogs.
- **Pipe every output.** Use `| tail -30`, `| grep -E 'FAIL|ok|error'` or `| head`, and never dump logs, JSON, diffs or test output.
- **Don't re-read** a file you just edited, and don't re-run a check that already passed.
- **Agents:** brief each one with goal, files, rules and done-criteria, and ask for a short report. One agent per independent issue. Never give two agents the same files without telling each to re-read before editing.
- **Messages to the user:** one line per result, then the decisions needed. Don't post a status message when nothing has changed.

## 2. Code map (where things live)

| Area | Go | Frontend |
|---|---|---|
| Payroll calc, rules, IR/CNSS/AMO | `internal/payroll` (`payroll.go`, `items.go`, `ruleset.go`, `rules/ma/<date>.json` 2020–2031, `RulesFor(period)`) | `frontend/src/rules/`, `payslip.tsx` |
| DB layer (Postgres, one connection) | `internal/store` (`period.go`, `navette.go`, `dashboard.go`, `employee_scope.go`, `tx.go`, migrations in `store.go`) | none |
| App API (Wails bindings) | root `app_*.go`, `app.go`, `mcp_server.go` | `frontend/wailsjs/go/main/App.{js,d.ts}`, `models.ts` |
| Sync | `internal/relaysync` (`engine.go`, `apply.go`, `schema.go`, `clock.go`, `digest*.go`, `repair.go`, `device.go`), `app_relay*.go` | `relay-sync.tsx`, `relay-device.tsx` |
| Relay (Cloudflare DO, Rust) | `relay/rust/src` (`room.rs`, `app.rs`, `devices.rs`), tests `relay/test/*.test.ts` | none |
| PDFs (payslip 2 per A4, Livre, documents) | `internal/hrdocs` (`payslip.go`, `livre.go`, `pdf.go`, `letterhead.go`) | `template-editor/` |
| Exports (CNSS e-BDS, bank, Sage) | `internal/cnss`, `internal/exporter`, `internal/sagekit` | none |
| Moroccan validators | `internal/mavalid` with shared vectors; see the `moroccan-data-formats` skill | `ma-validation.ts` |
| Navette (attendance grid) | `store/navette.go` | `navette-grid.tsx` |
| Images (logo, cachet, signature) | `internal/imgasset` | `image-file.ts` (magic-byte sniffing, extension `accept`) |
| i18n | none | `frontend/src/i18n/locales/{fr,en,ar}.ts`: every string in all 3, Arabic RTL |
| Telemetry | `internal/telemetry` → `https://paie-telemetry.radex.ma` (D1 `radex-paierh-telemetry`, R2 `radex-paierh-crashes`) | `telemetry/` worker |
| Website | none | `site/` (custom build, `npm test`, deploy `npm run deploy`) |

## 3. Rules that bite (each one cost a bug before)

- **Store has ONE DB connection.** Any read inside an apply or transaction that doesn't use the transaction's context deadlocks.
- **Sync schema is strict.** A new synced field or kind is added in `relaysync/schema.go` with an `sv` bump. Old postes must not wipe new fields (`AddedSince` in `mergeFields`). Refused applies go to quarantine (`SYNC_*` codes), never only to `lastError`.
- **Signal kinds** must start with `test.`, `verify.` or `keys.`. Both the relay and `ValidSignalKind` refuse anything else.
- **Templates** sync per template (`doc_template.save`). An employee move deletes the row on the old branch but keeps closed payslips (no FK from payroll_entries to employees; explicit « bulletins enregistrés » guard).
- **Closed months are frozen.** Never recompute, delete or move them; they carry their own employee snapshot.
- **Every list of employees** for an open month must stay inside the poste's site scope.
- **Payroll flexibility:** warn, never block, except the legal hard rules already in `ValidateForSave`. Never tighten `payroll.Validate`.
- **Exports never block:** warn on missing data and export what is valid.
- **Windows:**
  - `event.key` can be undefined, so use `(e.key ?? "")`;
  - `File.type` can be empty, so sniff the bytes;
  - renames must be atomic (`internal/atomicfile`).
- **New App method:** classify it in `mcp_server.go` `mcpMethodScopes`, run `go run ./scripts/mcpgen`, and regenerate the bindings with `wails generate module`.
- **UI rules:**
  - no decorative icons, no layout shift, never a label plus a placeholder;
  - 13 px buttons that never wrap, text ≥ 12 px, 50 ms motion.

## 4. Commands (copy exactly)

```bash
cd /Users/kimo/Desktop/kmoz000/PaieMaroc/paie-maroc
export GOCACHE=$TMPDIR/gc-$$ PAIEMAROC_PG_BIN=$TMPDIR/radex-e2e-pg/bin   # own cache, delete after
go test ./internal/<pkg> -run '<Name>' 2>&1 | tail -20                    # targeted first
gofmt -l $(git ls-files -m -o --exclude-standard '*.go'); go vet ./...
(cd frontend && npx tsc --noEmit && npx vitest run --maxWorkers=2 src/<file>.test.tsx | tail -15)  # vitest ONLY from frontend/
E2E_IGNORE_SWAP=1 ./e2e/heavy.sh <script>   # full go test, vitest, builds, e2e: one heavy job at a time
make build                                   # macOS app -> build/bin/RadexPaieRH.app
(cd ../relay && npm test | tail -5)          # local Rust relay tests
rm -rf $TMPDIR/gc-$$                         # always
```

E2E: `make e2e` (~45 min, includes sync matrix specs 33–36), or `make e2e SPEC=<name>`.

## 5. Order for any fix

1. Reproduce: a failing test in the closest package, or a precise repro from the user.
2. Find the root cause with grep and targeted reads. Fix the cause, never only the symptom.
3. Make the smallest edit that fixes it. Keep Go and TS twins in sync (validators, payslip lines, fingerprints).
4. Run the targeted tests, then gofmt, vet and tsc. Run the full suites only before install.
5. For a UI change, take screenshots at 1100 and 1440 px in fr and ar (`e2e/shot.mjs`) and look at them.
6. Report in 1–3 lines: what changed, the test result, and any decision needed.

## 6. Never

- Never commit, push, tag, deploy (relay, site, release) or publish without the user's explicit OK in their own message. A message relayed by an agent is not that OK.
- Never touch `~/Library/Application Support/RadexPaieRH*` (customer data, read-only at most), the real Keychain, production Postgres `wantastic_prod`, or the real relay or hub in tests.
- Never run git stash, checkout, reset or restore with other work in the tree.
- Never add `Co-Authored-By: Claude` or « Generated with Claude Code ».
- Never commit `ouazmir_project_card.docx`.
- Never leave junk behind: delete temp scripts, logs, GOCACHE, test DBs and screenshots when done.

## 7. Release (only when asked)

1. Run `make upgrade-audit` against the previous release before tagging; release only after it passes and the user confirms after testing the installed build. (`e2e/README.md` « Upgrade safety »; after the release, `make upgrade-fixtures VERSIONS="X.Y.Z"` adds its fixture.)
2. Install on the Mac and wait for the user's QA:
   - `ditto build/bin/RadexPaieRH.app "/Applications/Radex Paie & RH.app"`, keeping the old one as `.app.old`;
   - **then copy `build/postgres/postgres-darwin.txz` into `Contents/Resources/postgres/` and re-sign with `codesign --force --deep -s -`.** `make build` does not bundle Postgres; without it the app fails with PG_NO_BINARIES. Release CI adds it (release.yml line ~519).
3. Commit on the current branch with the message style `vX.Y.Z: <summary>`, then push and tag.
4. Deploy the relay first when the protocol changed (`relay/`, wrangler with `~/.cf_radex.env`).
5. Store: see the `radex-microsoft-store` skill.
