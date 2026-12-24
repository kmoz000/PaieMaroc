// V3.11 join by device ID (Rust relay only): device claims (pinned keys, re-confirmation), admin lookup and
// nearby list, authorisation with claim2 + wraps + sealed invite, auto-admitted join, revocation, D1 mirror.
import { runDurableObjectAlarm } from "cloudflare:test";
import { env } from "cloudflare:workers";
import { describe, expect, it } from "vitest";
import { b64, canonicalClaim2, canonicalWrapSig2, roomIdOf, sha256Hex } from "../src/crypto";
import { RUST, TestMember, call, revoke, type TestRoom } from "./helpers";

type Json = Record<string, any>;
const body = async (res: Response) => (await res.json()) as Json;
const random = (n: number) => crypto.getRandomValues(new Uint8Array(n));
const CROCKFORD = "0123456789ABCDEFGHJKMNPQRSTVWXYZ";
const deviceId = () => Array.from(random(16), (b) => CROCKFORD[b % 32]).join("");

async function wrap2(wrapper: TestMember, recipientKid: string, room: string, epoch: number, domain: string) {
  const wrap = random(1181);
  const sig = await wrapper.sign(canonicalWrapSig2(room, epoch, domain, recipientKid, await sha256Hex(wrap)));
  return { epoch, domain, wrap: b64(wrap), sig };
}

async function createRoom2(): Promise<TestRoom> {
  const owner = await TestMember.create();
  const salt = random(16);
  const id = await roomIdOf(owner.sigPub, salt);
  const iat = Date.now();
  const claimSig = await owner.sign(canonicalClaim2(id, owner.kid, "owner", "*", await owner.keysHash(), owner.kid, iat, "main"));
  const { epoch: _e, ...w } = await wrap2(owner, owner.kid, id, 1, "*");
  const res = await call(owner, "POST", `/v1/rooms/${id}/register`, {
    body: { protocol: 2, kind: "main", salt: b64(salt), label: "Société", member: owner.keys("Siège"), claim: { iat, sig: claimSig }, wraps: [w] },
  });
  if (res.status !== 201) throw new Error(`register: ${await res.text()}`);
  return { id, owner, epoch: 1 };
}

const claim = (device: TestMember, id: string, extra: Json = {}, ip?: string) =>
  call(device, "POST", "/v1/devices/claim", { body: { deviceId: id, member: device.keys("Poste caisse"), os: "windows", ...extra }, ip });
const poll = (device: TestMember, id: string) => call(device, "GET", `/v1/devices/${id}/invite`);

async function authorizeBody(room: TestRoom, admin: TestMember, device: TestMember, iat = Date.now(), sealed = b64(random(600))) {
  const claimSig = await admin.sign(canonicalClaim2(room.id, device.kid, "paie", "*", await device.keysHash(), admin.kid, iat, "clone"));
  return { kid: device.kid, role: "paie", sites: "*", kind: "clone", iat, claimSig, wraps: [await wrap2(admin, device.kid, room.id, 1, "*")], sealed };
}
const authorize = (room: TestRoom, b: Json, id: string, by = room.owner) => call(by, "POST", `/v1/rooms/${room.id}/devices/${id}/authorize`, { body: b });
const joinDevice = (room: TestRoom, device: TestMember, id: string) =>
  call(device, "POST", `/v1/rooms/${room.id}/join`, { body: { deviceId: id, member: device.keys("Poste caisse") } });

describe.skipIf(!RUST)("V3.11 device claims", () => {
  it("pins the first keys, keeps another key set aside for re-confirmation, and rate-limits per IP", async () => {
    const device = await TestMember.create();
    const id = deviceId();
    const first = await claim(device, id);
    expect(first.status).toBe(200);
    expect(await body(first)).toMatchObject({ deviceId: id, kid: device.kid, status: "pinned" });
    expect(await body(await claim(device, id))).toMatchObject({ status: "pinned" }); // idempotent refresh
    expect(await body(await poll(device, id))).toEqual({ status: "waiting", invites: [] });

    const thief = await TestMember.create();
    expect(await body(await claim(thief, id))).toMatchObject({ kid: thief.kid, status: "reconfirm" });
    expect(await body(await poll(thief, id))).toEqual({ status: "reconfirm", invites: [] });
    expect((await poll(await TestMember.create(), id)).status).toBe(404); // unknown key: silent
    expect((await claim(device, "short")).status).toBe(400);

    const ip = "10.9.9.9";
    for (let i = 0; i < 20; i++) expect((await claim(await TestMember.create(), deviceId(), {}, ip)).status).toBe(200);
    const limited = await claim(await TestMember.create(), deviceId(), {}, ip);
    expect(limited.status).toBe(429);
    expect((await body(limited)).error).toBe("ip_rate_limited");
  });
});

