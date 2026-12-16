import { runInDurableObject } from "cloudflare:test";
import { env } from "cloudflare:workers";
import { afterEach, describe, expect, it } from "vitest";
import {
  b64, canonicalClaim2, canonicalEvent, canonicalEvent2, canonicalWrapSig2, roomIdOf, sha256Hex,
} from "../src/crypto";
import {
  GENESIS, RUST, TestMember, call, createRoom, createToken, expectDenied, fetchKeyBackup, join, operator, postEvent, revoke, type Head, type TestRoom,
} from "./helpers";

type Json = Record<string, any>;
const body = async (res: Response) => (await res.json()) as Json;

function random(n: number): Uint8Array {
  return crypto.getRandomValues(new Uint8Array(n));
}

async function wrap2(wrapper: TestMember, recipient: TestMember, room: string, epoch: number, domain: string) {
  const wrap = random(1181);
  const sig = await wrapper.sign(canonicalWrapSig2(room, epoch, domain, recipient.kid, await sha256Hex(wrap)));
  return { epoch, domain, kid: recipient.kid, wrap: b64(wrap), sig };
}

async function registerBody2(owner: TestMember, salt: Uint8Array, room: string, domains = ["*"]) {
  const iat = Date.now();
  const claimSig = await owner.sign(canonicalClaim2(room, owner.kid, "owner", "*", await owner.keysHash(), owner.kid, iat, "main"));
  const wraps = [];
  for (const domain of domains) {
    const { domain: d, wrap, sig } = await wrap2(owner, owner, room, 1, domain);
    wraps.push({ domain: d, wrap, sig });
  }
  return { protocol: 2, kind: "main", salt: b64(salt), label: "Société v2", member: owner.keys("Siège"), claim: { iat, sig: claimSig }, wraps };
}

async function createRoom2(): Promise<TestRoom> {
  const owner = await TestMember.create();
  const salt = random(16);
  const id = await roomIdOf(owner.sigPub, salt);
  const res = await call(owner, "POST", `/v1/rooms/${id}/register`, { body: await registerBody2(owner, salt, id) });
  if (res.status !== 201) throw new Error(`register v2 failed: ${res.status} ${await res.text()}`);
  return { id, owner, epoch: 1 };
}

function token2(room: TestRoom, issuer: TestMember, extra: Record<string, unknown> = {}) {
  return createToken(room, issuer, { kind: "clone", ...extra });
}

async function admit2(
  room: TestRoom, admitter: TestMember, joiner: TestMember,
  opts: { role?: string; sites?: string; kind?: string; domains?: string[]; iat?: number } = {},
) {
  const { role = "paie", sites = "*", kind = "clone", domains = ["*"] } = opts;
  const iat = opts.iat ?? Date.now();
  const claimSig = await admitter.sign(canonicalClaim2(room.id, joiner.kid, role, sites, await joiner.keysHash(), admitter.kid, iat, kind));
  const wraps = [];
  for (let epoch = 1; epoch <= room.epoch; epoch++) {
    for (const domain of domains) {
      const { kid: _kid, ...w } = await wrap2(admitter, joiner, room.id, epoch, domain);
      wraps.push(w);
    }
  }
  return call(admitter, "POST", `/v1/rooms/${room.id}/members/${joiner.kid}/admit`, { body: { role, sites, kind, iat, claimSig, wraps } });
}

async function addMember2(room: TestRoom, opts: { role?: string; sites?: string; kind?: string; issuer?: TestMember } = {}) {
  const { role = "paie", sites = "*", kind = "clone" } = opts;
  const by = opts.issuer ?? room.owner;
  const token = await token2(room, by, { role, sites, kind });
  if (token.res.status !== 201) throw new Error(`token: ${await token.res.text()}`);
  const { res, joiner } = await join(room, token);
  if (res.status !== 202) throw new Error(`join: ${await res.text()}`);
  const ok = await admit2(room, by, joiner, { role, sites, kind, domains: domainsFor(sites) });
  return { res: ok, member: joiner };
}

function domainsFor(sites: string): string[] {
  return sites === "*" ? ["*"] : ["*", ...sites.split(",")];
}

async function member2(room: TestRoom, opts: Parameters<typeof addMember2>[1] = {}) {
  const { res, member } = await addMember2(room, opts);
  if (res.status !== 200) throw new Error(`admit: ${await res.text()}`);
  return member;
}

async function postEvent2(room: TestRoom, author: TestMember, head: Head, opts: { domain?: string; scope?: string; v1Sig?: boolean } = {}) {
  const domain = opts.domain ?? "*";
  const scope = opts.scope ?? "payroll";
  const ts = Date.now();
  const ct = random(64);
  const hash = await sha256Hex(ct);
  const canonical = opts.v1Sig
    ? canonicalEvent(room.id, head.seq + 1, head.hash, author.kid, ts, room.epoch, scope, hash)
    : canonicalEvent2(room.id, head.seq + 1, head.hash, author.kid, ts, room.epoch, scope, domain, hash);
  const event = { seq: head.seq + 1, prev: head.hash, ts, epoch: room.epoch, scope, domain, ct: b64(ct), sig: await author.sign(canonical) };
  return call(author, "POST", `/v1/rooms/${room.id}/events`, { body: event });
}

