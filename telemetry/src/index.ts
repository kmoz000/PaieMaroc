// radex-paierh-telemetry: opt-in crash reports and anonymous usage statistics
// of Radex Paie & RH. No IP address and no raw install ID is ever stored:
// both only appear as salted hashes (rate-limit keys, per-day dedup).
import { operatorPage } from "./operator-page";
import {
  type CrashReport,
  type EventsBatch,
  HttpError,
  MAX_EVENTS_BYTES,
  MAX_REPORT_BYTES,
  compareVersions,
  parseEvents,
  parseReport,
} from "./schema";
import { safeErrorTypeFor, safeMessage } from "./allowlist";
import { scrubStack } from "./scrub";

export interface Env {
  DB: D1Database;
  CRASHES: R2Bucket;
  TELEMETRY: AnalyticsEngineDataset;
  RL_INSTALL: RateLimit;
  RL_IP: RateLimit;
  /** Secret, ≥ 32 characters: bearer token of /operator/telemetry. */
  TELEMETRY_OPERATOR_TOKEN?: string;
  /** Secret salting the install-ID and IP hashes. */
  IP_HASH_SALT?: string;
}

const DAY_MS = 86_400_000;
const enc = new TextEncoder();

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    try {
      return await route(request, env);
    } catch (err) {
      if (err instanceof HttpError) return json({ error: err.code, message: err.message }, err.status, err.headers);
      console.error("telemetry: internal error", err instanceof Error ? err.name : "unknown");
      return json({ error: "internal", message: "erreur interne" }, 500);
    }
  },
  async scheduled(_controller: ScheduledController, env: Env): Promise<void> {
    await purge(env, Date.now());
  },
} satisfies ExportedHandler<Env>;

export function json(body: unknown, status = 200, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json; charset=utf-8", "cache-control": "no-store", ...headers },
  });
}

async function route(request: Request, env: Env): Promise<Response> {
  const url = new URL(request.url);
  const path = url.pathname;
  if (path === "/v1/health") return json({ ok: true, schema: 1 });
  if (path === "/v1/events" || path === "/v1/report") {
    if (request.method !== "POST") throw new HttpError(405, "method_not_allowed", "POST attendu");
    const isEvents = path === "/v1/events";
    await throttleIP(request, env);
    const body = await readJSON(request, isEvents ? MAX_EVENTS_BYTES : MAX_REPORT_BYTES);
    const now = Date.now();
    if (isEvents) {
      const batch = parseEvents(body, now);
      await throttleInstall(env, batch.installId);
      return json(await ingestEvents(env, batch));
    }
    const report = parseReport(body, now);
    await throttleInstall(env, report.installId);
    return json(await ingestReport(env, report, now), 201);
  }
  if (path === "/operator/telemetry" || path.startsWith("/operator/telemetry/")) return operator(request, env, url);
  throw new HttpError(404, "not_found", "route inconnue");
}

async function readJSON(request: Request, max: number): Promise<unknown> {
  const type = request.headers.get("content-type") ?? "";
  if (!type.startsWith("application/json")) throw new HttpError(415, "unsupported_media_type", "JSON attendu");
  const declared = Number(request.headers.get("content-length") ?? "0");
  if (declared > max) throw new HttpError(413, "too_large", "corps trop volumineux");
  const reader = request.body?.getReader();
  if (!reader) throw new HttpError(400, "bad_request", "corps vide");
  const chunks: Uint8Array[] = [];
  let size = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    size += value.byteLength;
    if (size > max) {
      await reader.cancel();
      throw new HttpError(413, "too_large", "corps trop volumineux");
    }
    chunks.push(value);
  }
  const bytes = new Uint8Array(size);
  let at = 0;
  for (const c of chunks) {
    bytes.set(c, at);
    at += c.byteLength;
  }
  try {
    return JSON.parse(new TextDecoder("utf-8", { fatal: true, ignoreBOM: false }).decode(bytes));
  } catch {
    throw new HttpError(400, "bad_json", "JSON invalide");
  }
}

