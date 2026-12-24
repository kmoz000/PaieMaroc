//! Abuse limits applied at the edge (port of src/limits.ts): per-IP counters keyed by a salted hash of
//! CF-Connecting-IP (raw IPs are never stored) and operator-editable global settings.

use crate::crypto::sha256_hex;
use crate::rules::{as_int, HttpError, R};
use serde_json::{Map, Value};
use wasm_bindgen::JsValue;
use worker::{Env, Request};

/// Global settings and their defaults, in the order of the TypeScript GLOBAL_DEFAULTS (+ V3.8 app_proof_required).
pub const GLOBAL: [(&str, i64, i64, i64); 8] = [
    ("registrations_open", 1, 0, 1),
    ("max_rooms", 10000, 0, 10_000_000),
    ("register_per_ip_day", 5, 1, 10_000),
    ("join_per_ip_hour", 60, 1, 100_000),
    ("default_max_clones_per_site", 5, 1, 1000),
    ("default_max_branch_sites", 3, 0, 1000),
    ("default_max_users_per_installation", 10, 1, 10_000),
    ("app_proof_required", 0, 0, 1),
];

#[derive(Clone, Debug)]
pub struct Settings(pub Vec<(&'static str, i64)>);

impl Settings {
    pub fn get(&self, key: &str) -> i64 {
        self.0.iter().find(|(k, _)| *k == key).map(|(_, v)| *v).unwrap_or(0)
    }
    pub fn to_json(&self) -> Value {
        let mut m = Map::new();
        for (k, v) in &self.0 {
            m.insert((*k).into(), Value::from(*v));
        }
        Value::Object(m)
    }
}

pub fn n(v: i64) -> JsValue {
    JsValue::from_f64(v as f64)
}
pub fn s(v: &str) -> JsValue {
    JsValue::from_str(v)
}

pub async fn global_settings(env: &Env) -> R<Settings> {
    let db = env.d1("DB")?;
    let rows = db.prepare("SELECT key, value FROM relay_settings").all().await?.results::<Value>()?;
    let mut out: Vec<(&'static str, i64)> = GLOBAL.iter().map(|(k, d, _, _)| (*k, *d)).collect();
    for row in rows {
        let key = row["key"].as_str().unwrap_or_default();
        if let Some(slot) = out.iter_mut().find(|(k, _)| *k == key) {
            slot.1 = row["value"].as_f64().unwrap_or(0.0) as i64;
        }
    }
    Ok(Settings(out))
}

pub async fn update_global_settings(env: &Env, patch: &Map<String, Value>) -> R<Settings> {
    let mut updates = vec![];
    for (key, value) in patch {
        let Some((k, _, min, max)) = GLOBAL.iter().find(|(k, ..)| k == key) else {
            return Err(HttpError::new(400, "bad_request", format!("champ inconnu: {key}")));
        };
        let number = match value {
            Value::Bool(b) => Value::from(*b as i64),
            v => v.clone(),
        };
        let Some(v) = as_int(Some(&number), *min as f64, *max as f64) else {
            return Err(HttpError::new(400, "bad_request", format!("{k} doit être entre {min} et {max}")));
        };
        updates.push((*k, v));
    }
    if !updates.is_empty() {
        let db = env.d1("DB")?;
        let mut stmts = vec![];
        for (k, v) in updates {
            stmts.push(
                db.prepare("INSERT INTO relay_settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value")
                    .bind(&[s(k), n(v)])?,
            );
        }
        db.batch(stmts).await?;
    }
    crate::app::invalidate(false);
    global_settings(env).await
}

fn secret(env: &Env, name: &str) -> Option<String> {
    env.secret(name).ok().map(|v| v.to_string()).or_else(|| env.var(name).ok().map(|v| v.to_string()))
}

/// Salted hash of the client IP; the salt is a worker secret.
pub fn ip_hash(req: &Request, env: &Env) -> String {
    let ip = req.headers().get("cf-connecting-ip").ok().flatten().unwrap_or_else(|| "unknown".into());
    let salt = secret(env, "IP_HASH_SALT").or_else(|| secret(env, "OPERATOR_TOKEN")).unwrap_or_else(|| "paie-relay".into());
    let mut h = sha256_hex(format!("PAIE-IP-v1\n{salt}\n{ip}").as_bytes());
    h.truncate(32);
    h
}

pub fn now() -> i64 {
    js_sys::Date::now() as i64
}

pub async fn throttle_ip(req: &Request, env: &Env, bucket: &str, limit: i64, window_ms: i64) -> R<()> {
    throttle_key(env, bucket, &ip_hash(req, env), limit, window_ms, "ip_rate_limited", "trop de requêtes depuis cette adresse, réessayez plus tard")
        .await
}

/// Counts one request for an opaque key in the current window; 429 above limit.
pub async fn throttle_key(env: &Env, bucket: &str, hash: &str, limit: i64, window_ms: i64, code: &'static str, message: &str) -> R<()> {
    let now = now();
    let window = now.div_euclid(window_ms);
    let db = env.d1("DB")?;
    let row = db
        .prepare(
            "INSERT INTO ip_counters (bucket, ip_hash, window, count) VALUES (?, ?, ?, 1)
     ON CONFLICT (bucket, ip_hash, window) DO UPDATE SET count = count + 1 RETURNING count",
        )
        .bind(&[s(bucket), s(hash), n(window)])?
        .first::<Value>(None)
        .await?;
    if js_sys::Math::random() < 0.02 {
        db.prepare("DELETE FROM ip_counters WHERE bucket = ? AND window < ?").bind(&[s(bucket), n(window - 1)])?.run().await?;
    }
    let count = row.as_ref().and_then(|r| r["count"].as_f64()).unwrap_or(0.0) as i64;
    if count > limit {
        let retry = 1.max((((window + 1) * window_ms - now) as f64 / 1000.0).ceil() as i64);
        return Err(HttpError::new(429, code, message)
            .extra("retryAfter", Value::from(retry))
            .header("retry-after", retry.to_string()));
    }
    Ok(())
}

/// Checks applied at the edge before a register / join reaches its Durable Object (after the self-signature
/// was verified there). The `tokens` throttle runs in the Durable Object, after member authentication.
pub async fn guard_room_request(req: &Request, env: &Env, rest: &str) -> R<()> {
    if req.method() != worker::Method::Post {
        return Ok(());
    }
    if rest == "register" {
        let settings = global_settings(env).await?;
        if settings.get("registrations_open") == 0 {
            return Err(HttpError::new(403, "registrations_closed", "les nouvelles inscriptions sont fermées"));
        }
        throttle_ip(req, env, "register", settings.get("register_per_ip_day"), 86_400_000).await?;
        let db = env.d1("DB")?;
        let rooms = db.prepare("SELECT count(*) AS n FROM rooms").first::<Value>(None).await?;
        if rooms.and_then(|r| r["n"].as_i64()).unwrap_or(0) >= settings.get("max_rooms") {
            return Err(HttpError::new(503, "rooms_full", "capacité maximale du relais atteinte"));
        }
    } else if rest == "join" {
        let settings = global_settings(env).await?;
        throttle_ip(req, env, "join", settings.get("join_per_ip_hour"), 3_600_000).await?;
    }
    Ok(())
}
