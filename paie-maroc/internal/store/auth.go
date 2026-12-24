package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
)

var (
	ErrSetupComplete = errors.New("le compte administrateur initial existe déjà")
	ErrAdminRequired = errors.New("un compte administrateur actif est requis")
	ErrLastAdmin     = errors.New("le dernier administrateur actif ne peut pas être désactivé")
	ErrSelfDisable   = errors.New("vous ne pouvez pas désactiver votre propre compte")
)

func (store *Store) HasUsers(ctx context.Context) (bool, error) {
	var exists bool
	if err := store.q().QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users)`).Scan(&exists); err != nil {
		return false, fmt.Errorf("vérification des comptes: %w", err)
	}
	return exists, nil
}

// CreateInitialAdmin is atomic: only the first caller can create the bootstrap
// account, even if two application processes start at the same time.
func (store *Store) CreateInitialAdmin(ctx context.Context, input auth.CreateInput) (auth.User, error) {
	input.Role = auth.RoleAdmin
	validated, err := auth.ValidateCreateInput(input)
	if err != nil {
		return auth.User{}, err
	}
	hash, err := auth.HashPassword(validated.Password)
	if err != nil {
		return auth.User{}, err
	}
	result, err := store.q().ExecContext(ctx, `INSERT INTO users (username, display_name, role, password_hash)
		SELECT ?, ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM users)`,
		validated.Username, validated.DisplayName, auth.RoleAdmin, hash)
	if err != nil {
		return auth.User{}, fmt.Errorf("création de l’administrateur: %w", err)
	}
	created, err := result.RowsAffected()
	if err != nil {
		return auth.User{}, fmt.Errorf("confirmation de l’administrateur: %w", err)
	}
	if created != 1 {
		return auth.User{}, ErrSetupComplete
	}
	return store.userByUsername(ctx, validated.Username)
}

// Authenticate checks a username and password. Unknown usernames, wrong
// passwords and disabled accounts all return auth.ErrInvalidCredentials after
// the same Argon2id cost; repeated failures lock the username, then every
// login, with an exponential delay (*auth.LockedError, login_throttle.go).
func (store *Store) Authenticate(ctx context.Context, username, password string) (auth.User, error) {
	normalized := auth.NormalizeUsername(username)
	// Refused before any password check while locked: not counted, not logged.
	if err := store.checkLoginLock(ctx, normalized); err != nil {
		return auth.User{}, err
	}
	user, err := store.verifyCredentials(ctx, normalized, password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		if failure := store.recordLoginFailure(ctx, normalized); failure != nil {
			err = failure
		}
		store.auditLoginFailure(ctx, user.Username, err) // "" for an unknown username
		return auth.User{}, err
	}
	if err != nil && user.ID == 0 {
		return auth.User{}, err // database error: never counted as a failure
	}
	// Correct password (even on a paused account): forget this username's failures.
	if clearErr := store.clearLoginFailures(ctx, store.q(), normalized); clearErr != nil {
		return auth.User{}, clearErr
	}
	if err != nil {
		return auth.User{}, err
	}
	if _, err := store.q().ExecContext(ctx, `UPDATE users SET last_login_at = paie_now() WHERE id = ?`, user.ID); err != nil {
		return auth.User{}, fmt.Errorf("mise à jour de la connexion: %w", err)
	}
	return user, nil
}

// verifyCredentials returns the account for a correct password. On
// auth.ErrInvalidCredentials the returned user carries only the username of
// an existing account (for the audit row), never anything else. A paused
// account with a correct password returns the user and the pause error.
func (store *Store) verifyCredentials(ctx context.Context, normalized, password string) (auth.User, error) {
	var user auth.User
	var hash string
	var enabled, paused int
	var allowedModulesJSON, siteIDsJSON string
	var lastLogin sql.NullString
	var managed, mustChange bool
	err := store.q().QueryRowContext(ctx, `SELECT id, username, display_name, role, password_hash, enabled,
		paused, allowed_modules, site_ids, created_at, last_login_at, managed_by <> '', must_change_password = 1, language FROM users WHERE lower(username) = lower(?)`, normalized).Scan(
		&user.ID, &user.Username, &user.DisplayName, &user.Role, &hash, &enabled,
		&paused, &allowedModulesJSON, &siteIDsJSON, &user.CreatedAt, &lastLogin, &managed, &mustChange, &user.Language,
	)
	if errors.Is(err, sql.ErrNoRows) {
		auth.PerformDummyVerification(password)
		return auth.User{}, auth.ErrInvalidCredentials
	}
	if err != nil {
		return auth.User{}, fmt.Errorf("lecture du compte: %w", err)
	}
	if !auth.VerifyPassword(hash, password) || enabled != 1 {
		return auth.User{Username: user.Username}, auth.ErrInvalidCredentials
	}
	if paused == 1 {
		return auth.User{ID: user.ID, Username: user.Username}, errors.New("compte mis en pause par l’administrateur")
	}
	user.Enabled = true
	user.Paused = false
	user.ManagedByMain, user.MustChangePassword = managed, mustChange
	user.AllowedModules = decodeStringSlice(allowedModulesJSON, []string{"*"})
	user.SiteIDs = decodeStringSlice(siteIDsJSON, []string{"*"})
	user.LastLoginAt = lastLogin.String
	return user, nil
}

// ErrUserNotFound means the account no longer exists (deleted meanwhile).
var ErrUserNotFound = errors.New("utilisateur introuvable")

// SetUserLanguage saves the interface language of one user (fr, en, ar).
func (store *Store) SetUserLanguage(ctx context.Context, id int64, language string) error {
	if !auth.ValidLanguage(language) {
		return errors.New("langue inconnue : fr, en ou ar")
	}
	result, err := store.q().ExecContext(ctx, `UPDATE users SET language = ?, updated_at = paie_now() WHERE id = ?`, language, id)
	if err != nil {
		return fmt.Errorf("enregistrement de la langue: %w", err)
	}
	if rows, err := result.RowsAffected(); err == nil && rows != 1 {
		return ErrUserNotFound
	}
	return nil
}

func (store *Store) GetUser(ctx context.Context, id int64) (auth.User, error) {
	return store.userByID(ctx, store.q(), id)
}

func (store *Store) ListUsers(ctx context.Context, actorID int64) ([]auth.User, error) {
	if err := store.requireAdmin(ctx, store.q(), actorID); err != nil {
		return nil, err
	}
	rows, err := store.q().QueryContext(ctx, `SELECT id, username, display_name, role, enabled,
		paused, allowed_modules, site_ids, created_at, last_login_at, managed_by <> '', must_change_password = 1, language FROM users ORDER BY display_name, id`)
	if err != nil {
		return nil, fmt.Errorf("lecture des utilisateurs: %w", err)
	}
	defer rows.Close()
	users := []auth.User{}
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("parcours des utilisateurs: %w", err)
	}
	return users, nil
}

func (store *Store) CreateUser(ctx context.Context, actorID int64, input auth.CreateInput) (auth.User, error) {
	validated, err := auth.ValidateCreateInput(input)
	if err != nil {
		return auth.User{}, err
	}
	hash, err := auth.HashPassword(validated.Password)
	if err != nil {
		return auth.User{}, err
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return auth.User{}, fmt.Errorf("début création utilisateur: %w", err)
	}
	defer tx.Rollback()
	if err := store.requireAdmin(ctx, tx, actorID); err != nil {
		return auth.User{}, err
	}
	if err := store.checkUserLimit(ctx, tx); err != nil {
		return auth.User{}, err
	}
	mods := input.AllowedModules
	if len(mods) == 0 {
		mods = []string{"*"}
	}
	sids := input.SiteIDs
	if len(sids) == 0 {
		sids = []string{"*"}
	}
	modsJSON, _ := json.Marshal(mods)
	sidsJSON, _ := json.Marshal(sids)
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO users (username, display_name, role, password_hash, allowed_modules, site_ids)
		VALUES (?, ?, ?, ?, ?, ?) RETURNING id`, validated.Username, validated.DisplayName, validated.Role, hash, string(modsJSON), string(sidsJSON)).Scan(&id)
	if isUniqueViolation(err) {
		return auth.User{}, fmt.Errorf("l'identifiant %s est déjà utilisé", validated.Username)
	}
	if err != nil {
		return auth.User{}, fmt.Errorf("création utilisateur: %w", err)
	}
	user, err := store.userByID(ctx, tx, id)
	if err != nil {
		return auth.User{}, err
	}
	if err := tx.Commit(); err != nil {
		return auth.User{}, fmt.Errorf("validation utilisateur: %w", err)
	}
	return user, nil
}

