// Package relaysync synchronises Radex Paie & RH instances of one company through
// the end-to-end encrypted relay described in relay/PROTOCOL.md: hybrid
// X25519 + ML-KEM-768 key wrapping, AES-256-GCM payloads, Ed25519-signed
// hash-chained events.
package relaysync

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// GenesisHash is the prev hash of the first event of a room.
var GenesisHash = strings.Repeat("0", 64)

var (
	errBadKey  = errors.New("relaysync: clé invalide")
	errBadWrap = errors.New("relaysync: enveloppe de clé invalide")
)

// B64 encodes base64url without padding.
func B64(data []byte) string { return base64.RawURLEncoding.EncodeToString(data) }

// UnB64 decodes base64url without padding.
func UnB64(text string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(text) }

func sha(data ...[]byte) []byte {
	hash := sha256.New()
	for _, part := range data {
		hash.Write(part)
	}
	return hash.Sum(nil)
}

// HexSHA256 returns hex(SHA-256(data)).
func HexSHA256(data []byte) string { return hex.EncodeToString(sha(data)) }

func randomBytes(n int) []byte {
	out := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, out); err != nil {
		panic("relaysync: random source: " + err.Error())
	}
	return out
}

func lines(fields ...string) string { return strings.Join(fields, "\n") }

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Identity is the private key material of one instance.
type Identity struct {
	sign ed25519.PrivateKey
	x    *ecdh.PrivateKey
	kem  *mlkem.DecapsulationKey768
	seed IdentitySeeds
}

// IdentitySeeds is the persisted form of an Identity.
type IdentitySeeds struct {
	Ed25519 []byte `json:"ed25519"`
	X25519  []byte `json:"x25519"`
	MLKEM   []byte `json:"mlkem"`
}

// PublicKeys is what the relay and the other members know about an instance.
type PublicKeys struct {
	Sig []byte
	X   []byte
	KEM []byte
}

// NewIdentity generates fresh keys.
func NewIdentity() *Identity {
	identity, err := IdentityFromSeeds(IdentitySeeds{
		Ed25519: randomBytes(ed25519.SeedSize),
		X25519:  randomBytes(32),
		MLKEM:   randomBytes(mlkem.SeedSize),
	})
	if err != nil {
		panic(err)
	}
	return identity
}

// IdentityFromSeeds rebuilds an identity from its stored seeds.
func IdentityFromSeeds(seeds IdentitySeeds) (*Identity, error) {
	if len(seeds.Ed25519) != ed25519.SeedSize || len(seeds.X25519) != 32 || len(seeds.MLKEM) != mlkem.SeedSize {
		return nil, errBadKey
	}
	x, err := ecdh.X25519().NewPrivateKey(seeds.X25519)
	if err != nil {
		return nil, errBadKey
	}
	kem, err := mlkem.NewDecapsulationKey768(seeds.MLKEM)
	if err != nil {
		return nil, errBadKey
	}
	return &Identity{
		sign: ed25519.NewKeyFromSeed(seeds.Ed25519),
		x:    x,
		kem:  kem,
		seed: IdentitySeeds{
			Ed25519: bytes.Clone(seeds.Ed25519),
			X25519:  bytes.Clone(seeds.X25519),
			MLKEM:   bytes.Clone(seeds.MLKEM),
		},
	}, nil
}

// Seeds returns a copy of the private seeds (to persist).
func (identity *Identity) Seeds() IdentitySeeds {
	return IdentitySeeds{
		Ed25519: bytes.Clone(identity.seed.Ed25519),
		X25519:  bytes.Clone(identity.seed.X25519),
		MLKEM:   bytes.Clone(identity.seed.MLKEM),
	}
}

// Public returns the public keys.
func (identity *Identity) Public() PublicKeys {
	return PublicKeys{
		Sig: bytes.Clone(identity.sign.Public().(ed25519.PublicKey)),
		X:   identity.x.PublicKey().Bytes(),
		KEM: identity.kem.EncapsulationKey().Bytes(),
	}
}

// Kid is the member id derived from the signing key.
func (identity *Identity) Kid() string { return KidOf(identity.sign.Public().(ed25519.PublicKey)) }

// Sign signs a canonical string.
func (identity *Identity) Sign(message string) []byte {
	return ed25519.Sign(identity.sign, []byte(message))
}

// KidOf returns hex(SHA-256(sigPub))[0:32].
func KidOf(sigPub []byte) string { return hex.EncodeToString(sha(sigPub))[:32] }

// KeysHash binds the three public keys of a member.
func KeysHash(keys PublicKeys) string {
	return hex.EncodeToString(sha([]byte("PAIE-KEYS-v1"), []byte{0}, keys.Sig, keys.X, keys.KEM))
}

// Validate checks public key sizes and parses them.
func (keys PublicKeys) Validate() error {
	if len(keys.Sig) != ed25519.PublicKeySize {
		return errBadKey
	}
	if _, err := ecdh.X25519().NewPublicKey(keys.X); err != nil {
		return errBadKey
	}
	if _, err := mlkem.NewEncapsulationKey768(keys.KEM); err != nil {
		return errBadKey
	}
	return nil
}

