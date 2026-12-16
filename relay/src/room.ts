import { DurableObject } from "cloudflare:workers";
import {
  admittedHash, b64, canonicalClaim, canonicalClaim2, canonicalEvent, canonicalEvent2, canonicalPolicy, canonicalPolicyV2, canonicalRequest,
  policyHash, canonicalRevocation, canonicalWrapSig, canonicalWrapSig2, eventHash, keysHash, kidOf, roomIdOf,
  sha256Hex, timingSafeEqual, unb64, verifyEd25519,
} from "./crypto";
import { globalSettings } from "./limits";
import {
  BACKUP_NAME_RE, DEFAULT_LIMITS, DEFAULT_SETTINGS, HASH_RE, HttpError, KID_RE, LIMITS, NONCE_RE, ROOM_RE, TOKEN_ID_RE,
  bucketCapacity, canGrant, coversDomain, errorResponse, isAdminRole, isBranchSites, isDomain, isGrantKind, isInt, isLabel, isObject,
  isRole, isScope, isSites, json, parseJSON, roleAllows, sitesSubset,
} from "./rules";
import type { Env } from "./types";

type Row = Record<string, SqlStorageValue>;

interface RoomRow {
  id: string;
  salt: string;
  owner_kid: string;
  label: string;
  created_at: number;
  epoch: number;
  head_seq: number;
  head_hash: string;
  rate_limit_bps: number;
  token_max_uses: number;
  backup_enabled: number;
  backup_quota_bytes: number;
  backup_used_bytes: number;
  suspended: number;
  /** 1 or 2 (PROTOCOL.md "Protocol v2"); fixed at registration. */
  protocol: number;
  max_clones_per_site: number;
  max_branch_sites: number;
  max_users_per_installation: number;
}

interface MemberRow {
  kid: string;
  label: string;
  role: string;
  sites: string;
  status: "pending" | "active" | "revoked";
  sig_pub: string;
  x_pub: string;
  kem_pub: string;
  issuer: string;
  iat: number;
  claim_sig: string;
  token_id: string;
  join_mac: string;
  joined_at: number;
  last_seen_at: number;
  revoked_by: string;
  revoke_after: number;
  revoke_ts: number;
  revoke_sig: string;
  /** v2: "main" | "clone" | "branch"; "" in v1 rooms. */
  kind: string;
}

interface Caller {
  kid: string;
  member: MemberRow | null;
}

interface MemberKeys {
  sigPub: Uint8Array;
  xPub: Uint8Array;
  kemPub: Uint8Array;
  label: string;
  encoded: { sigPub: string; xPub: string; kemPub: string };
}

const GENESIS = "0".repeat(64);

export const SCHEMA = `
CREATE TABLE IF NOT EXISTS room (
  id TEXT PRIMARY KEY, salt TEXT NOT NULL, owner_kid TEXT NOT NULL, label TEXT NOT NULL,
  created_at INTEGER NOT NULL, epoch INTEGER NOT NULL, head_seq INTEGER NOT NULL, head_hash TEXT NOT NULL,
  rate_limit_bps INTEGER NOT NULL, token_max_uses INTEGER NOT NULL, backup_enabled INTEGER NOT NULL,
  backup_quota_bytes INTEGER NOT NULL, backup_used_bytes INTEGER NOT NULL, suspended INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS members (
  kid TEXT PRIMARY KEY, label TEXT NOT NULL, role TEXT NOT NULL, sites TEXT NOT NULL, status TEXT NOT NULL,
  sig_pub TEXT NOT NULL, x_pub TEXT NOT NULL, kem_pub TEXT NOT NULL, issuer TEXT NOT NULL DEFAULT '',
  iat INTEGER NOT NULL DEFAULT 0, claim_sig TEXT NOT NULL DEFAULT '', token_id TEXT NOT NULL DEFAULT '',
  join_mac TEXT NOT NULL DEFAULT '', joined_at INTEGER NOT NULL, last_seen_at INTEGER NOT NULL DEFAULT 0,
  revoked_by TEXT NOT NULL DEFAULT '', revoke_after INTEGER NOT NULL DEFAULT 0, revoke_ts INTEGER NOT NULL DEFAULT 0,
  revoke_sig TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS tokens (
  id TEXT PRIMARY KEY, secret_hash TEXT NOT NULL, role TEXT NOT NULL, sites TEXT NOT NULL,
  max_uses INTEGER NOT NULL, uses INTEGER NOT NULL DEFAULT 0, expires_at INTEGER NOT NULL,
  created_by TEXT NOT NULL, created_at INTEGER NOT NULL, revoked INTEGER NOT NULL DEFAULT 0,
  sealed TEXT NOT NULL, sealed_epoch INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS wraps (
  epoch INTEGER NOT NULL, kid TEXT NOT NULL, wrap TEXT NOT NULL, by TEXT NOT NULL, sig TEXT NOT NULL,
  PRIMARY KEY (epoch, kid));
CREATE TABLE IF NOT EXISTS events (
  seq INTEGER PRIMARY KEY, prev TEXT NOT NULL, author TEXT NOT NULL, ts INTEGER NOT NULL, epoch INTEGER NOT NULL,
  scope TEXT NOT NULL, ct TEXT NOT NULL, sig TEXT NOT NULL, hash TEXT NOT NULL, size INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS nonces (nonce TEXT PRIMARY KEY, exp INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS nonces_exp ON nonces(exp);
CREATE TABLE IF NOT EXISTS backups (
  name TEXT PRIMARY KEY, size INTEGER NOT NULL, created_at INTEGER NOT NULL, created_by TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS policy (
  name TEXT PRIMARY KEY, value TEXT NOT NULL, ts INTEGER NOT NULL, sig TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS policy_chain (
  seq INTEGER PRIMARY KEY, prev TEXT NOT NULL, name TEXT NOT NULL, value TEXT NOT NULL, ts INTEGER NOT NULL,
  admitted TEXT NOT NULL, sig TEXT NOT NULL, hash TEXT NOT NULL);
`;

/**
 * Columns added after v1 rooms already existed: CREATE TABLE IF NOT EXISTS
 * does not add them to live objects, so each is added when missing.
 */
const UPGRADES: [table: string, column: string, definition: string][] = [
  ["room", "protocol", "INTEGER NOT NULL DEFAULT 1"],
  ["room", "max_clones_per_site", `INTEGER NOT NULL DEFAULT ${DEFAULT_LIMITS.maxClonesPerSite}`],
  ["room", "max_branch_sites", `INTEGER NOT NULL DEFAULT ${DEFAULT_LIMITS.maxBranchSites}`],
  ["room", "max_users_per_installation", `INTEGER NOT NULL DEFAULT ${DEFAULT_LIMITS.maxUsersPerInstallation}`],
  ["members", "kind", "TEXT NOT NULL DEFAULT ''"],
  ["tokens", "kind", "TEXT NOT NULL DEFAULT ''"],
  ["events", "domain", "TEXT NOT NULL DEFAULT ''"],
];

/** v2 key wraps: one per (epoch, domain, recipient). v1 rooms keep the `wraps` table. */
const SCHEMA_V2 = `
CREATE TABLE IF NOT EXISTS wraps2 (
  epoch INTEGER NOT NULL, domain TEXT NOT NULL, kid TEXT NOT NULL, wrap TEXT NOT NULL, by TEXT NOT NULL, sig TEXT NOT NULL,
  PRIMARY KEY (epoch, domain, kid));
`;

export function upgradeSchema(sql: SqlStorage): void {
  sql.exec(SCHEMA);
  sql.exec(SCHEMA_V2);
  const columns = new Map<string, Set<string>>();
  for (const [table, column, definition] of UPGRADES) {
    let names = columns.get(table);
    if (!names) {
      names = new Set(sql.exec(`PRAGMA table_info(${table})`).toArray().map((row) => String(row.name)));
      columns.set(table, names);
    }
    if (!names.has(column)) {
      sql.exec(`ALTER TABLE ${table} ADD COLUMN ${column} ${definition}`);
      names.add(column);
    }
  }
}

const GENESIS_POLICY = "0".repeat(64);

/** Owner-signed group policies and their defaults (absent = default). */
const POLICIES: Record<string, string> = { ownerOnlyAdmit: "0" };

/** One Durable Object per room: serialises the chain and holds membership. */
export class RoomDO extends DurableObject<Env> {
  private sql: SqlStorage;
  private buckets = new Map<string, { tokens: number; at: number }>();
  private seenMirror = new Map<string, number>();

  constructor(ctx: DurableObjectState, env: Env) {
    super(ctx, env);
    this.sql = ctx.storage.sql;
    ctx.blockConcurrencyWhile(async () => {
      upgradeSchema(this.sql);
    });
    ctx.setWebSocketAutoResponse(new WebSocketRequestResponsePair("ping", "pong"));
  }

  // ---------------------------------------------------------------- routing

  async fetch(request: Request): Promise<Response> {
    try {
      return await this.route(request);
    } catch (err) {
      return errorResponse(err);
    }
  }

