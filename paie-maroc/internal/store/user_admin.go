package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
)

// Cross-site user administration (relay sync, PROTOCOL.md §8 user.*).
//
// Every instance publishes its accounts (DirectoryUser, never a password
// hash) and the main instance (group owner) sends UserCommand changes to one
// target instance. The target applies them here, in one transaction with the
// audit row; the (command_id, 'applied') key makes a replayed command a no-op.

// User command operations.
const (
	UserOpUpsert  = "upsert"  // create or update profile, role, rights, state
	UserOpReset   = "reset"   // temporary credential (hash only) + forced change
	UserOpDelete  = "delete"  // remove the account (refused if it has history)
	UserOpRelease = "release" // give the account back to the local administrators
)

// DirectoryUser is the public part of an account published to the group.
type DirectoryUser struct {
	Username           string   `json:"username"`
	DisplayName        string   `json:"displayName"`
	Role               string   `json:"role"`
	Enabled            bool     `json:"enabled"`
	Paused             bool     `json:"paused"`
	AllowedModules     []string `json:"allowedModules"`
	SiteIDs            []string `json:"siteIds"`
	ManagedByMain      bool     `json:"managedByMain"`
	MustChangePassword bool     `json:"mustChangePassword"`
	LastLoginAt        string   `json:"lastLoginAt"`
	// Language of the interface chosen by the user ("" = computer default).
	Language string `json:"language,omitempty"`
	// GroupAccount is the group-wide identity of an account created by the
	// group owner ("<owner kid>/<username>"), "" for a local account.
	GroupAccount string `json:"groupAccount,omitempty"`
}

// UserCommandAck is the outcome of a command, published back by the target.
type UserCommandAck struct {
	CommandID string `json:"commandId"`
	Status    string `json:"status"` // applied, refused
	Detail    string `json:"detail,omitempty"`
}

// UserCommand is one administration order from the main instance.
type UserCommand struct {
	CommandID      string   `json:"commandId"`
	TargetKid      string   `json:"targetKid"`
	Op             string   `json:"op"`
	Username       string   `json:"username"`
	DisplayName    string   `json:"displayName,omitempty"`
	Role           string   `json:"role,omitempty"`
	Enabled        bool     `json:"enabled"`
	Paused         bool     `json:"paused"`
	AllowedModules []string `json:"allowedModules,omitempty"`
	SiteIDs        []string `json:"siteIds,omitempty"`
	// PasswordHash is the Argon2id hash of a temporary password (create and
	// reset only). The plaintext never leaves the main instance.
	PasswordHash string `json:"passwordHash,omitempty"`
	IssuedBy     string `json:"issuedBy,omitempty"`
	// RefuseReason (local only, never sent) makes the target audit and refuse
	// the command, e.g. when its author is not the group owner.
	RefuseReason string `json:"-"`
}

// Status values of user_admin_audit.
const (
	UserCmdSent    = "sent"
	UserCmdApplied = "applied"
	UserCmdRefused = "refused"
)

// UserCommandResult is what ApplyUserCommand did.
type UserCommandResult struct {
	Status    string `json:"status"` // applied, refused, duplicate
	Detail    string `json:"detail"`
	Duplicate bool   `json:"duplicate"`
}

// refusal is a business refusal: audited and acknowledged, not retried.
type refusal string

func (r refusal) Error() string { return string(r) }

func normalizeRights(values []string) string {
	clean := []string{}
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" && len(value) <= 64 {
			clean = append(clean, value)
		}
	}
	if len(clean) == 0 {
		clean = []string{"*"}
	}
	raw, _ := json.Marshal(clean)
	return string(raw)
}

