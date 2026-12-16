//! V3.9 wire format: compact binary frames for the event stream and batched uploads, and gzip request bodies.
//!
//! ```text
//! frame  = "PAIE" u8(version = 1) u8(type) varint(count) record{count} [trailer]
//! varint = unsigned LEB128 (≤ 2^53 − 1)      bytes = varint(len) raw      str = bytes (UTF-8)
//! type 1 (events, relay → client), record:
//!   varint seq, raw32 prev, raw16 author, varint ts, varint epoch, u8 scope, str domain, bytes ct, raw64 sig, raw32 hash
//!   trailer: varint headSeq, raw32 headHash, u8 more
//! type 2 (batch, client → relay), record = u8 tag:
//!   tag 1 event:    varint seq, raw32 prev, varint ts, varint epoch, u8 scope, str domain, bytes ct, raw64 sig
//!   tag 2 presence: u8 state, str view
//! scope: 0 settings, 1 payroll, 2 attendance. domain "" = none (v1 rooms).
//! ```

use crate::crypto::{b64, unb64};
use serde_json::{json, Map, Value};

pub const MAGIC: &[u8; 4] = b"PAIE";
pub const VERSION: u8 = 1;
pub const TYPE_EVENTS: u8 = 1;
pub const TYPE_BATCH: u8 = 2;
pub const CONTENT_TYPE: &str = "application/x-paie-frames";
const SCOPES: [&str; 3] = ["settings", "payroll", "attendance"];

fn hex_to_raw(hex: &str) -> Option<Vec<u8>> {
    if hex.len() % 2 != 0 {
        return None;
    }
    (0..hex.len()).step_by(2).map(|i| u8::from_str_radix(hex.get(i..i + 2)?, 16).ok()).collect()
}

struct Writer(Vec<u8>);

impl Writer {
    fn varint(&mut self, mut v: u64) {
        loop {
            let byte = (v & 0x7f) as u8;
            v >>= 7;
            if v == 0 {
                self.0.push(byte);
                return;
            }
            self.0.push(byte | 0x80);
        }
    }
    fn bytes(&mut self, b: &[u8]) {
        self.varint(b.len() as u64);
        self.0.extend_from_slice(b);
    }
    fn raw(&mut self, b: &[u8], n: usize) -> Option<()> {
        if b.len() != n {
            return None;
        }
        self.0.extend_from_slice(b);
        Some(())
    }
}

pub struct Reader<'a> {
    b: &'a [u8],
    at: usize,
}

impl<'a> Reader<'a> {
    pub fn new(b: &'a [u8]) -> Self {
        Self { b, at: 0 }
    }
    pub fn done(&self) -> bool {
        self.at == self.b.len()
    }
    pub fn u8(&mut self) -> Option<u8> {
        let v = *self.b.get(self.at)?;
        self.at += 1;
        Some(v)
    }
    pub fn varint(&mut self) -> Option<i64> {
        let mut v: u64 = 0;
        for shift in (0..56).step_by(7) {
            let byte = self.u8()?;
            v |= ((byte & 0x7f) as u64) << shift;
            if byte & 0x80 == 0 {
                return (v <= 9_007_199_254_740_991).then_some(v as i64);
            }
        }
        None
    }
    pub fn raw(&mut self, n: usize) -> Option<&'a [u8]> {
        let s = self.b.get(self.at..self.at.checked_add(n)?)?;
        self.at += n;
        Some(s)
    }
    pub fn bytes(&mut self) -> Option<&'a [u8]> {
        let n = usize::try_from(self.varint()?).ok()?;
        self.raw(n)
    }
    pub fn str(&mut self) -> Option<&'a str> {
        std::str::from_utf8(self.bytes()?).ok()
    }
}

/// Encodes stored events (rows of `GET /events`) and the head as an events frame.
pub fn encode_events(events: &[Value], head_seq: i64, head_hash: &str, more: bool) -> Option<Vec<u8>> {
    let mut w = Writer(Vec::with_capacity(64 + events.iter().map(|e| e["ct"].as_str().map_or(0, str::len) * 3 / 4 + 200).sum::<usize>()));
    w.0.extend_from_slice(MAGIC);
    w.0.extend_from_slice(&[VERSION, TYPE_EVENTS]);
    w.varint(events.len() as u64);
    for e in events {
        w.varint(e["seq"].as_u64()?);
        w.raw(&hex_to_raw(e["prev"].as_str()?)?, 32)?;
        w.raw(&hex_to_raw(e["author"].as_str()?)?, 16)?;
        w.varint(e["ts"].as_u64()?);
        w.varint(e["epoch"].as_u64()?);
        w.0.push(SCOPES.iter().position(|s| Some(*s) == e["scope"].as_str())? as u8);
        w.bytes(e.get("domain").and_then(Value::as_str).unwrap_or("").as_bytes());
        w.bytes(&unb64(e["ct"].as_str()?)?);
        w.raw(&unb64(e["sig"].as_str()?)?, 64)?;
        w.raw(&hex_to_raw(e["hash"].as_str()?)?, 32)?;
    }
    w.varint(head_seq as u64);
    w.raw(&hex_to_raw(head_hash)?, 32)?;
    w.0.push(more as u8);
    Some(w.0)
}

