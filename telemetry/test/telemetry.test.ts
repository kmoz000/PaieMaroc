import { env } from "cloudflare:workers";
import { describe, expect, it } from "vitest";
import worker, { purge } from "../src/index";
import { parseEvents } from "../src/schema";
import { OPERATOR, app, events, operator, post, report, today, uuid } from "./helpers";

type Json = Record<string, any>;
const body = async (res: Response) => (await res.json()) as Json;

describe("schema validation", () => {
  it("accepts a valid usage batch and records rollups without the install ID or IP", async () => {
    const batch = events();
    const res = await post("/v1/events", batch, { ip: "203.0.113.9" });
    expect(res.status).toBe(200);
    expect(await body(res)).toEqual({ accepted: true });
    const { results } = await env.DB.prepare("SELECT * FROM daily_rollups WHERE day = ?").bind(today()).all();
    expect(results.some((r) => r.kind === "usage" && r.name === "page:payroll")).toBe(true);
    const dump = JSON.stringify(results) + JSON.stringify((await env.DB.prepare("SELECT * FROM day_batches").all()).results);
    expect(dump).not.toContain(batch.installId);
    expect(dump).not.toContain("203.0.113.9");
  });

  it("counts a retried batch once", async () => {
    const batch = events();
    await post("/v1/events", batch);
    expect(await body(await post("/v1/events", batch))).toEqual({ accepted: true, duplicate: true });
  });

  it.each([
    ["unknown field", { companyName: "Atlas" }],
    ["bad install id", { installId: "not-a-uuid" }],
    ["unknown os", { app: { ...app, os: "beos" } }],
    ["bad size range", { sizes: { employees: "37", sites: "1-9", users: "1-9" } }],
    ["free-text feature", { usage: [{ feature: "Karim Benali", count: 1 }] }],
    ["negative count", { usage: [{ feature: "page:payroll", count: -1 }] }],
    ["unknown metric", { timings: [{ metric: "salary", p50: 1, p95: 2, n: 1 }] }],
    ["p95 below p50", { timings: [{ metric: "startup", p50: 10, p95: 2, n: 1 }] }],
    ["old day", { day: "2020-01-01" }],
    ["extra app field", { app: { ...app, hostname: "PC-KARIM" } }],
  ])("rejects %s", async (_name, override) => {
    const res = await post("/v1/events", events(override));
    expect(res.status).toBe(400);
    expect((await body(res)).error).toBe("schema");
  });

  it("rejects non-JSON, oversized and wrong-method requests", async () => {
    expect((await post("/v1/events", null, { raw: "nope" })).status).toBe(400);
    expect((await post("/v1/events", null, { raw: "{}", type: "text/plain" })).status).toBe(415);
    expect((await post("/v1/report", null, { raw: JSON.stringify({ pad: "x".repeat(140 * 1024) }) })).status).toBe(413);
    expect((await (await import("cloudflare:test")).SELF.fetch("https://x/v1/events")).status).toBe(405);
  });

  it("bounds the batch to Analytics Engine's 250 points per invocation", () => {
    const usage = Array.from({ length: 121 }, (_, i) => ({ feature: `page:p${i}`, count: 1 }));
    expect(() => parseEvents(events({ usage }))).toThrow();
  });
});

describe("analytics engine layout", () => {
  it("writes one data point per metric with the documented blobs", async () => {
    const writes: AnalyticsEngineDataPoint[] = [];
    const fake = { ...env, TELEMETRY: { writeDataPoint: (p: AnalyticsEngineDataPoint) => writes.push(p) } } as never;
    const request = new Request("https://x/v1/events", {
      method: "POST",
      headers: { "content-type": "application/json", "cf-connecting-ip": "192.0.2.77" },
      body: JSON.stringify(events()),
    });
    expect((await worker.fetch(request, fake)).status).toBe(200);
    expect(writes).toHaveLength(4); // session + 2 usage + 1 timing
    expect(writes.map((w) => w.blobs![0])).toEqual(["session", "usage", "usage", "timing"]);
    expect(writes[3]!.blobs).toEqual(["timing", "payroll_calc", "1.4.2", "windows", "amd64", "nsis", today(),
      writes[3]!.indexes![0], "10-49", "1-9", "1-9", "10.0.22631"]);
    expect(writes[3]!.doubles).toEqual([120, 480, 9]);
    expect(writes[0]!.indexes![0]).toMatch(/^[0-9a-f]{32}$/);
    expect(JSON.stringify(writes)).not.toContain("192.0.2.77");
  });
});