// ValidateUserCommand checks a command before it is sent or applied.
func ValidateUserCommand(cmd UserCommand) (UserCommand, error) {
	cmd.CommandID = strings.TrimSpace(cmd.CommandID)
	cmd.TargetKid = strings.TrimSpace(cmd.TargetKid)
	if cmd.CommandID == "" || len(cmd.CommandID) > 64 || cmd.TargetKid == "" || len(cmd.TargetKid) > 64 {
		return UserCommand{}, errors.New("commande utilisateur incomplète")
	}
	cmd.Username = auth.NormalizeUsername(cmd.Username)
	switch cmd.Op {
	case UserOpUpsert:
		username, display, err := auth.ValidateProfile(cmd.Username, cmd.DisplayName, cmd.Role)
		if err != nil {
			return UserCommand{}, err
		}
		cmd.Username, cmd.DisplayName = username, display
		if cmd.PasswordHash != "" && !auth.ValidHash(cmd.PasswordHash) {
			return UserCommand{}, errors.New("empreinte de mot de passe invalide")
		}
	case UserOpReset:
		if !auth.ValidHash(cmd.PasswordHash) {
			return UserCommand{}, errors.New("empreinte de mot de passe invalide")
		}
	case UserOpDelete, UserOpRelease:
	default:
		return UserCommand{}, fmt.Errorf("opération utilisateur inconnue: %s", cmd.Op)
	}
	if cmd.Username == "" {
		return UserCommand{}, errors.New("identifiant manquant")
	}
	return cmd, nil
}

// ApplyUserCommand applies a command from the main instance (authorKid) on
// this instance. A refusal (last administrator, account history…) is audited
// and returned as Status refused with a nil error; an error is returned only
// when nothing could be recorded (database unavailable), so nothing changed.
func (store *Store) ApplyUserCommand(ctx context.Context, cmd UserCommand, authorKid, authorLabel string) (UserCommandResult, error) {
	op, username := cmd.Op, auth.NormalizeUsername(cmd.Username)
	validated, verr := ValidateUserCommand(cmd)
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return UserCommandResult{}, fmt.Errorf("commande utilisateur: %w", err)
	}
	defer tx.Rollback()
	// Single-flight: the audit key is taken first; a concurrent or replayed
	// copy of the same command waits here, then sees the conflict and stops.
	var auditID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO user_admin_audit
		(command_id, origin, author_kid, author_label, op, username, status)
		VALUES (?, 'applied', ?, ?, ?, ?, 'pending')
		ON CONFLICT (command_id, origin) DO NOTHING RETURNING id`,
		strings.TrimSpace(cmd.CommandID), authorKid, authorLabel, op, username).Scan(&auditID)
	if errors.Is(err, sql.ErrNoRows) {
		return UserCommandResult{Status: "duplicate", Duplicate: true}, nil
	}
	if err != nil {
		return UserCommandResult{}, fmt.Errorf("journal des comptes: %w", err)
	}
	result := UserCommandResult{Status: UserCmdApplied}
	switch {
	case cmd.RefuseReason != "":
		err = refusal("refusé : " + cmd.RefuseReason)
	case verr != nil:
		err = refusal(verr.Error())
	default:
		err = store.checkCommandUserLimit(ctx, tx, validated)
		if err == nil {
			err = applyUserCommandTx(ctx, tx, validated, authorKid)
		}
	}
	var refused refusal
	switch {
	case errors.As(err, &refused):
		// Refusals are decided before any write: only the audit row is kept.
		result = UserCommandResult{Status: UserCmdRefused, Detail: refused.Error()}
	case err != nil:
		return UserCommandResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE user_admin_audit SET status = ?, detail = ?, updated_at = paie_now() WHERE id = ?`,
		result.Status, result.Detail, auditID); err != nil {
		return UserCommandResult{}, fmt.Errorf("journal des comptes: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return UserCommandResult{}, fmt.Errorf("commande utilisateur: %w", err)
	}
	log.Printf("comptes: commande %s (%s %s) du site principal %s : %s %s", cmd.CommandID, op, username, authorLabel, result.Status, result.Detail)
	return result, nil
}

