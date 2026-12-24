//! V3.11 join by device ID, edge part (global, D1): a device claims its member keys under a deviceId, and reads
//! the sealed invites the rooms authorised for it. D1 is the home: claims are not tied to any room, are looked up
//! by key from any room, and the nearby list is a cross-device query (a Durable Object per deviceId could not
//! answer it). Room authorisations live in the room's Durable Object and are mirrored here through its outbox.
//!
//! Privacy: claims are never listed globally. A room admin reads one by its exact deviceId (60 lookups an hour per
//! member), or, for 30 minutes after a claim marked `discoverable`, in the « nearby » list of admins whose request
//! comes from the same public IP (salted hash; raw IPs are never stored).

use crate::crypto::{b64, kid_of, unb64};
use crate::limits::{ip_hash, n, now, s, throttle_ip, throttle_key};
use crate::rules::*;
use serde_json::{json, Map, Value};
use worker::*;

/// How long a discoverable claim shows in the nearby list.
pub const NEARBY_MS: i64 = 30 * 60_000;

/// ^[A-Za-z0-9_-]{10,64}$ (clients send 16 Crockford base32 characters).
pub fn is_device_id(s: &str) -> bool {
    (10..=64).contains(&s.len()) && s.bytes().all(|c| c.is_ascii_alphanumeric() || c == b'-' || c == b'_')
}

fn header(req: &Request, name: &str) -> String {
    req.headers().get(name).ok().flatten().unwrap_or_default()
}

/// D1 errors here are transient: 503, retryable.
fn d1<T>(r: std::result::Result<T, worker::Error>) -> R<T> {
    r.map_err(|e| {
        console_error!("devices: D1 {e}");
        unavailable()
    })
}

pub async fn route(req: Request, env: &Env, url: &Url, rest: &str) -> std::result::Result<Response, ()> {
    if !crate::auth_headers_ok(&req) {
        return Err(());
    }
    let method = req.method();
    if rest == "claim" && method == Method::Post {
        return claim(req, env, url).await;
    }
    if let Some(id) = rest.strip_suffix("/invite") {
        if method == Method::Get && is_device_id(id) {
            return invite(req, env, url, id).await;
        }
    }
    Err(())
}

/// Clock skew and one use per nonce, once the signature verified.
async fn fresh(req: &Request, env: &Env) -> R<()> {
    let ts: i64 = header(req, "x-paie-ts").parse().unwrap_or(0);
    if (now() - ts).abs() > limits::CLOCK_SKEW_MS {
        return Err(HttpError::new(401, "clock_skew", "horloge de l'ordinateur décalée (vérifiez la date et l'heure)"));
    }
    if let Err(e) = throttle_key(env, "device_nonce", &header(req, "x-paie-nonce"), 1, limits::NONCE_TTL_MS, "replay", "requête rejouée").await {
        return Err(if e.code == "replay" { HttpError::new(401, "replay", "requête rejouée") } else { unavailable() });
    }
    Ok(())
}

async fn claim(mut req: Request, env: &Env, url: &Url) -> std::result::Result<Response, ()> {
    let declared: usize = header(&req, "content-length").parse().unwrap_or(0);
    if declared > limits::JSON_BODY {
        return Err(());
    }
    let body = req.bytes().await.map_err(|_| ())?;
    if body.len() > limits::JSON_BODY {
        return Err(());
    }
    match crate::app::check(&req, env, url, &body).await {
        Ok(true) => {}
        Ok(false) => return Err(()),
        Err(crate::app::Unavailable) => return Ok(unavailable().to_response()),
    }
    let gzip = header(&req, "content-encoding").eq_ignore_ascii_case("gzip");
    let plain = if gzip { crate::binary::gunzip(&body, limits::JSON_BODY).ok_or(())? } else { body.clone() };
    let input = parse_json(&plain).map_err(|_| ())?;
    let input = input.as_object().ok_or(())?;
    let member = input.get("member").and_then(Value::as_object).ok_or(())?;
    let key = |k: &str, len: usize| member.get(k).and_then(Value::as_str).and_then(unb64).filter(|v| v.len() == len);
    let sig_pub = key("sigPub", 32).ok_or(())?;
    if kid_of(&sig_pub) != header(&req, "x-paie-kid") || !crate::request_signature_ok(&req, url, &body, &sig_pub) {
        return Err(());
    }
    // Verified: detailed answers from here.
    Ok(match claim_verified(&req, env, input, member, &sig_pub).await {
        Ok(res) => res,
        Err(e) => e.to_response(),
    })
}

