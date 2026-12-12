// The "contract": roles, scopes, limits and input validation.

export const ROLES = ["owner", "admin", "paie", "lecteur"] as const;
export type Role = (typeof ROLES)[number];
export const SCOPES = ["settings", "payroll", "attendance"] as const;
export type Scope = (typeof SCOPES)[number];

export const LIMITS = {
  jsonBody: 512 * 1024,
  backupBody: 32 * 1024 * 1024,
  ciphertext: 256 * 1024,
  pageBytes: 1024 * 1024,
  pageEvents: 500,
  defaultPageEvents: 200,
  clockSkewMs: 300_000,
  eventSkewMs: 600_000,
  nonceTtlMs: 600_000,
  label: 80,
  sealed: 1024,
  wrapBytes: 1181,
  kemPubBytes: 1184,
  pendingMembers: 20,
  activeTokens: 50,
  members: 200,
  /** Owner policy chain statements kept per room (owner toggles; bounds /state). */
  policyStatements: 200,
  /** Kids in one "on" snapshot (revoked members are listed too, so above `members`). */
  policyAdmitted: 2000,
  defaultTokenTtlS: 72 * 3600,
  maxTokenTtlS: 30 * 24 * 3600,
  minTokenTtlS: 60,
  minBucketBytes: 1024 * 1024,
  minCost: 1024,
} as const;

export const DEFAULT_SETTINGS = {
  rateLimitBps: 100 * 1024,
  tokenMaxUses: 3,
  backupEnabled: false,
  backupQuotaBytes: 0,
  suspended: false,
};

export function isRole(value: unknown): value is Role {
  return typeof value === "string" && (ROLES as readonly string[]).includes(value);
}

export function isScope(value: unknown): value is Scope {
  return typeof value === "string" && (SCOPES as readonly string[]).includes(value);
}

export function roleAllows(role: string, scope: string): boolean {
  if (scope === "settings") return role === "owner" || role === "admin";
  if (scope === "payroll" || scope === "attendance") return role === "owner" || role === "admin" || role === "paie";
  return false;
}

export const isAdminRole = (role: string) => role === "owner" || role === "admin";

const SITE_RE = /^[A-Z0-9][A-Z0-9_-]{0,31}$/;

/** "*" or a sorted, comma-joined list of unique site ids. */
export function isSites(value: unknown): value is string {
  if (value === "*") return true;
  if (typeof value !== "string" || value.length > 512) return false;
  const parts = value.split(",");
  for (let i = 0; i < parts.length; i++) {
    const part = parts[i]!;
    if (!SITE_RE.test(part)) return false;
    if (i > 0 && !(parts[i - 1]! < part)) return false;
  }
  return true;
}

export function sitesSubset(inner: string, outer: string): boolean {
  if (outer === "*") return true;
  if (inner === "*") return false;
  const allowed = new Set(outer.split(","));
  return inner.split(",").every((site) => allowed.has(site));
}

/** PROTOCOL.md §4 grant rules. */
export function canGrant(issuerRole: string, issuerSites: string, role: string, sites: string): boolean {
  if (role === "admin") {
    if (issuerRole !== "owner") return false;
  } else if (role === "paie" || role === "lecteur") {
    if (!isAdminRole(issuerRole)) return false;
  } else {
    return false;
  }
  return sitesSubset(sites, issuerSites);
}

export const ROOM_RE = /^[0-9a-f]{32}$/;
export const KID_RE = /^[0-9a-f]{32}$/;
export const HASH_RE = /^[0-9a-f]{64}$/;
export const TOKEN_ID_RE = /^[A-Za-z0-9_-]{22}$/;
export const NONCE_RE = /^[A-Za-z0-9_-]{22}$/;
export const BACKUP_NAME_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;

export function isLabel(value: unknown): value is string {
  // Printable text only: no control characters.
  return typeof value === "string" && value.length <= LIMITS.label && !/[\u0000-\u001f\u007f]/.test(value);
}

export function isInt(value: unknown, min: number, max: number): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= min && value <= max;
}

export function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/** Token bucket capacity for a given rate. */
export function bucketCapacity(rateBps: number): number {
  return Math.max(rateBps * 5, LIMITS.minBucketBytes);
}

export class HttpError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly extra: Record<string, unknown> = {},
    readonly headers: Record<string, string> = {},
  ) {
    super(message);
  }
}

export function json(data: unknown, status = 200, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(data), {
    status,
    headers: {
      "content-type": "application/json; charset=utf-8",
      "cache-control": "no-store",
      "x-content-type-options": "nosniff",
      ...headers,
    },
  });
}

export function errorResponse(err: unknown): Response {
  if (err instanceof HttpError) {
    return json({ error: err.code, message: err.message, ...err.extra }, err.status, err.headers);
  }
  console.error("relay internal error", err);
  return json({ error: "internal", message: "erreur interne du relais" }, 500);
}

export function parseJSON(bytes: Uint8Array): unknown {
  try {
    return JSON.parse(new TextDecoder("utf-8", { fatal: true, ignoreBOM: false }).decode(bytes));
  } catch {
    throw new HttpError(400, "bad_json", "corps JSON invalide");
  }
}