func (store *Store) SetUserEnabled(ctx context.Context, actorID, targetID int64, enabled bool) error {
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("début modification utilisateur: %w", err)
	}
	defer tx.Rollback()
	if err := store.requireAdmin(ctx, tx, actorID); err != nil {
		return err
	}
	if err := requireLocallyManaged(ctx, tx, targetID); err != nil {
		return err
	}
	if actorID == targetID && !enabled {
		return ErrSelfDisable
	}
	target, err := store.userByID(ctx, tx, targetID)
	if err != nil {
		return err
	}
	if enabled && !target.Enabled {
		if err := store.checkUserLimit(ctx, tx); err != nil {
			return err
		}
	}
	if !enabled && target.Role == auth.RoleAdmin && target.Enabled {
		var activeAdmins int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = ? AND enabled = 1`, auth.RoleAdmin).Scan(&activeAdmins); err != nil {
			return fmt.Errorf("comptage des administrateurs: %w", err)
		}
		if activeAdmins <= 1 {
			return ErrLastAdmin
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET enabled = ?, updated_at = paie_now() WHERE id = ?`, enabled, targetID); err != nil {
		return fmt.Errorf("modification utilisateur: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("validation utilisateur: %w", err)
	}
	return nil
}

func (store *Store) ResetUserPassword(ctx context.Context, actorID, targetID int64, password string) error {
	if err := auth.ValidatePassword(password); err != nil {
		return err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("début réinitialisation: %w", err)
	}
	defer tx.Rollback()
	if err := store.requireAdmin(ctx, tx, actorID); err != nil {
		return err
	}
	if err := requireLocallyManaged(ctx, tx, targetID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = paie_now() WHERE id = ?`, hash, targetID)
	if err != nil {
		return fmt.Errorf("réinitialisation du mot de passe: %w", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return errors.New("utilisateur introuvable")
	}
	// The administrator's reset also unlocks the account (login_throttle.go).
	var username string
	if err := tx.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, targetID).Scan(&username); err != nil {
		return fmt.Errorf("réinitialisation du mot de passe: %w", err)
	}
	if err := store.clearLoginFailures(ctx, tx, auth.NormalizeUsername(username)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("validation du mot de passe: %w", err)
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

type databaseQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (store *Store) SetUserPaused(ctx context.Context, actorID, targetID int64, paused bool) error {
	if actorID == targetID && paused {
		return errors.New("vous ne pouvez pas mettre votre propre compte en pause")
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("début mise en pause: %w", err)
	}
	defer tx.Rollback()
	if err := store.requireAdmin(ctx, tx, actorID); err != nil {
		return err
	}
	if err := requireLocallyManaged(ctx, tx, targetID); err != nil {
		return err
	}
	val := 0
	if paused {
		val = 1
	}
	res, err := tx.ExecContext(ctx, `UPDATE users SET paused = ?, updated_at = paie_now() WHERE id = ?`, val, targetID)
	if err != nil {
		return fmt.Errorf("mise en pause du compte: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("utilisateur introuvable")
	}
	return tx.Commit()
}

func (store *Store) SetUserPermissions(ctx context.Context, actorID, targetID int64, allowedModules, siteIDs []string) error {
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("début mise à jour permissions: %w", err)
	}
	defer tx.Rollback()
	if err := store.requireAdmin(ctx, tx, actorID); err != nil {
		return err
	}
	if err := requireLocallyManaged(ctx, tx, targetID); err != nil {
		return err
	}
	if len(allowedModules) == 0 {
		allowedModules = []string{"*"}
	}
	if len(siteIDs) == 0 {
		siteIDs = []string{"*"}
	}
	modRaw, _ := json.Marshal(allowedModules)
	siteRaw, _ := json.Marshal(siteIDs)
	res, err := tx.ExecContext(ctx, `UPDATE users SET allowed_modules = ?, site_ids = ?, updated_at = paie_now() WHERE id = ?`,
		string(modRaw), string(siteRaw), targetID)
	if err != nil {
		return fmt.Errorf("mise à jour des droits: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("utilisateur introuvable")
	}
	return tx.Commit()
}

func (store *Store) requireAdmin(ctx context.Context, query databaseQuerier, id int64) error {
	var allowed bool
	if err := query.QueryRowContext(ctx, `SELECT EXISTS(
		SELECT 1 FROM users WHERE id = ? AND role = ? AND enabled = 1 AND paused = 0
	)`, id, auth.RoleAdmin).Scan(&allowed); err != nil {
		return fmt.Errorf("vérification administrateur: %w", err)
	}
	if !allowed {
		return ErrAdminRequired
	}
	return nil
}

func (store *Store) userByUsername(ctx context.Context, username string) (auth.User, error) {
	return scanUser(store.q().QueryRowContext(ctx, `SELECT id, username, display_name, role, enabled,
		paused, allowed_modules, site_ids, created_at, last_login_at, managed_by <> '', must_change_password = 1, language FROM users WHERE lower(username) = lower(?)`, username))
}

func (store *Store) userByID(ctx context.Context, query databaseQuerier, id int64) (auth.User, error) {
	return scanUser(query.QueryRowContext(ctx, `SELECT id, username, display_name, role, enabled,
		paused, allowed_modules, site_ids, created_at, last_login_at, managed_by <> '', must_change_password = 1, language FROM users WHERE id = ?`, id))
}

func scanUser(row rowScanner) (auth.User, error) {
	var user auth.User
	var enabled, paused int
	var allowedModulesJSON, siteIDsJSON string
	var lastLogin sql.NullString
	if err := row.Scan(&user.ID, &user.Username, &user.DisplayName, &user.Role, &enabled,
		&paused, &allowedModulesJSON, &siteIDsJSON, &user.CreatedAt, &lastLogin,
		&user.ManagedByMain, &user.MustChangePassword, &user.Language); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return auth.User{}, ErrUserNotFound
		}
		return auth.User{}, fmt.Errorf("décodage utilisateur: %w", err)
	}
	user.Enabled = enabled == 1
	user.Paused = paused == 1
	user.AllowedModules = decodeStringSlice(allowedModulesJSON, []string{"*"})
	user.SiteIDs = decodeStringSlice(siteIDsJSON, []string{"*"})
	user.LastLoginAt = lastLogin.String
	return user, nil
}

func decodeStringSlice(raw string, fallback []string) []string {
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil || len(out) == 0 {
		return fallback
	}
	return out
}

// ErrManagedByMain refuses a local change to an account administered by the
// main instance of the sync group.
var ErrManagedByMain = errors.New("ce compte est géré par l’administrateur du site principal : seules ses modifications s’appliquent")

func requireLocallyManaged(ctx context.Context, query databaseQuerier, targetID int64) error {
	var managed string
	err := query.QueryRowContext(ctx, `SELECT managed_by FROM users WHERE id = ?`, targetID).Scan(&managed)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUserNotFound
	}
	if err != nil {
		return fmt.Errorf("lecture du compte: %w", err)
	}
	if managed != "" {
		return ErrManagedByMain
	}
	return nil
}

// ChangeOwnPassword replaces the signed-in user's password (current one
// required) and clears a temporary credential set by the main administrator.
func (store *Store) ChangeOwnPassword(ctx context.Context, userID int64, current, next string) error {
	if current == next {
		return errors.New("choisissez un mot de passe différent du mot de passe temporaire")
	}
	hash, err := auth.HashPassword(next)
	if err != nil {
		return err
	}
	var stored string
	if err := store.q().QueryRowContext(ctx, `SELECT password_hash FROM users WHERE id = ? AND enabled = 1`, userID).Scan(&stored); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUserNotFound
		}
		return fmt.Errorf("lecture du compte: %w", err)
	}
	if !auth.VerifyPassword(stored, current) {
		return auth.ErrInvalidCredentials
	}
	// The WHERE re-checks the hash just verified: a concurrent reset wins.
	result, err := store.q().ExecContext(ctx, `UPDATE users SET password_hash = ?, must_change_password = 0, updated_at = paie_now()
		WHERE id = ? AND password_hash = ?`, hash, userID, stored)
	if err != nil {
		return fmt.Errorf("changement du mot de passe: %w", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errors.New("le mot de passe a été modifié entre-temps : reconnectez-vous")
	}
	return nil
}
