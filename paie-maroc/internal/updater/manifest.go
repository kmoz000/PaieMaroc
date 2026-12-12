package updater

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
)

// Platform keys used in manifests.
const (
	PlatformWindows = "windows-amd64"
	PlatformMac     = "darwin-universal"
	PlatformLinux   = "linux-amd64"
)

// Payload kinds: what the sha256 of a platform entry covers.
const (
	KindExe    = "exe"     // the signed Windows executable, byte for byte
	KindAppTar = "app-tar" // canonical tar of the .app, rooted at BundleRootName (see WriteTree)
)

// Limits protect the client against absurd sizes in a (signed) manifest.
const (
	maxManifestBytes = 1 << 20
	maxPayloadBytes  = 1 << 30
)

// Envelope is the file published at <channel>/manifest.json. The signature
// covers the exact payload bytes; nothing in the payload is read before it
// is verified.
type Envelope struct {
	Payload   string `json:"payload"`   // base64 of the manifest JSON
	Signature string `json:"signature"` // base64 ed25519 signature of those bytes
}

// Manifest describes one release.
type Manifest struct {
	Schema      int    `json:"schema"`
	Version     string `json:"version"`
	ReleaseDate string `json:"releaseDate"`
	Notes       string `json:"notes"`
	MinVersion  string `json:"minVersion,omitempty"`
	// Expires (RFC 3339, signed) stops a replayed old manifest from hiding
	// newer releases forever (freeze attack). CI sets it at signing time.
	Expires      string              `json:"expires"`
	DownloadPage string              `json:"downloadPage,omitempty"`
	Platforms    map[string]Platform `json:"platforms"`
}

// Platform is the payload of one platform.
type Platform struct {
	Kind    string   `json:"kind"`
	Size    int64    `json:"size"`
	SHA256  string   `json:"sha256"`
	Full    Artifact `json:"full"`
	Patches []Patch  `json:"patches,omitempty"`
}

// Artifact is a downloadable file. URL is relative to the update base URL.
type Artifact struct {
	URL      string `json:"url"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	Encoding string `json:"encoding,omitempty"` // "" or "xz"
}

// Patch turns the payload whose sha256 is FromSHA256 into this release.
type Patch struct {
	FromSHA256 string `json:"fromSha256"`
	Format     string `json:"format"`
	URL        string `json:"url"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
}

// ParsePublicKey decodes a base64 raw ed25519 public key.
func ParsePublicKey(text string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, errors.New("clé publique de mise à jour invalide")
	}
	return ed25519.PublicKey(raw), nil
}

// ParsePrivateKey decodes a base64 ed25519 seed (32 bytes) or private key (64 bytes).
func ParsePrivateKey(text string) (ed25519.PrivateKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	if err != nil {
		return nil, errors.New("clé de signature illisible (base64 attendu)")
	}
	switch len(raw) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	case ed25519.PrivateKeySize:
		key := ed25519.PrivateKey(raw)
		if !ed25519.NewKeyFromSeed(key.Seed()).Equal(key) {
			return nil, errors.New("clé de signature incohérente")
		}
		return key, nil
	}
	return nil, errors.New("clé de signature: 32 ou 64 octets attendus")
}

// SignManifest validates manifestJSON and wraps it in a signed envelope.
func SignManifest(manifestJSON []byte, key ed25519.PrivateKey) ([]byte, error) {
	var manifest Manifest
	if err := json.Unmarshal(manifestJSON, &manifest); err != nil {
		return nil, err
	}
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	return json.MarshalIndent(Envelope{
		Payload:   base64.StdEncoding.EncodeToString(manifestJSON),
		Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(key, manifestJSON)),
	}, "", "  ")
}

// ErrSignature reports a missing, malformed or wrong signature.
var ErrSignature = errors.New("manifeste de mise à jour non signé ou altéré")

