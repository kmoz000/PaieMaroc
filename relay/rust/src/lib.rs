//! paie-relay.radex.ma — Radex Paie & RH sync relay, Rust port of relay/src (PROTOCOL.md v1, v2 and v3).
//!
//! Edge router. Room requests go to the room's Durable Object (room.rs), which authenticates them; operator
//! requests are answered here from D1. No CORS headers are ever sent. V3.6 "silent relay": anything that is not a
//! well-formed, verified protocol request gets the same empty 404 (`rules::silent`); detailed JSON errors only
//! follow a verified signature (member, self-signed register/join, or the operator token).

mod app;
mod binary;
mod crypto;
mod devices;
mod limits;
mod page;
mod room;
mod rules;

pub use room::RoomDO;

use crate::crypto::{b64, canonical_request, kid_of, sha256_hex, timing_safe_equal, unb64, verify_ed25519};
use crate::limits::{global_settings, n, now, s, throttle_ip, throttle_key, update_global_settings};
use crate::rules::*;
use serde_json::{json, Map, Value};
use wasm_bindgen::JsValue;
use worker::*;

#[event(fetch)]
async fn fetch(req: Request, env: Env, _ctx: Context) -> Result<Response> {
    // Every answer carries an accurate Date (the silent 404 included): clients correct their clock from it.
    Ok(with_date(handle(req, &env).await.unwrap_or_else(|_| silent())))
}

/// `Ok(response)` for anything answered (including JSON errors after verification); `Err` = silent 404.
async fn handle(req: Request, env: &Env) -> std::result::Result<Response, ()> {
    let url = req.url().map_err(|_| ())?;
    let path = url.path().to_string();
    let method = req.method();
    if method == Method::Options {
        return Err(());
    }
    if path == "/operator" && method == Method::Get {
        operator_auth(&req, env)?;
        return Ok(operator_page());
    }
    if let Some(rest) = path.strip_prefix("/v1/rooms/") {
        let (room, rest) = rest.split_once('/').ok_or(())?;
        if !rest.starts_with(|c: char| c.is_ascii_lowercase()) || !is_room_id(room) {
            return Err(());
        }
        let (room, rest) = (room.to_string(), rest.to_string());
        return room_request(req, env, &url, &room, &rest).await;
    }
    if let Some(rest) = path.strip_prefix("/v1/devices/") {
        let rest = rest.to_string();
        return devices::route(req, env, &url, &rest).await;
    }
    if let Some(room) = path.strip_prefix("/v1/keybackup/") {
        if method != Method::Get || room.contains('/') {
            return Err(());
        }
        return key_backup(&req, env, &url, room).await;
    }
    if path.starts_with("/v1/operator/") {
        operator_auth(&req, env)?;
        let mut req = req;
        return Ok(match operator(&mut req, env, &path).await {
            Ok(res) => res,
            Err(e) => e.to_response(),
        });
    }
    Err(())
}

fn header(req: &Request, name: &str) -> String {
    req.headers().get(name).ok().flatten().unwrap_or_default()
}

/// The signed-request headers are well formed (PROTOCOL.md §5); checked at the edge so garbage never wakes a room.
pub(crate) fn auth_headers_ok(req: &Request) -> bool {
    is_kid(&header(req, "x-paie-kid"))
        && is_ts_header(&header(req, "x-paie-ts"))
        && is_nonce(&header(req, "x-paie-nonce"))
        && unb64(&header(req, "x-paie-sig")).is_some_and(|s| s.len() == 64)
}

