package relaysync

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
)

// AppReleaseSigner holds the per-release Ed25519 key (PROTOCOL.md V3.8). Once
// the relay's app_proof_required switch is on, it rejects — with the silent
// empty 404 — any request whose app proof does not match an active release.
// The private key is injected into the binary at release build time; dev and
// test builds have none and send no proof, which the relay accepts while the
// switch is off (the member signature stays the identity factor either way).
type AppReleaseSigner struct {
	kid  string
	priv ed25519.PrivateKey
}

// Kid is the release key id the relay knows in D1 app_releases. It is opaque
// to the client: the release tooling derives it the relay's way and injects
// it here, so the client never recomputes it.
func (signer *AppReleaseSigner) Kid() string { return signer.kid }

// proof returns the x-radex-app-proof value. It reuses the request's own ts
// and nonce (the same values as X-Paie-Ts / X-Paie-Nonce) so the relay keeps
// a single replay window. pathAndQuery is the path plus "?query" when the
// query is not empty; host is the URL authority the client used; body is the
// bytes on the wire.
func (signer *AppReleaseSigner) proof(method, host, pathAndQuery, ts, nonce string, body []byte) string {
	sum := sha256.Sum256(body)
	msg := "PAIE-APP-v1\n" + signer.kid + "\n" + method + "\n" + host + "\n" +
		pathAndQuery + "\n" + ts + "\n" + nonce + "\n" + hex.EncodeToString(sum[:])
	return B64(ed25519.Sign(signer.priv, []byte(msg)))
}

// Release key material injected at build time via
//
//	-ldflags "-X ...relaysync.releaseKid=<kid> -X ...relaysync.releaseSeed=<b64url 32-byte seed>".
//
// Both empty on a dev build.
var (
	releaseKid  string
	releaseSeed string
)

// ReleaseSigner returns the app-release signer baked into this build, or nil
// for a dev build with no release key.
func ReleaseSigner() *AppReleaseSigner {
	if releaseKid == "" || releaseSeed == "" {
		return nil
	}
	seed, err := UnB64(releaseSeed)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil
	}
	return &AppReleaseSigner{kid: releaseKid, priv: ed25519.NewKeyFromSeed(seed)}
}
