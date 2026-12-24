// Protocol v3 (PROTOCOL.md V3.1 signals, V3.6 silent relay, V3.7 long-poll, V3.8 app release proof, V3.9 binary
// frames, gzip, batching and presence). Served by the Rust relay only: skipped against the TypeScript build.
import { runInDurableObject } from "cloudflare:test";
import { env, exports } from "cloudflare:workers";
import { afterEach, describe, expect, it } from "vitest";
import { b64, canonicalEvent, sha256Hex, unb64 } from "../src/crypto";
import {
  GENESIS, OPERATOR, RUST, TestMember, TestRelease, addMember, call, createRoom, expectDenied, makeEvent, operator, postEvent, revoke,
  type TestRoom,
} from "./helpers";

type Json = Record<string, any>;
const body = async (res: Response) => (await res.json()) as Json;
const random = (n: number) => crypto.getRandomValues(new Uint8Array(n));

async function makeSignal(room: TestRoom, from: TestMember, to: string, options: { kind?: string; ts?: number; ct?: Uint8Array; forge?: boolean; epoch?: number } = {}) {
  const id = b64(random(16));
  const kind = options.kind ?? "test.ping";
  const ts = options.ts ?? Date.now();
  const ct = options.ct ?? random(60);
  const canonical = ["PAIE-SIGNAL-SIG-v1", room.id, id, from.kid, to, kind, String(ts), await sha256Hex(ct)].join("\n");
  const sig = await from.sign(options.forge ? canonical + "x" : canonical);
  return { id, to, kind, ts, epoch: options.epoch ?? room.epoch, domain: "*", ct: b64(ct), sig };
}

const postSignal = async (room: TestRoom, from: TestMember, signal: Json) => call(from, "POST", `/v1/rooms/${room.id}/signals`, { body: signal });
const getSignals = async (room: TestRoom, who: TestMember, after = 0) => call(who, "GET", `/v1/rooms/${room.id}/signals`, { query: `after=${after}` });

async function openSocket(room: TestRoom, member: TestMember) {
  const res = await call(member, "GET", `/v1/rooms/${room.id}/ws`, { headers: { upgrade: "websocket" } });
  expect(res.status).toBe(101);
  const ws = res.webSocket!;
  ws.accept();
  const messages: Json[] = [];
  ws.addEventListener("message", (m) => messages.push(JSON.parse(m.data as string)));
  return { ws, messages };
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 50));

