// Wire schema v1. Anything that does not match exactly (unknown field, wrong
// type, out-of-range value) is rejected with 400: the Worker never stores a
// field it did not expect.

export class HttpError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly headers: Record<string, string> = {},
  ) {
    super(message);
  }
}

export const MAX_EVENTS_BYTES = 64 * 1024;
export const MAX_REPORT_BYTES = 128 * 1024;

export const OS = ["windows", "darwin", "linux"] as const;
export const ARCH = ["amd64", "arm64", "386", "other"] as const;
export const INSTALL_TYPES = ["nsis", "msix", "dmg", "deb", "other"] as const;
export const RANGES = ["0", "1-9", "10-49", "50-199", "200-999", "1000+"] as const;
export const CRASH_KINDS = ["go_panic", "go_fatal", "js_error", "react_render", "pg_start", "updater", "error"] as const;
export const TIMING_METRICS = ["startup", "db_ready", "payroll_calc", "pdf_generation", "export", "cnss_export", "backup"] as const;

const UUID_V4 = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/;
const VERSION = /^(dev|\d{1,4}\.\d{1,4}\.\d{1,4}(-[0-9A-Za-z.]{1,24})?)$/;
const BUILD = /^[0-9A-Za-z._-]{0,40}$/;
const FEATURE = /^[a-z][a-z0-9_]{0,23}(:[a-z0-9_-]{1,40})?$/;
const COMPONENT = /^[a-z][a-z0-9_.:-]{0,63}$/;
const DAY = /^\d{4}-\d{2}-\d{2}$/;
/** A function name from a scrubbed stack (Go or JavaScript); never free text. */
const FRAME = /^[\w$.<>*()/[\]:@ -]{1,200}$/;

export type App = { version: string; os: (typeof OS)[number]; arch: string; build: string; installType: string };
export type Sizes = { employees: string; sites: string; users: string };
export type Usage = { feature: string; count: number };
export type Timing = { metric: string; p50: number; p95: number; n: number };
export type EventsBatch = {
  schema: 1;
  installId: string;
  app: App;
  day: string;
  sessions: number;
  sizes?: Sizes;
  usage: Usage[];
  timings: Timing[];
};
export type CrashReport = {
  schema: 1;
  installId: string;
  app: App;
  kind: (typeof CRASH_KINDS)[number];
  manual: boolean;
  occurredAt: string;
  component: string;
  errorType: string;
  message: string;
  stack: string;
  frames: string[];
};

type Obj = Record<string, unknown>;
const isObject = (v: unknown): v is Obj => typeof v === "object" && v !== null && !Array.isArray(v);
const fail = (field: string): never => {
  throw new HttpError(400, "schema", `champ invalide: ${field}`);
};

function exact(o: unknown, field: string, required: string[], optional: string[] = []): Obj {
  if (!isObject(o)) fail(field);
  const obj = o as Obj;
  for (const key of Object.keys(obj)) if (!required.includes(key) && !optional.includes(key)) fail(`${field}.${key}`);
  for (const key of required) if (!(key in obj)) fail(`${field}.${key}`);
  return obj;
}
function str(v: unknown, field: string, re: RegExp | readonly string[], max = 200): string {
  if (typeof v !== "string" || v.length > max) return fail(field);
  if (Array.isArray(re) ? !re.includes(v) : !(re as RegExp).test(v)) return fail(field);
  return v;
}
function int(v: unknown, field: string, min: number, max: number): number {
  if (typeof v !== "number" || !Number.isInteger(v) || v < min || v > max) return fail(field);
  return v;
}
function num(v: unknown, field: string, min: number, max: number): number {
  if (typeof v !== "number" || !Number.isFinite(v) || v < min || v > max) return fail(field);
  return v;
}
function text(v: unknown, field: string, max: number): string {
  // Control characters other than tab / newline are refused.
  if (typeof v !== "string" || v.length > max || /[\u0000-\u0008\u000b-\u001f\u007f]/.test(v)) return fail(field);
  return v;
}

function app(v: unknown): App {
  const o = exact(v, "app", ["version", "os", "arch", "build", "installType"]);
  return {
    version: str(o.version, "app.version", VERSION, 40),
    os: str(o.os, "app.os", OS) as App["os"],
    arch: str(o.arch, "app.arch", ARCH),
    build: str(o.build, "app.build", BUILD, 40),
    installType: str(o.installType, "app.installType", INSTALL_TYPES),
  };
}

