//! One Durable Object per room (port of src/room.ts): serialises the chain and holds membership. The SQLite
//! schema (tables, columns, semantics) is the TypeScript one, so rooms created by the TypeScript relay are read
//! as they are; v3 only adds the `signals` table. Every handler runs synchronously between its storage reads and
//! writes (Ed25519 is synchronous here), so no request can interleave inside a check-then-write section.

use crate::crypto::*;
use crate::limits::{self as lim, global_settings, n as jn, now, s as js};
use crate::rules::{limits as L, *};
use futures_channel::oneshot;
use futures_util::future::select;
use serde::de::DeserializeOwned;
use serde::Deserialize;
use serde_json::{json, Map, Value};
use std::cell::{Cell, RefCell};
use std::collections::{BTreeSet, HashMap, HashSet};
use std::time::Duration;
use wasm_bindgen::{closure::Closure, JsCast, JsValue};
use worker::*;

/// V3.10: a signal cursor at or above this is a 0.5.x `ts` cursor (ms since 1970), below it a relay seq.
const LEGACY_SIGNAL_CURSOR: i64 = 1_000_000_000_000;

/// How long a POST /events `bid` is remembered (V3.10).
const BID_TTL_MS: i64 = 86_400_000;

const GENESIS: &str = "0000000000000000000000000000000000000000000000000000000000000000";