async function regrant(room: TestRoom, by: TestMember, target: TestMember, opts: { role?: string; sites: string; kind?: string; iat?: number }) {
  const { role = "paie", sites, kind = "clone" } = opts;
  const iat = opts.iat ?? Date.now();
  const claimSig = await by.sign(canonicalClaim2(room.id, target.kid, role, sites, await target.keysHash(), by.kid, iat, kind));
  return call(by, "POST", `/v1/rooms/${room.id}/members/${target.kid}/regrant`, { body: { role, sites, kind, iat, claimSig } });
}

const state = async (room: TestRoom, who: TestMember = room.owner) => body(await call(who, "GET", `/v1/rooms/${room.id}/state`));

describe("v2 canonical strings (PROTOCOL.md V2.1, V2.3, V2.4)", () => {
  it("match the spec field order", () => {
    expect(canonicalClaim2("R", "K", "paie", "A,B", "H", "I", 7, "clone")).toBe("PAIE-CLAIM-v2\nR\nK\npaie\nA,B\nH\nI\n7\nclone");
    expect(canonicalEvent2("R", 3, "P", "K", 9, 2, "payroll", "SITE-02", "C")).toBe("PAIE-EVENT-v2\nR\n3\nP\nK\n9\n2\npayroll\nSITE-02\nC");
    expect(canonicalWrapSig2("R", 2, "*", "K", "W")).toBe("PAIE-WRAPSIG-v2\nR\n2\n*\nK\nW");
  });
});

