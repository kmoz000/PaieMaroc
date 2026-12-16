//! Canonical strings and primitives of relay/PROTOCOL.md (port of src/crypto.ts). They must match
//! paie-maroc/internal/relaysync byte for byte (see test/vectors.json and the tests below).

use base64::{
    alphabet,
    engine::{general_purpose::GeneralPurpose, DecodePaddingMode, GeneralPurposeConfig},
    Engine,
};
use ed25519_dalek::{Signature, Verifier, VerifyingKey};
use sha2::{Digest, Sha256};

const B64: GeneralPurpose = GeneralPurpose::new(
    &alphabet::URL_SAFE,
    GeneralPurposeConfig::new()
        .with_encode_padding(false)
        .with_decode_padding_mode(DecodePaddingMode::Indifferent)
        .with_decode_allow_trailing_bits(true),
);

pub fn b64(bytes: &[u8]) -> String {
    B64.encode(bytes)
}

/// Strict base64url without padding; non-canonical spellings are refused (a value has a single spelling).
pub fn unb64(text: &str) -> Option<Vec<u8>> {
    if !text.bytes().all(|c| c.is_ascii_alphanumeric() || c == b'-' || c == b'_') || text.len() % 4 == 1 {
        return None;
    }
    let out = B64.decode(text).ok()?;
    if b64(&out) == text {
        Some(out)
    } else {
        None
    }
}

pub fn hex(bytes: &[u8]) -> String {
    const DIGITS: &[u8; 16] = b"0123456789abcdef";
    let mut out = String::with_capacity(bytes.len() * 2);
    for b in bytes {
        out.push(DIGITS[(b >> 4) as usize] as char);
        out.push(DIGITS[(b & 15) as usize] as char);
    }
    out
}

pub fn sha256(data: &[u8]) -> [u8; 32] {
    Sha256::digest(data).into()
}

pub fn sha256_hex(data: &[u8]) -> String {
    hex(&sha256(data))
}

/// Constant-time comparison of two strings (length is not secret).
pub fn timing_safe_equal(a: &str, b: &str) -> bool {
    let (x, y) = (a.as_bytes(), b.as_bytes());
    let mut diff = x.len() ^ y.len();
    for i in 0..x.len().max(y.len()) {
        diff |= (x.get(i).copied().unwrap_or(0) ^ y.get(i).copied().unwrap_or(0)) as usize;
    }
    diff == 0
}

/// Ed25519 verification (RFC 8032, cofactorless, as WebCrypto in the TypeScript relay).
pub fn verify_ed25519(sig_pub: &[u8], message: &str, signature: &[u8]) -> bool {
    let (Ok(pk), Ok(sig)) = (<[u8; 32]>::try_from(sig_pub), <[u8; 64]>::try_from(signature)) else { return false };
    let Ok(key) = VerifyingKey::from_bytes(&pk) else { return false };
    key.verify(message.as_bytes(), &Signature::from_bytes(&sig)).is_ok()
}

pub fn kid_of(sig_pub: &[u8]) -> String {
    let mut h = sha256_hex(sig_pub);
    h.truncate(32);
    h
}

pub fn keys_hash(sig_pub: &[u8], x_pub: &[u8], kem_pub: &[u8]) -> String {
    let mut h = Sha256::new();
    h.update(b"PAIE-KEYS-v1");
    h.update([0u8]);
    h.update(sig_pub);
    h.update(x_pub);
    h.update(kem_pub);
    hex(&h.finalize())
}

pub fn room_id_of(owner_sig_pub: &[u8], salt: &[u8]) -> String {
    let mut h = sha256_hex(format!("PAIE-ROOM-v1\n{}\n{}", b64(owner_sig_pub), b64(salt)).as_bytes());
    h.truncate(32);
    h
}

pub fn canonical_request(method: &str, path: &str, query: &str, ts: &str, nonce: &str, body_hash: &str) -> String {
    ["PAIE-REQ-v1", method, path, query, ts, nonce, body_hash].join("\n")
}

pub fn canonical_claim(room: &str, kid: &str, role: &str, sites: &str, keys_hash: &str, issuer: &str, iat: i64) -> String {
    format!("PAIE-CLAIM-v1\n{room}\n{kid}\n{role}\n{sites}\n{keys_hash}\n{issuer}\n{iat}")
}