async fn room_request(mut req: Request, env: &Env, url: &Url, room: &str, rest: &str) -> std::result::Result<Response, ()> {
    if !auth_headers_ok(&req) {
        return Err(());
    }
    let method = req.method();
    let bodyless = method == Method::Get || method == Method::Delete;
    let self_signed = method == Method::Post && (rest == "register" || rest == "join");
    // The body is read here only when the edge must hash it (self-signed register/join, app proof); otherwise it
    // streams to the Durable Object, which caps it by route before hashing.
    let read = !bodyless && (self_signed || !header(&req, "x-radex-app").is_empty());
    let cap = crate::rules::limits::read_cap(rest);
    let declared: usize = header(&req, "content-length").parse().unwrap_or(0);
    if declared > cap {
        return Err(());
    }
    let body = if read { req.bytes().await.map_err(|_| ())? } else { vec![] };
    if body.len() > cap {
        return Err(());
    }
    match app::check(&req, env, url, &body).await {
        Ok(true) => {}
        Ok(false) => return Err(()),
        Err(app::Unavailable) => return Ok(unavailable().to_response()),
    }
    if self_signed {
        // The member key is in the body: verify the self-signature here, before any limit is counted.
        if !self_signature_ok(&req, url, &body) {
            return Err(());
        }
        if let Err(e) = limits::guard_room_request(&req, env, rest).await {
            return Ok(e.to_response());
        }
    }
    let ns = env.durable_object("ROOMS").map_err(|_| ())?;
    let stub = ns.id_from_name(room).and_then(|id| id.get_stub()).map_err(|_| ())?;
    let forwarded = if !read {
        req
    } else {
        let mut init = RequestInit::new();
        init.with_method(method).with_headers(req.headers().clone()).with_body(Some(JsValue::from(js_sys::Uint8Array::from(body.as_slice()))));
        Request::new_with_init(url.as_str(), &init).map_err(|_| ())?
    };
    stub.fetch_with_request(forwarded).await.map_err(|_| ())
}

/// Register / join: `member.sigPub` of the body signs the request (and its kid is the header kid).
fn self_signature_ok(req: &Request, url: &Url, body: &[u8]) -> bool {
    let gzip = header(req, "content-encoding").eq_ignore_ascii_case("gzip");
    let plain = if gzip { binary::gunzip(body, crate::rules::limits::JSON_BODY) } else { None };
    if gzip && plain.is_none() {
        return false;
    }
    let Ok(input) = parse_json(plain.as_deref().unwrap_or(body)) else { return false };
    let Some(pk) = input.get("member").and_then(|m| m.get("sigPub")).and_then(Value::as_str).and_then(unb64) else { return false };
    if pk.len() != 32 || kid_of(&pk) != header(req, "x-paie-kid") {
        return false;
    }
    request_signature_ok(req, url, body, &pk)
}

pub(crate) fn request_signature_ok(req: &Request, url: &Url, body: &[u8], pk: &[u8]) -> bool {
    let Some(sig) = unb64(&header(req, "x-paie-sig")) else { return false };
    let canonical = canonical_request(
        &req.method().to_string(),
        url.path(),
        url.query().unwrap_or(""),
        &header(req, "x-paie-ts"),
        &header(req, "x-paie-nonce"),
        &sha256_hex(body),
    );
    verify_ed25519(pk, &canonical, &sig)
}

/// V2.6 + V3.6: the owner's sealed identity for a device restoring without one. The request is signed by a
/// throwaway key sent in `x-paie-pub` (kid = H(pub)); every failure, a throttle or no backup is the silent 404.
/// Throttled per client IP (5 / hour) and per room (20 / day); every verified attempt counts, found or not.
async fn key_backup(req: &Request, env: &Env, url: &Url, room: &str) -> std::result::Result<Response, ()> {
    if !is_room_id(room) || !auth_headers_ok(req) {
        return Err(());
    }
    let pk = unb64(&header(req, "x-paie-pub")).filter(|p| p.len() == 32).ok_or(())?;
    let ts: i64 = header(req, "x-paie-ts").parse().map_err(|_| ())?;
    if kid_of(&pk) != header(req, "x-paie-kid") || (now() - ts).abs() > crate::rules::limits::CLOCK_SKEW_MS || !request_signature_ok(req, url, &[], &pk) {
        return Err(());
    }
    match app::check(req, env, url, &[]).await {
        Ok(true) => {}
        Ok(false) => return Err(()),
        Err(app::Unavailable) => return Ok(unavailable().to_response()),
    }
    // One use per nonce (the counter table doubles as the replay store of this edge-only route).
    let nonce = header(req, "x-paie-nonce");
    throttle_key(env, "keybackup_nonce", &nonce, 1, crate::rules::limits::NONCE_TTL_MS, "replay", "").await.map_err(|_| ())?;
    throttle_ip(req, env, "keybackup", 5, 3_600_000).await.map_err(|_| ())?;
    throttle_key(env, "keybackup_room", room, 20, 86_400_000, "room_rate_limited", "").await.map_err(|_| ())?;
    let db = env.d1("DB").map_err(|_| ())?;
    let row = db
        .prepare("SELECT blob FROM key_backups WHERE room_id = ?")
        .bind(&[s(room)])
        .map_err(|_| ())?
        .first::<Value>(None)
        .await
        .map_err(|_| ())?
        .ok_or(())?;
    let blob = row["blob"].as_str().ok_or(())?.to_string();
    let headers = Headers::new();
    let _ = headers.set("content-type", "application/json; charset=utf-8");
    let _ = headers.set("cache-control", "no-store");
    let _ = headers.set("x-content-type-options", "nosniff");
    Ok(ResponseBuilder::new().with_headers(headers).fixed(blob.into_bytes()))
}