describe("v2 registration and protocol separation", () => {
  it("registers a v2 room with kind, limits, usage and domain wraps", async () => {
    const room = await createRoom2();
    const s = await state(room);
    expect(s.protocol).toBe(2);
    expect(s.limits).toEqual({ maxClonesPerSite: 5, maxBranchSites: 3, maxUsersPerInstallation: 10 });
    expect(s.usage).toEqual({ clones: { "*": 1 }, branchSites: 0 });
    expect(s.me).toMatchObject({ role: "owner", kind: "main" });
    expect(s.members[0].kind).toBe("main");
    const keys = await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/keys`));
    expect(keys.wraps).toHaveLength(1);
    expect(keys.wraps[0]).toMatchObject({ epoch: 1, domain: "*", by: room.owner.kid });
    const row = await env.DB.prepare("SELECT protocol, max_clones_per_site AS c FROM rooms WHERE id = ?").bind(room.id).first();
    expect(row).toEqual({ protocol: 2, c: 5 });
    const m = await env.DB.prepare("SELECT kind FROM members WHERE room_id = ?").bind(room.id).first();
    expect(m).toEqual({ kind: "main" });
  });

  it("refuses malformed v2 registrations", async () => {
    const owner = await TestMember.create();
    const salt = random(16);
    const id = await roomIdOf(owner.sigPub, salt);
    const good = await registerBody2(owner, salt, id);
    const withV1Wrap = { ...good, wrap: { wrap: good.wraps[0]!.wrap, sig: good.wraps[0]!.sig } };
    expect((await body(await call(owner, "POST", `/v1/rooms/${id}/register`, { body: withV1Wrap }))).error).toBe("protocol_mismatch");
    expect((await body(await call(owner, "POST", `/v1/rooms/${id}/register`, { body: { ...good, kind: "clone" } }))).error).toBe("protocol_mismatch");
    const noCommon = await registerBody2(owner, salt, id, ["SITE-01"]);
    expect((await call(owner, "POST", `/v1/rooms/${id}/register`, { body: noCommon })).status).toBe(400);
    expect((await call(owner, "POST", `/v1/rooms/${id}/register`, { body: { ...good, protocol: 3 } })).status).toBe(400);
    expect((await call(owner, "POST", `/v1/rooms/${id}/register`, { body: await registerBody2(owner, salt, id, ["*", "SITE-01"]) })).status).toBe(201);
  });

  it("keeps v1 rooms on v1 forms and v2 rooms on v2 forms", async () => {
    const v1 = await createRoom();
    const s1 = await state(v1);
    expect(s1.protocol).toBe(1);
    expect(s1.limits).toBeUndefined();
    expect(s1.members[0].kind).toBeUndefined();
    expect((await body((await createToken(v1, v1.owner, { kind: "clone" })).res)).error).toBe("protocol_mismatch");
    const ev = await postEvent2(v1, v1.owner, { seq: 0, hash: GENESIS });
    expect((await body(ev)).error).toBe("protocol_mismatch");
    expect((await body(await regrant(v1, v1.owner, v1.owner, { sites: "*" }))).error).toBe("protocol_mismatch");
    expect((await body(await call(v1.owner, "POST", `/v1/rooms/${v1.id}/wraps`, { body: { wraps: [] } }))).error).toBe("protocol_mismatch");
    expect((await body(await call(v1.owner, "PUT", `/v1/rooms/${v1.id}/keybackup`, { body: {} }))).error).toBe("protocol_mismatch");
    const ok = await postEvent(v1, v1.owner, { seq: 0, hash: GENESIS });
    expect(ok.status).toBe(201);
    expect((await body(ok)).event.domain).toBeUndefined();

    const v2 = await createRoom2();
    expect((await body((await createToken(v2, v2.owner)).res)).error).toBe("protocol_mismatch");
    expect((await body(await postEvent(v2, v2.owner, { seq: 0, hash: GENESIS }))).error).toBe("protocol_mismatch");
    const token = await token2(v2, v2.owner);
    const { joiner } = await join(v2, token);
    const v1Admit = await call(v2.owner, "POST", `/v1/rooms/${v2.id}/members/${joiner.kid}/admit`, {
      body: { role: "paie", sites: "*", iat: Date.now(), claimSig: b64(random(64)), wraps: [{ epoch: 1, wrap: b64(random(1181)), sig: b64(random(64)) }] },
    });
    expect((await body(v1Admit)).error).toBe("protocol_mismatch");
    const rekey = await call(v2.owner, "POST", `/v1/rooms/${v2.id}/keys`, {
      body: { epoch: 2, wraps: [{ kid: v2.owner.kid, wrap: b64(random(1181)), sig: b64(random(64)) }] },
    });
    expect((await body(rekey)).error).toBe("protocol_mismatch");
  });
});

describe("v2 kinds and limits", () => {
  it("issues branch tokens from the owner only, with explicit non-main sites", async () => {
    const room = await createRoom2();
    const admin = await member2(room, { role: "admin", sites: "*" });
    expect((await token2(room, room.owner, { role: "admin", sites: "SITE-02", kind: "branch" })).res.status).toBe(201);
    expect((await token2(room, room.owner, { role: "admin", sites: "*", kind: "branch" })).res.status).toBe(400);
    expect((await token2(room, room.owner, { role: "admin", sites: "SITE-01,SITE-02", kind: "branch" })).res.status).toBe(400);
    expect((await body((await token2(room, admin, { role: "paie", sites: "SITE-02", kind: "branch" })).res)).error).toBe("owner_only_branch");
    expect((await token2(room, admin, { role: "paie", sites: "SITE-02", kind: "clone" })).res.status).toBe(201);
    expect((await token2(room, room.owner, { kind: "main" })).res.status).toBe(400);
    const list = await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/tokens`));
    expect(list.tokens.map((t: Json) => t.kind).sort()).toEqual(["branch", "clone", "clone"]); // incl. the admin's own invitation
  });

  it("admits with the token's kind and refuses the 6th installation of a site set", async () => {
    const room = await createRoom2();
    const token = await token2(room, room.owner, { role: "paie", sites: "*", kind: "clone" });
    const { joiner } = await join(room, token);
    expect((await body(await admit2(room, room.owner, joiner, { kind: "branch" }))).error).toBe("grant_mismatch");
    expect((await admit2(room, room.owner, joiner, { domains: ["SITE-02"] })).status).toBe(400); // no "*" wrap
    expect((await admit2(room, room.owner, joiner)).status).toBe(200);
    for (let i = 0; i < 3; i++) await member2(room);
    const s = await state(room);
    expect(s.usage.clones["*"]).toBe(5); // owner + 4 clones
    const sixth = await addMember2(room);
    expect(sixth.res.status).toBe(409);
    const err = await body(sixth.res);
    expect(err.error).toBe("limit_clones");
    expect(err.message).toMatch(/site principal/);
    // Other site sets have their own count.
    await member2(room, { sites: "SITE-02" });
    expect((await state(room)).usage.clones).toEqual({ "*": 5, "SITE-02": 1 });
    expect((await state(room)).members.find((m: Json) => m.kid === joiner.kid).kind).toBe("clone");
  });

  it("refuses a 4th branch site and lets only the owner admit a branch", async () => {
    const room = await createRoom2();
    const admin = await member2(room, { role: "admin", sites: "*" });
    await member2(room, { role: "admin", sites: "B1", kind: "branch" });
    await member2(room, { role: "admin", sites: "B2,B3", kind: "branch" });
    await member2(room, { role: "paie", sites: "B1", kind: "clone" }); // a branch clone adds no site
    expect((await state(room)).usage).toMatchObject({ branchSites: 3, clones: { B1: 2, "B2,B3": 1 } });
    const fourth = await addMember2(room, { role: "admin", sites: "B4", kind: "branch" });
    expect((await body(fourth.res)).error).toBe("limit_branches");
    // A branch on already counted sites is fine.
    expect((await addMember2(room, { role: "lecteur", sites: "B2", kind: "branch" })).res.status).toBe(200);
    // Admission of a pending branch by an admin is refused.
    const token = await token2(room, room.owner, { role: "paie", sites: "B1", kind: "branch" });
    const { joiner } = await join(room, token);
    expect((await body(await admit2(room, admin, joiner, { sites: "B1", kind: "branch", domains: ["*", "B1"] }))).error).toBe("owner_only_branch");
  });
});

