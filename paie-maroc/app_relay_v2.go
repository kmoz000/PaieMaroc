package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
)

// Protocol v2 groups (relay/PROTOCOL.md "Protocol v2"): branch sites,
// regrant ("upgrade") of an installation, owner key backup.

// RelayRegrantInput gives an installation more sites (owner; all-sites
// admins for the clones they manage).
type RelayRegrantInput struct {
	Kid string `json:"kid"`
	// Sites is the complete new list (the current sites plus the added ones).
	Sites []string `json:"sites"`
}

// RelayKeyRestoreInput restores the main site's sync identity on a fresh
// installation from the relay's key backup.
type RelayKeyRestoreInput struct {
	RelayURL   string `json:"relayUrl"`
	Room       string `json:"room"`
	Passphrase string `json:"passphrase"`
}

// relayAllowSite refuses, with a clear message, a site an installation of a
// v2 group limited to some sites (a branch site) may not create or modify.
func (app *App) relayAllowSite(siteID string) error {
	engine := app.relayEngine()
	if engine == nil {
		return nil
	}
	status := engine.Status(app.ctx)
	if !status.Enabled || status.State == "pending" || status.State == "revoked" ||
		status.Protocol != relaysync.ProtocolV2 || status.Sites == "" || status.Sites == "*" {
		return nil
	}
	site := relaySite(siteID)
	if relaysync.SitesCover(status.Sites, site) {
		return nil
	}
	what := "Cette installation"
	if status.Kind == relaysync.InstallBranch {
		what = "Cette installation est un site succursale du groupe : elle"
	}
	return fmt.Errorf("%s ne peut créer ou modifier que ses propres sites (%s). Pour ajouter le site %s, le site principal doit vous l'attribuer (Synchronisation › Synchronisation › Membres › Mettre à niveau)",
		what, strings.ReplaceAll(status.Sites, ",", ", "), site)
}

// RelayRegrantMember gives an installation of the group more sites (protocol
// 2): a new signed claim, then the keys of the added sites for every epoch,
// so it receives their history. Only additions are possible.
func (app *App) RelayRegrantMember(input RelayRegrantInput) (RelayMemberView, error) {
	engine, err := app.requireRelayEngine()
	if err != nil {
		return RelayMemberView{}, err
	}
	ctx, cancel := context.WithTimeout(app.ctx, 60*time.Second)
	defer cancel()
	member, err := engine.Regrant(ctx, strings.TrimSpace(input.Kid), input.Sites)
	if err != nil {
		return RelayMemberView{}, err
	}
	return RelayMemberView{
		Kid: member.Kid, Label: member.Label, Role: member.Role, Sites: member.Sites, Status: member.Status, Kind: member.Kind,
		JoinedAt: member.JoinedAt, LastSeenAt: member.LastSeenAt,
	}, nil
}

// RelayKeyBackupUpload seals the main site's sync identity with a passphrase
// (12 characters or more, never sent) and stores it on the relay, so the main
// site can be reinstalled from the group id and the passphrase.
func (app *App) RelayKeyBackupUpload(passphrase string) (RelayStatusView, error) {
	engine, err := app.requireRelayEngine()
	if err != nil {
		return RelayStatusView{}, err
	}
	ctx, cancel := context.WithTimeout(app.ctx, 60*time.Second)
	defer cancel()
	if err := engine.UploadKeyBackup(ctx, passphrase); err != nil {
		return RelayStatusView{}, err
	}
	return app.relayStatus(), nil
}

// RelayKeyBackupDelete removes the main site's key backup from the relay.
func (app *App) RelayKeyBackupDelete() (RelayStatusView, error) {
	engine, err := app.requireRelayEngine()
	if err != nil {
		return RelayStatusView{}, err
	}
	ctx, cancel := context.WithTimeout(app.ctx, 30*time.Second)
	defer cancel()
	if err := engine.DeleteKeyBackup(ctx); err != nil {
		return RelayStatusView{}, err
	}
	return app.relayStatus(), nil
}

// RelayKeyBackupRestore rebuilds the main site's sync identity on a fresh
// installation (no group yet) from the relay's key backup, the group id and
// the passphrase, then resumes synchronisation (the group's history is
// replayed into this database).
func (app *App) RelayKeyBackupRestore(input RelayKeyRestoreInput) (RelayStatusView, error) {
	if _, err := app.requireAdmin(); err != nil {
		return RelayStatusView{}, err
	}
	if err := app.requireRelayReady(); err != nil {
		return RelayStatusView{}, err
	}
	if err := app.refuseIfConfigured(); err != nil {
		return RelayStatusView{}, err
	}
	relayURL, err := checkRelayURL(input.RelayURL)
	if err != nil {
		return RelayStatusView{}, err
	}
	if strings.TrimSpace(input.Room) == "" || input.Passphrase == "" {
		return RelayStatusView{}, errors.New("identifiant du groupe et phrase de récupération requis")
	}
	ctx, cancel := context.WithTimeout(app.ctx, 60*time.Second)
	defer cancel()
	engine, err := relaysync.RestoreKeyBackup(ctx, app.relayOptions(), relayURL, input.Room, input.Passphrase)
	if err != nil {
		return RelayStatusView{}, err
	}
	app.relay.mu.Lock()
	app.relay.engine = engine
	app.relay.mu.Unlock()
	engine.Start(app.relay.ctx)
	go app.relayPublishUserDirectory()
	return app.relayStatus(), nil
}
