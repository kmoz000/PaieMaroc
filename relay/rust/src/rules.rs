//! The "contract": roles, scopes, limits, input validation and responses (port of src/rules.ts).

use serde_json::{Map, Value};
use worker::{Headers, Response, ResponseBuilder};

pub mod limits {
    pub const JSON_BODY: usize = 512 * 1024;
    pub const BACKUP_BODY: usize = 32 * 1024 * 1024;
    pub const CIPHERTEXT: usize = 256 * 1024;
    pub const PAGE_BYTES: i64 = 1024 * 1024;
    pub const PAGE_EVENTS: i64 = 500;
    pub const DEFAULT_PAGE_EVENTS: i64 = 200;
    pub const CLOCK_SKEW_MS: i64 = 300_000;
    pub const EVENT_SKEW_MS: i64 = 600_000;
    pub const NONCE_TTL_MS: i64 = 600_000;
    pub const LABEL: usize = 80;
    pub const SEALED: usize = 1024;
    /// V3.11 sealed device invite (decoded bytes).
    pub const SEALED_INVITE: usize = 8 * 1024;
    pub const WRAP_BYTES: usize = 1181;
    pub const KEM_PUB_BYTES: usize = 1184;
    pub const PENDING_MEMBERS: i64 = 20;
    pub const ACTIVE_TOKENS: i64 = 50;
    pub const MEMBERS: i64 = 200;
    pub const POLICY_STATEMENTS: i64 = 200;
    pub const POLICY_ADMITTED: usize = 2000;
    pub const DEFAULT_TOKEN_TTL_S: i64 = 72 * 3600;
    pub const MAX_TOKEN_TTL_S: i64 = 30 * 24 * 3600;
    pub const MIN_TOKEN_TTL_S: i64 = 60;
    pub const MIN_BUCKET_BYTES: f64 = 1024.0 * 1024.0;
    pub const MIN_COST: f64 = 1024.0;
    pub const KEY_BACKUP_BYTES: usize = 16 * 1024;
    pub const WRAPS2: usize = 1000;
    // V3.1 signals
    pub const SIGNAL_CT: usize = 16 * 1024;
    pub const SIGNAL_SKEW_MS: i64 = 120_000;
    pub const SIGNAL_TTL_MS: i64 = 600_000;
    pub const SIGNALS_PER_ROOM: i64 = 500;
    pub const SIGNALS_PER_MINUTE: u32 = 120;
    // V3.7 long-poll
    pub const POLL_MAX_WAIT_S: i64 = 25;
    /// Largest body read to verify its signature (a signed body over the route limit still gets its 413).
    pub fn read_cap(rest: &str) -> usize {
        if rest.starts_with("backups/") {
            BACKUP_BODY + 1024 * 1024
        } else if rest == "keybackup" {
            4 * KEY_BACKUP_BYTES
        } else {
            2 * JSON_BODY
        }
    }
    // V3.8 app release proof. Same window as the member signature (CLOCK_SKEW_MS): every route that accepts a
    // proof also verifies a member (or throwaway) signature within 5 minutes and stores its nonce for
    // NONCE_TTL_MS = 2 × 5 minutes, so the wider window opens no replay. A poste further off learns the relay's
    // clock from the Date header of any answer, the silent 404 included.
    pub const APP_PROOF_SKEW_MS: i64 = CLOCK_SKEW_MS;
    /// Retry-After (seconds) of a 503 while D1 cannot be read.
    pub const UNAVAILABLE_RETRY_S: i64 = 5;
}

pub const DEFAULT_RATE_LIMIT_BPS: i64 = 100 * 1024;
pub const DEFAULT_TOKEN_MAX_USES: i64 = 3;
pub const MAIN_SITE: &str = "SITE-01";

pub fn is_role(v: &str) -> bool {
    matches!(v, "owner" | "admin" | "paie" | "lecteur")
}
pub fn is_scope(v: &str) -> bool {
    matches!(v, "settings" | "payroll" | "attendance")
}
pub fn role_allows(role: &str, scope: &str) -> bool {
    match scope {
        "settings" => role == "owner" || role == "admin",
        "payroll" | "attendance" => role == "owner" || role == "admin" || role == "paie",
        _ => false,
    }
}
pub fn is_admin_role(role: &str) -> bool {
    role == "owner" || role == "admin"
}