describe.skipIf(!RUST)("V3.1 signals", () => {
  it("delivers a signal to its recipient (stored, listed and pushed), never to the sender", async () => {
    const room = await createRoom();
    const a = await addMember(room, "paie");
    const b = await addMember(room, "lecteur");
    const socketA = await openSocket(room, a);
    const socketB = await openSocket(room, b);
    const signal = await makeSignal(room, room.owner, a.kid);
    const res = await postSignal(room, room.owner, signal);
    expect(res.status).toBe(201);
    const stored = (await body(res)).signal;
    expect(stored).toEqual({ ...signal, from: room.owner.kid, id: signal.id, to: a.kid, seq: 1 });
    expect(Object.keys(stored)).toEqual(["id", "from", "to", "kind", "ts", "epoch", "domain", "ct", "sig", "seq"]);
    expect((await body(await getSignals(room, a))).signals).toEqual([stored]);
    expect((await body(await getSignals(room, b))).signals).toEqual([]);
    expect((await body(await getSignals(room, room.owner))).signals).toEqual([]);
    expect((await body(await getSignals(room, a, signal.ts))).signals).toEqual([]); // newer than `after` only
    await settle();
    expect(socketA.messages.filter((m) => m.t === "signal")).toEqual([{ t: "signal", signal: stored }]);
    expect(socketB.messages.filter((m) => m.t === "signal")).toEqual([]);

    const all = await makeSignal(room, a, "*", { kind: "keys.rotated" });
    expect((await postSignal(room, a, all)).status).toBe(201);
    expect((await body(await getSignals(room, b))).signals.map((s: Json) => s.id)).toEqual([all.id]);
    expect((await body(await getSignals(room, a))).signals.map((s: Json) => s.id)).toEqual([signal.id]); // not its own "*"
    await settle();
    expect(socketB.messages.filter((m) => m.t === "signal").map((m) => m.signal.id)).toEqual([all.id]);
    expect(socketA.messages.filter((m) => m.t === "signal").map((m) => m.signal.id)).toEqual([signal.id]);
    socketA.ws.close();
    socketB.ws.close();
  });

  it("validates kind, timestamp, size, recipient, signature and duplicates", async () => {
    const room = await createRoom();
    const a = await addMember(room, "paie");
    const err = async (signal: Json, from = room.owner) => {
      const res = await postSignal(room, from, signal);
      return { status: res.status, ...(await body(res)) };
    };
    expect(await err(await makeSignal(room, room.owner, a.kid, { kind: "other.ping" }))).toMatchObject({ status: 400, error: "bad_request" });
    expect(await err(await makeSignal(room, room.owner, a.kid, { kind: "test.Ping" }))).toMatchObject({ status: 400 });
    expect(await err(await makeSignal(room, room.owner, a.kid, { ts: Date.now() - 121_000 }))).toMatchObject({ status: 400, error: "bad_timestamp" });
    expect(await err(await makeSignal(room, room.owner, a.kid, { ct: random(16 * 1024 + 1) }))).toMatchObject({ status: 413, error: "too_large" });
    expect(await err(await makeSignal(room, room.owner, a.kid, { forge: true }))).toMatchObject({ status: 400, error: "bad_signature" });
    expect(await err(await makeSignal(room, room.owner, a.kid, { epoch: 2 }))).toMatchObject({ status: 400 });
    expect(await err({ ...(await makeSignal(room, room.owner, a.kid)), domain: "SITE-01" })).toMatchObject({ status: 400 });
    expect(await err(await makeSignal(room, room.owner, "f".repeat(32)))).toMatchObject({ status: 409, error: "not_active" });
    const once = await makeSignal(room, room.owner, a.kid);
    expect((await postSignal(room, room.owner, once)).status).toBe(201);
    expect(await err(once)).toMatchObject({ status: 409, error: "signal_exists" });
    // Revoked members neither send nor receive.
    expect((await revoke(room, room.owner, a.kid)).status).toBe(200);
    expect(await err(await makeSignal(room, room.owner, a.kid))).toMatchObject({ status: 409, error: "not_active" });
    expect(await err(await makeSignal(room, a, "*"), a)).toMatchObject({ status: 403, error: "revoked" });
  });

  it("limits each member to 120 signals a minute", async () => {
    const room = await createRoom();
    const a = await addMember(room, "paie");
    for (let i = 0; i < 120; i++) expect((await postSignal(room, a, await makeSignal(room, a, room.owner.kid))).status).toBe(201);
    const limited = await postSignal(room, a, await makeSignal(room, a, room.owner.kid));
    expect(limited.status).toBe(429);
    expect((await body(limited)).error).toBe("signal_rate_limited");
    expect(Number(limited.headers.get("retry-after"))).toBeGreaterThan(0);
    expect((await postSignal(room, room.owner, await makeSignal(room, room.owner, a.kid))).status).toBe(201); // per member
  });

  it("keeps at most 500 signals per room for 10 minutes", async () => {
    const room = await createRoom();
    const a = await addMember(room, "paie");
    const stub = env.ROOMS.get(env.ROOMS.idFromName(room.id));
    const now = Date.now();
    await runInDurableObject(stub, (_i, state) => {
      for (let i = 0; i < 499; i++) {
        state.storage.sql.exec(
          "INSERT INTO signals (id, sender, recipient, kind, ts, epoch, domain, ct, sig, received_at, expires_at, seq) VALUES (?, ?, ?, 'test.ping', ?, 1, '*', 'x', 'y', ?, ?, 0)",
          `old${i}`, "c".repeat(32), a.kid, now - 1000 + i, now - 1000 + i, now + 600_000,
        );
      }
    });
    for (let i = 0; i < 2; i++) expect((await postSignal(room, room.owner, await makeSignal(room, room.owner, a.kid))).status).toBe(201);
    await runInDurableObject(stub, (_i, state) => {
      expect(state.storage.sql.exec("SELECT count(*) AS n FROM signals").one()).toEqual({ n: 500 });
      expect(state.storage.sql.exec("SELECT count(*) AS n FROM signals WHERE id = 'old0'").one()).toEqual({ n: 0 });
      state.storage.sql.exec("UPDATE signals SET expires_at = ? WHERE id LIKE 'old%'", now - 1);
    });
    expect((await body(await getSignals(room, a))).signals).toHaveLength(2);
  });
});