#[allow(clippy::too_many_arguments)]
pub fn canonical_claim2(room: &str, kid: &str, role: &str, sites: &str, keys_hash: &str, issuer: &str, iat: i64, kind: &str) -> String {
    format!("PAIE-CLAIM-v2\n{room}\n{kid}\n{role}\n{sites}\n{keys_hash}\n{issuer}\n{iat}\n{kind}")
}

#[allow(clippy::too_many_arguments)]
pub fn canonical_event(room: &str, seq: i64, prev: &str, author: &str, ts: i64, epoch: i64, scope: &str, ct_hash: &str) -> String {
    format!("PAIE-EVENT-v1\n{room}\n{seq}\n{prev}\n{author}\n{ts}\n{epoch}\n{scope}\n{ct_hash}")
}

#[allow(clippy::too_many_arguments)]
pub fn canonical_event2(
    room: &str, seq: i64, prev: &str, author: &str, ts: i64, epoch: i64, scope: &str, domain: &str, ct_hash: &str,
) -> String {
    format!("PAIE-EVENT-v2\n{room}\n{seq}\n{prev}\n{author}\n{ts}\n{epoch}\n{scope}\n{domain}\n{ct_hash}")
}

pub fn event_hash(canonical: &str, signature: &[u8]) -> String {
    let mut h = Sha256::new();
    h.update(canonical.as_bytes());
    h.update(signature);
    hex(&h.finalize())
}

pub fn canonical_revocation(room: &str, kid: &str, revoker: &str, after_seq: i64, ts: i64) -> String {
    format!("PAIE-REVOKE-v1\n{room}\n{kid}\n{revoker}\n{after_seq}\n{ts}")
}

#[allow(clippy::too_many_arguments)]
pub fn canonical_policy_v2(room: &str, seq: i64, prev: &str, name: &str, value: &str, ts: i64, admitted_hash: &str) -> String {
    format!("PAIE-POLICY-v2\n{room}\n{seq}\n{prev}\n{name}\n{value}\n{ts}\n{admitted_hash}")
}

/// SHA-256 (hex) of the sorted, unique kids joined by "\n".
pub fn admitted_hash(kids: &[String]) -> String {
    sha256_hex(kids.join("\n").as_bytes())
}

pub fn policy_hash(canonical: &str) -> String {
    sha256_hex(canonical.as_bytes())
}

pub fn canonical_policy(room: &str, name: &str, value: &str, ts: i64) -> String {
    format!("PAIE-POLICY-v1\n{room}\n{name}\n{value}\n{ts}")
}

pub fn canonical_wrap_sig(room: &str, epoch: i64, recipient: &str, wrap_hash: &str) -> String {
    format!("PAIE-WRAPSIG-v1\n{room}\n{epoch}\n{recipient}\n{wrap_hash}")
}

pub fn canonical_wrap_sig2(room: &str, epoch: i64, domain: &str, recipient: &str, wrap_hash: &str) -> String {
    format!("PAIE-WRAPSIG-v2\n{room}\n{epoch}\n{domain}\n{recipient}\n{wrap_hash}")
}

/// V3.1: the signed statement of a signal.
#[allow(clippy::too_many_arguments)]
pub fn canonical_signal(room: &str, id: &str, from: &str, to: &str, kind: &str, ts: i64, ct_hash: &str) -> String {
    format!("PAIE-SIGNAL-SIG-v1\n{room}\n{id}\n{from}\n{to}\n{kind}\n{ts}\n{ct_hash}")
}

#[cfg(test)]
mod tests {
    use super::*;
    use ed25519_dalek::{Signer, SigningKey};
    use serde_json::Value;

    fn vectors() -> Value {
        serde_json::from_str(include_str!("../../test/vectors.json")).unwrap()
    }

    #[test]
    fn base64_is_strict() {
        assert_eq!(b64(&[0xfb, 0xff]), "-_8");
        assert_eq!(unb64("-_8"), Some(vec![0xfb, 0xff]));
        assert_eq!(unb64("-_9"), None); // non-canonical trailing bits
        assert_eq!(unb64("-_8="), None);
        assert_eq!(unb64("A"), None);
        assert_eq!(unb64(""), Some(vec![]));
        assert_eq!(unb64("ab+/"), None);
    }

    #[test]
    fn verifies_ed25519() {
        let key = SigningKey::from_bytes(&[7u8; 32]);
        let sig = key.sign(b"hello").to_bytes();
        let pk = key.verifying_key().to_bytes();
        assert!(verify_ed25519(&pk, "hello", &sig));
        assert!(!verify_ed25519(&pk, "hellO", &sig));
        assert!(!verify_ed25519(&pk[..31], "hello", &sig));
    }

