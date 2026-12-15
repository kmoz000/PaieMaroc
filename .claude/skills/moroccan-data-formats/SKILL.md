---
name: moroccan-data-formats
description: Reference formats, lengths, checksums, normalisation and legal sources for Moroccan identifiers and payroll inputs (ICE, IF, RC, taxe professionnelle, CNSS affiliation/immatriculation, CIMR, CIN, RIB, phone, postal code, dates, ages, hours, SMIG, amounts). Use when adding or changing any input, validator, import, export or seed data in Radex Paie & RH (paie-maroc).
---

# Moroccan data formats (Radex Paie & RH)

One rule, two implementations, shared test vectors. Change all three together:

- Go: `paie-maroc/internal/mavalid` (`mavalid.go`). It is a leaf package: `exporter.RIBKey`/`ValidRIB` and `payroll.ValidCheckNumber` delegate to it.
- TS: `paie-maroc/frontend/src/ma-validation.ts`. It has the same function per rule and the same French messages.
- Vectors: `paie-maroc/internal/mavalid/testdata/vectors.json`. They are run by `mavalid_test.go` and by `ma-validation.test.ts`.

Conventions:
- Every validator returns the normalised value and a French error.
- Empty input is valid; the caller decides what is mandatory.
- Normalising means trim and remove separators (spaces including NBSP, `-`, `.`). Letters are upper-cased where they exist.
- The UI normalises on blur, shows the error inline and blocks submit.
- The server re-checks on every save path and prefixes errors `field: message`.

## Where the rules are enforced

| Entity | Go (save paths) | UI |
|---|---|---|
| Company | `store.CompanySettings.Normalize/Validate` (App, relay, demo seeds) | `validateCompanySettings` (settings page, first-run wizard) |
| Site | `store.SaveSite` → `validateSiteIdentity` (App, relay, seeds) | `validateSiteDraft` (Sites page); `checkCNSSAffiliate`/`checkRIB` (setup-checklist site dialog) |
| Employee | `payroll.ValidateForSave` (`SaveEmployee`, `SavePeriodEmployee`), CSV import (CIN, CNSS length, RIB key when a RIB is given — the RIB is optional: cash / cheque pay, `payroll.ValidateIdentityFields`: foreign document, exit after hire) | `validateEmployee` (employee dialog) |
| Letterhead | `hrdocs.Letterhead.Validate` (e-mail only; phone is free print text) | `checkEmail` (letterhead section; blocks the settings save) |

`payroll.Validate` (calculation) stays lenient on purpose: data saved before a rule existed must still load, calculate and be correctable. Never move save-time rules into it.

## Identifiers

