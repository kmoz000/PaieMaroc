import { exports } from "cloudflare:workers";
import {
  b64, canonicalClaim, canonicalRevocation, canonicalEvent, canonicalRequest, canonicalWrapSig, eventHash, keysHash, kidOf, roomIdOf, sha256Hex, utf8,
} from "../src/crypto";

export const OPERATOR = "test-operator-token-0123456789abcdef";
export const GENESIS = "0".repeat(64);

function random(n: number): Uint8Array {
  const out = new Uint8Array(n);
  for (let i = 0; i < n; i += 65536) crypto.getRandomValues(out.subarray(i, Math.min(n, i + 65536)));
  return out;
}

export class TestMember {
  private constructor(
    readonly kid: string,
    readonly sigPub: Uint8Array,
    private readonly priv: CryptoKey,
    readonly xPub: Uint8Array,
    readonly kemPub: Uint8Array,
  ) {}

  static async create(): Promise<TestMember> {
    const pair = (await crypto.subtle.generateKey({ name: "Ed25519" }, true, ["sign", "verify"])) as CryptoKeyPair;
    const sigPub = new Uint8Array((await crypto.subtle.exportKey("raw", pair.publicKey)) as ArrayBuffer);
    return new TestMember(await kidOf(sigPub), sigPub, pair.privateKey, random(32), random(1184));
  }

  async sign(message: string): Promise<string> {
    return b64(new Uint8Array(await crypto.subtle.sign("Ed25519", this.priv, utf8(message))));
  }

  keys(label = "PC") {
    return { sigPub: b64(this.sigPub), xPub: b64(this.xPub), kemPub: b64(this.kemPub), label };
  }

  keysHash(): Promise<string> {
    return keysHash(this.sigPub, this.xPub, this.kemPub);
  }

  /** A signed (random) wrap for this recipient. */
  async wrapFrom(wrapper: TestMember, room: string, epoch: number) {
    const wrap = random(1181);
    const sig = await wrapper.sign(canonicalWrapSig(room, epoch, this.kid, await sha256Hex(wrap)));
    return { epoch, kid: this.kid, wrap: b64(wrap), sig };
  }
}

export interface CallOptions {
  body?: unknown;
  raw?: Uint8Array;
  query?: string;
  ts?: number;
  nonce?: string;
  headers?: Record<string, string>;
  tamper?: boolean;
  /** Client IP seen by the edge (random per call by default). */
  ip?: string;
}

export async function call(member: TestMember | null, method: string, path: string, options: CallOptions = {}): Promise<Response> {
  const body = options.raw ?? (options.body === undefined ? new Uint8Array() : utf8(JSON.stringify(options.body)));
  const query = options.query ?? "";
  const headers: Record<string, string> = {
    "cf-connecting-ip": options.ip ?? `10.${random(3).join(".")}`,
    ...options.headers,
  };
  if (member) {
    const ts = String(options.ts ?? Date.now());
    const nonce = options.nonce ?? b64(random(16));
    let sig = await member.sign(canonicalRequest(method, path, query, ts, nonce, await sha256Hex(body)));
    if (options.tamper) sig = (sig[0] === "A" ? "B" : "A") + sig.slice(1);
    Object.assign(headers, { "x-paie-kid": member.kid, "x-paie-ts": ts, "x-paie-nonce": nonce, "x-paie-sig": sig });
  }
  const url = `https://relay.test${path}${query ? `?${query}` : ""}`;
  return exports.default.fetch(url, { method, headers, body: method === "GET" || method === "DELETE" ? undefined : body });
}

