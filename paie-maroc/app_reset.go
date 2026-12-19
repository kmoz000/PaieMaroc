package main

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"sync/atomic"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

// ResetConfirmPhrase must be typed exactly in the reset dialog.
const ResetConfirmPhrase = "EFFACER TOUTES LES DONNÉES"

// resetRunning keeps the reset single-flight.
var resetRunning atomic.Bool

// ResetResult names the snapshot taken just before the reset.
type ResetResult struct {
	Snapshot string `json:"snapshot"`
	Dir      string `json:"dir"`
}

// ResetDatabaseToZero empties the whole database, like a clean install, and
// signs out (the first-run wizard follows and offers the snapshot back).
// Hidden: opened from a secret phrase in the global search. Guards, in order:
// window only (never MCP), admin session, the admin password typed again, the
// exact confirmation phrase, one reset at a time, not a member of a sync group
// (the group would send its data back), and a verified snapshot first: no
// « continuer sans sauvegarde ».
func (app *App) ResetDatabaseToZero(password, confirmation string) (ResetResult, error) {
	if app.principal != nil {
		return ResetResult{}, errors.New("remise à zéro refusée : réservée à la fenêtre de l'application")
	}
	user, err := app.requireAdmin()
	if err != nil {
		return ResetResult{}, err
	}
	if _, err := app.store.Authenticate(app.ctx, user.Username, password); err != nil {
		return ResetResult{}, errors.New("mot de passe administrateur incorrect")
	}
	if strings.TrimSpace(confirmation) != ResetConfirmPhrase {
		return ResetResult{}, fmt.Errorf("tapez exactement « %s » pour confirmer", ResetConfirmPhrase)
	}
	if !resetRunning.CompareAndSwap(false, true) {
		return ResetResult{}, errors.New("une remise à zéro est déjà en cours")
	}
	defer resetRunning.Store(false)
	if engine := app.relayEngine(); engine != nil && engine.Status(app.ctx).Configured {
		return ResetResult{}, errors.New("ce poste fait partie d'un groupe de synchronisation : quittez d'abord le groupe (Paramètres › Synchronisation), sinon le groupe renverrait ses données")
	}
	runtime := snapshotState.Load()
	if runtime == nil {
		return ResetResult{}, errors.New("remise à zéro refusée : les snapshots ne sont pas disponibles, rien ne pourrait être récupéré")
	}
	snapshot, taken, err := runtime.manager.TakeBefore(app.ctx, "remise-a-zero", "Avant remise à zéro de la base")
	if err != nil {
		return ResetResult{}, fmt.Errorf("remise à zéro annulée : le snapshot de sécurité a échoué (%w)", err)
	}
	if !taken {
		return ResetResult{}, errors.New("la base est déjà vide")
	}
	log.Printf("REMISE À ZÉRO de la base demandée par %s ; snapshot %s", user.Username, snapshot.Name)
	if err := app.store.ResetToZero(app.ctx); err != nil {
		log.Printf("REMISE À ZÉRO en échec: %v", err)
		return ResetResult{}, err
	}
	appendResetJournal(user, snapshot)
	runtime.mu.Lock()
	runtime.emptyWithSnapshot = &snapshot
	runtime.mu.Unlock()
	app.setSession(0)
	log.Printf("REMISE À ZÉRO terminée ; base vide, snapshot %s proposé à l'assistant de démarrage", snapshot.Name)
	return ResetResult{Snapshot: snapshot.Name, Dir: runtime.manager.Dir()}, nil
}

func appendResetJournal(user auth.User, snapshot store.Snapshot) {
	if dir, err := updateStateDir(); err == nil {
		updater.AppendJournal(dir, updater.JournalEntry{Level: updater.LevelError, Event: "remise-a-zero", Version: version,
			Message: fmt.Sprintf("Base remise à zéro par %s. Données récupérables depuis le snapshot %s.", user.Username, snapshot.Name)})
	}
}