describe("v2 domain wraps", () => {
  it("adds wraps for existing epochs to members whose claim covers the domain", async () => {
    const room = await createRoom2();
    const site2 = await member2(room, { sites: "SITE-02" });
    const site3 = await member2(room, { sites: "SITE-03" });
    const siteAdmin = await member2(room, { role: "admin", sites: "SITE-02" });
    const allAdmin = await member2(room, { role: "admin", sites: "*" });
    const post = (by: TestMember, wraps: unknown[]) => call(by, "POST", `/v1/rooms/${room.id}/wraps`, { body: { wraps } });
    // site2 got its SITE-02 wrap at admission: another one is refused (first wins).
    expect((await body(await post(room.owner, [await wrap2(room.owner, site2, room.id, 1, "SITE-02")]))).error).toBe("wrap_exists");
    expect((await body(await post(room.owner, [await wrap2(room.owner, site3, room.id, 1, "SITE-02")]))).error).toBe("domain_not_covered");
    expect((await post(allAdmin, [await wrap2(allAdmin, room.owner, room.id, 1, "SITE-09")])).status).toBe(200);
    // site3 already holds its "*" wrap from admission: a different one is refused (first wins).
    expect((await body(await post(allAdmin, [await wrap2(allAdmin, site3, room.id, 1, "*")]))).error).toBe("wrap_exists");
    expect((await post(siteAdmin, [await wrap2(siteAdmin, site2, room.id, 1, "SITE-02")])).status).toBe(403);
    expect((await body(await post(room.owner, [await wrap2(room.owner, site2, room.id, 2, "SITE-02")]))).error).toBe("epoch_conflict");
    const forged = await wrap2(room.owner, site2, room.id, 1, "SITE-02");
    expect((await post(room.owner, [{ ...forged, domain: "*" }])).status).toBe(400); // signature binds the domain
    expect((await body(await post(room.owner, [{ epoch: 1, kid: site2.kid, wrap: forged.wrap, sig: forged.sig }]))).error).toBe("protocol_mismatch");
    const keys = await body(await call(site2, "GET", `/v1/rooms/${room.id}/keys`));
    expect(keys.wraps.map((w: Json) => `${w.epoch}/${w.domain}`)).toEqual(["1/*", "1/SITE-02"]);
    expect(keys.wraps.find((w: Json) => w.domain === "SITE-02").by).toBe(room.owner.kid);
  });

  it("rotates every domain of every active member", async () => {
    const room = await createRoom2();
    const site2 = await member2(room, { sites: "SITE-02" });
    const gone = await member2(room, { sites: "SITE-03" });
    const siteAdmin = await member2(room, { role: "admin", sites: "SITE-02" });
    await revoke(room, room.owner, gone.kid);
    const wraps = [];
    for (const [m, domains] of [[room.owner, ["*", "SITE-02"]], [site2, ["*", "SITE-02"]], [siteAdmin, ["*", "SITE-02"]]] as const) {
      for (const d of domains) {
        const { epoch: _e, ...w } = await wrap2(room.owner, m, room.id, 2, d);
        wraps.push(w);
      }
    }
    const rekey = (by: TestMember, list: unknown[]) => call(by, "POST", `/v1/rooms/${room.id}/keys`, { body: { epoch: 2, wraps: list } });
    expect((await body(await rekey(room.owner, wraps.slice(0, -1)))).error).toBe("members_changed");
    expect((await rekey(siteAdmin, wraps)).status).toBe(403); // not all-sites
    expect((await rekey(room.owner, wraps)).status).toBe(200);
    room.epoch = 2;
    expect((await postEvent2(room, site2, { seq: 0, hash: GENESIS }, { domain: "SITE-02" })).status).toBe(201);
  });
});

