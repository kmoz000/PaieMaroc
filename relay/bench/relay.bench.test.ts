// Local benchmark through the vitest pool (workerd): `npm run bench` (Rust) / `npm run bench:ts` (TypeScript).
// Requests are signed before the clock starts, so the numbers are relay time (edge + Durable Object + storage).
import { env, exports } from "cloudflare:workers";
import { describe, expect, it } from "vitest";
import { b64, canonicalEvent, canonicalRequest, eventHash, sha256Hex, unb64, utf8 } from "../src/crypto";
import { GENESIS, RUST, createRoom, makeEvent, operator, type TestMember } from "../test/helpers";

const N = 1000;

async function signed(member: TestMember, method: string, path: string, body?: unknown): Promise<Request> {
  const bytes = body === undefined ? new Uint8Array() : utf8(JSON.stringify(body));
  const ts = String(Date.now());
  const nonce = b64(crypto.getRandomValues(new Uint8Array(16)));
  const sig = await member.sign(canonicalRequest(method, path, "", ts, nonce, await sha256Hex(bytes)));
  return new Request(`https://relay.test${path}`, {
    method,
    headers: { "x-paie-kid": member.kid, "x-paie-ts": ts, "x-paie-nonce": nonce, "x-paie-sig": sig, "cf-connecting-ip": "10.0.0.1" },
    body: method === "GET" ? undefined : bytes,
  });
}

function varint(out: number[], v: number) {
  while (v >= 0x80) {
    out.push((v % 0x80) | 0x80);
    v = Math.floor(v / 0x80);
  }
  out.push(v);
}
const hexBytes = (hex: string) => Array.from(hex.match(/../g)!, (h) => parseInt(h, 16));

async function signedRaw(member: TestMember, path: string, bytes: Uint8Array): Promise<Request> {
  const ts = String(Date.now());
  const nonce = b64(crypto.getRandomValues(new Uint8Array(16)));
  const sig = await member.sign(canonicalRequest("POST", path, "", ts, nonce, await sha256Hex(bytes)));
  return new Request(`https://relay.test${path}`, {
    method: "POST",
    headers: { "x-paie-kid": member.kid, "x-paie-ts": ts, "x-paie-nonce": nonce, "x-paie-sig": sig, "cf-connecting-ip": "10.0.0.1" },
    body: bytes,
  });
}

describe.skipIf(!env.RELAY_BENCH)(`benchmark (${RUST ? "rust" : "ts"})`, () => {
  it(`${N} event appends and ${N} state reads`, async () => {
    const room = await createRoom();
    await operator("PATCH", `/v1/operator/rooms/${room.id}`, { rateLimitBps: 100 * 1024 * 1024 });
    const appends: Request[] = [];
    let head = { seq: 0, hash: GENESIS };
    for (let i = 0; i < N; i++) {
      const event = await makeEvent(room, room.owner, head, { size: 256 });
      appends.push(await signed(room.owner, "POST", `/v1/rooms/${room.id}/events`, event));
      const canonical = canonicalEvent(room.id, event.seq, event.prev, room.owner.kid, event.ts, event.epoch, event.scope, await sha256Hex(unb64(event.ct)!));
      head = { seq: event.seq, hash: await eventHash(canonical, unb64(event.sig)!) };
    }
    const reads: Request[] = [];
    for (let i = 0; i < N; i++) reads.push(await signed(room.owner, "GET", `/v1/rooms/${room.id}/state`));
    const keys: Request[] = [];
    for (let i = 0; i < N; i++) keys.push(await signed(room.owner, "GET", `/v1/rooms/${room.id}/keys`));

    let t = performance.now();
    for (const req of appends) {
      const res = await exports.default.fetch(req);
      if (res.status !== 201) throw new Error(`append ${res.status} ${await res.text()}`);
    }
    const appendMs = performance.now() - t;
    t = performance.now();
    for (const req of reads) {
      const res = await exports.default.fetch(req);
      if (res.status !== 200) throw new Error(`state ${res.status}`);
      await res.arrayBuffer();
    }
    const readMs = performance.now() - t;
    t = performance.now();
    for (const req of keys) {
      const res = await exports.default.fetch(req);
      if (res.status !== 200) throw new Error(`keys ${res.status}`);
      await res.arrayBuffer();
    }
    const keysMs = performance.now() - t;
    console.log(`BENCH ${RUST ? "rust" : "ts"}: ${N} appends ${appendMs.toFixed(0)} ms (${(appendMs / N).toFixed(2)} ms each), ${N} state reads ${readMs.toFixed(0)} ms (${(readMs / N).toFixed(2)} ms each), ${N} key reads ${keysMs.toFixed(0)} ms`);
    expect(head.seq).toBe(N);
  }, 300_000);

  it.skipIf(!RUST)(`${N} event appends in batches of 100 (V3.9)`, async () => {
    const room = await createRoom();
    await operator("PATCH", `/v1/operator/rooms/${room.id}`, { rateLimitBps: 100 * 1024 * 1024 });
    const frames: Request[] = [];
    let head = { seq: 0, hash: GENESIS };
    for (let b = 0; b < N / 100; b++) {
      const out: number[] = [...utf8("PAIE"), 1, 2, 100];
      for (let i = 0; i < 100; i++) {
        const event = await makeEvent(room, room.owner, head, { size: 256 });
        const ct = unb64(event.ct)!;
        out.push(1);
        varint(out, event.seq);
        out.push(...hexBytes(event.prev));
        varint(out, event.ts);
        varint(out, event.epoch);
        out.push(1, 0);
        varint(out, ct.length);
        out.push(...ct, ...unb64(event.sig)!);
        const canonical = canonicalEvent(room.id, event.seq, event.prev, room.owner.kid, event.ts, event.epoch, event.scope, await sha256Hex(ct));
        head = { seq: event.seq, hash: await eventHash(canonical, unb64(event.sig)!) };
      }
      frames.push(await signedRaw(room.owner, `/v1/rooms/${room.id}/batch`, new Uint8Array(out)));
    }
    const t = performance.now();
    for (const req of frames) {
      const res = await exports.default.fetch(req);
      if (res.status !== 200) throw new Error(`batch ${res.status} ${await res.text()}`);
    }
    const ms = performance.now() - t;
    console.log(`BENCH rust batch: ${N} appends in ${N / 100} requests ${ms.toFixed(0)} ms (${(ms / N).toFixed(2)} ms per event)`);
  }, 300_000);
});