| Field | Format and length | Key | Normalise | Source / status |
|---|---|---|---|---|
| **ICE** (Identifiant commun de l'entreprise) | 15 digits: 9 entreprise + 4 établissement (0000 = siège) + 2 clé | Whole number mod 97 = 0, so clé = 97 − (first13 × 100 mod 97) | Digits only | ice.gov.ma guide, art. 145 CGI (mandatory on invoices). The algorithm is **empirical, not published by DGI**: all 100 real ICEs in python-stdnum `tests/test_ma_ice.doctest` pass, plus 1 from a public invoice. Enforced. |
| **IF** (identifiant fiscal) | Digits, 1–10 (usually 7–8) | None known | Digits | DGI. Length **à confirmer** (no official spec found). |
| **RC** (registre de commerce) | The number, optionally with the tribunal ("512347 Casablanca"). Letters, digits, spaces and `. / - ' ° :`; at least one digit; ≤ 40 characters | None | Collapse spaces | OMPIC / tribunal de commerce. Number length **à confirmer**. |
| **Taxe professionnelle** (ex-patente) | Digits, 1–10 (usually 8) | None known | Digits | Fiscalité locale (DGI/communes). Law reference and length **à confirmer**. |
| **CNSS affiliation** (employer) | 7 digits (width of the affiliate field in the e-BDS records parsed by `internal/cnss/bds.go`) | Probably the CNSS key below (the e-BDS reader `internal/cnss` checks it). **Not enforced at save, à confirmer**: the year-demo affiliate 7452136 fails it. | Digits | In-repo e-BDS implementation; official CNSS spec **à confirmer**. |
| **CNSS immatriculation** (employee) | 9 digits; empty means a new entrant (declared as 000000000); 999999999 means main-d'œuvre occasionnelle | **None enforced.** The weighted key (1,2,1,2…, (10 − sum mod 10) mod 10) once used here rejected 34 of 38 genuine numbers from real employer files (2026-12), and Luhn, mod 11 and mod 7 scored at chance level too: no public key is confirmed. | Digits | CNSS / damancom. The 9 digits are confirmed by several guides. Enforced: length only, at save, CSV import and e-BDS. |
| **CIN / CNIE** | 1–2 letters then 3–8 digits (deliberately lenient; exact CNIE shape **à confirmer**) | None | Remove spaces and dashes; upper-case | DGSN. Required for **Moroccans only** (nationality empty or Moroccan); a foreign worker may leave it empty and gives a passport or a carte de séjour instead. What the e-BDS expects in the CIN column for a foreign worker is **à confirmer** (it is left empty). |
| **Passeport** (foreign worker) | Letters and digits, 5–20, at least one digit (ICAO 9303 MRZ field is 9 characters; national formats vary — **à confirmer**) | None checked (the MRZ check digit is not on the data page number) | Remove separators; upper-case | ICAO Doc 9303. Validator `mavalid.Passport` / `checkPassport`. |
| **Carte de séjour** (carte d'immatriculation des étrangers) | Letters and digits, 4–20, at least one digit (format not published — **à confirmer**) | None known | Remove separators; upper-case | DGSN (loi 02-03). Validator `mavalid.ResidenceCard` / `checkResidenceCard`. Expiry date optional (AAAA-MM-JJ); an expired document is a « à compléter » notice. |
| **Nationalité** | Free text with suggestions; empty, « Marocaine », « Maroc », « MA » … mean Moroccan (`payroll.Employee.IsMoroccan`) | — | Trim | App rule. |
| **CIMR** matricule | Letters and digits, ≤ 20 | None | Remove separators; upper-case | Format not published, **à confirmer**. |
| **Mutuelle** n° | Letters, digits, `-` and `/`, ≤ 30 | None | Remove spaces; upper-case | Specific to each insurer. |
| **RIB** | 24 digits: banque 3 + ville 3 + compte 16 + clé 2 | Clé = 97 − (first22 × 100 mod 97), i.e. the whole number mod 97 = 0. IBAN = `MA` + 2 check digits + RIB (28 characters) | Digits | Bank Al-Maghrib RIB standard. The algorithm is the one already used by SIMT500 and ISO 20022 exports (`internal/exporter`). It is compared key-to-key, so 00 is never accepted for 97. Test RIBs are generated, and no BAM text was fetched: **à confirmer**. |
| **Matricule** (employee id) | `[A-Za-z0-9][A-Za-z0-9._/-]{0,31}` | — | Trim; upper-case in the UI | App rule (Sage 100 compatible). |

## Contact and text

- **Phone**:
  - Moroccan numbers are stored as `0` followed by 9 digits, with first digit 5–8: `05` fixed, `06`/`07` mobile, `08` non-geographic.
  - `+212`, `00212` and `+212 (0)` are folded into that national form.
  - Foreign numbers are `+CC…` (E.164, 8–15 digits).
  - Source: ANRT closed 10-digit plan (ITU communication). The prefix ranges come from third-party sources, **à confirmer** with the ANRT plan.
- **E-mail**: a single bare address with a dotted domain, ≤ 254 characters, trimmed.
- **Code postal**: 5 digits (Barid Al-Maghrib; **à confirmer**). Reference only: there is no postal-code field yet.
- **Names**:
  - First name, last name, job title, department, bank, city, site name: ≤ 80 characters.
  - Company name: ≤ 120 characters.
  - Addresses: ≤ 200 characters.
  - No control characters (`mavalid.Text` / `checkText`).

## Payroll inputs

- **Dates**: ISO `AAAA-MM-JJ`; periods are `AAAA-MM`. The hire date must not fall after the paid month. Birth year ≥ 1900.
- **Minimum working age**: 15 years at hire (Code du travail, art. 143). Enforced at save in Go and in the UI.
- **Working time**: 44 h/week, 2 288 h/year in non-agricultural work, 2 496 h/year in agriculture (Code du travail, loi 65-99, art. 184, checked against the text quoted by fiscamaroc.com and adala.justice.gov.ma). Working days per month: 0–30 (26 is the usual full month).
- **SMIG** (non-agricultural): 17.92 MAD/h from 1 January 2026. This is 3 422.72 MAD/month at 191 h.
  - Sources: decree n° 2.25.983, reported by several outlets; Bulletin officiel not checked, **à confirmer**.
  - SMAG: 97.44 MAD/day; start date (1 January or 1 April 2026) **à confirmer**.
  - Reference only: the app does not block a salary below the SMIG (part-time, prorata).
- **Amounts**: MAD with 2 decimals, stored as integer centimes. Input accepts `12 345,67` and `12345.67`; never negative (salary > 0 unless itemised).
- **Percentages**: stored as basis points (1 % = 100 bp). The employee CIMR rate is 0–12 % (employer share is 1.3 ×).
- **Dependants** (IR, CGI art. 74): 0–20 can be entered, but the IR reduction is capped at 6 people. The amount per person depends on the year (`payroll.familyReliefPerDependantAnnual`).
- **Children** (`childrenCount`): 0–20.
- **Seniority**: 5/10/15/20/25 % after 2/5/12/20/25 years (art. 350).
- **Leave**: 1.5 days/month, +1.5 days per 5 years, capped at 30 (art. 231).

## Changing a rule

1. Edit `mavalid.go` and `ma-validation.ts` together, with the same message text.
2. Add valid and invalid cases to `testdata/vectors.json`.
3. Run `go test ./internal/mavalid ./internal/demo` and `npx vitest run src/ma-validation.test.ts`.
4. Check that demo and seed generators still pass (`TestDemoDataPassesMoroccanFormats`).
5. Never tighten `payroll.Validate`.
6. Keep the e-BDS / SIMT export width rules in `internal/cnss` and `internal/exporter` untouched.
