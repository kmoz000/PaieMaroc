// Helpers of the upgrade-safety suite (see ../README.md, « Upgrade safety »).
import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join } from "node:path";
import { gunzipSync } from "node:zlib";
import { dump } from "../lib/sync-matrix.mjs";

export const UPGRADE_DIR = new URL(".", import.meta.url).pathname;
export const FIXTURES = join(UPGRADE_DIR, "fixtures");

/** The previous builds run.sh made: { version, bin, seeder, swaptool } (N-1, N-2). */
export function oldBuild(which = "OLD") {
  const dir = process.env[`E2E_${which}_DIR`];
  if (!dir) return null;
  return {
    dir,
    version: readFileSync(join(dir, "version"), "utf8").trim(),
    bin: join(dir, "bin", "RadexPaieRH"),
    seeder: join(dir, "bin", "seeder"),
    swaptool: join(dir, "bin", "swaptool"),
  };
}

export const NEW_VERSION = process.env.UPGRADE_NEW_VERSION || "";

/** Admin and restricted accounts of every fixture. */
export const FIXTURE_ADMIN = { username: "upg.admin", displayName: "Admin Upgrade", password: "Upg-Paie!2026-secure", role: "admin" };
export const FIXTURE_MANAGER = { username: "upg.gestion", displayName: "Gestion Upgrade", password: "Upg-Gestion!2026-x", role: "manager" };
export const OPEN_MONTH = "2026-12";
export const CLOSED_MONTH = "2026-06";
export const BANK_FORMATS = ["simt500", "iso20022", "csv"];

/** Users without secrets (username, role, display name, sites, modules). */
export async function users(view) {
  return (await view.call("ListUsers")).map((u) => ({
    username: u.username, role: u.role, displayName: u.displayName,
    siteIds: [...(u.siteIds || [])].sort(), allowedModules: [...(u.allowedModules || [])].sort(),
  })).sort((a, b) => a.username.localeCompare(b.username));
}

/** What the sync engine must keep across an upgrade (no keys). */
export async function relayInfo(view) {
  const s = await view.call("RelayStatus");
  return { configured: !!s.configured, enabled: !!s.enabled, room: s.room || "", roomLabel: s.roomLabel || "", label: s.label || "", role: s.role || "", isOwner: !!s.isOwner, lastSeq: s.lastSeq || 0, relayUrl: s.relayUrl || "" };
}

/**
 * Export files are compared byte for byte: every date they carry (SIMT 500
 * header, ISO 20022 CreDtTm / MsgId, execution date) comes from the period's
 * execution date (the 28th), never from the clock (exporter/exporter.go).
 */
export function normalizeExport(buffer) {
  return buffer.toString("latin1");
}

const sha = (text) => createHash("sha256").update(text).digest("hex");

/** Bank exports of `periods` (all sites) through SaveMultiPeriodExport; fingerprints of the normalized files. */
export async function bankExports(view, instance, periods, company) {
  const out = {};
  for (const period of periods) {
    for (const format of BANK_FORMATS) {
      const key = `${period}|${format}`;
      const before = new Set(readdirSync(instance.dialogs));
      try {
        const result = await view.call("SaveMultiPeriodExport", { format, company, periods: [period], batchNumber: 7, siteId: "ALL" });
        const path = result.path && existsSync(result.path) ? result.path
          : join(instance.dialogs, readdirSync(instance.dialogs).find((f) => !before.has(f) && !f.startsWith("next-")) || "missing");
        const raw = statSync(path).isDirectory() ? Buffer.alloc(0) : readFileSync(path);
        const body = path.endsWith(".zip") ? unzipAll(path) : raw;
        const text = normalizeExport(body);
        out[key] = { records: result.recordCount, total: result.totalCentimes, sha256: sha(text), size: text.length, file: path };
      } catch (error) {
        out[key] = { error: String(error.message).split("\n")[0].slice(0, 200) };
      }
    }
  }
  return out;
}

function unzipAll(path) {
  const r = spawnSync("/usr/bin/unzip", ["-p", path], { maxBuffer: 256 * 1024 * 1024 });
  return r.stdout || Buffer.alloc(0);
}

export async function companyForExports(view) {
  const s = await view.call("GetCompanySettings");
  return { name: s.name || "Société", affiliateCnss: s.affiliateCnss || "", rib: s.rib || "", participant: s.participant || "" };
}

/** Everything compared across an upgrade, read through the bindings of any version. */
export async function snapshot(view, instance) {
  const company = await companyForExports(view);
  return {
    dump: await dump(view),
    users: await users(view),
    relay: await relayInfo(view),
    exports: await bankExports(view, instance, [CLOSED_MONTH, OPEN_MONTH], company),
  };
}

export function readExpected(version) {
  return JSON.parse(gunzipSync(readFileSync(join(FIXTURES, `${version}.expected.json.gz`))).toString("utf8"));
}

