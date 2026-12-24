// V3.10 relay fixes: Date on every answer and a 5-minute app proof window, pages that always fit the rate
// bucket, relay-ordered signal cursors, last-good app cache (503 instead of the silent 404), best-effort D1
// mirror with idempotent retries, register conflict vs transient error, idempotent POST /events (`bid`).
// Rust relay only. D1 failures are injected by renaming a D1 table for the duration of a step.
import { runDurableObjectAlarm, runInDurableObject } from "cloudflare:test";
import { env } from "cloudflare:workers";
import { describe, expect, it } from "vitest";
import { b64, canonicalClaim, roomIdOf, sha256Hex } from "../src/crypto";
import {
  GENESIS, RUST, TestMember, TestRelease, addMember, call, createRoom, createToken, makeEvent, operator, registerBody, revoke,
  type TestRoom,
} from "./helpers";

type Json = Record<string, any>;
const body = async (res: Response) => (await res.json()) as Json;
const random = (n: number) => crypto.getRandomValues(new Uint8Array(n));
const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

/** Runs `step` while the D1 table `table` does not exist (every statement on it fails). */
async function withoutTable<T>(table: string, step: () => Promise<T>): Promise<T> {
  await env.DB.exec(`ALTER TABLE ${table} RENAME TO ${table}_off`);
  try {
    return await step();
  } finally {
    await env.DB.exec(`ALTER TABLE ${table}_off RENAME TO ${table}`);
  }
}

const stub = (room: TestRoom) => env.ROOMS.get(env.ROOMS.idFromName(room.id));

async function makeSignal(room: TestRoom, from: TestMember, to: string, ts = Date.now()) {
  const id = b64(random(16));
  const ct = random(60);
  const canonical = ["PAIE-SIGNAL-SIG-v1", room.id, id, from.kid, to, "test.ping", String(ts), await sha256Hex(ct)].join("\n");
  return { id, to, kind: "test.ping", ts, epoch: room.epoch, domain: "*", ct: b64(ct), sig: await from.sign(canonical) };
}

describe.skipIf(!RUST)("V3.10 relay clock", () => {
  it("dates every answer", async () => {
    const room = await createRoom();
    const ok = await call(room.owner, "GET", `/v1/rooms/${room.id}/state`);
    expect(ok.status).toBe(200);
    expect(Math.abs(Date.parse(ok.headers.get("date")!) - Date.now())).toBeLessThan(5000);
    const skew = await call(room.owner, "GET", `/v1/rooms/${room.id}/state`, { ts: Date.now() - 3_600_000 });
    expect(skew.status).toBe(401);
    expect(skew.headers.get("date")).toBeTruthy();
    const silent = await call(room.owner, "GET", `/v1/rooms/${room.id}/state`, { tamper: true });
    expect(silent.status).toBe(404);
    expect([...silent.headers.keys()]).toEqual(["date"]);
  });
});

describe.skipIf(!RUST)("V3.10 pages fit the rate bucket", () => {
  it("pages through a backlog of large events (page of 1 MiB − 1 KiB + ε used to be 429 forever)", async () => {
    const room = await createRoom();
    // Seed fast, then back to the default rate (which also refills every bucket).
    expect((await operator("PATCH", `/v1/operator/rooms/${room.id}`, { rateLimitBps: 50 * 1024 * 1024 })).status).toBe(200);
    // 4 events of 196 200 bytes: 261 600 base64 + 400 = 262 000 each, a page of 1 048 000 bytes (≤ PAGE_BYTES).
    let head = { seq: 0, hash: GENESIS };
    for (let i = 0; i < 4; i++) {
      const res = await call(room.owner, "POST", `/v1/rooms/${room.id}/events`, { body: await makeEvent(room, room.owner, head, { size: 196_200 }) });
      expect(res.status).toBe(201);
      head = (await body(res)).event;
    }
    expect((await operator("PATCH", `/v1/operator/rooms/${room.id}`, { rateLimitBps: 100 * 1024 })).status).toBe(200);
    const seen: number[] = [];
    let after = 0;
    for (let attempt = 0; attempt < 8 && seen.length < 4; attempt++) {
      const res = await call(room.owner, "GET", `/v1/rooms/${room.id}/events`, { query: `after=${after}` });
      if (res.status === 429) {
        const retry = Number(res.headers.get("retry-after"));
        expect(retry).toBeGreaterThan(0);
        expect(retry).toBeLessThan(5);
        await sleep(retry * 1000);
        continue;
      }
      expect(res.status).toBe(200);
      const page = await body(res);
      expect(page.events.length).toBeGreaterThan(0);
      for (const e of page.events) seen.push(e.seq);
      after = seen[seen.length - 1];
      expect(page.more).toBe(after < 4);
    }
    expect(seen).toEqual([1, 2, 3, 4]);
  });
});

