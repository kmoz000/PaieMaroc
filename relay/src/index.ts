import { timingSafeEqual } from "./crypto";
import { globalSettings, guardRoomRequest, throttleIP, throttleKey, updateGlobalSettings } from "./limits";
import { operatorPage } from "./operator-page";
import { HttpError, LIMIT_RANGES, ROOM_RE, errorResponse, isInt, isObject, json, parseJSON } from "./rules";
import type { Env } from "./types";

export { RoomDO } from "./room";

/**
 * Edge router. Room requests go to the room's Durable Object, which
 * authenticates them; operator requests are answered here from D1.
 * No CORS headers are ever sent: the only clients are the desktop app and the
 * same-origin operator page.
 */
export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    try {
      return await handle(request, env);
    } catch (err) {
      return errorResponse(err);
    }
  },
} satisfies ExportedHandler<Env>;

async function handle(request: Request, env: Env): Promise<Response> {
  const url = new URL(request.url);
  const path = url.pathname;
  if (request.method === "OPTIONS") throw new HttpError(405, "method_not_allowed", "CORS désactivé");
  if (path === "/v1/health") return json({ ok: true, protocol: 1, protocols: [1, 2] });
  if (path === "/operator" && request.method === "GET") return operatorPage();
  const room = /^\/v1\/rooms\/([^/]+)\/([a-z].*)$/.exec(path);
  if (room) {
    if (!ROOM_RE.test(room[1]!)) throw new HttpError(400, "bad_room", "identifiant de salle invalide");
    await guardRoomRequest(request, env, room[2]!);
    const stub = env.ROOMS.get(env.ROOMS.idFromName(room[1]!));
    return stub.fetch(request);
  }
  const backup = /^\/v1\/keybackup\/([^/]+)$/.exec(path);
  if (backup && request.method === "GET") return keyBackup(request, env, backup[1]!);
  if (path.startsWith("/v1/operator/")) return operator(request, env, url);
  throw new HttpError(404, "not_found", "route inconnue");
}

/**
 * V2.6: the owner's sealed identity for a device restoring without one, so no
 * member authentication. Throttled per client IP (5 / hour) and per room
 * (20 / day); every attempt counts, found or not.
 */
async function keyBackup(request: Request, env: Env, room: string): Promise<Response> {
  if (!ROOM_RE.test(room)) throw new HttpError(400, "bad_room", "identifiant de salle invalide");
  await throttleIP(request, env, "keybackup", 5, 3_600_000);
  await throttleKey(env, "keybackup_room", room, 20, 86_400_000, "room_rate_limited",
    "trop de tentatives de restauration pour ce groupe aujourd'hui, réessayez plus tard");
  const row = await env.DB.prepare("SELECT blob FROM key_backups WHERE room_id = ?").bind(room).first<{ blob: string }>();
  if (!row) throw new HttpError(404, "not_found", "aucune sauvegarde de clés pour ce groupe");
  return new Response(row.blob, {
    headers: { "content-type": "application/json; charset=utf-8", "cache-control": "no-store", "x-content-type-options": "nosniff" },
  });
}

function requireOperator(request: Request, env: Env): void {
  const secret = env.OPERATOR_TOKEN ?? "";
  if (secret.length < 32) throw new HttpError(503, "operator_disabled", "OPERATOR_TOKEN non configuré");
  const header = request.headers.get("authorization") ?? "";
  const token = header.startsWith("Bearer ") ? header.slice(7) : "";
  if (!timingSafeEqual(token, secret)) throw new HttpError(401, "unauthorized", "jeton opérateur invalide");
}

const ROOM_COLUMNS = `r.id, r.owner_kid AS ownerKid, r.label, r.created_at AS createdAt, r.epoch, r.head_seq AS headSeq,
  r.event_count AS eventCount, r.event_bytes AS eventBytes, r.last_event_at AS lastEventAt,
  r.rate_limit_bps AS rateLimitBps, r.token_max_uses AS tokenMaxUses, r.backup_enabled AS backupEnabled,
  r.backup_quota_bytes AS backupQuotaBytes, r.backup_used_bytes AS backupUsedBytes, r.suspended, r.protocol,
  r.max_clones_per_site AS maxClonesPerSite, r.max_branch_sites AS maxBranchSites,
  r.max_users_per_installation AS maxUsersPerInstallation,
  (SELECT count(*) FROM members m WHERE m.room_id = r.id AND m.status = 'active') AS activeMembers,
  (SELECT count(*) FROM members m WHERE m.room_id = r.id AND m.status = 'pending') AS pendingMembers,
  (SELECT count(*) FROM members m WHERE m.room_id = r.id AND m.status = 'revoked') AS revokedMembers,
  (SELECT max(last_seen_at) FROM members m WHERE m.room_id = r.id) AS lastSeenAt`;

