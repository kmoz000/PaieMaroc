// Canonical strings and primitives of relay/PROTOCOL.md. They must match
// paie-maroc/internal/relaysync byte for byte (see test/vectors.json).

const encoder = new TextEncoder();

export function b64(bytes: Uint8Array): string {
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

const B64_RE = /^[A-Za-z0-9_-]*$/;

export function unb64(text: string): Uint8Array | null {
  if (typeof text !== "string" || !B64_RE.test(text) || text.length % 4 === 1) return null;
  const padded = text.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((text.length + 3) % 4);
  try {
    const binary = atob(padded);
    const out = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i);
    // Reject non-canonical encodings so a value has a single spelling.
    return b64(out) === text ? out : null;
  } catch {
    return null;
  }
}

export function hex(bytes: Uint8Array): string {
  let out = "";
  for (const byte of bytes) out += byte.toString(16).padStart(2, "0");
  return out;
}

export function utf8(text: string): Uint8Array {
  return encoder.encode(text);
}

export function concat(...parts: Uint8Array[]): Uint8Array {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let offset = 0;
  for (const part of parts) {
    out.set(part, offset);
    offset += part.length;
  }
  return out;
}

export async function sha256(data: Uint8Array): Promise<Uint8Array> {
  return new Uint8Array(await crypto.subtle.digest("SHA-256", data));
}

export async function sha256Hex(data: Uint8Array): Promise<string> {
  return hex(await sha256(data));
}

/** Constant-time comparison of two strings (length is not secret). */
export function timingSafeEqual(a: string, b: string): boolean {
  const x = utf8(a);
  const y = utf8(b);
  let diff = x.length ^ y.length;
  const n = Math.max(x.length, y.length);
  for (let i = 0; i < n; i++) diff |= (x[i] ?? 0) ^ (y[i] ?? 0);
  return diff === 0;
}

const keyCache = new Map<string, CryptoKey>();

export async function verifyEd25519(sigPub: Uint8Array, message: string, signature: Uint8Array): Promise<boolean> {
  if (sigPub.length !== 32 || signature.length !== 64) return false;
  const cacheKey = b64(sigPub);
  let key = keyCache.get(cacheKey);
  if (!key) {
    try {
      key = await crypto.subtle.importKey("raw", sigPub, { name: "Ed25519" }, false, ["verify"]);
    } catch {
      return false;
    }
    if (keyCache.size > 1000) keyCache.clear();
    keyCache.set(cacheKey, key);
  }
  try {
    return await crypto.subtle.verify("Ed25519", key, signature, utf8(message));
  } catch {
    return false;
  }
}

export async function kidOf(sigPub: Uint8Array): Promise<string> {
  return (await sha256Hex(sigPub)).slice(0, 32);
}

export async function keysHash(sigPub: Uint8Array, xPub: Uint8Array, kemPub: Uint8Array): Promise<string> {
  return sha256Hex(concat(utf8("PAIE-KEYS-v1"), new Uint8Array([0]), sigPub, xPub, kemPub));
}

export async function roomIdOf(ownerSigPub: Uint8Array, salt: Uint8Array): Promise<string> {
  return (await sha256Hex(utf8(["PAIE-ROOM-v1", b64(ownerSigPub), b64(salt)].join("\n")))).slice(0, 32);
}

export function canonicalRequest(method: string, path: string, query: string, ts: string, nonce: string, bodyHash: string): string {
  return ["PAIE-REQ-v1", method, path, query, ts, nonce, bodyHash].join("\n");
}

export function canonicalClaim(room: string, kid: string, role: string, sites: string, keysHashHex: string, issuer: string, iat: number): string {
  return ["PAIE-CLAIM-v1", room, kid, role, sites, keysHashHex, issuer, String(iat)].join("\n");
}

export function canonicalEvent(
  room: string, seq: number, prev: string, author: string, ts: number, epoch: number, scope: string, ctHash: string,
): string {
  return ["PAIE-EVENT-v1", room, String(seq), prev, author, String(ts), String(epoch), scope, ctHash].join("\n");
}

export async function eventHash(canonical: string, signature: Uint8Array): Promise<string> {
  return sha256Hex(concat(utf8(canonical), signature));
}

export function canonicalRevocation(room: string, kid: string, revoker: string, afterSeq: number, ts: number): string {
  return ["PAIE-REVOKE-v1", room, kid, revoker, String(afterSeq), String(ts)].join("\n");
}

/** Owner policy chain statement (PROTOCOL.md §4): PAIE-POLICY-v2 with seq, prev hash and the admitted snapshot hash. */
export function canonicalPolicyV2(
  room: string, seq: number, prev: string, name: string, value: string, ts: number, admittedHash: string,
): string {
  return ["PAIE-POLICY-v2", room, String(seq), prev, name, value, String(ts), admittedHash].join("\n");
}

/** SHA-256 (hex) of the sorted, unique kids joined by "\n". */
export async function admittedHash(kids: string[]): Promise<string> {
  return sha256Hex(utf8(kids.join("\n")));
}

/** Chain hash of a canonical policy statement (v1 or v2). */
export async function policyHash(canonical: string): Promise<string> {
  return sha256Hex(utf8(canonical));
}

/** Owner-signed group policy (PROTOCOL.md §4): name is "ownerOnlyAdmit", value "1" or "0". */
export function canonicalPolicy(room: string, name: string, value: string, ts: number): string {
  return ["PAIE-POLICY-v1", room, name, value, String(ts)].join("\n");
}

export function canonicalWrapSig(room: string, epoch: number, recipient: string, wrapHash: string): string {
  return ["PAIE-WRAPSIG-v1", room, String(epoch), recipient, wrapHash].join("\n");
}

// ------------------------------------------------------------ protocol v2

/** PROTOCOL.md V2.1: claim2 adds the installation kind after iat. */
export function canonicalClaim2(
  room: string, kid: string, role: string, sites: string, keysHashHex: string, issuer: string, iat: number, kind: string,
): string {
  return ["PAIE-CLAIM-v2", room, kid, role, sites, keysHashHex, issuer, String(iat), kind].join("\n");
}

/** PROTOCOL.md V2.4: canonicalEvent2 adds the key domain before the ciphertext hash. */
export function canonicalEvent2(
  room: string, seq: number, prev: string, author: string, ts: number, epoch: number, scope: string, domain: string, ctHash: string,
): string {
  return ["PAIE-EVENT-v2", room, String(seq), prev, author, String(ts), String(epoch), scope, domain, ctHash].join("\n");
}

/** PROTOCOL.md V2.3: wrapSig2 adds the key domain after the epoch. */
export function canonicalWrapSig2(room: string, epoch: number, domain: string, recipient: string, wrapHash: string): string {
  return ["PAIE-WRAPSIG-v2", room, String(epoch), domain, recipient, wrapHash].join("\n");
}