describe.skipIf(!RUST)("V3.7 long-poll", () => {
  const poll = (room: TestRoom, who: TestMember, query: string) => call(who, "GET", `/v1/rooms/${room.id}/poll`, { query });

  it("returns at once when events or signals are pending", async () => {
    const room = await createRoom();
    const a = await addMember(room, "paie");
    expect((await postEvent(room, room.owner, { seq: 0, hash: GENESIS })).status).toBe(201);
    const started = Date.now();
    const res = await body(await poll(room, a, "after=0&signalsAfter=0&wait=10"));
    expect(Date.now() - started).toBeLessThan(2000);
    expect(res.events.map((e: Json) => e.seq)).toEqual([1]);
    expect(res).toMatchObject({ head: { seq: 1 }, more: false, signals: [], epoch: 1 });
  });

  it("wakes on an append and on a signal, and times out empty", async () => {
    const room = await createRoom();
    const a = await addMember(room, "paie");
    let started = Date.now();
    const parked = poll(room, a, "after=0&wait=10");
    await new Promise((resolve) => setTimeout(resolve, 200));
    expect((await postEvent(room, room.owner, { seq: 0, hash: GENESIS })).status).toBe(201);
    const woke = await body(await parked);
    expect(Date.now() - started).toBeLessThan(5000);
    expect(woke.events.map((e: Json) => e.seq)).toEqual([1]);
    const head = woke.head;

    started = Date.now();
    const parked2 = poll(room, a, `after=${head.seq}&signalsAfter=${Date.now()}&wait=10`);
    await new Promise((resolve) => setTimeout(resolve, 200));
    const signal = await makeSignal(room, room.owner, a.kid, { ts: Date.now() + 1000 });
    expect((await postSignal(room, room.owner, signal)).status).toBe(201);
    const woke2 = await body(await parked2);
    expect(Date.now() - started).toBeLessThan(5000);
    expect(woke2.events).toEqual([]);
    expect(woke2.signals.map((s: Json) => s.id)).toEqual([signal.id]);

    started = Date.now();
    const empty = await body(await poll(room, a, `after=${head.seq}&signalsAfter=${signal.ts}&wait=1`));
    expect(Date.now() - started).toBeGreaterThanOrEqual(900);
    expect(empty).toMatchObject({ events: [], signals: [], head, more: false });
    expect((await poll(room, a, "wait=26")).status).toBe(400);
  });

  it("answers the silent 404 to an unsigned poll", async () => {
    const room = await createRoom();
    await expectDenied(await exports.default.fetch(`https://relay.test/v1/rooms/${room.id}/poll?after=0&wait=1`), 401);
  });
});