describe("v2 events", () => {
  it("checks that the author's claim covers the domain and signs it", async () => {
    const room = await createRoom2();
    const site2 = await member2(room, { sites: "SITE-02" });
    let head: Head = { seq: 0, hash: GENESIS };
    const first = await postEvent2(room, site2, head, { domain: "SITE-02" });
    expect(first.status).toBe(201);
    const event = (await body(first)).event;
    expect(event.domain).toBe("SITE-02");
    head = { seq: 1, hash: event.hash };
    expect((await body(await postEvent2(room, site2, head, { domain: "SITE-03" }))).error).toBe("forbidden_domain");
    expect((await body(await postEvent2(room, site2, head, { domain: "SITE-02", v1Sig: true }))).error).toBe("bad_signature");
    expect((await postEvent2(room, site2, head, { domain: "bad domain" })).status).toBe(400);
    const second = await postEvent2(room, site2, head, { domain: "*" });
    expect(second.status).toBe(201);
    head = { seq: 2, hash: (await body(second)).event.hash };
    expect((await postEvent2(room, room.owner, head, { domain: "SITE-07" })).status).toBe(201);
    const page = await body(await call(site2, "GET", `/v1/rooms/${room.id}/events`, { query: "after=0" }));
    expect(page.events.map((e: Json) => e.domain)).toEqual(["SITE-02", "*", "SITE-07"]);
  });
});

describe("v2 regrant", () => {
  it("replaces an active member's claim within the grant rules and limits", async () => {
    const room = await createRoom2();
    const clerk = await member2(room, { sites: "SITE-02" });
    const siteAdmin = await member2(room, { role: "admin", sites: "SITE-02" });
    expect((await regrant(room, room.owner, clerk, { sites: "SITE-02,SITE-03" })).status).toBe(200);
    const s = await state(room);
    expect(s.members.find((m: Json) => m.kid === clerk.kid)).toMatchObject({ sites: "SITE-02,SITE-03", kind: "clone", issuer: room.owner.kid });
    const d1 = await env.DB.prepare("SELECT sites, kind FROM members WHERE room_id = ? AND kid = ?").bind(room.id, clerk.kid).first();
    expect(d1).toEqual({ sites: "SITE-02,SITE-03", kind: "clone" });
    // The issuer then wraps the new domain for the existing epoch.
    const w = await wrap2(room.owner, clerk, room.id, 1, "SITE-03");
    expect((await call(room.owner, "POST", `/v1/rooms/${room.id}/wraps`, { body: { wraps: [w] } })).status).toBe(200);
    // A site admin cannot grant outside its sites, nor a branch, nor manage an admin.
    expect((await body(await regrant(room, siteAdmin, clerk, { sites: "SITE-02" }))).error).toBe("forbidden");
    const local = await member2(room, { sites: "SITE-02", issuer: siteAdmin });
    expect((await body(await regrant(room, siteAdmin, local, { sites: "*" }))).error).toBe("forbidden_grant");
    expect((await body(await regrant(room, siteAdmin, local, { sites: "SITE-02", kind: "branch" }))).error).toBe("owner_only_branch");
    expect((await regrant(room, siteAdmin, local, { role: "lecteur", sites: "SITE-02" })).status).toBe(200);
    expect((await body(await regrant(room, room.owner, room.owner, { sites: "*" }))).error).toBe("forbidden");
    // Stale claims are refused.
    expect((await body(await regrant(room, room.owner, clerk, { sites: "SITE-02", iat: 1 }))).error).toBe("stale_claim");
    // Branch upgrades count against the branch limit.
    expect((await regrant(room, room.owner, clerk, { role: "admin", sites: "B1,B2,B3", kind: "branch" })).status).toBe(200);
    expect((await state(room)).usage.branchSites).toBe(3);
    expect((await body(await regrant(room, room.owner, clerk, { role: "admin", sites: "B1,B2,B3,B4", kind: "branch" }))).error).toBe("limit_branches");
    expect((await regrant(room, room.owner, clerk, { role: "admin", sites: "B1,B2", kind: "branch" })).status).toBe(200);
  });

  it("refuses a regrant that would orphan claims the member issued", async () => {
    const room = await createRoom2();
    const admin = await member2(room, { role: "admin", sites: "*" });
    await member2(room, { sites: "SITE-03", issuer: admin });
    expect((await body(await regrant(room, room.owner, admin, { role: "admin", sites: "SITE-02" }))).error).toBe("dependent_claims");
    expect((await regrant(room, room.owner, admin, { role: "admin", sites: "SITE-02,SITE-03" })).status).toBe(200);
  });

  it("counts the clone limit on regrant", async () => {
    const room = await createRoom2();
    await operator("PATCH", `/v1/operator/rooms/${room.id}`, { maxClonesPerSite: 2 });
    await member2(room, { sites: "SITE-02" });
    await member2(room, { sites: "SITE-02" });
    const other = await member2(room, { sites: "SITE-03" });
    expect((await body(await regrant(room, room.owner, other, { sites: "SITE-02" }))).error).toBe("limit_clones");
    expect((await regrant(room, room.owner, other, { role: "lecteur", sites: "SITE-03" })).status).toBe(200); // same set: no new count
  });
});