/// ^[A-Z0-9][A-Z0-9_-]{0,31}$
pub fn is_site(s: &str) -> bool {
    let b = s.as_bytes();
    !b.is_empty()
        && b.len() <= 32
        && (b[0].is_ascii_uppercase() || b[0].is_ascii_digit())
        && b.iter().all(|c| c.is_ascii_uppercase() || c.is_ascii_digit() || *c == b'_' || *c == b'-')
}

/// "*" or a sorted, comma-joined list of unique site ids.
pub fn is_sites(v: &str) -> bool {
    if v == "*" {
        return true;
    }
    if v.encode_utf16().count() > 512 {
        return false;
    }
    let parts: Vec<&str> = v.split(',').collect();
    for (i, part) in parts.iter().enumerate() {
        if !is_site(part) || (i > 0 && parts[i - 1] >= *part) {
            return false;
        }
    }
    true
}

pub fn sites_subset(inner: &str, outer: &str) -> bool {
    if outer == "*" {
        return true;
    }
    if inner == "*" {
        return false;
    }
    let allowed: Vec<&str> = outer.split(',').collect();
    inner.split(',').all(|s| allowed.contains(&s))
}

/// PROTOCOL.md §4 grant rules.
pub fn can_grant(issuer_role: &str, issuer_sites: &str, role: &str, sites: &str) -> bool {
    match role {
        "admin" if issuer_role != "owner" => return false,
        "admin" => {}
        "paie" | "lecteur" if !is_admin_role(issuer_role) => return false,
        "paie" | "lecteur" => {}
        _ => return false,
    }
    sites_subset(sites, issuer_sites)
}

pub fn is_grant_kind(v: &str) -> bool {
    v == "clone" || v == "branch"
}
pub fn is_domain(v: &str) -> bool {
    v == "*" || v == "@all" || is_site(v)
}
pub fn covers_domain(sites: &str, domain: &str) -> bool {
    if domain == "@all" {
        return sites == "*";
    }
    if domain == "*" || sites == "*" {
        return true;
    }
    sites.split(',').any(|s| s == domain)
}
pub fn is_branch_sites(sites: &str) -> bool {
    sites != "*" && !sites.split(',').any(|s| s == MAIN_SITE)
}

/// V2.2 per-room limit ranges, in the order of the TypeScript LIMIT_RANGES.
pub const LIMIT_RANGES: [(&str, i64, i64); 3] =
    [("maxClonesPerSite", 1, 1000), ("maxBranchSites", 0, 1000), ("maxUsersPerInstallation", 1, 10_000)];

fn is_lower_hex(s: &str, n: usize) -> bool {
    s.len() == n && s.bytes().all(|c| c.is_ascii_digit() || (b'a'..=b'f').contains(&c))
}
pub fn is_room_id(s: &str) -> bool {
    is_lower_hex(s, 32)
}
pub fn is_kid(s: &str) -> bool {
    is_lower_hex(s, 32)
}
pub fn is_hash(s: &str) -> bool {
    is_lower_hex(s, 64)
}
fn is_b64_chars(s: &str, n: usize) -> bool {
    s.len() == n && s.bytes().all(|c| c.is_ascii_alphanumeric() || c == b'-' || c == b'_')
}
pub fn is_token_id(s: &str) -> bool {
    is_b64_chars(s, 22)
}
pub fn is_nonce(s: &str) -> bool {
    is_b64_chars(s, 22)
}
/// ^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$
pub fn is_backup_name(s: &str) -> bool {
    let b = s.as_bytes();
    !b.is_empty()
        && b.len() <= 64
        && b[0].is_ascii_alphanumeric()
        && b.iter().all(|c| c.is_ascii_alphanumeric() || matches!(c, b'.' | b'_' | b'-'))
}
/// ^[0-9]{1,16}$
pub fn is_ts_header(s: &str) -> bool {
    !s.is_empty() && s.len() <= 16 && s.bytes().all(|c| c.is_ascii_digit())
}

