//! V3.8 app release proof: every request may carry `x-radex-app` (release kid) and `x-radex-app-proof`, an Ed25519
//! signature by the release key embedded in an official app build. Verified at the edge before the member
//! signature; required once the operator turns `app_proof_required` on. Release public keys live in D1
//! (`app_releases`), cached per isolate for a short time; the last good cache
//! is served while D1 cannot be read, and a 503 (never the silent 404) answers when there is none.

use crate::crypto::{kid_of, sha256_hex, unb64, verify_ed25519};
use crate::limits::{global_settings, now};
use crate::rules::{is_kid, is_nonce, is_ts_header, limits, R};
use serde_json::Value;
use std::cell::RefCell;
use std::collections::HashMap;
use worker::{Env, Request, Url};

const CACHE_MS: i64 = 30_000;
/// After a failed reload the last good cache is served and D1 is tried again this much later.
const RETRY_MS: i64 = 5_000;

struct Cache {
    at: i64,
    retry_at: i64,
    required: bool,
    releases: HashMap<String, Vec<u8>>,
}

thread_local! {
    static CACHE: RefCell<Option<Cache>> = const { RefCell::new(None) };
}

/// D1 could not be read and no good cache exists: the caller answers 503 (retryable), never the silent 404.
pub struct Unavailable;

/// Marks the isolate cache stale (operator changes in this isolate apply at once; others within 30 s). `hard`
/// drops it instead (a deactivated release must not be served from a stale cache: fail closed with a 503).
pub fn invalidate(hard: bool) {
    CACHE.with(|c| {
        let mut c = c.borrow_mut();
        if hard {
            *c = None;
        } else if let Some(cache) = c.as_mut() {
            cache.at = i64::MIN / 2;
            cache.retry_at = 0;
        }
    });
}

async fn read(env: &Env) -> R<(bool, HashMap<String, Vec<u8>>)> {
    let required = global_settings(env).await?.get("app_proof_required") == 1;
    // Before migration 0004 the table does not exist: no release is known (and no proof is required). Any other
    // error is a failed read (an empty list would deny every proof for 30 s).
    let rows = match env.d1("DB")?.prepare("SELECT kid, pub FROM app_releases WHERE active = 1").all().await {
        Ok(result) => result.results::<Value>()?,
        Err(e) if e.to_string().contains("no such table") => vec![],
        Err(e) => return Err(e.into()),
    };
    let mut releases = HashMap::new();
    for row in rows {
        if let (Some(kid), Some(pk)) = (row["kid"].as_str(), row["pub"].as_str().and_then(unb64)) {
            releases.insert(kid.to_string(), pk);
        }
    }
    Ok((required, releases))
}

/// Fresh cache, or a reload; on a failed reload the last good cache keeps serving (retried every 5 s).
async fn load(env: &Env) -> std::result::Result<(), Unavailable> {
    let t = now();
    let usable = CACHE.with(|c| c.borrow().as_ref().map(|c| t - c.at < CACHE_MS || t < c.retry_at));
    if usable == Some(true) {
        return Ok(());
    }
    match read(env).await {
        Ok((required, releases)) => {
            CACHE.with(|c| *c.borrow_mut() = Some(Cache { at: now(), retry_at: 0, required, releases }));
            Ok(())
        }
        Err(e) => {
            worker::console_error!("app release cache reload failed ({}): serving the last good cache if any", e.message);
            CACHE.with(|c| match c.borrow_mut().as_mut() {
                Some(cache) => {
                    cache.retry_at = now() + RETRY_MS;
                    Ok(())
                }
                None => Err(Unavailable),
            })
        }
    }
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
pub async fn check(req: &Request, env: &Env, url: &Url, body: &[u8]) -> std::result::Result<bool, Unavailable> {
    let h = req.headers();
    let get = |name: &str| h.get(name).ok().flatten().unwrap_or_default();
    let app = get("x-radex-app");
    let proof = get("x-radex-app-proof");
    load(env).await?;
    if app.is_empty() && proof.is_empty() {
        return Ok(!CACHE.with(|c| c.borrow().as_ref().is_some_and(|c| c.required)));
    }
    let ts = get("x-paie-ts");
    let nonce = get("x-paie-nonce");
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