describe("v2 owner key backup", () => {
  const blob = () => ({ v: 1, kdf: "argon2id", t: 3, m: 65536, p: 4, salt: b64(random(16)), nonce: b64(random(12)), ct: b64(random(400)) });

  it("stores, serves and deletes the owner's sealed identity", async () => {
    const room = await createRoom2();
    const clerk = await member2(room);
    const path = `/v1/rooms/${room.id}/keybackup`;
    const value = blob();
    expect((await call(clerk, "PUT", path, { body: value })).status).toBe(403);
    expect((await call(room.owner, "PUT", path, { body: { ...value, v: 2 } })).status).toBe(400);
    expect((await call(room.owner, "PUT", path, { body: { ...value, extra: 1 } })).status).toBe(400);
    expect((await call(room.owner, "PUT", path, { body: { ...value, nonce: b64(random(16)) } })).status).toBe(400);
    expect((await call(room.owner, "PUT", path, { body: { ...value, ct: b64(random(13_000)) } })).status).toBe(413);
    expect((await call(room.owner, "PUT", path, { body: value })).status).toBe(200);
    const res = await fetchKeyBackup(room.id, "10.9.0.1");
    expect(res.status).toBe(200);
    expect(await body(res)).toEqual(value);
    if (RUST) await expectDenied(await fetchKeyBackup(room.id, "10.9.0.2", { tamper: true }), 200); // V3.6: signed by a throwaway key
    expect((await call(room.owner, "DELETE", path)).status).toBe(200);
    await expectDenied(await fetchKeyBackup(room.id, "10.9.0.1"), 404, "not_found");
    await expectDenied(await fetchKeyBackup("not-a-room", "10.9.0.1"), 400, "bad_room");
  });

  it("throttles reads per IP and per room", async () => {
    if (RUST) {
      // V3.6: a throttled read is the same silent 404 as a missing backup, so throttling shows on a room that has one.
      const room = await createRoom2();
      expect((await call(room.owner, "PUT", `/v1/rooms/${room.id}/keybackup`, { body: blob() })).status).toBe(200);
      for (let i = 0; i < 5; i++) await expectDenied(await fetchKeyBackup("a".repeat(32), "10.8.0.1"), 404);
      await expectDenied(await fetchKeyBackup(room.id, "10.8.0.1"), 429); // IP limit reached
      expect((await fetchKeyBackup(room.id, "10.8.0.2")).status).toBe(200);
      for (let i = 1; i < 20; i++) expect((await fetchKeyBackup(room.id, `10.7.0.${i}`)).status).toBe(200);
      await expectDenied(await fetchKeyBackup(room.id, "10.7.1.1"), 429); // 21st read of the room today
      return;
    }
    const room = await createRoom2();
    const get = (ip: string, id = room.id) => call(null, "GET", `/v1/keybackup/${id}`, { ip });
    for (let i = 0; i < 5; i++) expect((await get("10.8.0.1", "a".repeat(32))).status).toBe(404);
    const limited = await get("10.8.0.1");
    expect(limited.status).toBe(429);
    expect((await body(limited)).error).toBe("ip_rate_limited");
    for (let i = 0; i < 20; i++) expect((await get(`10.7.0.${i}`)).status).toBe(404);
    const roomLimited = await get("10.7.1.1");
    expect(roomLimited.status).toBe(429);
    expect((await body(roomLimited)).error).toBe("room_rate_limited");
    expect(roomLimited.headers.get("retry-after")).toBeTruthy();
  });
});

describe("v2 operator limits", () => {
  afterEach(async () => {
    await operator("PATCH", "/v1/operator/settings", { default_max_clones_per_site: 5, default_max_branch_sites: 3, default_max_users_per_installation: 10 });
  });

  it("edits per-room limits and the defaults of new rooms", async () => {
    const room = await createRoom2();
    expect((await operator("PATCH", `/v1/operator/rooms/${room.id}`, { maxClonesPerSite: 0 })).status).toBe(400);
    expect((await operator("PATCH", `/v1/operator/rooms/${room.id}`, { maxBranchSites: "3" })).status).toBe(400);
    const patched = await operator("PATCH", `/v1/operator/rooms/${room.id}`, { maxClonesPerSite: 7, maxBranchSites: 1, maxUsersPerInstallation: 25 });
    expect(patched.status).toBe(200);
    expect((await body(patched)).limits).toEqual({ maxClonesPerSite: 7, maxBranchSites: 1, maxUsersPerInstallation: 25 });
    expect((await state(room)).limits).toEqual({ maxClonesPerSite: 7, maxBranchSites: 1, maxUsersPerInstallation: 25 });
    const detail = await body(await operator("GET", `/v1/operator/rooms/${room.id}`));
    expect(detail.room).toMatchObject({ protocol: 2, maxClonesPerSite: 7, maxBranchSites: 1, maxUsersPerInstallation: 25 });
    expect(detail.members[0].kind).toBe("main");

    const settings = await body(await operator("GET", "/v1/operator/settings"));
    expect(settings.settings).toMatchObject({ default_max_clones_per_site: 5, default_max_branch_sites: 3, default_max_users_per_installation: 10 });
    expect((await operator("PATCH", "/v1/operator/settings", { default_max_clones_per_site: 0 })).status).toBe(400);
    await operator("PATCH", "/v1/operator/settings", { default_max_clones_per_site: 2, default_max_branch_sites: 0 });
    const fresh = await createRoom2();
    expect((await state(fresh)).limits).toMatchObject({ maxClonesPerSite: 2, maxBranchSites: 0 });
    await member2(fresh);
    expect((await body((await addMember2(fresh)).res)).error).toBe("limit_clones");
    expect((await body((await addMember2(fresh, { role: "admin", sites: "B1", kind: "branch" })).res)).error).toBe("limit_branches");
  });
});

