# radex-paierh-telemetry

Cloudflare Worker receiving the **opt-in** crash reports and anonymous usage
statistics of Radex Paie & RH (`paie-maroc/internal/telemetry`). Nothing is
sent unless an administrator ticked « Envoyer les rapports de plantage » and/or
« Statistiques d'utilisation anonymes » (both off by default), and never when
the IT policy `HKLM\Software\Policies\RadexPaieRH TelemetryDisabled=1` or
`RADEXPAIERH_TELEMETRY=0` is set.

- Custom domain `https://paie-telemetry.radex.ma`, fallback
  `https://radex-paierh-telemetry.karim-659.workers.dev` (the radex.ma zone's
  bot protection may challenge some networks; the app retries there when the
  answer is not JSON).
- No IP address and no raw install ID is stored: rate-limit keys and the
  per-day dedup use salted SHA-256 hashes (`IP_HASH_SALT`). Invocation logs are
  off (they would record `cf-connecting-ip`); Workers Logs stay on for our
  own `console.*` lines, which never contain request data.
- No CORS: the only client is the desktop app's Go backend.

## API (schema v1 — anything else is refused with 400)

`POST /v1/events` (≤ 64 KB, once per install and day; a retry is acknowledged as `duplicate`)

```json
{ "schema": 1, "installId": "<uuid v4>",
  "app": { "version": "1.4.2", "os": "windows|darwin|linux", "arch": "amd64|arm64|386|other",
           "build": "10.0.22631", "installType": "nsis|msix|dmg|deb|other" },
  "day": "YYYY-MM-DD", "sessions": 3,
  "sizes": { "employees": "1-9", "sites": "1-9", "users": "1-9" },
  "usage": [{ "feature": "page:payroll", "count": 12 }],
  "timings": [{ "metric": "payroll_calc", "p50": 120, "p95": 480, "n": 9 }] }
```

Ranges: `0`, `1-9`, `10-49`, `50-199`, `200-999`, `1000+`. Features: `^[a-z][a-z0-9_]{0,23}(:[a-z0-9_-]{1,40})?$`
(≤ 120). Metrics: `startup`, `db_ready`, `payroll_calc`, `pdf_generation`, `export`, `cnss_export`, `backup` (ms).

`POST /v1/report` (≤ 128 KB)

```json
{ "schema": 1, "installId": "<uuid v4>", "app": { … },
  "kind": "go_panic|go_fatal|js_error|react_render|pg_start|updater|error",
  "manual": false, "occurredAt": "2026-12-10T09:00:00Z", "component": "pgserver",
  "errorType": "…", "message": "…", "stack": "…", "frames": ["main.(*App).CalculatePayroll"] }
```

Reports carry no free text. `message` is made only of a fixed vocabulary
(application codes such as `PG_INITDB_FAILED`, Go/JavaScript runtime error
classes, PostgreSQL `SQLSTATE` codes); anything else is `[texte retiré]`.
`errorType` must look like a type name; the stack keeps only frames
(function, relative file, line). The app enforces this before sending and the
Worker enforces it again (`src/allowlist.ts`, stack: `src/scrub.ts`). The body is
stored gzip-compressed in R2 at `<day>/<version>/<fingerprint>/<uuid>.json.gz`
without the install ID (replaced by its salted hash). The fingerprint is
`sha256(kind, errorType, top-5 frame function names)`, or the message codes
when there are no frames.

Rate limits (Workers Rate Limiting): 20 requests/min per install, 60/min per IP.

## Storage

| Store | Content | Retention |
|---|---|---|
| Analytics Engine `radex_paierh_telemetry` | one data point per metric (layout below) | 3 months (platform limit) |
| D1 `daily_rollups` | daily sums per kind/name/version/OS, no install ID | 12 months (cron) |
| D1 `day_batches` | salted install hash per day (dedup) | 35 days (cron) |
| D1 `crash_groups` | fingerprint, kind, title, first/last seen, count, version range, status | closed groups 12 months after last seen |
| D1 `crash_samples` + R2 `radex-paierh-crashes` | crash bodies | 90 days (cron + R2 lifecycle rule) |

