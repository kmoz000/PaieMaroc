# Microsoft Store kit — Radex Paie & RH

Everything needed to fill in the Partner Center submission (Apps and games ›
Windows app, MSIX). Copy each block into the matching field. Limits are the
Partner Center limits at the time of writing; re-check them in the form.

- Package identity (from `paie-maroc/build/windows/msix/AppxManifest.xml`):
  `Name="Radex.PaieRH"`, `PublisherDisplayName="Radex"` for the self-signed
  download; the Store build uses `radex.ma.RadexPaieRH` /
  `CN=E8B4CF44-02E1-483D-B199-AEB7D3925841` / `radex.ma` (Store ID 9NT4HCQ1C0KK), x64,
  `MinVersion 10.0.18362.0` (Windows 10 1903). **For a Store submission, the
  `Identity Name` and `Publisher` must be replaced by the values Partner Center
  assigns when you reserve the name** (Product management › Product identity);
  Microsoft re-signs Store packages, so the self-signed certificate is not used.
- Restricted capabilities declared: `runFullTrust` (Win32 desktop app),
  `unvirtualizedResources` (needs to write the real `%APPDATA%` and
  `%LOCALAPPDATA%` so data survives uninstall and is shared with the .exe
  edition). Justification text is in [Certification notes](#certification-notes).

---

## 1. Store listing — Français (fr-FR, primary)

**Product name** (reserved name): `Radex Paie & RH`

**Short description** (≤ 1 000 chars, shown at the top on Windows 10/11):

> Logiciel de paie et RH pour les entreprises marocaines : calcul CNSS, AMO et IR 2026, bulletins de paie, déclaration CNSS e-BDS, virements SIMT 500 et ISO 20022, export Sage 100 i7, pointeuses ZKTeco et documents RH. Vos données restent sur votre poste.

**Description** (≤ 10 000 chars):

> Radex Paie & RH est un logiciel de bureau, en français, conçu pour les responsables RH et paie au Maroc. Il calcule et contrôle la paie, prépare vos déclarations CNSS et vos remises bancaires, et conserve toutes vos données dans une base PostgreSQL locale : vos données de paie ne quittent jamais vos postes en clair (la synchronisation multi-sites optionnelle ne transporte que des copies chiffrées de bout en bout).
>
> PAIE CONFORME 2026
> • CNSS (4,48 % / 8,98 %, plafond 6 000 MAD), AMO (2,26 % / 4,11 %), allocations familiales, TFP, CIMR, mutuelle.
> • IR au barème annuel 2026, frais professionnels, réduction pour charges de famille.
> • Salaire de base au prorata, heures supplémentaires 25/50/100 %, prime d’ancienneté, primes et indemnités, calcul net → brut.
> • Montants calculés en centimes entiers ; clôture mensuelle réversible ; reprise du mois précédent.
>
> DÉCLARATIONS ET SORTIES
> • Déclaration CNSS e-BDS générée depuis le préétabli Damancom, avec détection des entrants et contrôles complets.
> • Virements de masse SIMT 500 et ISO 20022 (pain.001), CSV sécurisé.
> • OD de paie pour Sage 100 Comptabilité i7, livre de paie, bulletins avec cumuls annuels, impression et PDF.
>
> RH ET PRÉSENCE
> • État navette, congés, calendrier des jours fériés, journal de pointage auditable.
> • Pointeuses ZKTeco (Standalone, PUSH/ADMS, MB10-VL), accès distant par WireGuard intégré.
> • Attestations de travail et de salaire, certificat de travail, solde de tout compte, avec un éditeur de modèles façon traitement de texte.
>
> MULTI-SITES ET SÉCURITÉ
> • Synchronisation optionnelle entre siège et établissements, chiffrée de bout en bout : le relais ne peut pas lire vos données.
> • Comptes locaux, rôles et droits par site, mots de passe Argon2id.
> • Sauvegardes et restauration ; sauvegarde automatique avant chaque nouvelle version.
> • Fonctionne entièrement hors ligne. Rapports de plantage (sans texte libre : types d’erreur et emplacements dans le code) et statistiques anonymes facultatifs, désactivés par défaut.
>
> Radex Paie & RH est un outil d’aide : faites valider votre premier fichier bancaire par votre banque et votre première déclaration par la CNSS.

**What's new in this version** (≤ 1 500 chars):

> L’application devient Radex Paie & RH : nouveau nom et nouvelle icône. Vos données, votre base et vos réglages sont repris automatiquement. Cette version comprend aussi la synchronisation multi-sites chiffrée de bout en bout, les sauvegardes chiffrées, un démarrage plus rapide et des contrôles renforcés à l’import CSV (clés CNSS).

**Product features** (≤ 20, ≤ 200 chars each):

1. Calcul de la paie marocaine 2026 : CNSS, AMO, IR, allocations familiales, TFP, CIMR
2. Bulletins de paie détaillés avec cumuls annuels, impression et PDF
3. Déclaration CNSS e-BDS générée depuis le préétabli Damancom
4. Virements de masse SIMT 500 et ISO 20022 (pain.001)
5. Export de l’OD de paie pour Sage 100 Comptabilité i7
6. Livre de paie mensuel et état annuel
7. Calcul net → brut et prime d’ancienneté automatique
8. Heures supplémentaires 25 / 50 / 100 % et jours fériés
9. État navette, congés et journal de pointage auditable
10. Pointeuses ZKTeco : Standalone, PUSH/ADMS, MB10-VL
11. Attestations, certificat de travail et solde de tout compte
12. Éditeur de modèles de documents façon Word
13. Signature de documents PDF et images
14. Multi-sites : synchronisation chiffrée de bout en bout
15. Comptes locaux, rôles et droits par site
16. Base PostgreSQL locale : vos données restent chez vous
17. Fonctionne hors ligne ; diagnostics facultatifs, désactivés par défaut
18. Import CSV contrôlé de gros effectifs
19. Thème clair et sombre
20. Sauvegarde automatique avant chaque mise à jour

**Search terms / keywords** (≤ 7 terms, ≤ 30 chars each — fill the 7 boxes):

`paie maroc` · `logiciel de paie` · `CNSS` · `bulletin de paie` · `e-BDS Damancom` · `ressources humaines` · `IR 2026`

**Additional system requirements** (Minimum):
- OS: Windows 10 version 1903 (build 18362) or later, x64
- Memory: 4 GB · Recommended: 8 GB
- WebView2 Runtime (built into Windows 11; install on Windows 10)

**Copyright and trademark info:** `© 2026 Radex. Tous droits réservés. Radex Paie & RH est une marque de Radex.`

**Additional license terms:** `https://paie.radex.ma/conditions/`

**Developed by:** `Radex`

**Privacy policy URL:** `https://paie.radex.ma/confidentialite`
**Website:** `https://paie.radex.ma`
**Support contact info:** `https://paie.radex.ma/support` (or `karim@radex.ma`)

**Screenshot captions** (≤ 200 chars, see §4): use the `store.fr` texts in
`site/config/screens.mjs`, in file order.

---

## 2. Store listing — English (en-US, secondary)

**Product name:** `Radex Paie & RH`

**Short description:**

> Payroll and HR software for Moroccan companies: CNSS, AMO and 2026 income tax (IR) calculation, payslips, CNSS e-BDS filing, SIMT 500 and ISO 20022 bulk transfers, Sage 100 i7 export, ZKTeco time clocks and HR documents. Your data stays on your PC.

**Description:**

> Radex Paie & RH is a French-language desktop application for HR and payroll teams in Morocco. It calculates and checks payroll, prepares CNSS filings and bank transfer files, and keeps all data in a local PostgreSQL database: payroll data never leaves your PCs in readable form (the optional multi-site sync only carries end-to-end encrypted copies).
>
> 2026-COMPLIANT PAYROLL
> • CNSS (4.48% / 8.98%, MAD 6,000 ceiling), AMO (2.26% / 4.11%), family allowances, vocational training tax, CIMR, health insurance.
> • Income tax (IR) on the 2026 annual scale, professional expenses, family deductions.
> • Pro-rata base salary, 25/50/100% overtime, seniority bonus, allowances, net-to-gross calculation.
> • Amounts computed in integer cents; reversible monthly closing; month-to-month carry-over.
>
> FILINGS AND OUTPUTS
> • CNSS e-BDS generated from the Damancom pre-filled file, with new-hire detection and full validation.
> • SIMT 500 and ISO 20022 (pain.001) bulk transfers, injection-safe CSV.
> • Payroll journal entry for Sage 100 Accounting i7, payroll ledger, payslips with year-to-date totals, print and PDF.
>
> HR AND ATTENDANCE
> • Monthly attendance sheet, leave, public holidays calendar, auditable time log.
> • ZKTeco time clocks (Standalone, PUSH/ADMS, MB10-VL), built-in WireGuard remote access.
> • Employment and salary certificates, final settlement, with a word-processor-style template editor.
>
> MULTI-SITE AND SECURITY
> • Optional end-to-end encrypted sync between head office and branches: the relay cannot read your data.
> • Local accounts, roles and per-site permissions, Argon2id passwords.
> • Backup and restore; automatic backup before every new version.
> • Works fully offline. Optional crash reports (no free text: technical error types and code locations only) and anonymous usage statistics, off by default.
>
> The user interface is in French. Radex Paie & RH is an assistance tool: have your bank validate your first transfer file and the CNSS your first filing.

**What's new:**

> The app is now Radex Paie & RH: new name and icon. Your data, database and settings are migrated automatically. This version also brings end-to-end encrypted multi-site sync, encrypted backups, faster startup and stricter CSV import checks (CNSS keys).

**Product features:**

1. Moroccan 2026 payroll: CNSS, AMO, income tax, family allowances, training tax, CIMR
2. Detailed payslips with year-to-date totals, print and PDF
3. CNSS e-BDS filing generated from the Damancom pre-filled file
4. SIMT 500 and ISO 20022 (pain.001) bulk transfers
5. Payroll journal export for Sage 100 Accounting i7
6. Monthly payroll ledger and annual statement
7. Net-to-gross calculation and automatic seniority bonus
8. 25 / 50 / 100% overtime and public holidays
9. Attendance sheet, leave and auditable time log
10. ZKTeco time clocks: Standalone, PUSH/ADMS, MB10-VL
11. Employment certificates and final settlement
12. Word-like HR document template editor
13. PDF and image document signing
14. Multi-site: end-to-end encrypted synchronisation
15. Local accounts, roles and per-site permissions
16. Local PostgreSQL database: your data stays with you
17. Works offline; optional diagnostics, off by default
18. Validated CSV import for large workforces
19. Light and dark themes
20. Automatic backup before every update

**Keywords:** `Morocco payroll` · `payroll software` · `CNSS` · `payslip` · `HR software` · `Damancom` · `Sage 100`

**Copyright:** `© 2026 Radex. All rights reserved. Radex Paie & RH is a trademark of Radex.`

**Screenshot captions:** the `store.en` texts in `site/config/screens.mjs`.

---

## 3. Properties

| Field | Value |
|---|---|
| Category | **Business** › Subcategory **Accounting & finance** |
| Secondary category | Productivity (optional) |
| Privacy policy | Required — the app accesses the Internet (updates, optional sync, optional diagnostics): `https://paie.radex.ma/confidentialite` |
| Data collection (privacy / data declarations) | **Collects diagnostic data — optional.** Off by default; collected only if an administrator opts in: crash reports (app version, Windows version, install type, technical error type and code locations — file, function, line — plus app-generated error codes; no free text: any other message text is replaced by "[texte retiré]") and anonymous usage statistics (daily feature counts, timings, size ranges, random install ID). Not linked to identity, not used for advertising, not sold; processed by Cloudflare (`paie-telemetry.radex.ma`); retention 90 days (crash reports) / 12 months (aggregates). No personal or payroll data, no IP address stored. |
| Website | `https://paie.radex.ma` |
| Support contact | `https://paie.radex.ma/support` |
| Display mode | Desktop only |
| Product declarations | ☐ uses Cortana · ☐ Xbox · ☐ accessibility tested (tick only after an audit) · ☐ depends on non-Microsoft drivers or NT services (**leave unticked**: since 0.5.2 the bundled PostgreSQL runs as a per-user child process, no Windows service, no UAC). · ☐ allows users to make purchases (no in-app purchase). Leave the other declarations at their defaults. |
| System requirements | Minimum: Windows 10 1903+, x64, 4 GB RAM, Internet optional; Recommended: 8 GB RAM |
| Markets | Morocco at minimum (all markets possible: the UI is French) |
| Languages | Package declares `fr-FR`; listings fr-FR (primary) and en-US |

## 4. Age rating (IARC questionnaire)

Category to choose: **"Utility, productivity, communication, or other"** (not a game).

| Question | Answer |
|---|---|
| Violence, blood, sexual content, nudity, crude humour, profanity | No |
| Controlled substances (drugs, alcohol, tobacco) | No |
| Gambling / simulated gambling | No |
| Does the app allow users to interact or exchange content with other users? | **No** (the multi-site sync only exchanges the company’s own payroll data between its own PCs; no user-to-user communication, chat or public content) |
| Does the app share the user’s current physical location with other users? | No |
| Does the app allow purchases of digital goods? | No |
| Unrestricted Internet access (web browser / search engine)? | No |
| Collects personal information shared with third parties? | No |

Expected rating: **IARC 3+ / PEGI 3 / ESRB Everyone**.

## 5. Images

### Generated in this kit

| File | Size | Use |
|---|---|---|
| `screenshots/01-overview-1920x1080.png` … `08-sites-1920x1080.png` | 1920×1080 (8), 16:9 PNG, < 1 MB each | **Desktop screenshots** (required: 1 minimum, 10 maximum; ≥ 1366×768; PNG; ≤ 50 MB) |
| `logos/app-tile-icon-300x300.png` | 300×300 | **1:1 App tile icon** (Store logos) |
| `logos/box-art-1080x1080.png`, `logos/box-art-2160x2160.png` | 1:1 | **1:1 Box art** (recommended for Windows 10/11 display) |
| `logos/poster-art-720x1080.png`, `logos/poster-art-1440x2160.png` | 2:3 | **2:3 Poster art** (Windows 10/11 and Xbox; recommended) |

Regenerate: `npm run images` (all) or `node scripts/images.mjs --only store|brand`.
Source icon: `site/src/static/assets/brand/icon.svg` (copied from
`paie-maroc/build/branding/appicon.svg`).

Screenshots come from `make e2e SPEC=screens` (paie-maroc/e2e/specs/90-screens,
demo data, « Radex Paie & RH » branding): run it with
`E2E_SHOTS_DIR=<dir>`, then `npm run images -- --shots <dir>`.

### Package images (inside the MSIX, not uploaded separately)

Produced by `paie-maroc/scripts/make-icons.mjs` into
`paie-maroc/build/windows/msix/Assets/`: `StoreLogo.png`,
`Square44x44Logo.png` (+ `targetsize-16/24/32/44/256`, plated and unplated),
`Square150x150Logo.png`, `Wide310x150Logo.png`. Optional, not generated:
`Square71x71Logo.png`, `Square310x310Logo.png` and `scale-*` variants.

### Optional listing assets (not generated)

Trailers (MP4, 1920×1080) and the 16:9 "Super hero art" (1920×1080) — only
used for featured placement.

## 6. Certification notes {#certification-notes}

Paste into **Submission options › Notes for certification**:

> Radex Paie & RH is a local desktop payroll application for Moroccan companies (UI in French, English and Arabic). No account or server login is needed: on first launch the app asks the tester to create a local administrator account (any username / password of at least the required length). No test account is therefore provided.
>
> First run: the app starts its bundled PostgreSQL database as a child process of the current user (listening on localhost only, data in %LOCALAPPDATA%\RadexPaieRH). No Windows service, no UAC prompt and no administrator rights are needed; the first start takes about 10–20 seconds.
>
> To see data quickly: Paramètres société › fill the company name, then Collaborateurs › Ajouter to create an employee, then Préparer la paie to compute a payslip. CNSS and bank exports need a CNSS pre-filled file and bank details; they can be skipped.
>
> Restricted capabilities: runFullTrust — Win32 desktop application (Wails/WebView2). unvirtualizedResources — the app stores its database and settings in the real %APPDATA%\RadexPaieRH and %LOCALAPPDATA%\RadexPaieRH so that data is preserved across reinstallations and shared with the standalone installer edition; it does not write elsewhere.
>
> Network: internetClient for the optional end-to-end encrypted multi-site sync (the built-in updater is disabled in the MSIX/Store package; updates come from the Store); internetClientServer / privateNetworkClientServer for the optional ZKTeco time-clock collector on the local network (a firewall rule restricted to private/domain networks is declared in the manifest). Optional diagnostic data (crash reports, anonymous usage statistics) is off by default and sent only if an administrator opts in (Paramètres › Confidentialité); it never contains payroll or personal data nor any free text (crash reports carry only technical error types and code locations) and can be disabled by policy (HKLM\Software\Policies\RadexPaieRH TelemetryDisabled=1). No ads, no in-app purchases.
>
> Privacy policy: https://paie.radex.ma/confidentialite — Support: https://paie.radex.ma/support

### Restricted capabilities — justification (paste in Partner Center › Submission options › Restricted capabilities)

**runFullTrust**
> Radex Paie & RH est une application de bureau Win32 (Go + WebView2) empaquetée en MSIX. Elle doit s'exécuter en confiance totale pour démarrer et superviser la base PostgreSQL locale fournie avec l'application (calcul de paie hors ligne), générer et imprimer les documents (bulletins, attestations) via le spouleur Windows, et recevoir les pointages des terminaux ZKTeco sur le réseau local. Aucune de ces fonctions n'est possible dans le conteneur AppContainer.
>
> Radex Paie & RH is a Win32 desktop app (Go + WebView2) packaged as MSIX. Full trust is required to start and supervise the bundled local PostgreSQL database (offline payroll), print payslips and HR documents through the Windows spooler, and receive punches from ZKTeco time clocks on the local network.

**unvirtualizedResources**
> Les données de paie de l'entreprise (base PostgreSQL dans %LocalAppData%\RadexPaieRH et paramètres dans %AppData%\RadexPaieRH) doivent rester dans les emplacements réels : elles sont partagées avec l'installation classique (.exe), et elles ne doivent pas être supprimées lors d'une désinstallation ou d'une réinstallation — la perte de l'historique de paie aurait des conséquences légales (Code du travail, CNSS). La virtualisation est désactivée uniquement pour ces dossiers de données.
>
> The company's payroll data (PostgreSQL database in %LocalAppData%\RadexPaieRH, settings in %AppData%\RadexPaieRH) must stay in the real locations: it is shared with the classic installer, and must survive uninstall/reinstall — losing payroll history has legal consequences in Morocco. Virtualization is disabled for these data folders only.

### Package identity (Store build)
The Store package is built by `release.yml` (artifact **microsoft-store-msix**, file `RadexPaieRH-vX.Y.Z-Store-x64.msix`, unsigned — the Store signs it) when these GitHub repository variables are set (Settings › Secrets and variables › Actions › Variables), copied from Partner Center › Product identity:
- `STORE_IDENTITY_NAME` = Package/Identity/Name
- `STORE_PUBLISHER` = Package/Identity/Publisher (CN=…)
- `STORE_PUBLISHER_DISPLAY_NAME` = Package/Properties/PublisherDisplayName

Set on 2026-12-15: `radex.ma.RadexPaieRH`, `CN=E8B4CF44-02E1-483D-B199-AEB7D3925841`, `radex.ma`.

## 7. Checklist before the first submission

- [ ] Reserve the name « Radex Paie & RH » in Partner Center; copy the assigned `Identity Name` / `Publisher` into the Store build of `AppxManifest.xml` (keep the sideload identity for the self-signed channel, or ship the Store build separately).
- [ ] Confirm the built-in updater stays disabled inside the Store package (already the case for any MSIX: detection via `GetCurrentPackageFullName`).
- [ ] WebView2: the Store package does not install it; Windows 11 has it, Windows 10 may need it — mention in the description (done) or bundle the bootstrapper.
- [ ] Re-capture screenshots with the new name; run `npm run images`.
- [ ] Publish the site (privacy policy URL must be live before submission).
- [ ] Optionally fill the remaining legal identity fields on the site (`site/README.md` lists them; unset ones are omitted, not shown empty).

## 8. To fill in Partner Center (not part of the pasted text)

- **Pricing and availability:** price tier (free or paid) and markets — not decided; the website publishes no prices (offers on request via https://paie.radex.ma/contact/).
- **Product identity:** the `Identity Name` / `Publisher` values assigned when the name is reserved.
- **Seller / company details** in the Partner Center account (legal name, address, tax profile) — these come from the account, not from this kit.