describe.skipIf(!RUST)("V3.11 device lookup", () => {
  it("shows a claim to admins by exact deviceId, and discoverable claims from the same IP only", async () => {
    const room = await createRoom2();
    const device = await TestMember.create();
    const id = deviceId();
    expect((await claim(device, id, { discoverable: true }, "10.1.2.3")).status).toBe(200);
    const hidden = deviceId();
    expect((await claim(await TestMember.create(), hidden, {}, "10.1.2.3")).status).toBe(200);

    const lookup = await call(room.owner, "GET", `/v1/rooms/${room.id}/devices/${id}`);
    expect(lookup.status).toBe(200);
    expect(await body(lookup)).toMatchObject({ deviceId: id, kid: device.kid, os: "windows", label: "Poste caisse", keys: { sigPub: b64(device.sigPub) } });
    expect((await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/devices/${deviceId()}`))).error).toBe("device_unknown");

    const near = await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/devices`, { ip: "10.1.2.3" }));
    expect(near.devices.map((d: Json) => d.deviceId)).toEqual([id]);
    expect((await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/devices`, { ip: "10.4.4.4" }))).devices).toEqual([]);
  });
});

describe.skipIf(!RUST)("V3.11 authorisation and join", () => {
  it("authorises, hands the sealed invite to the device, auto-admits its join, and revokes", async () => {
    const room = await createRoom2();
    const device = await TestMember.create();
    const id = deviceId();
    expect((await claim(device, id)).status).toBe(200);
    const auth = await authorizeBody(room, room.owner, device);
    const ok = await authorize(room, auth, id);
    expect(ok.status).toBe(200);
    expect(await body(ok)).toEqual({ deviceId: id, kid: device.kid, status: "authorized", role: "paie", sites: "*", kind: "clone" });
    expect((await authorize(room, auth, id)).status).toBe(200); // identical retry
    expect((await authorize(room, await authorizeBody(room, room.owner, device, Date.now(), b64(random(8 * 1024 + 1))), id)).status).toBe(413);

    const invite = await body(await poll(device, id));
    expect(invite).toMatchObject({ status: "authorized", invites: [{ room: room.id, role: "paie", sites: "*", kind: "clone", sealed: auth.sealed }] });

    const joined = await joinDevice(room, device, id);
    expect(joined.status).toBe(200);
    expect(await body(joined)).toEqual({ status: "active", kid: device.kid, kind: "clone" });
    expect((await joinDevice(room, device, id)).status).toBe(200); // retry
    const state = await body(await call(device, "GET", `/v1/rooms/${room.id}/state`));
    expect(state.members.find((m: Json) => m.kid === device.kid)).toMatchObject({ status: "active", issuer: room.owner.kid, claimSig: auth.claimSig, deviceId: id });
    expect((await body(await call(device, "GET", `/v1/rooms/${room.id}/keys`))).wraps).toHaveLength(1);
    expect((await poll(device, id)).status).toBe(200); // still returned while the authorisation stands

    // A second device, revoked before it joins.
    const other = await TestMember.create();
    const otherId = deviceId();
    expect((await claim(other, otherId)).status).toBe(200);
    expect((await authorize(room, await authorizeBody(room, room.owner, other), otherId)).status).toBe(200);
    expect(await body(await call(room.owner, "POST", `/v1/rooms/${room.id}/devices/${otherId}/revoke`))).toEqual({ deviceId: otherId, status: "revoked" });
    expect((await call(room.owner, "POST", `/v1/rooms/${room.id}/devices/${otherId}/revoke`)).status).toBe(200);
    expect(await body(await poll(other, otherId))).toEqual({ status: "revoked", invites: [] });
    expect((await body(await joinDevice(room, other, otherId))).error).toBe("device_revoked");
    // Not authorised at all, or another key.
    expect((await body(await joinDevice(room, await TestMember.create(), deviceId()))).error).toBe("not_authorized");
    expect((await body(await call(device, "GET", `/v1/rooms/${room.id}/devices/${id}`))).error).toBe("forbidden");
  });

  it("re-pins a changed key when an admin authorises the pending key", async () => {
    const room = await createRoom2();
    const old = await TestMember.create();
    const id = deviceId();
    expect((await claim(old, id)).status).toBe(200);
    const fresh = await TestMember.create();
    expect(await body(await claim(fresh, id))).toMatchObject({ status: "reconfirm" });
    const lookup = await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/devices/${id}`));
    expect(lookup).toMatchObject({ kid: old.kid, pendingKid: fresh.kid });
    expect((await body(await authorize(room, await authorizeBody(room, room.owner, await TestMember.create()), id))).error).toBe("key_mismatch");
    expect((await authorize(room, await authorizeBody(room, room.owner, fresh), id)).status).toBe(200);
    expect((await body(await poll(fresh, id))).status).toBe("authorized");
    expect((await poll(old, id)).status).toBe(404);
    expect((await joinDevice(room, fresh, id)).status).toBe(200);
  });

  it("answers an authorisation while D1 fails and mirrors it for the device later", async () => {
    const room = await createRoom2();
    const device = await TestMember.create();
    const id = deviceId();
    expect((await claim(device, id)).status).toBe(200);
    await env.DB.exec("ALTER TABLE device_auths RENAME TO device_auths_off");
    try {
      expect((await authorize(room, await authorizeBody(room, room.owner, device), id)).status).toBe(200);
    } finally {
      await env.DB.exec("ALTER TABLE device_auths_off RENAME TO device_auths");
    }
    expect((await body(await poll(device, id))).status).toBe("waiting");
    expect(await runDurableObjectAlarm(env.ROOMS.get(env.ROOMS.idFromName(room.id)))).toBe(true);
    expect((await body(await poll(device, id))).status).toBe("authorized");
  });
});