/// Printable text only (no control characters), at most 80 UTF-16 units as in JavaScript.
pub fn is_label(v: &Value) -> bool {
    match v.as_str() {
        Some(s) => s.encode_utf16().count() <= limits::LABEL && !s.chars().any(|c| (c as u32) < 0x20 || c as u32 == 0x7f),
        None => false,
    }
}

const MAX_SAFE: f64 = 9_007_199_254_740_991.0;

/// JavaScript `Number.isSafeInteger(v) && v >= min && v <= max` on a JSON value.
pub fn as_int(v: Option<&Value>, min: f64, max: f64) -> Option<i64> {
    let n = v?.as_f64()?;
    if n.fract() != 0.0 || n.abs() > MAX_SAFE || n < min || n > max {
        return None;
    }
    Some(n as i64)
}

/// `String(value ?? "")` of JavaScript for the shapes a JSON body can carry.
pub fn js_string(v: Option<&Value>) -> String {
    match v {
        None | Some(Value::Null) => String::new(),
        Some(Value::String(s)) => s.clone(),
        Some(Value::Bool(b)) => b.to_string(),
        Some(Value::Number(n)) => js_number(n.as_f64().unwrap_or(0.0)),
        Some(Value::Array(a)) => a.iter().map(|x| if x.is_null() { String::new() } else { js_string(Some(x)) }).collect::<Vec<_>>().join(","),
        Some(Value::Object(_)) => "[object Object]".into(),
    }
}

pub fn js_number(n: f64) -> String {
    if n.fract() == 0.0 && n.abs() < 1e21 {
        format!("{}", n as i128)
    } else {
        format!("{n}")
    }
}

/// A `key !== undefined` check: present in the object, even as null.
pub fn has(o: &Map<String, Value>, key: &str) -> bool {
    o.contains_key(key)
}

/// Token bucket capacity for a given rate.
pub fn bucket_capacity(rate_bps: f64) -> f64 {
    (rate_bps * 5.0).max(limits::MIN_BUCKET_BYTES)
}

// ----------------------------------------------------------------- errors

