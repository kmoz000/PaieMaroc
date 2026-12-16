package relaysync

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Premium encrypted backups (PROTOCOL.md §9): the relay stores opaque blobs
// in R2. A blob is sealed with the group content key, so the relay (and the
// operator) cannot read it; any member holding the key can restore it.
//
//	blob = "PAIEBKP1" || epoch (uint32 big endian) || nonce[12] || AES-256-GCM(K_epoch, nonce, backup, aad)
//	aad  = "PAIE-BACKUP-v1\n" room "\n" name "\n" epoch

const backupMagic = "PAIEBKP1"

// MaxBackupBytes is the relay's limit for one backup object.
const MaxBackupBytes = 32 << 20

// BackupInfo describes a stored backup.
type BackupInfo struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt int64  `json:"createdAt"`
	CreatedBy string `json:"createdBy"`
}

// BackupList is the relay's backup listing.
type BackupList struct {
	Backups    []BackupInfo `json:"backups"`
	UsedBytes  int64        `json:"usedBytes"`
	QuotaBytes int64        `json:"quotaBytes"`
}

var backupNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ErrBackupDisabled means the operator has not enabled backups for the group.
var ErrBackupDisabled = errors.New("le service de sauvegarde chiffrée n'est pas activé pour ce groupe (offre premium, à demander à l'opérateur du relais)")

func backupAAD(room, name string, epoch int64) []byte {
	return []byte("PAIE-BACKUP-v1\n" + room + "\n" + name + "\n" + strconv.FormatInt(epoch, 10))
}

// SealBackup encrypts a backup file for the room.
func SealBackup(key []byte, room, name string, epoch int64, plaintext []byte) ([]byte, error) {
	sealed, err := Seal(key, plaintext, backupAAD(room, name, epoch))
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(backupMagic)+4+len(sealed))
	out = append(out, backupMagic...)
	out = binary.BigEndian.AppendUint32(out, uint32(epoch))
	return append(out, sealed...), nil
}

// BackupEpoch reads the key epoch of a sealed backup.
func BackupEpoch(blob []byte) (int64, error) {
	if len(blob) < len(backupMagic)+4+28 || string(blob[:len(backupMagic)]) != backupMagic {
		return 0, errors.New("sauvegarde chiffrée illisible")
	}
	return int64(binary.BigEndian.Uint32(blob[len(backupMagic):])), nil
}

// OpenBackup decrypts a sealed backup.
func OpenBackup(key []byte, room, name string, blob []byte) ([]byte, error) {
	epoch, err := BackupEpoch(blob)
	if err != nil {
		return nil, err
	}
	plaintext, err := Open(key, blob[len(backupMagic)+4:], backupAAD(room, name, epoch))
	if err != nil {
		return nil, errors.New("sauvegarde chiffrée : déchiffrement impossible (fichier altéré ou d'un autre groupe)")
	}
	return plaintext, nil
}

// backupHTTP is a client for large transfers (32 MiB at the room's rate).
func (client *Client) backupHTTP() *http.Client {
	base := client.httpClient()
	return &http.Client{Transport: base.Transport, Timeout: 15 * time.Minute}
}