describe.skipIf(!RUST)("V3.11 re-join and rotated epochs", () => {
  async function joinedDevice(room: TestRoom) {
    const device = await TestMember.create();
    const id = deviceId();
    expect((await claim(device, id)).status).toBe(200);
    expect((await authorize(room, await authorizeBody(room, room.owner, device), id)).status).toBe(200);
    expect((await joinDevice(room, device, id)).status).toBe(200);
    return { device, id };
  }
  const memberOf = async (room: TestRoom, kid: string) =>
    (await body(await call(room.owner, "GET", `/v1/rooms/${room.id}/state`))).members.find((m: Json) => m.kid === kid);

  it("lets a revoked member re-join only through an authorisation newer than its revocation", async () => {
    const room = await createRoom2();
    const { device, id } = await joinedDevice(room);
    expect((await revoke(room, room.owner, device.kid)).status).toBe(200);
    const revokeTs = (await memberOf(room, device.kid)).revokeTs;
    // The authorisation that predates the revocation still stands for the device, but the join is refused.
    expect((await body(await joinDevice(room, device, id))).error).toBe("revoked");
    // Re-authorising with a claim older than the revocation is refused too.
    const older = await authorize(room, await authorizeBody(room, room.owner, device, revokeTs - 1), id);
    expect(older.status).toBe(403);
    expect((await body(older)).error).toBe("revoked");
    // An explicit newer authorisation brings it back, already active.
    expect((await authorize(room, await authorizeBody(room, room.owner, device, revokeTs + 1), id)).status).toBe(200);
    const back = await joinDevice(room, device, id);
    expect(back.status).toBe(200);
    expect(await body(back)).toEqual({ status: "active", kid: device.kid, kind: "clone" });
    expect(await memberOf(room, device.kid)).toMatchObject({ status: "active", revokedBy: "", iat: revokeTs + 1, deviceId: id });
    expect((await joinDevice(room, device, id)).status).toBe(200); // retry
  });

  it("joins pending when the epoch rotated after the authorisation, then an admin's admit2 completes it", async () => {
    const room = await createRoom2();
    const device = await TestMember.create();
    const id = deviceId();
    expect((await claim(device, id)).status).toBe(200);
    expect((await authorize(room, await authorizeBody(room, room.owner, device), id)).status).toBe(200);
    // Rotation to epoch 2 (the owner is the only active member).
    const rotated = await call(room.owner, "POST", `/v1/rooms/${room.id}/keys`, { body: { epoch: 2, wraps: [{ ...(await wrap2(room.owner, room.owner.kid, room.id, 2, "*")), kid: room.owner.kid }] } });
    expect(rotated.status).toBe(200);
    room.epoch = 2;
    const joined = await joinDevice(room, device, id);
    expect(joined.status).toBe(202);
    expect(await body(joined)).toEqual({ status: "pending", kid: device.kid });
    expect((await joinDevice(room, device, id)).status).toBe(202); // retry
    expect(await memberOf(room, device.kid)).toMatchObject({ status: "pending", deviceId: id });

    const iat = Date.now();
    const claimSig = await room.owner.sign(canonicalClaim2(room.id, device.kid, "paie", "*", await device.keysHash(), room.owner.kid, iat, "clone"));
    const wraps = [await wrap2(room.owner, device.kid, room.id, 1, "*"), await wrap2(room.owner, device.kid, room.id, 2, "*")];
    const admitted = await call(room.owner, "POST", `/v1/rooms/${room.id}/members/${device.kid}/admit`, { body: { role: "paie", sites: "*", kind: "clone", iat, claimSig, wraps } });
    expect(admitted.status).toBe(200);
    expect((await joinDevice(room, device, id)).status).toBe(200);
  });
  it("re-admits a revoked member after a rotation with only its missing wraps (union coverage, first wrap wins)", async () => {
    const room = await createRoom2();
    const { device, id } = await joinedDevice(room); // holds its epoch-1 wrap
    expect((await revoke(room, room.owner, device.kid)).status).toBe(200);
    const revokeTs = (await memberOf(room, device.kid)).revokeTs;
    expect((await authorize(room, await authorizeBody(room, room.owner, device, revokeTs + 1), id)).status).toBe(200);
    // Rotation after the re-authorisation: the re-join lands pending.
    const rotated = await call(room.owner, "POST", `/v1/rooms/${room.id}/keys`, { body: { epoch: 2, wraps: [{ ...(await wrap2(room.owner, room.owner.kid, room.id, 2, "*")), kid: room.owner.kid }] } });
    expect(rotated.status).toBe(200);
    room.epoch = 2;
    const joined = await joinDevice(room, device, id);
    expect(joined.status).toBe(202);
    expect(await memberOf(room, device.kid)).toMatchObject({ status: "pending", deviceId: id, revokedBy: "" });

    const iat = Date.now();
    const claimSig = await room.owner.sign(canonicalClaim2(room.id, device.kid, "paie", "*", await device.keysHash(), room.owner.kid, iat, "clone"));
    const admit = (wraps: Json[]) =>
      call(room.owner, "POST", `/v1/rooms/${room.id}/members/${device.kid}/admit`, { body: { role: "paie", sites: "*", kind: "clone", iat, claimSig, wraps } });
    // A different wrap of the slot it kept: refused whole, slot named.
    const clash = await admit([await wrap2(room.owner, device.kid, room.id, 1, "*"), await wrap2(room.owner, device.kid, room.id, 2, "*")]);
    expect(clash.status).toBe(409);
    expect(await body(clash)).toMatchObject({ error: "wrap_exists", epoch: 1, domain: "*" });
    expect(await memberOf(room, device.kid)).toMatchObject({ status: "pending" });
    // Nothing sent while epoch 2 is missing: refused.
    expect((await admit([])).status).toBe(400);
    // Only the missing wrap: the kept epoch-1 wrap completes the coverage.
    const done = await admit([await wrap2(room.owner, device.kid, room.id, 2, "*")]);
    expect(done.status).toBe(200);
    expect(await memberOf(room, device.kid)).toMatchObject({ status: "active", iat });
    const keys = await body(await call(device, "GET", `/v1/rooms/${room.id}/keys`));
    expect(keys.wraps.map((w: Json) => `${w.epoch}/${w.domain}`).sort()).toEqual(["1/*", "2/*"]);
  });
});
