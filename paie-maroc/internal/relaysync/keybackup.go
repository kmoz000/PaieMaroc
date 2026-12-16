package relaysync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Owner key backup (PROTOCOL.md V2.6): the owner's identity file sealed
// under a passphrase-derived key and kept by the relay, so the main site can
// be reinstalled from the room id and the passphrase.

// Pinned Argon2id parameters (V2.6): t = 3, m = 64 MiB (in KiB), p = 4.
const (
	keyBackupT        = 3
	keyBackupM        = 64 * 1024
	keyBackupP        = 4
	keyBackupMaxBytes = 16 << 10
	// MinKeyBackupPassphrase is the minimum passphrase length (characters).
	MinKeyBackupPassphrase = 12
)

// KeyBackupBlob is the stored form {v, kdf, t, m, p, salt, nonce, ct}.
type KeyBackupBlob struct {
	V     int    `json:"v"`
	KDF   string `json:"kdf"`
	T     uint32 `json:"t"`
	M     uint32 `json:"m"`
	P     uint8  `json:"p"`
	Salt  string `json:"salt"`
	Nonce string `json:"nonce"`
	CT    string `json:"ct"`
}

var (
	// ErrKeyBackupPassphrase is returned for a wrong passphrase (or a damaged backup).
	ErrKeyBackupPassphrase = errors.New("phrase de récupération incorrecte ou sauvegarde des clés endommagée")
	// ErrNoKeyBackup is returned when the relay keeps no key backup for the room.
	ErrNoKeyBackup = errors.New("aucune sauvegarde des clés pour ce groupe sur le relais (ou relais injoignable ou requête refusée)")
)

func keyBackupAAD(room string) []byte { return []byte("PAIE-KEYBACKUP-v1\n" + room) }

// CheckKeyBackupPassphrase enforces the minimum length (in characters).
func CheckKeyBackupPassphrase(passphrase string) error {
	if utf8.RuneCountInString(strings.TrimSpace(passphrase)) < MinKeyBackupPassphrase {
		return fmt.Errorf("la phrase de récupération doit compter au moins %d caractères", MinKeyBackupPassphrase)
	}
	return nil
}

// SealKeyBackup encrypts plaintext (the identity file) for a room.
func SealKeyBackup(room, passphrase string, plaintext []byte) (KeyBackupBlob, error) {
	if err := CheckKeyBackupPassphrase(passphrase); err != nil {
		return KeyBackupBlob{}, err
	}
	salt, nonce := randomBytes(16), randomBytes(12)
	key := argon2.IDKey([]byte(passphrase), salt, keyBackupT, keyBackupM, keyBackupP, 32)
	sealed, err := sealWithNonce(key, nonce, plaintext, keyBackupAAD(room))
	if err != nil {
		return KeyBackupBlob{}, err
	}
	return KeyBackupBlob{V: 1, KDF: "argon2id", T: keyBackupT, M: keyBackupM, P: keyBackupP,
		Salt: B64(salt), Nonce: B64(nonce), CT: B64(sealed[len(nonce):])}, nil
}

// OpenKeyBackup decrypts a blob; only the pinned parameters are accepted (a
// relay cannot make the client run a weaker or a huge derivation).
func OpenKeyBackup(room, passphrase string, blob KeyBackupBlob) ([]byte, error) {
	if blob.V != 1 || blob.KDF != "argon2id" || blob.T != keyBackupT || blob.M != keyBackupM || blob.P != keyBackupP {
		return nil, errors.New("format de sauvegarde des clés non pris en charge")
	}
	salt, err1 := UnB64(blob.Salt)
	nonce, err2 := UnB64(blob.Nonce)
	ct, err3 := UnB64(blob.CT)
	if errors.Join(err1, err2, err3) != nil || len(salt) < 16 || len(nonce) != 12 {
		return nil, ErrKeyBackupPassphrase
	}
	key := argon2.IDKey([]byte(passphrase), salt, blob.T, blob.M, blob.P, 32)
	plain, err := Open(key, append(nonce, ct...), keyBackupAAD(room))
	if err != nil {
		return nil, ErrKeyBackupPassphrase
	}
	return plain, nil
}

// PutKeyBackup stores the owner's key backup (owner-authenticated).
func (client *Client) PutKeyBackup(ctx context.Context, blob KeyBackupBlob) error {
	return client.do(ctx, http.MethodPut, client.roomPath("/keybackup"), nil, blob, nil)
}

// DeleteKeyBackup removes the owner's key backup.
func (client *Client) DeleteKeyBackup(ctx context.Context) error {
	return client.do(ctx, http.MethodDelete, client.roomPath("/keybackup"), nil, nil, nil)
}