async fn claim_verified(req: &Request, env: &Env, input: &Map<String, Value>, member: &Map<String, Value>, sig_pub: &[u8]) -> R<Response> {
    fresh(req, env).await?;
    let device_id = input.get("deviceId").and_then(Value::as_str).filter(|d| is_device_id(d)).ok_or_else(|| bad_request("identifiant d'appareil invalide"))?;
    let key = |k: &str, len: usize| member.get(k).and_then(Value::as_str).and_then(unb64).filter(|v| v.len() == len);
    let (Some(x_pub), Some(kem_pub)) = (key("xPub", 32), key("kemPub", limits::KEM_PUB_BYTES)) else {
        return Err(bad_request("clés publiques invalides"));
    };
    let label = member.get("label").cloned().unwrap_or(Value::from(""));
    let os = input.get("os").cloned().unwrap_or(Value::from(""));
    if !is_label(&label) || !is_label(&os) || os.as_str().is_some_and(|o| o.len() > 40) {
        return Err(bad_request("libellé ou système invalide"));
    }
    let discoverable = match input.get("discoverable") {
        None | Some(Value::Null) => false,
        Some(Value::Bool(b)) => *b,
        Some(_) => return Err(bad_request("discoverable doit être un booléen")),
    };
    throttle_ip(req, env, "device_claim", 20, 3_600_000).await?;
    throttle_key(env, "device_claim_id", device_id, 60, 3_600_000, "device_rate_limited", "trop de demandes pour cet appareil, réessayez plus tard").await?;
    let kid = kid_of(sig_pub);
    let (label, os) = (label.as_str().unwrap_or_default(), os.as_str().unwrap_or_default());
    let (sp, xp, kp) = (b64(sig_pub), b64(&x_pub), b64(&kem_pub));
    let at = now();
    let until = if discoverable { at + NEARBY_MS } else { 0 };
    let ip = ip_hash(req, env);
    let db = env.d1("DB")?;
    let mut row = read_claim(&db, device_id).await?;
    if row.is_none() {
        d1(db
            .prepare(
                "INSERT INTO device_claims (device_id, kid, sig_pub, x_pub, kem_pub, label, os, first_seen, last_seen, ip_hash, discoverable_until)
                 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (device_id) DO NOTHING",
            )
            .bind(&[s(device_id), s(&kid), s(&sp), s(&xp), s(&kp), s(label), s(os), n(at), n(at), s(&ip), n(until)])?
            .run()
            .await)?;
        row = read_claim(&db, device_id).await?;
    }
    let row = row.ok_or_else(unavailable)?;
    let status = if row["kid"].as_str() == Some(kid.as_str()) {
        d1(db
            .prepare("UPDATE device_claims SET label = ?, os = ?, last_seen = ?, ip_hash = ?, discoverable_until = ? WHERE device_id = ? AND kid = ?")
            .bind(&[s(label), s(os), n(at), s(&ip), n(until), s(device_id), s(&kid)])?
            .run()
            .await)?;
        "pinned"
    } else {
        // Another key for a pinned deviceId: kept aside until a room admin re-confirms it (never replaces the pin).
        console_log!("devices: key change claimed for {device_id} (pinned {}, new {kid}): waiting for re-confirmation", row["kid"].as_str().unwrap_or_default());
        d1(db
            .prepare("UPDATE device_claims SET pending_kid = ?, pending_sig_pub = ?, pending_x_pub = ?, pending_kem_pub = ?, last_seen = ? WHERE device_id = ?")
            .bind(&[s(&kid), s(&sp), s(&xp), s(&kp), n(at), s(device_id)])?
            .run()
            .await)?;
        "reconfirm"
    };
    json(json!({ "deviceId": device_id, "kid": kid, "status": status, "firstSeen": row["first_seen"], "lastSeen": at }))
}