/**
 * The room schema as the first (v1) relay created it: rooms stored before v2 have exactly these tables and columns.
 * Black-box on purpose (both builds): the object is aborted so the next request constructs it again, which is the
 * path a deployed room takes after an upgrade of the Worker.
 */
const LEGACY_SCHEMA = `
CREATE TABLE room (
  id TEXT PRIMARY KEY, salt TEXT NOT NULL, owner_kid TEXT NOT NULL, label TEXT NOT NULL,
  created_at INTEGER NOT NULL, epoch INTEGER NOT NULL, head_seq INTEGER NOT NULL, head_hash TEXT NOT NULL,
  rate_limit_bps INTEGER NOT NULL, token_max_uses INTEGER NOT NULL, backup_enabled INTEGER NOT NULL,
  backup_quota_bytes INTEGER NOT NULL, backup_used_bytes INTEGER NOT NULL, suspended INTEGER NOT NULL);
CREATE TABLE members (
  kid TEXT PRIMARY KEY, label TEXT NOT NULL, role TEXT NOT NULL, sites TEXT NOT NULL, status TEXT NOT NULL,
  sig_pub TEXT NOT NULL, x_pub TEXT NOT NULL, kem_pub TEXT NOT NULL, issuer TEXT NOT NULL DEFAULT '',
  iat INTEGER NOT NULL DEFAULT 0, claim_sig TEXT NOT NULL DEFAULT '', token_id TEXT NOT NULL DEFAULT '',
  join_mac TEXT NOT NULL DEFAULT '', joined_at INTEGER NOT NULL, last_seen_at INTEGER NOT NULL DEFAULT 0,
  revoked_by TEXT NOT NULL DEFAULT '', revoke_after INTEGER NOT NULL DEFAULT 0, revoke_ts INTEGER NOT NULL DEFAULT 0,
  revoke_sig TEXT NOT NULL DEFAULT '');
CREATE TABLE tokens (
  id TEXT PRIMARY KEY, secret_hash TEXT NOT NULL, role TEXT NOT NULL, sites TEXT NOT NULL,
  max_uses INTEGER NOT NULL, uses INTEGER NOT NULL DEFAULT 0, expires_at INTEGER NOT NULL,
  created_by TEXT NOT NULL, created_at INTEGER NOT NULL, revoked INTEGER NOT NULL DEFAULT 0,
  sealed TEXT NOT NULL, sealed_epoch INTEGER NOT NULL);
CREATE TABLE wraps (
  epoch INTEGER NOT NULL, kid TEXT NOT NULL, wrap TEXT NOT NULL, by TEXT NOT NULL, sig TEXT NOT NULL,
  PRIMARY KEY (epoch, kid));
CREATE TABLE events (
  seq INTEGER PRIMARY KEY, prev TEXT NOT NULL, author TEXT NOT NULL, ts INTEGER NOT NULL, epoch INTEGER NOT NULL,
  scope TEXT NOT NULL, ct TEXT NOT NULL, sig TEXT NOT NULL, hash TEXT NOT NULL, size INTEGER NOT NULL);
`;