async function sha256Hex(text: string): Promise<string> {
  const digest = await crypto.subtle.digest("SHA-256", enc.encode(text));
  return [...new Uint8Array(digest)].map((b) => b.toString(16).padStart(2, "0")).join("");
}

/** Salted, truncated hash: links a sender's own reports, never reversible to the ID or IP. */
export async function saltedHash(env: Env, label: string, value: string): Promise<string> {
  return (await sha256Hex(`RADEX-TEL-v1\n${label}\n${env.IP_HASH_SALT ?? "radex-paierh-telemetry"}\n${value}`)).slice(0, 32);
}

const tooMany = () => new HttpError(429, "rate_limited", "trop de requêtes, réessayez plus tard", { "retry-after": "60" });

/** Per-IP limit, applied before the body is read (key: salted hash of the IP). */
async function throttleIP(request: Request, env: Env): Promise<void> {
  const key = await saltedHash(env, "ip", request.headers.get("cf-connecting-ip") ?? "unknown");
  if (!(await env.RL_IP.limit({ key })).success) throw tooMany();
}

/** Per-install limit (key: salted hash of the install ID). */
async function throttleInstall(env: Env, installId: string): Promise<void> {
  const key = await saltedHash(env, "install", installId);
  if (!(await env.RL_INSTALL.limit({ key })).success) throw tooMany();
}

/**
 * Analytics Engine layout (one data point per metric):
 *   blob1 kind (usage | timing | session | crash)   blob2 name (feature, metric, crash kind)
 *   blob3 version   blob4 os   blob5 arch   blob6 installType   blob7 day (YYYY-MM-DD)
 *   blob8 install hash (salted)   blob9..11 employees / sites / users ranges   blob12 os build
 *   double1 count | p50 ms | sessions | 1   double2 p95 ms   double3 n
 *   index1 install hash (sampling key: an install's points are sampled together)
 */
function point(env: Env, kind: string, name: string, app: EventsBatch["app"], day: string, installHash: string,
  sizes: EventsBatch["sizes"], doubles: number[]): void {
  env.TELEMETRY.writeDataPoint({
    indexes: [installHash],
    blobs: [kind, name, app.version, app.os, app.arch, app.installType, day, installHash,
      sizes?.employees ?? "", sizes?.sites ?? "", sizes?.users ?? "", app.build],
    doubles,
  });
}

const ROLLUP_UPSERT = `INSERT INTO daily_rollups (day, kind, name, version, os, value, value2, n) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
  ON CONFLICT (day, kind, name, version, os) DO UPDATE SET value = value + excluded.value, value2 = value2 + excluded.value2, n = n + excluded.n`;

async function ingestEvents(env: Env, batch: EventsBatch): Promise<{ accepted: boolean; duplicate?: boolean }> {
  const installHash = await saltedHash(env, "install", batch.installId);
  // One batch per install and day: a retried upload is acknowledged, not counted twice.
  const seen = await env.DB.prepare("SELECT 1 FROM day_batches WHERE day = ? AND install_hash = ?").bind(batch.day, installHash).first();
  if (seen) return { accepted: true, duplicate: true };
  const { app, day, sizes } = batch;
  // The marker and the rollups commit together (D1 batches are atomic): a
  // failed write is retried by the app instead of being lost as a duplicate.
  const rows: D1PreparedStatement[] = [env.DB.prepare("INSERT INTO day_batches (day, install_hash) VALUES (?, ?)").bind(day, installHash)];
  const add = (kind: string, name: string, value: number, value2: number, n: number) =>
    rows.push(env.DB.prepare(ROLLUP_UPSERT).bind(day, kind, name, app.version, app.os, value, value2, n));
  add("session", "app_start", batch.sessions, 0, 1);
  for (const u of batch.usage) add("usage", u.feature, u.count, 0, 1);
  for (const t of batch.timings) add("timing", t.metric, t.p50 * t.n, t.p95 * t.n, t.n);
  if (sizes) for (const [k, v] of Object.entries(sizes)) add("install", `${k}:${v}`, 1, 0, 1);
  await env.DB.batch(rows);
  point(env, "session", "app_start", app, day, installHash, sizes, [batch.sessions]);
  for (const u of batch.usage) point(env, "usage", u.feature, app, day, installHash, sizes, [u.count]);
  for (const t of batch.timings) point(env, "timing", t.metric, app, day, installHash, sizes, [t.p50, t.p95, t.n]);
  return { accepted: true };
}