Analytics Engine data point layout: `blob1` kind (`session`, `usage`, `timing`,
`crash`), `blob2` name (feature, metric, crash kind), `blob3` version, `blob4`
OS, `blob5` arch, `blob6` install type, `blob7` day, `blob8` salted install hash,
`blob9`–`blob11` employees/sites/users ranges, `blob12` OS build; `double1`
count / p50 / sessions / 1, `double2` p95, `double3` n; `index1` = install hash.

## Operator

`GET /operator/telemetry` is a minimal HTML dashboard (asks for the token).
JSON, with `Authorization: Bearer $TELEMETRY_OPERATOR_TOKEN` (≥ 32 chars,
constant-time compare; 503 when unset):

- `GET /operator/telemetry?format=json` or `/operator/telemetry/summary?days=30` — top features, versions, OS, sizes, p50/p95, crash-free rate per version (D1 rollups)
- `GET /operator/telemetry/crashes?status=open|fixed|ignored|all`
- `GET /operator/telemetry/crashes/<fingerprint>` — group, last 20 samples, last 3 bodies
- `PATCH /operator/telemetry/crashes/<fingerprint>` `{"status":"fixed"}` — a newer version crashing again reopens it

## Deploy (Radex account)

```sh
cd telemetry && npm ci
npx wrangler r2 bucket create radex-paierh-crashes
npx wrangler r2 bucket lifecycle add radex-paierh-crashes delete-after-90-days --expire-days 90
npx wrangler d1 create radex-paierh-telemetry          # put the id in wrangler.jsonc
npx wrangler d1 migrations apply radex-paierh-telemetry --remote
openssl rand -base64 48 | npx wrangler secret put TELEMETRY_OPERATOR_TOKEN
openssl rand -base64 32 | npx wrangler secret put IP_HASH_SALT
npx wrangler deploy                                    # creates the custom domain + workers.dev
```

The Analytics Engine dataset is created on the first write. The two rate-limit
`namespace_id`s (4201, 4202) only need to be unique in the account.

## Analytics Engine SQL API

`POST https://api.cloudflare.com/client/v4/accounts/<account>/analytics_engine/sql`
with an API token having *Account Analytics: Read*. Use `_sample_interval` to
correct for sampling.

```sql
-- Top features, last 30 days
SELECT blob2 AS feature, SUM(_sample_interval * double1) AS uses
FROM radex_paierh_telemetry WHERE blob1 = 'usage' AND timestamp > NOW() - INTERVAL '30' DAY
GROUP BY feature ORDER BY uses DESC LIMIT 30

-- Active installs per version / OS (install-days)
SELECT blob3 AS version, blob4 AS os, SUM(_sample_interval) AS install_days
FROM radex_paierh_telemetry WHERE blob1 = 'session' AND timestamp > NOW() - INTERVAL '30' DAY
GROUP BY version, os ORDER BY install_days DESC

-- Crash-free sessions per version
SELECT blob3 AS version,
  SUM(IF(blob1 = 'session', _sample_interval * double1, 0)) AS sessions,
  SUM(IF(blob1 = 'crash', _sample_interval, 0)) AS crashes,
  1 - crashes / sessions AS crash_free_rate
FROM radex_paierh_telemetry WHERE blob1 IN ('session', 'crash') AND timestamp > NOW() - INTERVAL '30' DAY
GROUP BY version ORDER BY version

-- p50 / p95 per metric and version (weighted by sample count)
SELECT blob2 AS metric, blob3 AS version,
  SUM(_sample_interval * double1 * double3) / SUM(_sample_interval * double3) AS p50_ms,
  SUM(_sample_interval * double2 * double3) / SUM(_sample_interval * double3) AS p95_ms
FROM radex_paierh_telemetry WHERE blob1 = 'timing' AND timestamp > NOW() - INTERVAL '30' DAY
GROUP BY metric, version ORDER BY metric, version

-- Company sizes
SELECT blob9 AS employees, SUM(_sample_interval) AS install_days
FROM radex_paierh_telemetry WHERE blob1 = 'session' AND timestamp > NOW() - INTERVAL '30' DAY
GROUP BY employees ORDER BY employees
```

## Develop

```sh
npm test         # vitest + @cloudflare/vitest-plugin (Workers pool), 2 workers
npm run typecheck
npm run dry-run
```