    #[test]
    fn timing_safe() {
        assert!(timing_safe_equal("abc", "abc"));
        assert!(!timing_safe_equal("abc", "abd"));
        assert!(!timing_safe_equal("abc", "abcd"));
    }

    /// Mirror of test/vectors.test.ts (vectors generated by the Go client) against this module.
    #[test]
    fn matches_go_vectors() {
        let v = vectors();
        let s = |k: &str| v[k].as_str().unwrap().to_string();
        let n = |k: &str| v[k].as_i64().unwrap();
        let sig_pub = unb64(&s("sigPub")).unwrap();
        assert_eq!(kid_of(&sig_pub), s("kid"));
        assert_eq!(keys_hash(&sig_pub, &unb64(&s("xPub")).unwrap(), &unb64(&s("kemPub")).unwrap()), s("keysHash"));
        assert_eq!(room_id_of(&sig_pub, &unb64(&s("salt")).unwrap()), s("room"));
        let room = s("room");
        let kid = s("kid");

        let req = canonical_request("GET", &s("requestPath"), &s("requestQuery"), &n("requestTs").to_string(), &s("requestNonce"),
            &sha256_hex(s("requestBody").as_bytes()));
        assert_eq!(req, s("requestCanonical"));
        assert!(verify_ed25519(&sig_pub, &req, &unb64(&s("requestSig")).unwrap()));
        assert!(!verify_ed25519(&sig_pub, &(req.clone() + "x"), &unb64(&s("requestSig")).unwrap()));

        let claim = canonical_claim(&room, &kid, "owner", "*", &s("keysHash"), &kid, n("claimIat"));
        assert_eq!(claim, s("claimCanonical"));
        assert!(verify_ed25519(&sig_pub, &claim, &unb64(&s("claimSig")).unwrap()));

        let ct = unb64(&s("eventCt")).unwrap();
        let ev = canonical_event(&room, 1, &"0".repeat(64), &kid, n("eventTs"), 1, "payroll", &sha256_hex(&ct));
        assert_eq!(ev, s("eventCanonical"));
        let ev_sig = unb64(&s("eventSig")).unwrap();
        assert!(verify_ed25519(&sig_pub, &ev, &ev_sig));
        assert_eq!(event_hash(&ev, &ev_sig), s("eventHash"));

        let wrap = vec![0x5au8; 1181];
        let w = canonical_wrap_sig(&room, 1, &kid, &sha256_hex(&wrap));
        assert_eq!(w, s("wrapCanonical"));
        assert!(verify_ed25519(&sig_pub, &w, &unb64(&s("wrapSig")).unwrap()));
        assert_eq!(unb64(&s("wrap")).unwrap().len(), 1181);

        let r = canonical_revocation(&room, &kid, &kid, 41, 1765500000003);
        assert_eq!(r, s("revokeCanonical"));
        assert!(verify_ed25519(&sig_pub, &r, &unb64(&s("revokeSig")).unwrap()));

        let p = canonical_policy(&room, "ownerOnlyAdmit", "1", 1765500000004);
        assert_eq!(p, s("policyCanonical"));
        assert!(verify_ed25519(&sig_pub, &p, &unb64(&s("policySig")).unwrap()));

        assert_eq!(policy_hash(&s("policyCanonical")), s("policyV1Hash"));
        assert_eq!(admitted_hash(&[]), s("policyV2EmptyAdmittedHash"));
        let kids = vec!["0123456789abcdef0123456789abcdef".to_string(), "fedcba9876543210fedcba9876543210".to_string()];
        let on = canonical_policy_v2(&room, 1, &s("policyV1Hash"), "ownerOnlyAdmit", "1", 1765500000005, &admitted_hash(&kids));
        assert_eq!(on, s("policyV2OnCanonical"));
        assert!(verify_ed25519(&sig_pub, &on, &unb64(&s("policyV2OnSig")).unwrap()));
        assert_eq!(policy_hash(&on), s("policyV2OnHash"));
        let off = canonical_policy_v2(&room, 2, &s("policyV2OnHash"), "ownerOnlyAdmit", "0", 1765500000006, &admitted_hash(&[]));
        assert_eq!(off, s("policyV2OffCanonical"));
        assert!(verify_ed25519(&sig_pub, &off, &unb64(&s("policyV2OffSig")).unwrap()));

        assert_eq!(unb64("AB=="), None);
        assert_eq!(unb64("A+B/"), None);
        assert_eq!(unb64("AQ"), Some(vec![1]));
    }
}