// Verify checks an Ed25519 signature over a canonical string.
func Verify(sigPub []byte, message string, signature []byte) bool {
	return len(sigPub) == ed25519.PublicKeySize && ed25519.Verify(sigPub, []byte(message), signature)
}

// RoomID derives the room id from the owner's signing key and salt.
func RoomID(ownerSigPub, salt []byte) string {
	return hex.EncodeToString(sha([]byte(lines("PAIE-ROOM-v1", B64(ownerSigPub), B64(salt)))))[:32]
}

// CanonicalRequest is the signed form of an HTTP request.
func CanonicalRequest(method, path, rawQuery string, ts int64, nonce string, body []byte) string {
	return lines("PAIE-REQ-v1", method, path, rawQuery, itoa(ts), nonce, HexSHA256(body))
}

// CanonicalClaim is the signed form of a role claim.
func CanonicalClaim(room, kid, role, sites, keysHash, issuer string, iat int64) string {
	return lines("PAIE-CLAIM-v1", room, kid, role, sites, keysHash, issuer, itoa(iat))
}

// CanonicalEvent is the signed form of an event header.
func CanonicalEvent(room string, seq int64, prev, author string, ts int64, epoch int64, scope string, ct []byte) string {
	return lines("PAIE-EVENT-v1", room, itoa(seq), prev, author, itoa(ts), itoa(epoch), scope, HexSHA256(ct))
}

// EventHash links an event into the chain.
func EventHash(canonical string, signature []byte) string {
	return hex.EncodeToString(sha([]byte(canonical), signature))
}

func eventAAD(room string, seq int64, author string, epoch int64, scope string) []byte {
	return []byte(lines("PAIE-EVENT-AAD-v1", room, itoa(seq), author, itoa(epoch), scope))
}

func wrapContext(room string, epoch int64, recipient string) string {
	return lines("PAIE-WRAP-v1", room, itoa(epoch), recipient)
}

// CanonicalClaimV2 is the signed form of a v2 claim (V2.1), with the
// installation kind.
func CanonicalClaimV2(room, kid, role, sites, keysHash, issuer string, iat int64, kind string) string {
	return lines("PAIE-CLAIM-v2", room, kid, role, sites, keysHash, issuer, itoa(iat), kind)
}

// CanonicalEventV2 is the signed form of a v2 event header (V2.4).
func CanonicalEventV2(room string, seq int64, prev, author string, ts int64, epoch int64, scope, domain string, ct []byte) string {
	return lines("PAIE-EVENT-v2", room, itoa(seq), prev, author, itoa(ts), itoa(epoch), scope, domain, HexSHA256(ct))
}

func eventAADV2(room string, seq int64, author string, epoch int64, scope, domain string) []byte {
	return []byte(lines("PAIE-EVENT-AAD-v2", room, itoa(seq), author, itoa(epoch), scope, domain))
}

func wrapContextV2(room string, epoch int64, domain, recipient string) string {
	return lines("PAIE-WRAP-v2", room, itoa(epoch), domain, recipient)
}

// CanonicalWrapSigV2 is the signed form of a v2 key wrap (V2.3).
func CanonicalWrapSigV2(room string, epoch int64, domain, recipient string, wrap []byte) string {
	return lines("PAIE-WRAPSIG-v2", room, itoa(epoch), domain, recipient, HexSHA256(wrap))
}

// CanonicalRevocation is the signed form of a revocation: kid is revoked by
// revoker for every event after afterSeq.
func CanonicalRevocation(room, kid, revoker string, afterSeq, ts int64) string {
	return lines("PAIE-REVOKE-v1", room, kid, revoker, itoa(afterSeq), itoa(ts))
}

// CanonicalPolicy is the signed form of an owner policy statement.
func CanonicalPolicy(room, name, value string, ts int64) string {
	return lines("PAIE-POLICY-v1", room, name, value, itoa(ts))
}

// CanonicalPolicyV2 is the signed form of an owner policy statement of the
// policy chain (PROTOCOL.md §4): seq counts from 1, prev is the hash of the
// previous statement (or of the last v1 statement, or GenesisHash), and
// admittedHash covers the snapshot of admin-admitted members (AdmittedHash).
func CanonicalPolicyV2(room string, seq int64, prev, name, value string, ts int64, admittedHash string) string {
	return lines("PAIE-POLICY-v2", room, itoa(seq), prev, name, value, itoa(ts), admittedHash)
}

// AdmittedHash is the SHA-256 (hex) of the sorted, unique kids joined by "\n"
// (the hash of the empty string for an empty snapshot).
func AdmittedHash(kids []string) string { return HexSHA256([]byte(strings.Join(kids, "\n"))) }

// PolicyHash is the chain hash of a canonical policy statement (v1 or v2).
func PolicyHash(canonical string) string { return HexSHA256([]byte(canonical)) }

// CanonicalWrapSig is the signed form of a key wrap.
func CanonicalWrapSig(room string, epoch int64, recipient string, wrap []byte) string {
	return lines("PAIE-WRAPSIG-v1", room, itoa(epoch), recipient, HexSHA256(wrap))
}