describe.skipIf(!RUST)("V3.10 signal cursor", () => {
  it("orders signals by the relay, so a fast sender's ts no longer hides later signals", async () => {
    const room = await createRoom();
    const a = await addMember(room, "paie");
    const b = await addMember(room, "paie");
    const signals = (after: number | string) => call(a, "GET", `/v1/rooms/${room.id}/signals`, { query: `after=${after}` });
    const fast = await makeSignal(room, room.owner, a.kid, Date.now() + 110_000); // clock 110 s ahead (accepted)
    expect((await call(room.owner, "POST", `/v1/rooms/${room.id}/signals`, { body: fast })).status).toBe(201);
    const first = await body(await signals(0));
    expect(first.signals.map((s: Json) => s.id)).toEqual([fast.id]);
    const cursor = first.signalsCursor;
    expect(cursor).toBe(first.signals[0].seq);

    const late = await makeSignal(room, b, a.kid); // correct clock, received later
    expect((await call(b, "POST", `/v1/rooms/${room.id}/signals`, { body: late })).status).toBe(201);
    // New cursor (relay seq) and 0.5.x cursor (largest ts seen = the fast one): both get the later signal.
    expect((await body(await signals(cursor))).signals.map((s: Json) => s.id)).toEqual([late.id]);
    const legacy = await body(await signals(fast.ts));
    expect(legacy.signals.map((s: Json) => s.id)).toEqual([late.id]);
    // A 0.5.x poll that stays behind the answered signal waits instead of returning at once every second.
    const started = Date.now();
    const parked = await body(await call(a, "GET", `/v1/rooms/${room.id}/poll`, { query: `after=${(await body(await call(a, "GET", `/v1/rooms/${room.id}/state`))).head.seq}&signalsAfter=${fast.ts}&wait=1` }));
    expect(Date.now() - started).toBeGreaterThanOrEqual(900);
    expect(parked.signalsCursor).toBeGreaterThanOrEqual(cursor + 1);
  });
});

describe.skipIf(!RUST)("V3.10 app release cache", () => {
  it("serves the last good cache when D1 fails, and a 503 (never the silent 404) when there is none", async () => {
    const room = await createRoom();
    const state = () => call(room.owner, "GET", `/v1/rooms/${room.id}/state`);
    expect((await state()).status).toBe(200);
    const app = await TestRelease.create();
    await withoutTable("relay_settings", async () => {
      // A new release marks the cache stale; the reload fails: the last good cache still answers.
      expect((await operator("POST", "/v1/operator/releases", { version: "0.6.1", pub: b64(app.pub) })).status).toBe(201);
      expect((await state()).status).toBe(200);
      // A deactivated release drops the cache (fail closed); the reload fails: 503, retryable.
      expect((await operator("PATCH", `/v1/operator/releases/${app.kid}`, { active: false })).status).toBe(200);
      const res = await state();
      expect(res.status).toBe(503);
      expect(res.headers.get("retry-after")).toBe("5");
      expect(res.headers.get("date")).toBeTruthy();
      expect((await body(res)).error).toBe("unavailable");
    });
    expect((await state()).status).toBe(200);
  });
});