describe("Durable Object schema upgrade", () => {
  it("upgrades a room stored before v2 and keeps serving it", async () => {
    const owner = await TestMember.create();
    const salt = random(16);
    const id = await roomIdOf(owner.sigPub, salt);
    // A stub of an aborted object stays broken: take a fresh one for each step.
    const stub = () => env.ROOMS.get(env.ROOMS.idFromName(id));
    await runInDurableObject(stub(), (_instance, state) => {
      const sql = state.storage.sql;
      for (const table of ["room", "members", "tokens", "wraps", "events", "wraps2", "signals"]) sql.exec(`DROP TABLE IF EXISTS ${table}`);
      sql.exec(LEGACY_SCHEMA);
      sql.exec("INSERT INTO room VALUES (?, ?, ?, 'Legacy', 1, 1, 0, ?, 102400, 3, 0, 0, 0, 0)", id, b64(salt), owner.kid, GENESIS);
      sql.exec(
        "INSERT INTO members (kid, label, role, sites, status, sig_pub, x_pub, kem_pub, issuer, joined_at) VALUES (?, 'Siège', 'owner', '*', 'active', ?, ?, ?, ?, 1)",
        owner.kid, b64(owner.sigPub), b64(owner.xPub), b64(owner.kemPub), owner.kid,
      );
    });
    // Restart the object: its constructor upgrades the stored schema (twice: the upgrade is idempotent).
    for (let i = 0; i < 2; i++) {
      await expect(runInDurableObject(stub(), (_instance, state) => state.abort("upgrade test"))).rejects.toThrow();
      const state = await call(owner, "GET", `/v1/rooms/${id}/state`);
      expect(state.status).toBe(200);
      expect(await body(state)).toMatchObject({ room: id, protocol: 1, epoch: 1, head: { seq: 0, hash: GENESIS }, me: { kid: owner.kid, role: "owner" } });
    }
    const room = { id, owner, epoch: 1 };
    const appended = await postEvent(room, owner, { seq: 0, hash: GENESIS });
    expect(appended.status).toBe(201);
    await runInDurableObject(stub(), (_instance, state) => {
      const sql = state.storage.sql;
      const row = sql.exec("SELECT protocol, max_clones_per_site, max_branch_sites, max_users_per_installation FROM room").one();
      expect(row).toEqual({ protocol: 1, max_clones_per_site: 5, max_branch_sites: 3, max_users_per_installation: 10 });
      expect(sql.exec("SELECT domain FROM events").one()).toEqual({ domain: "" });
      expect(sql.exec("SELECT kind FROM members").one()).toEqual({ kind: "" });
      expect(sql.exec("SELECT count(*) AS n FROM wraps2").one()).toEqual({ n: 0 });
    });
  });
});

describe("v2 backup domain and first-wins wraps (V2.10)", () => {
  it("rolls an admission back when one of its wraps conflicts (transactional storage)", async () => {
    const room = await createRoom2();
    const token = await token2(room, room.owner);
    const { joiner } = await join(room, token);
    await runInDurableObject(env.ROOMS.get(env.ROOMS.idFromName(room.id)), (_i, state) => {
      state.storage.sql.exec("INSERT INTO wraps2 VALUES (1, '*', ?, 'other-wrap', 'x', 'y')", joiner.kid);
    });
    const res = await admit2(room, room.owner, joiner);
    expect(res.status).toBe(409);
    expect((await body(res)).error).toBe("wrap_exists");
    // The status update ran before the refused wrap in the same transaction: it must be undone.
    const state = await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/state`));
    expect(state.members.find((m: Json) => m.kid === joiner.kid)).toMatchObject({ status: "pending", issuer: "" });
  });

  it("gives @all to all-sites members only", async () => {
    const room = await createRoom2();
    const branch = await member2(room, { sites: "SITE-02", kind: "branch" });
    const clone = await member2(room, { sites: "*", kind: "clone" });
    const post = (wraps: unknown[]) => call(room.owner, "POST", `/v1/rooms/${room.id}/wraps`, { body: { wraps } });
    expect((await post([await wrap2(room.owner, clone, room.id, 1, "@all")])).status).toBe(200);
    expect((await body(await post([await wrap2(room.owner, branch, room.id, 1, "@all")]))).error).toBe("domain_not_covered");
  });

  it("keeps the first wrap of a domain and accepts an identical retry", async () => {
    const room = await createRoom2();
    const site2 = await member2(room, { sites: "*", kind: "clone" }); // admitted with "*" only
    const post = (wraps: unknown[]) => call(room.owner, "POST", `/v1/rooms/${room.id}/wraps`, { body: { wraps } });
    const first = await wrap2(room.owner, site2, room.id, 1, "SITE-02");
    expect((await post([first])).status).toBe(200);
    expect((await post([first])).status).toBe(200);
    const other = await wrap2(room.owner, site2, room.id, 1, "SITE-02");
    const refused = await post([other]);
    expect(refused.status).toBe(409);
    expect((await body(refused)).error).toBe("wrap_exists");
    const keys = await body(await call(site2, "GET", `/v1/rooms/${room.id}/keys`));
    expect(keys.wraps.find((w: Json) => w.domain === "SITE-02").wrap).toBe(first.wrap);
  });

  it("refuses full backups to branch sites", async () => {
    const room = await createRoom2();
    const branch = await member2(room, { sites: "SITE-02", kind: "branch" });
    const res = await call(branch, "GET", `/v1/rooms/${room.id}/backups`);
    expect(res.status).toBe(403);
    expect((await body(res)).error).toBe("forbidden_backups");
  });
});