/**
 * Groups a report: kind + error type + the function names of the top frames
 * (no lines, no values); without frames, the allowlisted message (codes such
 * as PG_INITDB_FAILED or SQLSTATE 57P03, kept verbatim).
 */
export async function fingerprint(report: Pick<CrashReport, "kind" | "errorType" | "frames" | "message">): Promise<string> {
  // Only a trailing argument list is dropped: main.(*App).Save and main.(*App).Load stay distinct.
  const frames = report.frames.slice(0, 5).map((f) => f.replace(/\((\.\.\.)?\)$/, "").trim());
  const basis = frames.length ? frames.join("|") : safeMessage(report.message).slice(0, 200);
  return (await sha256Hex(`${report.kind}\n${report.errorType}\n${basis}`)).slice(0, 32);
}

async function gzip(text: string): Promise<ArrayBuffer> {
  const stream = new Blob([text]).stream().pipeThrough(new CompressionStream("gzip"));
  return new Response(stream).arrayBuffer();
}

async function gunzip(body: ReadableStream): Promise<string> {
  return new Response(body.pipeThrough(new DecompressionStream("gzip"))).text();
}

async function ingestReport(env: Env, input: CrashReport, now: number): Promise<{ fingerprint: string; id: string }> {
  // Defence in depth: the app sends no free text; anything outside the
  // vocabulary (older versions, tampered clients) is blanked before storing.
  const report: CrashReport = {
    ...input,
    errorType: safeErrorTypeFor(input.kind, input.errorType),
    message: safeMessage(input.message),
    stack: scrubStack(input.stack),
    frames: input.frames, // validated against the frame pattern by the schema
  };
  const fp = await fingerprint(report);
  const installHash = await saltedHash(env, "install", report.installId);
  const day = new Date(now).toISOString().slice(0, 10);
  const id = crypto.randomUUID();
  const key = `${day}/${report.app.version}/${fp}/${id}.json.gz`;
  const { installId: _drop, ...stored } = report; // the raw install ID is not kept
  const body = JSON.stringify({ ...stored, install: installHash, receivedAt: new Date(now).toISOString(), fingerprint: fp });
  await env.CRASHES.put(key, await gzip(body), {
    httpMetadata: { contentType: "application/json", contentEncoding: "gzip" },
    customMetadata: { kind: report.kind, version: report.app.version, os: report.app.os },
  });
  const title = [report.errorType, report.message].filter(Boolean).join(": ").slice(0, 200) || report.kind;
  const existing = await env.DB.prepare("SELECT first_version, last_version, status, fixed_version FROM crash_groups WHERE fingerprint = ?")
    .bind(fp).first<{ first_version: string; last_version: string; status: string; fixed_version: string | null }>();
  const v = report.app.version;
  const statements: D1PreparedStatement[] = [];
  if (!existing) {
    statements.push(env.DB.prepare(
      `INSERT INTO crash_groups (fingerprint, kind, title, first_seen, last_seen, count, installs_hint, first_version, last_version, last_os, last_sample)
       VALUES (?, ?, ?, ?, ?, 1, 1, ?, ?, ?, ?)`,
    ).bind(fp, report.kind, title, now, now, v, v, report.app.os, key));
  } else {
    const first = compareVersions(v, existing.first_version) < 0 ? v : existing.first_version;
    const last = compareVersions(v, existing.last_version) > 0 ? v : existing.last_version;
    // A regression: a group marked fixed comes back in a newer version.
    const reopen = existing.status === "fixed" && existing.fixed_version !== null && compareVersions(v, existing.fixed_version) > 0;
    statements.push(env.DB.prepare(
      `UPDATE crash_groups SET last_seen = ?, count = count + 1, first_version = ?, last_version = ?, last_os = ?, last_sample = ?,
         status = CASE WHEN ? THEN 'open' ELSE status END
       WHERE fingerprint = ?`,
    ).bind(now, first, last, report.app.os, key, reopen ? 1 : 0, fp));
  }
  statements.push(env.DB.prepare("INSERT INTO crash_samples (key, fingerprint, version, os, manual, received_at) VALUES (?, ?, ?, ?, ?, ?)")
    .bind(key, fp, v, report.app.os, report.manual ? 1 : 0, now));
  if (!report.manual) {
    statements.push(env.DB.prepare(ROLLUP_UPSERT).bind(day, "crash", report.kind, v, report.app.os, 1, 0, 1));
  }
  await env.DB.batch(statements);
  if (!report.manual) {
    point(env, "crash", report.kind, report.app, day, installHash, undefined, [1]);
  }
  return { fingerprint: fp, id };
}