  private async route(request: Request): Promise<Response> {
    const url = new URL(request.url);
    if (url.pathname.startsWith("/internal/")) return this.internal(request, url);
    const match = /^\/v1\/rooms\/([0-9a-f]{32})\/(.+)$/.exec(url.pathname);
    if (!match) throw new HttpError(404, "not_found", "route inconnue");
    const roomId = match[1]!;
    const rest = match[2]!;
    const method = request.method;
    const isBackup = rest.startsWith("backups/");
    const body = method === "GET" || method === "DELETE" ? new Uint8Array() : await readBody(request, isBackup, rest === "keybackup");

    if (rest === "register" && method === "POST") return this.register(request, url, roomId, body);
    const room = this.room();
    if (!room || room.id !== roomId) throw new HttpError(404, "room_not_found", "salle inconnue");
    if (rest === "join" && method === "POST") return this.join(request, url, room, body);

    const caller = await this.authenticate(request, url, body, null);
    const member = caller.member!;
    if (member.status === "revoked") throw new HttpError(403, "revoked", "membre révoqué");
    if (room.suspended) throw new HttpError(403, "suspended", "salle suspendue par l'opérateur");
    this.touch(room, member);
    // Every authenticated request costs tokens up front, whether it later
    // succeeds or not (backups are bounded by their quota instead).
    this.charge(room, member.kid, isBackup ? LIMITS.minCost : body.length);

    if (rest === "state" && method === "GET") return this.state(room, member);
    if (rest === "keys" && method === "GET") return this.myKeys(room, member);
    if (member.status !== "active") throw new HttpError(403, "pending", "membre en attente d'admission");

    if (rest === "ws" && method === "GET") return this.websocket(request, room, member);
    if (rest === "events" && method === "POST") return this.appendEvent(room, member, body);
    if (rest === "events" && method === "GET") return this.listEvents(url, room, member);
    if (rest === "keys" && method === "POST") return this.rekey(room, member, body);
    if (rest === "wraps" && method === "POST") return this.addWraps(room, member, body);
    if (rest === "keybackup" && (method === "PUT" || method === "DELETE")) return this.keyBackup(room, member, method, body);
    if (rest === "policy" && method === "POST") return this.setPolicy(room, member, body);
    if (rest === "tokens" && method === "POST") return this.createToken(room, member, body);
    if (rest === "tokens" && method === "GET") return this.listTokens(room, member);
    let m = /^tokens\/([A-Za-z0-9_-]{22})$/.exec(rest);
    if (m && method === "DELETE") return this.revokeToken(member, m[1]!);
    m = /^members\/([0-9a-f]{32})\/(admit|revoke|regrant)$/.exec(rest);
    if (m && method === "POST") {
      if (m[2] === "regrant") return this.regrant(room, member, m[1]!, body);
      return m[2] === "admit" ? this.admit(room, member, m[1]!, body) : this.revoke(room, member, m[1]!, body);
    }
    if ((rest === "backups" || rest.startsWith("backups/")) && room.protocol === 2 && member.sites !== "*") {
      // V2.10: full-database backups are sealed with the @all key; a branch site never reads them.
      throw new HttpError(403, "forbidden_backups", "les sauvegardes complètes sont réservées aux installations du site principal");
    }
    if (rest === "backups" && method === "GET") return this.listBackups(room);
    m = /^backups\/([^/]+)$/.exec(rest);
    if (m) {
      const name = decodeURIComponent(m[1]!);
      if (!BACKUP_NAME_RE.test(name)) throw new HttpError(400, "bad_name", "nom de sauvegarde invalide");
      if (method === "PUT") return this.putBackup(room, member, name, body);
      if (method === "GET") return this.getBackup(room, member, name);
      if (method === "DELETE") return this.deleteBackup(room, member, name);
    }
    throw new HttpError(404, "not_found", "route inconnue");
  }

  // ------------------------------------------------------------ helpers

  private room(): RoomRow | null {
    const rows = this.sql.exec("SELECT * FROM room LIMIT 1").toArray();
    return (rows[0] as unknown as RoomRow | undefined) ?? null;
  }

  private member(kid: string): MemberRow | null {
    const rows = this.sql.exec("SELECT * FROM members WHERE kid = ?", kid).toArray();
    return (rows[0] as unknown as MemberRow | undefined) ?? null;
  }

  /** Verifies the signed request headers (PROTOCOL.md §5). */
  private async authenticate(request: Request, url: URL, body: Uint8Array, selfKey: Uint8Array | null): Promise<Caller> {
    const kid = request.headers.get("x-paie-kid") ?? "";
    const ts = request.headers.get("x-paie-ts") ?? "";
    const nonce = request.headers.get("x-paie-nonce") ?? "";
    const sig = unb64(request.headers.get("x-paie-sig") ?? "");
    if (!KID_RE.test(kid) || !/^[0-9]{1,16}$/.test(ts) || !NONCE_RE.test(nonce) || !sig || sig.length !== 64) {
      throw new HttpError(401, "unauthenticated", "signature de requête manquante");
    }
    const now = Date.now();
    if (Math.abs(now - Number(ts)) > LIMITS.clockSkewMs) {
      throw new HttpError(401, "clock_skew", "horloge de l'ordinateur décalée (vérifiez la date et l'heure)");
    }
    let member: MemberRow | null = null;
    let sigPub = selfKey;
    if (!sigPub) {
      member = this.member(kid);
      if (!member) throw new HttpError(401, "unknown_member", "membre inconnu");
      sigPub = unb64(member.sig_pub)!;
    } else if ((await kidOf(sigPub)) !== kid) {
      throw new HttpError(401, "unauthenticated", "clé et identifiant incohérents");
    }
    const canonical = canonicalRequest(request.method, url.pathname, url.search.slice(1), ts, nonce, await sha256Hex(body));
    if (!(await verifyEd25519(sigPub, canonical, sig))) {
      throw new HttpError(401, "bad_signature", "signature de requête invalide");
    }
    // Synchronous from here: replay check and insert cannot interleave.
    this.sql.exec("DELETE FROM nonces WHERE exp < ?", now);
    const seen = this.sql.exec("SELECT 1 FROM nonces WHERE nonce = ?", nonce).toArray();
    if (seen.length) throw new HttpError(401, "replay", "requête rejouée");
    this.sql.exec("INSERT INTO nonces (nonce, exp) VALUES (?, ?)", nonce, now + LIMITS.nonceTtlMs);
    if (!selfKey) member = this.member(kid);
    return { kid, member };
  }

  /** Token bucket per member (PROTOCOL.md §9). Synchronous. */
  private charge(room: RoomRow, kid: string, bytes: number): void {
    const now = Date.now();
    const rate = room.rate_limit_bps;
    const capacity = bucketCapacity(rate);
    const bucket = this.buckets.get(kid) ?? { tokens: capacity, at: now };
    bucket.tokens = Math.min(capacity, bucket.tokens + ((now - bucket.at) / 1000) * rate);
    bucket.at = now;
    const cost = Math.max(LIMITS.minCost, bytes);
    if (bucket.tokens < cost) {
      this.buckets.set(kid, bucket);
      const retry = Math.max(1, Math.ceil((cost - bucket.tokens) / rate));
      throw new HttpError(429, "rate_limited", "débit de synchronisation dépassé", { retryAfter: retry }, { "retry-after": String(retry) });
    }
    bucket.tokens -= cost;
    this.buckets.set(kid, bucket);
  }

  private touch(room: RoomRow, member: MemberRow): void {
    const now = Date.now();
    this.sql.exec("UPDATE members SET last_seen_at = ? WHERE kid = ?", now, member.kid);
    const last = this.seenMirror.get(member.kid) ?? 0;
    if (now - last > 60_000) {
      this.seenMirror.set(member.kid, now);
      this.ctx.waitUntil(
        this.env.DB.prepare("UPDATE members SET last_seen_at = ? WHERE room_id = ? AND kid = ?").bind(now, room.id, member.kid).run(),
      );
    }
  }

  private broadcast(message: unknown): void {
    const data = JSON.stringify(message);
    for (const ws of this.ctx.getWebSockets()) {
      try {
        ws.send(data);
      } catch {
        // closed sockets are cleaned up by the runtime
      }
    }
  }

  private memberView(row: MemberRow, v2: boolean) {
    return {
      kid: row.kid, label: row.label, role: row.role, sites: row.sites, status: row.status,
      sigPub: row.sig_pub, xPub: row.x_pub, kemPub: row.kem_pub, issuer: row.issuer, iat: row.iat,
      claimSig: row.claim_sig, tokenId: row.token_id, joinMac: row.join_mac, joinedAt: row.joined_at,
      lastSeenAt: row.last_seen_at, revokedBy: row.revoked_by, revokeAfter: row.revoke_after, revokeTs: row.revoke_ts,
      revokeSig: row.revoke_sig, ...(v2 ? { kind: row.kind } : {}),
    };
  }

  private limitsView(room: RoomRow) {
    return {
      maxClonesPerSite: room.max_clones_per_site, maxBranchSites: room.max_branch_sites,
      maxUsersPerInstallation: room.max_users_per_installation,
    };
  }

  /** V2.2 usage: active members per site set (owner included) and distinct branch site ids. */
  private usageView() {
    const active = this.sql.exec("SELECT sites, kind FROM members WHERE status = 'active'").toArray();
    const clones: Record<string, number> = {};
    const branchSites = new Set<string>();
    for (const row of active) {
      const sites = String(row.sites);
      clones[sites] = (clones[sites] ?? 0) + 1;
      if (row.kind === "branch") for (const site of sites.split(",")) branchSites.add(site);
    }
    return { clones, branchSites: branchSites.size };
  }

  /**
   * V2.2 limits for `kid` taking the claim (sites, kind); `old` is its
   * current active claim on regrant. Synchronous. A change that does not add
   * to a count is never refused, even above a limit the operator lowered.
   */
  private checkLimits(room: RoomRow, kid: string, sites: string, kind: string, old: MemberRow | null): void {
    const others = this.sql.exec("SELECT sites, kind FROM members WHERE status = 'active' AND kid <> ?", kid).toArray();
    if (!old || old.sites !== sites) {
      const same = others.filter((row) => row.sites === sites).length + 1;
      if (same > room.max_clones_per_site) {
        throw new HttpError(409, "limit_clones",
          `nombre maximal d'installations pour ${sites === "*" ? "le site principal" : `les sites ${sites}`} atteint (${room.max_clones_per_site})`,
          { limit: room.max_clones_per_site });
      }
    }
    const union = new Set<string>();
    for (const row of others) if (row.kind === "branch") for (const site of String(row.sites).split(",")) union.add(site);
    const before = new Set(union);
    if (old?.kind === "branch") for (const site of old.sites.split(",")) before.add(site);
    if (kind === "branch") for (const site of sites.split(",")) union.add(site);
    if (union.size > room.max_branch_sites && union.size > before.size) {
      throw new HttpError(409, "limit_branches", `nombre maximal de sites annexes atteint (${room.max_branch_sites})`,
        { limit: room.max_branch_sites });
    }
  }

  private settingsView(room: RoomRow) {
    return {
      rateLimitBps: room.rate_limit_bps, tokenMaxUses: room.token_max_uses, backupEnabled: room.backup_enabled === 1,
      backupQuotaBytes: room.backup_quota_bytes, backupUsedBytes: room.backup_used_bytes, suspended: room.suspended === 1,
    };
  }

  // ------------------------------------------------------- registration