pub enum BatchItem {
    /// The event as the JSON body of `POST /events` would carry it (so both paths share one validation).
    Event(Map<String, Value>),
    Presence { state: u8, view: String },
}

/// Decodes a batch frame; None for anything malformed.
pub fn decode_batch(b: &[u8], v2: bool) -> Option<Vec<BatchItem>> {
    let mut r = Reader::new(b);
    if r.raw(4)? != MAGIC || r.u8()? != VERSION || r.u8()? != TYPE_BATCH {
        return None;
    }
    let count = r.varint()?;
    let mut out = Vec::with_capacity(count.min(1000) as usize);
    for _ in 0..count {
        match r.u8()? {
            1 => {
                let seq = r.varint()?;
                let prev = crate::crypto::hex(r.raw(32)?);
                let ts = r.varint()?;
                let epoch = r.varint()?;
                let scope = *SCOPES.get(r.u8()? as usize)?;
                let domain = r.str()?.to_string();
                let ct = b64(r.bytes()?);
                let sig = b64(r.raw(64)?);
                let mut m = Map::new();
                for (k, v) in [("seq", json!(seq)), ("prev", json!(prev)), ("ts", json!(ts)), ("epoch", json!(epoch)), ("scope", json!(scope))] {
                    m.insert(k.into(), v);
                }
                // "" = no domain; a v2 room requires one (and a v1 room refuses one) exactly as the JSON form.
                if !domain.is_empty() || v2 {
                    m.insert("domain".into(), json!(domain));
                }
                m.insert("ct".into(), json!(ct));
                m.insert("sig".into(), json!(sig));
                out.push(BatchItem::Event(m));
            }
            2 => {
                let state = r.u8()?;
                let view = r.str()?.to_string();
                out.push(BatchItem::Presence { state, view });
            }
            _ => return None,
        }
    }
    r.done().then_some(out)
}

/// Gunzips a request body (RFC 1952), refusing anything that inflates beyond `limit` bytes.
pub fn gunzip(data: &[u8], limit: usize) -> Option<Vec<u8>> {
    if data.len() < 18 || data[0] != 0x1f || data[1] != 0x8b || data[2] != 8 {
        return None;
    }
    let flags = data[3];
    let mut at = 10usize;
    if flags & 4 != 0 {
        let n = u16::from_le_bytes([*data.get(at)?, *data.get(at + 1)?]) as usize;
        at += 2 + n;
    }
    for bit in [8u8, 16] {
        if flags & bit != 0 {
            at += data.get(at..)?.iter().position(|&c| c == 0)? + 1;
        }
    }
    if flags & 2 != 0 {
        at += 2;
    }
    let end = data.len().checked_sub(8)?;
    let out = miniz_oxide::inflate::decompress_to_vec_with_limit(data.get(at..end)?, limit).ok()?;
    let crc = u32::from_le_bytes(data[end..end + 4].try_into().ok()?);
    let size = u32::from_le_bytes(data[end + 4..].try_into().ok()?);
    let mut h = crc32fast::Hasher::new();
    h.update(&out);
    (h.finalize() == crc && size == out.len() as u32).then_some(out)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn varints_round_trip() {
        for v in [0u64, 1, 127, 128, 300, 1 << 40, 9_007_199_254_740_991] {
            let mut w = Writer(vec![]);
            w.varint(v);
            assert_eq!(Reader::new(&w.0).varint(), Some(v as i64));
        }
        assert_eq!(Reader::new(&[0x80]).varint(), None);
    }

    #[test]
    fn events_frame_and_batch() {
        let e = json!({ "seq": 1, "prev": "0".repeat(64), "author": "a".repeat(32), "ts": 5, "epoch": 1, "scope": "payroll", "ct": b64(&[1u8; 40]), "sig": b64(&[2u8; 64]), "hash": "b".repeat(64) });
        let f = encode_events(&[e], 1, &"b".repeat(64), false).unwrap();
        assert_eq!(&f[..6], b"PAIE\x01\x01");
        let mut b = vec![];
        b.extend_from_slice(b"PAIE\x01\x02\x02\x01\x01");
        b.extend_from_slice(&[0u8; 32]);
        b.extend_from_slice(&[5, 1, 1, 0, 3, 9, 9, 9]);
        b.extend_from_slice(&[7u8; 64]);
        b.extend_from_slice(&[2, 1, 2, b'h', b'i']);
        let items = decode_batch(&b, false).unwrap();
        assert!(matches!(&items[0], BatchItem::Event(m) if m["seq"] == 1 && !m.contains_key("domain") && m["scope"] == "payroll"));
        assert!(matches!(&items[1], BatchItem::Presence { state: 1, view } if view == "hi"));
        assert!(decode_batch(&b[..b.len() - 1], false).is_none());
    }

    #[test]
    fn gunzips() {
        // gzip of "hello" (python3 -c 'import gzip;print(list(gzip.compress(b"hello", mtime=0)))')
        let gz = [31u8, 139, 8, 0, 0, 0, 0, 0, 0, 255, 203, 72, 205, 201, 201, 7, 0, 134, 166, 16, 54, 5, 0, 0, 0];
        assert_eq!(gunzip(&gz, 100).as_deref(), Some(&b"hello"[..]));
        assert_eq!(gunzip(&gz, 3), None);
        let mut bad = gz;
        bad[20] ^= 1;
        assert_eq!(gunzip(&bad, 100), None);
    }
}
