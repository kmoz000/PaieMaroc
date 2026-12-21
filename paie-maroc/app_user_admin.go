package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Cross-site user administration (« Accès & utilisateurs › Comptes des autres
// sites »). The administrator of the main instance (sync group owner) lists
// and administers the accounts of every instance through signed, end-to-end
// encrypted user.command changes; each instance publishes its accounts
// (user.directory, no password hashes) and applies the commands addressed to
// it, audited in user_admin_audit. Passwords never travel: a reset or a
// creation sends the hash of a temporary password shown once to the main
// administrator, and the account must change it at its next login.

// RemoteUserSite is one instance of the group with its published accounts.
type RemoteUserSite struct {
	Kid         string                `json:"kid"`
	Label       string                `json:"label"`
	Role        string                `json:"role"`
	Sites       string                `json:"sites"`
	Status      string                `json:"status"`
	Published   bool                  `json:"published"`
	PublishedAt string                `json:"publishedAt"`
	Users       []store.DirectoryUser `json:"users"`
}

// RemoteUsersView is the main administrator's screen state.
type RemoteUsersView struct {
	IsMain bool                        `json:"isMain"`
	Reason string                      `json:"reason,omitempty"`
	Sites  []RemoteUserSite            `json:"sites"`
	Audit  []store.UserAdminAuditEntry `json:"audit"`
}

// RemoteUserInput is one order of the main administrator.
type RemoteUserInput struct {
	TargetKid      string   `json:"targetKid"`
	Op             string   `json:"op"` // create, update, reset, delete, release
	Username       string   `json:"username"`
	DisplayName    string   `json:"displayName"`
	Role           string   `json:"role"`
	Enabled        bool     `json:"enabled"`
	Paused         bool     `json:"paused"`
	AllowedModules []string `json:"allowedModules"`
	SiteIDs        []string `json:"siteIds"`
}

// RemoteUserResult is shown once: TemporaryPassword is never stored.
type RemoteUserResult struct {
	CommandID         string `json:"commandId"`
	TemporaryPassword string `json:"temporaryPassword,omitempty"`
}

var errNotMainInstance = errors.New("réservé à l’administrateur du site principal (instance propriétaire du groupe de synchronisation)")

// requireMainAdmin: a local administrator on the owner instance of an active group.
func (app *App) requireMainAdmin() (auth.User, *relaysync.Engine, relaysync.Status, error) {
	user, err := app.requireAdmin()
	if err != nil {
		return auth.User{}, nil, relaysync.Status{}, err
	}
	engine := app.relayEngine()
	if engine == nil {
		return auth.User{}, nil, relaysync.Status{}, errNotMainInstance
	}
	status := engine.Status(app.ctx)
	if !status.Enabled || status.Role != relaysync.RoleOwner || status.State == "revoked" {
		return auth.User{}, nil, relaysync.Status{}, errNotMainInstance
	}
	return user, engine, status, nil
}

// RelayUserDirectory lists the accounts of every other instance of the group.
func (app *App) RelayUserDirectory() (RemoteUsersView, error) {
	if _, err := app.requireAdmin(); err != nil {
		return RemoteUsersView{}, err
	}
	_, engine, status, err := app.requireMainAdmin()
	if err != nil {
		return RemoteUsersView{IsMain: false, Reason: err.Error(), Sites: []RemoteUserSite{}, Audit: []store.UserAdminAuditEntry{}}, nil
	}
	dirs, err := app.store.ListRemoteUserDirectories(app.ctx)
	if err != nil {
		return RemoteUsersView{}, err
	}
	byKid := map[string]store.RemoteUserDirectory{}
	for _, dir := range dirs {
		byKid[dir.MemberKid] = dir
	}
	view := RemoteUsersView{IsMain: true, Sites: []RemoteUserSite{}}
	ctx, cancel := context.WithTimeout(app.ctx, 20*time.Second)
	defer cancel()
	members, merr := engine.Members(ctx)
	seen := map[string]bool{status.Kid: true}
	for _, member := range members {
		if seen[member.Kid] || member.Status == relaysync.StatusRevoked || sameSiteSet(member.Sites, status.Sites) {
			continue
		}
		seen[member.Kid] = true
		site := RemoteUserSite{Kid: member.Kid, Label: member.Label, Role: member.Role, Sites: member.Sites, Status: member.Status, Users: []store.DirectoryUser{}}
		if dir, ok := byKid[member.Kid]; ok {
			site.Published, site.PublishedAt, site.Users = true, dir.PublishedAt, dir.Users
		}
		view.Sites = append(view.Sites, site)
	}
	// Relay unreachable: still show what was received.
	if merr != nil {
		for _, dir := range dirs {
			if !seen[dir.MemberKid] && !sameSiteSet(dir.Sites, status.Sites) {
				seen[dir.MemberKid] = true
				view.Sites = append(view.Sites, RemoteUserSite{Kid: dir.MemberKid, Label: dir.Label, Sites: dir.Sites,
					Status: "inconnu", Published: true, PublishedAt: dir.PublishedAt, Users: dir.Users})
			}
		}
	}
	if view.Audit, err = app.store.ListUserAdminAudit(app.ctx, 50); err != nil {
		return RemoteUsersView{}, err
	}
	return view, nil
}

// sameSiteSet reports a member covering this installation's own site set
// (an all-sites or same-sites claim, typically a clone of this site that
// restored its backup, users table included): its accounts are this site's,
// already listed above, not another site's. A clone of a branch is kept.
func sameSiteSet(sites, ownSites string) bool {
	norm := func(value string) string {
		value = strings.TrimSpace(value)
		if value == "" {
			return "*"
		}
		parts := strings.Split(value, ",")
		for i := range parts {
			parts[i] = strings.ToUpper(strings.TrimSpace(parts[i]))
		}
		slices.Sort(parts)
		return strings.Join(parts, ",")
	}
	sites = norm(sites)
	return sites == "*" || sites == norm(ownSites)
}

func newCommandID() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

// RelayUserCommand sends one order to another instance. For a creation or a
// reset it returns the temporary password, to give to the person; only its
// hash is sent.
func (app *App) RelayUserCommand(input RemoteUserInput) (RemoteUserResult, error) {
	user, engine, status, err := app.requireMainAdmin()
	if err != nil {
		return RemoteUserResult{}, err
	}
	input.TargetKid = strings.TrimSpace(input.TargetKid)
	if input.TargetKid == "" || input.TargetKid == status.Kid {
		return RemoteUserResult{}, errors.New("choisissez un autre site (les comptes de ce poste se gèrent dans la liste ci-dessus)")
	}
	dirs, err := app.store.ListRemoteUserDirectories(app.ctx)
	if err != nil {
		return RemoteUserResult{}, err
	}
	var target *store.RemoteUserDirectory
	for i := range dirs {
		if dirs[i].MemberKid == input.TargetKid {
			target = &dirs[i]
		}
	}
	if target == nil {
		return RemoteUserResult{}, errors.New("ce site n’a pas encore publié ses comptes : attendez sa prochaine synchronisation")
	}
	id, err := newCommandID()
	if err != nil {
		return RemoteUserResult{}, err
	}
	cmd := store.UserCommand{
		CommandID: id, TargetKid: input.TargetKid, Username: input.Username, DisplayName: input.DisplayName,
		Role: input.Role, Enabled: input.Enabled, Paused: input.Paused, AllowedModules: input.AllowedModules,
		SiteIDs: input.SiteIDs, IssuedBy: user.DisplayName,
	}
	result := RemoteUserResult{CommandID: id}
	known := false
	for _, existing := range target.Users {
		if existing.Username == auth.NormalizeUsername(input.Username) {
			known = true
		}
	}
	switch input.Op {
	case "create", "reset":
		if input.Op == "create" && known {
			return RemoteUserResult{}, errors.New("cet identifiant existe déjà sur ce site")
		}
		if input.Op == "reset" && !known {
			return RemoteUserResult{}, errors.New("compte inconnu sur ce site")
		}
		password, err := auth.GenerateTemporaryPassword()
		if err != nil {
			return RemoteUserResult{}, err
		}
		if cmd.PasswordHash, err = auth.HashPassword(password); err != nil {
			return RemoteUserResult{}, err
		}
		result.TemporaryPassword = password
		cmd.Op = store.UserOpUpsert
		if input.Op == "reset" {
			cmd.Op = store.UserOpReset
		}
	case "update":
		if !known {
			return RemoteUserResult{}, errors.New("compte inconnu sur ce site")
		}
		cmd.Op = store.UserOpUpsert
	case "delete":
		cmd.Op = store.UserOpDelete
	case "release":
		cmd.Op = store.UserOpRelease
	default:
		return RemoteUserResult{}, errors.New("action inconnue")
	}
	cmd, err = store.ValidateUserCommand(cmd)
	if err != nil {
		return RemoteUserResult{}, err
	}
	change, err := relaysync.NewChange(relaysync.KindUserCommand, firstSite(target.Sites), cmd)
	if err != nil {
		return RemoteUserResult{}, err
	}
	// Audit first: a command is never sent without its trace here.
	if err := app.store.RecordUserCommandIssued(app.ctx, cmd, target.Label, status.Kid, user.DisplayName); err != nil {
		return RemoteUserResult{}, err
	}
	if err := engine.Enqueue(app.ctx, change); err != nil {
		return RemoteUserResult{}, err
	}
	log.Printf("comptes: commande %s (%s %s) envoyée à %s par %s", id, cmd.Op, cmd.Username, target.Label, user.Username)
	return result, nil
}

// firstSite is the site header of a change for an instance's claim.
func firstSite(sites string) string {
	sites = strings.TrimSpace(sites)
	if sites == "" || sites == "*" {
		return "SITE-01"
	}
	return strings.Split(sites, ",")[0]
}

// relayPublishUserDirectory publishes this instance's accounts and the
// outcome of the latest commands. Instances whose relay role cannot write
// (lecteur, pending) simply do not publish.
func (app *App) relayPublishUserDirectory() {
	engine := app.relayEngine()
	if engine == nil || app.store == nil {
		return
	}
	status := engine.Status(app.ctx)
	if !status.Enabled || !relaysync.RoleAllows(status.Role, relaysync.ScopeOf(relaysync.KindUserDirectory)) {
		return
	}
	users, err := app.store.LocalUserDirectory(app.ctx)
	if err != nil {
		log.Printf("relais: annuaire des comptes non publié: %v", err)
		return
	}
	acks, err := app.store.RecentUserCommandAcks(app.ctx, 50)
	if err != nil {
		log.Printf("relais: annuaire des comptes non publié: %v", err)
		return
	}
	// Same accounts and outcomes already published in this group: nothing to send.
	raw, _ := json.Marshal(struct {
		Room, Kid string
		Users     []store.DirectoryUser
		Acks      []store.UserCommandAck
	}{status.Room, status.Kid, users, acks})
	sum := sha256.Sum256(raw)
	fingerprint := hex.EncodeToString(sum[:])
	userDirectoryMu.Lock()
	defer userDirectoryMu.Unlock()
	if previous, err := app.store.PublishedUserDirectory(app.ctx); err == nil && previous == fingerprint {
		return
	}
	data := relaysync.UserDirectory{PublishedAt: time.Now().UTC().Format(time.RFC3339Nano), Users: users, Acks: acks}
	change, err := relaysync.NewChange(relaysync.KindUserDirectory, firstSite(status.Sites), data)
	if err == nil {
		err = engine.Enqueue(app.ctx, change)
	}
	if err == nil {
		err = app.store.SetPublishedUserDirectory(app.ctx, fingerprint)
	}
	if err != nil {
		log.Printf("relais: annuaire des comptes non publié: %v", err)
	}
}

// userDirectoryMu serialises publications (fingerprint check then enqueue).
var userDirectoryMu sync.Mutex

// startUserDirectoryPublisher republishes the accounts when they change and
// right after this instance joins, is admitted or re-enabled (checked every
// minute; identical lists are not sent again).
func (app *App) startUserDirectoryPublisher(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				app.relayPublishUserDirectory()
			}
		}
	}()
}