  private async register(request: Request, url: URL, roomId: string, body: Uint8Array): Promise<Response> {
    const input = parseJSON(body);
    if (!isObject(input)) throw badRequest("corps invalide");
    const protocol = input.protocol ?? 1;
    if (protocol !== 1 && protocol !== 2) throw badRequest("protocole inconnu");
    const v2 = protocol === 2;
    if (v2 ? input.wrap !== undefined || input.kind !== "main" : input.wraps !== undefined || input.kind !== undefined) {
      throw protocolMismatch(protocol);
    }
    if (!isObject(input.claim) || (v2 ? !Array.isArray(input.wraps) : !isObject(input.wrap))) throw badRequest("corps invalide");
    const salt = unb64(String(input.salt ?? ""));
    if (!salt || salt.length !== 16) throw badRequest("sel invalide");
    if (!isLabel(input.label)) throw badRequest("libellé invalide");
    const keys = parseMemberKeys(input.member);
    const iat = input.claim.iat;
    const claimSig = unb64(String(input.claim.sig ?? ""));
    if (!isInt(iat, 0, 1e15) || !claimSig) throw badRequest("revendication ou clé invalide");
    let wrap: Uint8Array | null = null;
    let wrapSig: Uint8Array | null = null;
    if (!v2) {
      const w = input.wrap as Record<string, unknown>;
      wrap = unb64(String(w.wrap ?? ""));
      wrapSig = unb64(String(w.sig ?? ""));
      if (!wrap || wrap.length !== LIMITS.wrapBytes || !wrapSig) throw badRequest("revendication ou clé invalide");
    }
    const caller = await this.authenticate(request, url, body, keys.sigPub);
    if (!ROOM_RE.test(roomId) || (await roomIdOf(keys.sigPub, salt)) !== roomId) {
      throw badRequest("identifiant de salle non dérivé de la clé du propriétaire");
    }
    const kh = await keysHash(keys.sigPub, keys.xPub, keys.kemPub);
    const claimOk = await verifyEd25519(keys.sigPub, v2
      ? canonicalClaim2(roomId, caller.kid, "owner", "*", kh, caller.kid, iat, "main")
      : canonicalClaim(roomId, caller.kid, "owner", "*", kh, caller.kid, iat), claimSig);
    let wraps2: Wrap2[] = [];
    if (v2) {
      // The owner's own wraps of epoch 1: "*" is required, site domains optional.
      wraps2 = await this.checkWraps2(roomId, keys.sigPub, input.wraps as unknown[], { epoch: 1, kid: caller.kid }, () => "*");
      if (!wraps2.some((w) => w.domain === "*")) throw badRequest("la clé du domaine commun (*) est requise");
    }
    const wrapOk = v2 || (await verifyEd25519(keys.sigPub, canonicalWrapSig(roomId, 1, caller.kid, await sha256Hex(wrap!)), wrapSig!));
    if (!claimOk || !wrapOk) throw badRequest("signature de revendication invalide");
    if (this.room()) throw new HttpError(409, "room_exists", "salle déjà enregistrée");
    const defaults = await globalSettings(this.env);
    const limits = {
      clones: defaults.default_max_clones_per_site, branches: defaults.default_max_branch_sites,
      users: defaults.default_max_users_per_installation,
    };
    const now = Date.now();
    // Reserve the room in D1 (unique primary key), then initialise the object.
    try {
      await this.env.DB.batch([
        this.env.DB.prepare(
          `INSERT INTO rooms (id, owner_kid, label, created_at, rate_limit_bps, token_max_uses, backup_enabled, backup_quota_bytes, suspended,
             protocol, max_clones_per_site, max_branch_sites, max_users_per_installation)
           VALUES (?, ?, ?, ?, ?, ?, 0, 0, 0, ?, ?, ?, ?)`,
        ).bind(roomId, caller.kid, input.label, now, DEFAULT_SETTINGS.rateLimitBps, DEFAULT_SETTINGS.tokenMaxUses,
          protocol, limits.clones, limits.branches, limits.users),
        this.env.DB.prepare(
          "INSERT INTO members (room_id, kid, label, role, sites, status, joined_at, last_seen_at, kind) VALUES (?, ?, ?, 'owner', '*', 'active', ?, ?, 'main')",
        ).bind(roomId, caller.kid, keys.label, now, now),
      ]);
    } catch {
      throw new HttpError(409, "room_exists", "salle déjà enregistrée");
    }
    if (this.room()) throw new HttpError(409, "room_exists", "salle déjà enregistrée");
    this.ctx.storage.transactionSync(() => {
      this.sql.exec(
        `INSERT INTO room (id, salt, owner_kid, label, created_at, epoch, head_seq, head_hash, rate_limit_bps, token_max_uses,
           backup_enabled, backup_quota_bytes, backup_used_bytes, suspended, protocol, max_clones_per_site, max_branch_sites,
           max_users_per_installation)
         VALUES (?, ?, ?, ?, ?, 1, 0, ?, ?, ?, 0, 0, 0, 0, ?, ?, ?, ?)`,
        roomId, b64(salt), caller.kid, input.label as string, now, GENESIS, DEFAULT_SETTINGS.rateLimitBps, DEFAULT_SETTINGS.tokenMaxUses,
        protocol, limits.clones, limits.branches, limits.users,
      );
      this.sql.exec(
        `INSERT INTO members (kid, label, role, sites, status, sig_pub, x_pub, kem_pub, issuer, iat, claim_sig, joined_at, last_seen_at, kind)
         VALUES (?, ?, 'owner', '*', 'active', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
        caller.kid, keys.label, keys.encoded.sigPub, keys.encoded.xPub, keys.encoded.kemPub, caller.kid, iat, b64(claimSig), now, now,
        v2 ? "main" : "",
      );
      if (v2) {
        this.assertNewWraps2(wraps2);
        for (const w of wraps2) this.insertWrap2(w, caller.kid);
      } else {
        this.sql.exec("INSERT INTO wraps (epoch, kid, wrap, by, sig) VALUES (1, ?, ?, ?, ?)", caller.kid, b64(wrap!), caller.kid, b64(wrapSig!));
      }
    });
    const room = this.room()!;
    if (!v2) return json({ room: roomId, epoch: 1, settings: this.settingsView(room) }, 201);
    return json({ room: roomId, epoch: 1, protocol: 2, settings: this.settingsView(room), limits: this.limitsView(room) }, 201);
  }

  private async join(request: Request, url: URL, room: RoomRow, body: Uint8Array): Promise<Response> {
    if (room.suspended) throw new HttpError(403, "suspended", "salle suspendue par l'opérateur");
    const input = parseJSON(body);
    if (!isObject(input)) throw badRequest("corps invalide");
    const tokenId = String(input.tokenId ?? "");
    const secret = unb64(String(input.secret ?? ""));
    const joinMac = unb64(String(input.joinMac ?? ""));
    if (!TOKEN_ID_RE.test(tokenId) || !secret || secret.length !== 32 || !joinMac || joinMac.length !== 32) {
      throw badRequest("jeton invalide");
    }
    const keys = parseMemberKeys(input.member);
    const caller = await this.authenticate(request, url, body, keys.sigPub);
    const secretHash = await sha256Hex(secret);
    const now = Date.now();
    // Synchronous from here: the use counter cannot be raced.
    const token = this.sql.exec("SELECT * FROM tokens WHERE id = ?", tokenId).toArray()[0] as Row | undefined;
    const valid = token !== undefined && timingSafeEqual(String(token.secret_hash), secretHash);
    if (!token || !valid) throw new HttpError(403, "bad_token", "jeton d'invitation invalide");
    if (token.revoked) throw new HttpError(403, "token_revoked", "jeton d'invitation révoqué");
    if (Number(token.expires_at) <= now) throw new HttpError(403, "token_expired", "jeton d'invitation expiré");
    if (Number(token.uses) >= Number(token.max_uses)) throw new HttpError(403, "token_exhausted", "jeton d'invitation déjà utilisé le nombre maximal de fois");
    if (this.member(caller.kid)) throw new HttpError(409, "member_exists", "cette instance est déjà membre");
    const pending = this.sql.exec("SELECT count(*) AS n FROM members WHERE status = 'pending'").one().n as number;
    const total = this.sql.exec("SELECT count(*) AS n FROM members WHERE status != 'revoked'").one().n as number;
    if (pending >= LIMITS.pendingMembers || total >= LIMITS.members) throw new HttpError(429, "too_many_members", "trop de membres");
    this.ctx.storage.transactionSync(() => {
      this.sql.exec("UPDATE tokens SET uses = uses + 1 WHERE id = ?", tokenId);
      this.sql.exec(
        `INSERT INTO members (kid, label, role, sites, status, sig_pub, x_pub, kem_pub, token_id, join_mac, joined_at, last_seen_at, kind)
         VALUES (?, ?, ?, ?, 'pending', ?, ?, ?, ?, ?, ?, ?, ?)`,
        caller.kid, keys.label, String(token.role), String(token.sites), keys.encoded.sigPub, keys.encoded.xPub, keys.encoded.kemPub,
        tokenId, b64(joinMac), now, now, String(token.kind),
      );
    });
    this.broadcast({ t: "member", kid: caller.kid, status: "pending" });
    await this.env.DB.prepare(
      "INSERT OR REPLACE INTO members (room_id, kid, label, role, sites, status, joined_at, last_seen_at, kind) VALUES (?, ?, ?, ?, ?, 'pending', ?, ?, ?)",
    ).bind(room.id, caller.kid, keys.label, String(token.role), String(token.sites), now, now, room.protocol === 2 ? String(token.kind) : "main").run();
    return json({ status: "pending", kid: caller.kid }, 202);
  }

  // ------------------------------------------------------------- reads

  private state(room: RoomRow, me: MemberRow): Response {
    const v2 = room.protocol === 2;
    const members = (this.sql.exec("SELECT * FROM members ORDER BY joined_at").toArray() as unknown as MemberRow[]).map((row) =>
      this.memberView(row, v2),
    );
    const view = {
      room: room.id, ownerKid: room.owner_kid, salt: room.salt, label: room.label, epoch: room.epoch,
      head: { seq: room.head_seq, hash: room.head_hash }, settings: this.settingsView(room),
      me: { kid: me.kid, role: me.role, sites: me.sites, status: me.status, ...(v2 ? { kind: me.kind } : {}) }, members,
      policies: this.policies(), policyChain: this.policyChain(), protocol: room.protocol,
    };
    if (!v2) return json(view);
    return json({ ...view, limits: this.limitsView(room), usage: this.usageView() });
  }

  private myKeys(room: RoomRow, me: MemberRow): Response {
    if (room.protocol === 2) {
      const wraps = this.sql.exec("SELECT epoch, domain, wrap, by, sig FROM wraps2 WHERE kid = ? ORDER BY epoch, domain", me.kid).toArray();
      return json({ wraps });
    }
    const wraps = this.sql.exec("SELECT epoch, wrap, by, sig FROM wraps WHERE kid = ? ORDER BY epoch", me.kid).toArray();
    return json({ wraps });
  }

  // ------------------------------------------------------------ members

  private async admit(room: RoomRow, caller: MemberRow, kid: string, body: Uint8Array): Promise<Response> {
    requireAdmin(caller);
    this.requireAdmitter(room, caller);
    const input = parseJSON(body);
    if (!isObject(input) || !Array.isArray(input.wraps)) throw badRequest("corps invalide");
    if (room.protocol === 2) return this.admit2(room, caller, kid, input);
    if (input.kind !== undefined || hasDomain(input.wraps)) throw protocolMismatch(1);
    const target = this.member(kid);
    if (!target || target.status !== "pending") throw new HttpError(409, "not_pending", "membre non en attente");
    const { role, sites, iat } = input;
    const claimSig = unb64(String(input.claimSig ?? ""));
    if (!isRole(role) || !isSites(sites) || !isInt(iat, 0, 1e15) || !claimSig) throw badRequest("revendication invalide");
    if (role !== target.role || sites !== target.sites) throw new HttpError(403, "grant_mismatch", "rôle ou sites différents de l'invitation");
    if (!canGrant(caller.role, caller.sites, role, sites)) throw new HttpError(403, "forbidden_grant", "vous ne pouvez pas accorder ce rôle");
    const callerKey = unb64(caller.sig_pub)!;
    const kh = await keysHash(unb64(target.sig_pub)!, unb64(target.x_pub)!, unb64(target.kem_pub)!);
    if (!(await verifyEd25519(callerKey, canonicalClaim(room.id, kid, role, sites, kh, caller.kid, iat), claimSig))) {
      throw badRequest("signature de revendication invalide");
    }
    const wraps = await this.checkWraps(room.id, callerKey, input.wraps, (w) => ({ epoch: w.epoch as number, kid }));
    const epochs = wraps.map((w) => w.epoch).sort((a, b) => a - b);
    // Synchronous from here.
    const current = this.room()!;
    this.requireAdmitter(current, caller);
    const fresh = this.member(kid);
    if (!fresh || fresh.status !== "pending") throw new HttpError(409, "not_pending", "membre non en attente");
    if (epochs.length !== current.epoch || epochs.some((e, i) => e !== i + 1)) {
      throw badRequest("une clé est requise pour chaque époque");
    }
    this.ctx.storage.transactionSync(() => {
      this.sql.exec("UPDATE members SET status = 'active', issuer = ?, iat = ?, claim_sig = ? WHERE kid = ?", caller.kid, iat, b64(claimSig), kid);
      for (const w of wraps) {
        this.sql.exec("INSERT OR REPLACE INTO wraps (epoch, kid, wrap, by, sig) VALUES (?, ?, ?, ?, ?)", w.epoch, kid, w.wrap, caller.kid, w.sig);
      }
    });
    this.broadcast({ t: "member", kid, status: "active" });
    await this.env.DB.prepare("UPDATE members SET status = 'active' WHERE room_id = ? AND kid = ?").bind(room.id, kid).run();
    return json({ kid, status: "active" });
  }

  /** V2.7 admit: claim2 of the token's kind, limits, "*" wraps for every epoch (site domains optional). */
  private async admit2(room: RoomRow, caller: MemberRow, kid: string, input: Record<string, unknown>): Promise<Response> {
    if (input.kind === undefined) throw protocolMismatch(2);
    const target = this.member(kid);
    if (!target || target.status !== "pending") throw new HttpError(409, "not_pending", "membre non en attente");
    const { role, sites, kind, iat } = input;
    const claimSig = unb64(String(input.claimSig ?? ""));
    if (!isRole(role) || !isSites(sites) || !isGrantKind(kind) || !isInt(iat, 0, 1e15) || !claimSig) throw badRequest("revendication invalide");
    if (role !== target.role || sites !== target.sites || kind !== target.kind) {
      throw new HttpError(403, "grant_mismatch", "rôle, sites ou type différents de l'invitation");
    }
    this.requireGrant(room, caller, role, sites, kind);
    const callerKey = unb64(caller.sig_pub)!;
    const kh = await keysHash(unb64(target.sig_pub)!, unb64(target.x_pub)!, unb64(target.kem_pub)!);
    if (!(await verifyEd25519(callerKey, canonicalClaim2(room.id, kid, role, sites, kh, caller.kid, iat, kind), claimSig))) {
      throw badRequest("signature de revendication invalide");
    }
    const wraps = await this.checkWraps2(room.id, callerKey, input.wraps as unknown[], { kid }, () => sites);
    // Synchronous from here.
    const current = this.room()!;
    this.requireAdmitter(current, caller);
    const fresh = this.member(kid);
    if (!fresh || fresh.status !== "pending") throw new HttpError(409, "not_pending", "membre non en attente");
    const common = wraps.filter((w) => w.domain === "*").map((w) => w.epoch).sort((a, b) => a - b);
    if (common.length !== current.epoch || common.some((e, i) => e !== i + 1) || wraps.some((w) => w.epoch > current.epoch)) {
      throw badRequest("une clé du domaine commun est requise pour chaque époque");
    }
    this.checkLimits(current, kid, sites, kind, null);
    this.ctx.storage.transactionSync(() => {
      this.sql.exec("UPDATE members SET status = 'active', issuer = ?, iat = ?, claim_sig = ? WHERE kid = ?", caller.kid, iat, b64(claimSig), kid);
      this.assertNewWraps2(wraps);
      for (const w of wraps) this.insertWrap2(w, caller.kid);
    });
    this.broadcast({ t: "member", kid, status: "active" });
    await this.env.DB.prepare("UPDATE members SET status = 'active' WHERE room_id = ? AND kid = ?").bind(room.id, kid).run();
    return json({ kid, status: "active", kind });
  }

  /**
   * V2.5 regrant: replaces an active member's claim. The caller must be
   * allowed to grant the new claim (v1 rules; branch: owner only) and to
   * manage the member as it is (the revocation rule), and the claim must be
   * newer than the current one.
   */
  private async regrant(room: RoomRow, caller: MemberRow, kid: string, body: Uint8Array): Promise<Response> {
    if (room.protocol !== 2) throw protocolMismatch(1);
    requireAdmin(caller);
    this.requireAdmitter(room, caller);
    const input = parseJSON(body);
    if (!isObject(input)) throw badRequest("corps invalide");
    const { role, sites, kind, iat } = input;
    const claimSig = unb64(String(input.claimSig ?? ""));
    if (!isRole(role) || !isSites(sites) || !isGrantKind(kind) || !isInt(iat, 0, 1e15) || !claimSig) throw badRequest("revendication invalide");
    const target = this.member(kid);
    if (!target || target.status !== "active") throw new HttpError(409, "not_active", "membre non actif");
    if (!canRevoke(caller, target)) throw new HttpError(403, "forbidden", "modification hors de votre rôle ou de vos sites");
    if (target.kind === "branch" && caller.kid !== room.owner_kid) {
      throw new HttpError(403, "owner_only_branch", "seul le propriétaire du groupe peut gérer un site annexe");
    }
    this.requireGrant(room, caller, role, sites, kind);
    const kh = await keysHash(unb64(target.sig_pub)!, unb64(target.x_pub)!, unb64(target.kem_pub)!);
    if (!(await verifyEd25519(unb64(caller.sig_pub)!, canonicalClaim2(room.id, kid, role, sites, kh, caller.kid, iat, kind), claimSig))) {
      throw badRequest("signature de revendication invalide");
    }
    // Synchronous from here.
    const current = this.room()!;
    this.requireAdmitter(current, caller);
    const fresh = this.member(kid);
    if (!fresh || fresh.status !== "active") throw new HttpError(409, "not_active", "membre non actif");
    if (iat <= fresh.iat) throw new HttpError(409, "stale_claim", "une revendication plus récente est déjà enregistrée");
    // Claims this member issued must stay grantable by its new claim, or clients could no longer verify them.
    const dependents = this.sql.exec("SELECT role, sites FROM members WHERE issuer = ? AND kid <> ? AND status = 'active'", kid, kid).toArray();
    if (dependents.some((row) => !canGrant(role, sites, String(row.role), String(row.sites)))) {
      throw new HttpError(409, "dependent_claims", "ce membre a admis des instances que la nouvelle revendication ne couvre plus : réémettez-les d'abord");
    }
    this.checkLimits(current, kid, sites, kind, fresh);
    this.sql.exec(
      "UPDATE members SET role = ?, sites = ?, kind = ?, issuer = ?, iat = ?, claim_sig = ? WHERE kid = ?",
      role, sites, kind, caller.kid, iat, b64(claimSig), kid,
    );
    this.broadcast({ t: "member", kid, status: "active" });
    await this.env.DB.prepare("UPDATE members SET role = ?, sites = ?, kind = ? WHERE room_id = ? AND kid = ?")
      .bind(role, sites, kind, room.id, kid).run();
    return json({ kid, role, sites, kind, iat, status: "active" });
  }

  /** v1 grant rules plus V2.1: a branch is granted by the owner only, with explicit non-main sites. */
  private requireGrant(room: RoomRow, caller: MemberRow, role: string, sites: string, kind: string): void {
    if (!canGrant(caller.role, caller.sites, role, sites)) throw new HttpError(403, "forbidden_grant", "vous ne pouvez pas accorder ce rôle");
    if (kind === "branch") {
      if (caller.kid !== room.owner_kid) throw new HttpError(403, "owner_only_branch", "seul le propriétaire du groupe peut gérer un site annexe");
      if (!isBranchSites(sites)) throw badRequest("un site annexe nomme ses sites, jamais * ni SITE-01");
    }
  }

  // ----------------------------------------------------------- policies

  /** The latest statement of the v2 chain wins; v1 rows are frozen once the chain started. */
  private policyValue(name: string): string {
    const head = this.sql.exec("SELECT value FROM policy_chain WHERE name = ? ORDER BY seq DESC LIMIT 1", name).toArray()[0];
    if (head) return String(head.value);
    const row = this.sql.exec("SELECT value FROM policy WHERE name = ?", name).toArray()[0];
    return row ? String(row.value) : POLICIES[name]!;
  }

  /** Signed v1 policy statements, so clients verify them against the owner key. */
  private policies() {
    return this.sql.exec("SELECT name, value, ts, sig FROM policy ORDER BY name").toArray();
  }

  /** The whole v2 policy chain, oldest first: clients detect gaps and rollbacks. */
  private policyChain() {
    return this.sql.exec("SELECT seq, prev, name, value, ts, admitted, sig FROM policy_chain ORDER BY seq").toArray().map((row) => ({
      v: 2, seq: Number(row.seq), prev: String(row.prev), name: String(row.name), value: String(row.value), ts: Number(row.ts),
      admitted: JSON.parse(String(row.admitted)) as string[], sig: String(row.sig),
    }));
  }

  /** Members admitted by someone other than the owner, as an "on" statement must snapshot them. */
  private adminAdmitted(room: RoomRow): string[] {
    return this.sql
      .exec("SELECT kid FROM members WHERE issuer <> '' AND issuer <> ? AND status IN ('active', 'revoked') ORDER BY kid", room.owner_kid)
      .toArray()
      .map((row) => String(row.kid));
  }

  /** Where the next v2 statement must link: chain head, else the v1 statement (migration), else genesis. */
  private async policyLink(room: RoomRow): Promise<{ seq: number; prev: string; ts: number }> {
    const head = this.sql.exec("SELECT seq, ts, hash FROM policy_chain ORDER BY seq DESC LIMIT 1").toArray()[0];
    if (head) return { seq: Number(head.seq) + 1, prev: String(head.hash), ts: Number(head.ts) };
    const legacy = this.sql.exec("SELECT name, value, ts FROM policy WHERE name = 'ownerOnlyAdmit'").toArray()[0];
    if (!legacy) return { seq: 1, prev: GENESIS_POLICY, ts: 0 };
    const canonical = canonicalPolicy(room.id, String(legacy.name), String(legacy.value), Number(legacy.ts));
    return { seq: 1, prev: await policyHash(canonical), ts: Number(legacy.ts) };
  }

  /** "Seul le propriétaire peut admettre de nouvelles instances". */
  private requireAdmitter(room: RoomRow, caller: MemberRow): void {
    if (this.policyValue("ownerOnlyAdmit") === "1" && caller.kid !== room.owner_kid) {
      throw new HttpError(403, "owner_only_admission", "seul le propriétaire du groupe peut admettre de nouvelles instances");
    }
  }

  private async setPolicy(room: RoomRow, caller: MemberRow, body: Uint8Array): Promise<Response> {
    if (caller.kid !== room.owner_kid) throw new HttpError(403, "forbidden", "réservé au propriétaire du groupe");
    const input = parseJSON(body);
    if (!isObject(input)) throw badRequest("corps invalide");
    if (input.v === 2) return this.appendPolicy(room, caller, input);
    if (this.sql.exec("SELECT 1 FROM policy_chain LIMIT 1").toArray().length) {
      throw new HttpError(409, "policy_v2", "le groupe utilise la chaîne de règles v2 : mettez à jour l'application");
    }
    const { name, value, ts } = input;
    const sig = unb64(String(input.sig ?? ""));
    if (typeof name !== "string" || !(name in POLICIES) || (value !== "0" && value !== "1") || !isInt(ts, 0, 1e15) || !sig) {
      throw badRequest("règle de groupe invalide");
    }
    if (Math.abs(Date.now() - ts) > LIMITS.clockSkewMs) throw badRequest("horodatage hors délai");
    if (!(await verifyEd25519(unb64(caller.sig_pub)!, canonicalPolicy(room.id, name, value, ts), sig))) {
      throw badRequest("signature de règle invalide");
    }
    // Synchronous from here: statements only move forward in time.
    if (this.sql.exec("SELECT 1 FROM policy_chain LIMIT 1").toArray().length) {
      throw new HttpError(409, "policy_v2", "le groupe utilise la chaîne de règles v2 : mettez à jour l'application");
    }
    const previous = this.sql.exec("SELECT ts FROM policy WHERE name = ?", name).toArray()[0];
    if (previous && Number(previous.ts) >= ts) throw new HttpError(409, "stale_policy", "règle plus récente déjà enregistrée");
    this.sql.exec("INSERT OR REPLACE INTO policy VALUES (?, ?, ?, ?)", name, value, ts, b64(sig));
    this.broadcast({ t: "settings" });
    return json({ name, value, ts });
  }

  /**
   * PAIE-POLICY-v2: the next statement of the owner policy chain. It must
   * follow the stored head (seq + 1, prev = head hash, newer ts) and an "on"
   * statement must snapshot exactly the members admitted by an admin, so an
   * admission racing the toggle forces the owner to re-sign.
   */
  private async appendPolicy(room: RoomRow, caller: MemberRow, input: Record<string, unknown>): Promise<Response> {
    const { seq, prev, name, value, ts, admitted } = input;
    const sig = unb64(String(input.sig ?? ""));
    if (
      !isInt(seq, 1, 1e9) || typeof prev !== "string" || !HASH_RE.test(prev) || typeof name !== "string" || !(name in POLICIES) ||
      (value !== "0" && value !== "1") || !isInt(ts, 0, 1e15) || !sig || !Array.isArray(admitted) ||
      admitted.length > LIMITS.policyAdmitted ||
      !admitted.every((kid, i) => typeof kid === "string" && KID_RE.test(kid) && (i === 0 || admitted[i - 1] < kid)) ||
      (value === "0" && admitted.length > 0)
    ) {
      throw badRequest("règle de groupe invalide");
    }
    const kids = admitted as string[];
    if (Math.abs(Date.now() - ts) > LIMITS.clockSkewMs) throw badRequest("horodatage hors délai");
    const canonical = canonicalPolicyV2(room.id, seq, prev, name, value, ts, await admittedHash(kids));
    if (!(await verifyEd25519(unb64(caller.sig_pub)!, canonical, sig))) throw badRequest("signature de règle invalide");
    const hash = await policyHash(canonical);
    const link = await this.policyLink(room);
    // Synchronous from here: re-read the link (chain length and, for the
    // first statement, the v1 row it was hashed from); the chain grows by one.
    const fresh = this.sql.exec("SELECT count(*) AS n FROM policy_chain").toArray()[0];
    const legacy = this.sql.exec("SELECT ts FROM policy WHERE name = 'ownerOnlyAdmit'").toArray()[0];
    if (link.seq === 1 && Number(legacy?.ts ?? 0) !== link.ts) {
      throw new HttpError(409, "stale_policy", "la règle ne suit pas la dernière règle enregistrée");
    }
    if (Number(fresh?.n ?? 0) >= LIMITS.policyStatements) {
      throw new HttpError(409, "policy_chain_full", "nombre maximal de changements de règle atteint");
    }
    if (Number(fresh?.n ?? 0) + 1 !== link.seq || seq !== link.seq || prev !== link.prev || ts <= link.ts) {
      throw new HttpError(409, "stale_policy", "la règle ne suit pas la dernière règle enregistrée");
    }
    if (value === "1" && this.adminAdmitted(room).join(",") !== kids.join(",")) {
      throw new HttpError(409, "policy_snapshot", "la liste des membres admis a changé : réessayez");
    }
    this.sql.exec("INSERT INTO policy_chain VALUES (?, ?, ?, ?, ?, ?, ?, ?)", seq, prev, name, value, ts, JSON.stringify(kids), b64(sig), hash);
    this.broadcast({ t: "settings" });
    return json({ seq, name, value, ts });
  }

  private async revoke(room: RoomRow, caller: MemberRow, kid: string, body: Uint8Array): Promise<Response> {
    requireAdmin(caller);
    const input = parseJSON(body);
    if (!isObject(input)) throw badRequest("corps invalide");
    const { afterSeq, ts } = input;
    const sig = unb64(String(input.sig ?? ""));
    if (!isInt(afterSeq, 0, Number.MAX_SAFE_INTEGER) || !isInt(ts, 0, 1e15) || !sig) throw badRequest("révocation non signée");
    const target = this.member(kid);
    if (!target || target.status === "revoked") throw new HttpError(404, "not_member", "membre inconnu ou déjà révoqué");
    if (!canRevoke(caller, target)) throw new HttpError(403, "forbidden", "révocation hors de votre rôle ou de vos sites");
    if (Math.abs(Date.now() - ts) > LIMITS.clockSkewMs) throw badRequest("horodatage de révocation hors délai");
    const canonical = canonicalRevocation(room.id, kid, caller.kid, afterSeq, ts);
    if (!(await verifyEd25519(unb64(caller.sig_pub)!, canonical, sig))) throw badRequest("signature de révocation invalide");
    // Synchronous from here.
    const fresh = this.member(kid);
    if (!fresh || fresh.status === "revoked") throw new HttpError(404, "not_member", "membre inconnu ou déjà révoqué");
    if (afterSeq > this.room()!.head_seq) throw badRequest("position de révocation au-delà de la chaîne");
    this.sql.exec(
      "UPDATE members SET status = 'revoked', revoked_by = ?, revoke_after = ?, revoke_ts = ?, revoke_sig = ? WHERE kid = ?",
      caller.kid, afterSeq, ts, b64(sig), kid,
    );
    for (const ws of this.ctx.getWebSockets(kid)) {
      try {
        ws.close(4003, "revoked");
      } catch {
        // already closed
      }
    }
    this.broadcast({ t: "member", kid, status: "revoked" });
    await this.env.DB.prepare("UPDATE members SET status = 'revoked' WHERE room_id = ? AND kid = ?").bind(room.id, kid).run();
    return json({ kid, status: "revoked", epoch: room.epoch, rekeyRequired: target.status === "active" });
  }

  private async rekey(room: RoomRow, caller: MemberRow, body: Uint8Array): Promise<Response> {
    if (room.protocol === 2) return this.rekey2(room, caller, body);
    requireAdmin(caller);
    const input = parseJSON(body);
    if (!isObject(input) || !Array.isArray(input.wraps) || !isInt(input.epoch, 2, 1e9)) throw badRequest("corps invalide");
    if (hasDomain(input.wraps)) throw protocolMismatch(1);
    const epoch = input.epoch;
    const wraps = await this.checkWraps(room.id, unb64(caller.sig_pub)!, input.wraps, (w) => ({ epoch, kid: String(w.kid ?? "") }));
    // Synchronous from here.
    const current = this.room()!;
    if (epoch !== current.epoch + 1) throw new HttpError(409, "epoch_conflict", "époque inattendue", { epoch: current.epoch });
    const active = (this.sql.exec("SELECT kid FROM members WHERE status = 'active'").toArray() as { kid: string }[]).map((r) => r.kid).sort();
    const covered = wraps.map((w) => w.kid).sort();
    if (active.length !== covered.length || active.some((k, i) => k !== covered[i])) {
      throw new HttpError(409, "members_changed", "la nouvelle clé doit couvrir exactement les membres actifs");
    }
    this.ctx.storage.transactionSync(() => {
      for (const w of wraps) this.sql.exec("INSERT INTO wraps (epoch, kid, wrap, by, sig) VALUES (?, ?, ?, ?, ?)", epoch, w.kid, w.wrap, caller.kid, w.sig);
      this.sql.exec("UPDATE room SET epoch = ?", epoch);
    });
    this.broadcast({ t: "rekey", epoch });
    await this.env.DB.prepare("UPDATE rooms SET epoch = ? WHERE id = ?").bind(epoch, room.id).run();
    return json({ epoch });
  }

  /**
   * V2.3 rotation: owner or all-sites admin. The new epoch's domains are the
   * ones in the request; "*" and every site named in an active claim are
   * required, and each domain is wrapped to exactly the active members whose
   * claim covers it.
   */
  private async rekey2(room: RoomRow, caller: MemberRow, body: Uint8Array): Promise<Response> {
    requireRoomWide(caller);
    const input = parseJSON(body);
    if (!isObject(input) || !Array.isArray(input.wraps) || !isInt(input.epoch, 2, 1e9)) throw badRequest("corps invalide");
    const epoch = input.epoch;
    // Revoked or pending recipients fail the exact-coverage check below (409), as in v1.
    const wraps = await this.checkWraps2(room.id, unb64(caller.sig_pub)!, input.wraps, { epoch }, (kid) => this.member(kid)?.sites ?? null);
    // Synchronous from here.
    const current = this.room()!;
    if (epoch !== current.epoch + 1) throw new HttpError(409, "epoch_conflict", "époque inattendue", { epoch: current.epoch });
    const active = this.sql.exec("SELECT kid, sites FROM members WHERE status = 'active'").toArray()
      .map((row) => ({ kid: String(row.kid), sites: String(row.sites) }));
    const domains = new Set(wraps.map((w) => w.domain));
    domains.add("*");
    for (const m of active) if (m.sites !== "*") for (const site of m.sites.split(",")) domains.add(site);
    const expected: string[] = [];
    for (const domain of domains) for (const m of active) if (coversDomain(m.sites, domain)) expected.push(`${domain}/${m.kid}`);
    const given = wraps.map((w) => `${w.domain}/${w.kid}`);
    expected.sort();
    given.sort();
    if (expected.length !== given.length || expected.some((k, i) => k !== given[i])) {
      throw new HttpError(409, "members_changed", "la nouvelle clé doit couvrir exactement les membres actifs de chaque domaine");
    }
    this.ctx.storage.transactionSync(() => {
      this.assertNewWraps2(wraps);
      for (const w of wraps) this.insertWrap2(w, caller.kid);
      this.sql.exec("UPDATE room SET epoch = ?", epoch);
    });
    this.broadcast({ t: "rekey", epoch });
    await this.env.DB.prepare("UPDATE rooms SET epoch = ? WHERE id = ?").bind(epoch, room.id).run();
    return json({ epoch });
  }

  /** V2.3 POST /wraps: wraps of existing epochs (new domain, upgraded member); owner or all-sites admin. */
  private async addWraps(room: RoomRow, caller: MemberRow, body: Uint8Array): Promise<Response> {
    if (room.protocol !== 2) throw protocolMismatch(1);
    requireRoomWide(caller);
    const input = parseJSON(body);
    if (!isObject(input) || !Array.isArray(input.wraps)) throw badRequest("corps invalide");
    const wraps = await this.checkWraps2(room.id, unb64(caller.sig_pub)!, input.wraps, {}, (kid) => this.activeSites(kid));
    // Synchronous from here: recipients may have changed during the awaits.
    const current = this.room()!;
    if (wraps.some((w) => w.epoch > current.epoch)) {
      throw new HttpError(409, "epoch_conflict", "époque inexistante : utilisez la rotation de clé", { epoch: current.epoch });
    }
    for (const w of wraps) {
      const sites = this.activeSites(w.kid);
      if (sites === null) throw new HttpError(409, "not_active", "destinataire non actif");
      if (!coversDomain(sites, w.domain)) throw new HttpError(403, "domain_not_covered", "le destinataire n'a pas accès à ce domaine");
    }
    this.ctx.storage.transactionSync(() => {
      this.assertNewWraps2(wraps);
      for (const w of wraps) this.insertWrap2(w, caller.kid);
    });
    return json({ count: wraps.length });
  }

  private activeSites(kid: string): string | null {
    const member = this.member(kid);
    return member && member.status === "active" ? member.sites : null;
  }

  /**
   * First wrap wins: an (epoch, domain, member) that already has a different
   * wrap is refused (409 wrap_exists), so two key masters can never give
   * members two different keys for one domain. Resending the same wrap is
   * accepted (idempotent retry). Checked for the whole batch before any
   * insert, so a refusal stores nothing.
   */
  private assertNewWraps2(wraps: Wrap2[]): void {
    for (const w of wraps) {
      const row = this.sql.exec("SELECT wrap FROM wraps2 WHERE epoch = ? AND domain = ? AND kid = ?", w.epoch, w.domain, w.kid).toArray()[0];
      if (row && String(row.wrap) !== w.wrap) {
        throw new HttpError(409, "wrap_exists", "une clé existe déjà pour ce domaine : relisez les clés", { epoch: w.epoch, domain: w.domain });
      }
    }
  }

  private insertWrap2(w: Wrap2, by: string): void {
    this.sql.exec(
      "INSERT OR REPLACE INTO wraps2 (epoch, domain, kid, wrap, by, sig) VALUES (?, ?, ?, ?, ?, ?)", w.epoch, w.domain, w.kid, w.wrap, by, w.sig,
    );
  }

  /**
   * Validates v2 wraps `{epoch?, domain, kid?, wrap, sig}` (PAIE-WRAPSIG-v2);
   * `fixed` supplies the epoch / recipient when the body does not carry them.
   * `sitesOf` gives the recipient's claim sites (null: not a valid recipient):
   * the claim must cover the domain.
   */
  private async checkWraps2(
    roomId: string,
    wrapperKey: Uint8Array,
    list: unknown[],
    fixed: { epoch?: number; kid?: string },
    sitesOf: (kid: string) => string | null,
  ): Promise<Wrap2[]> {
    if (list.length === 0 || list.length > LIMITS.wraps2) throw badRequest("liste de clés invalide");
    const out: Wrap2[] = [];
    const seen = new Set<string>();
    for (const item of list) {
      if (!isObject(item)) throw badRequest("clé invalide");
      if (item.domain === undefined) throw protocolMismatch(2);
      const epoch = fixed.epoch ?? item.epoch;
      const kid = fixed.kid ?? String(item.kid ?? "");
      const domain = item.domain;
      const wrap = unb64(String(item.wrap ?? ""));
      const sig = unb64(String(item.sig ?? ""));
      if (!isInt(epoch, 1, 1e9) || !KID_RE.test(kid) || !isDomain(domain) || !wrap || wrap.length !== LIMITS.wrapBytes || !sig) {
        throw badRequest("clé invalide");
      }
      const key = `${epoch}/${domain}/${kid}`;
      if (seen.has(key)) throw badRequest("clé en double");
      seen.add(key);
      const sites = sitesOf(kid);
      if (sites === null) throw badRequest("destinataire inconnu");
      if (!coversDomain(sites, domain)) throw new HttpError(403, "domain_not_covered", "le destinataire n'a pas accès à ce domaine");
      if (!(await verifyEd25519(wrapperKey, canonicalWrapSig2(roomId, epoch, domain, kid, await sha256Hex(wrap)), sig))) {
        throw badRequest("signature de clé invalide");
      }
      out.push({ epoch, domain, kid, wrap: b64(wrap), sig: b64(sig) });
    }
    return out;
  }

  /** Validates signed wraps; target() names the epoch and recipient of each. */
  private async checkWraps(
    roomId: string,
    wrapperKey: Uint8Array,
    list: unknown[],
    target: (w: Record<string, unknown>) => { epoch: number; kid: string },
  ) {
    if (list.length === 0 || list.length > LIMITS.members) throw badRequest("liste de clés invalide");
    const out: { epoch: number; kid: string; wrap: string; sig: string }[] = [];
    const seen = new Set<string>();
    for (const item of list) {
      if (!isObject(item)) throw badRequest("clé invalide");
      const { epoch, kid } = target(item);
      const wrap = unb64(String(item.wrap ?? ""));
      const sig = unb64(String(item.sig ?? ""));
      if (!isInt(epoch, 1, 1e9) || !KID_RE.test(kid) || !wrap || wrap.length !== LIMITS.wrapBytes || !sig) throw badRequest("clé invalide");
      const key = `${epoch}/${kid}`;
      if (seen.has(key)) throw badRequest("clé en double");
      seen.add(key);
      const recipient = this.member(kid);
      if (!recipient) throw badRequest("destinataire inconnu");
      if (!(await verifyEd25519(wrapperKey, canonicalWrapSig(roomId, epoch, kid, await sha256Hex(wrap)), sig))) {
        throw badRequest("signature de clé invalide");
      }
      out.push({ epoch, kid, wrap: b64(wrap), sig: b64(sig) });
    }
    return out;
  }

  // -------------------------------------------------------------- tokens

  private createToken(room: RoomRow, caller: MemberRow, body: Uint8Array): Response {
    requireAdmin(caller);
    const input = parseJSON(body);
    if (!isObject(input)) throw badRequest("corps invalide");
    const { id, secretHash, role, sites, sealed, sealedEpoch } = input;
    const v2 = room.protocol === 2;
    if (v2 ? input.kind === undefined : input.kind !== undefined) throw protocolMismatch(room.protocol);
    const kind = v2 ? input.kind : "";
    if (v2 && !isGrantKind(kind)) throw badRequest("type d'installation invalide");
    const maxUses = input.maxUses ?? room.token_max_uses;
    const ttl = input.ttlSeconds ?? LIMITS.defaultTokenTtlS;
    if (typeof id !== "string" || !TOKEN_ID_RE.test(id) || typeof secretHash !== "string" || !HASH_RE.test(secretHash)) {
      throw badRequest("jeton invalide");
    }
    if (!isRole(role) || role === "owner" || !isSites(sites)) throw badRequest("rôle ou sites invalides");
    if (v2) this.requireGrant(room, caller, role, sites, kind as string);
    else if (!canGrant(caller.role, caller.sites, role, sites)) throw new HttpError(403, "forbidden_grant", "vous ne pouvez pas accorder ce rôle");
    if (!isInt(maxUses, 1, room.token_max_uses)) throw badRequest(`nombre d'utilisations entre 1 et ${room.token_max_uses}`);
    if (!isInt(ttl, LIMITS.minTokenTtlS, LIMITS.maxTokenTtlS)) throw badRequest("durée de validité invalide");
    if (typeof sealed !== "string" || sealed.length > LIMITS.sealed || !unb64(sealed) || !isInt(sealedEpoch, 1, room.epoch)) {
      throw badRequest("invitation scellée invalide");
    }
    const now = Date.now();
    const active = this.sql.exec("SELECT count(*) AS n FROM tokens WHERE revoked = 0 AND expires_at > ? AND uses < max_uses", now).one().n as number;
    if (active >= LIMITS.activeTokens) throw new HttpError(429, "too_many_tokens", "trop d'invitations actives");
    if (this.sql.exec("SELECT 1 FROM tokens WHERE id = ?", id).toArray().length) throw new HttpError(409, "token_exists", "jeton déjà enregistré");
    const expiresAt = now + ttl * 1000;
    this.sql.exec(
      "INSERT INTO tokens (id, secret_hash, role, sites, max_uses, expires_at, created_by, created_at, sealed, sealed_epoch, kind) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
      id, secretHash, role, sites, maxUses, expiresAt, caller.kid, now, sealed, sealedEpoch, kind as string,
    );
    return json({ id, role, sites, maxUses, uses: 0, expiresAt, revoked: false, sealed, sealedEpoch, ...(v2 ? { kind } : {}) }, 201);
  }

  private listTokens(room: RoomRow, caller: MemberRow): Response {
    requireAdmin(caller);
    const v2 = room.protocol === 2;
    const rows = this.sql.exec(
      "SELECT id, role, sites, max_uses, uses, expires_at, created_by, revoked, sealed, sealed_epoch, kind FROM tokens ORDER BY created_at DESC LIMIT 200",
    ).toArray();
    return json({
      tokens: rows.map((r) => ({
        id: r.id, role: r.role, sites: r.sites, maxUses: r.max_uses, uses: r.uses, expiresAt: r.expires_at,
        createdBy: r.created_by, revoked: r.revoked === 1, sealed: r.sealed, sealedEpoch: r.sealed_epoch, ...(v2 ? { kind: r.kind } : {}),
      })),
    });
  }

  private revokeToken(caller: MemberRow, id: string): Response {
    requireAdmin(caller);
    const changed = this.sql.exec("UPDATE tokens SET revoked = 1 WHERE id = ?", id).rowsWritten;
    if (!changed) throw new HttpError(404, "not_found", "jeton inconnu");
    return json({ id, revoked: true });
  }

  // -------------------------------------------------------------- events

  private async appendEvent(room: RoomRow, author: MemberRow, body: Uint8Array): Promise<Response> {
    const input = parseJSON(body);
    if (!isObject(input)) throw badRequest("corps invalide");
    const { seq, prev, ts, epoch, scope, domain } = input;
    const v2 = room.protocol === 2;
    if (v2 ? domain === undefined : domain !== undefined) throw protocolMismatch(room.protocol);
    if (v2 && !isDomain(domain)) throw badRequest("domaine invalide");
    const ct = unb64(String(input.ct ?? ""));
    const sig = unb64(String(input.sig ?? ""));
    if (!isInt(seq, 1, Number.MAX_SAFE_INTEGER) || typeof prev !== "string" || !HASH_RE.test(prev) || !isInt(ts, 0, 1e15) ||
        !isInt(epoch, 1, 1e9) || !isScope(scope) || !ct || ct.length < 28 || !sig || sig.length !== 64) {
      throw badRequest("événement invalide");
    }
    if (ct.length > LIMITS.ciphertext) throw new HttpError(413, "too_large", "événement trop volumineux");
    if (!roleAllows(author.role, scope)) throw new HttpError(403, "forbidden_scope", `le rôle ${author.role} ne peut pas modifier ${scope}`);
    if (v2 && !coversDomain(author.sites, domain as string)) {
      throw new HttpError(403, "forbidden_domain", `vos sites ne couvrent pas le domaine ${domain as string}`);
    }
    if (Math.abs(Date.now() - ts) > LIMITS.eventSkewMs) throw new HttpError(400, "bad_timestamp", "horodatage hors délai");
    const canonical = v2
      ? canonicalEvent2(room.id, seq, prev, author.kid, ts, epoch, scope, domain as string, await sha256Hex(ct))
      : canonicalEvent(room.id, seq, prev, author.kid, ts, epoch, scope, await sha256Hex(ct));
    if (!(await verifyEd25519(unb64(author.sig_pub)!, canonical, sig))) throw new HttpError(400, "bad_signature", "signature d'événement invalide");
    const hash = await eventHash(canonical, sig);
    // Synchronous from here: no await between the head check and the append.
    const current = this.room()!;
    const fresh = this.member(author.kid);
    if (!fresh || fresh.status !== "active") throw new HttpError(403, "revoked", "membre révoqué");
    if (v2 && !coversDomain(fresh.sites, domain as string)) {
      throw new HttpError(403, "forbidden_domain", `vos sites ne couvrent pas le domaine ${domain as string}`);
    }
    if (current.suspended) throw new HttpError(403, "suspended", "salle suspendue par l'opérateur");
    if (epoch !== current.epoch) throw new HttpError(409, "stale_epoch", "clé de groupe périmée", { epoch: current.epoch });
    if (seq !== current.head_seq + 1 || prev !== current.head_hash) {
      throw new HttpError(409, "conflict", "la chaîne a avancé, resynchronisez", { head: { seq: current.head_seq, hash: current.head_hash } });
    }
    const event = v2
      ? { seq, prev, author: author.kid, ts, epoch, scope, domain: domain as string, ct: b64(ct), sig: b64(sig), hash }
      : { seq, prev, author: author.kid, ts, epoch, scope, ct: b64(ct), sig: b64(sig), hash };
    this.ctx.storage.transactionSync(() => {
      this.sql.exec(
        "INSERT INTO events (seq, prev, author, ts, epoch, scope, ct, sig, hash, size, domain) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
        seq, prev, author.kid, ts, epoch, scope, event.ct, event.sig, hash, ct.length, v2 ? (domain as string) : "",
      );
      this.sql.exec("UPDATE room SET head_seq = ?, head_hash = ?", seq, hash);
    });
    this.broadcast({ t: "event", event });
    const now = Date.now();
    this.ctx.waitUntil(
      this.env.DB.batch([
        this.env.DB.prepare(
          "UPDATE rooms SET event_count = event_count + 1, event_bytes = event_bytes + ?, head_seq = ?, last_event_at = ? WHERE id = ?",
        ).bind(ct.length, seq, now, room.id),
        this.env.DB.prepare(
          "UPDATE members SET events = events + 1, bytes_in = bytes_in + ?, last_seen_at = ? WHERE room_id = ? AND kid = ?",
        ).bind(ct.length, now, room.id, author.kid),
      ]).catch((err) => console.error("analytics mirror", err)),
    );
    return json({ event }, 201);
  }

  private listEvents(url: URL, room: RoomRow, member: MemberRow): Response {
    const after = Number(url.searchParams.get("after") ?? "0");
    const limit = Number(url.searchParams.get("limit") ?? LIMITS.defaultPageEvents);
    if (!isInt(after, 0, Number.MAX_SAFE_INTEGER) || !isInt(limit, 1, LIMITS.pageEvents)) throw badRequest("pagination invalide");
    const columns = room.protocol === 2 ? "seq, prev, author, ts, epoch, scope, domain, ct, sig, hash" : "seq, prev, author, ts, epoch, scope, ct, sig, hash";
    const rows = this.sql.exec(`SELECT ${columns} FROM events WHERE seq > ? ORDER BY seq LIMIT ?`, after, limit).toArray();
    const events: Row[] = [];
    let bytes = 0;
    for (const row of rows) {
      const size = String(row.ct).length + 400;
      if (events.length > 0 && bytes + size > LIMITS.pageBytes) break;
      events.push(row);
      bytes += size;
    }
    this.charge(room, member.kid, bytes);
    const last = events.at(-1);
    const more = last !== undefined && Number(last.seq) < room.head_seq;
    this.ctx.waitUntil(
      this.env.DB.prepare("UPDATE members SET bytes_out = bytes_out + ? WHERE room_id = ? AND kid = ?").bind(bytes, room.id, member.kid).run()
        .catch(() => undefined),
    );
    return json({ events, head: { seq: room.head_seq, hash: room.head_hash }, more });
  }

  // ----------------------------------------------------------- websocket

  private websocket(request: Request, room: RoomRow, member: MemberRow): Response {
    if (request.headers.get("upgrade")?.toLowerCase() !== "websocket") throw new HttpError(426, "upgrade_required", "WebSocket requis");
    const pair = new WebSocketPair();
    const [client, server] = [pair[0], pair[1]];
    this.ctx.acceptWebSocket(server, [member.kid]);
    server.send(JSON.stringify({ t: "hello", head: { seq: room.head_seq, hash: room.head_hash }, epoch: room.epoch }));
    return new Response(null, { status: 101, webSocket: client });
  }

  async webSocketMessage(ws: WebSocket, message: string | ArrayBuffer): Promise<void> {
    // Clients only send "ping" (auto-answered). Anything else is ignored;
    // oversized frames close the socket.
    if (typeof message !== "string" || message.length > 1024) ws.close(1009, "message refusé");
  }

  async webSocketClose(ws: WebSocket, code: number): Promise<void> {
    try {
      ws.close(code === 1005 ? 1000 : code, "bye");
    } catch {
      // already closed
    }
  }

  // ------------------------------------------------------------- backups

  private requireBackups(room: RoomRow): void {
    if (!room.backup_enabled) throw new HttpError(403, "backup_disabled", "service de sauvegarde non activé pour ce groupe (offre premium)");
  }

  private async putBackup(room: RoomRow, caller: MemberRow, name: string, body: Uint8Array): Promise<Response> {
    requireRoomWide(caller);
    this.requireBackups(room);
    if (body.length === 0) throw badRequest("sauvegarde vide");
    const existing = this.sql.exec("SELECT size FROM backups WHERE name = ?", name).toArray()[0];
    const previous = existing ? Number(existing.size) : 0;
    if (room.backup_used_bytes - previous + body.length > room.backup_quota_bytes) {
      throw new HttpError(413, "quota_exceeded", "quota de sauvegarde dépassé");
    }
    await this.env.BACKUPS.put(`rooms/${room.id}/${name}`, body, { customMetadata: { by: caller.kid } });
    const now = Date.now();
    this.sql.exec("INSERT OR REPLACE INTO backups VALUES (?, ?, ?, ?)", name, body.length, now, caller.kid);
    const used = this.sql.exec("SELECT coalesce(sum(size), 0) AS n FROM backups").one().n as number;
    this.sql.exec("UPDATE room SET backup_used_bytes = ?", used);
    await this.env.DB.prepare("UPDATE rooms SET backup_used_bytes = ? WHERE id = ?").bind(used, room.id).run();
    return json({ name, size: body.length, usedBytes: used }, 201);
  }

  private listBackups(room: RoomRow): Response {
    this.requireBackups(room); // charged up front like every request
    const backups = this.sql.exec("SELECT name, size, created_at AS createdAt, created_by AS createdBy FROM backups ORDER BY created_at DESC").toArray();
    return json({ backups, usedBytes: room.backup_used_bytes, quotaBytes: room.backup_quota_bytes });
  }

  private async getBackup(room: RoomRow, member: MemberRow, name: string): Promise<Response> {
    this.requireBackups(room);
    const row = this.sql.exec("SELECT size FROM backups WHERE name = ?", name).toArray()[0];
    if (!row) throw new HttpError(404, "not_found", "sauvegarde introuvable");
    // Downloads draw on the member's budget (capped at one bucket so they always fit eventually).
    this.charge(room, member.kid, Math.min(Number(row.size), bucketCapacity(room.rate_limit_bps)));
    const object = await this.env.BACKUPS.get(`rooms/${room.id}/${name}`);
    if (!object) throw new HttpError(404, "not_found", "sauvegarde introuvable");
    return new Response(object.body, { headers: { "content-type": "application/octet-stream", "cache-control": "no-store" } });
  }

  private async deleteBackup(room: RoomRow, caller: MemberRow, name: string): Promise<Response> {
    requireRoomWide(caller);
    await this.env.BACKUPS.delete(`rooms/${room.id}/${name}`);
    this.sql.exec("DELETE FROM backups WHERE name = ?", name);
    const used = this.sql.exec("SELECT coalesce(sum(size), 0) AS n FROM backups").one().n as number;
    this.sql.exec("UPDATE room SET backup_used_bytes = ?", used);
    await this.env.DB.prepare("UPDATE rooms SET backup_used_bytes = ? WHERE id = ?").bind(used, room.id).run();
    return json({ name, deleted: true });
  }

  // ---------------------------------------------------------- key backup

  /** V2.6: the owner's passphrase-sealed identity, stored in D1 (read back at the edge, unauthenticated). */
  private async keyBackup(room: RoomRow, caller: MemberRow, method: string, body: Uint8Array): Promise<Response> {
    if (room.protocol !== 2) throw protocolMismatch(1);
    if (caller.kid !== room.owner_kid) throw new HttpError(403, "forbidden", "réservé au propriétaire du groupe");
    if (method === "DELETE") {
      const result = await this.env.DB.prepare("DELETE FROM key_backups WHERE room_id = ?").bind(room.id).run();
      if (!result.meta.changes) throw new HttpError(404, "not_found", "aucune sauvegarde de clés");
      return json({ room: room.id, deleted: true });
    }
    const blob = parseKeyBackup(parseJSON(body));
    const now = Date.now();
    await this.env.DB.prepare(
      "INSERT INTO key_backups (room_id, blob, updated_at) VALUES (?, ?, ?) ON CONFLICT (room_id) DO UPDATE SET blob = excluded.blob, updated_at = excluded.updated_at",
    ).bind(room.id, blob, now).run();
    return json({ room: room.id, updatedAt: now });
  }

  // ------------------------------------------------------------ internal

  /** Called by the Worker for operator actions; never reachable from outside. */
  private async internal(request: Request, url: URL): Promise<Response> {
    const room = this.room();
    if (!room) throw new HttpError(404, "room_not_found", "salle inconnue");
    if (url.pathname === "/internal/settings" && request.method === "POST") {
      const patch = (await request.json()) as Record<string, number | boolean | undefined>;
      const next = {
        rate_limit_bps: patch.rateLimitBps ?? room.rate_limit_bps,
        token_max_uses: patch.tokenMaxUses ?? room.token_max_uses,
        backup_enabled: patch.backupEnabled === undefined ? room.backup_enabled : Number(patch.backupEnabled),
        backup_quota_bytes: patch.backupQuotaBytes ?? room.backup_quota_bytes,
        suspended: patch.suspended === undefined ? room.suspended : Number(patch.suspended),
        max_clones_per_site: patch.maxClonesPerSite ?? room.max_clones_per_site,
        max_branch_sites: patch.maxBranchSites ?? room.max_branch_sites,
        max_users_per_installation: patch.maxUsersPerInstallation ?? room.max_users_per_installation,
      };
      this.sql.exec(
        `UPDATE room SET rate_limit_bps = ?, token_max_uses = ?, backup_enabled = ?, backup_quota_bytes = ?, suspended = ?,
           max_clones_per_site = ?, max_branch_sites = ?, max_users_per_installation = ?`,
        next.rate_limit_bps, next.token_max_uses, next.backup_enabled, next.backup_quota_bytes, next.suspended,
        next.max_clones_per_site, next.max_branch_sites, next.max_users_per_installation,
      );
      this.buckets.clear();
      await this.env.DB.prepare(
        `UPDATE rooms SET rate_limit_bps = ?, token_max_uses = ?, backup_enabled = ?, backup_quota_bytes = ?, suspended = ?,
           max_clones_per_site = ?, max_branch_sites = ?, max_users_per_installation = ? WHERE id = ?`,
      ).bind(next.rate_limit_bps, next.token_max_uses, next.backup_enabled, next.backup_quota_bytes, next.suspended,
        next.max_clones_per_site, next.max_branch_sites, next.max_users_per_installation, room.id).run();
      this.broadcast({ t: "settings" });
      const updated = this.room()!;
      return json({ room: room.id, protocol: updated.protocol, settings: this.settingsView(updated), limits: this.limitsView(updated) });
    }
    throw new HttpError(404, "not_found", "route inconnue");
  }
}

function badRequest(message: string): HttpError {
  return new HttpError(400, "bad_request", message);
}

interface Wrap2 {
  epoch: number;
  domain: string;
  kid: string;
  wrap: string;
  sig: string;
}

/** A v1 form sent to a v2 room, or the reverse (`protocol` = the form the room expects). */
function protocolMismatch(protocol: number): HttpError {
  return protocol === 2
    ? new HttpError(400, "protocol_mismatch", "ce groupe utilise le protocole v2 : mettez à jour l'application", { protocol: 2 })
    : new HttpError(400, "protocol_mismatch", "ce groupe utilise le protocole v1 : requête v2 refusée", { protocol: 1 });
}

function hasDomain(list: unknown[]): boolean {
  return list.some((item) => isObject(item) && item.domain !== undefined);
}

const KEY_BACKUP_FIELDS = ["v", "kdf", "t", "m", "p", "salt", "nonce", "ct"];

/** V2.6 blob `{v: 1, kdf: "argon2id", t, m, p, salt, nonce, ct}`; returns its normalised JSON. */
export function parseKeyBackup(input: unknown): string {
  if (!isObject(input)) throw badRequest("sauvegarde de clés invalide");
  for (const key of Object.keys(input)) if (!KEY_BACKUP_FIELDS.includes(key)) throw badRequest(`champ inconnu: ${key}`);
  const { v, kdf, t, m, p, salt, nonce, ct } = input;
  const saltBytes = unb64(String(salt ?? ""));
  const nonceBytes = unb64(String(nonce ?? ""));
  const ctBytes = unb64(String(ct ?? ""));
  if (
    v !== 1 || kdf !== "argon2id" || !isInt(t, 1, 100) || !isInt(m, 8, 2 ** 32) || !isInt(p, 1, 255) ||
    typeof salt !== "string" || !saltBytes || saltBytes.length < 16 || saltBytes.length > 64 ||
    typeof nonce !== "string" || !nonceBytes || nonceBytes.length !== 12 ||
    typeof ct !== "string" || !ctBytes || ctBytes.length < 17
  ) {
    throw badRequest("sauvegarde de clés invalide");
  }
  return JSON.stringify({ v, kdf, t, m, p, salt, nonce, ct });
}

/** Room-wide operations (backups) need the owner or an all-sites admin. */
function requireRoomWide(member: MemberRow): void {
  if (member.role !== "owner" && !(member.role === "admin" && member.sites === "*")) {
    throw new HttpError(403, "forbidden", "réservé au propriétaire et aux administrateurs de tous les sites");
  }
}

/** Owner revokes anyone but itself; admins revoke paie/lecteur within their sites. */
export function canRevoke(caller: { role: string; sites: string }, target: { role: string; sites: string }): boolean {
  if (target.role === "owner") return false;
  if (caller.role === "owner") return true;
  return caller.role === "admin" && (target.role === "paie" || target.role === "lecteur") && sitesSubset(target.sites, caller.sites);
}

function requireAdmin(member: MemberRow): void {
  if (!isAdminRole(member.role)) throw new HttpError(403, "forbidden", "réservé au propriétaire et aux administrateurs");
}

function parseMemberKeys(value: unknown): MemberKeys {
  if (!isObject(value)) throw badRequest("clés publiques manquantes");
  const sigPub = unb64(String(value.sigPub ?? ""));
  const xPub = unb64(String(value.xPub ?? ""));
  const kemPub = unb64(String(value.kemPub ?? ""));
  if (!sigPub || sigPub.length !== 32 || !xPub || xPub.length !== 32 || !kemPub || kemPub.length !== LIMITS.kemPubBytes) {
    throw badRequest("clés publiques invalides");
  }
  const label = value.label ?? "";
  if (!isLabel(label)) throw badRequest("libellé invalide");
  return { sigPub, xPub, kemPub, label, encoded: { sigPub: b64(sigPub), xPub: b64(xPub), kemPub: b64(kemPub) } };
}

async function readBody(request: Request, backup: boolean, keyBackup = false): Promise<Uint8Array> {
  const limit = backup ? LIMITS.backupBody : keyBackup ? LIMITS.keyBackupBytes : LIMITS.jsonBody;
  const declared = Number(request.headers.get("content-length") ?? "0");
  if (declared > limit) throw new HttpError(413, "too_large", "requête trop volumineuse");
  const body = new Uint8Array(await request.arrayBuffer());
  if (body.length > limit) throw new HttpError(413, "too_large", "requête trop volumineuse");
  return body;
}