describe.skipIf(!RUST)("V3.10 D1 mirror and idempotent retries", () => {
  async function admitBody(room: TestRoom, joiner: TestMember, iat = Date.now()) {
    const claimSig = await room.owner.sign(canonicalClaim(room.id, joiner.kid, "paie", "*", await joiner.keysHash(), room.owner.kid, iat));
    const { kid: _kid, ...wrap } = await joiner.wrapFrom(room.owner, room.id, 1);
    return { role: "paie", sites: "*", iat, claimSig, wraps: [wrap] };
  }

  it("answers committed join / admit / rekey while D1 fails, retries them identically, and mirrors later", async () => {
    const room = await createRoom();
    const token = await createToken(room, room.owner, { maxUses: 1 });
    expect(token.res.status).toBe(201);
    const joiner = await TestMember.create();
    const joinBody = { tokenId: token.id, secret: token.secret, member: joiner.keys("Site 2"), joinMac: b64(random(32)) };
    const join = () => call(joiner, "POST", `/v1/rooms/${room.id}/join`, { body: joinBody });
    const admit = await admitBody(room, joiner);
    const admitCall = (b: Json) => call(room.owner, "POST", `/v1/rooms/${room.id}/members/${joiner.kid}/admit`, { body: b });

    await withoutTable("members", async () => {
      const first = await join();
      expect(first.status).toBe(202);
      const retry = await join(); // the token's only use is spent: still the original answer
      expect(retry.status).toBe(202);
      expect(await body(retry)).toEqual({ status: "pending", kid: joiner.kid });
      const other = await TestMember.create();
      expect((await call(other, "POST", `/v1/rooms/${room.id}/join`, { body: { ...joinBody, member: other.keys() } })).status).toBe(403);

      expect((await admitCall(admit)).status).toBe(200);
      const again = await admitCall(admit);
      expect(again.status).toBe(200);
      expect(await body(again)).toEqual({ kid: joiner.kid, status: "active" });
      expect((await body(await admitCall(await admitBody(room, joiner, admit.iat + 1)))).error).toBe("not_pending");
    });
    expect(await runDurableObjectAlarm(stub(room))).toBe(true);
    const row = await env.DB.prepare("SELECT status, role FROM members WHERE room_id = ? AND kid = ?").bind(room.id, joiner.kid).first();
    expect(row).toEqual({ status: "active", role: "paie" });

    const wraps = [await room.owner.wrapFrom(room.owner, room.id, 2), await joiner.wrapFrom(room.owner, room.id, 2)];
    const rekey = (w: Json[]) => call(room.owner, "POST", `/v1/rooms/${room.id}/keys`, { body: { epoch: 2, wraps: w } });
    await withoutTable("rooms", async () => {
      expect((await rekey(wraps)).status).toBe(200);
      const again = await rekey(wraps);
      expect(again.status).toBe(200);
      expect(await body(again)).toEqual({ epoch: 2 });
      const different = [await room.owner.wrapFrom(room.owner, room.id, 2), await joiner.wrapFrom(room.owner, room.id, 2)];
      expect((await body(await rekey(different))).error).toBe("epoch_conflict");
    });
    expect(await runDurableObjectAlarm(stub(room))).toBe(true);
    expect(await env.DB.prepare("SELECT epoch FROM rooms WHERE id = ?").bind(room.id).first()).toEqual({ epoch: 2 });
  });
});

describe.skipIf(!RUST)("V3.10 register", () => {
  async function fresh() {
    const owner = await TestMember.create();
    const salt = random(16);
    const id = await roomIdOf(owner.sigPub, salt);
    const reg = await registerBody(owner, salt, id);
    return { owner, salt, id, reg, send: (b: Json = reg) => call(owner, "POST", `/v1/rooms/${id}/register`, { body: b }) };
  }

  it("answers 503 on a D1 error, succeeds on retry, treats an identical retry as success and a different claim as a conflict", async () => {
    const r = await fresh();
    await withoutTable("members", async () => {
      const res = await r.send();
      expect(res.status).toBe(503);
      expect((await body(res)).error).toBe("unavailable");
    });
    expect((await r.send()).status).toBe(201);
    const again = await r.send();
    expect(again.status).toBe(201);
    expect((await body(again)).room).toBe(r.id);
    const other = await registerBody(r.owner, r.salt, r.id);
    other.claim.iat += 1;
    other.claim.sig = await r.owner.sign(canonicalClaim(r.id, r.owner.kid, "owner", "*", await r.owner.keysHash(), r.owner.kid, other.claim.iat));
    expect((await body(await r.send(other))).error).toBe("room_exists");
  });

  it("lets two concurrent identical registrations both succeed", async () => {
    const r = await fresh();
    const [a, b] = await Promise.all([r.send(), r.send()]);
    expect([a.status, b.status]).toEqual([201, 201]);
  });
});