// JoinMAC proves the joiner holds the client half of the join token.
func JoinMAC(macSecret []byte, room, tokenID, kid, keysHash string) []byte {
	mac := hmac.New(sha256.New, macSecret)
	mac.Write([]byte(lines("PAIE-JOIN-v1", room, tokenID, kid, keysHash)))
	return mac.Sum(nil)
}

func tokenAAD(room, tokenID string) []byte { return []byte(lines("PAIE-TOKEN-v1", room, tokenID)) }

// Seal encrypts with AES-256-GCM: nonce || ciphertext.
func Seal(key, plaintext, aad []byte) ([]byte, error) {
	return sealWithNonce(key, randomBytes(12), plaintext, aad)
}

func sealWithNonce(key, nonce, plaintext, aad []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	return gcm.Seal(bytes.Clone(nonce), nonce, plaintext, aad), nil
}

// Open decrypts the output of Seal.
func Open(key, sealed, aad []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(sealed) < 12+16 {
		return nil, errors.New("relaysync: chiffré trop court")
	}
	return gcm.Open(nil, sealed[:12], sealed[12:], aad)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errBadKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

const wrapSize = 1 + 32 + mlkem.CiphertextSize768 + 12 + 32 + 16

// WrapKey encrypts a 32-byte content key to a member's hybrid public key.
func WrapKey(recipient PublicKeys, room string, epoch int64, recipientKid string, key []byte) ([]byte, error) {
	return wrapWithContext(recipient, wrapContext(room, epoch, recipientKid), key)
}

// WrapKeyV2 wraps the key of (epoch, domain) (ctx2 of V2.3).
func WrapKeyV2(recipient PublicKeys, room string, epoch int64, domain, recipientKid string, key []byte) ([]byte, error) {
	return wrapWithContext(recipient, wrapContextV2(room, epoch, domain, recipientKid), key)
}

func wrapWithContext(recipient PublicKeys, context string, key []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, errBadKey
	}
	xPub, err := ecdh.X25519().NewPublicKey(recipient.X)
	if err != nil {
		return nil, errBadKey
	}
	ek, err := mlkem.NewEncapsulationKey768(recipient.KEM)
	if err != nil {
		return nil, errBadKey
	}
	eph, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	ssX, err := eph.ECDH(xPub)
	if err != nil {
		return nil, errBadKey
	}
	ssK, ctK := ek.Encapsulate()
	kek, err := wrapKEK(ssK, ssX, ctK, eph.PublicKey().Bytes(), recipient.X, context)
	if err != nil {
		return nil, err
	}
	sealed, err := Seal(kek, key, []byte(context))
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, wrapSize)
	out = append(out, 1)
	out = append(out, eph.PublicKey().Bytes()...)
	out = append(out, ctK...)
	out = append(out, sealed...)
	return out, nil
}

// UnwrapKey recovers a content key wrapped to this identity.
func (identity *Identity) UnwrapKey(wrap []byte, room string, epoch int64) ([]byte, error) {
	return identity.unwrapWithContext(wrap, wrapContext(room, epoch, identity.Kid()))
}

// UnwrapKeyV2 recovers the key of (epoch, domain) wrapped to this identity.
func (identity *Identity) UnwrapKeyV2(wrap []byte, room string, epoch int64, domain string) ([]byte, error) {
	return identity.unwrapWithContext(wrap, wrapContextV2(room, epoch, domain, identity.Kid()))
}

func (identity *Identity) unwrapWithContext(wrap []byte, context string) ([]byte, error) {
	if len(wrap) != wrapSize || wrap[0] != 1 {
		return nil, errBadWrap
	}
	ephPub := wrap[1:33]
	ctK := wrap[33 : 33+mlkem.CiphertextSize768]
	sealed := wrap[33+mlkem.CiphertextSize768:]
	eph, err := ecdh.X25519().NewPublicKey(ephPub)
	if err != nil {
		return nil, errBadWrap
	}
	ssX, err := identity.x.ECDH(eph)
	if err != nil {
		return nil, errBadWrap
	}
	ssK, err := identity.kem.Decapsulate(ctK)
	if err != nil {
		return nil, errBadWrap
	}
	kek, err := wrapKEK(ssK, ssX, ctK, ephPub, identity.x.PublicKey().Bytes(), context)
	if err != nil {
		return nil, err
	}
	key, err := Open(kek, sealed, []byte(context))
	if err != nil {
		return nil, errBadWrap
	}
	return key, nil
}

func wrapKEK(ssK, ssX, ctK, ephPub, xPub []byte, context string) ([]byte, error) {
	ikm := append(bytes.Clone(ssK), ssX...)
	key, err := hkdf.Key(sha256.New, ikm, sha(ctK, ephPub, xPub), context, 32)
	if err != nil {
		return nil, fmt.Errorf("relaysync: hkdf: %w", err)
	}
	return key, nil
}

// NewContentKey returns a fresh 32-byte room content key.
func NewContentKey() []byte { return randomBytes(32) }