describe("crash reports", () => {
  it("stores a scrubbed gzip body in R2 and groups by fingerprint", async () => {
    const first = await post("/v1/report", report({ message: "salarié Karim BENALI CIN BE152487 karim@atlas.ma" }));
    expect(first.status).toBe(201);
    const { fingerprint } = await body(first);
    const second = await post("/v1/report", report({ app: { ...app, version: "1.5.0" } }));
    expect((await body(second)).fingerprint).toBe(fingerprint);
    const group = await env.DB.prepare("SELECT * FROM crash_groups WHERE fingerprint = ?").bind(fingerprint).first<Json>();
    expect(group).toMatchObject({ count: 2, first_version: "1.4.2", last_version: "1.5.0", status: "open", kind: "go_panic" });
    const listed = await env.CRASHES.list({ prefix: `${today()}/1.4.2/${fingerprint}/` });
    expect(listed.objects.length).toBeGreaterThan(0);
    const object = await env.CRASHES.get(listed.objects[0]!.key);
    const text = await new Response(object!.body.pipeThrough(new DecompressionStream("gzip"))).text();
    expect(text).not.toMatch(/Karim|BENALI|BE152487|karim@atlas|\/Users\/karim/);
    expect(JSON.parse(text)).not.toHaveProperty("installId");
  });

  it("stores no free text: message and title keep only the vocabulary", async () => {
    const canaries = ["karim.benali", "karim.benali@atlas.ma", "BE152487", "011780000012345678901234", "12 345,67 MAD", "prime refusée par la direction"];
    const res = await post("/v1/report", report({
      kind: "pg_start", frames: [], stack: "",
      errorType: "*pgconn.PgError",
      message: `pgserver: initdb ${canaries.join(" ")} (SQLSTATE 57P03)`,
    }));
    expect(res.status).toBe(201);
    const { fingerprint } = await body(res);
    const group = await env.DB.prepare("SELECT * FROM crash_groups WHERE fingerprint = ?").bind(fingerprint).first<Json>();
    expect(group!.title).toBe("*pgconn.PgError: SQLSTATE 57P03");
    const listed = await env.CRASHES.list({ prefix: `${today()}/1.4.2/${fingerprint}/` });
    const object = await env.CRASHES.get(listed.objects[0]!.key);
    const text = await new Response(object!.body.pipeThrough(new DecompressionStream("gzip"))).text();
    for (const canary of canaries) expect(text + JSON.stringify(group)).not.toContain(canary);
    expect(JSON.parse(text).message).toBe("SQLSTATE 57P03");
    const blank = await body(await post("/v1/report", report({ message: "karim.benali a cliqué" })));
    const stored = await env.CRASHES.list({ prefix: `${today()}/1.4.2/${blank.fingerprint}/` });
    const keys = stored.objects.map((o) => o.key).filter((k) => k.includes(blank.id));
    const raw = await new Response((await env.CRASHES.get(keys[0]!))!.body.pipeThrough(new DecompressionStream("gzip"))).text();
    expect(JSON.parse(raw).message).toBe("[texte retiré]");
    const named = await body(await post("/v1/report", report({ kind: "js_error", errorType: "karim.benali", message: "Load failed", frames: [], stack: "" })));
    const titled = await env.DB.prepare("SELECT title FROM crash_groups WHERE fingerprint = ?").bind(named.fingerprint).first<Json>();
    expect(titled!.title).toBe("[texte retiré]: Load failed");
  });

  it("groups frameless reports by their code, stably", async () => {
    const pg = (message: string) => report({ kind: "pg_start", frames: [], stack: "", message });
    const a = await body(await post("/v1/report", pg("PG_INITDB_FAILED")));
    const b = await body(await post("/v1/report", pg("PG_INITDB_FAILED")));
    const c = await body(await post("/v1/report", pg("PG_PORT_IN_USE")));
    const d = await body(await post("/v1/report", pg("karim.benali")));
    const e = await body(await post("/v1/report", pg("salma.idrissi")));
    expect(a.fingerprint).toBe(b.fingerprint);
    expect(a.fingerprint).not.toBe(c.fingerprint);
    expect(d.fingerprint).toBe(e.fingerprint);
  });

  it("reopens a fixed group when a newer version crashes again", async () => {
    const r = report({ frames: ["main.regression", "main.main"] });
    const { fingerprint } = await body(await post("/v1/report", r));
    await operator("PATCH", `/operator/telemetry/crashes/${fingerprint}`, { status: "fixed" });
    await post("/v1/report", report({ frames: r.frames }));
    expect((await env.DB.prepare("SELECT status FROM crash_groups WHERE fingerprint = ?").bind(fingerprint).first<Json>())!.status).toBe("fixed");
    await post("/v1/report", report({ frames: r.frames, app: { ...app, version: "1.6.0" } }));
    expect((await env.DB.prepare("SELECT status FROM crash_groups WHERE fingerprint = ?").bind(fingerprint).first<Json>())!.status).toBe("open");
  });

  it("keeps distinct pointer-receiver methods in distinct groups", async () => {
    const a = await body(await post("/v1/report", report({ frames: ["main.(*App).CalculatePayroll", "main.main"] })));
    const b = await body(await post("/v1/report", report({ frames: ["main.(*App).SaveExport", "main.main"] })));
    expect(a.fingerprint).not.toBe(b.fingerprint);
  });

  it("refuses free text in frames", async () => {
    expect((await post("/v1/report", report({ frames: ["salarié Karim Benali"] }))).status).toBe(400);
  });

  it("rejects unknown kinds and stale timestamps", async () => {
    expect((await post("/v1/report", report({ kind: "payroll" }))).status).toBe(400);
    expect((await post("/v1/report", report({ occurredAt: "2020-01-01T00:00:00Z" }))).status).toBe(400);
    expect((await post("/v1/report", report({ note: "hello" }))).status).toBe(400);
  });
});