func (client *Client) backupRequest(ctx context.Context, method, name string, body []byte) ([]byte, error) {
	path := client.roomPath("/backups")
	if name != "" {
		path += "/" + url.PathEscape(name)
	}
	target := strings.TrimRight(client.BaseURL, "/") + path
	request, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header = client.signedHeaders(method, path, "", body)
	if body != nil {
		request.Header.Set("Content-Type", "application/octet-stream")
	}
	response, err := client.backupHTTP().Do(request)
	if err != nil {
		return nil, fmt.Errorf("relais injoignable: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, MaxBackupBytes+1<<20))
	if err != nil {
		return nil, err
	}
	if response.StatusCode >= 300 {
		return nil, decodeAPIError(response, data)
	}
	return data, nil
}

// PutBackup uploads a sealed backup.
func (client *Client) PutBackup(ctx context.Context, name string, blob []byte) error {
	_, err := client.backupRequest(ctx, http.MethodPut, name, blob)
	return err
}

// GetBackup downloads a sealed backup.
func (client *Client) GetBackup(ctx context.Context, name string) ([]byte, error) {
	return client.backupRequest(ctx, http.MethodGet, name, nil)
}

// DeleteBackup deletes a stored backup.
func (client *Client) DeleteBackup(ctx context.Context, name string) error {
	_, err := client.backupRequest(ctx, http.MethodDelete, name, nil)
	return err
}

// ListBackups lists the stored backups.
func (client *Client) ListBackups(ctx context.Context) (BackupList, error) {
	var list BackupList
	err := client.do(ctx, http.MethodGet, client.roomPath("/backups"), nil, nil, &list)
	return list, err
}

// retryRateLimited repeats a call after the relay's Retry-After (429).
func retryRateLimited(ctx context.Context, call func() error) error {
	for attempt := 0; ; attempt++ {
		err := call()
		var apiErr *APIError
		if attempt >= 30 || !errors.As(err, &apiErr) || apiErr.Code != "rate_limited" {
			return err
		}
		wait := apiErr.RetryAfter
		if wait <= 0 {
			wait = time.Second
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// backupContext returns the room, the newest content key and its epoch,
// after checking that this instance may use the backup service.
func (engine *Engine) backupContext(write bool) (room string, key []byte, epoch int64, err error) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.cfg.Status != StatusActive {
		return "", nil, 0, errors.New("synchronisation inactive : instance en attente ou révoquée")
	}
	if write && !CanManageBackups(engine.cfg.Role, engine.cfg.Sites) {
		return "", nil, 0, errors.New("réservé au propriétaire et aux administrateurs de tous les sites")
	}
	engine.statusMu.RLock()
	enabled := engine.status.BackupReady
	engine.statusMu.RUnlock()
	if !enabled {
		return "", nil, 0, ErrBackupDisabled
	}
	epoch = engine.cfg.maxEpoch()
	if engine.cfg.v2() {
		// v2: full-database backups use the @all key, held by all-sites
		// members only (a branch site never gets it).
		if engine.cfg.Sites != "*" {
			return "", nil, 0, errors.New("les sauvegardes complètes sont réservées aux installations du site principal")
		}
		return engine.cfg.Room, engine.cfg.domainKey(epoch, DomainAll), epoch, nil
	}
	return engine.cfg.Room, engine.cfg.key(epoch), epoch, nil
}

// CanManageBackups reports whether a group role may upload/delete backups
// (owner, or admin of all sites — as enforced by the relay).
func CanManageBackups(role, sites string) bool {
	return role == RoleOwner || (role == RoleAdmin && sites == "*")
}

// UploadBackup encrypts and uploads a backup file under name.
func (engine *Engine) UploadBackup(ctx context.Context, name string, plaintext []byte) error {
	if !backupNamePattern.MatchString(name) {
		return errors.New("nom de sauvegarde invalide")
	}
	// v2: the @all key is created by the owner on first use (ensureDomainKey
	// runs under engine.mu, like every v2 key operation).
	engine.mu.Lock()
	if engine.cfg.v2() {
		if _, err := engine.ensureDomainKey(ctx, DomainAll); err != nil {
			engine.mu.Unlock()
			return err
		}
	}
	engine.mu.Unlock()
	room, key, epoch, err := engine.backupContext(true)
	if err != nil {
		return err
	}
	if key == nil {
		return fmt.Errorf("clé de l'époque %d indisponible", epoch)
	}
	blob, err := SealBackup(key, room, name, epoch, plaintext)
	if err != nil {
		return err
	}
	if len(blob) > MaxBackupBytes {
		return fmt.Errorf("sauvegarde trop volumineuse pour le service (%d Mo, maximum 32 Mo)", len(blob)>>20)
	}
	err = retryRateLimited(ctx, func() error { return engine.client.PutBackup(ctx, name, blob) })
	if IsAPIError(err, "backup_disabled") {
		return ErrBackupDisabled
	}
	if err != nil {
		return err
	}
	engine.mu.Lock()
	engine.cfg.LastBackupAt = engine.now().UTC().Format(time.RFC3339)
	saveErr := SaveConfig(engine.cfgPath, engine.cfg)
	engine.mu.Unlock()
	engine.syncStatusFromConfig()
	return saveErr
}

// ListBackups lists the group's backups, newest first.
func (engine *Engine) ListBackups(ctx context.Context) (BackupList, error) {
	if _, _, _, err := engine.backupContext(false); err != nil {
		return BackupList{}, err
	}
	var list BackupList
	err := retryRateLimited(ctx, func() (err error) { list, err = engine.client.ListBackups(ctx); return err })
	sort.SliceStable(list.Backups, func(i, j int) bool { return list.Backups[i].CreatedAt > list.Backups[j].CreatedAt })
	if list.Backups == nil {
		list.Backups = []BackupInfo{}
	}
	return list, err
}

// DownloadBackup downloads and decrypts a backup.
func (engine *Engine) DownloadBackup(ctx context.Context, name string) ([]byte, error) {
	if !backupNamePattern.MatchString(name) {
		return nil, errors.New("nom de sauvegarde invalide")
	}
	room, _, _, err := engine.backupContext(false)
	if err != nil {
		return nil, err
	}
	var blob []byte
	if err := retryRateLimited(ctx, func() (err error) { blob, err = engine.client.GetBackup(ctx, name); return err }); err != nil {
		return nil, err
	}
	epoch, err := BackupEpoch(blob)
	if err != nil {
		return nil, err
	}
	engine.mu.Lock()
	key := engine.cfg.key(epoch)
	if engine.cfg.v2() {
		key = engine.cfg.domainKey(epoch, DomainAll)
	}
	engine.mu.Unlock()
	if key == nil {
		return nil, fmt.Errorf("clé de l'époque %d indisponible : sauvegarde illisible sur cette instance", epoch)
	}
	return OpenBackup(key, room, name, blob)
}

// DeleteBackup deletes a backup (owner / all-sites admin).
func (engine *Engine) DeleteBackup(ctx context.Context, name string) error {
	if !backupNamePattern.MatchString(name) {
		return errors.New("nom de sauvegarde invalide")
	}
	if _, _, _, err := engine.backupContext(true); err != nil {
		return err
	}
	return retryRateLimited(ctx, func() error { return engine.client.DeleteBackup(ctx, name) })
}

// SetDailyBackup turns the automatic daily upload on or off (local setting).
func (engine *Engine) SetDailyBackup(on bool) error {
	engine.mu.Lock()
	engine.cfg.DailyBackup = on
	err := SaveConfig(engine.cfgPath, engine.cfg)
	engine.mu.Unlock()
	engine.syncStatusFromConfig()
	return err
}

// DailyBackupDue reports whether the automatic daily upload should run now.
func (engine *Engine) DailyBackupDue() bool {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if !engine.cfg.DailyBackup || !engine.cfg.Enabled || engine.cfg.Status != StatusActive || !CanManageBackups(engine.cfg.Role, engine.cfg.Sites) {
		return false
	}
	engine.statusMu.RLock()
	enabled := engine.status.BackupReady
	engine.statusMu.RUnlock()
	if !enabled {
		return false
	}
	last, err := time.Parse(time.RFC3339, engine.cfg.LastBackupAt)
	return err != nil || engine.now().Sub(last) >= 24*time.Hour
}