/** Daily retention: 12 months of aggregates, 35 days of dedup markers, 90 days of crash samples. */
export async function purge(env: Env, now: number): Promise<void> {
  const iso = (ms: number) => new Date(ms).toISOString().slice(0, 10);
  await env.DB.batch([
    env.DB.prepare("DELETE FROM daily_rollups WHERE day < ?").bind(iso(now - 366 * DAY_MS)),
    env.DB.prepare("DELETE FROM day_batches WHERE day < ?").bind(iso(now - 35 * DAY_MS)),
    env.DB.prepare("DELETE FROM crash_samples WHERE received_at < ?").bind(now - 90 * DAY_MS),
    env.DB.prepare("DELETE FROM crash_groups WHERE last_seen < ?").bind(now - 90 * DAY_MS),
  ]);
}

function timingSafeEqual(a: string, b: string): boolean {
  const x = enc.encode(a);
  const y = enc.encode(b);
  let diff = x.length ^ y.length;
  for (let i = 0; i < Math.max(x.length, y.length); i++) diff |= (x[i] ?? 0) ^ (y[i] ?? 0);
  return diff === 0;
}

function requireOperator(request: Request, env: Env): void {
  const secret = env.TELEMETRY_OPERATOR_TOKEN ?? "";
  if (secret.length < 32) throw new HttpError(503, "operator_disabled", "TELEMETRY_OPERATOR_TOKEN non configuré");
  const header = request.headers.get("authorization") ?? "";
  const token = header.startsWith("Bearer ") ? header.slice(7) : "";
  if (!timingSafeEqual(token, secret)) throw new HttpError(401, "unauthorized", "jeton opérateur invalide");
}