fn secret(env: &Env, name: &str) -> String {
    env.secret(name).map(|v| v.to_string()).or_else(|_| env.var(name).map(|v| v.to_string())).unwrap_or_default()
}

/// Bearer OPERATOR_TOKEN (≥ 32 characters configured); otherwise silent.
fn operator_auth(req: &Request, env: &Env) -> std::result::Result<(), ()> {
    let secret = secret(env, "OPERATOR_TOKEN");
    if secret.chars().count() < 32 {
        return Err(());
    }
    let h = header(req, "authorization");
    let token = h.strip_prefix("Bearer ").unwrap_or("");
    if timing_safe_equal(token, &secret) {
        Ok(())
    } else {
        Err(())
    }
}

fn operator_page() -> Response {
    let mut raw = [0u8; 16];
    let _ = getrandom::getrandom(&mut raw);
    use base64::Engine;
    let nonce = base64::engine::general_purpose::STANDARD.encode(raw);
    let html = page::HTML.replace("{NONCE}", &nonce).replace("{SCRIPT}", page::SCRIPT);
    let headers = Headers::new();
    for (k, v) in [
        ("content-type", "text/html; charset=utf-8".to_string()),
        ("cache-control", "no-store".into()),
        ("x-content-type-options", "nosniff".into()),
        ("x-frame-options", "DENY".into()),
        ("referrer-policy", "no-referrer".into()),
        (
            "content-security-policy",
            format!("default-src 'none'; script-src 'nonce-{nonce}'; style-src 'nonce-{nonce}'; connect-src 'self'; form-action 'none'; frame-ancestors 'none'; base-uri 'none'"),
        ),
    ] {
        let _ = headers.set(k, &v);
    }
    ResponseBuilder::new().with_headers(headers).fixed(html.into_bytes())
}

const ROOM_COLUMNS: &str = "r.id, r.owner_kid AS ownerKid, r.label, r.created_at AS createdAt, r.epoch, r.head_seq AS headSeq,
  r.event_count AS eventCount, r.event_bytes AS eventBytes, r.last_event_at AS lastEventAt,
  r.rate_limit_bps AS rateLimitBps, r.token_max_uses AS tokenMaxUses, r.backup_enabled AS backupEnabled,
  r.backup_quota_bytes AS backupQuotaBytes, r.backup_used_bytes AS backupUsedBytes, r.suspended, r.protocol,
  r.max_clones_per_site AS maxClonesPerSite, r.max_branch_sites AS maxBranchSites,
  r.max_users_per_installation AS maxUsersPerInstallation,
  (SELECT count(*) FROM members m WHERE m.room_id = r.id AND m.status = 'active') AS activeMembers,
  (SELECT count(*) FROM members m WHERE m.room_id = r.id AND m.status = 'pending') AS pendingMembers,
  (SELECT count(*) FROM members m WHERE m.room_id = r.id AND m.status = 'revoked') AS revokedMembers,
  (SELECT max(last_seen_at) FROM members m WHERE m.room_id = r.id) AS lastSeenAt";

fn room_view(mut row: Value) -> Value {
    if let Some(o) = row.as_object_mut() {
        let b = |v: Option<&Value>| Value::Bool(v.and_then(Value::as_f64) == Some(1.0));
        let be = b(o.get("backupEnabled"));
        let su = b(o.get("suspended"));
        o.insert("backupEnabled".into(), be);
        o.insert("suspended".into(), su);
    }
    row
}

