//! V3.8 app release proof: every request may carry `x-radex-app` (release kid) and `x-radex-app-proof`, an Ed25519
//! signature by the release key embedded in an official app build. Verified at the edge before the member
//! signature; required once the operator turns `app_proof_required` on. Release public keys live in D1
//! (`app_releases`), cached per isolate for a short time.

use crate::crypto::{kid_of, sha256_hex, unb64, verify_ed25519};
use crate::limits::{global_settings, now};
use crate::rules::{is_kid, is_nonce, is_ts_header, limits, R};
use serde_json::Value;
use std::cell::RefCell;
use std::collections::HashMap;
use worker::{Env, Request, Url};

const CACHE_MS: i64 = 30_000;

struct Cache {
    at: i64,
    required: bool,
    releases: HashMap<String, Vec<u8>>,
}

thread_local! {
    static CACHE: RefCell<Option<Cache>> = const { RefCell::new(None) };
}

/// Drops the isolate cache (operator changes in this isolate apply at once; others within 30 s).
pub fn invalidate() {
    CACHE.with(|c| *c.borrow_mut() = None);
}

async fn load(env: &Env) -> R<()> {
    let fresh = CACHE.with(|c| c.borrow().as_ref().is_some_and(|c| now() - c.at < CACHE_MS));
    if fresh {
        return Ok(());
    }
    let required = global_settings(env).await?.get("app_proof_required") == 1;
    // Before migration 0004 the table does not exist: no release is known (and no proof is required).
    let rows = match env.d1("DB")?.prepare("SELECT kid, pub FROM app_releases WHERE active = 1").all().await {
        Ok(result) => result.results::<Value>()?,
        Err(_) => vec![],
    };
    let mut releases = HashMap::new();
    for row in rows {
        if let (Some(kid), Some(pk)) = (row["kid"].as_str(), row["pub"].as_str().and_then(unb64)) {
            releases.insert(kid.to_string(), pk);
        }
    }
    CACHE.with(|c| *c.borrow_mut() = Some(Cache { at: now(), required, releases }));
    Ok(())
}

/// The URL authority as the client addressed it ("host" or "host:port").
pub fn host_of(url: &Url) -> String {
    match (url.host_str(), url.port()) {
        (Some(h), Some(p)) => format!("{h}:{p}"),
        (Some(h), None) => h.to_string(),
        _ => String::new(),
    }
}

#[allow(clippy::too_many_arguments)]
pub fn canonical_app(release_kid: &str, method: &str, host: &str, path_query: &str, ts: &str, nonce: &str, body_hash: &str) -> String {
    format!("PAIE-APP-v1\n{release_kid}\n{method}\n{host}\n{path_query}\n{ts}\n{nonce}\n{body_hash}")
}

/// Whether the request passes the app gate. With no proof headers: allowed unless the proof is required.
/// A present proof is always verified. Never says why (the caller answers the silent 404).
pub async fn check(req: &Request, env: &Env, url: &Url, body: &[u8]) -> R<bool> {
    let h = req.headers();
    let app = h.get("x-radex-app")?.unwrap_or_default();
    let proof = h.get("x-radex-app-proof")?.unwrap_or_default();
    load(env).await?;
    if app.is_empty() && proof.is_empty() {
        return Ok(!CACHE.with(|c| c.borrow().as_ref().is_some_and(|c| c.required)));
    }
    let ts = h.get("x-paie-ts")?.unwrap_or_default();
    let nonce = h.get("x-paie-nonce")?.unwrap_or_default();
    let Some(sig) = unb64(&proof).filter(|s| s.len() == 64) else { return Ok(false) };
    if !is_kid(&app) || !is_ts_header(&ts) || !is_nonce(&nonce) {
        return Ok(false);
    }
    if (now() - ts.parse::<i64>().unwrap_or(0)).abs() > limits::APP_PROOF_SKEW_MS {
        return Ok(false);
    }
    let Some(pk) = CACHE.with(|c| c.borrow().as_ref().and_then(|c| c.releases.get(&app).cloned())) else { return Ok(false) };
    let path_query = match url.query() {
        Some(q) if !q.is_empty() => format!("{}?{q}", url.path()),
        _ => url.path().to_string(),
    };
    let canonical = canonical_app(&app, &req.method().to_string(), &host_of(url), &path_query, &ts, &nonce, &sha256_hex(body));
    Ok(kid_of(&pk) == app && verify_ed25519(&pk, &canonical, &sig))
}