// VerifyManifest checks the envelope signature, then parses and validates
// the manifest.
func VerifyManifest(envelopeJSON []byte, key ed25519.PublicKey) (Manifest, error) {
	var envelope Envelope
	if err := json.Unmarshal(envelopeJSON, &envelope); err != nil {
		return Manifest{}, ErrSignature
	}
	payload, err := base64.StdEncoding.DecodeString(envelope.Payload)
	if err != nil || len(payload) == 0 {
		return Manifest{}, ErrSignature
	}
	signature, err := base64.StdEncoding.DecodeString(envelope.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize || len(key) != ed25519.PublicKeySize ||
		!ed25519.Verify(key, payload, signature) {
		return Manifest{}, ErrSignature
	}
	var manifest Manifest
	if err := json.Unmarshal(payload, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("manifeste illisible: %w", err)
	}
	if err := manifest.Validate(); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

// ErrExpired means the signed manifest is past its expiry date: the client
// cannot tell whether newer releases exist.
var ErrExpired = errors.New("manifeste de mise à jour expiré")

// ClockSkew tolerated when checking Expires.
const ClockSkew = 10 * time.Minute

// CheckFresh rejects a manifest whose signed expiry date has passed.
func (m Manifest) CheckFresh(now time.Time) error {
	expires, err := time.Parse(time.RFC3339, m.Expires)
	if err != nil {
		return errors.New("date d'expiration du manifeste invalide")
	}
	if now.After(expires.Add(ClockSkew)) {
		return fmt.Errorf("%w depuis le %s", ErrExpired, expires.UTC().Format("2006-01-02"))
	}
	return nil
}

// Validate checks structure, hashes, sizes and URLs.
func (m Manifest) Validate() error {
	if m.Schema != 1 {
		return fmt.Errorf("format de manifeste %d non pris en charge", m.Schema)
	}
	if _, err := time.Parse(time.RFC3339, m.Expires); err != nil {
		return errors.New("date d'expiration du manifeste absente ou invalide")
	}
	if _, err := ParseVersion(m.Version); err != nil {
		return err
	}
	if m.MinVersion != "" {
		if _, err := ParseVersion(m.MinVersion); err != nil {
			return err
		}
	}
	for key, platform := range m.Platforms {
		switch key {
		case PlatformWindows, PlatformMac, PlatformLinux:
		default:
			return fmt.Errorf("plateforme inconnue: %s", key)
		}
		if key == PlatformLinux && platform.Kind == "" {
			continue // notice only
		}
		if platform.Kind != KindExe && platform.Kind != KindAppTar {
			return fmt.Errorf("%s: type de paquet inconnu %q", key, platform.Kind)
		}
		if err := checkSize(platform.Size); err != nil || !validHash(platform.SHA256) {
			return fmt.Errorf("%s: taille ou empreinte invalide", key)
		}
		if err := platform.Full.validate(); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
		for _, patch := range platform.Patches {
			if !validHash(patch.FromSHA256) || patch.Format == "" {
				return fmt.Errorf("%s: correctif invalide", key)
			}
			if err := (Artifact{URL: patch.URL, Size: patch.Size, SHA256: patch.SHA256}).validate(); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		}
	}
	return nil
}

func (a Artifact) validate() error {
	if err := checkSize(a.Size); err != nil || !validHash(a.SHA256) {
		return errors.New("taille ou empreinte de fichier invalide")
	}
	if a.Encoding != "" && a.Encoding != "xz" {
		return fmt.Errorf("encodage inconnu %q", a.Encoding)
	}
	return validRelativeURL(a.URL)
}

func checkSize(size int64) error {
	if size <= 0 || size > maxPayloadBytes {
		return errors.New("taille invalide")
	}
	return nil
}

func validHash(text string) bool {
	raw, err := hex.DecodeString(text)
	return err == nil && len(raw) == 32 && strings.ToLower(text) == text
}

// validRelativeURL accepts only clean relative paths: every download stays
// on the update host.
func validRelativeURL(text string) error {
	if text == "" || strings.ContainsAny(text, ":?#\\%") || strings.HasPrefix(text, "/") ||
		path.Clean(text) != text || text == ".." || strings.HasPrefix(text, "../") {
		return fmt.Errorf("adresse de téléchargement refusée: %q", text)
	}
	return nil
}
