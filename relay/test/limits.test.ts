import { env } from "cloudflare:workers";
import { afterEach, describe, expect, it } from "vitest";
import { b64, roomIdOf } from "../src/crypto";
import { TestMember, call, createRoom, createToken, expectDenied, operator, registerBody } from "./helpers";

type Json = Record<string, any>;
const body = async (res: Response) => (await res.json()) as Json;

async function register(ip: string) {
  const owner = await TestMember.create();
  const salt = crypto.getRandomValues(new Uint8Array(16));
  const id = await roomIdOf(owner.sigPub, salt);
  return call(owner, "POST", `/v1/rooms/${id}/register`, { body: await registerBody(owner, salt, id), ip });
}

afterEach(async () => {
  await operator("PATCH", "/v1/operator/settings", { registrations_open: true, max_rooms: 10000, register_per_ip_day: 5, join_per_ip_hour: 60 });
});

describe("registration abuse limits", () => {
  it("allows 5 rooms per IP per day and never stores the raw IP", async () => {
    for (let i = 0; i < 5; i++) expect((await register("198.51.100.7")).status).toBe(201);
    const sixth = await register("198.51.100.7");
    expect(sixth.status).toBe(429);
    expect((await body(sixth)).error).toBe("ip_rate_limited");
    expect(Number(sixth.headers.get("retry-after"))).toBeGreaterThan(0);
    expect((await register("198.51.100.8")).status).toBe(201);
    const { results } = await env.DB.prepare("SELECT * FROM ip_counters").all();
    expect(JSON.stringify(results)).not.toContain("198.51.100");
  });

  it("honours the operator switch and the max-rooms cap", async () => {
    const defaults = await body(await operator("GET", "/v1/operator/settings"));
    expect(defaults.settings).toMatchObject({ registrations_open: 1, max_rooms: 10000, register_per_ip_day: 5 });
    expect((await operator("PATCH", "/v1/operator/settings", { registrations_open: false })).status).toBe(200);
    expect((await body(await register("203.0.113.1"))).error).toBe("registrations_closed");
    await operator("PATCH", "/v1/operator/settings", { registrations_open: true });
    const rooms = (await env.DB.prepare("SELECT count(*) AS n FROM rooms").first<{ n: number }>())!.n;
    await operator("PATCH", "/v1/operator/settings", { max_rooms: rooms });
    expect((await body(await register("203.0.113.2"))).error).toBe("rooms_full");
    await operator("PATCH", "/v1/operator/settings", { max_rooms: rooms + 1 });
    expect((await register("203.0.113.3")).status).toBe(201);
  });

  it("validates and protects the settings endpoint", async () => {
    expect((await operator("PATCH", "/v1/operator/settings", { max_rooms: -1 })).status).toBe(400);
    expect((await operator("PATCH", "/v1/operator/settings", { unknown: 1 })).status).toBe(400);
    await expectDenied(await operator("GET", "/v1/operator/settings", undefined, "nope"), 401, "unauthorized");
  });
});

describe("join and token request limits", () => {
  it("limits join attempts per IP per hour", async () => {
    const room = await createRoom();
    await operator("PATCH", "/v1/operator/settings", { join_per_ip_hour: 3 });
    const guess = async (ip: string) => {
      const joiner = await TestMember.create();
      return call(joiner, "POST", `/v1/rooms/${room.id}/join`, {
        ip,
        body: { tokenId: b64(crypto.getRandomValues(new Uint8Array(16))), secret: b64(crypto.getRandomValues(new Uint8Array(32))), member: joiner.keys(), joinMac: b64(new Uint8Array(32)) },
      });
    };
    for (let i = 0; i < 3; i++) expect((await body(await guess("192.0.2.50"))).error).toBe("bad_token");
    expect((await body(await guess("192.0.2.50"))).error).toBe("ip_rate_limited");
    expect((await body(await guess("192.0.2.51"))).error).toBe("bad_token");
  });

  it("limits token creation per IP", async () => {
    const room = await createRoom();
    await operator("PATCH", "/v1/operator/settings", { join_per_ip_hour: 2 });
    const create = () => createToken(room, room.owner).then((t) => t.res);
    // createToken uses a random IP; pin one through a direct call instead.
    const ip = "192.0.2.77";
    const post = async () => {
      const id = b64(crypto.getRandomValues(new Uint8Array(16)));
      return call(room.owner, "POST", `/v1/rooms/${room.id}/tokens`, {
        ip, body: { id, secretHash: "a".repeat(64), role: "paie", sites: "*", sealed: b64(new Uint8Array(40)), sealedEpoch: 1 },
      });
    };
    expect((await post()).status).toBe(201);
    expect((await post()).status).toBe(201);
    expect((await body(await post())).error).toBe("ip_rate_limited");
    expect((await create()).status).toBe(201); // other IP
  });
});
