package main

import "github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"

// GetCNSSExportSettings returns the e-BDS options: 26 days for everyone, SMIG
// floor and the SMIG amount (legal value by default).
func (app *App) GetCNSSExportSettings() (store.CNSSExportSettings, error) {
	if _, err := app.requireAnyModule(modulesExports...); err != nil {
		return store.CNSSExportSettings{}, err
	}
	return app.store.GetCNSSExportSettings(app.ctx)
}

// SaveCNSSExportSettings stores the e-BDS options (administrators only).
func (app *App) SaveCNSSExportSettings(settings store.CNSSExportSettings) (store.CNSSExportSettings, error) {
	if _, err := app.requireAdmin(); err != nil {
		return store.CNSSExportSettings{}, err
	}
	return app.store.SaveCNSSExportSettings(app.ctx, settings)
}