function roomView(row: Record<string, unknown>) {
  return { ...row, backupEnabled: row.backupEnabled === 1, suspended: row.suspended === 1 };
}

async function operator(request: Request, env: Env, url: URL): Promise<Response> {
  requireOperator(request, env);
  const path = url.pathname;
  if (path === "/v1/operator/stats" && request.method === "GET") {
    const day = Date.now() - 86_400_000;
    const totals = await env.DB.prepare(
      `SELECT count(*) AS rooms, coalesce(sum(event_count), 0) AS events, coalesce(sum(event_bytes), 0) AS bytes,
              coalesce(sum(backup_enabled), 0) AS backupRooms, coalesce(sum(backup_used_bytes), 0) AS backupBytes,
              coalesce(sum(CASE WHEN last_event_at >= ? THEN 1 ELSE 0 END), 0) AS roomsActive24h
       FROM rooms`,
    ).bind(day).first();
    const members = await env.DB.prepare(
      `SELECT coalesce(sum(CASE WHEN status = 'active' THEN 1 ELSE 0 END), 0) AS active,
              coalesce(sum(CASE WHEN status = 'pending' THEN 1 ELSE 0 END), 0) AS pending,
              coalesce(sum(CASE WHEN status = 'revoked' THEN 1 ELSE 0 END), 0) AS revoked,
              coalesce(sum(CASE WHEN status = 'active' AND role != 'owner' THEN 1 ELSE 0 END), 0) AS subSites,
              coalesce(sum(CASE WHEN last_seen_at >= ? THEN 1 ELSE 0 END), 0) AS seen24h
       FROM members`,
    ).bind(day).first();
    return json({ ...totals, members });
  }
  if (path === "/v1/operator/settings") {
    if (request.method === "GET") return json({ settings: await globalSettings(env) });
    if (request.method === "PATCH") {
      const input = parseJSON(new Uint8Array(await request.arrayBuffer()));
      if (!isObject(input)) throw new HttpError(400, "bad_request", "corps invalide");
      return json({ settings: await updateGlobalSettings(env, input) });
    }
  }
  if (path === "/v1/operator/rooms" && request.method === "GET") {
    const { results } = await env.DB.prepare(`SELECT ${ROOM_COLUMNS} FROM rooms r ORDER BY r.created_at DESC LIMIT 1000`).all();
    return json({ rooms: results.map(roomView) });
  }
  const match = /^\/v1\/operator\/rooms\/([0-9a-f]{32})$/.exec(path);
  if (match) {
    const id = match[1]!;
    if (request.method === "GET") {
      const room = await env.DB.prepare(`SELECT ${ROOM_COLUMNS} FROM rooms r WHERE r.id = ?`).bind(id).first();
      if (!room) throw new HttpError(404, "room_not_found", "salle inconnue");
      const { results } = await env.DB.prepare(
        `SELECT kid, label, role, sites, kind, status, joined_at AS joinedAt, last_seen_at AS lastSeenAt, events,
                bytes_in AS bytesIn, bytes_out AS bytesOut FROM members WHERE room_id = ? ORDER BY joined_at`,
      ).bind(id).all();
      return json({ room: roomView(room), members: results });
    }
    if (request.method === "PATCH") {
      const input = parseJSON(new Uint8Array(await request.arrayBuffer()));
      if (!isObject(input)) throw new HttpError(400, "bad_request", "corps invalide");
      const patch: Record<string, number | boolean> = {};
      const ints: [string, number, number][] = [
        ["rateLimitBps", 1024, 100 * 1024 * 1024],
        ["tokenMaxUses", 1, 100],
        ["backupQuotaBytes", 0, 1024 ** 4],
        ...(Object.entries(LIMIT_RANGES) as [string, [number, number]][]).map(([key, [min, max]]): [string, number, number] => [key, min, max]),
      ];
      for (const [key, min, max] of ints) {
        if (input[key] === undefined) continue;
        if (!isInt(input[key], min, max)) throw new HttpError(400, "bad_request", `${key} doit être entre ${min} et ${max}`);
        patch[key] = input[key] as number;
      }
      for (const key of ["backupEnabled", "suspended"]) {
        if (input[key] === undefined) continue;
        if (typeof input[key] !== "boolean") throw new HttpError(400, "bad_request", `${key} doit être un booléen`);
        patch[key] = input[key] as boolean;
      }
      for (const key of Object.keys(input)) {
        if (!(key in patch)) throw new HttpError(400, "bad_request", `champ inconnu: ${key}`);
      }
      const stub = env.ROOMS.get(env.ROOMS.idFromName(id));
      return stub.fetch("https://room/internal/settings", { method: "POST", body: JSON.stringify(patch) });
    }
  }
  throw new HttpError(404, "not_found", "route inconnue");
}
