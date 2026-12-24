# Handoff — 2026-12-24

## State

| Item | Status |
|---|---|
| App | **v0.5.33** released (commit `91bb6c0`, tag `v0.5.33`). CI release run 51501513163 green: macOS, Windows, Debian, publish, R2 auto-update, paie-dl. Manifest `https://paie-updates.radex.ma/stable/manifest.json` = 0.5.33. |
| Relay | **V3.11** deployed (`bc419e17-4a29-4d7b-8b08-71e0e2ea4002`). D1 migration `0005_devices.sql` applied. Rollback: `d958a7bb-a025-4ea9-af74-d70cac6e91b1`. |
| Website | Deployed (`2f1bc68b-5235-4b74-ad08-efb9e5c70891`). https://paie.radex.ma shows 0.5.33 and IR 2027. |
| Mac | Final build in `/Applications/Radex Paie & RH.app` (Postgres archive copied in, ad-hoc signed). Previous: `Radex Paie & RH.app.old` (0.5.32). |
| Branch | `golang`, clean. `ouazmir_project_card.docx` is untracked: never commit it. |

## What shipped in 0.5.33

- Sync: strict versioned schema (sv 2) with quarantine, anti-entropy digests and repair, clock-skew tolerance.
- Join by machine ID with a 9-digit check code (relay `/v1/devices/*`), no invitation tokens.
- Employee move between branches: the old branch deletes the row and keeps closed payslips.
- Document templates sync one by one (`doc_template.save`), with legacy whole-set emit for 0.5.x postes.
- Payroll: IR 2027, half days in the navette (P/A, P/C, P/S, P/M), hourly pay (gated until every poste is ≥ 0.5.33), CNSS days from presence.
- Documents: built-in payslip two per A4, no entête, legal mentions only; Livre de paie without entête; built-in payslip shown read-only in Modèles.
- Windows: image picker fix, keyboard crash fix. Legacy WireGuard token field removed.
- Tests: sync e2e matrix (specs 33–36), all green before release.

## Known limits

- An old 0.5.x poste saving a template within ~3 s of a new poste can still win that template.
- Live relay smoke test was inconclusive (no traffic during a 45 s tail).
- Published packages were not opened to confirm the Postgres archive (sizes match 0.5.32).

## Open decisions (owner)

1. Date de délivrance on the payslip: add it, and which date?
2. Warn when the employer CNSS affiliation or a hire date is missing?
3. Editable payslip template (new blocks, design picker)?
4. Remove the legacy « Générer un jeton » token join completely?
5. Setup checklist: make the sync step relay-only and drop `HasSyncToken`?
6. Hourly pay: keep default hours on the fiche?
7. Older items: sync-error telemetry (codes only), hidden source maps, Mac↔Windows cross test (needs the PC), Microsoft Store submission (owner clicks Submit), `npm run indexnow` for the site.

## How to work here

See `.claude/skills/in-my-own-words/SKILL.md` (code map, commands, rules, release steps).