async fn body_object(req: &mut Request) -> R<Map<String, Value>> {
    match parse_json(&req.bytes().await?)? {
        Value::Object(o) => Ok(o),
        _ => Err(bad_request("corps invalide")),
    }
}

async fn operator(req: &mut Request, env: &Env, path: &str) -> R<Response> {
    let db = env.d1("DB")?;
    let method = req.method();
    if path == "/v1/operator/stats" && method == Method::Get {
        let day = now() - 86_400_000;
        let totals = db
            .prepare(
                "SELECT count(*) AS rooms, coalesce(sum(event_count), 0) AS events, coalesce(sum(event_bytes), 0) AS bytes,
              coalesce(sum(backup_enabled), 0) AS backupRooms, coalesce(sum(backup_used_bytes), 0) AS backupBytes,
              coalesce(sum(CASE WHEN last_event_at >= ? THEN 1 ELSE 0 END), 0) AS roomsActive24h
       FROM rooms",
            )
            .bind(&[n(day)])?
            .first::<Value>(None)
            .await?;
        let members = db
            .prepare(
                "SELECT coalesce(sum(CASE WHEN status = 'active' THEN 1 ELSE 0 END), 0) AS active,
              coalesce(sum(CASE WHEN status = 'pending' THEN 1 ELSE 0 END), 0) AS pending,
              coalesce(sum(CASE WHEN status = 'revoked' THEN 1 ELSE 0 END), 0) AS revoked,
              coalesce(sum(CASE WHEN status = 'active' AND role != 'owner' THEN 1 ELSE 0 END), 0) AS subSites,
              coalesce(sum(CASE WHEN last_seen_at >= ? THEN 1 ELSE 0 END), 0) AS seen24h
       FROM members",
            )
            .bind(&[n(day)])?
            .first::<Value>(None)
            .await?;
        let mut out = match totals {
            Some(Value::Object(o)) => o,
            _ => Map::new(),
        };
        out.insert("members".into(), members.unwrap_or(Value::Null));
        return json(Value::Object(out));
    }
    if path == "/v1/operator/settings" {
        if method == Method::Get {
            return json(json!({ "settings": global_settings(env).await?.to_json() }));
        }
        if method == Method::Patch {
            let input = body_object(req).await?;
            return json(json!({ "settings": update_global_settings(env, &input).await?.to_json() }));
        }
    }
    if path == "/v1/operator/rooms" && method == Method::Get {
        let rows = db
            .prepare(format!("SELECT {ROOM_COLUMNS} FROM rooms r ORDER BY r.created_at DESC LIMIT 1000"))
            .all()
            .await?
            .results::<Value>()?;
        return json(json!({ "rooms": rows.into_iter().map(room_view).collect::<Vec<_>>() }));
    }
    if path == "/v1/operator/releases" {
        if method == Method::Get {
            let rows = db
                .prepare("SELECT kid, version, pub, active, added_at AS addedAt FROM app_releases ORDER BY added_at DESC")
                .all()
                .await?
                .results::<Value>()?;
            let releases: Vec<Value> = rows.into_iter().map(release_view).collect();
            return json(json!({ "releases": releases }));
        }
        if method == Method::Post {
            let input = body_object(req).await?;
            let version = input.get("version").and_then(Value::as_str).unwrap_or_default().to_string();
            let pk = input.get("pub").and_then(Value::as_str).and_then(unb64).filter(|p| p.len() == 32);
            let Some(pk) = pk else { return Err(bad_request("clé publique de version invalide (32 octets, base64url)")) };
            if version.is_empty() || !is_label(&Value::from(version.clone())) {
                return Err(bad_request("version invalide"));
            }
            for key in input.keys() {
                if key != "version" && key != "pub" {
                    return Err(bad_request(format!("champ inconnu: {key}")));
                }
            }
            let kid = kid_of(&pk);
            let at = now();
            let inserted = db
                .prepare("INSERT OR IGNORE INTO app_releases (kid, version, pub, active, added_at) VALUES (?, ?, ?, 1, ?)")
                .bind(&[s(&kid), s(&version), s(&b64(&pk)), n(at)])?
                .run()
                .await?;
            if inserted.meta()?.and_then(|m| m.changes).unwrap_or(0) == 0 {
                return Err(HttpError::new(409, "release_exists", "version déjà enregistrée"));
            }
            app::invalidate(false);
            return json_status(json!({ "release": { "kid": kid, "version": version, "pub": b64(&pk), "active": true, "addedAt": at } }), 201);
        }
    }
    if let Some(kid) = path.strip_prefix("/v1/operator/releases/") {
        if is_kid(kid) && method == Method::Patch {
            let input = body_object(req).await?;
            let Some(active) = input.get("active").and_then(Value::as_bool) else { return Err(bad_request("active doit être un booléen")) };
            for key in input.keys() {
                if key != "active" {
                    return Err(bad_request(format!("champ inconnu: {key}")));
                }
            }
            let res = db.prepare("UPDATE app_releases SET active = ? WHERE kid = ?").bind(&[n(active as i64), s(kid)])?.run().await?;
            if res.meta()?.and_then(|m| m.changes).unwrap_or(0) == 0 {
                return Err(HttpError::new(404, "not_found", "version inconnue"));
            }
            app::invalidate(!active);
            return json(json!({ "kid": kid, "active": active }));
        }
    }
    if let Some(id) = path.strip_prefix("/v1/operator/rooms/") {
        if is_room_id(id) {
            if method == Method::Get {
                let room = db.prepare(format!("SELECT {ROOM_COLUMNS} FROM rooms r WHERE r.id = ?")).bind(&[s(id)])?.first::<Value>(None).await?;
                let Some(room) = room else { return Err(HttpError::new(404, "room_not_found", "salle inconnue")) };
                let members = db
                    .prepare(
                        "SELECT kid, label, role, sites, kind, status, joined_at AS joinedAt, last_seen_at AS lastSeenAt, events,
                bytes_in AS bytesIn, bytes_out AS bytesOut FROM members WHERE room_id = ? ORDER BY joined_at",
                    )
                    .bind(&[s(id)])?
                    .all()
                    .await?
                    .results::<Value>()?;
                return json(json!({ "room": room_view(room), "members": members }));
            }
            if method == Method::Patch {
                let input = body_object(req).await?;
                let mut patch = Map::new();
                let mut ints: Vec<(&str, i64, i64)> =
                    vec![("rateLimitBps", 1024, 100 * 1024 * 1024), ("tokenMaxUses", 1, 100), ("backupQuotaBytes", 0, 1024i64.pow(4))];
                ints.extend(LIMIT_RANGES.iter().copied());
                for (key, min, max) in ints {
                    if !has(&input, key) {
                        continue;
                    }
                    let Some(v) = as_int(input.get(key), min as f64, max as f64) else {
                        return Err(bad_request(format!("{key} doit être entre {min} et {max}")));
                    };
                    patch.insert(key.into(), Value::from(v));
                }
                for key in ["backupEnabled", "suspended"] {
                    if !has(&input, key) {
                        continue;
                    }
                    let Some(b) = input[key].as_bool() else { return Err(bad_request(format!("{key} doit être un booléen"))) };
                    patch.insert(key.into(), Value::Bool(b));
                }
                for key in input.keys() {
                    if !patch.contains_key(key) {
                        return Err(bad_request(format!("champ inconnu: {key}")));
                    }
                }
                let stub = env.durable_object("ROOMS")?.id_from_name(id)?.get_stub()?;
                let mut init = RequestInit::new();
                init.with_method(Method::Post).with_body(Some(JsValue::from_str(&Value::Object(patch).to_string())));
                return Ok(stub.fetch_with_request(Request::new_with_init("https://room/internal/settings", &init)?).await?);
            }
        }
    }
    Err(HttpError::new(404, "not_found", "route inconnue"))
}

fn release_view(mut row: Value) -> Value {
    if let Some(o) = row.as_object_mut() {
        let active = Value::Bool(o.get("active").and_then(Value::as_f64) == Some(1.0));
        o.insert("active".into(), active);
    }
    row
}