// applyUserCommandTx performs the change. Business refusals are returned as
// refusal before any write, so a refused command changes nothing.
func applyUserCommandTx(ctx context.Context, tx *sql.Tx, cmd UserCommand, authorKid string) error {
	var id int64
	var role string
	var enabled int
	err := tx.QueryRowContext(ctx, `SELECT id, role, enabled FROM users WHERE lower(username) = lower(?) FOR UPDATE`, cmd.Username).
		Scan(&id, &role, &enabled)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("lecture du compte: %w", err)
	}
	// otherActiveAdmins counts the enabled admins other than this account.
	otherActiveAdmins := func() (int, error) {
		var n int
		err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = ? AND enabled = 1 AND paused = 0 AND id <> ?`, auth.RoleAdmin, id).Scan(&n)
		return n, err
	}
	losesAdmin := func(stillAdmin bool) error {
		if !exists || role != auth.RoleAdmin || enabled != 1 || stillAdmin {
			return nil
		}
		n, err := otherActiveAdmins()
		if err != nil {
			return fmt.Errorf("comptage des administrateurs: %w", err)
		}
		if n == 0 {
			return refusal("refusé : ce site n’aurait plus aucun administrateur actif")
		}
		return nil
	}
	switch cmd.Op {
	case UserOpUpsert:
		if err := losesAdmin(cmd.Role == auth.RoleAdmin && cmd.Enabled && !cmd.Paused); err != nil {
			return err
		}
		if !exists {
			if cmd.PasswordHash == "" {
				return refusal("refusé : un nouveau compte demande un mot de passe temporaire")
			}
			_, err := tx.ExecContext(ctx, `INSERT INTO users (username, display_name, role, password_hash, enabled, paused,
				allowed_modules, site_ids, managed_by, must_change_password, group_account) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?)`,
				cmd.Username, cmd.DisplayName, cmd.Role, cmd.PasswordHash, boolInt(cmd.Enabled), boolInt(cmd.Paused),
				normalizeRights(cmd.AllowedModules), normalizeRights(cmd.SiteIDs), authorKid, GroupAccountKey(authorKid, cmd.Username))
			if isUniqueViolation(err) {
				return refusal("refusé : identifiant déjà utilisé")
			}
			if err != nil {
				return fmt.Errorf("création du compte: %w", err)
			}
			return nil
		}
		query := `UPDATE users SET display_name = ?, role = ?, enabled = ?, paused = ?, allowed_modules = ?, site_ids = ?,
			managed_by = ?, updated_at = paie_now()`
		args := []any{cmd.DisplayName, cmd.Role, boolInt(cmd.Enabled), boolInt(cmd.Paused),
			normalizeRights(cmd.AllowedModules), normalizeRights(cmd.SiteIDs), authorKid}
		if cmd.PasswordHash != "" {
			query += `, password_hash = ?, must_change_password = 1`
			args = append(args, cmd.PasswordHash)
		}
		_, err := tx.ExecContext(ctx, query+` WHERE id = ?`, append(args, id)...)
		if err != nil {
			return fmt.Errorf("modification du compte: %w", err)
		}
		return nil
	case UserOpReset:
		if !exists {
			return refusal("refusé : compte introuvable sur ce site")
		}
		_, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, must_change_password = 1, managed_by = ?,
			updated_at = paie_now() WHERE id = ?`, cmd.PasswordHash, authorKid, id)
		if err != nil {
			return fmt.Errorf("réinitialisation du compte: %w", err)
		}
		return nil
	case UserOpRelease:
		if !exists {
			return refusal("refusé : compte introuvable sur ce site")
		}
		_, err := tx.ExecContext(ctx, `UPDATE users SET managed_by = '', group_account = '', updated_at = paie_now() WHERE id = ?`, id)
		return err
	case UserOpDelete:
		if !exists {
			return nil // already gone: idempotent
		}
		if err := losesAdmin(false); err != nil {
			return err
		}
		var corrections int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM attendance_punch_changes WHERE changed_by = ?`, id).Scan(&corrections); err != nil {
			return fmt.Errorf("historique du compte: %w", err)
		}
		if corrections > 0 {
			return refusal(fmt.Sprintf("refusé : le compte a signé %d correction(s) de pointage ; désactivez-le plutôt", corrections))
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id); err != nil {
			if isForeignKeyViolation(err) {
				return refusal("refusé : le compte a un historique ; désactivez-le plutôt")
			}
			return fmt.Errorf("suppression du compte: %w", err)
		}
		return nil
	}
	return refusal("opération inconnue")
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

// LocalUserDirectory lists this instance's accounts for publication.
func (store *Store) LocalUserDirectory(ctx context.Context) ([]DirectoryUser, error) {
	// Read first: one connection at a time (the rows below hold theirs).
	groupAccounts, err := store.localGroupAccounts(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := store.db.QueryContext(ctx, `SELECT id, username, display_name, role, enabled,
		paused, allowed_modules, site_ids, created_at, last_login_at, managed_by <> '', must_change_password = 1, language
		FROM users ORDER BY lower(username)`)
	if err != nil {
		return nil, fmt.Errorf("lecture des utilisateurs: %w", err)
	}
	defer rows.Close()
	out := []DirectoryUser{}
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, DirectoryUser{
			Username: user.Username, DisplayName: user.DisplayName, Role: user.Role, Enabled: user.Enabled,
			Paused: user.Paused, AllowedModules: user.AllowedModules, SiteIDs: user.SiteIDs,
			ManagedByMain: user.ManagedByMain, MustChangePassword: user.MustChangePassword, LastLoginAt: user.LastLoginAt,
			Language: user.Language, GroupAccount: groupAccounts[user.ID],
		})
	}
	return out, rows.Err()
}

// RecentUserCommandAcks returns the latest commands applied or refused here.
func (store *Store) RecentUserCommandAcks(ctx context.Context, limit int) ([]UserCommandAck, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT command_id, status, detail FROM user_admin_audit
		WHERE origin = 'applied' AND status IN ('applied', 'refused') ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("journal des comptes: %w", err)
	}
	defer rows.Close()
	out := []UserCommandAck{}
	for rows.Next() {
		var ack UserCommandAck
		if err := rows.Scan(&ack.CommandID, &ack.Status, &ack.Detail); err != nil {
			return nil, err
		}
		out = append(out, ack)
	}
	return out, rows.Err()
}

// RemoteUserDirectory is the published account list of one instance.
type RemoteUserDirectory struct {
	MemberKid   string          `json:"memberKid"`
	Label       string          `json:"label"`
	Sites       string          `json:"sites"`
	Users       []DirectoryUser `json:"users"`
	PublishedAt string          `json:"publishedAt"`
	ReceivedAt  string          `json:"receivedAt"`
}

// SaveRemoteUserDirectory stores the account list published by memberKid
// (the verified author of the event, never a value from the data) and
// settles the commands it acknowledges.
func (store *Store) SaveRemoteUserDirectory(ctx context.Context, memberKid, label, sites, publishedAt string, users []DirectoryUser, acks []UserCommandAck) error {
	raw, err := json.Marshal(users)
	if err != nil {
		return err
	}
	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("annuaire des comptes: %w", err)
	}
	defer tx.Rollback()
	// An older publication arriving late never replaces a newer one.
	if _, err := tx.ExecContext(ctx, `INSERT INTO relay_user_directory (member_kid, label, sites, users_json, published_at, received_at)
		VALUES (?, ?, ?, ?, ?, paie_now())
		ON CONFLICT (member_kid) DO UPDATE SET label = excluded.label, sites = excluded.sites,
			users_json = excluded.users_json, published_at = excluded.published_at, received_at = paie_now()
		WHERE relay_user_directory.published_at <= excluded.published_at`,
		memberKid, label, sites, string(raw), publishedAt); err != nil {
		return fmt.Errorf("annuaire des comptes: %w", err)
	}
	for _, ack := range acks {
		if ack.Status != UserCmdApplied && ack.Status != UserCmdRefused {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE user_admin_audit SET status = ?, detail = ?, updated_at = paie_now()
			WHERE command_id = ? AND origin = 'issued' AND target_kid = ? AND status = 'sent'`,
			ack.Status, ack.Detail, ack.CommandID, memberKid); err != nil {
			return fmt.Errorf("journal des comptes: %w", err)
		}
	}
	return tx.Commit()
}