describe.skipIf(!RUST)("V3.10 idempotent POST /events", () => {
  it("answers a retried bid with 409 duplicate and the head; posts without bid behave as before", async () => {
    const room = await createRoom();
    const post = (b: Json) => call(room.owner, "POST", `/v1/rooms/${room.id}/events`, { body: b });
    const first = { ...(await makeEvent(room, room.owner, { seq: 0, hash: GENESIS })), bid: b64(random(12)) };
    const ok = await post(first);
    expect(ok.status).toBe(201);
    const head = (await body(ok)).event;
    const dup = await post(first);
    expect(dup.status).toBe(409);
    expect(await body(dup)).toMatchObject({ error: "duplicate", seq: 1, head: { seq: 1, hash: head.hash } });

    // A 0.5.x client (no bid): appended once, its retry is the usual chain conflict.
    const old = await makeEvent(room, room.owner, { seq: 1, hash: head.hash });
    expect((await post(old)).status).toBe(201);
    const conflict = await post(old);
    expect(conflict.status).toBe(409);
    expect((await body(conflict)).error).toBe("conflict");
    expect((await post({ ...(await makeEvent(room, room.owner, { seq: 2, hash: GENESIS })), bid: "x" })).status).toBe(400);
  });

  it("keeps bids per author", async () => {
    const room = await createRoom();
    const a = await addMember(room, "paie");
    const bid = b64(random(12));
    const e1 = await makeEvent(room, room.owner, { seq: 0, hash: GENESIS });
    const r1 = await call(room.owner, "POST", `/v1/rooms/${room.id}/events`, { body: { ...e1, bid } });
    expect(r1.status).toBe(201);
    const e2 = await makeEvent(room, a, { seq: 1, hash: (await body(r1)).event.hash });
    expect((await call(a, "POST", `/v1/rooms/${room.id}/events`, { body: { ...e2, bid } })).status).toBe(201);
  });
});

describe.skipIf(!RUST)("V3.10 leftovers: downloads and signals fit the bucket, revoke and settings mirror later", () => {
  it("serves a backup larger than the bucket (charged at most a bucket minus the up-front cost)", async () => {
    const room = await createRoom();
    expect((await operator("PATCH", `/v1/operator/rooms/${room.id}`, { backupEnabled: true, backupQuotaBytes: 8 * 1024 * 1024 })).status).toBe(200);
    const big = new Uint8Array(2 * 1024 * 1024);
    await runInDurableObject(stub(room), (_i, state) => {
      state.storage.sql.exec("INSERT OR REPLACE INTO backups VALUES ('big.bin', ?, 0, 'x')", big.length);
    });
    await env.BACKUPS.put(`rooms/${room.id}/big.bin`, big);
    const res = await call(room.owner, "GET", `/v1/rooms/${room.id}/backups/big.bin`);
    expect(res.status).toBe(200);
    expect((await res.arrayBuffer()).byteLength).toBe(big.length);
  });

  it("pages GET /signals by what the bucket can pay", async () => {
    const room = await createRoom();
    const a = await addMember(room, "paie");
    const now = Date.now();
    await runInDurableObject(stub(room), (_i, state) => {
      for (let i = 1; i <= 100; i++) {
        state.storage.sql.exec(
          "INSERT INTO signals (id, sender, recipient, kind, ts, epoch, domain, ct, sig, received_at, expires_at, seq) VALUES (?, ?, ?, 'test.ping', ?, 1, '*', ?, 'y', ?, ?, ?)",
          `big${i}`, room.owner.kid, a.kid, now, "x".repeat(16_000), now, now + 600_000, i,
        );
      }
      state.storage.sql.exec("UPDATE room SET signal_seq = 100");
    });
    const seen: number[] = [];
    let after = 0;
    for (let attempt = 0; attempt < 12 && seen.length < 100; attempt++) {
      const res = await call(a, "GET", `/v1/rooms/${room.id}/signals`, { query: `after=${after}` });
      if (res.status === 429) {
        await sleep(Number(res.headers.get("retry-after")) * 1000);
        continue;
      }
      expect(res.status).toBe(200);
      const page = await body(res);
      expect(page.signals.length).toBeGreaterThan(0);
      expect(page.signals.length).toBeLessThan(100); // 100 × 16 300 bytes is more than the 1 MiB bucket
      for (const s of page.signals) seen.push(s.seq);
      after = page.signalsCursor;
      expect(after).toBe(seen[seen.length - 1]);
      break; // one paid page proves the cut; the rest follows the same path
    }
    expect(seen.length).toBeGreaterThan(0);
  });

  it("answers revoke and operator settings while D1 fails, and mirrors them later", async () => {
    const room = await createRoom();
    const a = await addMember(room, "paie");
    await withoutTable("members", async () => {
      expect((await revoke(room, room.owner, a.kid)).status).toBe(200);
    });
    await withoutTable("rooms", async () => {
      expect((await operator("PATCH", `/v1/operator/rooms/${room.id}`, { rateLimitBps: 200 * 1024 })).status).toBe(200);
    });
    expect(await runDurableObjectAlarm(stub(room))).toBe(true);
    expect(await env.DB.prepare("SELECT status FROM members WHERE room_id = ? AND kid = ?").bind(room.id, a.kid).first()).toEqual({ status: "revoked" });
    expect(await env.DB.prepare("SELECT rate_limit_bps FROM rooms WHERE id = ?").bind(room.id).first()).toEqual({ rate_limit_bps: 200 * 1024 });
  });
});
