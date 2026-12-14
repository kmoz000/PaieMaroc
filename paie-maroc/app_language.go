package main

import "github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"

// SetMyLanguage saves the interface language of the signed-in user (fr, en,
// ar) in the database: it follows the user to any computer of the base, is
// applied at login, travels in backups and snapshots, and is published with
// the other account fields to the sync group's user directory. Before login
// (login screen, first-run wizard) the computer's default applies (kept by
// the interface).
func (app *App) SetMyLanguage(language string) (auth.User, error) {
	if err := app.ready(); err != nil {
		return auth.User{}, err
	}
	user, err := app.currentUser()
	if err != nil {
		return auth.User{}, err
	}
	if user.Language == language {
		return user, nil
	}
	if err := app.store.SetUserLanguage(app.ctx, user.ID, language); err != nil {
		return auth.User{}, err
	}
	go app.relayPublishUserDirectory()
	return app.currentUser()
}