describe.skipIf(!RUST)("V3.6 silent relay", () => {
  it("answers one identical empty 404 to anything unverified", async () => {
    const room = await createRoom();
    const stranger = await TestMember.create();
    const base = "https://relay.test";
    const responses: Response[] = [
      await exports.default.fetch(`${base}/v1/health`),
      await exports.default.fetch(`${base}/nope`),
      await exports.default.fetch(`${base}/`, { method: "POST", body: "x" }),
      await exports.default.fetch(`${base}/v1/rooms/${room.id}/state`), // missing headers
      await call(room.owner, "GET", `/v1/rooms/${room.id}/state`, { tamper: true }), // bad signature
      await call(stranger, "GET", `/v1/rooms/${room.id}/state`), // unknown member
      await call(room.owner, "GET", `/v1/rooms/${"e".repeat(32)}/state`), // unknown room
      await call(room.owner, "GET", `/v1/rooms/${room.id}/nope`), // unknown route, signed
      await call(room.owner, "PATCH", `/v1/rooms/${room.id}/state`), // wrong method
      await call(stranger, "POST", `/v1/rooms/${room.id}/join`, { body: { not: "a join" } }), // malformed self-signed body
      await call(stranger, "POST", `/v1/rooms/${room.id}/register`, { raw: new Uint8Array([1, 2, 3]) }),
      await exports.default.fetch(`${base}/v1/operator/stats`),
      await exports.default.fetch(`${base}/v1/operator/stats`, { headers: { authorization: "Bearer nope" } }),
      await exports.default.fetch(`${base}/operator`),
      await exports.default.fetch(`${base}/v1/keybackup/${room.id}`),
      await exports.default.fetch(`${base}/v1/rooms/${room.id}/ws`, { headers: { upgrade: "websocket" } }),
      await exports.default.fetch(`${base}/v1/rooms/${room.id}/state`, { method: "OPTIONS" }),
    ];
    for (const res of responses) await expectDenied(res, 0);
  });

  it("keeps detailed errors once the signature verifies", async () => {
    const room = await createRoom();
    const skew = await call(room.owner, "GET", `/v1/rooms/${room.id}/state`, { ts: Date.now() - 3_600_000 });
    expect(skew.status).toBe(401);
    expect((await body(skew)).error).toBe("clock_skew");
    const nonce = b64(random(16));
    expect((await call(room.owner, "GET", `/v1/rooms/${room.id}/state`, { nonce })).status).toBe(200);
    expect((await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/state`, { nonce }))).error).toBe("replay");
  });
});

describe.skipIf(!RUST)("V3.8 app release proof", () => {
  afterEach(async () => {
    await operator("PATCH", "/v1/operator/settings", { app_proof_required: 0 });
  });

  async function release() {
    const r = await TestRelease.create();
    const res = await operator("POST", "/v1/operator/releases", { version: "0.6.0", pub: b64(r.pub) });
    expect(res.status).toBe(201);
    expect((await body(res)).release).toMatchObject({ kid: r.kid, version: "0.6.0", active: true });
    return r;
  }

  it("verifies a present proof and requires it once switched on", async () => {
    const room = await createRoom();
    const app = await release();
    const state = (options = {}) => call(room.owner, "GET", `/v1/rooms/${room.id}/state`, options);
    expect((await state()).status).toBe(200); // off: no proof is fine
    expect((await state({ app: { release: app } })).status).toBe(200);
    await expectDenied(await state({ app: { release: app, host: "evil.test" } }), 0);
    await expectDenied(await state({ app: { release: app, path: `/v1/rooms/${room.id}/keys` } }), 0);
    await expectDenied(await state({ app: { release: app, body: new Uint8Array([1]) } }), 0);
    // V3.10: the proof window is the signature's (5 minutes); beyond it, the silent 404 still carries Date.
    await expectDenied(await state({ app: { release: app, ts: String(Date.now() - 5000) } }), 0); // proof of another ts
    expect((await state({ ts: Date.now() - 200_000, app: { release: app } })).status).toBe(200);
    await expectDenied(await state({ ts: Date.now() - 301_000, app: { release: app } }), 0);
    await expectDenied(await state({ app: { release: await TestRelease.create() } }), 0); // unknown release
    const event = await makeEvent(room, room.owner, { seq: 0, hash: GENESIS });
    expect((await call(room.owner, "POST", `/v1/rooms/${room.id}/events`, { body: event, app: { release: app } })).status).toBe(201);

    expect((await operator("PATCH", "/v1/operator/settings", { app_proof_required: 1 })).status).toBe(200);
    await expectDenied(await state(), 0);
    expect((await state({ app: { release: app } })).status).toBe(200);
    const nonce = b64(random(16));
    expect((await state({ app: { release: app }, nonce })).status).toBe(200);
    const replay = await state({ app: { release: app }, nonce });
    expect(replay.status).toBe(401); // same nonce: refused once both signatures verified
    expect((await body(replay)).error).toBe("replay");

    expect((await operator("PATCH", `/v1/operator/releases/${app.kid}`, { active: false })).status).toBe(200);
    await expectDenied(await state({ app: { release: app } }), 0); // deactivated
    const list = await body(await operator("GET", "/v1/operator/releases"));
    expect(list.releases.find((r: Json) => r.kid === app.kid)).toMatchObject({ active: false });
  });

  it("validates release registration", async () => {
    expect((await operator("POST", "/v1/operator/releases", { version: "1", pub: "short" })).status).toBe(400);
    expect((await operator("POST", "/v1/operator/releases", { version: "1", pub: b64(random(32)), extra: 1 })).status).toBe(400);
    const pub = b64(random(32));
    expect((await operator("POST", "/v1/operator/releases", { version: "1", pub })).status).toBe(201);
    expect((await operator("POST", "/v1/operator/releases", { version: "1", pub })).status).toBe(409);
    expect((await operator("PATCH", `/v1/operator/releases/${"0".repeat(32)}`, { active: true })).status).toBe(404);
    await expectDenied(await operator("GET", "/v1/operator/releases", undefined, "nope"), 0);
  });
});

// ------------------------------------------------------------------ V3.9

function varint(out: number[], v: number) {
  while (v >= 0x80) {
    out.push((v % 0x80) | 0x80);
    v = Math.floor(v / 0x80);
  }
  out.push(v);
}
const hexBytes = (hex: string) => Array.from(hex.match(/../g)!, (h) => parseInt(h, 16));
const SCOPES = ["settings", "payroll", "attendance"];

function batchFrame(events: Json[], presence?: { state: number; view: string }): Uint8Array {
  const out: number[] = [...new TextEncoder().encode("PAIE"), 1, 2];
  varint(out, events.length + (presence ? 1 : 0));
  for (const e of events) {
    out.push(1);
    varint(out, e.seq);
    out.push(...hexBytes(e.prev));
    varint(out, e.ts);
    varint(out, e.epoch);
    out.push(SCOPES.indexOf(e.scope));
    varint(out, 0); // domain "" (v1 room)
    const ct = unb64(e.ct)!;
    varint(out, ct.length);
    out.push(...ct);
    out.push(...unb64(e.sig)!);
  }
  if (presence) {
    out.push(2, presence.state);
    const view = new TextEncoder().encode(presence.view);
    varint(out, view.length);
    out.push(...view);
  }
  return new Uint8Array(out);
}

async function gzip(data: Uint8Array): Promise<Uint8Array> {
  const stream = new Blob([data]).stream().pipeThrough(new CompressionStream("gzip"));
  return new Uint8Array(await new Response(stream).arrayBuffer());
}

async function chain(room: TestRoom, author: TestMember, n: number, from = { seq: 0, hash: GENESIS }) {
  const events = [];
  let head = from;
  for (let i = 0; i < n; i++) {
    const event = await makeEvent(room, author, head);
    events.push(event);
    const canonical = canonicalEvent(room.id, event.seq, event.prev, author.kid, event.ts, event.epoch, event.scope, await sha256Hex(unb64(event.ct)!));
    const { eventHash } = await import("../src/crypto");
    head = { seq: event.seq, hash: await eventHash(canonical, unb64(event.sig)!) };
  }
  return { events, head };
}

describe.skipIf(!RUST)("V3.9 batching, binary frames, gzip and presence", () => {
  it("appends many events and a presence update in one gzip request", async () => {
    const room = await createRoom();
    const a = await addMember(room, "paie");
    const socket = await openSocket(room, a);
    const { events, head } = await chain(room, room.owner, 3);
    const raw = await gzip(batchFrame(events, { state: 1, view: "Paie › Janvier" }));
    const res = await call(room.owner, "POST", `/v1/rooms/${room.id}/batch`, { raw, headers: { "content-encoding": "gzip" } });
    expect(res.status).toBe(200);
    const out = await body(res);
    expect(out).toMatchObject({ appended: 3, head });
    expect(out.presence).toEqual([expect.objectContaining({ kid: room.owner.kid, state: 1, view: "Paie › Janvier" })]);
    await settle();
    expect(socket.messages.filter((m) => m.t === "event").map((m) => m.event.seq)).toEqual([1, 2, 3]);
    expect(socket.messages.filter((m) => m.t === "presence")).toHaveLength(1);
    // An identical heartbeat within 15 s is coalesced: no write, no push.
    expect((await call(room.owner, "POST", `/v1/rooms/${room.id}/batch`, { raw: batchFrame([], { state: 1, view: "Paie › Janvier" }) })).status).toBe(200);
    await settle();
    expect(socket.messages.filter((m) => m.t === "presence")).toHaveLength(1);
    socket.ws.close();
    const row = await env.DB.prepare("SELECT event_count, head_seq FROM rooms WHERE id = ?").bind(room.id).first();
    expect(row).toEqual({ event_count: 3, head_seq: 3 });
  });

  it("stops at the first refused event and reports how many were appended", async () => {
    const room = await createRoom();
    const { events } = await chain(room, room.owner, 2);
    events.push(await makeEvent(room, room.owner, { seq: 2, hash: GENESIS })); // seq 3 signed, but not on the head
    const res = await call(room.owner, "POST", `/v1/rooms/${room.id}/batch`, { raw: batchFrame(events) });
    expect(res.status).toBe(409);
    expect(await body(res)).toMatchObject({ error: "conflict", appended: 2, head: { seq: 2 } });
    expect((await call(room.owner, "POST", `/v1/rooms/${room.id}/batch`, { raw: new Uint8Array([1, 2, 3]) })).status).toBe(400);
    const bomb = await gzip(new Uint8Array(600 * 1024));
    const refused = await call(room.owner, "POST", `/v1/rooms/${room.id}/batch`, { raw: bomb, headers: { "content-encoding": "gzip" } });
    expect(refused.status).toBe(400);
    expect((await body(refused)).error).toBe("bad_encoding");
    await expectDenied(await call(room.owner, "POST", `/v1/rooms/${room.id}/batch`, { raw: bomb, headers: { "content-encoding": "gzip" }, tamper: true }), 0);
  });

  it("serves the event stream as a binary frame and marks verified answers for gzip", async () => {
    const room = await createRoom();
    const { events, head } = await chain(room, room.owner, 2);
    expect((await call(room.owner, "POST", `/v1/rooms/${room.id}/batch`, { raw: batchFrame(events) })).status).toBe(200);
    const res = await call(room.owner, "GET", `/v1/rooms/${room.id}/events`, { query: "after=0", headers: { accept: "application/x-paie-frames" } });
    expect(res.headers.get("content-type")).toBe("application/x-paie-frames");
    const frame = new Uint8Array(await res.arrayBuffer());
    expect(new TextDecoder().decode(frame.subarray(0, 4))).toBe("PAIE");
    expect([frame[4], frame[5], frame[6]]).toEqual([1, 1, 2]); // version, type events, count
    expect(frame[7]).toBe(1); // first seq
    const tail = frame.subarray(frame.length - 34);
    expect(tail[0]).toBe(2); // head seq
    expect(Array.from(tail.subarray(1, 33))).toEqual(hexBytes(head.hash));
    expect(tail[33]).toBe(0); // more
    const ct = unb64(events[0]!.ct)!;
    const json = await call(room.owner, "GET", `/v1/rooms/${room.id}/events`, { query: "after=0" });
    expect(frame.length).toBeLessThan((await json.text()).length);
    expect(frame.length).toBeGreaterThan(2 * ct.length);

    const zipped = await call(room.owner, "GET", `/v1/rooms/${room.id}/state`, { headers: { "accept-encoding": "gzip" } });
    expect(zipped.status).toBe(200);
    // The runtime compresses on the HTTP wire (native, not in wasm); in-process the body is seen decoded.
    expect(zipped.headers.get("content-encoding")).toBe("gzip");
    const plain = (await zipped.json()) as Json;
    expect(plain.room).toBe(room.id);
    await expectDenied(await exports.default.fetch(`https://relay.test/v1/rooms/${room.id}/state`, { headers: { "accept-encoding": "gzip" } }), 0);
  });

  it("streams a backup close to 32 MiB and refuses one over it once verified", async () => {
    const room = await createRoom();
    await operator("PATCH", `/v1/operator/rooms/${room.id}`, { backupEnabled: true, backupQuotaBytes: 64 * 1024 * 1024 });
    const big = new Uint8Array(32 * 1024 * 1024 - 1024);
    expect((await call(room.owner, "PUT", `/v1/rooms/${room.id}/backups/full.bin`, { raw: big })).status).toBe(201);
    const over = await call(room.owner, "PUT", `/v1/rooms/${room.id}/backups/over.bin`, { raw: new Uint8Array(32 * 1024 * 1024 + 1) });
    expect(over.status).toBe(413);
    await expectDenied(await call(room.owner, "PUT", `/v1/rooms/${room.id}/backups/x.bin`, { raw: new Uint8Array(32 * 1024 * 1024 + 1), tamper: true }), 0);
  }, 60_000);

  it("takes the presence heartbeat on the poll", async () => {
    const room = await createRoom();
    const a = await addMember(room, "paie");
    const res = await body(await call(a, "GET", `/v1/rooms/${room.id}/poll`, { query: "after=0&wait=0&presence=2&view=Accueil" }));
    expect(res.presence).toEqual([expect.objectContaining({ kid: a.kid, state: 2, view: "Accueil" })]);
    expect((await call(a, "GET", `/v1/rooms/${room.id}/poll`, { query: "wait=0&presence=9" })).status).toBe(400);
  });
});

void OPERATOR;