export async function operator(method: string, path: string, body?: unknown, token = OPERATOR): Promise<Response> {
  return exports.default.fetch(`https://relay.test${path}`, {
    method,
    headers: { authorization: `Bearer ${token}` },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
}

export interface TestRoom {
  id: string;
  owner: TestMember;
  epoch: number;
}

export async function registerBody(owner: TestMember, salt: Uint8Array, room: string) {
  const iat = Date.now();
  const claimSig = await owner.sign(canonicalClaim(room, owner.kid, "owner", "*", await owner.keysHash(), owner.kid, iat));
  const wrap = await owner.wrapFrom(owner, room, 1);
  return { salt: b64(salt), label: "Société Test", member: owner.keys("Siège"), claim: { iat, sig: claimSig }, wrap: { wrap: wrap.wrap, sig: wrap.sig } };
}

export async function createRoom(): Promise<TestRoom> {
  const owner = await TestMember.create();
  const salt = random(16);
  const id = await roomIdOf(owner.sigPub, salt);
  const res = await call(owner, "POST", `/v1/rooms/${id}/register`, { body: await registerBody(owner, salt, id) });
  if (res.status !== 201) throw new Error(`register failed: ${res.status} ${await res.text()}`);
  return { id, owner, epoch: 1 };
}

export async function createToken(room: TestRoom, issuer: TestMember, extra: Record<string, unknown> = {}) {
  const id = b64(random(16));
  const secret = random(32);
  const res = await call(issuer, "POST", `/v1/rooms/${room.id}/tokens`, {
    body: { id, secretHash: await sha256Hex(secret), role: "paie", sites: "*", sealed: b64(random(80)), sealedEpoch: 1, ...extra },
  });
  return { res, id, secret: b64(secret) };
}

export async function join(room: TestRoom, token: { id: string; secret: string }, member?: TestMember) {
  const joiner = member ?? (await TestMember.create());
  const res = await call(joiner, "POST", `/v1/rooms/${room.id}/join`, {
    body: { tokenId: token.id, secret: token.secret, member: joiner.keys("Site 2"), joinMac: b64(random(32)) },
  });
  return { res, joiner };
}

export async function admit(room: TestRoom, admitter: TestMember, joiner: TestMember, role = "paie", sites = "*") {
  const iat = Date.now();
  const claimSig = await admitter.sign(canonicalClaim(room.id, joiner.kid, role, sites, await joiner.keysHash(), admitter.kid, iat));
  const wraps = [];
  for (let epoch = 1; epoch <= room.epoch; epoch++) {
    const { kid: _kid, ...wrap } = await joiner.wrapFrom(admitter, room.id, epoch);
    wraps.push(wrap);
  }
  return call(admitter, "POST", `/v1/rooms/${room.id}/members/${joiner.kid}/admit`, { body: { role, sites, iat, claimSig, wraps } });
}

/** Creates, joins and admits a member with the given role. */
export async function addMember(room: TestRoom, role = "paie", sites = "*", issuer?: TestMember): Promise<TestMember> {
  const by = issuer ?? room.owner;
  const token = await createToken(room, by, { role, sites });
  if (token.res.status !== 201) throw new Error(`token: ${await token.res.text()}`);
  const { res, joiner } = await join(room, token);
  if (res.status !== 202) throw new Error(`join: ${await res.text()}`);
  const ok = await admit(room, by, joiner, role, sites);
  if (ok.status !== 200) throw new Error(`admit: ${await ok.text()}`);
  return joiner;
}

/** Signed revocation statement (PROTOCOL.md §4). */
export async function revoke(room: TestRoom, by: TestMember, kid: string, options: { afterSeq?: number; forge?: boolean } = {}) {
  const ts = Date.now();
  const afterSeq = options.afterSeq ?? 0;
  let sig = await by.sign(canonicalRevocation(room.id, kid, by.kid, afterSeq, ts));
  if (options.forge) sig = await by.sign(canonicalRevocation(room.id, kid, by.kid, afterSeq + 1, ts));
  return call(by, "POST", `/v1/rooms/${room.id}/members/${kid}/revoke`, { body: { afterSeq, ts, sig } });
}

export interface Head {
  seq: number;
  hash: string;
}

export async function makeEvent(room: TestRoom, author: TestMember, head: Head, options: { scope?: string; epoch?: number; size?: number; ts?: number } = {}) {
  const scope = options.scope ?? "payroll";
  const epoch = options.epoch ?? room.epoch;
  const ts = options.ts ?? Date.now();
  const ct = random(options.size ?? 64);
  const canonical = canonicalEvent(room.id, head.seq + 1, head.hash, author.kid, ts, epoch, scope, await sha256Hex(ct));
  const sig = await author.sign(canonical);
  return { seq: head.seq + 1, prev: head.hash, ts, epoch, scope, ct: b64(ct), sig };
}

export async function postEvent(room: TestRoom, author: TestMember, head: Head, options: Parameters<typeof makeEvent>[3] = {}) {
  const event = await makeEvent(room, author, head, options);
  return call(author, "POST", `/v1/rooms/${room.id}/events`, { body: event });
}

export async function expectedHash(room: TestRoom, author: TestMember, event: Awaited<ReturnType<typeof makeEvent>>) {
  const { unb64 } = await import("../src/crypto");
  const canonical = canonicalEvent(room.id, event.seq, event.prev, author.kid, event.ts, event.epoch, event.scope, await sha256Hex(unb64(event.ct)!));
  return eventHash(canonical, unb64(event.sig)!);
}