describe("rate limits", () => {
  it("limits one install ID across IPs", async () => {
    const installId = uuid();
    const statuses: number[] = [];
    for (let i = 0; i < 25; i++) statuses.push((await post("/v1/report", report({ installId }))).status);
    expect(statuses.filter((s) => s === 201).length).toBeLessThanOrEqual(20);
    expect(statuses).toContain(429);
  });

  it("limits one IP across install IDs", async () => {
    const statuses: number[] = [];
    for (let i = 0; i < 65; i++) statuses.push((await post("/v1/events", { bad: true }, { ip: "203.0.113.200" })).status);
    expect(statuses).toContain(429);
  });
});

describe("operator", () => {
  it("serves the HTML page without data and protects the JSON", async () => {
    const { SELF } = await import("cloudflare:test");
    const page = await SELF.fetch("https://x/operator/telemetry");
    expect(page.headers.get("content-type")).toContain("text/html");
    expect((await operator("GET", "/operator/telemetry/summary", undefined, "wrong")).status).toBe(401);
    expect((await operator("GET", "/operator/telemetry/summary", undefined, OPERATOR.slice(0, -1) + "X")).status).toBe(401);
    const res = await operator("GET", "/operator/telemetry?format=json");
    expect(res.status).toBe(200);
    const summary = await body(res);
    expect(summary).toHaveProperty("crashFree");
    expect(summary).toHaveProperty("features");
  });

  it("is disabled when the token secret is too short", async () => {
    const request = new Request("https://x/operator/telemetry/crashes", { headers: { authorization: "Bearer short" } });
    expect((await worker.fetch(request, { ...env, TELEMETRY_OPERATOR_TOKEN: "short" } as never)).status).toBe(503);
  });

  it("purges by retention", async () => {
    await env.DB.prepare("INSERT INTO crash_samples (key, fingerprint, version, os, received_at) VALUES ('old', 'f', '1.0.0', 'linux', 0)").run();
    await env.DB.prepare("INSERT INTO daily_rollups (day, kind, name, version, os, value) VALUES ('2000-01-01', 'usage', 'x', '1', 'linux', 1)").run();
    await purge(env as never, Date.now());
    expect(await env.DB.prepare("SELECT 1 FROM crash_samples WHERE key = 'old'").first()).toBeNull();
    expect(await env.DB.prepare("SELECT 1 FROM daily_rollups WHERE day = '2000-01-01'").first()).toBeNull();
  });
});