// ListRemoteUserDirectories returns every instance's published accounts.
func (store *Store) ListRemoteUserDirectories(ctx context.Context) ([]RemoteUserDirectory, error) {
	rows, err := store.db.QueryContext(ctx, `SELECT member_kid, label, sites, users_json, published_at, received_at
		FROM relay_user_directory ORDER BY label, member_kid`)
	if err != nil {
		return nil, fmt.Errorf("annuaire des comptes: %w", err)
	}
	defer rows.Close()
	out := []RemoteUserDirectory{}
	for rows.Next() {
		var item RemoteUserDirectory
		var raw string
		if err := rows.Scan(&item.MemberKid, &item.Label, &item.Sites, &raw, &item.PublishedAt, &item.ReceivedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &item.Users); err != nil {
			item.Users = []DirectoryUser{}
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// RecordUserCommandIssued audits a command sent by the main administrator.
func (store *Store) RecordUserCommandIssued(ctx context.Context, cmd UserCommand, targetLabel, authorKid, authorLabel string) error {
	_, err := store.db.ExecContext(ctx, `INSERT INTO user_admin_audit
		(command_id, origin, target_kid, target_label, author_kid, author_label, op, username, status)
		VALUES (?, 'issued', ?, ?, ?, ?, ?, ?, 'sent')`,
		cmd.CommandID, cmd.TargetKid, targetLabel, authorKid, authorLabel, cmd.Op, cmd.Username)
	if err != nil {
		return fmt.Errorf("journal des comptes: %w", err)
	}
	return nil
}

// UserAdminAuditEntry is one line of the cross-site user audit.
type UserAdminAuditEntry struct {
	CommandID   string `json:"commandId"`
	Origin      string `json:"origin"`
	TargetKid   string `json:"targetKid"`
	TargetLabel string `json:"targetLabel"`
	AuthorLabel string `json:"authorLabel"`
	Op          string `json:"op"`
	Username    string `json:"username"`
	Status      string `json:"status"`
	Detail      string `json:"detail"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

// ListUserAdminAudit returns the latest audit lines (both origins).
func (store *Store) ListUserAdminAudit(ctx context.Context, limit int) ([]UserAdminAuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := store.db.QueryContext(ctx, `SELECT command_id, origin, target_kid, target_label, author_label, op, username,
		status, detail, created_at, updated_at FROM user_admin_audit ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("journal des comptes: %w", err)
	}
	defer rows.Close()
	out := []UserAdminAuditEntry{}
	for rows.Next() {
		var e UserAdminAuditEntry
		if err := rows.Scan(&e.CommandID, &e.Origin, &e.TargetKid, &e.TargetLabel, &e.AuthorLabel, &e.Op, &e.Username,
			&e.Status, &e.Detail, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

const userDirectoryHashKey = "relay_user_directory_published"

// PublishedUserDirectory returns the fingerprint of the last account list
// published to the group (avoids identical events on every restart).
func (store *Store) PublishedUserDirectory(ctx context.Context) (string, error) {
	var value string
	if _, err := store.getSetting(ctx, userDirectoryHashKey, &value); err != nil {
		return "", err
	}
	return value, nil
}

// SetPublishedUserDirectory records the fingerprint just published.
func (store *Store) SetPublishedUserDirectory(ctx context.Context, fingerprint string) error {
	return store.setSetting(ctx, userDirectoryHashKey, fingerprint)
}

// checkCommandUserLimit refuses (audited) an upsert that would create an
// enabled account or enable a disabled one beyond the users limit.
func (store *Store) checkCommandUserLimit(ctx context.Context, tx *sql.Tx, cmd UserCommand) error {
	if cmd.Op != UserOpUpsert || !cmd.Enabled {
		return nil
	}
	var enabled int
	err := tx.QueryRowContext(ctx, `SELECT enabled FROM users WHERE lower(username) = lower(?)`, cmd.Username).Scan(&enabled)
	if err == nil && enabled == 1 {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("lecture du compte: %w", err)
	}
	var limit UserLimitError
	if err := store.checkUserLimit(ctx, tx); errors.As(err, &limit) {
		return refusal("refusé : " + limit.Error())
	} else if err != nil {
		return err
	}
	return nil
}