#[derive(Debug)]
pub struct HttpError {
    pub status: u16,
    pub code: &'static str,
    pub message: String,
    pub extra: Vec<(&'static str, Value)>,
    pub headers: Vec<(&'static str, String)>,
}

impl HttpError {
    pub fn new(status: u16, code: &'static str, message: impl Into<String>) -> Self {
        Self { status, code, message: message.into(), extra: vec![], headers: vec![] }
    }
    pub fn extra(mut self, key: &'static str, v: Value) -> Self {
        self.extra.push((key, v));
        self
    }
    pub fn header(mut self, key: &'static str, v: String) -> Self {
        self.headers.push((key, v));
        self
    }
    pub fn internal() -> Self {
        Self::new(500, "internal", "erreur interne du relais")
    }
    pub fn to_response(&self) -> Response {
        let mut body = Map::new();
        body.insert("error".into(), Value::from(self.code));
        body.insert("message".into(), Value::from(self.message.clone()));
        for (k, v) in &self.extra {
            body.insert((*k).into(), v.clone());
        }
        let headers: Vec<(&str, &str)> = self.headers.iter().map(|(k, v)| (*k, v.as_str())).collect();
        json_with(&Value::Object(body), self.status, &headers)
    }
}

impl From<worker::Error> for HttpError {
    fn from(err: worker::Error) -> Self {
        worker::console_error!("relay internal error: {err}");
        HttpError::internal()
    }
}
impl From<serde_json::Error> for HttpError {
    fn from(err: serde_json::Error) -> Self {
        worker::console_error!("relay internal error: {err}");
        HttpError::internal()
    }
}

pub type R<T> = std::result::Result<T, HttpError>;

pub fn bad_request(message: impl Into<String>) -> HttpError {
    HttpError::new(400, "bad_request", message)
}

// -------------------------------------------------------------- responses

pub fn json_with(data: &Value, status: u16, extra: &[(&str, &str)]) -> Response {
    let headers = Headers::new();
    let _ = headers.set("content-type", "application/json; charset=utf-8");
    let _ = headers.set("cache-control", "no-store");
    let _ = headers.set("x-content-type-options", "nosniff");
    for (k, v) in extra {
        let _ = headers.set(k, v);
    }
    ResponseBuilder::new()
        .with_status(status)
        .with_headers(headers)
        .fixed(serde_json::to_vec(data).unwrap_or_default())
}

pub fn json(data: Value) -> R<Response> {
    Ok(json_with(&data, 200, &[]))
}
pub fn json_status(data: Value, status: u16) -> R<Response> {
    Ok(json_with(&data, status, &[]))
}

/// V3.6: the one answer to anything that is not a verified protocol request: 404, empty body, no header but
/// `date` (which the Cloudflare edge adds to every answer anyway; clients learn the relay's clock from it).
pub fn silent() -> Response {
    let headers = Headers::new();
    let _ = headers.set("date", &http_date());
    ResponseBuilder::new().with_status(404).with_headers(headers).empty()
}

/// The current time as an HTTP-date (IMF-fixdate, e.g. "Tue, 22 Dec 2026 10:00:00 GMT").
pub fn http_date() -> String {
    js_sys::Date::new_0().to_utc_string().into()
}

/// Sets `date` on a response we build (fetched responses have immutable headers: the error is ignored; the
/// Durable Object already dated them). A WebSocket upgrade is left alone.
pub fn with_date(mut res: Response) -> Response {
    if res.status_code() != 101 {
        let _ = res.headers_mut().set("date", &http_date());
    }
    res
}

/// 503 while the relay cannot read D1 (retryable; never the silent 404, which clients read as « relais injoignable »).
pub fn unavailable() -> HttpError {
    HttpError::new(503, "unavailable", "relais momentanément indisponible, réessayez")
        .extra("retryAfter", Value::from(limits::UNAVAILABLE_RETRY_S))
        .header("retry-after", limits::UNAVAILABLE_RETRY_S.to_string())
}

/// JSON.parse of a UTF-8 body (a leading BOM is dropped, as TextDecoder does).
pub fn parse_json(bytes: &[u8]) -> R<Value> {
    let bytes = bytes.strip_prefix(b"\xEF\xBB\xBF").unwrap_or(bytes);
    let text = std::str::from_utf8(bytes).map_err(|_| HttpError::new(400, "bad_json", "corps JSON invalide"))?;
    serde_json::from_str(text).map_err(|_| HttpError::new(400, "bad_json", "corps JSON invalide"))
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn sites_and_grants() {
        assert!(is_sites("*"));
        assert!(is_sites("A1,B2"));
        assert!(!is_sites("B2,A1"));
        assert!(!is_sites("A1,A1"));
        assert!(!is_sites("a1"));
        assert!(can_grant("owner", "*", "admin", "A1"));
        assert!(!can_grant("admin", "*", "admin", "A1"));
        assert!(can_grant("admin", "A1,B1", "paie", "A1"));
        assert!(!can_grant("admin", "A1", "paie", "*"));
        assert!(covers_domain("*", "@all"));
        assert!(!covers_domain("A1", "@all"));
        assert!(covers_domain("A1", "*"));
        assert!(!is_branch_sites("SITE-01,SITE-02"));
    }

    #[test]
    fn ints_and_labels() {
        assert_eq!(as_int(Some(&json!(1.0)), 0.0, 5.0), Some(1));
        assert_eq!(as_int(Some(&json!(1.5)), 0.0, 5.0), None);
        assert_eq!(as_int(Some(&json!("1")), 0.0, 5.0), None);
        assert_eq!(as_int(Some(&json!(9007199254740992u64)), 0.0, 1e300), None);
        assert!(is_label(&json!("Société")));
        assert!(!is_label(&json!("a\u{7f}")));
        assert!(is_label(&json!("é".repeat(80))));
        assert!(!is_label(&json!("😀".repeat(41))));
        assert_eq!(js_string(Some(&json!(12))), "12");
        assert_eq!(js_string(None), "");
    }
}