export function fixtureVersions() {
  if (!existsSync(FIXTURES)) return [];
  return readdirSync(FIXTURES).filter((f) => f.endsWith(".tar.xz")).map((f) => f.replace(/\.tar\.xz$/, ""))
    .sort((a, b) => a.localeCompare(b, undefined, { numeric: true }));
}

/** Differences accepted on purpose: [{ version: "<=0.5.32" | "0.5.30" | "*", section, match, reason }]. */
export function acceptedDiffs() {
  const file = join(UPGRADE_DIR, "accepted-diffs.json");
  return existsSync(file) ? JSON.parse(readFileSync(file, "utf8")) : [];
}

const cmp = (a, b) => a.localeCompare(b, undefined, { numeric: true });
function versionMatches(rule, version) {
  if (!rule || rule === "*") return true;
  const m = /^(<=|<|>=|>)?(.+)$/.exec(rule);
  const c = cmp(version, m[2]);
  return { "<=": c <= 0, "<": c < 0, ">=": c >= 0, ">": c > 0 }[m[1]] ?? c === 0;
}

function parseLine(line) {
  const at = line.indexOf("{");
  if (at < 0) return null;
  try {
    return { prefix: line.slice(0, at), value: JSON.parse(line.slice(at)) };
  } catch {
    return null;
  }
}

/** Every key of `old` present in `neu` with the same value (new fields allowed). */
function subset(old, neu) {
  if (old === neu) return true;
  if (Array.isArray(old)) return Array.isArray(neu) && old.length === neu.length && old.every((v, i) => subset(v, neu[i]));
  if (old && typeof old === "object") return !!neu && typeof neu === "object" && Object.keys(old).every((k) => subset(old[k], neu[k]));
  return false;
}

function changedKeys(old, neu) {
  return Object.keys(old).filter((k) => !subset(old[k], neu?.[k])).map((k) => `${k}: ${JSON.stringify(old[k]).slice(0, 80)} → ${JSON.stringify(neu?.[k]).slice(0, 80)}`);
}

/**
 * Compares two dumps (lib/sync-matrix.mjs dump()) section by section. A line
 * matches when equal, or when its record (same prefix and id) holds every old
 * field with the same value: fields added by the newer version are allowed.
 * Returns [{ section, kind: "changed"|"missing"|"extra", line, detail }].
 */
export function compareDumps(old, neu, { sections } = {}) {
  const diffs = [];
  for (const section of sections || Object.keys(old)) {
    const oldLines = (old[section] || []).map(([, l]) => l);
    const newLines = (neu[section] || []).map(([, l]) => l);
    const unmatched = new Set(newLines);
    const byKey = new Map();
    for (const l of newLines) {
      const p = parseLine(l);
      const key = p ? `${p.prefix}#${p.value?.id ?? p.value?.employeeId ?? ""}` : null;
      if (key) byKey.set(key, [...(byKey.get(key) || []), l]);
    }
    for (const line of oldLines) {
      if (unmatched.has(line)) {
        unmatched.delete(line);
        continue;
      }
      const p = parseLine(line);
      const key = p ? `${p.prefix}#${p.value?.id ?? p.value?.employeeId ?? ""}` : null;
      const candidates = (key && byKey.get(key)) || [];
      const hit = candidates.find((c) => unmatched.has(c) && subset(p.value, parseLine(c).value));
      if (hit) {
        unmatched.delete(hit);
        continue;
      }
      const near = candidates.find((c) => unmatched.has(c));
      if (near) {
        unmatched.delete(near);
        diffs.push({ section, kind: "changed", line: line.slice(0, 160), detail: changedKeys(p.value, parseLine(near).value).slice(0, 6).join("; ") });
      } else {
        diffs.push({ section, kind: "missing", line: line.slice(0, 240) });
      }
    }
    for (const line of unmatched) diffs.push({ section, kind: "extra", line: line.slice(0, 240) });
  }
  return diffs;
}

/** Splits diffs into accepted (with their reason) and refused for `version`. */
export function triage(diffs, version) {
  const rules = acceptedDiffs().filter((r) => versionMatches(r.version, version));
  const accepted = [], refused = [];
  for (const d of diffs) {
    const rule = rules.find((r) => (!r.section || r.section === d.section) && (!r.kind || r.kind === d.kind)
      && new RegExp(r.match).test(`${d.line} ${d.detail || ""}`));
    (rule ? accepted : refused).push(rule ? { ...d, reason: rule.reason } : d);
  }
  return { accepted, refused };
}

export const formatDiffs = (list, max = 15) => list.slice(0, max)
  .map((d) => `  [${d.section}] ${d.kind}: ${d.line}${d.detail ? `\n      ${d.detail}` : ""}${d.reason ? `  (accepté : ${d.reason})` : ""}`)
  .join("\n") + (list.length > max ? `\n  … ${list.length - max} de plus` : "");
