import { runInDurableObject } from "cloudflare:test";
import { env, exports } from "cloudflare:workers";
import { describe, expect, it } from "vitest";
import { admittedHash, b64, canonicalPolicy, canonicalPolicyV2, policyHash, roomIdOf } from "../src/crypto";
import {
  GENESIS, OPERATOR, RUST, TestMember, addMember, admit, call, createRoom, createToken, expectDenied, expectedHash, join, makeEvent, operator,
  postEvent, registerBody, revoke,
} from "./helpers";

type Json = Record<string, any>;
const body = async (res: Response) => (await res.json()) as Json;

describe("health and transport", () => {
  it("answers health without CORS", async () => {
    if (RUST) {
      // V3.6: no public health; members ask their room, signed.
      await expectDenied(await exports.default.fetch("https://relay.test/v1/health"), 200);
      const room = await createRoom();
      const res = await call(room.owner, "GET", `/v1/rooms/${room.id}/health`);
      expect(res.status).toBe(200);
      expect(res.headers.get("access-control-allow-origin")).toBeNull();
      expect(await res.json()).toMatchObject({ ok: true, protocols: [1, 2] });
      await expectDenied(await exports.default.fetch(`https://relay.test/v1/rooms/${room.id}/health`, { method: "OPTIONS" }), 405);
      return;
    }
    const res = await exports.default.fetch("https://relay.test/v1/health");
    expect(res.status).toBe(200);
    expect(res.headers.get("access-control-allow-origin")).toBeNull();
    const pre = await exports.default.fetch("https://relay.test/v1/health", { method: "OPTIONS" });
    expect(pre.status).toBe(405);
  });

  it("rejects malformed room ids and oversized bodies", async () => {
    await expectDenied(await exports.default.fetch("https://relay.test/v1/rooms/NOT-A-ROOM/state"), 400, "bad_room");
    const room = await createRoom();
    const res = await call(room.owner, "POST", `/v1/rooms/${room.id}/events`, { raw: new Uint8Array(600 * 1024) });
    expect(res.status).toBe(413);
  });
});

describe("room registration", () => {
  it("registers the first instance and reserves the room in D1", async () => {
    const room = await createRoom();
    const row = await env.DB.prepare("SELECT owner_kid, token_max_uses, rate_limit_bps, backup_enabled FROM rooms WHERE id = ?").bind(room.id).first();
    expect(row).toEqual({ owner_kid: room.owner.kid, token_max_uses: 3, rate_limit_bps: 102400, backup_enabled: 0 });
    const state = await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/state`));
    expect(state.me).toMatchObject({ kid: room.owner.kid, role: "owner", status: "active" });
    expect(state.head).toEqual({ seq: 0, hash: GENESIS });
    expect(state.epoch).toBe(1);
    const keys = await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/keys`));
    expect(keys.wraps).toHaveLength(1);
  });

  it("refuses a second registration, a foreign room id, a bad signature and replays", async () => {
    const owner = await TestMember.create();
    const salt = crypto.getRandomValues(new Uint8Array(16));
    const id = await roomIdOf(owner.sigPub, salt);
    const reg = await registerBody(owner, salt, id);
    const nonce = b64(crypto.getRandomValues(new Uint8Array(16)));
    const first = await call(owner, "POST", `/v1/rooms/${id}/register`, { body: reg, nonce });
    expect(first.status).toBe(201);
    const replay = await call(owner, "POST", `/v1/rooms/${id}/register`, { body: reg, nonce });
    expect(replay.status).toBe(401);
    expect((await body(replay)).error).toBe("replay");
    // V3.10 (Rust): an identical re-signed retry gets the original 201; a different claim is still 409 (v310.test.ts).
    expect((await call(owner, "POST", `/v1/rooms/${id}/register`, { body: reg })).status).toBe(RUST ? 201 : 409);

    const other = await TestMember.create();
    const otherRoom = "f".repeat(32);
    const foreign = await call(other, "POST", `/v1/rooms/${otherRoom}/register`, { body: await registerBody(other, salt, otherRoom) });
    expect(foreign.status).toBe(400);

    const third = await TestMember.create();
    const thirdRoom = await roomIdOf(third.sigPub, salt);
    const bad = await call(third, "POST", `/v1/rooms/${thirdRoom}/register`, { body: await registerBody(third, salt, thirdRoom), tamper: true });
    await expectDenied(bad, 401, "bad_signature");
    const skew = await call(third, "POST", `/v1/rooms/${thirdRoom}/register`, { body: await registerBody(third, salt, thirdRoom), ts: Date.now() - 3_600_000 });
    expect((await body(skew)).error).toBe("clock_skew");
  });
});

