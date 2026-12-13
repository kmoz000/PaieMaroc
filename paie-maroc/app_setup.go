package main

import "github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"

// The « Configuration de l'entreprise » checklist is stored in app_settings
// under store.SetupChecklistKey and is NOT sent through the relay: it records
// the onboarding of this installation (its backups, updates, devices and sync
// link are per machine), the relay settings kind only carries the company
// identity, and adding a kind would need every peer to understand it. It is
// still part of the .paiebak backup like every app_settings row.

// GetSetupChecklist returns the manual confirmations, the dismissed flag and
// facts computed from real data (counts only). Admin only.
func (app *App) GetSetupChecklist() (store.SetupChecklist, error) {
	if _, err := app.requireAdmin(); err != nil {
		return store.SetupChecklist{}, err
	}
	checklist, err := app.store.GetSetupChecklist(app.ctx)
	if err != nil {
		return store.SetupChecklist{}, err
	}
	return app.withSetupFacts(checklist)
}

// SaveSetupChecklist stores the manual confirmations and the dismissed flag
// (unknown step ids and client-sent facts are ignored). Admin only.
func (app *App) SaveSetupChecklist(checklist store.SetupChecklist) (store.SetupChecklist, error) {
	if _, err := app.requireAdmin(); err != nil {
		return store.SetupChecklist{}, err
	}
	saved, err := app.store.SaveSetupChecklist(app.ctx, checklist)
	if err != nil {
		return store.SetupChecklist{}, err
	}
	return app.withSetupFacts(saved)
}

func (app *App) withSetupFacts(checklist store.SetupChecklist) (store.SetupChecklist, error) {
	facts, err := app.store.SetupFacts(app.ctx)
	if err != nil {
		return store.SetupChecklist{}, err
	}
	if app.relay != nil {
		relay := app.relayStatus()
		facts.RelayConfigured = relay.Configured
		facts.RelayDailyBackup = relay.DailyBackup
		facts.RelayLastBackupAt = relay.LastBackupAt
	}
	checklist.Facts = facts
	return checklist, nil
}