async function operator(request: Request, env: Env, url: URL): Promise<Response> {
  const path = url.pathname.replace(/\/+$/, "");
  const wantsJSON = url.searchParams.get("format") === "json" || (request.headers.get("accept") ?? "").includes("application/json");
  if (path === "/operator/telemetry" && request.method === "GET" && !wantsJSON) return operatorPage();
  requireOperator(request, env);
  if ((path === "/operator/telemetry" || path === "/operator/telemetry/summary") && request.method === "GET") {
    const days = Math.min(366, Math.max(1, Number(url.searchParams.get("days") ?? "30") || 30));
    return json(await summary(env, days));
  }
  if (path === "/operator/telemetry/crashes" && request.method === "GET") {
    const status = url.searchParams.get("status") ?? "open";
    if (!["open", "fixed", "ignored", "all"].includes(status)) throw new HttpError(400, "bad_request", "statut invalide");
    const { results } = await env.DB.prepare(
      `SELECT * FROM crash_groups ${status === "all" ? "" : "WHERE status = ?"} ORDER BY last_seen DESC LIMIT 500`,
    ).bind(...(status === "all" ? [] : [status])).all();
    return json({ groups: results });
  }
  const match = /^\/operator\/telemetry\/crashes\/([0-9a-f]{32})$/.exec(path);
  if (match) {
    const fp = match[1]!;
    const group = await env.DB.prepare("SELECT * FROM crash_groups WHERE fingerprint = ?").bind(fp).first<Record<string, unknown>>();
    if (!group) throw new HttpError(404, "not_found", "groupe inconnu");
    if (request.method === "GET") {
      const { results } = await env.DB.prepare(
        "SELECT key, version, os, manual, received_at FROM crash_samples WHERE fingerprint = ? ORDER BY received_at DESC LIMIT 20",
      ).bind(fp).all<{ key: string }>();
      const bodies = [];
      for (const row of results.slice(0, 3)) {
        const object = await env.CRASHES.get(row.key);
        if (object) bodies.push(JSON.parse(await gunzip(object.body)));
      }
      return json({ group, samples: results, latest: bodies });
    }
    if (request.method === "PATCH") {
      const input = (await readJSON(request, 1024)) as Record<string, unknown>;
      const status = input?.status;
      if (typeof status !== "string" || !["open", "fixed", "ignored"].includes(status) || Object.keys(input).length !== 1) {
        throw new HttpError(400, "bad_request", "status: open | fixed | ignored");
      }
      await env.DB.prepare("UPDATE crash_groups SET status = ?, fixed_version = CASE WHEN ? = 'fixed' THEN last_version ELSE NULL END WHERE fingerprint = ?")
        .bind(status, status, fp).run();
      return json({ group: await env.DB.prepare("SELECT * FROM crash_groups WHERE fingerprint = ?").bind(fp).first() });
    }
  }
  throw new HttpError(404, "not_found", "route inconnue");
}

async function summary(env: Env, days: number) {
  const since = new Date(Date.now() - days * DAY_MS).toISOString().slice(0, 10);
  const q = (sql: string) => env.DB.prepare(sql).bind(since).all().then((r) => r.results);
  const [features, versions, os, timings, crashFree, sizes, groups] = await Promise.all([
    q(`SELECT name AS feature, sum(value) AS count FROM daily_rollups WHERE kind = 'usage' AND day >= ? GROUP BY name ORDER BY count DESC LIMIT 50`),
    q(`SELECT version, sum(n) AS installDays, sum(value) AS sessions FROM daily_rollups WHERE kind = 'session' AND day >= ? GROUP BY version ORDER BY installDays DESC`),
    q(`SELECT os, sum(n) AS installDays FROM daily_rollups WHERE kind = 'session' AND day >= ? GROUP BY os ORDER BY installDays DESC`),
    q(`SELECT name AS metric, version, round(sum(value) / sum(n)) AS p50, round(sum(value2) / sum(n)) AS p95, sum(n) AS n
       FROM daily_rollups WHERE kind = 'timing' AND day >= ? GROUP BY name, version ORDER BY name, version`),
    q(`SELECT version, sum(CASE WHEN kind = 'session' THEN value ELSE 0 END) AS sessions, sum(CASE WHEN kind = 'crash' THEN value ELSE 0 END) AS crashes
       FROM daily_rollups WHERE kind IN ('session', 'crash') AND day >= ? GROUP BY version ORDER BY version`),
    q(`SELECT name AS bucket, sum(value) AS installDays FROM daily_rollups WHERE kind = 'install' AND day >= ? GROUP BY name ORDER BY name`),
    env.DB.prepare("SELECT status, count(*) AS groups, sum(count) AS reports FROM crash_groups GROUP BY status").all().then((r) => r.results),
  ]);
  return {
    since,
    features,
    versions,
    os,
    timings,
    sizes,
    crashGroups: groups,
    crashFree: (crashFree as { version: string; sessions: number; crashes: number }[]).map((r) => ({
      ...r,
      crashFreeRate: r.sessions > 0 ? Math.max(0, 1 - r.crashes / r.sessions) : null,
    })),
  };
}