// FetchKeyBackup reads a room's key backup without member authentication
// (GET /v1/keybackup/<room>; the restoring device has no identity yet).
func FetchKeyBackup(ctx context.Context, httpc *http.Client, relayURL, room string) (KeyBackupBlob, error) {
	if len(room) != 32 || strings.Trim(room, "0123456789abcdef") != "" {
		return KeyBackupBlob{}, errors.New("identifiant de groupe invalide (32 caractères hexadécimaux)")
	}
	if httpc == nil {
		httpc = defaultHTTPClient()
	}
	path := "/v1/keybackup/" + room
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(relayURL, "/")+path, nil)
	if err != nil {
		return KeyBackupBlob{}, err
	}
	// Silent relay (V3.6): a fresh self-signed request with a throwaway key.
	request.Header = throwawaySignedHeaders(http.MethodGet, path, "", time.Now().UnixMilli())
	response, err := httpc.Do(request)
	if err != nil {
		return KeyBackupBlob{}, fmt.Errorf("relais injoignable: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil {
		return KeyBackupBlob{}, err
	}
	if response.StatusCode == http.StatusNotFound {
		return KeyBackupBlob{}, ErrNoKeyBackup
	}
	if response.StatusCode >= 300 {
		return KeyBackupBlob{}, decodeAPIError(response, data)
	}
	var blob KeyBackupBlob
	if err := json.Unmarshal(data, &blob); err != nil {
		return KeyBackupBlob{}, fmt.Errorf("réponse du relais illisible: %w", err)
	}
	return blob, nil
}

// keyBackupConfig is the part of the identity file that is backed up. The
// policy chain is left out (the relay serves it again and it is re-verified
// from the owner key); content keys are left out when they do not fit (the
// owner's own wraps on the relay restore them).
func keyBackupConfig(cfg *Config) ([]byte, error) {
	copy := *cfg
	copy.PolicyChain = nil
	copy.Backfill = ""
	copy.KnownKeys, copy.VerifyLost = nil, nil // re-derived from the roster
	data, err := json.Marshal(&copy)
	if err != nil {
		return nil, err
	}
	// The sealed blob (base64, JSON) must stay under the relay's 16 KiB.
	if len(data) > keyBackupMaxBytes*2/3 {
		copy.Keys = map[string]string{}
		if data, err = json.Marshal(&copy); err != nil {
			return nil, err
		}
	}
	if len(data) > keyBackupMaxBytes*2/3 {
		return nil, errors.New("identité trop volumineuse pour la sauvegarde des clés")
	}
	return data, nil
}

// UploadKeyBackup seals this owner's identity under passphrase and stores
// it on the relay (owner only).
func (engine *Engine) UploadKeyBackup(ctx context.Context, passphrase string) error {
	if err := CheckKeyBackupPassphrase(passphrase); err != nil {
		return err
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.cfg.Status != StatusActive || engine.cfg.Role != RoleOwner || engine.identity.Kid() != engine.cfg.OwnerKid {
		return errors.New("seul le site principal (propriétaire du groupe) sauvegarde ses clés")
	}
	plain, err := keyBackupConfig(engine.cfg)
	if err != nil {
		return err
	}
	blob, err := SealKeyBackup(engine.cfg.Room, passphrase, plain)
	if err != nil {
		return err
	}
	if err := engine.client.PutKeyBackup(ctx, blob); err != nil {
		return err
	}
	engine.cfg.LastKeyBackupAt = engine.now().UTC().Format(time.RFC3339)
	if err := SaveConfig(engine.cfgPath, engine.cfg); err != nil {
		return err
	}
	engine.syncStatusFromConfig()
	return nil
}

// DeleteKeyBackup removes the owner's key backup from the relay.
func (engine *Engine) DeleteKeyBackup(ctx context.Context) error {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.cfg.Role != RoleOwner || engine.identity.Kid() != engine.cfg.OwnerKid {
		return errors.New("seul le site principal (propriétaire du groupe) gère la sauvegarde de ses clés")
	}
	if err := engine.client.DeleteKeyBackup(ctx); err != nil && !IsAPIError(err, "not_found") {
		return err
	}
	engine.cfg.LastKeyBackupAt = ""
	if err := SaveConfig(engine.cfgPath, engine.cfg); err != nil {
		return err
	}
	engine.syncStatusFromConfig()
	return nil
}

// RestoreKeyBackup rebuilds the owner identity of room on a fresh
// installation from the relay's key backup and the passphrase, writes the
// identity file and returns the engine (the caller starts it; the chain is
// replayed from the local cursor). It refuses when an identity exists.
func RestoreKeyBackup(ctx context.Context, options Options, relayURL, room, passphrase string) (*Engine, error) {
	room = strings.ToLower(strings.TrimSpace(room))
	if _, err := os.Stat(options.ConfigPath); err == nil {
		return nil, errors.New("cette installation appartient déjà à un groupe de synchronisation")
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	blob, err := FetchKeyBackup(ctx, options.HTTP, relayURL, room)
	if err != nil {
		return nil, err
	}
	plain, err := OpenKeyBackup(room, passphrase, blob)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(plain, &cfg); err != nil {
		return nil, ErrKeyBackupPassphrase
	}
	identity, err := cfg.identity()
	if err != nil {
		return nil, ErrKeyBackupPassphrase
	}
	salt, err := UnB64(cfg.Salt)
	if err != nil || cfg.Version != 1 || cfg.Room != room || RoomID(identity.Public().Sig, salt) != room ||
		cfg.OwnerKid != identity.Kid() || cfg.Role != RoleOwner {
		return nil, errors.New("la sauvegarde des clés ne correspond pas au propriétaire de ce groupe")
	}
	if cfg.Keys == nil {
		cfg.Keys = map[string]string{}
	}
	cfg.RelayURL = strings.TrimRight(relayURL, "/")
	cfg.Status, cfg.Enabled = StatusActive, true
	if err := SaveConfig(options.ConfigPath, &cfg); err != nil {
		return nil, err
	}
	return newEngine(options, &cfg)
}