pub const SCHEMA: &str = "
CREATE TABLE IF NOT EXISTS room (
  id TEXT PRIMARY KEY, salt TEXT NOT NULL, owner_kid TEXT NOT NULL, label TEXT NOT NULL,
  created_at INTEGER NOT NULL, epoch INTEGER NOT NULL, head_seq INTEGER NOT NULL, head_hash TEXT NOT NULL,
  rate_limit_bps INTEGER NOT NULL, token_max_uses INTEGER NOT NULL, backup_enabled INTEGER NOT NULL,
  backup_quota_bytes INTEGER NOT NULL, backup_used_bytes INTEGER NOT NULL, suspended INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS members (
  kid TEXT PRIMARY KEY, label TEXT NOT NULL, role TEXT NOT NULL, sites TEXT NOT NULL, status TEXT NOT NULL,
  sig_pub TEXT NOT NULL, x_pub TEXT NOT NULL, kem_pub TEXT NOT NULL, issuer TEXT NOT NULL DEFAULT '',
  iat INTEGER NOT NULL DEFAULT 0, claim_sig TEXT NOT NULL DEFAULT '', token_id TEXT NOT NULL DEFAULT '',
  join_mac TEXT NOT NULL DEFAULT '', joined_at INTEGER NOT NULL, last_seen_at INTEGER NOT NULL DEFAULT 0,
  revoked_by TEXT NOT NULL DEFAULT '', revoke_after INTEGER NOT NULL DEFAULT 0, revoke_ts INTEGER NOT NULL DEFAULT 0,
  revoke_sig TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS tokens (
  id TEXT PRIMARY KEY, secret_hash TEXT NOT NULL, role TEXT NOT NULL, sites TEXT NOT NULL,
  max_uses INTEGER NOT NULL, uses INTEGER NOT NULL DEFAULT 0, expires_at INTEGER NOT NULL,
  created_by TEXT NOT NULL, created_at INTEGER NOT NULL, revoked INTEGER NOT NULL DEFAULT 0,
  sealed TEXT NOT NULL, sealed_epoch INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS wraps (
  epoch INTEGER NOT NULL, kid TEXT NOT NULL, wrap TEXT NOT NULL, by TEXT NOT NULL, sig TEXT NOT NULL,
  PRIMARY KEY (epoch, kid));
CREATE TABLE IF NOT EXISTS events (
  seq INTEGER PRIMARY KEY, prev TEXT NOT NULL, author TEXT NOT NULL, ts INTEGER NOT NULL, epoch INTEGER NOT NULL,
  scope TEXT NOT NULL, ct TEXT NOT NULL, sig TEXT NOT NULL, hash TEXT NOT NULL, size INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS nonces (nonce TEXT PRIMARY KEY, exp INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS nonces_exp ON nonces(exp);
CREATE TABLE IF NOT EXISTS backups (
  name TEXT PRIMARY KEY, size INTEGER NOT NULL, created_at INTEGER NOT NULL, created_by TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS policy (
  name TEXT PRIMARY KEY, value TEXT NOT NULL, ts INTEGER NOT NULL, sig TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS policy_chain (
  seq INTEGER PRIMARY KEY, prev TEXT NOT NULL, name TEXT NOT NULL, value TEXT NOT NULL, ts INTEGER NOT NULL,
  admitted TEXT NOT NULL, sig TEXT NOT NULL, hash TEXT NOT NULL);
";

/// v2 key wraps: one per (epoch, domain, recipient). v1 rooms keep the `wraps` table.
const SCHEMA_V2: &str = "
CREATE TABLE IF NOT EXISTS wraps2 (
  epoch INTEGER NOT NULL, domain TEXT NOT NULL, kid TEXT NOT NULL, wrap TEXT NOT NULL, by TEXT NOT NULL, sig TEXT NOT NULL,
  PRIMARY KEY (epoch, domain, kid));
";

/// V3.1 signals: ephemeral, never part of the chain nor of backups.
const SCHEMA_V3: &str = "
CREATE TABLE IF NOT EXISTS signals (
  id TEXT PRIMARY KEY, sender TEXT NOT NULL, recipient TEXT NOT NULL, kind TEXT NOT NULL, ts INTEGER NOT NULL,
  epoch INTEGER NOT NULL, domain TEXT NOT NULL, ct TEXT NOT NULL, sig TEXT NOT NULL, received_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS signals_expires ON signals(expires_at);
CREATE TABLE IF NOT EXISTS presence (
  kid TEXT PRIMARY KEY, state INTEGER NOT NULL, view TEXT NOT NULL, at INTEGER NOT NULL);
";

/// V3.10: idempotent POST /events (`bid` per author, kept 24 h) and the D1 mirror outbox (written in the same
/// transaction as the change it mirrors, flushed after the answer is decided, retried by the alarm).
const SCHEMA_V4: &str = "
CREATE TABLE IF NOT EXISTS event_bids (
  kid TEXT NOT NULL, bid TEXT NOT NULL, seq INTEGER NOT NULL, at INTEGER NOT NULL, PRIMARY KEY (kid, bid));
CREATE INDEX IF NOT EXISTS event_bids_at ON event_bids(at);
CREATE TABLE IF NOT EXISTS authorizations (
  device_id TEXT PRIMARY KEY, kid TEXT NOT NULL, sig_pub TEXT NOT NULL, x_pub TEXT NOT NULL, kem_pub TEXT NOT NULL,
  role TEXT NOT NULL, sites TEXT NOT NULL, kind TEXT NOT NULL, iat INTEGER NOT NULL, claim_sig TEXT NOT NULL,
  issuer TEXT NOT NULL, wraps TEXT NOT NULL, sealed TEXT NOT NULL, status TEXT NOT NULL, at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS mirror_outbox (
  id INTEGER PRIMARY KEY AUTOINCREMENT, query TEXT NOT NULL, args TEXT NOT NULL, at INTEGER NOT NULL);
";

/// Columns added after v1 rooms already existed (CREATE TABLE IF NOT EXISTS does not add them to live objects).
const UPGRADES: [(&str, &str, &str); 9] = [
    ("room", "protocol", "INTEGER NOT NULL DEFAULT 1"),
    ("room", "max_clones_per_site", "INTEGER NOT NULL DEFAULT 5"),
    ("room", "max_branch_sites", "INTEGER NOT NULL DEFAULT 3"),
    ("room", "max_users_per_installation", "INTEGER NOT NULL DEFAULT 10"),
    ("members", "kind", "TEXT NOT NULL DEFAULT ''"),
    ("tokens", "kind", "TEXT NOT NULL DEFAULT ''"),
    ("events", "domain", "TEXT NOT NULL DEFAULT ''"),
    // V3.10: server-assigned signal order (the signed `ts` is the sender's clock and cannot be a cursor).
    ("room", "signal_seq", "INTEGER NOT NULL DEFAULT 0"),
    ("signals", "seq", "INTEGER NOT NULL DEFAULT 0"),
];

pub fn upgrade_schema(sql: &SqlStorage) -> Result<()> {
    sql.exec(SCHEMA, None)?;
    sql.exec(SCHEMA_V2, None)?;
    sql.exec(SCHEMA_V3, None)?;
    sql.exec(SCHEMA_V4, None)?;
    let mut columns: HashMap<&str, HashSet<String>> = HashMap::new();
    for (table, column, definition) in UPGRADES {
        if !columns.contains_key(table) {
            let rows: Vec<Value> = sql.exec(&format!("PRAGMA table_info({table})"), None)?.to_array()?;
            columns.insert(table, rows.iter().filter_map(|r| r["name"].as_str().map(String::from)).collect());
        }
        let names = columns.get_mut(table).unwrap();
        if !names.contains(column) {
            sql.exec(&format!("ALTER TABLE {table} ADD COLUMN {column} {definition}"), None)?;
            names.insert(column.to_string());
            if (table, column) == ("signals", "seq") {
                // Signals stored before V3.10 get their insertion order; the room counter continues after them.
                sql.exec("UPDATE signals SET seq = rowid", None)?;
                sql.exec("UPDATE room SET signal_seq = (SELECT coalesce(max(seq), 0) FROM signals)", None)?;
            }
        }
    }
    Ok(())
}

#[derive(Deserialize, Clone, Debug)]
struct RoomRow {
    id: String,
    salt: String,
    owner_kid: String,
    label: String,
    epoch: i64,
    head_seq: i64,
    head_hash: String,
    rate_limit_bps: i64,
    token_max_uses: i64,
    backup_enabled: i64,
    backup_quota_bytes: i64,
    backup_used_bytes: i64,
    suspended: i64,
    protocol: i64,
    max_clones_per_site: i64,
    max_branch_sites: i64,
    max_users_per_installation: i64,
}

#[derive(Deserialize, Clone, Debug)]
struct MemberRow {
    kid: String,
    label: String,
    role: String,
    sites: String,
    status: String,
    sig_pub: String,
    x_pub: String,
    kem_pub: String,
    issuer: String,
    iat: i64,
    claim_sig: String,
    token_id: String,
    join_mac: String,
    joined_at: i64,
    last_seen_at: i64,
    revoked_by: String,
    revoke_after: i64,
    revoke_ts: i64,
    revoke_sig: String,
    kind: String,
}

struct MemberKeys {
    sig_pub: Vec<u8>,
    x_pub: Vec<u8>,
    kem_pub: Vec<u8>,
    label: String,
}

#[derive(Clone)]
struct Wrap2 {
    epoch: i64,
    domain: String,
    kid: String,
    wrap: String,
    sig: String,
}

struct Wrap1 {
    epoch: i64,
    kid: String,
    wrap: String,
    sig: String,
}

macro_rules! a {
    () => { None::<Vec<SqlStorageValue>> };
    ($($x:expr),+ $(,)?) => { Some(vec![$(SqlStorageValue::from($x)),+]) };
}

/// Which handler a request is for (resolved before authentication: anything else is the silent 404).
#[derive(Clone, PartialEq, Debug)]
enum Route {
    Register,
    Join,
    State,
    Keys,
    Health,
    Ws,
    PostEvent,
    GetEvents,
    Rekey,
    Wraps,
    KeyBackup,
    Policy,
    PostToken,
    GetTokens,
    RevokeToken(String),
    Member(String, String),
    ListBackups,
    Backup(String),
    PostSignal,
    GetSignals,
    Poll,
    Batch,
    DevicesNearby,
    DeviceLookup(String),
    Device(String, String),
}

fn route_of(method: &Method, rest: &str) -> Option<Route> {
    use Method::*;
    let r = match (method, rest) {
        (Post, "register") => Route::Register,
        (Post, "join") => Route::Join,
        (Get, "state") => Route::State,
        (Get, "keys") => Route::Keys,
        (Get, "health") => Route::Health,
        (Get, "ws") => Route::Ws,
        (Post, "events") => Route::PostEvent,
        (Get, "events") => Route::GetEvents,
        (Post, "keys") => Route::Rekey,
        (Post, "wraps") => Route::Wraps,
        (Put, "keybackup") | (Delete, "keybackup") => Route::KeyBackup,
        (Post, "policy") => Route::Policy,
        (Post, "tokens") => Route::PostToken,
        (Get, "tokens") => Route::GetTokens,
        (Get, "backups") => Route::ListBackups,
        (Post, "signals") => Route::PostSignal,
        (Get, "signals") => Route::GetSignals,
        (Get, "poll") => Route::Poll,
        (Post, "batch") => Route::Batch,
        (Get, "devices") => Route::DevicesNearby,
        _ => {
            if let Some(d) = rest.strip_prefix("devices/") {
                return match (method, d.split_once('/')) {
                    (Get, None) if crate::devices::is_device_id(d) => Some(Route::DeviceLookup(d.to_string())),
                    (Post, Some((id, action))) if crate::devices::is_device_id(id) && matches!(action, "authorize" | "revoke") => {
                        Some(Route::Device(id.to_string(), action.to_string()))
                    }
                    _ => None,
                };
            }
            if let Some(id) = rest.strip_prefix("tokens/") {
                if *method == Delete && is_token_id(id) {
                    return Some(Route::RevokeToken(id.to_string()));
                }
                return None;
            }
            if let Some(m) = rest.strip_prefix("members/") {
                let (kid, action) = m.split_once('/')?;
                if *method == Post && is_kid(kid) && matches!(action, "admit" | "revoke" | "regrant") {
                    return Some(Route::Member(kid.to_string(), action.to_string()));
                }
                return None;
            }
            if let Some(name) = rest.strip_prefix("backups/") {
                if !name.is_empty() && !name.contains('/') && matches!(method, Put | Get | Delete) {
                    return Some(Route::Backup(name.to_string()));
                }
            }
            return None;
        }
    };
    Some(r)
}

/// JavaScript `Number(text)` for query parameters (empty = 0, surrounding whitespace ignored).
fn js_number_of(text: &str) -> f64 {
    let t = text.trim();
    if t.is_empty() {
        return 0.0;
    }
    let radix = |p: &str, r: u32| t.strip_prefix(p).or_else(|| t.strip_prefix(&p.to_uppercase())).map(|d| i64::from_str_radix(d, r).map(|v| v as f64).unwrap_or(f64::NAN));
    if let Some(v) = radix("0x", 16).or_else(|| radix("0o", 8)).or_else(|| radix("0b", 2)) {
        return v;
    }
    if t.chars().any(|c| c.is_ascii_alphabetic() && !matches!(c, 'e' | 'E')) && t != "Infinity" && t != "-Infinity" && t != "+Infinity" {
        return f64::NAN;
    }
    t.parse::<f64>().unwrap_or(f64::NAN)
}

fn query_param(url: &Url, key: &str) -> Option<String> {
    url.query_pairs().find(|(k, _)| k == key).map(|(_, v)| v.into_owned())
}

/// `isInt(Number(param ?? default), min, max)`.
fn int_param(url: &Url, key: &str, default: i64, min: i64, max: i64) -> Option<i64> {
    let v = query_param(url, key).map(|t| js_number_of(&t)).unwrap_or(default as f64);
    as_int(serde_json::Number::from_f64(v).map(Value::Number).as_ref(), min as f64, max as f64)
}

/// Object key order of JavaScript: integer-like keys first (ascending), then insertion order.
fn js_object(entries: Vec<(String, Value)>) -> Value {
    let is_index = |k: &str| !k.is_empty() && k.bytes().all(|c| c.is_ascii_digit()) && (k == "0" || !k.starts_with('0')) && k.len() <= 10 && k.parse::<u64>().is_ok_and(|v| v < 4_294_967_295);
    let mut idx: Vec<&(String, Value)> = entries.iter().filter(|(k, _)| is_index(k)).collect();
    idx.sort_by_key(|(k, _)| k.parse::<u64>().unwrap());
    let mut m = Map::new();
    for (k, v) in idx {
        m.insert(k.clone(), v.clone());
    }
    for (k, v) in entries.iter().filter(|(k, _)| !is_index(k)) {
        m.insert(k.clone(), v.clone());
    }
    Value::Object(m)
}

fn protocol_mismatch(protocol: i64) -> HttpError {
    if protocol == 2 {
        HttpError::new(400, "protocol_mismatch", "ce groupe utilise le protocole v2 : mettez à jour l'application").extra("protocol", json!(2))
    } else {
        HttpError::new(400, "protocol_mismatch", "ce groupe utilise le protocole v1 : requête v2 refusée").extra("protocol", json!(1))
    }
}

fn has_domain(list: &[Value]) -> bool {
    list.iter().any(|item| item.as_object().is_some_and(|o| has(o, "domain")))
}

fn require_room_wide(m: &MemberRow) -> R<()> {
    if m.role != "owner" && !(m.role == "admin" && m.sites == "*") {
        return Err(HttpError::new(403, "forbidden", "réservé au propriétaire et aux administrateurs de tous les sites"));
    }
    Ok(())
}

/// Owner revokes anyone but itself; admins revoke paie/lecteur within their sites.
fn can_revoke(caller: &MemberRow, target: &MemberRow) -> bool {
    if target.role == "owner" {
        return false;
    }
    if caller.role == "owner" {
        return true;
    }
    caller.role == "admin" && (target.role == "paie" || target.role == "lecteur") && sites_subset(&target.sites, &caller.sites)
}

fn require_admin(m: &MemberRow) -> R<()> {
    if !is_admin_role(&m.role) {
        return Err(HttpError::new(403, "forbidden", "réservé au propriétaire et aux administrateurs"));
    }
    Ok(())
}

fn b64_field(o: &Map<String, Value>, key: &str) -> Option<Vec<u8>> {
    unb64(&js_string(o.get(key)))
}

fn parse_member_keys(value: Option<&Value>) -> R<MemberKeys> {
    let Some(o) = value.and_then(Value::as_object) else { return Err(bad_request("clés publiques manquantes")) };
    let sig_pub = b64_field(o, "sigPub").filter(|k| k.len() == 32);
    let x_pub = b64_field(o, "xPub").filter(|k| k.len() == 32);
    let kem_pub = b64_field(o, "kemPub").filter(|k| k.len() == L::KEM_PUB_BYTES);
    let (Some(sig_pub), Some(x_pub), Some(kem_pub)) = (sig_pub, x_pub, kem_pub) else {
        return Err(bad_request("clés publiques invalides"));
    };
    let label = match o.get("label") {
        None | Some(Value::Null) => Value::from(""),
        Some(v) => v.clone(),
    };
    if !is_label(&label) {
        return Err(bad_request("libellé invalide"));
    }
    Ok(MemberKeys { sig_pub, x_pub, kem_pub, label: label.as_str().unwrap().to_string() })
}

const KEY_BACKUP_FIELDS: [&str; 8] = ["v", "kdf", "t", "m", "p", "salt", "nonce", "ct"];

/// V2.6 blob `{v: 1, kdf: "argon2id", t, m, p, salt, nonce, ct}`; returns its normalised JSON.
fn parse_key_backup(input: &Value) -> R<String> {
    let Some(o) = input.as_object() else { return Err(bad_request("sauvegarde de clés invalide")) };
    for key in o.keys() {
        if !KEY_BACKUP_FIELDS.contains(&key.as_str()) {
            return Err(bad_request(format!("champ inconnu: {key}")));
        }
    }
    let bad = || bad_request("sauvegarde de clés invalide");
    let v = as_int(o.get("v"), 1.0, 1.0).ok_or_else(bad)?;
    if o.get("kdf").and_then(Value::as_str) != Some("argon2id") {
        return Err(bad());
    }
    let t = as_int(o.get("t"), 1.0, 100.0).ok_or_else(bad)?;
    let m = as_int(o.get("m"), 8.0, 4_294_967_296.0).ok_or_else(bad)?;
    let p = as_int(o.get("p"), 1.0, 255.0).ok_or_else(bad)?;
    let salt = o.get("salt").and_then(Value::as_str).ok_or_else(bad)?;
    let nonce = o.get("nonce").and_then(Value::as_str).ok_or_else(bad)?;
    let ct = o.get("ct").and_then(Value::as_str).ok_or_else(bad)?;
    let (Some(sb), Some(nb), Some(cb)) = (unb64(salt), unb64(nonce), unb64(ct)) else { return Err(bad()) };
    if sb.len() < 16 || sb.len() > 64 || nb.len() != 12 || cb.len() < 17 {
        return Err(bad());
    }
    Ok(json!({ "v": v, "kdf": "argon2id", "t": t, "m": m, "p": p, "salt": salt, "nonce": nonce, "ct": ct }).to_string())
}

/// `^(test|verify|keys)\.[a-z_.]{1,40}$`
fn is_signal_kind(kind: &str) -> bool {
    let Some((prefix, rest)) = kind.split_once('.') else { return false };
    matches!(prefix, "test" | "verify" | "keys") && (1..=40).contains(&rest.len()) && rest.bytes().all(|c| c.is_ascii_lowercase() || c == b'_' || c == b'.')
}

struct Waiter {
    kid: String,
    tx: oneshot::Sender<()>,
}

#[durable_object]
pub struct RoomDO {
    state: State,
    env: Env,
    sql: SqlStorage,
    buckets: RefCell<HashMap<String, (f64, f64)>>,
    seen_mirror: RefCell<HashMap<String, i64>>,
    waiters: RefCell<Vec<Waiter>>,
    /// Highest signal seq answered to each member by /poll or /signals: a 0.5.x client's `ts` cursor does not
    /// move past signals with an older `ts`, so readiness ignores what it was already given (no 1 s busy loop).
    delivered: RefCell<HashMap<String, i64>>,
    /// Single-flight flush of the D1 mirror outbox.
    flushing: Cell<bool>,
}

impl DurableObject for RoomDO {
    fn new(state: State, env: Env) -> Self {
        let sql = state.storage().sql();
        if let Err(e) = upgrade_schema(&sql) {
            console_error!("schema upgrade failed: {e}");
        }
        if let Ok(pair) = worker::worker_sys::WebSocketRequestResponsePair::new("ping", "pong") {
            state.set_websocket_auto_response(&pair);
        }
        Self {
            state,
            env,
            sql,
            buckets: RefCell::new(HashMap::new()),
            seen_mirror: RefCell::new(HashMap::new()),
            waiters: RefCell::new(Vec::new()),
            delivered: RefCell::new(HashMap::new()),
            flushing: Cell::new(false),
        }
    }

    async fn fetch(&self, req: Request) -> Result<Response> {
        let authed = Cell::new(false);
        let accepts_gzip = req.headers().get("accept-encoding").ok().flatten().is_some_and(|e| e.to_ascii_lowercase().contains("gzip"));
        Ok(with_date(match self.route(req, &authed).await {
            Ok(mut res) => {
                // V3.9: verified answers are gzipped by the runtime (native, outside the wasm CPU budget) when the
                // client accepts it; the silent 404 is never touched.
                let compressible = res.headers().get("content-type").ok().flatten().is_some_and(|t| t.starts_with("application/json") || t.starts_with(crate::binary::CONTENT_TYPE));
                if accepts_gzip && compressible && res.status_code() < 300 {
                    let _ = res.headers_mut().set("content-encoding", "gzip");
                }
                res
            }
            Err(e) if authed.get() => e.to_response(),
            Err(_) => silent(),
        }))
    }

    /// Retries the D1 mirror writes that failed after their change committed.
    async fn alarm(&self) -> Result<Response> {
        self.flush_mirror().await;
        Response::ok("")
    }

    async fn websocket_message(&self, ws: WebSocket, message: WebSocketIncomingMessage) -> Result<()> {
        // Clients only send "ping" (auto-answered). Anything else is ignored; oversized frames close the socket.
        let refuse = match &message {
            WebSocketIncomingMessage::String(s) => s.encode_utf16().count() > 1024,
            WebSocketIncomingMessage::Binary(_) => true,
        };
        if refuse {
            let _ = ws.close(Some(1009), Some("message refusé"));
        }
        Ok(())
    }

    async fn websocket_close(&self, ws: WebSocket, code: usize, _reason: String, _was_clean: bool) -> Result<()> {
        let _ = ws.close(Some(if code == 1005 { 1000 } else { code as u16 }), Some("bye"));
        Ok(())
    }

    async fn websocket_error(&self, _ws: WebSocket, _error: Error) -> Result<()> {
        Ok(())
    }
}

impl RoomDO {
    // ---------------------------------------------------------------- storage helpers

    fn q<T: DeserializeOwned>(&self, query: &str, args: Option<Vec<SqlStorageValue>>) -> R<Vec<T>> {
        Ok(self.sql.exec(query, args)?.to_array::<T>()?)
    }

    fn x(&self, query: &str, args: Option<Vec<SqlStorageValue>>) -> R<usize> {
        let cursor = self.sql.exec(query, args)?;
        let _ = cursor.to_array::<Value>();
        Ok(cursor.rows_written())
    }

    fn count(&self, query: &str, args: Option<Vec<SqlStorageValue>>) -> R<i64> {
        let rows: Vec<Value> = self.q(query, args)?;
        Ok(rows.first().and_then(|r| r["n"].as_i64()).unwrap_or(0))
    }

    /// `ctx.storage.transactionSync(fn)`: all writes of `f` commit together, or none if it fails.
    fn tx<T>(&self, f: impl FnOnce() -> R<T>) -> R<T> {
        let storage = self.state.storage();
        let raw: JsValue = storage.as_raw().into();
        let func = js_sys::Reflect::get(&raw, &JsValue::from_str("transactionSync"))
            .ok()
            .and_then(|f| f.dyn_into::<js_sys::Function>().ok());
        let Some(func) = func else {
            console_error!("storage.transactionSync unavailable");
            return Err(HttpError::internal());
        };
        let mut slot = Some(f);
        let mut out: Option<R<T>> = None;
        {
            let mut body = || -> bool {
                let r = (slot.take().expect("transaction body runs once"))();
                let ok = r.is_ok();
                out = Some(r);
                ok
            };
            let body: &mut dyn FnMut() -> bool = &mut body;
            // SAFETY: transactionSync calls the callback synchronously, before this block ends; the closure is
            // dropped right after the call, so the borrowed state never outlives this frame.
            let body: &'static mut dyn FnMut() -> bool = unsafe { std::mem::transmute(body) };
            let cb = Closure::<dyn FnMut() -> std::result::Result<JsValue, JsValue>>::new(move || {
                if body() {
                    Ok(JsValue::UNDEFINED)
                } else {
                    Err(JsValue::from_str("rollback"))
                }
            });
            let _ = func.call1(&raw, cb.as_ref().unchecked_ref());
            drop(cb);
        }
        out.unwrap_or_else(|| Err(HttpError::internal()))
    }

    fn room(&self) -> R<Option<RoomRow>> {
        Ok(self.q::<RoomRow>("SELECT * FROM room LIMIT 1", a!())?.into_iter().next())
    }

    fn member(&self, kid: &str) -> R<Option<MemberRow>> {
        Ok(self.q::<MemberRow>("SELECT * FROM members WHERE kid = ?", a!(kid))?.into_iter().next())
    }

    fn db(&self) -> R<D1Database> {
        Ok(self.env.d1("DB")?)
    }

    /// Fire-and-forget D1 write (analytics mirror), as ctx.waitUntil in the TypeScript relay.
    fn mirror(&self, query: &'static str, args: Vec<JsValue>) {
        let env = self.env.clone();
        self.state.wait_until(async move {
            if let Ok(db) = env.d1("DB") {
                if let Ok(stmt) = db.prepare(query).bind(&args) {
                    if let Err(e) = stmt.run().await {
                        console_error!("analytics mirror {e}");
                    }
                }
            }
        });
    }

    /// Queues a D1 mirror write. Call it inside the transaction of the change it mirrors: the write then exists
    /// exactly when the change does, and `flush_mirror` delivers it (in order) whenever D1 answers.
    fn outbox(&self, query: &str, args: Vec<Value>) -> R<()> {
        self.x("INSERT INTO mirror_outbox (query, args, at) VALUES (?, ?, ?)", a!(query, Value::Array(args).to_string(), now()))?;
        Ok(())
    }

    /// Sends the queued mirror writes to D1, oldest first; never fails the caller. On a D1 error the rest stays
    /// queued and the alarm retries in 30 s. Single-flight: a flush already running picks up new rows itself.
    /// Each queued statement is idempotent (an upsert of identity columns or an UPDATE to fixed values).
    async fn flush_mirror(&self) {
        if self.flushing.replace(true) {
            return;
        }
        let mut failed = false;
        loop {
            let rows: Vec<Value> = match self.q("SELECT id, query, args FROM mirror_outbox ORDER BY id LIMIT 1", a!()) {
                Ok(rows) => rows,
                Err(_) => break,
            };
            let Some(row) = rows.into_iter().next() else { break };
            let id = row["id"].as_i64().unwrap_or(0);
            let query = row["query"].as_str().unwrap_or_default().to_string();
            let args: Vec<JsValue> = serde_json::from_str::<Vec<Value>>(row["args"].as_str().unwrap_or("[]"))
                .unwrap_or_default()
                .iter()
                .map(|v| match v {
                    Value::Number(n) => JsValue::from_f64(n.as_f64().unwrap_or(0.0)),
                    Value::String(s) => JsValue::from_str(s),
                    _ => JsValue::NULL,
                })
                .collect();
            let sent = async {
                let db = self.env.d1("DB")?;
                db.prepare(&query).bind(&args)?.run().await
            };
            match sent.await {
                Ok(_) => {
                    let _ = self.x("DELETE FROM mirror_outbox WHERE id = ?", a!(id));
                }
                Err(e) => {
                    console_error!("D1 mirror write deferred (retried by the alarm): {e}");
                    failed = true;
                    break;
                }
            }
        }
        self.flushing.set(false);
        if failed {
            if let Err(e) = self.state.storage().set_alarm(30_000i64).await {
                console_error!("D1 mirror: alarm not set: {e}");
            }
        }
    }

    // ---------------------------------------------------------------- routing

    async fn route(&self, mut req: Request, authed: &Cell<bool>) -> R<Response> {
        let url = req.url()?;
        let path = url.path().to_string();
        if path.starts_with("/internal/") {
            authed.set(true); // reachable only through the namespace binding (operator API, tests)
            return self.internal(&mut req, &path).await;
        }
        let rest = path.strip_prefix("/v1/rooms/").ok_or_else(HttpError::internal)?;
        let (room_id, rest) = rest.split_once('/').ok_or_else(HttpError::internal)?;
        if !is_room_id(room_id) {
            return Err(HttpError::internal());
        }
        let method = req.method();
        let route = route_of(&method, rest).ok_or_else(HttpError::internal)?;
        let is_backup = rest.starts_with("backups/");
        let cap = L::read_cap(rest);
        let declared: usize = req.headers().get("content-length").ok().flatten().and_then(|v| v.parse().ok()).unwrap_or(0);
        if declared > cap {
            return Err(HttpError::internal()); // unverifiable: silent
        }
        let body = if method == Method::Get || method == Method::Delete { vec![] } else { req.bytes().await? };
        if body.len() > cap {
            return Err(HttpError::internal());
        }
        let limit = if is_backup {
            L::BACKUP_BODY
        } else if rest == "keybackup" {
            L::KEY_BACKUP_BYTES
        } else {
            L::JSON_BODY
        };
        let too_large = || HttpError::new(413, "too_large", "requête trop volumineuse");

        let gzip = req.headers().get("content-encoding").ok().flatten().is_some_and(|e| e.eq_ignore_ascii_case("gzip"));
        if route == Route::Register {
            let key = self_key(&body, gzip).ok_or_else(HttpError::internal)?;
            let caller = self.authenticate(&req, &url, &body, Some(&key), authed)?;
            if body.len() > limit {
                return Err(too_large());
            }
            let body = inflate(body, gzip, limit)?;
            return self.register(room_id, &body, &caller.0).await;
        }
        let room = self.room()?.filter(|r| r.id == room_id).ok_or_else(HttpError::internal)?;
        if route == Route::Join {
            let key = self_key(&body, gzip).ok_or_else(HttpError::internal)?;
            let (kid, _) = self.authenticate(&req, &url, &body, Some(&key), authed)?;
            if body.len() > limit {
                return Err(too_large());
            }
            let body = inflate(body, gzip, limit)?;
            return self.join(&room, &body, &kid).await;
        }

        let (_, member) = self.authenticate(&req, &url, &body, None, authed)?;
        if body.len() > limit {
            return Err(too_large());
        }
        // V3.9: a gzip body is inflated only now, once its (wire-bytes) signature has verified.
        let body = inflate(body, gzip, limit)?;
        if route == Route::PostToken {
            // Moved from the edge (V3.6): counted once the member signature is verified.
            let settings = global_settings(&self.env).await?;
            lim::throttle_ip(&req, &self.env, "join", settings.get("join_per_ip_hour"), 3_600_000).await?;
        }
        let member = member.ok_or_else(HttpError::internal)?;
        if member.status == "revoked" {
            return Err(HttpError::new(403, "revoked", "membre révoqué"));
        }
        if room.suspended != 0 {
            return Err(HttpError::new(403, "suspended", "salle suspendue par l'opérateur"));
        }
        self.touch(&room, &member)?;
        // Every authenticated request costs tokens up front, whether it later succeeds or not (backups are
        // bounded by their quota instead).
        self.charge(&room, &member.kid, if is_backup { L::MIN_COST } else { body.len() as f64 })?;

        match &route {
            Route::State => return self.state_view(&room, &member),
            Route::Keys => return self.my_keys(&room, &member),
            Route::Health => return json(json!({ "ok": true, "protocol": 1, "protocols": [1, 2], "features": ["signals", "poll", "app-proof"] })),
            _ => {}
        }
        if member.status != "active" {
            return Err(HttpError::new(403, "pending", "membre en attente d'admission"));
        }
        match route {
            Route::Ws => self.websocket(&req, &room, &member),
            Route::PostEvent => self.append_event(&room, &member, &body),
            Route::GetEvents => self.list_events(&req, &url, &room, &member),
            Route::Batch => self.batch(&room, &member, &body),
            Route::Rekey => self.rekey(&room, &member, &body).await,
            Route::Wraps => self.add_wraps(&room, &member, &body),
            Route::KeyBackup => self.key_backup(&room, &member, &method, &body).await,
            Route::Policy => self.set_policy(&room, &member, &body),
            Route::PostToken => self.create_token(&room, &member, &body),
            Route::GetTokens => self.list_tokens(&room, &member),
            Route::RevokeToken(id) => self.revoke_token(&member, &id),
            Route::Member(kid, action) => match action.as_str() {
                "regrant" => self.regrant(&room, &member, &kid, &body).await,
                "admit" => self.admit(&room, &member, &kid, &body).await,
                _ => self.revoke(&room, &member, &kid, &body).await,
            },
            Route::PostSignal => self.post_signal(&room, &member, &body),
            Route::GetSignals => self.get_signals(&url, &room, &member),
            Route::Poll => self.poll(&url, &member).await,
            Route::DevicesNearby => self.devices_nearby(&req, &room, &member).await,
            Route::DeviceLookup(id) => self.device_lookup(&room, &member, &id).await,
            Route::Device(id, action) => match action.as_str() {
                "authorize" => self.device_authorize(&room, &member, &id, &body).await,
                _ => self.device_revoke(&room, &member, &id).await,
            },
            Route::ListBackups | Route::Backup(_) => {
                if room.protocol == 2 && member.sites != "*" {
                    // V2.10: full-database backups are sealed with the @all key; a branch site never reads them.
                    return Err(HttpError::new(403, "forbidden_backups", "les sauvegardes complètes sont réservées aux installations du site principal"));
                }
                let Route::Backup(raw) = route else { return self.list_backups(&room) };
                let name = percent_decode(&raw).ok_or_else(|| HttpError::new(400, "bad_name", "nom de sauvegarde invalide"))?;
                if !is_backup_name(&name) {
                    return Err(HttpError::new(400, "bad_name", "nom de sauvegarde invalide"));
                }
                match method {
                    Method::Put => self.put_backup(&room, &member, &name, &body).await,
                    Method::Get => self.get_backup(&room, &member, &name).await,
                    _ => self.delete_backup(&room, &member, &name).await,
                }
            }
            _ => Err(HttpError::new(404, "not_found", "route inconnue")),
        }
    }

    /// Verifies the signed request headers (PROTOCOL.md §5). V3.6: the signature is checked first; until it
    /// verifies every failure is silent, after it the errors are detailed (clock skew, replay).
    fn authenticate(&self, req: &Request, url: &Url, body: &[u8], self_key: Option<&[u8]>, authed: &Cell<bool>) -> R<(String, Option<MemberRow>)> {
        let h = |name: &str| req.headers().get(name).ok().flatten().unwrap_or_default();
        let kid = h("x-paie-kid");
        let ts = h("x-paie-ts");
        let nonce = h("x-paie-nonce");
        let sig = unb64(&h("x-paie-sig")).filter(|s| s.len() == 64);
        if !is_kid(&kid) || !is_ts_header(&ts) || !is_nonce(&nonce) || sig.is_none() {
            return Err(HttpError::internal());
        }
        let mut member = None;
        let key: Vec<u8> = match self_key {
            Some(k) => {
                if kid_of(k) != kid {
                    return Err(HttpError::internal());
                }
                k.to_vec()
            }
            None => {
                let m = self.member(&kid)?.ok_or_else(HttpError::internal)?;
                let k = unb64(&m.sig_pub).ok_or_else(HttpError::internal)?;
                member = Some(m);
                k
            }
        };
        if !crate::request_signature_ok(req, url, body, &key) {
            return Err(HttpError::internal());
        }
        authed.set(true);
        let now = now();
        if (now - ts.parse::<i64>().unwrap_or(0)).abs() > L::CLOCK_SKEW_MS {
            return Err(HttpError::new(401, "clock_skew", "horloge de l'ordinateur décalée (vérifiez la date et l'heure)"));
        }
        self.x("DELETE FROM nonces WHERE exp < ?", a!(now))?;
        if !self.q::<Value>("SELECT 1 FROM nonces WHERE nonce = ?", a!(nonce.as_str()))?.is_empty() {
            return Err(HttpError::new(401, "replay", "requête rejouée"));
        }
        self.x("INSERT INTO nonces (nonce, exp) VALUES (?, ?)", a!(nonce.as_str(), now + L::NONCE_TTL_MS))?;
        if self_key.is_none() {
            member = self.member(&kid)?;
        }
        Ok((kid, member))
    }

    /// Token bucket per member (PROTOCOL.md §9).
    fn charge(&self, room: &RoomRow, kid: &str, bytes: f64) -> R<()> {
        let now = js_sys::Date::now();
        let rate = room.rate_limit_bps as f64;
        let capacity = bucket_capacity(rate);
        let mut buckets = self.buckets.borrow_mut();
        let bucket = buckets.entry(kid.to_string()).or_insert((capacity, now));
        bucket.0 = capacity.min(bucket.0 + ((now - bucket.1) / 1000.0) * rate);
        bucket.1 = now;
        let cost = L::MIN_COST.max(bytes);
        if bucket.0 < cost {
            let retry = 1.0f64.max(((cost - bucket.0) / rate).ceil()) as i64;
            return Err(HttpError::new(429, "rate_limited", "débit de synchronisation dépassé")
                .extra("retryAfter", json!(retry))
                .header("retry-after", retry.to_string()));
        }
        bucket.0 -= cost;
        Ok(())
    }

    /// Tokens in the member's bucket now (refilled, nothing charged).
    fn available(&self, room: &RoomRow, kid: &str) -> f64 {
        let rate = room.rate_limit_bps as f64;
        let capacity = bucket_capacity(rate);
        match self.buckets.borrow().get(kid) {
            Some((tokens, at)) => capacity.min(tokens + ((js_sys::Date::now() - at) / 1000.0) * rate),
            None => capacity,
        }
    }

    fn touch(&self, room: &RoomRow, member: &MemberRow) -> R<()> {
        let now = now();
        self.x("UPDATE members SET last_seen_at = ? WHERE kid = ?", a!(now, member.kid.as_str()))?;
        let last = self.seen_mirror.borrow().get(&member.kid).copied().unwrap_or(0);
        if now - last > 60_000 {
            self.seen_mirror.borrow_mut().insert(member.kid.clone(), now);
            self.mirror("UPDATE members SET last_seen_at = ? WHERE room_id = ? AND kid = ?", vec![jn(now), js(&room.id), js(&member.kid)]);
        }
        Ok(())
    }

    fn broadcast(&self, message: &Value) {
        let data = message.to_string();
        for ws in self.state.get_websockets() {
            let _ = ws.send_with_str(&data);
        }
    }

    fn member_view(row: &MemberRow, v2: bool) -> Value {
        let mut v = json!({
            "kid": row.kid, "label": row.label, "role": row.role, "sites": row.sites, "status": row.status,
            "sigPub": row.sig_pub, "xPub": row.x_pub, "kemPub": row.kem_pub, "issuer": row.issuer, "iat": row.iat,
            "claimSig": row.claim_sig, "tokenId": row.token_id, "joinMac": row.join_mac, "joinedAt": row.joined_at,
            "lastSeenAt": row.last_seen_at, "revokedBy": row.revoked_by, "revokeAfter": row.revoke_after, "revokeTs": row.revoke_ts,
            "revokeSig": row.revoke_sig,
        });
        if v2 {
            v["kind"] = json!(row.kind);
        }
        if let Some(device) = row.token_id.strip_prefix("device:") {
            v["deviceId"] = json!(device); // V3.11: joined through a device authorisation
        }
        v
    }

    fn limits_view(room: &RoomRow) -> Value {
        json!({
            "maxClonesPerSite": room.max_clones_per_site, "maxBranchSites": room.max_branch_sites,
            "maxUsersPerInstallation": room.max_users_per_installation,
        })
    }

    fn settings_view(room: &RoomRow) -> Value {
        json!({
            "rateLimitBps": room.rate_limit_bps, "tokenMaxUses": room.token_max_uses, "backupEnabled": room.backup_enabled == 1,
            "backupQuotaBytes": room.backup_quota_bytes, "backupUsedBytes": room.backup_used_bytes, "suspended": room.suspended == 1,
        })
    }

    fn active_sites_kinds(&self, exclude: Option<&str>) -> R<Vec<(String, String)>> {
        let rows: Vec<Value> = match exclude {
            Some(kid) => self.q("SELECT sites, kind FROM members WHERE status = 'active' AND kid <> ?", a!(kid))?,
            None => self.q("SELECT sites, kind FROM members WHERE status = 'active'", a!())?,
        };
        Ok(rows.iter().map(|r| (r["sites"].as_str().unwrap_or_default().to_string(), r["kind"].as_str().unwrap_or_default().to_string())).collect())
    }

    /// V2.2 usage: active members per site set (owner included) and distinct branch site ids.
    fn usage_view(&self) -> R<Value> {
        let mut clones: Vec<(String, i64)> = vec![];
        let mut branch_sites = HashSet::new();
        for (sites, kind) in self.active_sites_kinds(None)? {
            match clones.iter_mut().find(|(s, _)| *s == sites) {
                Some(c) => c.1 += 1,
                None => clones.push((sites.clone(), 1)),
            }
            if kind == "branch" {
                for site in sites.split(',') {
                    branch_sites.insert(site.to_string());
                }
            }
        }
        let clones = js_object(clones.into_iter().map(|(k, v)| (k, json!(v))).collect());
        Ok(json!({ "clones": clones, "branchSites": branch_sites.len() }))
    }

    /// V2.2 limits for `kid` taking the claim (sites, kind); `old` is its current active claim on regrant.
    fn check_limits(&self, room: &RoomRow, kid: &str, sites: &str, kind: &str, old: Option<&MemberRow>) -> R<()> {
        let others = self.active_sites_kinds(Some(kid))?;
        if old.is_none_or(|o| o.sites != sites) {
            let same = others.iter().filter(|(s, _)| s == sites).count() as i64 + 1;
            if same > room.max_clones_per_site {
                let what = if sites == "*" { "le site principal".to_string() } else { format!("les sites {sites}") };
                return Err(HttpError::new(409, "limit_clones", format!("nombre maximal d'installations pour {what} atteint ({})", room.max_clones_per_site))
                    .extra("limit", json!(room.max_clones_per_site)));
            }
        }
        let mut union: HashSet<String> = HashSet::new();
        for (s, k) in &others {
            if k == "branch" {
                union.extend(s.split(',').map(String::from));
            }
        }
        let mut before = union.clone();
        if let Some(o) = old.filter(|o| o.kind == "branch") {
            before.extend(o.sites.split(',').map(String::from));
        }
        if kind == "branch" {
            union.extend(sites.split(',').map(String::from));
        }
        if union.len() as i64 > room.max_branch_sites && union.len() > before.len() {
            return Err(HttpError::new(409, "limit_branches", format!("nombre maximal de sites annexes atteint ({})", room.max_branch_sites))
                .extra("limit", json!(room.max_branch_sites)));
        }
        Ok(())
    }

    // ------------------------------------------------------------- registration

    async fn register(&self, room_id: &str, body: &[u8], caller_kid: &str) -> R<Response> {
        let input = parse_json(body)?;
        let Some(input) = input.as_object() else { return Err(bad_request("corps invalide")) };
        let protocol_v = match input.get("protocol") {
            None | Some(Value::Null) => json!(1),
            Some(v) => v.clone(),
        };
        let protocol = match protocol_v.as_f64() {
            Some(p) if p == 1.0 => 1,
            Some(p) if p == 2.0 => 2,
            _ => return Err(bad_request("protocole inconnu")),
        };
        let v2 = protocol == 2;
        let mismatch = if v2 {
            has(input, "wrap") || input.get("kind").and_then(Value::as_str) != Some("main")
        } else {
            has(input, "wraps") || has(input, "kind")
        };
        if mismatch {
            return Err(protocol_mismatch(protocol));
        }
        let claim = input.get("claim").and_then(Value::as_object);
        let wraps_ok = if v2 { input.get("wraps").is_some_and(Value::is_array) } else { input.get("wrap").is_some_and(Value::is_object) };
        let Some(claim) = claim.filter(|_| wraps_ok) else { return Err(bad_request("corps invalide")) };
        let salt = b64_field(input, "salt").filter(|s| s.len() == 16).ok_or_else(|| bad_request("sel invalide"))?;
        let label = input.get("label").cloned().unwrap_or(Value::Null);
        if !is_label(&label) {
            return Err(bad_request("libellé invalide"));
        }
        let label = label.as_str().unwrap().to_string();
        let keys = parse_member_keys(input.get("member"))?;
        let iat = as_int(claim.get("iat"), 0.0, 1e15);
        let claim_sig = b64_field(claim, "sig");
        let (Some(iat), Some(claim_sig)) = (iat, claim_sig) else { return Err(bad_request("revendication ou clé invalide")) };
        let mut wrap1 = None;
        if !v2 {
            let w = input["wrap"].as_object().unwrap();
            let wrap = b64_field(w, "wrap").filter(|w| w.len() == L::WRAP_BYTES);
            let wrap_sig = b64_field(w, "sig");
            let (Some(wrap), Some(wrap_sig)) = (wrap, wrap_sig) else { return Err(bad_request("revendication ou clé invalide")) };
            wrap1 = Some((wrap, wrap_sig));
        }
        if !is_room_id(room_id) || room_id_of(&keys.sig_pub, &salt) != room_id {
            return Err(bad_request("identifiant de salle non dérivé de la clé du propriétaire"));
        }
        let kh = keys_hash(&keys.sig_pub, &keys.x_pub, &keys.kem_pub);
        let canonical = if v2 {
            canonical_claim2(room_id, caller_kid, "owner", "*", &kh, caller_kid, iat, "main")
        } else {
            canonical_claim(room_id, caller_kid, "owner", "*", &kh, caller_kid, iat)
        };
        let claim_ok = verify_ed25519(&keys.sig_pub, &canonical, &claim_sig);
        let mut wraps2 = vec![];
        if v2 {
            let list = input["wraps"].as_array().unwrap();
            wraps2 = self.check_wraps2(room_id, &keys.sig_pub, list, Some(1), Some(caller_kid), &|_| Some("*".to_string()))?;
            if !wraps2.iter().any(|w| w.domain == "*") {
                return Err(bad_request("la clé du domaine commun (*) est requise"));
            }
        }
        let wrap_ok = match &wrap1 {
            None => true,
            Some((wrap, sig)) => verify_ed25519(&keys.sig_pub, &canonical_wrap_sig(room_id, 1, caller_kid, &sha256_hex(wrap)), sig),
        };
        if !claim_ok || !wrap_ok {
            return Err(bad_request("signature de revendication invalide"));
        }
        let exists = || HttpError::new(409, "room_exists", "salle déjà enregistrée");
        // V3.10: an identical retry (same owner, salt and claim) of a registration that completed gets its answer.
        let retried = |room: &RoomRow| -> R<Option<Response>> {
            let owner = self.member(&room.owner_kid)?;
            if room.owner_kid != caller_kid || room.salt != b64(&salt) || owner.is_none_or(|o| o.claim_sig != b64(&claim_sig) || o.iat != iat) {
                return Ok(None);
            }
            Ok(Some(Self::registered(room)?))
        };
        if let Some(room) = self.room()? {
            return retried(&room)?.ok_or_else(exists);
        }
        let defaults = global_settings(&self.env).await?;
        let (clones, branches, users) = (
            defaults.get("default_max_clones_per_site"),
            defaults.get("default_max_branch_sites"),
            defaults.get("default_max_users_per_installation"),
        );
        let now = now();
        // Reserve the room in D1 (unique primary key), then initialise the object.
        let db = self.db()?;
        let reserve = async {
            let s1 = db
                .prepare(
                    "INSERT OR IGNORE INTO rooms (id, owner_kid, label, created_at, rate_limit_bps, token_max_uses, backup_enabled, backup_quota_bytes, suspended,
             protocol, max_clones_per_site, max_branch_sites, max_users_per_installation)
           VALUES (?, ?, ?, ?, ?, ?, 0, 0, 0, ?, ?, ?, ?)",
                )
                .bind(&[js(room_id), js(caller_kid), js(&label), jn(now), jn(DEFAULT_RATE_LIMIT_BPS), jn(DEFAULT_TOKEN_MAX_USES), jn(protocol), jn(clones), jn(branches), jn(users)])?;
            let s2 = db
                .prepare("INSERT OR IGNORE INTO members (room_id, kid, label, role, sites, status, joined_at, last_seen_at, kind) VALUES (?, ?, ?, 'owner', '*', 'active', ?, ?, 'main')")
                .bind(&[js(room_id), js(caller_kid), js(&keys.label), jn(now), jn(now)])?;
            db.batch(vec![s1, s2]).await
        };
        // A D1 error is transient (503, retryable), never a conflict. A reservation already there is ours when it
        // names this owner (a retry after a failure past this point, or a concurrent identical request).
        let reserved = match reserve.await {
            Ok(results) => results.first().and_then(|r| r.meta().ok().flatten()).and_then(|m| m.changes).unwrap_or(0) > 0,
            Err(e) => {
                console_error!("register: D1 reservation failed: {e}");
                return Err(unavailable());
            }
        };
        if !reserved {
            let row = db.prepare("SELECT owner_kid FROM rooms WHERE id = ?").bind(&[js(room_id)])?.first::<Value>(None).await;
            match row {
                Ok(Some(r)) if r["owner_kid"].as_str() == Some(caller_kid) => {}
                Ok(Some(_)) => return Err(exists()),
                Ok(None) | Err(_) => return Err(unavailable()),
            }
        }
        if let Some(room) = self.room()? {
            return retried(&room)?.ok_or_else(exists);
        }
        self.tx(|| {
            self.x(
                "INSERT INTO room (id, salt, owner_kid, label, created_at, epoch, head_seq, head_hash, rate_limit_bps, token_max_uses,
           backup_enabled, backup_quota_bytes, backup_used_bytes, suspended, protocol, max_clones_per_site, max_branch_sites,
           max_users_per_installation)
         VALUES (?, ?, ?, ?, ?, 1, 0, ?, ?, ?, 0, 0, 0, 0, ?, ?, ?, ?)",
                a!(room_id, b64(&salt), caller_kid, label.as_str(), now, GENESIS, DEFAULT_RATE_LIMIT_BPS, DEFAULT_TOKEN_MAX_USES, protocol, clones, branches, users),
            )?;
            self.x(
                "INSERT INTO members (kid, label, role, sites, status, sig_pub, x_pub, kem_pub, issuer, iat, claim_sig, joined_at, last_seen_at, kind)
         VALUES (?, ?, 'owner', '*', 'active', ?, ?, ?, ?, ?, ?, ?, ?, ?)",
                a!(caller_kid, keys.label.as_str(), b64(&keys.sig_pub), b64(&keys.x_pub), b64(&keys.kem_pub), caller_kid, iat, b64(&claim_sig), now, now, if v2 { "main" } else { "" }),
            )?;
            if v2 {
                self.assert_new_wraps2(&wraps2)?;
                for w in &wraps2 {
                    self.insert_wrap2(w, caller_kid)?;
                }
            } else {
                let (wrap, sig) = wrap1.as_ref().unwrap();
                self.x("INSERT INTO wraps (epoch, kid, wrap, by, sig) VALUES (1, ?, ?, ?, ?)", a!(caller_kid, b64(wrap), caller_kid, b64(sig)))?;
            }
            Ok(())
        })?;
        let room = self.room()?.ok_or_else(HttpError::internal)?;
        Self::registered(&room)
    }

    /// The 201 of a registration (also answered to an identical retry).
    fn registered(room: &RoomRow) -> R<Response> {
        if room.protocol != 2 {
            return json_status(json!({ "room": room.id, "epoch": 1, "settings": Self::settings_view(room) }), 201);
        }
        json_status(json!({ "room": room.id, "epoch": 1, "protocol": 2, "settings": Self::settings_view(room), "limits": Self::limits_view(room) }), 201)
    }

    async fn join(&self, room: &RoomRow, body: &[u8], caller_kid: &str) -> R<Response> {
        if room.suspended != 0 {
            return Err(HttpError::new(403, "suspended", "salle suspendue par l'opérateur"));
        }
        let input = parse_json(body)?;
        let Some(input) = input.as_object() else { return Err(bad_request("corps invalide")) };
        if has(input, "deviceId") {
            return self.join_device(room, input, caller_kid).await;
        }
        let token_id = js_string(input.get("tokenId"));
        let secret = b64_field(input, "secret").filter(|s| s.len() == 32);
        let join_mac = b64_field(input, "joinMac").filter(|s| s.len() == 32);
        let (true, Some(secret), Some(join_mac)) = (is_token_id(&token_id), secret, join_mac) else { return Err(bad_request("jeton invalide")) };
        let keys = parse_member_keys(input.get("member"))?;
        let secret_hash = sha256_hex(&secret);
        let now = now();
        let token: Option<Value> = self.q("SELECT * FROM tokens WHERE id = ?", a!(token_id.as_str()))?.into_iter().next();
        let token = token.filter(|t| timing_safe_equal(t["secret_hash"].as_str().unwrap_or_default(), &secret_hash));
        let Some(token) = token else { return Err(HttpError::new(403, "bad_token", "jeton d'invitation invalide")) };
        // V3.10: an identical retry (same token, keys and join MAC, still pending) gets the original answer, even
        // when that join used the token's last use.
        if let Some(m) = self.member(caller_kid)? {
            if m.status == "pending"
                && m.token_id == token_id
                && m.join_mac == b64(&join_mac)
                && m.sig_pub == b64(&keys.sig_pub)
                && m.x_pub == b64(&keys.x_pub)
                && m.kem_pub == b64(&keys.kem_pub)
            {
                self.flush_mirror().await;
                return json_status(json!({ "status": "pending", "kid": caller_kid }), 202);
            }
        }
        let num = |k: &str| token[k].as_i64().unwrap_or(0);
        let text = |k: &str| token[k].as_str().unwrap_or_default().to_string();
        if num("revoked") != 0 {
            return Err(HttpError::new(403, "token_revoked", "jeton d'invitation révoqué"));
        }
        if num("expires_at") <= now {
            return Err(HttpError::new(403, "token_expired", "jeton d'invitation expiré"));
        }
        if num("uses") >= num("max_uses") {
            return Err(HttpError::new(403, "token_exhausted", "jeton d'invitation déjà utilisé le nombre maximal de fois"));
        }
        if self.member(caller_kid)?.is_some() {
            return Err(HttpError::new(409, "member_exists", "cette instance est déjà membre"));
        }
        let pending = self.count("SELECT count(*) AS n FROM members WHERE status = 'pending'", a!())?;
        let total = self.count("SELECT count(*) AS n FROM members WHERE status != 'revoked'", a!())?;
        if pending >= L::PENDING_MEMBERS || total >= L::MEMBERS {
            return Err(HttpError::new(429, "too_many_members", "trop de membres"));
        }
        let (role, sites, kind) = (text("role"), text("sites"), text("kind"));
        self.tx(|| {
            self.x("UPDATE tokens SET uses = uses + 1 WHERE id = ?", a!(token_id.as_str()))?;
            self.x(
                "INSERT INTO members (kid, label, role, sites, status, sig_pub, x_pub, kem_pub, token_id, join_mac, joined_at, last_seen_at, kind)
         VALUES (?, ?, ?, ?, 'pending', ?, ?, ?, ?, ?, ?, ?, ?)",
                a!(caller_kid, keys.label.as_str(), role.as_str(), sites.as_str(), b64(&keys.sig_pub), b64(&keys.x_pub), b64(&keys.kem_pub), token_id.as_str(), b64(&join_mac), now, now, kind.as_str()),
            )?;
            self.outbox(
                "INSERT INTO members (room_id, kid, label, role, sites, status, joined_at, last_seen_at, kind) VALUES (?, ?, ?, ?, ?, 'pending', ?, ?, ?)
                 ON CONFLICT (room_id, kid) DO UPDATE SET label = excluded.label, role = excluded.role, sites = excluded.sites, kind = excluded.kind",
                vec![json!(room.id), json!(caller_kid), json!(keys.label), json!(role), json!(sites), json!(now), json!(now), json!(if room.protocol == 2 { kind.as_str() } else { "main" })],
            )?;
            Ok(())
        })?;
        self.broadcast(&json!({ "t": "member", "kid": caller_kid, "status": "pending" }));
        self.flush_mirror().await;
        json_status(json!({ "status": "pending", "kid": caller_kid }), 202)
    }

    // ------------------------------------------------------------- devices (V3.11)

    fn require_device_admin(room: &RoomRow, member: &MemberRow) -> R<()> {
        if room.protocol != 2 {
            return Err(protocol_mismatch(1));
        }
        require_admin(member)
    }

    fn authorization(&self, device_id: &str) -> R<Option<Value>> {
        Ok(self.q::<Value>("SELECT * FROM authorizations WHERE device_id = ?", a!(device_id))?.into_iter().next())
    }

    fn authorization_view(a: &Value) -> Value {
        json!({ "status": a["status"], "role": a["role"], "sites": a["sites"], "kind": a["kind"], "kid": a["kid"], "by": a["issuer"], "at": a["at"] })
    }

    async fn device_lookup(&self, room: &RoomRow, member: &MemberRow, device_id: &str) -> R<Response> {
        Self::require_device_admin(room, member)?;
        lim::throttle_key(&self.env, "device_lookup", &member.kid, 60, 3_600_000, "lookup_rate_limited", "trop de recherches d'appareils, réessayez plus tard").await?;
        let row = crate::devices::read_claim(&self.db()?, device_id).await?.ok_or_else(|| HttpError::new(404, "device_unknown", "appareil inconnu"))?;
        let mut view = crate::devices::claim_view(&row, true);
        if let Some(a) = self.authorization(device_id)? {
            view["authorization"] = Self::authorization_view(&a);
        }
        json(view)
    }

    /// Discoverable claims of the last 30 minutes posted from the caller's public IP (salted hash), at most 20.
    async fn devices_nearby(&self, req: &Request, room: &RoomRow, member: &MemberRow) -> R<Response> {
        Self::require_device_admin(room, member)?;
        lim::throttle_key(&self.env, "device_lookup", &member.kid, 60, 3_600_000, "lookup_rate_limited", "trop de recherches d'appareils, réessayez plus tard").await?;
        let rows = self
            .db()?
            .prepare("SELECT * FROM device_claims WHERE ip_hash = ? AND discoverable_until > ? ORDER BY last_seen DESC LIMIT 20")
            .bind(&[js(&lim::ip_hash(req, &self.env)), jn(now())])?
            .all()
            .await
            .map_err(|_| unavailable())?
            .results::<Value>()?;
        json(json!({ "devices": rows.iter().map(|r| crate::devices::claim_view(r, false)).collect::<Vec<_>>() }))
    }

    async fn device_authorize(&self, room: &RoomRow, caller: &MemberRow, device_id: &str, body: &[u8]) -> R<Response> {
        Self::require_device_admin(room, caller)?;
        self.require_admitter(room, caller)?;
        let input = parse_json(body)?;
        let Some(input) = input.as_object() else { return Err(bad_request("corps invalide")) };
        let kid = input.get("kid").and_then(Value::as_str).filter(|k| is_kid(k));
        let role = input.get("role").and_then(Value::as_str).filter(|r| is_role(r));
        let sites = input.get("sites").and_then(Value::as_str).filter(|s| is_sites(s));
        let kind = input.get("kind").and_then(Value::as_str).filter(|k| is_grant_kind(k));
        let iat = as_int(input.get("iat"), 0.0, 1e15);
        let claim_sig = b64_field(input, "claimSig");
        let wraps_in = input.get("wraps").and_then(Value::as_array);
        let sealed = input.get("sealed").and_then(Value::as_str);
        let (Some(kid), Some(role), Some(sites), Some(kind), Some(iat), Some(claim_sig), Some(wraps_in), Some(sealed)) = (kid, role, sites, kind, iat, claim_sig, wraps_in, sealed) else {
            return Err(bad_request("autorisation invalide"));
        };
        if unb64(sealed).is_none() {
            return Err(bad_request("invitation scellée invalide"));
        }
        if unb64(sealed).is_some_and(|b| b.len() > L::SEALED_INVITE) {
            return Err(HttpError::new(413, "too_large", "invitation scellée trop volumineuse"));
        }
        let ok = || json(json!({ "deviceId": device_id, "kid": kid, "status": "authorized", "role": role, "sites": sites, "kind": kind }));
        let previous = self.authorization(device_id)?;
        if let Some(p) = previous.as_ref().filter(|p| p["status"].as_str() == Some("active") && p["kid"].as_str() == Some(kid)) {
            if p["iat"].as_i64() == Some(iat) && p["claim_sig"].as_str() == Some(b64(&claim_sig).as_str()) {
                self.flush_mirror().await; // identical retry
                return ok();
            }
            if p["iat"].as_i64().unwrap_or(0) >= iat {
                return Err(HttpError::new(409, "stale_claim", "une autorisation plus récente est déjà enregistrée"));
            }
        }
        let row = crate::devices::read_claim(&self.db()?, device_id).await?.ok_or_else(|| HttpError::new(404, "device_unknown", "appareil inconnu"))?;
        let promote = row["kid"].as_str() != Some(kid);
        let prefix = if promote { "pending_" } else { "" };
        if promote && row["pending_kid"].as_str() != Some(kid) {
            return Err(HttpError::new(409, "key_mismatch", "la clé de l'appareil a changé : relisez la demande").extra("kid", row["kid"].clone()));
        }
        let field = |k: &str| row[format!("{prefix}{k}").as_str()].as_str().unwrap_or_default().to_string();
        let (sig_pub, x_pub, kem_pub) = (field("sig_pub"), field("x_pub"), field("kem_pub"));
        self.require_grant(room, caller, role, sites, kind)?;
        let d = |v: &str| unb64(v).ok_or_else(HttpError::internal);
        let kh = keys_hash(&d(&sig_pub)?, &d(&x_pub)?, &d(&kem_pub)?);
        let caller_key = unb64(&caller.sig_pub).ok_or_else(HttpError::internal)?;
        if !verify_ed25519(&caller_key, &canonical_claim2(&room.id, kid, role, sites, &kh, &caller.kid, iat, kind), &claim_sig) {
            return Err(bad_request("signature de revendication invalide"));
        }
        let sites_owned = sites.to_string();
        let wraps = self.check_wraps2(&room.id, &caller_key, wraps_in, None, Some(kid), &|_| Some(sites_owned.clone()))?;
        let current = self.room()?.ok_or_else(HttpError::internal)?;
        self.require_admitter(&current, caller)?;
        if !Self::covers_epochs(&wraps, current.epoch) {
            return Err(bad_request("une clé du domaine commun est requise pour chaque époque"));
        }
        match self.member(kid)? {
            Some(m) if m.status == "active" => return Err(HttpError::new(409, "member_exists", "cette instance est déjà membre")),
            // A revoked member comes back only through an authorisation newer than its revocation (owner decision).
            Some(m) if m.status == "revoked" && iat <= m.revoke_ts => return Err(HttpError::new(403, "revoked", "membre révoqué")),
            _ => {}
        }
        self.check_limits(&current, kid, sites, kind, None)?;
        if promote {
            // Re-confirmation by an admin: the pending key becomes the pinned one (guarded on the current value).
            let res = self
                .db()?
                .prepare(
                    "UPDATE device_claims SET kid = pending_kid, sig_pub = pending_sig_pub, x_pub = pending_x_pub, kem_pub = pending_kem_pub,
                     pending_kid = '', pending_sig_pub = '', pending_x_pub = '', pending_kem_pub = '' WHERE device_id = ? AND pending_kid = ? AND kid = ?",
                )
                .bind(&[js(device_id), js(kid), js(row["kid"].as_str().unwrap_or_default())])?
                .run()
                .await
                .map_err(|_| unavailable())?;
            if res.meta()?.and_then(|m| m.changes).unwrap_or(0) != 1 {
                return Err(HttpError::new(409, "key_mismatch", "la clé de l'appareil a changé : relisez la demande"));
            }
            console_log!("devices: {device_id} re-pinned to {kid} by {} in {}", caller.kid, room.id);
        }
        let wraps_json: Vec<Value> = wraps.iter().map(|w| json!({ "epoch": w.epoch, "domain": w.domain, "wrap": w.wrap, "sig": w.sig })).collect();
        let at = now();
        self.tx(|| {
            self.x(
                "INSERT OR REPLACE INTO authorizations (device_id, kid, sig_pub, x_pub, kem_pub, role, sites, kind, iat, claim_sig, issuer, wraps, sealed, status, at)
                 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'active', ?)",
                a!(device_id, kid, sig_pub.as_str(), x_pub.as_str(), kem_pub.as_str(), role, sites, kind, iat, b64(&claim_sig), caller.kid.as_str(), Value::Array(wraps_json).to_string(), sealed, at),
            )?;
            self.outbox(
                "INSERT INTO device_auths (room_id, device_id, kid, status, role, sites, kind, sealed, at) VALUES (?, ?, ?, 'active', ?, ?, ?, ?, ?)
                 ON CONFLICT (room_id, device_id) DO UPDATE SET kid = excluded.kid, status = 'active', role = excluded.role, sites = excluded.sites,
                 kind = excluded.kind, sealed = excluded.sealed, at = excluded.at",
                vec![json!(room.id), json!(device_id), json!(kid), json!(role), json!(sites), json!(kind), json!(sealed), json!(at)],
            )
        })?;
        self.flush_mirror().await;
        ok()
    }

    async fn device_revoke(&self, room: &RoomRow, caller: &MemberRow, device_id: &str) -> R<Response> {
        Self::require_device_admin(room, caller)?;
        self.require_admitter(room, caller)?;
        let a = self.authorization(device_id)?.ok_or_else(|| HttpError::new(404, "not_authorized", "aucune autorisation pour cet appareil"))?;
        if a["status"].as_str() != Some("revoked") {
            let at = now();
            self.tx(|| {
                self.x("UPDATE authorizations SET status = 'revoked', at = ? WHERE device_id = ?", a!(at, device_id))?;
                self.outbox("UPDATE device_auths SET status = 'revoked', at = ? WHERE room_id = ? AND device_id = ?", vec![json!(at), json!(room.id), json!(device_id)])
            })?;
        }
        self.flush_mirror().await;
        json(json!({ "deviceId": device_id, "status": "revoked" }))
    }

    /// A "*" wrap for every epoch 1..=epoch.
    fn covers_epochs(wraps: &[Wrap2], epoch: i64) -> bool {
        let mut common: Vec<i64> = wraps.iter().filter(|w| w.domain == "*").map(|w| w.epoch).collect();
        common.sort();
        common.len() as i64 == epoch && common.iter().enumerate().all(|(i, e)| *e == i as i64 + 1) && !wraps.iter().any(|w| w.epoch > epoch)
    }

    /// V3.11 join by an authorised deviceId: the member is created active (claim and wraps from the authorisation)
    /// when the wraps still cover the current epoch, else pending for an admin's admit2.
    async fn join_device(&self, room: &RoomRow, input: &Map<String, Value>, caller_kid: &str) -> R<Response> {
        if room.protocol != 2 {
            return Err(protocol_mismatch(room.protocol));
        }
        let device_id = input.get("deviceId").and_then(Value::as_str).filter(|d| crate::devices::is_device_id(d)).ok_or_else(|| bad_request("identifiant d'appareil invalide"))?;
        let keys = parse_member_keys(input.get("member"))?;
        let not_authorized = || HttpError::new(403, "not_authorized", "appareil non autorisé dans ce groupe");
        let a = self.authorization(device_id)?.ok_or_else(not_authorized)?;
        if a["status"].as_str() == Some("revoked") {
            return Err(HttpError::new(403, "device_revoked", "autorisation de l'appareil révoquée"));
        }
        let text = |k: &str| a[k].as_str().unwrap_or_default().to_string();
        if text("kid") != caller_kid || text("sig_pub") != b64(&keys.sig_pub) || text("x_pub") != b64(&keys.x_pub) || text("kem_pub") != b64(&keys.kem_pub) {
            return Err(not_authorized());
        }
        let (role, sites, kind) = (text("role"), text("sites"), text("kind"));
        let mut rejoin = false;
        if let Some(m) = self.member(caller_kid)? {
            if m.status == "revoked" && a["iat"].as_i64().unwrap_or(0) > m.revoke_ts {
                // Re-authorised after its revocation (claim iat newer than the signed revocation): back in.
                console_log!("devices: revoked member {caller_kid} re-joins {} through device {device_id} (authorised by {})", room.id, text("issuer"));
                rejoin = true;
            } else {
                self.flush_mirror().await;
                return match m.status.as_str() {
                    "active" => json(json!({ "status": "active", "kid": caller_kid, "kind": m.kind })),
                    "pending" => json_status(json!({ "status": "pending", "kid": caller_kid }), 202),
                    _ => Err(HttpError::new(403, "revoked", "membre révoqué")),
                };
            }
        }
        let pending = self.count("SELECT count(*) AS n FROM members WHERE status = 'pending'", a!())?;
        let total = self.count("SELECT count(*) AS n FROM members WHERE status != 'revoked'", a!())?;
        if pending >= L::PENDING_MEMBERS || total >= L::MEMBERS {
            return Err(HttpError::new(429, "too_many_members", "trop de membres"));
        }
        let wraps: Vec<Wrap2> = serde_json::from_str::<Vec<Value>>(&text("wraps"))?
            .iter()
            .map(|w| Wrap2 {
                epoch: w["epoch"].as_i64().unwrap_or(0),
                domain: w["domain"].as_str().unwrap_or_default().to_string(),
                kid: caller_kid.to_string(),
                wrap: w["wrap"].as_str().unwrap_or_default().to_string(),
                sig: w["sig"].as_str().unwrap_or_default().to_string(),
            })
            .collect();
        let current = self.room()?.ok_or_else(HttpError::internal)?;
        let active = Self::covers_epochs(&wraps, current.epoch);
        if active {
            self.check_limits(&current, caller_kid, &sites, &kind, None)?;
        }
        let (issuer, iat, claim_sig) = (text("issuer"), a["iat"].as_i64().unwrap_or(0), text("claim_sig"));
        let now = now();
        let status = if active { "active" } else { "pending" };
        let token = format!("device:{device_id}");
        self.tx(|| {
            if rejoin {
                let changed = self.x(
                    "UPDATE members SET label = ?, role = ?, sites = ?, status = ?, issuer = ?, iat = ?, claim_sig = ?, token_id = ?, joined_at = ?, last_seen_at = ?,
                     kind = ?, revoked_by = '', revoke_after = 0, revoke_ts = 0, revoke_sig = '' WHERE kid = ? AND status = 'revoked'",
                    a!(
                        keys.label.as_str(), role.as_str(), sites.as_str(), status, if active { issuer.as_str() } else { "" }, if active { iat } else { 0 },
                        if active { claim_sig.as_str() } else { "" }, token.as_str(), now, now, kind.as_str(), caller_kid
                    ),
                )?;
                if changed != 1 {
                    return Err(HttpError::new(409, "member_changed", "membre modifié entre-temps, réessayez"));
                }
            } else {
                self.x(
                    "INSERT INTO members (kid, label, role, sites, status, sig_pub, x_pub, kem_pub, issuer, iat, claim_sig, token_id, joined_at, last_seen_at, kind)
                     VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
                    a!(
                        caller_kid, keys.label.as_str(), role.as_str(), sites.as_str(), status, b64(&keys.sig_pub), b64(&keys.x_pub), b64(&keys.kem_pub),
                        if active { issuer.as_str() } else { "" }, if active { iat } else { 0 }, if active { claim_sig.as_str() } else { "" }, token.as_str(), now, now, kind.as_str()
                    ),
                )?;
            }
            if active {
                // A re-joining member keeps the wraps it already had (same keys; first wrap wins), gets the others.
                let fresh: Vec<Wrap2> = wraps
                    .iter()
                    .filter(|w| !rejoin || self.count("SELECT count(*) AS n FROM wraps2 WHERE epoch = ? AND domain = ? AND kid = ?", a!(w.epoch, w.domain.as_str(), w.kid.as_str())).unwrap_or(1) == 0)
                    .cloned()
                    .collect();
                self.assert_new_wraps2(&fresh)?;
                for w in &fresh {
                    self.insert_wrap2(w, &issuer)?;
                }
            }
            self.outbox(
                "INSERT INTO members (room_id, kid, label, role, sites, status, joined_at, last_seen_at, kind) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
                 ON CONFLICT (room_id, kid) DO UPDATE SET label = excluded.label, role = excluded.role, sites = excluded.sites, kind = excluded.kind, status = excluded.status",
                vec![json!(room.id), json!(caller_kid), json!(keys.label), json!(role), json!(sites), json!(status), json!(now), json!(now), json!(kind)],
            )
        })?;
        self.broadcast(&json!({ "t": "member", "kid": caller_kid, "status": status }));
        self.flush_mirror().await;
        if active {
            return json(json!({ "status": "active", "kid": caller_kid, "kind": kind }));
        }
        json_status(json!({ "status": "pending", "kid": caller_kid }), 202)
    }

    // ------------------------------------------------------------- reads

    fn state_view(&self, room: &RoomRow, me: &MemberRow) -> R<Response> {
        let v2 = room.protocol == 2;
        let members: Vec<Value> = self.q::<MemberRow>("SELECT * FROM members ORDER BY joined_at", a!())?.iter().map(|m| Self::member_view(m, v2)).collect();
        let mut me_view = json!({ "kid": me.kid, "role": me.role, "sites": me.sites, "status": me.status });
        if v2 {
            me_view["kind"] = json!(me.kind);
        }
        let mut view = json!({
            "room": room.id, "ownerKid": room.owner_kid, "salt": room.salt, "label": room.label, "epoch": room.epoch,
            "head": { "seq": room.head_seq, "hash": room.head_hash }, "settings": Self::settings_view(room),
            "me": me_view, "members": members, "policies": self.policies()?, "policyChain": self.policy_chain()?, "protocol": room.protocol,
        });
        if v2 {
            view["limits"] = Self::limits_view(room);
            view["usage"] = self.usage_view()?;
        }
        json(view)
    }

    fn my_keys(&self, room: &RoomRow, me: &MemberRow) -> R<Response> {
        let wraps: Vec<Value> = if room.protocol == 2 {
            self.q("SELECT epoch, domain, wrap, by, sig FROM wraps2 WHERE kid = ? ORDER BY epoch, domain", a!(me.kid.as_str()))?
        } else {
            self.q("SELECT epoch, wrap, by, sig FROM wraps WHERE kid = ? ORDER BY epoch", a!(me.kid.as_str()))?
        };
        json(json!({ "wraps": wraps }))
    }

    // ------------------------------------------------------------ members

    fn keys_hash_of(target: &MemberRow) -> R<String> {
        let d = |s: &str| unb64(s).ok_or_else(HttpError::internal);
        Ok(keys_hash(&d(&target.sig_pub)?, &d(&target.x_pub)?, &d(&target.kem_pub)?))
    }

    async fn admit(&self, room: &RoomRow, caller: &MemberRow, kid: &str, body: &[u8]) -> R<Response> {
        require_admin(caller)?;
        self.require_admitter(room, caller)?;
        let input = parse_json(body)?;
        let Some(input) = input.as_object().filter(|o| o.get("wraps").is_some_and(Value::is_array)) else { return Err(bad_request("corps invalide")) };
        // V3.10: an identical retry (this admitter's claim, same iat and signature, already stored) gets the
        // original answer instead of 409 not_pending.
        if let Some(t) = self.member(kid)?.filter(|t| t.status == "active") {
            let same = t.issuer == caller.kid
                && as_int(input.get("iat"), 0.0, 1e15) == Some(t.iat)
                && b64_field(input, "claimSig").map(|s| b64(&s)).as_deref() == Some(t.claim_sig.as_str())
                && input.get("role").and_then(Value::as_str) == Some(t.role.as_str())
                && input.get("sites").and_then(Value::as_str) == Some(t.sites.as_str())
                && (room.protocol != 2 || input.get("kind").and_then(Value::as_str) == Some(t.kind.as_str()));
            if same {
                self.flush_mirror().await;
                if room.protocol == 2 {
                    return json(json!({ "kid": kid, "status": "active", "kind": t.kind }));
                }
                return json(json!({ "kid": kid, "status": "active" }));
            }
        }
        if room.protocol == 2 {
            return self.admit2(room, caller, kid, input).await;
        }
        let list = input["wraps"].as_array().unwrap();
        if has(input, "kind") || has_domain(list) {
            return Err(protocol_mismatch(1));
        }
        let not_pending = || HttpError::new(409, "not_pending", "membre non en attente");
        let target = self.member(kid)?.filter(|t| t.status == "pending").ok_or_else(not_pending)?;
        let role = input.get("role").and_then(Value::as_str).filter(|r| is_role(r));
        let sites = input.get("sites").and_then(Value::as_str).filter(|s| is_sites(s));
        let iat = as_int(input.get("iat"), 0.0, 1e15);
        let claim_sig = b64_field(input, "claimSig");
        let (Some(role), Some(sites), Some(iat), Some(claim_sig)) = (role, sites, iat, claim_sig) else { return Err(bad_request("revendication invalide")) };
        if role != target.role || sites != target.sites {
            return Err(HttpError::new(403, "grant_mismatch", "rôle ou sites différents de l'invitation"));
        }
        if !can_grant(&caller.role, &caller.sites, role, sites) {
            return Err(HttpError::new(403, "forbidden_grant", "vous ne pouvez pas accorder ce rôle"));
        }
        let caller_key = unb64(&caller.sig_pub).ok_or_else(HttpError::internal)?;
        let kh = Self::keys_hash_of(&target)?;
        if !verify_ed25519(&caller_key, &canonical_claim(&room.id, kid, role, sites, &kh, &caller.kid, iat), &claim_sig) {
            return Err(bad_request("signature de revendication invalide"));
        }
        let wraps = self.check_wraps(&room.id, &caller_key, list, |w| (w.get("epoch").cloned(), kid.to_string()))?;
        let mut epochs: Vec<i64> = wraps.iter().map(|w| w.epoch).collect();
        epochs.sort();
        let current = self.room()?.ok_or_else(HttpError::internal)?;
        self.require_admitter(&current, caller)?;
        if self.member(kid)?.is_none_or(|m| m.status != "pending") {
            return Err(not_pending());
        }
        if epochs.len() as i64 != current.epoch || epochs.iter().enumerate().any(|(i, e)| *e != i as i64 + 1) {
            return Err(bad_request("une clé est requise pour chaque époque"));
        }
        self.tx(|| {
            self.x("UPDATE members SET status = 'active', issuer = ?, iat = ?, claim_sig = ? WHERE kid = ?", a!(caller.kid.as_str(), iat, b64(&claim_sig), kid))?;
            for w in &wraps {
                self.x("INSERT OR REPLACE INTO wraps (epoch, kid, wrap, by, sig) VALUES (?, ?, ?, ?, ?)", a!(w.epoch, kid, w.wrap.as_str(), caller.kid.as_str(), w.sig.as_str()))?;
            }
            self.outbox("UPDATE members SET status = 'active' WHERE room_id = ? AND kid = ?", vec![json!(room.id), json!(kid)])?;
            Ok(())
        })?;
        self.broadcast(&json!({ "t": "member", "kid": kid, "status": "active" }));
        self.flush_mirror().await;
        json(json!({ "kid": kid, "status": "active" }))
    }

    /// V2.7 admit: claim2 of the token's kind, limits, "*" wraps for every epoch (site domains optional).
    async fn admit2(&self, room: &RoomRow, caller: &MemberRow, kid: &str, input: &Map<String, Value>) -> R<Response> {
        if !has(input, "kind") {
            return Err(protocol_mismatch(2));
        }
        let not_pending = || HttpError::new(409, "not_pending", "membre non en attente");
        let target = self.member(kid)?.filter(|t| t.status == "pending").ok_or_else(not_pending)?;
        let role = input.get("role").and_then(Value::as_str).filter(|r| is_role(r));
        let sites = input.get("sites").and_then(Value::as_str).filter(|s| is_sites(s));
        let kind = input.get("kind").and_then(Value::as_str).filter(|k| is_grant_kind(k));
        let iat = as_int(input.get("iat"), 0.0, 1e15);
        let claim_sig = b64_field(input, "claimSig");
        let (Some(role), Some(sites), Some(kind), Some(iat), Some(claim_sig)) = (role, sites, kind, iat, claim_sig) else {
            return Err(bad_request("revendication invalide"));
        };
        if role != target.role || sites != target.sites || kind != target.kind {
            return Err(HttpError::new(403, "grant_mismatch", "rôle, sites ou type différents de l'invitation"));
        }
        self.require_grant(room, caller, role, sites, kind)?;
        let caller_key = unb64(&caller.sig_pub).ok_or_else(HttpError::internal)?;
        let kh = Self::keys_hash_of(&target)?;
        if !verify_ed25519(&caller_key, &canonical_claim2(&room.id, kid, role, sites, &kh, &caller.kid, iat, kind), &claim_sig) {
            return Err(bad_request("signature de revendication invalide"));
        }
        let sites_owned = sites.to_string();
        let list = input["wraps"].as_array().unwrap();
        // A member re-joining after a revocation keeps the wraps it already had (first wrap wins): the admitter
        // sends only the missing ones, so an empty list is valid when the kept wraps already cover every epoch.
        let wraps = if list.is_empty() { vec![] } else { self.check_wraps2(&room.id, &caller_key, list, None, Some(kid), &|_| Some(sites_owned.clone()))? };
        let current = self.room()?.ok_or_else(HttpError::internal)?;
        self.require_admitter(&current, caller)?;
        if self.member(kid)?.is_none_or(|m| m.status != "pending") {
            return Err(not_pending());
        }
        if wraps.iter().any(|w| w.epoch > current.epoch) {
            return Err(bad_request("une clé du domaine commun est requise pour chaque époque"));
        }
        // A different wrap of a slot already held: 409 wrap_exists naming the slot (epoch, domain).
        self.assert_new_wraps2(&wraps)?;
        // Union coverage: the kept common wraps plus the sent ones cover every epoch 1..current.
        let kept: Vec<Value> = self.q("SELECT epoch FROM wraps2 WHERE kid = ? AND domain = '*' AND epoch <= ?", a!(kid, current.epoch))?;
        let mut common: HashSet<i64> = kept.iter().filter_map(|r| r["epoch"].as_i64()).collect();
        common.extend(wraps.iter().filter(|w| w.domain == "*").map(|w| w.epoch));
        if (1..=current.epoch).any(|e| !common.contains(&e)) {
            return Err(bad_request("une clé du domaine commun est requise pour chaque époque"));
        }
        self.check_limits(&current, kid, sites, kind, None)?;
        self.tx(|| {
            self.x("UPDATE members SET status = 'active', issuer = ?, iat = ?, claim_sig = ? WHERE kid = ?", a!(caller.kid.as_str(), iat, b64(&claim_sig), kid))?;
            self.assert_new_wraps2(&wraps)?;
            for w in &wraps {
                self.insert_wrap2(w, &caller.kid)?;
            }
            self.outbox("UPDATE members SET status = 'active' WHERE room_id = ? AND kid = ?", vec![json!(room.id), json!(kid)])?;
            Ok(())
        })?;
        self.broadcast(&json!({ "t": "member", "kid": kid, "status": "active" }));
        self.flush_mirror().await;
        json(json!({ "kid": kid, "status": "active", "kind": kind }))
    }

    /// V2.5 regrant: replaces an active member's claim.
    async fn regrant(&self, room: &RoomRow, caller: &MemberRow, kid: &str, body: &[u8]) -> R<Response> {
        if room.protocol != 2 {
            return Err(protocol_mismatch(1));
        }
        require_admin(caller)?;
        self.require_admitter(room, caller)?;
        let input = parse_json(body)?;
        let Some(input) = input.as_object() else { return Err(bad_request("corps invalide")) };
        let role = input.get("role").and_then(Value::as_str).filter(|r| is_role(r));
        let sites = input.get("sites").and_then(Value::as_str).filter(|s| is_sites(s));
        let kind = input.get("kind").and_then(Value::as_str).filter(|k| is_grant_kind(k));
        let iat = as_int(input.get("iat"), 0.0, 1e15);
        let claim_sig = b64_field(input, "claimSig");
        let (Some(role), Some(sites), Some(kind), Some(iat), Some(claim_sig)) = (role, sites, kind, iat, claim_sig) else {
            return Err(bad_request("revendication invalide"));
        };
        let not_active = || HttpError::new(409, "not_active", "membre non actif");
        let target = self.member(kid)?.filter(|t| t.status == "active").ok_or_else(not_active)?;
        if !can_revoke(caller, &target) {
            return Err(HttpError::new(403, "forbidden", "modification hors de votre rôle ou de vos sites"));
        }
        if target.kind == "branch" && caller.kid != room.owner_kid {
            return Err(HttpError::new(403, "owner_only_branch", "seul le propriétaire du groupe peut gérer un site annexe"));
        }
        self.require_grant(room, caller, role, sites, kind)?;
        let kh = Self::keys_hash_of(&target)?;
        let caller_key = unb64(&caller.sig_pub).ok_or_else(HttpError::internal)?;
        if !verify_ed25519(&caller_key, &canonical_claim2(&room.id, kid, role, sites, &kh, &caller.kid, iat, kind), &claim_sig) {
            return Err(bad_request("signature de revendication invalide"));
        }
        let current = self.room()?.ok_or_else(HttpError::internal)?;
        self.require_admitter(&current, caller)?;
        let fresh = self.member(kid)?.filter(|m| m.status == "active").ok_or_else(not_active)?;
        if iat == fresh.iat && fresh.issuer == caller.kid && fresh.claim_sig == b64(&claim_sig) && fresh.role == role && fresh.sites == sites && fresh.kind == kind {
            // V3.10: identical retry of a regrant already stored.
            self.flush_mirror().await;
            return json(json!({ "kid": kid, "role": role, "sites": sites, "kind": kind, "iat": iat, "status": "active" }));
        }
        if iat <= fresh.iat {
            return Err(HttpError::new(409, "stale_claim", "une revendication plus récente est déjà enregistrée"));
        }
        let dependents: Vec<Value> = self.q("SELECT role, sites FROM members WHERE issuer = ? AND kid <> ? AND status = 'active'", a!(kid, kid))?;
        if dependents.iter().any(|r| !can_grant(role, sites, r["role"].as_str().unwrap_or_default(), r["sites"].as_str().unwrap_or_default())) {
            return Err(HttpError::new(409, "dependent_claims", "ce membre a admis des instances que la nouvelle revendication ne couvre plus : réémettez-les d'abord"));
        }
        self.check_limits(&current, kid, sites, kind, Some(&fresh))?;
        self.tx(|| {
            self.x(
                "UPDATE members SET role = ?, sites = ?, kind = ?, issuer = ?, iat = ?, claim_sig = ? WHERE kid = ?",
                a!(role, sites, kind, caller.kid.as_str(), iat, b64(&claim_sig), kid),
            )?;
            self.outbox("UPDATE members SET role = ?, sites = ?, kind = ? WHERE room_id = ? AND kid = ?", vec![json!(role), json!(sites), json!(kind), json!(room.id), json!(kid)])
        })?;
        self.broadcast(&json!({ "t": "member", "kid": kid, "status": "active" }));
        self.flush_mirror().await;
        json(json!({ "kid": kid, "role": role, "sites": sites, "kind": kind, "iat": iat, "status": "active" }))
    }

    /// v1 grant rules plus V2.1: a branch is granted by the owner only, with explicit non-main sites.
    fn require_grant(&self, room: &RoomRow, caller: &MemberRow, role: &str, sites: &str, kind: &str) -> R<()> {
        if !can_grant(&caller.role, &caller.sites, role, sites) {
            return Err(HttpError::new(403, "forbidden_grant", "vous ne pouvez pas accorder ce rôle"));
        }
        if kind == "branch" {
            if caller.kid != room.owner_kid {
                return Err(HttpError::new(403, "owner_only_branch", "seul le propriétaire du groupe peut gérer un site annexe"));
            }
            if !is_branch_sites(sites) {
                return Err(bad_request("un site annexe nomme ses sites, jamais * ni SITE-01"));
            }
        }
        Ok(())
    }

    // ----------------------------------------------------------- policies

    fn policy_value(&self, name: &str) -> R<String> {
        let head: Vec<Value> = self.q("SELECT value FROM policy_chain WHERE name = ? ORDER BY seq DESC LIMIT 1", a!(name))?;
        if let Some(h) = head.first() {
            return Ok(h["value"].as_str().unwrap_or_default().to_string());
        }
        let row: Vec<Value> = self.q("SELECT value FROM policy WHERE name = ?", a!(name))?;
        Ok(row.first().and_then(|r| r["value"].as_str()).unwrap_or("0").to_string())
    }

    fn policies(&self) -> R<Vec<Value>> {
        self.q("SELECT name, value, ts, sig FROM policy ORDER BY name", a!())
    }

    fn policy_chain(&self) -> R<Vec<Value>> {
        let rows: Vec<Value> = self.q("SELECT seq, prev, name, value, ts, admitted, sig FROM policy_chain ORDER BY seq", a!())?;
        Ok(rows
            .into_iter()
            .map(|r| {
                let admitted: Value = serde_json::from_str(r["admitted"].as_str().unwrap_or("[]")).unwrap_or(json!([]));
                json!({ "v": 2, "seq": r["seq"], "prev": r["prev"], "name": r["name"], "value": r["value"], "ts": r["ts"], "admitted": admitted, "sig": r["sig"] })
            })
            .collect())
    }

    fn admin_admitted(&self, room: &RoomRow) -> R<Vec<String>> {
        let rows: Vec<Value> = self.q(
            "SELECT kid FROM members WHERE issuer <> '' AND issuer <> ? AND status IN ('active', 'revoked') ORDER BY kid",
            a!(room.owner_kid.as_str()),
        )?;
        Ok(rows.iter().map(|r| r["kid"].as_str().unwrap_or_default().to_string()).collect())
    }

    fn policy_link(&self, room: &RoomRow) -> R<(i64, String, i64)> {
        let head: Vec<Value> = self.q("SELECT seq, ts, hash FROM policy_chain ORDER BY seq DESC LIMIT 1", a!())?;
        if let Some(h) = head.first() {
            return Ok((h["seq"].as_i64().unwrap_or(0) + 1, h["hash"].as_str().unwrap_or_default().to_string(), h["ts"].as_i64().unwrap_or(0)));
        }
        let legacy: Vec<Value> = self.q("SELECT name, value, ts FROM policy WHERE name = 'ownerOnlyAdmit'", a!())?;
        let Some(l) = legacy.first() else { return Ok((1, GENESIS.to_string(), 0)) };
        let ts = l["ts"].as_i64().unwrap_or(0);
        let canonical = canonical_policy(&room.id, l["name"].as_str().unwrap_or_default(), l["value"].as_str().unwrap_or_default(), ts);
        Ok((1, policy_hash(&canonical), ts))
    }

    fn require_admitter(&self, room: &RoomRow, caller: &MemberRow) -> R<()> {
        if self.policy_value("ownerOnlyAdmit")? == "1" && caller.kid != room.owner_kid {
            return Err(HttpError::new(403, "owner_only_admission", "seul le propriétaire du groupe peut admettre de nouvelles instances"));
        }
        Ok(())
    }

    fn set_policy(&self, room: &RoomRow, caller: &MemberRow, body: &[u8]) -> R<Response> {
        if caller.kid != room.owner_kid {
            return Err(HttpError::new(403, "forbidden", "réservé au propriétaire du groupe"));
        }
        let input = parse_json(body)?;
        let Some(input) = input.as_object() else { return Err(bad_request("corps invalide")) };
        if input.get("v").and_then(Value::as_f64) == Some(2.0) {
            return self.append_policy(room, caller, input);
        }
        let v2_err = || HttpError::new(409, "policy_v2", "le groupe utilise la chaîne de règles v2 : mettez à jour l'application");
        if !self.q::<Value>("SELECT 1 FROM policy_chain LIMIT 1", a!())?.is_empty() {
            return Err(v2_err());
        }
        let name = input.get("name").and_then(Value::as_str).filter(|n| *n == "ownerOnlyAdmit");
        let value = input.get("value").and_then(Value::as_str).filter(|v| *v == "0" || *v == "1");
        let ts = as_int(input.get("ts"), 0.0, 1e15);
        let sig = b64_field(input, "sig");
        let (Some(name), Some(value), Some(ts), Some(sig)) = (name, value, ts, sig) else { return Err(bad_request("règle de groupe invalide")) };
        if (now() - ts).abs() > L::CLOCK_SKEW_MS {
            return Err(bad_request("horodatage hors délai"));
        }
        if !verify_ed25519(&unb64(&caller.sig_pub).unwrap_or_default(), &canonical_policy(&room.id, name, value, ts), &sig) {
            return Err(bad_request("signature de règle invalide"));
        }
        let previous: Vec<Value> = self.q("SELECT ts FROM policy WHERE name = ?", a!(name))?;
        if previous.first().is_some_and(|p| p["ts"].as_i64().unwrap_or(0) >= ts) {
            return Err(HttpError::new(409, "stale_policy", "règle plus récente déjà enregistrée"));
        }
        self.x("INSERT OR REPLACE INTO policy VALUES (?, ?, ?, ?)", a!(name, value, ts, b64(&sig)))?;
        self.broadcast(&json!({ "t": "settings" }));
        json(json!({ "name": name, "value": value, "ts": ts }))
    }

    /// PAIE-POLICY-v2: the next statement of the owner policy chain.
    fn append_policy(&self, room: &RoomRow, caller: &MemberRow, input: &Map<String, Value>) -> R<Response> {
        let invalid = || bad_request("règle de groupe invalide");
        let seq = as_int(input.get("seq"), 1.0, 1e9).ok_or_else(invalid)?;
        let prev = input.get("prev").and_then(Value::as_str).filter(|p| is_hash(p)).ok_or_else(invalid)?;
        let name = input.get("name").and_then(Value::as_str).filter(|n| *n == "ownerOnlyAdmit").ok_or_else(invalid)?;
        let value = input.get("value").and_then(Value::as_str).filter(|v| *v == "0" || *v == "1").ok_or_else(invalid)?;
        let ts = as_int(input.get("ts"), 0.0, 1e15).ok_or_else(invalid)?;
        let sig = b64_field(input, "sig").ok_or_else(invalid)?;
        let admitted = input.get("admitted").and_then(Value::as_array).ok_or_else(invalid)?;
        if admitted.len() > L::POLICY_ADMITTED {
            return Err(invalid());
        }
        let mut kids: Vec<String> = vec![];
        for (i, k) in admitted.iter().enumerate() {
            let Some(k) = k.as_str().filter(|k| is_kid(k)) else { return Err(invalid()) };
            if i > 0 && kids[i - 1].as_str() >= k {
                return Err(invalid());
            }
            kids.push(k.to_string());
        }
        if value == "0" && !kids.is_empty() {
            return Err(invalid());
        }
        if (now() - ts).abs() > L::CLOCK_SKEW_MS {
            return Err(bad_request("horodatage hors délai"));
        }
        let canonical = canonical_policy_v2(&room.id, seq, prev, name, value, ts, &admitted_hash(&kids));
        if !verify_ed25519(&unb64(&caller.sig_pub).unwrap_or_default(), &canonical, &sig) {
            return Err(bad_request("signature de règle invalide"));
        }
        let hash = policy_hash(&canonical);
        let (link_seq, link_prev, link_ts) = self.policy_link(room)?;
        let fresh = self.count("SELECT count(*) AS n FROM policy_chain", a!())?;
        let legacy: Vec<Value> = self.q("SELECT ts FROM policy WHERE name = 'ownerOnlyAdmit'", a!())?;
        let stale = || HttpError::new(409, "stale_policy", "la règle ne suit pas la dernière règle enregistrée");
        if link_seq == 1 && legacy.first().and_then(|l| l["ts"].as_i64()).unwrap_or(0) != link_ts {
            return Err(stale());
        }
        if fresh >= L::POLICY_STATEMENTS {
            return Err(HttpError::new(409, "policy_chain_full", "nombre maximal de changements de règle atteint"));
        }
        if fresh + 1 != link_seq || seq != link_seq || prev != link_prev || ts <= link_ts {
            return Err(stale());
        }
        if value == "1" && self.admin_admitted(room)?.join(",") != kids.join(",") {
            return Err(HttpError::new(409, "policy_snapshot", "la liste des membres admis a changé : réessayez"));
        }
        self.x(
            "INSERT INTO policy_chain VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
            a!(seq, prev, name, value, ts, serde_json::to_string(&kids)?, b64(&sig), hash),
        )?;
        self.broadcast(&json!({ "t": "settings" }));
        json(json!({ "seq": seq, "name": name, "value": value, "ts": ts }))
    }

    async fn revoke(&self, room: &RoomRow, caller: &MemberRow, kid: &str, body: &[u8]) -> R<Response> {
        require_admin(caller)?;
        let input = parse_json(body)?;
        let Some(input) = input.as_object() else { return Err(bad_request("corps invalide")) };
        let after_seq = as_int(input.get("afterSeq"), 0.0, 9_007_199_254_740_991.0);
        let ts = as_int(input.get("ts"), 0.0, 1e15);
        let sig = b64_field(input, "sig");
        let (Some(after_seq), Some(ts), Some(sig)) = (after_seq, ts, sig) else { return Err(bad_request("révocation non signée")) };
        let not_member = || HttpError::new(404, "not_member", "membre inconnu ou déjà révoqué");
        let target = self.member(kid)?.filter(|t| t.status != "revoked").ok_or_else(not_member)?;
        if !can_revoke(caller, &target) {
            return Err(HttpError::new(403, "forbidden", "révocation hors de votre rôle ou de vos sites"));
        }
        if (now() - ts).abs() > L::CLOCK_SKEW_MS {
            return Err(bad_request("horodatage de révocation hors délai"));
        }
        let canonical = canonical_revocation(&room.id, kid, &caller.kid, after_seq, ts);
        if !verify_ed25519(&unb64(&caller.sig_pub).unwrap_or_default(), &canonical, &sig) {
            return Err(bad_request("signature de révocation invalide"));
        }
        if self.member(kid)?.is_none_or(|m| m.status == "revoked") {
            return Err(not_member());
        }
        if after_seq > self.room()?.map(|r| r.head_seq).unwrap_or(0) {
            return Err(bad_request("position de révocation au-delà de la chaîne"));
        }
        self.tx(|| {
            self.x(
                "UPDATE members SET status = 'revoked', revoked_by = ?, revoke_after = ?, revoke_ts = ?, revoke_sig = ? WHERE kid = ?",
                a!(caller.kid.as_str(), after_seq, ts, b64(&sig), kid),
            )?;
            self.outbox("UPDATE members SET status = 'revoked' WHERE room_id = ? AND kid = ?", vec![json!(room.id), json!(kid)])
        })?;
        for ws in self.state.get_websockets_with_tag(kid) {
            let _ = ws.close(Some(4003), Some("revoked"));
        }
        self.broadcast(&json!({ "t": "member", "kid": kid, "status": "revoked" }));
        self.wake(|k| k == kid);
        self.flush_mirror().await;
        json(json!({ "kid": kid, "status": "revoked", "epoch": room.epoch, "rekeyRequired": target.status == "active" }))
    }

    async fn rekey(&self, room: &RoomRow, caller: &MemberRow, body: &[u8]) -> R<Response> {
        if room.protocol == 2 {
            return self.rekey2(room, caller, body).await;
        }
        require_admin(caller)?;
        let input = parse_json(body)?;
        let epoch = as_int(input.get("epoch"), 2.0, 1e9);
        let (Some(input), Some(epoch)) = (input.as_object().filter(|o| o.get("wraps").is_some_and(Value::is_array)), epoch) else {
            return Err(bad_request("corps invalide"));
        };
        let list = input["wraps"].as_array().unwrap();
        if has_domain(list) {
            return Err(protocol_mismatch(1));
        }
        let caller_key = unb64(&caller.sig_pub).unwrap_or_default();
        let wraps = self.check_wraps(&room.id, &caller_key, list, |w| (Some(json!(epoch)), js_string(w.get("kid"))))?;
        let current = self.room()?.ok_or_else(HttpError::internal)?;
        if epoch == current.epoch && epoch > 1 {
            // V3.10: identical retry of the rotation that made this epoch (same wrapper, same wrap bytes for exactly
            // the same members) gets the original answer.
            let stored: Vec<Value> = self.q("SELECT kid, wrap, by FROM wraps WHERE epoch = ?", a!(epoch))?;
            let mut have: Vec<String> = stored.iter().map(|r| format!("{}/{}/{}", r["by"].as_str().unwrap_or_default(), r["kid"].as_str().unwrap_or_default(), r["wrap"].as_str().unwrap_or_default())).collect();
            let mut given: Vec<String> = wraps.iter().map(|w| format!("{}/{}/{}", caller.kid, w.kid, w.wrap)).collect();
            have.sort();
            given.sort();
            if have == given {
                self.flush_mirror().await;
                return json(json!({ "epoch": epoch }));
            }
        }
        if epoch != current.epoch + 1 {
            return Err(HttpError::new(409, "epoch_conflict", "époque inattendue").extra("epoch", json!(current.epoch)));
        }
        let mut active: Vec<String> = self.q::<Value>("SELECT kid FROM members WHERE status = 'active'", a!())?.iter().map(|r| r["kid"].as_str().unwrap_or_default().to_string()).collect();
        active.sort();
        let mut covered: Vec<String> = wraps.iter().map(|w| w.kid.clone()).collect();
        covered.sort();
        if active != covered {
            return Err(HttpError::new(409, "members_changed", "la nouvelle clé doit couvrir exactement les membres actifs"));
        }
        self.tx(|| {
            for w in &wraps {
                self.x("INSERT INTO wraps (epoch, kid, wrap, by, sig) VALUES (?, ?, ?, ?, ?)", a!(epoch, w.kid.as_str(), w.wrap.as_str(), caller.kid.as_str(), w.sig.as_str()))?;
            }
            self.x("UPDATE room SET epoch = ?", a!(epoch))?;
            self.outbox("UPDATE rooms SET epoch = ? WHERE id = ?", vec![json!(epoch), json!(room.id)])
        })?;
        self.broadcast(&json!({ "t": "rekey", "epoch": epoch }));
        self.flush_mirror().await;
        json(json!({ "epoch": epoch }))
    }

    /// V2.3 rotation: owner or all-sites admin.
    async fn rekey2(&self, room: &RoomRow, caller: &MemberRow, body: &[u8]) -> R<Response> {
        require_room_wide(caller)?;
        let input = parse_json(body)?;
        let epoch = as_int(input.get("epoch"), 2.0, 1e9);
        let (Some(input), Some(epoch)) = (input.as_object().filter(|o| o.get("wraps").is_some_and(Value::is_array)), epoch) else {
            return Err(bad_request("corps invalide"));
        };
        let caller_key = unb64(&caller.sig_pub).unwrap_or_default();
        let sites_of = |kid: &str| self.member(kid).ok().flatten().map(|m| m.sites);
        let wraps = self.check_wraps2(&room.id, &caller_key, input["wraps"].as_array().unwrap(), Some(epoch), None, &sites_of)?;
        let current = self.room()?.ok_or_else(HttpError::internal)?;
        if epoch == current.epoch && epoch > 1 {
            // V3.10: identical retry (same wrapper, same wrap bytes per domain and member).
            let stored: Vec<Value> = self.q("SELECT domain, kid, wrap, by FROM wraps2 WHERE epoch = ?", a!(epoch))?;
            let key = |by: &str, d: &str, k: &str, w: &str| format!("{by}/{d}/{k}/{w}");
            let mut have: Vec<String> = stored
                .iter()
                .map(|r| key(r["by"].as_str().unwrap_or_default(), r["domain"].as_str().unwrap_or_default(), r["kid"].as_str().unwrap_or_default(), r["wrap"].as_str().unwrap_or_default()))
                .collect();
            let mut given: Vec<String> = wraps.iter().map(|w| key(&caller.kid, &w.domain, &w.kid, &w.wrap)).collect();
            have.sort();
            given.sort();
            if have == given {
                self.flush_mirror().await;
                return json(json!({ "epoch": epoch }));
            }
        }
        if epoch != current.epoch + 1 {
            return Err(HttpError::new(409, "epoch_conflict", "époque inattendue").extra("epoch", json!(current.epoch)));
        }
        let active: Vec<(String, String)> = self
            .q::<Value>("SELECT kid, sites FROM members WHERE status = 'active'", a!())?
            .iter()
            .map(|r| (r["kid"].as_str().unwrap_or_default().to_string(), r["sites"].as_str().unwrap_or_default().to_string()))
            .collect();
        let mut domains: BTreeSet<String> = wraps.iter().map(|w| w.domain.clone()).collect();
        domains.insert("*".into());
        for (_, sites) in &active {
            if sites != "*" {
                domains.extend(sites.split(',').map(String::from));
            }
        }
        let mut expected: Vec<String> = vec![];
        for d in &domains {
            for (kid, sites) in &active {
                if covers_domain(sites, d) {
                    expected.push(format!("{d}/{kid}"));
                }
            }
        }
        let mut given: Vec<String> = wraps.iter().map(|w| format!("{}/{}", w.domain, w.kid)).collect();
        expected.sort();
        given.sort();
        if expected != given {
            return Err(HttpError::new(409, "members_changed", "la nouvelle clé doit couvrir exactement les membres actifs de chaque domaine"));
        }
        self.tx(|| {
            self.assert_new_wraps2(&wraps)?;
            for w in &wraps {
                self.insert_wrap2(w, &caller.kid)?;
            }
            self.x("UPDATE room SET epoch = ?", a!(epoch))?;
            self.outbox("UPDATE rooms SET epoch = ? WHERE id = ?", vec![json!(epoch), json!(room.id)])
        })?;
        self.broadcast(&json!({ "t": "rekey", "epoch": epoch }));
        self.flush_mirror().await;
        json(json!({ "epoch": epoch }))
    }

    /// V2.3 POST /wraps: wraps of existing epochs; owner or all-sites admin.
    fn add_wraps(&self, room: &RoomRow, caller: &MemberRow, body: &[u8]) -> R<Response> {
        if room.protocol != 2 {
            return Err(protocol_mismatch(1));
        }
        require_room_wide(caller)?;
        let input = parse_json(body)?;
        let Some(list) = input.as_object().and_then(|o| o.get("wraps")).and_then(Value::as_array) else { return Err(bad_request("corps invalide")) };
        let caller_key = unb64(&caller.sig_pub).unwrap_or_default();
        let sites_of = |kid: &str| self.active_sites(kid);
        let wraps = self.check_wraps2(&room.id, &caller_key, list, None, None, &sites_of)?;
        let current = self.room()?.ok_or_else(HttpError::internal)?;
        if wraps.iter().any(|w| w.epoch > current.epoch) {
            return Err(HttpError::new(409, "epoch_conflict", "époque inexistante : utilisez la rotation de clé").extra("epoch", json!(current.epoch)));
        }
        for w in &wraps {
            let Some(sites) = self.active_sites(&w.kid) else { return Err(HttpError::new(409, "not_active", "destinataire non actif")) };
            if !covers_domain(&sites, &w.domain) {
                return Err(HttpError::new(403, "domain_not_covered", "le destinataire n'a pas accès à ce domaine"));
            }
        }
        self.tx(|| {
            self.assert_new_wraps2(&wraps)?;
            for w in &wraps {
                self.insert_wrap2(w, &caller.kid)?;
            }
            Ok(())
        })?;
        json(json!({ "count": wraps.len() }))
    }

    fn active_sites(&self, kid: &str) -> Option<String> {
        self.member(kid).ok().flatten().filter(|m| m.status == "active").map(|m| m.sites)
    }

    /// First wrap wins (V2.10): an (epoch, domain, member) with a different wrap is refused; an identical retry passes.
    fn assert_new_wraps2(&self, wraps: &[Wrap2]) -> R<()> {
        for w in wraps {
            let row: Vec<Value> = self.q("SELECT wrap FROM wraps2 WHERE epoch = ? AND domain = ? AND kid = ?", a!(w.epoch, w.domain.as_str(), w.kid.as_str()))?;
            if row.first().is_some_and(|r| r["wrap"].as_str() != Some(w.wrap.as_str())) {
                return Err(HttpError::new(409, "wrap_exists", "une clé existe déjà pour ce domaine : relisez les clés")
                    .extra("epoch", json!(w.epoch))
                    .extra("domain", json!(w.domain)));
            }
        }
        Ok(())
    }

    fn insert_wrap2(&self, w: &Wrap2, by: &str) -> R<()> {
        self.x(
            "INSERT OR REPLACE INTO wraps2 (epoch, domain, kid, wrap, by, sig) VALUES (?, ?, ?, ?, ?, ?)",
            a!(w.epoch, w.domain.as_str(), w.kid.as_str(), w.wrap.as_str(), by, w.sig.as_str()),
        )?;
        Ok(())
    }

    /// Validates v2 wraps `{epoch?, domain, kid?, wrap, sig}` (PAIE-WRAPSIG-v2).
    fn check_wraps2(
        &self,
        room_id: &str,
        wrapper_key: &[u8],
        list: &[Value],
        fixed_epoch: Option<i64>,
        fixed_kid: Option<&str>,
        sites_of: &dyn Fn(&str) -> Option<String>,
    ) -> R<Vec<Wrap2>> {
        if list.is_empty() || list.len() > L::WRAPS2 {
            return Err(bad_request("liste de clés invalide"));
        }
        let mut out = vec![];
        let mut seen = HashSet::new();
        for item in list {
            let Some(item) = item.as_object() else { return Err(bad_request("clé invalide")) };
            if !has(item, "domain") {
                return Err(protocol_mismatch(2));
            }
            let epoch = match fixed_epoch {
                Some(e) => Some(e),
                None => as_int(item.get("epoch"), 1.0, 1e9),
            }
            .filter(|e| (1..=1_000_000_000).contains(e));
            let kid = fixed_kid.map(String::from).unwrap_or_else(|| js_string(item.get("kid")));
            let domain = item.get("domain").and_then(Value::as_str).filter(|d| is_domain(d));
            let wrap = b64_field(item, "wrap").filter(|w| w.len() == L::WRAP_BYTES);
            let sig = b64_field(item, "sig");
            let (Some(epoch), true, Some(domain), Some(wrap), Some(sig)) = (epoch, is_kid(&kid), domain, wrap, sig) else {
                return Err(bad_request("clé invalide"));
            };
            if !seen.insert(format!("{epoch}/{domain}/{kid}")) {
                return Err(bad_request("clé en double"));
            }
            let Some(sites) = sites_of(&kid) else { return Err(bad_request("destinataire inconnu")) };
            if !covers_domain(&sites, domain) {
                return Err(HttpError::new(403, "domain_not_covered", "le destinataire n'a pas accès à ce domaine"));
            }
            if !verify_ed25519(wrapper_key, &canonical_wrap_sig2(room_id, epoch, domain, &kid, &sha256_hex(&wrap)), &sig) {
                return Err(bad_request("signature de clé invalide"));
            }
            out.push(Wrap2 { epoch, domain: domain.to_string(), kid, wrap: b64(&wrap), sig: b64(&sig) });
        }
        Ok(out)
    }

    /// Validates signed v1 wraps; `target` names the (raw) epoch and the recipient of each.
    fn check_wraps(&self, room_id: &str, wrapper_key: &[u8], list: &[Value], target: impl Fn(&Map<String, Value>) -> (Option<Value>, String)) -> R<Vec<Wrap1>> {
        if list.is_empty() || list.len() as i64 > L::MEMBERS {
            return Err(bad_request("liste de clés invalide"));
        }
        let mut out = vec![];
        let mut seen = HashSet::new();
        for item in list {
            let Some(item) = item.as_object() else { return Err(bad_request("clé invalide")) };
            let (epoch, kid) = target(item);
            let epoch = as_int(epoch.as_ref(), 1.0, 1e9);
            let wrap = b64_field(item, "wrap").filter(|w| w.len() == L::WRAP_BYTES);
            let sig = b64_field(item, "sig");
            let (Some(epoch), true, Some(wrap), Some(sig)) = (epoch, is_kid(&kid), wrap, sig) else { return Err(bad_request("clé invalide")) };
            if !seen.insert(format!("{epoch}/{kid}")) {
                return Err(bad_request("clé en double"));
            }
            if self.member(&kid)?.is_none() {
                return Err(bad_request("destinataire inconnu"));
            }
            if !verify_ed25519(wrapper_key, &canonical_wrap_sig(room_id, epoch, &kid, &sha256_hex(&wrap)), &sig) {
                return Err(bad_request("signature de clé invalide"));
            }
            out.push(Wrap1 { epoch, kid, wrap: b64(&wrap), sig: b64(&sig) });
        }
        Ok(out)
    }

    // -------------------------------------------------------------- tokens

    fn create_token(&self, room: &RoomRow, caller: &MemberRow, body: &[u8]) -> R<Response> {
        require_admin(caller)?;
        let input = parse_json(body)?;
        let Some(input) = input.as_object() else { return Err(bad_request("corps invalide")) };
        let v2 = room.protocol == 2;
        if v2 != has(input, "kind") {
            return Err(protocol_mismatch(room.protocol));
        }
        let kind = if v2 {
            match input.get("kind").and_then(Value::as_str).filter(|k| is_grant_kind(k)) {
                Some(k) => k.to_string(),
                None => return Err(bad_request("type d'installation invalide")),
            }
        } else {
            String::new()
        };
        let or_default = |k: &str, d: i64| match input.get(k) {
            None | Some(Value::Null) => json!(d),
            Some(v) => v.clone(),
        };
        let max_uses = or_default("maxUses", room.token_max_uses);
        let ttl = or_default("ttlSeconds", L::DEFAULT_TOKEN_TTL_S);
        let id = input.get("id").and_then(Value::as_str).filter(|i| is_token_id(i));
        let secret_hash = input.get("secretHash").and_then(Value::as_str).filter(|h| is_hash(h));
        let (Some(id), Some(secret_hash)) = (id, secret_hash) else { return Err(bad_request("jeton invalide")) };
        let role = input.get("role").and_then(Value::as_str).filter(|r| is_role(r) && *r != "owner");
        let sites = input.get("sites").and_then(Value::as_str).filter(|s| is_sites(s));
        let (Some(role), Some(sites)) = (role, sites) else { return Err(bad_request("rôle ou sites invalides")) };
        if v2 {
            self.require_grant(room, caller, role, sites, &kind)?;
        } else if !can_grant(&caller.role, &caller.sites, role, sites) {
            return Err(HttpError::new(403, "forbidden_grant", "vous ne pouvez pas accorder ce rôle"));
        }
        let Some(max_uses) = as_int(Some(&max_uses), 1.0, room.token_max_uses as f64) else {
            return Err(bad_request(format!("nombre d'utilisations entre 1 et {}", room.token_max_uses)));
        };
        let Some(ttl) = as_int(Some(&ttl), L::MIN_TOKEN_TTL_S as f64, L::MAX_TOKEN_TTL_S as f64) else {
            return Err(bad_request("durée de validité invalide"));
        };
        let sealed = input.get("sealed").and_then(Value::as_str).filter(|s| s.encode_utf16().count() <= L::SEALED && unb64(s).is_some());
        let sealed_epoch = as_int(input.get("sealedEpoch"), 1.0, room.epoch as f64);
        let (Some(sealed), Some(sealed_epoch)) = (sealed, sealed_epoch) else { return Err(bad_request("invitation scellée invalide")) };
        let now = now();
        let active = self.count("SELECT count(*) AS n FROM tokens WHERE revoked = 0 AND expires_at > ? AND uses < max_uses", a!(now))?;
        if active >= L::ACTIVE_TOKENS {
            return Err(HttpError::new(429, "too_many_tokens", "trop d'invitations actives"));
        }
        if !self.q::<Value>("SELECT 1 FROM tokens WHERE id = ?", a!(id))?.is_empty() {
            return Err(HttpError::new(409, "token_exists", "jeton déjà enregistré"));
        }
        let expires_at = now + ttl * 1000;
        self.x(
            "INSERT INTO tokens (id, secret_hash, role, sites, max_uses, expires_at, created_by, created_at, sealed, sealed_epoch, kind) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
            a!(id, secret_hash, role, sites, max_uses, expires_at, caller.kid.as_str(), now, sealed, sealed_epoch, kind.as_str()),
        )?;
        let mut out = json!({ "id": id, "role": role, "sites": sites, "maxUses": max_uses, "uses": 0, "expiresAt": expires_at, "revoked": false, "sealed": sealed, "sealedEpoch": sealed_epoch });
        if v2 {
            out["kind"] = json!(kind);
        }
        json_status(out, 201)
    }

    fn list_tokens(&self, room: &RoomRow, caller: &MemberRow) -> R<Response> {
        require_admin(caller)?;
        let v2 = room.protocol == 2;
        let rows: Vec<Value> = self.q(
            "SELECT id, role, sites, max_uses, uses, expires_at, created_by, revoked, sealed, sealed_epoch, kind FROM tokens ORDER BY created_at DESC LIMIT 200",
            a!(),
        )?;
        let tokens: Vec<Value> = rows
            .iter()
            .map(|r| {
                let mut t = json!({
                    "id": r["id"], "role": r["role"], "sites": r["sites"], "maxUses": r["max_uses"], "uses": r["uses"], "expiresAt": r["expires_at"],
                    "createdBy": r["created_by"], "revoked": r["revoked"].as_i64() == Some(1), "sealed": r["sealed"], "sealedEpoch": r["sealed_epoch"],
                });
                if v2 {
                    t["kind"] = r["kind"].clone();
                }
                t
            })
            .collect();
        json(json!({ "tokens": tokens }))
    }

    fn revoke_token(&self, caller: &MemberRow, id: &str) -> R<Response> {
        require_admin(caller)?;
        if self.x("UPDATE tokens SET revoked = 1 WHERE id = ?", a!(id))? == 0 {
            return Err(HttpError::new(404, "not_found", "jeton inconnu"));
        }
        json(json!({ "id": id, "revoked": true }))
    }

    // -------------------------------------------------------------- events

    fn append_event(&self, room: &RoomRow, author: &MemberRow, body: &[u8]) -> R<Response> {
        let input = parse_json(body)?;
        let Some(input) = input.as_object() else { return Err(bad_request("corps invalide")) };
        // V3.10 `bid` (optional, unsigned): the same id on every retry of one post. A retry of a post that was
        // appended is answered 409 duplicate with the head instead of being judged again; 0.5.x clients omit it.
        let bid = match input.get("bid") {
            None | Some(Value::Null) => None,
            Some(Value::String(b)) if (8..=64).contains(&b.len()) && b.bytes().all(|c| c.is_ascii_alphanumeric() || c == b'-' || c == b'_') => Some(b.clone()),
            Some(_) => return Err(bad_request("identifiant d'envoi invalide")),
        };
        if let Some(bid) = &bid {
            let seen: Vec<Value> = self.q("SELECT seq FROM event_bids WHERE kid = ? AND bid = ? AND at > ?", a!(author.kid.as_str(), bid.as_str(), now() - BID_TTL_MS))?;
            if let Some(first) = seen.first() {
                let current = self.room()?.ok_or_else(HttpError::internal)?;
                return Err(HttpError::new(409, "duplicate", "envoi déjà reçu")
                    .extra("seq", first["seq"].clone())
                    .extra("head", json!({ "seq": current.head_seq, "hash": current.head_hash })));
            }
        }
        let (event, size) = self.append_value(room, author, input, bid.as_deref())?;
        self.wake(|_| true);
        self.mirror_events(&room.id, &author.kid, 1, size, event["seq"].as_i64().unwrap_or(0));
        json_status(json!({ "event": event }), 201)
    }

    /// Analytics mirror of appended events (one D1 batch per request, however many events it carried).
    fn mirror_events(&self, room_id: &str, kid: &str, count: i64, size: i64, seq: i64) {
        let now = now();
        let env = self.env.clone();
        let (room_id, kid) = (room_id.to_string(), kid.to_string());
        self.state.wait_until(async move {
            let run = async {
                let db = env.d1("DB")?;
                let s1 = db
                    .prepare("UPDATE rooms SET event_count = event_count + ?, event_bytes = event_bytes + ?, head_seq = ?, last_event_at = ? WHERE id = ?")
                    .bind(&[jn(count), jn(size), jn(seq), jn(now), js(&room_id)])?;
                let s2 = db
                    .prepare("UPDATE members SET events = events + ?, bytes_in = bytes_in + ?, last_seen_at = ? WHERE room_id = ? AND kid = ?")
                    .bind(&[jn(count), jn(size), jn(now), js(&room_id), js(&kid)])?;
                db.batch(vec![s1, s2]).await
            };
            if let Err(e) = run.await {
                console_error!("analytics mirror {e}");
            }
        });
    }

    /// Validates and appends one event (`POST /events` body or a batch record); returns it and its ct size.
    fn append_value(&self, room: &RoomRow, author: &MemberRow, input: &Map<String, Value>, bid: Option<&str>) -> R<(Value, i64)> {
        let v2 = room.protocol == 2;
        if v2 != has(input, "domain") {
            return Err(protocol_mismatch(room.protocol));
        }
        let domain = input.get("domain").and_then(Value::as_str).unwrap_or_default().to_string();
        if v2 && !is_domain(&domain) {
            return Err(bad_request("domaine invalide"));
        }
        let ct = b64_field(input, "ct").filter(|c| c.len() >= 28);
        let sig = b64_field(input, "sig").filter(|s| s.len() == 64);
        let seq = as_int(input.get("seq"), 1.0, 9_007_199_254_740_991.0);
        let prev = input.get("prev").and_then(Value::as_str).filter(|p| is_hash(p));
        let ts = as_int(input.get("ts"), 0.0, 1e15);
        let epoch = as_int(input.get("epoch"), 1.0, 1e9);
        let scope = input.get("scope").and_then(Value::as_str).filter(|s| is_scope(s));
        let (Some(seq), Some(prev), Some(ts), Some(epoch), Some(scope), Some(ct), Some(sig)) = (seq, prev, ts, epoch, scope, ct, sig) else {
            return Err(bad_request("événement invalide"));
        };
        if ct.len() > L::CIPHERTEXT {
            return Err(HttpError::new(413, "too_large", "événement trop volumineux"));
        }
        if !role_allows(&author.role, scope) {
            return Err(HttpError::new(403, "forbidden_scope", format!("le rôle {} ne peut pas modifier {scope}", author.role)));
        }
        let forbidden_domain = || HttpError::new(403, "forbidden_domain", format!("vos sites ne couvrent pas le domaine {domain}"));
        if v2 && !covers_domain(&author.sites, &domain) {
            return Err(forbidden_domain());
        }
        if (now() - ts).abs() > L::EVENT_SKEW_MS {
            return Err(HttpError::new(400, "bad_timestamp", "horodatage hors délai"));
        }
        let ct_hash = sha256_hex(&ct);
        let canonical = if v2 {
            canonical_event2(&room.id, seq, prev, &author.kid, ts, epoch, scope, &domain, &ct_hash)
        } else {
            canonical_event(&room.id, seq, prev, &author.kid, ts, epoch, scope, &ct_hash)
        };
        if !verify_ed25519(&unb64(&author.sig_pub).unwrap_or_default(), &canonical, &sig) {
            return Err(HttpError::new(400, "bad_signature", "signature d'événement invalide"));
        }
        let hash = event_hash(&canonical, &sig);
        let current = self.room()?.ok_or_else(HttpError::internal)?;
        let fresh = self.member(&author.kid)?.filter(|m| m.status == "active").ok_or_else(|| HttpError::new(403, "revoked", "membre révoqué"))?;
        if v2 && !covers_domain(&fresh.sites, &domain) {
            return Err(forbidden_domain());
        }
        if current.suspended != 0 {
            return Err(HttpError::new(403, "suspended", "salle suspendue par l'opérateur"));
        }
        if epoch != current.epoch {
            return Err(HttpError::new(409, "stale_epoch", "clé de groupe périmée").extra("epoch", json!(current.epoch)));
        }
        if seq != current.head_seq + 1 || prev != current.head_hash {
            return Err(HttpError::new(409, "conflict", "la chaîne a avancé, resynchronisez").extra("head", json!({ "seq": current.head_seq, "hash": current.head_hash })));
        }
        let (ct_b64, sig_b64) = (b64(&ct), b64(&sig));
        let event = if v2 {
            json!({ "seq": seq, "prev": prev, "author": author.kid, "ts": ts, "epoch": epoch, "scope": scope, "domain": domain, "ct": ct_b64, "sig": sig_b64, "hash": hash })
        } else {
            json!({ "seq": seq, "prev": prev, "author": author.kid, "ts": ts, "epoch": epoch, "scope": scope, "ct": ct_b64, "sig": sig_b64, "hash": hash })
        };
        self.tx(|| {
            self.x(
                "INSERT INTO events (seq, prev, author, ts, epoch, scope, ct, sig, hash, size, domain) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
                a!(seq, prev, author.kid.as_str(), ts, epoch, scope, ct_b64.as_str(), sig_b64.as_str(), hash.as_str(), ct.len() as i64, if v2 { domain.as_str() } else { "" }),
            )?;
            self.x("UPDATE room SET head_seq = ?, head_hash = ?", a!(seq, hash.as_str()))?;
            if let Some(bid) = bid {
                let now = now();
                self.x("DELETE FROM event_bids WHERE at <= ?", a!(now - BID_TTL_MS))?;
                self.x("INSERT OR REPLACE INTO event_bids (kid, bid, seq, at) VALUES (?, ?, ?, ?)", a!(author.kid.as_str(), bid, seq, now))?;
            }
            Ok(())
        })?;
        self.broadcast(&json!({ "t": "event", "event": event }));
        Ok((event, ct.len() as i64))
    }

    /// A page of events after `after` (≤ `limit`, ≤ 1 MiB of ciphertext), charged to the reader.
    fn events_page(&self, room: &RoomRow, member: &MemberRow, after: i64, limit: i64) -> R<(Vec<Value>, Value, bool)> {
        let columns = if room.protocol == 2 { "seq, prev, author, ts, epoch, scope, domain, ct, sig, hash" } else { "seq, prev, author, ts, epoch, scope, ct, sig, hash" };
        let rows: Vec<Value> = self.q(&format!("SELECT {columns} FROM events WHERE seq > ? ORDER BY seq LIMIT ?"), a!(after, limit))?;
        let mut events = vec![];
        let mut bytes: i64 = 0;
        // V3.10: a page never costs more than the bucket can hold after the request's own up-front charge, nor
        // more than it holds now; the first event always goes (a reader catching up gets smaller pages, and a 429
        // only when not even one event is affordable yet, with a Retry-After it can meet).
        let cap = (L::PAGE_BYTES as f64).min(bucket_capacity(room.rate_limit_bps as f64) - L::MIN_COST).min(self.available(room, &member.kid)) as i64;
        for row in rows {
            let size = row["ct"].as_str().map(|c| c.len()).unwrap_or(0) as i64 + 400;
            if !events.is_empty() && bytes + size > cap {
                break;
            }
            events.push(row);
            bytes += size;
        }
        self.charge(room, &member.kid, bytes as f64)?;
        let more = events.last().is_some_and(|l| l["seq"].as_i64().unwrap_or(0) < room.head_seq);
        let env = self.env.clone();
        let (room_id, kid) = (room.id.clone(), member.kid.clone());
        self.state.wait_until(async move {
            if let Ok(db) = env.d1("DB") {
                if let Ok(stmt) = db.prepare("UPDATE members SET bytes_out = bytes_out + ? WHERE room_id = ? AND kid = ?").bind(&[jn(bytes), js(&room_id), js(&kid)]) {
                    let _ = stmt.run().await;
                }
            }
        });
        Ok((events, json!({ "seq": room.head_seq, "hash": room.head_hash }), more))
    }

    fn list_events(&self, req: &Request, url: &Url, room: &RoomRow, member: &MemberRow) -> R<Response> {
        let after = int_param(url, "after", 0, 0, 9_007_199_254_740_991);
        let limit = int_param(url, "limit", L::DEFAULT_PAGE_EVENTS, 1, L::PAGE_EVENTS);
        let (Some(after), Some(limit)) = (after, limit) else { return Err(bad_request("pagination invalide")) };
        let (events, head, more) = self.events_page(room, member, after, limit)?;
        let accept = req.headers().get("accept").ok().flatten().unwrap_or_default();
        if accept.contains(crate::binary::CONTENT_TYPE) {
            // V3.9: the same page as a binary events frame.
            let frame = crate::binary::encode_events(&events, room.head_seq, &room.head_hash, more).ok_or_else(HttpError::internal)?;
            let headers = Headers::new();
            let _ = headers.set("content-type", crate::binary::CONTENT_TYPE);
            let _ = headers.set("cache-control", "no-store");
            let _ = headers.set("x-content-type-options", "nosniff");
            return Ok(ResponseBuilder::new().with_headers(headers).fixed(frame));
        }
        json(json!({ "events": events, "head": head, "more": more }))
    }

    // ------------------------------------------------------------- batch and presence (V3.9)

    /// POST /batch: many events (each a full signed chain event) and a presence update in one request. Events are
    /// appended in order; the first refusal stops the batch and its error carries `appended` and the head.
    fn batch(&self, room: &RoomRow, member: &MemberRow, body: &[u8]) -> R<Response> {
        let items = crate::binary::decode_batch(body, room.protocol == 2).ok_or_else(|| bad_request("trame invalide"))?;
        let (mut appended, mut bytes, mut last_seq) = (0i64, 0i64, 0i64);
        let mut failure = None;
        for item in &items {
            match item {
                crate::binary::BatchItem::Event(m) => match self.append_value(room, member, m, None) {
                    Ok((event, size)) => {
                        appended += 1;
                        bytes += size;
                        last_seq = event["seq"].as_i64().unwrap_or(0);
                    }
                    Err(e) => {
                        failure = Some(e);
                        break;
                    }
                },
                crate::binary::BatchItem::Presence { state, view } => {
                    if let Err(e) = self.set_presence(member, *state, view) {
                        failure = Some(e);
                        break;
                    }
                }
            }
        }
        if appended > 0 {
            self.wake(|_| true);
            self.mirror_events(&room.id, &member.kid, appended, bytes, last_seq);
        }
        let current = self.room()?.ok_or_else(HttpError::internal)?;
        let head = json!({ "seq": current.head_seq, "hash": current.head_hash });
        if let Some(e) = failure {
            return Err(e.extra("appended", json!(appended)).extra("head", head));
        }
        json(json!({ "appended": appended, "head": head, "presence": self.presence_list()? }))
    }

    /// Presence (live face-pile): coalesced. The stored row is rewritten only on a change or every 15 s, and a
    /// change is pushed over the WebSocket; nothing is sent for a heartbeat that changes nothing.
    fn set_presence(&self, member: &MemberRow, state: u8, view: &str) -> R<()> {
        if state > 3 || view.len() > 64 || view.chars().any(|c| (c as u32) < 0x20 || c as u32 == 0x7f) {
            return Err(bad_request("présence invalide"));
        }
        let now = now();
        let row: Vec<Value> = self.q("SELECT state, view, at FROM presence WHERE kid = ?", a!(member.kid.as_str()))?;
        let changed = row.first().is_none_or(|r| r["state"].as_i64() != Some(state as i64) || r["view"].as_str() != Some(view));
        if !changed && row.first().is_some_and(|r| now - r["at"].as_i64().unwrap_or(0) < 15_000) {
            return Ok(());
        }
        self.x("INSERT OR REPLACE INTO presence (kid, state, view, at) VALUES (?, ?, ?, ?)", a!(member.kid.as_str(), state as i64, view, now))?;
        if changed {
            self.broadcast(&json!({ "t": "presence", "kid": member.kid, "state": state, "view": view, "at": now }));
        }
        Ok(())
    }

    /// Members seen in the last 90 s with a non-offline state.
    fn presence_list(&self) -> R<Vec<Value>> {
        self.q("SELECT kid, state, view, at FROM presence WHERE state > 0 AND at > ? ORDER BY kid", a!(now() - 90_000))
    }

    // ----------------------------------------------------------- websocket

    fn websocket(&self, req: &Request, room: &RoomRow, member: &MemberRow) -> R<Response> {
        let upgrade = req.headers().get("upgrade").ok().flatten().unwrap_or_default();
        if !upgrade.eq_ignore_ascii_case("websocket") {
            return Err(HttpError::new(426, "upgrade_required", "WebSocket requis"));
        }
        let pair = WebSocketPair::new()?;
        self.state.accept_websocket_with_tags(&pair.server, &[member.kid.as_str()]);
        let _ = pair.server.send_with_str(json!({ "t": "hello", "head": { "seq": room.head_seq, "hash": room.head_hash }, "epoch": room.epoch }).to_string());
        Ok(Response::from_websocket(pair.client)?)
    }

    // ------------------------------------------------------------- signals (V3.1)

    /// 120 signals per member per sliding minute, counted from the stored signals (survives hibernation).
    fn signal_rate(&self, kid: &str) -> R<()> {
        let now = now();
        let rows: Vec<Value> = self.q(
            "SELECT count(*) AS n, min(received_at) AS first FROM signals WHERE sender = ? AND received_at > ?",
            a!(kid, now - 60_000),
        )?;
        let n = rows.first().and_then(|r| r["n"].as_i64()).unwrap_or(0);
        if n >= L::SIGNALS_PER_MINUTE as i64 {
            let first = rows.first().and_then(|r| r["first"].as_i64()).unwrap_or(now);
            let retry = 1.max((first + 60_000 - now + 999) / 1000);
            return Err(HttpError::new(429, "signal_rate_limited", "trop de signaux, réessayez dans un instant")
                .extra("retryAfter", json!(retry))
                .header("retry-after", retry.to_string()));
        }
        Ok(())
    }

    fn post_signal(&self, room: &RoomRow, author: &MemberRow, body: &[u8]) -> R<Response> {
        let input = parse_json(body)?;
        let Some(input) = input.as_object() else { return Err(bad_request("corps invalide")) };
        let invalid = || bad_request("signal invalide");
        let id = input.get("id").and_then(Value::as_str).filter(|i| unb64(i).is_some_and(|b| b.len() == 16)).ok_or_else(invalid)?;
        let to = input.get("to").and_then(Value::as_str).filter(|t| *t == "*" || is_kid(t)).ok_or_else(invalid)?;
        let kind = input.get("kind").and_then(Value::as_str).filter(|k| is_signal_kind(k)).ok_or_else(invalid)?;
        let ts = as_int(input.get("ts"), 0.0, 1e15).ok_or_else(invalid)?;
        let epoch = as_int(input.get("epoch"), 1.0, room.epoch as f64).ok_or_else(invalid)?;
        if input.get("domain").and_then(Value::as_str) != Some("*") {
            return Err(invalid());
        }
        let ct_text = input.get("ct").and_then(Value::as_str).ok_or_else(invalid)?;
        let ct = unb64(ct_text).filter(|c| c.len() >= 28).ok_or_else(invalid)?;
        let sig = b64_field(input, "sig").filter(|s| s.len() == 64).ok_or_else(invalid)?;
        if ct.len() > L::SIGNAL_CT {
            return Err(HttpError::new(413, "too_large", "signal trop volumineux"));
        }
        let now = now();
        if (now - ts).abs() > L::SIGNAL_SKEW_MS {
            return Err(HttpError::new(400, "bad_timestamp", "horodatage hors délai"));
        }
        if to != "*" && self.active_sites(to).is_none() {
            return Err(HttpError::new(409, "not_active", "destinataire non actif"));
        }
        let canonical = canonical_signal(&room.id, id, &author.kid, to, kind, ts, &sha256_hex(&ct));
        if !verify_ed25519(&unb64(&author.sig_pub).unwrap_or_default(), &canonical, &sig) {
            return Err(HttpError::new(400, "bad_signature", "signature de signal invalide"));
        }
        self.x("DELETE FROM signals WHERE expires_at <= ?", a!(now))?;
        self.signal_rate(&author.kid)?;
        if !self.q::<Value>("SELECT 1 FROM signals WHERE id = ?", a!(id))?.is_empty() {
            return Err(HttpError::new(409, "signal_exists", "signal déjà reçu"));
        }
        // At most 500 per room: the oldest are dropped.
        self.x(
            "DELETE FROM signals WHERE id IN (SELECT id FROM signals ORDER BY received_at DESC, rowid DESC LIMIT -1 OFFSET ?)",
            a!(L::SIGNALS_PER_ROOM - 1),
        )?;
        let sig_b64 = b64(&sig);
        // V3.10: the relay orders signals (`seq`, per room, never reused); cursors follow it, not the sender's ts.
        let seq = self.tx(|| {
            self.x("UPDATE room SET signal_seq = signal_seq + 1", a!())?;
            let seq = self.count("SELECT signal_seq AS n FROM room", a!())?;
            self.x(
                "INSERT INTO signals (id, sender, recipient, kind, ts, epoch, domain, ct, sig, received_at, expires_at, seq) VALUES (?, ?, ?, ?, ?, ?, '*', ?, ?, ?, ?, ?)",
                a!(id, author.kid.as_str(), to, kind, ts, epoch, ct_text, sig_b64.as_str(), now, now + L::SIGNAL_TTL_MS, seq),
            )?;
            Ok(seq)
        })?;
        let signal = json!({ "id": id, "from": author.kid, "to": to, "kind": kind, "ts": ts, "epoch": epoch, "domain": "*", "ct": ct_text, "sig": sig_b64, "seq": seq });
        let push = json!({ "t": "signal", "signal": signal }).to_string();
        if to == "*" {
            for ws in self.state.get_websockets() {
                if !self.state.get_tags(&ws).iter().any(|t| *t == author.kid) {
                    let _ = ws.send_with_str(&push);
                }
            }
            let sender = author.kid.clone();
            self.wake(move |k| k != sender);
        } else {
            for ws in self.state.get_websockets_with_tag(to) {
                let _ = ws.send_with_str(&push);
            }
            let to = to.to_string();
            self.wake(move |k| k == to);
        }
        json_status(json!({ "signal": signal }), 201)
    }

    /// V3.10 signal cursor → the seq after which signals are pending, and whether it was a legacy cursor. Below
    /// 10^12 the cursor is a relay seq (`signalsCursor`). From 0.5.x clients it is the largest `ts` they saw (the
    /// sender's clock): it maps to the seq of the signal carrying that ts, else to the first signal the relay
    /// received after it, so a fast sender's ts no longer hides later signals.
    fn signal_floor(&self, kid: &str, after: i64) -> R<(i64, bool)> {
        if after < LEGACY_SIGNAL_CURSOR {
            return Ok((after, false));
        }
        let at_ts: Vec<Value> = self.q(
            "SELECT min(seq) AS n FROM signals WHERE ts = ? AND (recipient = ? OR recipient = '*') AND sender <> ?",
            a!(after, kid, kid),
        )?;
        if let Some(n) = at_ts.first().and_then(|r| r["n"].as_i64()) {
            return Ok((n, true));
        }
        let later: Vec<Value> = self.q("SELECT min(seq) AS n FROM signals WHERE received_at > ?", a!(after))?;
        if let Some(n) = later.first().and_then(|r| r["n"].as_i64()) {
            return Ok((n - 1, true));
        }
        Ok((self.count("SELECT signal_seq AS n FROM room", a!())?, true))
    }

    /// Signals after `floor` (seq order) for `kid`.
    fn pending_signals(&self, kid: &str, floor: i64) -> R<Vec<Value>> {
        let rows: Vec<Value> = self.q(
            "SELECT id, sender, recipient, kind, ts, epoch, domain, ct, sig, seq FROM signals
             WHERE (recipient = ? OR recipient = '*') AND sender <> ? AND seq > ? AND expires_at > ? ORDER BY seq LIMIT ?",
            a!(kid, kid, floor, now(), L::SIGNALS_PER_ROOM),
        )?;
        Ok(rows
            .into_iter()
            .map(|r| json!({ "id": r["id"], "from": r["sender"], "to": r["recipient"], "kind": r["kind"], "ts": r["ts"], "epoch": r["epoch"], "domain": r["domain"], "ct": r["ct"], "sig": r["sig"], "seq": r["seq"] }))
            .collect())
    }

    /// Records what was answered to `kid` and returns the cursor to send back (`signalsCursor`).
    fn signals_answered(&self, kid: &str, floor: i64, signals: &[Value]) -> i64 {
        let last = signals.iter().filter_map(|s| s["seq"].as_i64()).max().unwrap_or(0).max(floor);
        let mut delivered = self.delivered.borrow_mut();
        let mark = delivered.entry(kid.to_string()).or_insert(0);
        *mark = (*mark).max(last);
        last
    }

    fn get_signals(&self, url: &Url, room: &RoomRow, member: &MemberRow) -> R<Response> {
        let Some(after) = int_param(url, "after", 0, 0, 9_007_199_254_740_991) else { return Err(bad_request("pagination invalide")) };
        let (floor, _) = self.signal_floor(&member.kid, after)?;
        // V3.10: as event pages, the answer is cut to what the bucket can pay (at least one signal); the cursor only
        // passes what was answered.
        let cap = (bucket_capacity(room.rate_limit_bps as f64) - L::MIN_COST).min(self.available(room, &member.kid));
        let mut signals = vec![];
        let mut bytes = 0.0;
        for signal in self.pending_signals(&member.kid, floor)? {
            let size = (signal["ct"].as_str().map(str::len).unwrap_or(0) + 300) as f64;
            if !signals.is_empty() && bytes + size > cap {
                break;
            }
            bytes += size;
            signals.push(signal);
        }
        self.charge(room, &member.kid, bytes)?;
        let cursor = self.signals_answered(&member.kid, floor, &signals);
        json(json!({ "signals": signals, "signalsCursor": cursor }))
    }

    // ------------------------------------------------------------- long-poll (V3.7)

    /// Resolves the parked polls of the members `which` selects.
    fn wake(&self, which: impl Fn(&str) -> bool) {
        let mut waiters = self.waiters.borrow_mut();
        let (fire, keep): (Vec<Waiter>, Vec<Waiter>) = std::mem::take(&mut *waiters).into_iter().partition(|w| which(&w.kid));
        *waiters = keep.into_iter().filter(|w| !w.tx.is_canceled()).collect();
        drop(waiters);
        for w in fire {
            let _ = w.tx.send(());
        }
    }

    async fn poll(&self, url: &Url, member: &MemberRow) -> R<Response> {
        let after = int_param(url, "after", 0, 0, 9_007_199_254_740_991);
        let signals_after = int_param(url, "signalsAfter", 0, 0, 9_007_199_254_740_991);
        let wait = int_param(url, "wait", L::POLL_MAX_WAIT_S, 0, L::POLL_MAX_WAIT_S);
        let (Some(after), Some(signals_after), Some(wait)) = (after, signals_after, wait) else { return Err(bad_request("paramètres d'attente invalides")) };
        if let Some(state) = query_param(url, "presence") {
            // V3.9: the presence heartbeat rides on the poll instead of a request of its own.
            let state = state.parse::<u8>().map_err(|_| bad_request("présence invalide"))?;
            self.set_presence(member, state, &query_param(url, "view").unwrap_or_default())?;
        }
        let (floor, legacy) = self.signal_floor(&member.kid, signals_after)?;
        // A legacy cursor stays behind signals with an older ts: only signals not yet answered make the poll ready.
        let ready = |room: &RoomRow| -> R<bool> {
            let mark = if legacy { floor.max(self.delivered.borrow().get(&member.kid).copied().unwrap_or(0)) } else { floor };
            Ok(room.head_seq > after || !self.pending_signals(&member.kid, mark)?.is_empty())
        };
        let room = self.room()?.ok_or_else(HttpError::internal)?;
        if !ready(&room)? && wait > 0 {
            let (tx, rx) = oneshot::channel();
            self.waiters.borrow_mut().push(Waiter { kid: member.kid.clone(), tx });
            let timer = Delay::from(Duration::from_secs(wait as u64));
            let _ = select(rx, timer).await;
        }
        // Re-read everything: the member may have been revoked or the room suspended while parked.
        let room = self.room()?.ok_or_else(HttpError::internal)?;
        let me = self.member(&member.kid)?.ok_or_else(HttpError::internal)?;
        if me.status != "active" {
            return Err(HttpError::new(403, "revoked", "membre révoqué"));
        }
        if room.suspended != 0 {
            return Err(HttpError::new(403, "suspended", "salle suspendue par l'opérateur"));
        }
        let (events, head, more) = self.events_page(&room, &me, after, L::DEFAULT_PAGE_EVENTS)?;
        let signals = self.pending_signals(&me.kid, floor)?;
        let cursor = self.signals_answered(&me.kid, floor, &signals);
        json(json!({ "events": events, "head": head, "more": more, "signals": signals, "signalsCursor": cursor, "epoch": room.epoch, "presence": self.presence_list()? }))
    }

    // ------------------------------------------------------------- backups

    fn require_backups(room: &RoomRow) -> R<()> {
        if room.backup_enabled == 0 {
            return Err(HttpError::new(403, "backup_disabled", "service de sauvegarde non activé pour ce groupe (offre premium)"));
        }
        Ok(())
    }

    fn used_bytes(&self) -> R<i64> {
        self.count("SELECT coalesce(sum(size), 0) AS n FROM backups", a!())
    }

    async fn put_backup(&self, room: &RoomRow, caller: &MemberRow, name: &str, body: &[u8]) -> R<Response> {
        require_room_wide(caller)?;
        Self::require_backups(room)?;
        if body.is_empty() {
            return Err(bad_request("sauvegarde vide"));
        }
        let existing: Vec<Value> = self.q("SELECT size FROM backups WHERE name = ?", a!(name))?;
        let previous = existing.first().and_then(|r| r["size"].as_i64()).unwrap_or(0);
        if room.backup_used_bytes - previous + body.len() as i64 > room.backup_quota_bytes {
            return Err(HttpError::new(413, "quota_exceeded", "quota de sauvegarde dépassé"));
        }
        let mut meta = HashMap::new();
        meta.insert("by".to_string(), caller.kid.clone());
        self.env.bucket("BACKUPS")?.put(format!("rooms/{}/{name}", room.id), body.to_vec()).custom_metadata(meta).execute().await?;
        let now = now();
        self.x("INSERT OR REPLACE INTO backups VALUES (?, ?, ?, ?)", a!(name, body.len() as i64, now, caller.kid.as_str()))?;
        let used = self.used_bytes()?;
        self.x("UPDATE room SET backup_used_bytes = ?", a!(used))?;
        self.db()?.prepare("UPDATE rooms SET backup_used_bytes = ? WHERE id = ?").bind(&[jn(used), js(&room.id)])?.run().await?;
        json_status(json!({ "name": name, "size": body.len(), "usedBytes": used }), 201)
    }

    fn list_backups(&self, room: &RoomRow) -> R<Response> {
        Self::require_backups(room)?;
        let backups: Vec<Value> = self.q("SELECT name, size, created_at AS createdAt, created_by AS createdBy FROM backups ORDER BY created_at DESC", a!())?;
        json(json!({ "backups": backups, "usedBytes": room.backup_used_bytes, "quotaBytes": room.backup_quota_bytes }))
    }

    async fn get_backup(&self, room: &RoomRow, member: &MemberRow, name: &str) -> R<Response> {
        Self::require_backups(room)?;
        let row: Vec<Value> = self.q("SELECT size FROM backups WHERE name = ?", a!(name))?;
        let not_found = || HttpError::new(404, "not_found", "sauvegarde introuvable");
        let size = row.first().and_then(|r| r["size"].as_f64()).ok_or_else(not_found)?;
        // Downloads draw on the member's budget, capped at what a full bucket holds after the request's up-front
        // charge (V3.10: capped at the whole bucket, a large download could never be paid).
        self.charge(room, &member.kid, size.min(bucket_capacity(room.rate_limit_bps as f64) - L::MIN_COST))?;
        let object = self.env.bucket("BACKUPS")?.get(format!("rooms/{}/{name}", room.id)).execute().await?.ok_or_else(not_found)?;
        let body = object.body().ok_or_else(not_found)?.response_body()?;
        let headers = Headers::new();
        let _ = headers.set("content-type", "application/octet-stream");
        let _ = headers.set("cache-control", "no-store");
        Ok(ResponseBuilder::new().with_headers(headers).body(body))
    }

    async fn delete_backup(&self, room: &RoomRow, caller: &MemberRow, name: &str) -> R<Response> {
        require_room_wide(caller)?;
        self.env.bucket("BACKUPS")?.delete(format!("rooms/{}/{name}", room.id)).await?;
        self.x("DELETE FROM backups WHERE name = ?", a!(name))?;
        let used = self.used_bytes()?;
        self.x("UPDATE room SET backup_used_bytes = ?", a!(used))?;
        self.db()?.prepare("UPDATE rooms SET backup_used_bytes = ? WHERE id = ?").bind(&[jn(used), js(&room.id)])?.run().await?;
        json(json!({ "name": name, "deleted": true }))
    }

    // ---------------------------------------------------------- key backup

    /// V2.6: the owner's passphrase-sealed identity, stored in D1.
    async fn key_backup(&self, room: &RoomRow, caller: &MemberRow, method: &Method, body: &[u8]) -> R<Response> {
        if room.protocol != 2 {
            return Err(protocol_mismatch(1));
        }
        if caller.kid != room.owner_kid {
            return Err(HttpError::new(403, "forbidden", "réservé au propriétaire du groupe"));
        }
        let db = self.db()?;
        if *method == Method::Delete {
            let result = db.prepare("DELETE FROM key_backups WHERE room_id = ?").bind(&[js(&room.id)])?.run().await?;
            if result.meta()?.and_then(|m| m.changes).unwrap_or(0) == 0 {
                return Err(HttpError::new(404, "not_found", "aucune sauvegarde de clés"));
            }
            return json(json!({ "room": room.id, "deleted": true }));
        }
        let blob = parse_key_backup(&parse_json(body)?)?;
        let now = now();
        db.prepare("INSERT INTO key_backups (room_id, blob, updated_at) VALUES (?, ?, ?) ON CONFLICT (room_id) DO UPDATE SET blob = excluded.blob, updated_at = excluded.updated_at")
            .bind(&[js(&room.id), js(&blob), jn(now)])?
            .run()
            .await?;
        json(json!({ "room": room.id, "updatedAt": now }))
    }

    // ------------------------------------------------------------ internal

    /// Called by the Worker for operator actions (and by tests); never reachable from outside.
    async fn internal(&self, req: &mut Request, path: &str) -> R<Response> {
        if path == "/internal/upgrade" {
            upgrade_schema(&self.sql)?;
            return json(json!({ "ok": true }));
        }
        let room = self.room()?.ok_or_else(|| HttpError::new(404, "room_not_found", "salle inconnue"))?;
        if path == "/internal/settings" && req.method() == Method::Post {
            let patch = parse_json(&req.bytes().await?)?;
            let int = |k: &str, d: i64| patch.get(k).and_then(Value::as_i64).unwrap_or(d);
            let flag = |k: &str, d: i64| patch.get(k).and_then(Value::as_bool).map(|b| b as i64).unwrap_or(d);
            let next = (
                int("rateLimitBps", room.rate_limit_bps),
                int("tokenMaxUses", room.token_max_uses),
                flag("backupEnabled", room.backup_enabled),
                int("backupQuotaBytes", room.backup_quota_bytes),
                flag("suspended", room.suspended),
                int("maxClonesPerSite", room.max_clones_per_site),
                int("maxBranchSites", room.max_branch_sites),
                int("maxUsersPerInstallation", room.max_users_per_installation),
            );
            self.tx(|| {
                self.x(
                    "UPDATE room SET rate_limit_bps = ?, token_max_uses = ?, backup_enabled = ?, backup_quota_bytes = ?, suspended = ?,
           max_clones_per_site = ?, max_branch_sites = ?, max_users_per_installation = ?",
                    a!(next.0, next.1, next.2, next.3, next.4, next.5, next.6, next.7),
                )?;
                self.outbox(
                    "UPDATE rooms SET rate_limit_bps = ?, token_max_uses = ?, backup_enabled = ?, backup_quota_bytes = ?, suspended = ?,
           max_clones_per_site = ?, max_branch_sites = ?, max_users_per_installation = ? WHERE id = ?",
                    vec![json!(next.0), json!(next.1), json!(next.2), json!(next.3), json!(next.4), json!(next.5), json!(next.6), json!(next.7), json!(room.id)],
                )
            })?;
            self.buckets.borrow_mut().clear();
            self.flush_mirror().await;
            self.broadcast(&json!({ "t": "settings" }));
            let updated = self.room()?.ok_or_else(HttpError::internal)?;
            return json(json!({ "room": room.id, "protocol": updated.protocol, "settings": Self::settings_view(&updated), "limits": Self::limits_view(&updated) }));
        }
        Err(HttpError::new(404, "not_found", "route inconnue"))
    }
}

/// V3.9: a `content-encoding: gzip` body, inflated within the route's limit.
fn inflate(body: Vec<u8>, gzip: bool, limit: usize) -> R<Vec<u8>> {
    if !gzip {
        return Ok(body);
    }
    crate::binary::gunzip(&body, limit).ok_or_else(|| HttpError::new(400, "bad_encoding", "corps compressé invalide ou trop volumineux"))
}

/// The self-signing key of a register / join body (`member.sigPub`, 32 bytes).
fn self_key(body: &[u8], gzip: bool) -> Option<Vec<u8>> {
    let plain;
    let body = if gzip {
        plain = crate::binary::gunzip(body, L::JSON_BODY)?;
        &plain[..]
    } else {
        body
    };
    let input = parse_json(body).ok()?;
    unb64(input.get("member")?.get("sigPub")?.as_str()?).filter(|k| k.len() == 32)
}

/// decodeURIComponent: None on a malformed escape or invalid UTF-8 (URIError in JavaScript).
fn percent_decode(s: &str) -> Option<String> {
    let b = s.as_bytes();
    let mut out = Vec::with_capacity(b.len());
    let mut i = 0;
    while i < b.len() {
        if b[i] == b'%' {
            let hex = std::str::from_utf8(b.get(i + 1..i + 3)?).ok()?;
            out.push(u8::from_str_radix(hex, 16).ok()?);
            i += 3;
        } else {
            out.push(b[i]);
            i += 1;
        }
    }
    String::from_utf8(out).ok()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn signal_kinds() {
        assert!(is_signal_kind("test.ping"));
        assert!(is_signal_kind("keys.rotated"));
        assert!(is_signal_kind("verify.a_b.c"));
        assert!(!is_signal_kind("test."));
        assert!(!is_signal_kind("other.ping"));
        assert!(!is_signal_kind("test.Ping"));
        assert!(!is_signal_kind(&format!("test.{}", "a".repeat(41))));
    }

    #[test]
    fn js_numbers_and_objects() {
        assert_eq!(js_number_of(""), 0.0);
        assert_eq!(js_number_of(" 5 "), 5.0);
        assert_eq!(js_number_of("0x10"), 16.0);
        assert!(js_number_of("abc").is_nan());
        assert_eq!(js_object(vec![("b".into(), json!(1)), ("10".into(), json!(2)), ("2".into(), json!(3))]).to_string(), r#"{"2":3,"10":2,"b":1}"#);
        assert_eq!(percent_decode("a%2Eb"), Some("a.b".into()));
        assert_eq!(percent_decode("a%2"), None);
    }

    #[test]
    fn routes() {
        assert_eq!(route_of(&Method::Get, "state"), Some(Route::State));
        assert_eq!(route_of(&Method::Post, "state"), None);
        assert_eq!(route_of(&Method::Get, "nope"), None);
        assert!(route_of(&Method::Post, &format!("members/{}/admit", "a".repeat(32))).is_some());
        assert!(route_of(&Method::Post, "members/x/admit").is_none());
        assert!(route_of(&Method::Get, "backups/a.bin").is_some());
    }
}