describe("join tokens", () => {
  it("allows at most 3 uses by default", async () => {
    const room = await createRoom();
    const token = await createToken(room, room.owner);
    expect(token.res.status).toBe(201);
    expect((await body(token.res)).maxUses).toBe(3);
    for (let i = 0; i < 3; i++) expect((await join(room, token)).res.status).toBe(202);
    const fourth = await join(room, token);
    expect(fourth.res.status).toBe(403);
    expect((await body(fourth.res)).error).toBe("token_exhausted");
  });

  it("caps maxUses at the group setting, which the operator can change", async () => {
    const room = await createRoom();
    expect((await createToken(room, room.owner, { maxUses: 4 })).res.status).toBe(400);
    expect((await operator("PATCH", `/v1/operator/rooms/${room.id}`, { tokenMaxUses: 5 })).status).toBe(200);
    const token = await createToken(room, room.owner, { maxUses: 5 });
    expect(token.res.status).toBe(201);
    for (let i = 0; i < 5; i++) expect((await join(room, token)).res.status).toBe(202);
    expect((await join(room, token)).res.status).toBe(403);
  });

  it("rejects expired, revoked and wrong-secret tokens and stores only hashes", async () => {
    const room = await createRoom();
    const token = await createToken(room, room.owner);
    const wrong = await join(room, { id: token.id, secret: b64(crypto.getRandomValues(new Uint8Array(32))) });
    expect((await body(wrong.res)).error).toBe("bad_token");

    const stub = env.ROOMS.get(env.ROOMS.idFromName(room.id));
    await runInDurableObject(stub, (_instance, state) => {
      const row = state.storage.sql.exec("SELECT * FROM tokens WHERE id = ?", token.id).one();
      expect(Object.values(row)).not.toContain(token.secret);
      state.storage.sql.exec("UPDATE tokens SET expires_at = ? WHERE id = ?", Date.now() - 1, token.id);
    });
    expect((await body((await join(room, token)).res)).error).toBe("token_expired");

    const second = await createToken(room, room.owner);
    expect((await call(room.owner, "DELETE", `/v1/rooms/${room.id}/tokens/${second.id}`)).status).toBe(200);
    expect((await body((await join(room, second)).res)).error).toBe("token_revoked");

    const list = await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/tokens`));
    expect(JSON.stringify(list)).not.toContain("secret");
  });

  it("enforces who may issue which role", async () => {
    const room = await createRoom();
    const admin = await addMember(room, "admin");
    const paie = await addMember(room, "paie");
    expect((await createToken(room, admin, { role: "admin" })).res.status).toBe(403);
    expect((await createToken(room, admin, { role: "lecteur" })).res.status).toBe(201);
    expect((await createToken(room, paie, { role: "lecteur" })).res.status).toBe(403);
    expect((await createToken(room, room.owner, { role: "owner" })).res.status).toBe(400);
    const siteAdmin = await addMember(room, "admin", "SITE-02");
    expect((await createToken(room, siteAdmin, { role: "paie", sites: "*" })).res.status).toBe(403);
    expect((await createToken(room, siteAdmin, { role: "paie", sites: "SITE-02" })).res.status).toBe(201);
  });
});

describe("join and admission", () => {
  it("keeps a joiner pending until an admin admits it with every epoch key", async () => {
    const room = await createRoom();
    const token = await createToken(room, room.owner, { role: "paie", sites: "SITE-02" });
    const { res, joiner } = await join(room, token);
    expect(res.status).toBe(202);
    const pendingState = await body(await call(joiner, "GET", `/v1/rooms/${room.id}/state`));
    expect(pendingState.me.status).toBe("pending");
    expect((await postEvent(room, joiner, { seq: 0, hash: GENESIS })).status).toBe(403);
    expect((await call(joiner, "GET", `/v1/rooms/${room.id}/events`)).status).toBe(403);

    expect((await body(await admit(room, room.owner, joiner, "admin", "SITE-02"))).error).toBe("grant_mismatch");
    const paie = await addMember(room, "paie");
    expect((await admit(room, paie, joiner, "paie", "SITE-02")).status).toBe(403);
    expect((await admit(room, room.owner, joiner, "paie", "SITE-02")).status).toBe(200);
    expect((await admit(room, room.owner, joiner, "paie", "SITE-02")).status).toBe(409);
    const keys = await body(await call(joiner, "GET", `/v1/rooms/${room.id}/keys`));
    expect(keys.wraps).toHaveLength(1);
    expect(keys.wraps[0].by).toBe(room.owner.kid);
    const state = await body(await call(joiner, "GET", `/v1/rooms/${room.id}/state`));
    const me = state.members.find((m: Json) => m.kid === joiner.kid);
    expect(me).toMatchObject({ status: "active", role: "paie", sites: "SITE-02", issuer: room.owner.kid });
  });

  it("lets only the owner admit when the owner-signed policy says so", async () => {
    const room = await createRoom();
    const admin = await addMember(room, "admin");
    const policy = async (by: TestMember, value: string, ts = Date.now(), signer = by) =>
      call(by, "POST", `/v1/rooms/${room.id}/policy`, {
        body: { name: "ownerOnlyAdmit", value, ts, sig: await signer.sign(canonicalPolicy(room.id, "ownerOnlyAdmit", value, ts)) },
      });
    expect((await body(await call(admin, "GET", `/v1/rooms/${room.id}/state`))).policies).toEqual([]);
    expect((await policy(admin, "1")).status).toBe(403);
    expect((await policy(room.owner, "1", Date.now(), admin)).status).toBe(400);
    const ts = Date.now();
    expect((await policy(room.owner, "1", ts)).status).toBe(200);
    expect((await policy(room.owner, "0", ts)).status).toBe(409);
    const state = await body(await call(admin, "GET", `/v1/rooms/${room.id}/state`));
    expect(state.policies).toMatchObject([{ name: "ownerOnlyAdmit", value: "1", ts }]);

    const token = await createToken(room, admin, { role: "paie", sites: "*" });
    const { joiner } = await join(room, token);
    expect((await body(await admit(room, admin, joiner))).error).toBe("owner_only_admission");
    expect((await policy(room.owner, "0", ts + 1)).status).toBe(200);
    expect((await admit(room, admin, joiner)).status).toBe(200);
  });

  it("keeps the whole v2 policy chain, linked to the v1 statement, with the admitted snapshot", async () => {
    const room = await createRoom();
    const admin = await addMember(room, "admin");
    const byAdmin = await addMember(room, "paie", "*", admin);
    const legacyTs = Date.now() - 1000;
    const legacy = canonicalPolicy(room.id, "ownerOnlyAdmit", "1", legacyTs);
    expect((await call(room.owner, "POST", `/v1/rooms/${room.id}/policy`, {
      body: { name: "ownerOnlyAdmit", value: "1", ts: legacyTs, sig: await room.owner.sign(legacy) },
    })).status).toBe(200);
    const statement = async (seq: number, prev: string, value: string, ts: number, admitted: string[], signer = room.owner) => {
      const canonical = canonicalPolicyV2(room.id, seq, prev, "ownerOnlyAdmit", value, ts, await admittedHash(admitted));
      return { canonical, body: { v: 2, seq, prev, name: "ownerOnlyAdmit", value, ts, admitted, sig: await signer.sign(canonical) } };
    };
    const post = (by: TestMember, b: Json) => call(by, "POST", `/v1/rooms/${room.id}/policy`, { body: b });
    const now = Date.now();
    // The first v2 statement links to the v1 one.
    const off = await statement(1, await policyHash(legacy), "0", now, []);
    expect((await post(admin, off.body)).status).toBe(403);
    expect((await post(room.owner, (await statement(1, GENESIS, "0", now, [])).body)).status).toBe(409);
    expect((await post(room.owner, (await statement(1, await policyHash(legacy), "0", now, [], admin)).body)).status).toBe(400);
    expect((await post(room.owner, (await statement(1, await policyHash(legacy), "0", now, [byAdmin.kid])).body)).status).toBe(400);
    expect((await post(room.owner, off.body)).status).toBe(200);
    // v1 is frozen now; replays and gaps are refused.
    expect((await call(room.owner, "POST", `/v1/rooms/${room.id}/policy`, {
      body: { name: "ownerOnlyAdmit", value: "1", ts: now + 1, sig: await room.owner.sign(canonicalPolicy(room.id, "ownerOnlyAdmit", "1", now + 1)) },
    })).status).toBe(409);
    expect((await post(room.owner, off.body)).status).toBe(409);
    const offHash = await policyHash(off.canonical);
    expect((await post(room.owner, (await statement(3, offHash, "1", now + 1, [byAdmin.kid])).body)).status).toBe(409);
    // "On" must snapshot exactly the admin-admitted members.
    expect((await body(await post(room.owner, (await statement(2, offHash, "1", now + 1, [])).body))).error).toBe("policy_snapshot");
    const on = await statement(2, offHash, "1", now + 1, [byAdmin.kid]);
    expect((await post(room.owner, on.body)).status).toBe(200);
    const token = await createToken(room, admin, { role: "paie", sites: "*" });
    const { joiner } = await join(room, token);
    expect((await body(await admit(room, admin, joiner))).error).toBe("owner_only_admission");

    const state = await body(await call(admin, "GET", `/v1/rooms/${room.id}/state`));
    expect(state.policies).toMatchObject([{ name: "ownerOnlyAdmit", value: "1", ts: legacyTs }]);
    expect(state.policyChain).toEqual([off.body, on.body]);
  });

  it("refuses a second join by the same instance", async () => {
    const room = await createRoom();
    const token = await createToken(room, room.owner);
    const { joiner } = await join(room, token);
    expect((await join(room, token, joiner)).res.status).toBe(409);
  });
});

describe("event chain contract", () => {
  it("appends a valid chain and serves it page by page", async () => {
    const room = await createRoom();
    let head = { seq: 0, hash: GENESIS };
    for (let i = 0; i < 5; i++) {
      const event = await makeEvent(room, room.owner, head);
      const res = await call(room.owner, "POST", `/v1/rooms/${room.id}/events`, { body: event });
      expect(res.status).toBe(201);
      const stored = (await body(res)).event;
      expect(stored.hash).toBe(await expectedHash(room, room.owner, event));
      head = { seq: stored.seq, hash: stored.hash };
    }
    const page = await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/events`, { query: "after=1&limit=2" }));
    expect(page.events.map((e: Json) => e.seq)).toEqual([2, 3]);
    expect(page.more).toBe(true);
    expect(page.head).toEqual(head);
    expect(page.events[1].prev).toBe(page.events[0].hash);
    const row = await env.DB.prepare("SELECT event_count, head_seq FROM rooms WHERE id = ?").bind(room.id).first();
    expect(row).toEqual({ event_count: 5, head_seq: 5 });
  });

  it("rejects forks with the current head", async () => {
    const room = await createRoom();
    const first = await body(await postEvent(room, room.owner, { seq: 0, hash: GENESIS }));
    const fork = await postEvent(room, room.owner, { seq: 0, hash: GENESIS });
    expect(fork.status).toBe(409);
    const conflict = await body(fork);
    expect(conflict.error).toBe("conflict");
    expect(conflict.head).toEqual({ seq: 1, hash: first.event.hash });
    const wrongPrev = await postEvent(room, room.owner, { seq: 1, hash: "a".repeat(64) });
    expect(wrongPrev.status).toBe(409);
  });

  it("rejects a bad signature, a non-member and a revoked member", async () => {
    const room = await createRoom();
    const event = await makeEvent(room, room.owner, { seq: 0, hash: GENESIS });
    const forged = { ...event, sig: b64(crypto.getRandomValues(new Uint8Array(64))) };
    const bad = await call(room.owner, "POST", `/v1/rooms/${room.id}/events`, { body: forged });
    expect((await body(bad)).error).toBe("bad_signature");

    const stranger = await TestMember.create();
    await expectDenied(await postEvent(room, stranger, { seq: 0, hash: GENESIS }), 401, "unknown_member");

    const paie = await addMember(room, "paie");
    expect((await revoke(room, room.owner, paie.kid)).status).toBe(200);
    const revoked = await postEvent(room, paie, { seq: 0, hash: GENESIS });
    expect(revoked.status).toBe(403);
    expect((await body(revoked)).error).toBe("revoked");
    expect((await call(paie, "GET", `/v1/rooms/${room.id}/state`)).status).toBe(403);
  });

  it("enforces role per scope", async () => {
    const room = await createRoom();
    const lecteur = await addMember(room, "lecteur");
    const paie = await addMember(room, "paie");
    const admin = await addMember(room, "admin");
    const genesis = { seq: 0, hash: GENESIS };
    expect((await body(await postEvent(room, lecteur, genesis, { scope: "payroll" }))).error).toBe("forbidden_scope");
    expect((await body(await postEvent(room, paie, genesis, { scope: "settings" }))).error).toBe("forbidden_scope");
    expect((await postEvent(room, paie, genesis, { scope: "attendance" })).status).toBe(201);
    const head = (await body(await call(admin, "GET", `/v1/rooms/${room.id}/state`))).head;
    expect((await postEvent(room, admin, head, { scope: "settings" })).status).toBe(201);
    expect((await body(await postEvent(room, admin, head, { scope: "unknown" }))).error).toBe("bad_request");
  });

  it("only lets the owner revoke admins and never the owner", async () => {
    const room = await createRoom();
    const admin = await addMember(room, "admin");
    const admin2 = await addMember(room, "admin");
    const siteAdmin = await addMember(room, "admin", "SITE-02");
    const clerk1 = await addMember(room, "paie", "SITE-01");
    const clerk2 = await addMember(room, "paie", "SITE-02");
    expect((await revoke(room, admin, admin2.kid)).status).toBe(403);
    expect((await revoke(room, admin, room.owner.kid)).status).toBe(403);
    expect((await revoke(room, siteAdmin, clerk1.kid)).status).toBe(403); // outside its sites
    expect((await call(room.owner, "POST", `/v1/rooms/${room.id}/members/${clerk2.kid}/revoke`, { body: {} })).status).toBe(400); // unsigned
    expect((await revoke(room, siteAdmin, clerk2.kid, { forge: true })).status).toBe(400); // signature over other content
    expect((await revoke(room, siteAdmin, clerk2.kid, { afterSeq: 99 })).status).toBe(400); // beyond the head
    expect((await revoke(room, siteAdmin, clerk2.kid)).status).toBe(200);
    expect((await revoke(room, room.owner, admin2.kid)).status).toBe(200);
    const state = await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/state`));
    expect(state.members.find((m: Json) => m.kid === clerk2.kid)).toMatchObject({ status: "revoked", revokedBy: siteAdmin.kid, revokeAfter: 0 });
  });

  it("rotates the epoch after a revocation and refuses stale-epoch events", async () => {
    const room = await createRoom();
    const paie = await addMember(room, "paie");
    const gone = await addMember(room, "paie");
    await revoke(room, room.owner, gone.kid);
    const incomplete = [await room.owner.wrapFrom(room.owner, room.id, 2)];
    const partial = await call(room.owner, "POST", `/v1/rooms/${room.id}/keys`, { body: { epoch: 2, wraps: incomplete } });
    expect((await body(partial)).error).toBe("members_changed");
    const wraps = [await room.owner.wrapFrom(room.owner, room.id, 2), await paie.wrapFrom(room.owner, room.id, 2)];
    expect((await call(paie, "POST", `/v1/rooms/${room.id}/keys`, { body: { epoch: 2, wraps } })).status).toBe(403);
    expect((await call(room.owner, "POST", `/v1/rooms/${room.id}/keys`, { body: { epoch: 2, wraps } })).status).toBe(200);
    const stale = await postEvent(room, paie, { seq: 0, hash: GENESIS }, { epoch: 1 });
    expect((await body(stale)).error).toBe("stale_epoch");
    room.epoch = 2;
    expect((await postEvent(room, paie, { seq: 0, hash: GENESIS })).status).toBe(201);
    const keys = await body(await call(paie, "GET", `/v1/rooms/${room.id}/keys`));
    expect(keys.wraps.map((w: Json) => w.epoch)).toEqual([1, 2]);
    // A member admitted now needs keys for both epochs.
    const token = await createToken(room, room.owner);
    const { joiner } = await join(room, token);
    expect((await admit({ ...room, epoch: 1 }, room.owner, joiner)).status).toBe(400);
    expect((await admit(room, room.owner, joiner)).status).toBe(200);
  });

  it("pushes events to WebSocket subscribers", async () => {
    const room = await createRoom();
    const paie = await addMember(room, "paie");
    const res = await call(paie, "GET", `/v1/rooms/${room.id}/ws`, { headers: { upgrade: "websocket" } });
    expect(res.status).toBe(101);
    const ws = res.webSocket!;
    ws.accept();
    const messages: Json[] = [];
    const arrived = new Promise<void>((resolve) => {
      ws.addEventListener("message", (m) => {
        messages.push(JSON.parse(m.data as string));
        if (messages.some((x) => x.t === "event")) resolve();
      });
    });
    await postEvent(room, room.owner, { seq: 0, hash: GENESIS });
    await arrived;
    expect(messages[0]).toMatchObject({ t: "hello", epoch: 1 });
    expect(messages.find((x) => x.t === "event")!.event.seq).toBe(1);
    ws.close();
  });
});

describe("rate limiting", () => {
  it("throttles a member beyond its byte budget and honours the operator setting", async () => {
    const room = await createRoom();
    expect((await operator("PATCH", `/v1/operator/rooms/${room.id}`, { rateLimitBps: 1024 })).status).toBe(200);
    let head = { seq: 0, hash: GENESIS };
    let limited: Response | null = null;
    for (let i = 0; i < 8 && !limited; i++) {
      const res = await postEvent(room, room.owner, head, { size: 200 * 1024 });
      if (res.status === 429) limited = res;
      else {
        expect(res.status).toBe(201);
        const event = (await body(res)).event;
        head = { seq: event.seq, hash: event.hash };
      }
    }
    expect(limited).not.toBeNull();
    expect(Number(limited!.headers.get("retry-after"))).toBeGreaterThan(0);
    expect(head.seq).toBeGreaterThanOrEqual(3);
    // The rejected event did not advance the chain.
    const row = await env.DB.prepare("SELECT head_seq FROM rooms WHERE id = ?").bind(room.id).first();
    expect(row).toEqual({ head_seq: head.seq });
  });

  it("charges failed requests, key/token/backup calls and downloads", async () => {
    const room = await createRoom();
    await operator("PATCH", `/v1/operator/rooms/${room.id}`, { rateLimitBps: 1024, backupEnabled: true, backupQuotaBytes: 4 * 1024 * 1024 });
    const reader = await addMember(room, "lecteur");
    const admin = await addMember(room, "admin");
    // Two rejected (invalid) 512 KiB posts empty a fresh 1 MiB bucket.
    for (let i = 0; i < 2; i++) {
      const res = await call(admin, "POST", `/v1/rooms/${room.id}/events`, { raw: new Uint8Array(512 * 1024) });
      expect((await body(res)).error).toBe("bad_json");
    }
    for (const path of ["keys", "tokens", "backups", "state"]) {
      expect((await call(admin, "GET", `/v1/rooms/${room.id}/${path}`)).status).toBe(429);
    }
    // Downloads draw on the downloader's budget.
    const big = new Uint8Array(900 * 1024);
    const stub = env.ROOMS.get(env.ROOMS.idFromName(room.id));
    await runInDurableObject(stub, (_i, state) => {
      state.storage.sql.exec("INSERT OR REPLACE INTO backups VALUES ('big.bin', ?, 0, 'x')", big.length);
    });
    await env.BACKUPS.put(`rooms/${room.id}/big.bin`, big);
    const first = await call(reader, "GET", `/v1/rooms/${room.id}/backups/big.bin`);
    expect(first.status).toBe(200);
    await first.arrayBuffer();
    expect((await call(reader, "GET", `/v1/rooms/${room.id}/backups/big.bin`)).status).toBe(429);
  });

  it("refuses oversized events", async () => {
    const room = await createRoom();
    const res = await postEvent(room, room.owner, { seq: 0, hash: GENESIS }, { size: 300 * 1024 });
    expect(res.status).toBe(413);
  });
});

describe("premium backups", () => {
  it("are disabled by default and enabled per group by the operator", async () => {
    const room = await createRoom();
    const path = `/v1/rooms/${room.id}/backups/snap-1.bin`;
    const data = crypto.getRandomValues(new Uint8Array(4096));
    const off = await call(room.owner, "PUT", path, { raw: data, headers: { "content-type": "application/octet-stream" } });
    expect((await body(off)).error).toBe("backup_disabled");

    await operator("PATCH", `/v1/operator/rooms/${room.id}`, { backupEnabled: true, backupQuotaBytes: 6000 });
    expect((await call(room.owner, "PUT", path, { raw: data })).status).toBe(201);
    const over = await call(room.owner, "PUT", `/v1/rooms/${room.id}/backups/snap-2.bin`, { raw: data });
    expect((await body(over)).error).toBe("quota_exceeded");
    const paie = await addMember(room, "paie");
    expect((await call(paie, "PUT", path, { raw: data })).status).toBe(403);
    const siteAdmin = await addMember(room, "admin", "SITE-02");
    expect((await call(siteAdmin, "DELETE", path)).status).toBe(403);
    expect((await call(siteAdmin, "PUT", path, { raw: data })).status).toBe(403);
    const list = await body(await call(paie, "GET", `/v1/rooms/${room.id}/backups`));
    expect(list.backups).toHaveLength(1);
    const download = await call(paie, "GET", path);
    expect(new Uint8Array(await download.arrayBuffer())).toEqual(data);
    const row = await env.DB.prepare("SELECT backup_used_bytes FROM rooms WHERE id = ?").bind(room.id).first();
    expect(row).toEqual({ backup_used_bytes: 4096 });
  });
});

describe("operator", () => {
  it("requires the operator token", async () => {
    await expectDenied(await operator("GET", "/v1/operator/stats", undefined, ""), 401, "unauthorized");
    await expectDenied(await operator("GET", "/v1/operator/stats", undefined, "wrong-token-wrong-token-wrong-token"), 401, "unauthorized");
    await expectDenied(await exports.default.fetch("https://relay.test/v1/operator/rooms"), 401, "unauthorized");
    expect((await operator("GET", "/v1/operator/stats")).status).toBe(200);
  });

  it("validates settings patches", async () => {
    const room = await createRoom();
    expect((await operator("PATCH", `/v1/operator/rooms/${room.id}`, { rateLimitBps: 5 })).status).toBe(400);
    expect((await operator("PATCH", `/v1/operator/rooms/${room.id}`, { backupEnabled: "yes" })).status).toBe(400);
    expect((await operator("PATCH", `/v1/operator/rooms/${room.id}`, { epoch: 9 })).status).toBe(400);
    expect((await operator("PATCH", `/v1/operator/rooms/${"0".repeat(32)}`, { suspended: true })).status).toBe(404);
  });

  it("counts rooms, sub-sites, events and bytes", async () => {
    const before = await body(await operator("GET", "/v1/operator/stats"));
    const room = await createRoom();
    await addMember(room, "paie");
    await addMember(room, "admin");
    const token = await createToken(room, room.owner);
    await join(room, token);
    await postEvent(room, room.owner, { seq: 0, hash: GENESIS }, { size: 1000 });
    const after = await body(await operator("GET", "/v1/operator/stats"));
    expect(after.rooms - before.rooms).toBe(1);
    expect(after.members.subSites - before.members.subSites).toBe(2);
    expect(after.members.pending - before.members.pending).toBe(1);
    expect(after.events - before.events).toBe(1);
    expect(after.bytes - before.bytes).toBe(1000);
    const detail = await body(await operator("GET", `/v1/operator/rooms/${room.id}`));
    expect(detail.room).toMatchObject({ activeMembers: 3, pendingMembers: 1, eventCount: 1, backupEnabled: false });
    expect(detail.members).toHaveLength(4);
    const list = await body(await operator("GET", "/v1/operator/rooms"));
    expect(list.rooms.some((r: Json) => r.id === room.id)).toBe(true);
  });

  it("suspends a room", async () => {
    const room = await createRoom();
    await operator("PATCH", `/v1/operator/rooms/${room.id}`, { suspended: true });
    expect((await body(await postEvent(room, room.owner, { seq: 0, hash: GENESIS }))).error).toBe("suspended");
  });

  it("serves the operator page with a strict CSP", async () => {
    if (RUST) await expectDenied(await exports.default.fetch("https://relay.test/operator"), 200); // V3.6: token required
    const res = await exports.default.fetch("https://relay.test/operator", RUST ? { headers: { authorization: `Bearer ${OPERATOR}` } } : {});
    expect(res.status).toBe(200);
    expect(res.headers.get("content-security-policy")).toContain("default-src 'none'");
    await res.text();
  });
});