// ChangeOwnPassword lets the signed-in user replace their password; it is the
// only action allowed while a temporary password is set.
func (app *App) ChangeOwnPassword(current, next string) (AuthState, error) {
	if err := app.ready(); err != nil {
		return AuthState{}, err
	}
	user, err := app.currentUser()
	if err != nil {
		return AuthState{}, err
	}
	if err := app.store.ChangeOwnPassword(app.ctx, user.ID, current, next); err != nil {
		return AuthState{}, err
	}
	// « Rester connecté » ends with the old password, on every device.
	if app.principal == nil {
		app.forgetLocalRemembered()
	}
	app.revokeRememberedFor(user.ID)
	go app.relayPublishUserDirectory()
	updated, err := app.currentUser()
	if err != nil {
		return AuthState{}, err
	}
	return AuthState{Authenticated: true, User: &updated}, nil
}

// afterUserChange republishes this instance's accounts after a local change.
func (app *App) afterUserChange(err error) error {
	if err == nil {
		go app.relayPublishUserDirectory()
	}
	return err
}

// DeleteUser removes a local account (administrators only). The store
// re-checks every rule (never oneself, never the last enabled administrator,
// never an account managed by the main instance) and writes the audit row;
// the change reaches the group through the republished account directory,
// like an enable/disable.
func (app *App) DeleteUser(id int64) error {
	actor, err := app.requireAdmin()
	if err != nil {
		return err
	}
	if err := app.mcpGuardUserTarget(id); err != nil {
		return err
	}
	if _, err := app.store.DeleteUser(app.ctx, actor.ID, id, actor.DisplayName); err != nil {
		log.Printf("comptes: suppression du compte %d refusée ou échouée (%s): %v", id, actor.Username, err)
		return err
	}
	return app.afterUserChange(nil)
}
