// Measurement helpers of the performance / resilience specs: timings with
// p50/p95, process RSS, free-memory based dataset scaling, the seeder helper,
// results files, budgets and regression comparison. See ../README.md
// (« Performance & résilience »).
import { execFileSync, spawn, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { track } from "./harness.mjs";

const PERF_DIR = join(dirname(fileURLToPath(import.meta.url)), "..", "perf");
export const RESULTS_DIR = process.env.E2E_PERF_RESULTS || join(PERF_DIR, "results");
export const BUDGETS_FILE = join(PERF_DIR, "budgets.json");
const SEEDER = process.env.E2E_SEEDER;

/** Free + inactive + speculative + purgeable memory in MB (what macOS can hand out without swapping much). */
export function availableMemoryMB() {
  const text = execFileSync("vm_stat", { encoding: "utf8" });
  const pageSize = Number(/page size of (\d+)/.exec(text)?.[1] || 16384);
  const pages = (label) => Number(new RegExp(`${label}:\\s+(\\d+)`).exec(text)?.[1] || 0);
  return Math.round(((pages("Pages free") + pages("Pages inactive") + pages("Pages speculative") + pages("Pages purgeable")) * pageSize) / 1048576);
}

export function swapUsedMB() {
  const text = execFileSync("sysctl", ["-n", "vm.swapusage"], { encoding: "utf8" });
  return Math.round(Number(/used = ([\d.]+)M/.exec(text)?.[1] || 0));
}

/**
 * Dataset scale: PERF_SCALE wins; otherwise 1, or 0.5 below 2.5 GB available,
 * 0.25 below 1.2 GB. Logged so the results say what was measured.
 */
export function datasetScale() {
  if (process.env.PERF_SCALE) return Number(process.env.PERF_SCALE);
  const mb = availableMemoryMB();
  const scale = mb < 1200 ? 0.25 : mb < 2500 ? 0.5 : 1;
  console.log(`perf: mémoire disponible ${mb} MB, swap ${swapUsedMB()} MB → échelle des données ${scale}`);
  return scale;
}

export const scaled = (n, scale) => Math.max(10, Math.round(n * scale));

/** RSS in MB of one PID (0 when gone). */
export function rssMB(pid) {
  if (!pid) return 0;
  const result = spawnSync("ps", ["-o", "rss=", "-p", String(pid)], { encoding: "utf8" });
  return Math.round((Number(result.stdout.trim()) || 0) / 1024);
}

/** Sum of the RSS of the postmaster and its backends (shared buffers counted per process). */
export function postgresRssMB(postmaster) {
  if (!postmaster) return 0;
  const children = spawnSync("pgrep", ["-P", String(postmaster)], { encoding: "utf8" }).stdout.split(/\s+/).filter(Boolean);
  return [postmaster, ...children].reduce((sum, pid) => sum + rssMB(Number(pid)), 0);
}

export function percentile(values, p) {
  if (!values.length) return 0;
  const sorted = [...values].sort((a, b) => a - b);
  const index = Math.min(sorted.length - 1, Math.max(0, Math.ceil((p / 100) * sorted.length) - 1));
  return sorted[index];
}

export const round = (value, digits = 1) => Number(value.toFixed(digits));

/** Runs fn `reps` times; returns { ms (p50), p50, p95, min, max, n, last } in milliseconds. */
export async function timeit(fn, reps = 1) {
  const samples = [];
  let last;
  for (let i = 0; i < reps; i++) {
    const started = performance.now();
    last = await fn(i);
    samples.push(performance.now() - started);
  }
  return { p50: round(percentile(samples, 50)), p95: round(percentile(samples, 95)), min: round(Math.min(...samples)), max: round(Math.max(...samples)), n: reps, last };
}

/**
 * Times a bound Go method inside the page (performance.now around the call), so
 * that only durations cross the browser ↔ test boundary. Returns the same
 * shape as timeit, plus `summary`: the values at the dotted paths of `pick`
 * (e.g. ["rows.length", "grossTotalCentimes"]; "." = the whole result) in the last result.
 * An argument "$win:<name>" is replaced by window[<name>] in the page.
 */
export async function timeCall(view, method, args, { reps = 1, pick = [] } = {}) {
  return view.page.evaluate(async ([m, raw, n, paths]) => {
    // "$win:name" arguments are values kept in the page (window.name), so big
    // inputs (5000 employees) are not shipped from the test at each call.
    const a = raw.map((v) => (typeof v === "string" && v.startsWith("$win:") ? window[v.slice(5)] : v));
    const samples = [];
    let out;
    for (let i = 0; i < n; i++) {
      const started = performance.now();
      try {
        out = await window.go.main.App[m](...a);
      } catch (error) {
        throw new Error(`${m}: ${typeof error === "string" ? error : error?.message || JSON.stringify(error)}`);
      }
      samples.push(performance.now() - started);
    }
    const sorted = [...samples].sort((x, y) => x - y);
    const at = (p) => sorted[Math.min(sorted.length - 1, Math.max(0, Math.ceil(p * sorted.length) - 1))];
    const summary = {};
    for (const path of paths) summary[path] = path === "." ? out : path.split(".").reduce((v, k) => (v == null ? v : v[k]), out);
    return {
      p50: Math.round(at(0.5) * 10) / 10, p95: Math.round(at(0.95) * 10) / 10,
      min: Math.round(sorted[0] * 10) / 10, max: Math.round(sorted[sorted.length - 1] * 10) / 10, n, summary,
    };
  }, [method, args, reps, pick]);
}

/** Runs the seeder helper against the cluster of dataDir; returns its JSON output. */
export function seeder(dataDir, ...args) {
  if (!SEEDER || !existsSync(SEEDER)) throw new Error("E2E_SEEDER manquant (make e2e-perf)");
  const result = spawnSync(SEEDER, ["-data", dataDir, ...args], { encoding: "utf8", timeout: 600000 });
  if (result.status !== 0) throw new Error(`seeder ${args[0]}: ${result.stderr || result.stdout}`);
  return JSON.parse(result.stdout.trim().split("\n").pop());
}

/** Starts `seeder hold-lock` in the background; resolves when the lock is held. */
export async function holdLock(dataDir, seconds) {
  const child = track("seeder-lock", spawn(SEEDER, ["-data", dataDir, "hold-lock", "-seconds", String(seconds)], { stdio: ["ignore", "pipe", "pipe"] }));
  await new Promise((resolve, reject) => {
    child.stdout.on("data", (chunk) => { if (String(chunk).includes("locked")) resolve(); });
    child.once("exit", (code) => reject(new Error(`hold-lock a quitté (${code})`)));
  });
  return child;
}

/**
 * Collects metrics of one run. Each metric: { id, value, unit, size, ...extra }.
 * The budget key is `${id}@${size}` (size = dataset size, "-" when none), so
 * a run scaled down for low memory is compared with budgets of the same size.
 */
export class Recorder {
  constructor(suite) {
    this.suite = suite;
    this.metrics = [];
    this.notes = [];
    this.started = new Date();
  }

  add(id, value, { unit = "ms", size = "-", ...extra } = {}) {
    const metric = { id, value: typeof value === "number" ? round(value) : value, unit, size: String(size), ...extra };
    this.metrics = this.metrics.filter((m) => !(m.id === id && m.size === metric.size));
    this.metrics.push(metric);
    console.log(`perf: ${id}@${metric.size} = ${metric.value} ${unit}${extra.p95 !== undefined ? ` (p95 ${extra.p95})` : ""}`);
    return metric;
  }

  /** Adds a timing result of timeit/timeCall (value = p50). */
  timing(id, result, extra = {}) {
    return this.add(id, result.p50, { p95: result.p95, n: result.n, ...extra });
  }

  note(text) {
    this.notes.push(text);
    console.log(`perf: note: ${text}`);
  }

  /**
   * Writes <results>/<date>-<suite>.json and .md, then returns the budget
   * violations ([] when all good) and the regression table vs the previous run.
   */
  write(context = {}) {
    mkdirSync(RESULTS_DIR, { recursive: true });
    const stamp = this.started.toISOString().slice(0, 10);
    const base = `${stamp}-${this.suite}`;
    const previousFile = readdirSync(RESULTS_DIR)
      .filter((f) => f.endsWith(`-${this.suite}.json`) && f !== `${base}.json`)
      .sort().pop();
    // A same-day earlier run is kept as <base>.previous.json before overwriting.
    let previous = previousFile ? JSON.parse(readFileSync(join(RESULTS_DIR, previousFile), "utf8")) : null;
    if (existsSync(join(RESULTS_DIR, `${base}.json`))) {
      previous = JSON.parse(readFileSync(join(RESULTS_DIR, `${base}.json`), "utf8"));
      writeFileSync(join(RESULTS_DIR, `${base}.previous.json`), JSON.stringify(previous, null, 2));
    }
    const budgetDoc = existsSync(BUDGETS_FILE) ? JSON.parse(readFileSync(BUDGETS_FILE, "utf8")) : { budgets: {} };
    budgetDoc.budgets ||= {};
    // PERF_UPDATE_BUDGETS=1: (re)derive budgets from this run (value × 1.5,
    // floors 100 ms / 1 s / 10 MB) for every lower-is-better metric.
    if (process.env.PERF_UPDATE_BUDGETS === "1") {
      const floors = { ms: 100, s: 1, MB: 10 };
      for (const m of this.metrics) {
        if (m.budgetless || typeof m.value !== "number" || !(m.unit in floors)) continue;
        budgetDoc.budgets[`${m.id}@${m.size}`] = Math.max(floors[m.unit], Math.ceil(m.value * 1.5));
      }
      budgetDoc.updated = this.started.toISOString();
      writeFileSync(BUDGETS_FILE, JSON.stringify(budgetDoc, null, 2) + "\n");
      console.log(`perf: budgets mis à jour dans ${BUDGETS_FILE}`);
    }
    const budgets = budgetDoc.budgets;
    const prevByKey = new Map((previous?.metrics || []).map((m) => [`${m.id}@${m.size}`, m]));
    const violations = [];
    for (const metric of this.metrics) {
      const key = `${metric.id}@${metric.size}`;
      const budget = budgets[key];
      if (!metric.budgetless && typeof budget === "number" && typeof metric.value === "number") {
        metric.budget = budget;
        metric.withinBudget = metric.value <= budget;
        if (!metric.withinBudget) violations.push(`${key} = ${metric.value} ${metric.unit} > budget ${budget}`);
      }
      const prev = prevByKey.get(key);
      if (prev && typeof prev.value === "number" && prev.value > 0 && typeof metric.value === "number") {
        metric.previous = prev.value;
        metric.regressionPct = round(((metric.value - prev.value) / prev.value) * 100);
      }
    }
    const report = {
      suite: this.suite, date: this.started.toISOString(), durationS: round((Date.now() - this.started) / 1000),
      host: { availableMemoryMB: availableMemoryMB(), swapUsedMB: swapUsedMB() }, ...context,
      previousRun: previous?.date || null, notes: this.notes, violations, metrics: this.metrics,
    };
    writeFileSync(join(RESULTS_DIR, `${base}.json`), JSON.stringify(report, null, 2));
    const cell = (v) => (v === undefined || v === null ? "" : String(v));
    const lines = [
      `# Radex Paie & RH — ${this.suite} — ${report.date}`, "",
      `Durée ${report.durationS} s · mémoire dispo au début ${context.availableMemoryMBAtStart ?? "?"} MB · swap ${report.host.swapUsedMB} MB · échelle ${context.scale ?? 1}` +
        (previous ? ` · comparé à ${previous.date}` : ""), "",
      "| Mesure | Taille | Valeur | p95 | Unité | Budget | Préc. | Δ % |",
      "| --- | --- | ---: | ---: | --- | ---: | ---: | ---: |",
      ...this.metrics.map((m) => `| ${m.id} | ${m.size} | ${cell(m.value)} | ${cell(m.p95)} | ${m.unit} | ${cell(m.budget)}${m.withinBudget === false ? " DÉPASSÉ" : ""} | ${cell(m.previous)} | ${cell(m.regressionPct)} |`),
      "", ...(this.notes.length ? ["## Notes", "", ...this.notes.map((n) => `- ${n}`), ""] : []),
      ...(violations.length ? ["## Budgets dépassés", "", ...violations.map((v) => `- ${v}`), ""] : []),
    ];
    writeFileSync(join(RESULTS_DIR, `${base}.md`), lines.join("\n"));
    console.log(`perf: résultats écrits dans ${join(RESULTS_DIR, base)}.{json,md}`);
    return { violations, file: join(RESULTS_DIR, `${base}.json`) };
  }
}

/** Loads every page of a paginated binding into window[name] in the page; returns the count. */
export async function loadIntoPage(view, name, method, ...leading) {
  return view.page.evaluate(async ([n, m, lead]) => {
    const items = [];
    let cursor = "";
    for (let guard = 0; guard < 500; guard++) {
      const page = await window.go.main.App[m](...lead, cursor, "", 500);
      items.push(...(page.items || []));
      if (!page.nextCursor) break;
      cursor = page.nextCursor;
    }
    window[n] = items;
    return items.length;
  }, [name, method, leading]);
}