pub async fn read_claim(db: &D1Database, device_id: &str) -> R<Option<Value>> {
    d1(db.prepare("SELECT * FROM device_claims WHERE device_id = ?").bind(&[s(device_id)])?.first::<Value>(None).await)
}

async fn invite(req: Request, env: &Env, url: &Url, device_id: &str) -> std::result::Result<Response, ()> {
    match crate::app::check(&req, env, url, &[]).await {
        Ok(true) => {}
        Ok(false) => return Err(()),
        Err(crate::app::Unavailable) => return Ok(unavailable().to_response()),
    }
    let db = env.d1("DB").map_err(|_| ())?;
    let row = match db.prepare("SELECT * FROM device_claims WHERE device_id = ?").bind(&[s(device_id)]).map_err(|_| ())?.first::<Value>(None).await {
        Ok(Some(row)) => row,
        Ok(None) => return Err(()),
        Err(_) => return Ok(unavailable().to_response()),
    };
    let kid = header(&req, "x-paie-kid");
    let pinned = row["kid"].as_str() == Some(kid.as_str());
    let pending = !pinned && !kid.is_empty() && row["pending_kid"].as_str() == Some(kid.as_str());
    let pk_field = if pinned { "sig_pub" } else if pending { "pending_sig_pub" } else { return Err(()) };
    let pk = row[pk_field].as_str().and_then(unb64).ok_or(())?;
    if !crate::request_signature_ok(&req, url, &[], &pk) {
        return Err(());
    }
    let answer = async {
        fresh(&req, env).await?;
        if pending {
            return json(json!({ "status": "reconfirm", "invites": [] }));
        }
        let rows = d1(db
            .prepare("SELECT room_id, kid, status, role, sites, kind, sealed, at FROM device_auths WHERE device_id = ? ORDER BY at")
            .bind(&[s(device_id)])?
            .all()
            .await)?
        .results::<Value>()?;
        let invites: Vec<Value> = rows
            .iter()
            .filter(|r| r["status"].as_str() == Some("active") && r["kid"].as_str() == Some(kid.as_str()))
            .map(|r| json!({ "room": r["room_id"], "role": r["role"], "sites": r["sites"], "kind": r["kind"], "sealed": r["sealed"], "authorizedAt": r["at"] }))
            .collect();
        let status = if !invites.is_empty() {
            "authorized"
        } else if rows.iter().any(|r| r["status"].as_str() == Some("revoked")) {
            "revoked"
        } else {
            "waiting"
        };
        json(json!({ "status": status, "invites": invites }))
    };
    Ok(match answer.await {
        Ok(res) => res,
        Err(e) => e.to_response(),
    })
}

/// The admin view of a claim (pending key fields only when `full`).
pub fn claim_view(row: &Value, full: bool) -> Value {
    let mut v = json!({
        "deviceId": row["device_id"], "label": row["label"], "os": row["os"], "kid": row["kid"],
        "keys": { "sigPub": row["sig_pub"], "xPub": row["x_pub"], "kemPub": row["kem_pub"] },
        "firstSeen": row["first_seen"], "lastSeen": row["last_seen"],
    });
    if full && row["pending_kid"].as_str().is_some_and(|k| !k.is_empty()) {
        v["pendingKid"] = row["pending_kid"].clone();
        v["pendingKeys"] = json!({ "sigPub": row["pending_sig_pub"], "xPub": row["pending_x_pub"], "kemPub": row["pending_kem_pub"] });
    }
    v
}