const DAY_MS = 86_400_000;

/** A day no older than 30 days and not after tomorrow (UTC). */
function day(v: unknown, now: number): string {
  const value = str(v, "day", DAY, 10);
  const t = Date.parse(`${value}T00:00:00Z`);
  if (Number.isNaN(t) || t < now - 31 * DAY_MS || t > now + DAY_MS) fail("day");
  return value;
}

export function parseEvents(v: unknown, now = Date.now()): EventsBatch {
  const o = exact(v, "body", ["schema", "installId", "app", "day", "sessions", "usage", "timings"], ["sizes"]);
  if (o.schema !== 1) fail("schema");
  const usage = o.usage;
  const timings = o.timings;
  if (!Array.isArray(usage) || usage.length > 120) fail("usage");
  if (!Array.isArray(timings) || timings.length > TIMING_METRICS.length) fail("timings");
  const seenFeatures = new Set<string>();
  const seenMetrics = new Set<string>();
  const batch: EventsBatch = {
    schema: 1,
    installId: str(o.installId, "installId", UUID_V4, 36),
    app: app(o.app),
    day: day(o.day, now),
    sessions: int(o.sessions, "sessions", 0, 10_000),
    usage: (usage as unknown[]).map((u, i) => {
      const e = exact(u, `usage[${i}]`, ["feature", "count"]);
      const feature = str(e.feature, `usage[${i}].feature`, FEATURE, 64);
      if (seenFeatures.has(feature)) fail(`usage[${i}].feature`);
      seenFeatures.add(feature);
      return { feature, count: int(e.count, `usage[${i}].count`, 1, 100_000) };
    }),
    timings: (timings as unknown[]).map((t, i) => {
      const e = exact(t, `timings[${i}]`, ["metric", "p50", "p95", "n"]);
      const metric = str(e.metric, `timings[${i}].metric`, TIMING_METRICS);
      if (seenMetrics.has(metric)) fail(`timings[${i}].metric`);
      seenMetrics.add(metric);
      const p50 = num(e.p50, `timings[${i}].p50`, 0, 3_600_000);
      const p95 = num(e.p95, `timings[${i}].p95`, p50, 3_600_000);
      return { metric, p50, p95, n: int(e.n, `timings[${i}].n`, 1, 1_000_000) };
    }),
  };
  if (o.sizes !== undefined) {
    const s = exact(o.sizes, "sizes", ["employees", "sites", "users"]);
    batch.sizes = {
      employees: str(s.employees, "sizes.employees", RANGES),
      sites: str(s.sites, "sizes.sites", RANGES),
      users: str(s.users, "sizes.users", RANGES),
    };
  }
  return batch;
}

export function parseReport(v: unknown, now = Date.now()): CrashReport {
  const o = exact(v, "body", [
    "schema", "installId", "app", "kind", "manual", "occurredAt", "component", "errorType", "message", "stack", "frames",
  ]);
  if (o.schema !== 1) fail("schema");
  if (typeof o.manual !== "boolean") fail("manual");
  const occurredAt = str(o.occurredAt, "occurredAt", /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,9})?Z$/, 40);
  const t = Date.parse(occurredAt);
  if (Number.isNaN(t) || t < now - 90 * DAY_MS || t > now + DAY_MS) fail("occurredAt");
  const frames = o.frames;
  if (!Array.isArray(frames) || frames.length > 64) fail("frames");
  return {
    schema: 1,
    installId: str(o.installId, "installId", UUID_V4, 36),
    app: app(o.app),
    kind: str(o.kind, "kind", CRASH_KINDS) as CrashReport["kind"],
    manual: o.manual as boolean,
    occurredAt,
    component: str(o.component, "component", COMPONENT, 64),
    errorType: text(o.errorType, "errorType", 200),
    message: text(o.message, "message", 4000),
    stack: text(o.stack, "stack", 48_000),
    frames: (frames as unknown[]).map((f, i) => str(f, `frames[${i}]`, FRAME, 200)),
  };
}

/** Compares dotted versions numerically ("dev" sorts first). */
export function compareVersions(a: string, b: string): number {
  const parse = (v: string) => (v === "dev" ? [-1] : v.split("-")[0]!.split(".").map(Number));
  const x = parse(a);
  const y = parse(b);
  for (let i = 0; i < Math.max(x.length, y.length); i++) {
    const d = (x[i] ?? 0) - (y[i] ?? 0);
    if (d !== 0) return d;
  }
  return 0;
}
