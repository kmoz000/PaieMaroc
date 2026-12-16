// Abuse limits applied at the edge, before a room's Durable Object is woken:
// per-IP counters keyed by a salted hash of CF-Connecting-IP (raw IPs are
// never stored) and operator-editable global settings.
import { sha256Hex, utf8 } from "./crypto";
import { HttpError, isInt } from "./rules";
import type { Env } from "./types";

export const GLOBAL_DEFAULTS = {
  registrations_open: 1,
  max_rooms: 10000,
  register_per_ip_day: 5,
  join_per_ip_hour: 60,
  default_max_clones_per_site: 5,
  default_max_branch_sites: 3,
  default_max_users_per_installation: 10,
} as const;
export type GlobalKey = keyof typeof GLOBAL_DEFAULTS;

export const GLOBAL_RANGES: Record<GlobalKey, [number, number]> = {
  registrations_open: [0, 1],
  max_rooms: [0, 10_000_000],
  register_per_ip_day: [1, 10_000],
  join_per_ip_hour: [1, 100_000],
  default_max_clones_per_site: [1, 1000],
  default_max_branch_sites: [0, 1000],
  default_max_users_per_installation: [1, 10_000],
};

export async function globalSettings(env: Env): Promise<Record<GlobalKey, number>> {
  const { results } = await env.DB.prepare("SELECT key, value FROM relay_settings").all<{ key: string; value: number }>();
  const out: Record<string, number> = { ...GLOBAL_DEFAULTS };
  for (const row of results) if (row.key in GLOBAL_DEFAULTS) out[row.key] = row.value;
  return out as Record<GlobalKey, number>;
}

export async function updateGlobalSettings(env: Env, patch: Record<string, unknown>): Promise<Record<GlobalKey, number>> {
  const updates: [GlobalKey, number][] = [];
  for (const [key, value] of Object.entries(patch)) {
    if (!(key in GLOBAL_DEFAULTS)) throw new HttpError(400, "bad_request", `champ inconnu: ${key}`);
    const [min, max] = GLOBAL_RANGES[key as GlobalKey];
    const number = typeof value === "boolean" ? Number(value) : value;
    if (!isInt(number, min, max)) throw new HttpError(400, "bad_request", `${key} doit être entre ${min} et ${max}`);
    updates.push([key as GlobalKey, number]);
  }
  if (updates.length) {
    await env.DB.batch(updates.map(([key, value]) =>
      env.DB.prepare("INSERT INTO relay_settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value").bind(key, value)));
  }
  return globalSettings(env);
}

/** Salted hash of the client IP; the salt is a worker secret. */
async function ipHash(request: Request, env: Env): Promise<string> {
  const ip = request.headers.get("cf-connecting-ip") ?? "unknown";
  const salt = env.IP_HASH_SALT ?? env.OPERATOR_TOKEN ?? "paie-relay";
  return (await sha256Hex(utf8(`PAIE-IP-v1\n${salt}\n${ip}`))).slice(0, 32);
}

/** Counts one request for this IP in the current window; 429 above limit. */
export async function throttleIP(request: Request, env: Env, bucket: string, limit: number, windowMs: number): Promise<void> {
  await throttleKey(env, bucket, await ipHash(request, env), limit, windowMs);
}

/** Counts one request for an opaque key (salted IP hash, room id) in the current window; 429 above limit. */
export async function throttleKey(
  env: Env, bucket: string, hash: string, limit: number, windowMs: number,
  code = "ip_rate_limited", message = "trop de requêtes depuis cette adresse, réessayez plus tard",
): Promise<void> {
  const now = Date.now();
  const window = Math.floor(now / windowMs);
  const row = await env.DB.prepare(
    `INSERT INTO ip_counters (bucket, ip_hash, window, count) VALUES (?, ?, ?, 1)
     ON CONFLICT (bucket, ip_hash, window) DO UPDATE SET count = count + 1 RETURNING count`,
  ).bind(bucket, hash, window).first<{ count: number }>();
  if (Math.random() < 0.02) {
    await env.DB.prepare("DELETE FROM ip_counters WHERE bucket = ? AND window < ?").bind(bucket, window - 1).run();
  }
  if ((row?.count ?? 0) > limit) {
    const retry = Math.max(1, Math.ceil(((window + 1) * windowMs - now) / 1000));
    throw new HttpError(429, code, message, { retryAfter: retry }, { "retry-after": String(retry) });
  }
}

/** Checks applied before a room request reaches its Durable Object. */
export async function guardRoomRequest(request: Request, env: Env, rest: string): Promise<void> {
  if (request.method !== "POST") return;
  if (rest === "register") {
    const settings = await globalSettings(env);
    if (!settings.registrations_open) throw new HttpError(403, "registrations_closed", "les nouvelles inscriptions sont fermées");
    await throttleIP(request, env, "register", settings.register_per_ip_day, 86_400_000);
    const rooms = await env.DB.prepare("SELECT count(*) AS n FROM rooms").first<{ n: number }>();
    if ((rooms?.n ?? 0) >= settings.max_rooms) throw new HttpError(503, "rooms_full", "capacité maximale du relais atteinte");
  } else if (rest === "join" || rest === "tokens") {
    const settings = await globalSettings(env);
    await throttleIP(request, env, "join", settings.join_per_ip_hour, 3_600_000);
  }
}
