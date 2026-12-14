package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestUserLanguageIsSavedAppliedAtLoginAndBackedUp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	app := newTestApp(t)
	const password = "phrase secrète robuste"
	state, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: password})
	if err != nil {
		t.Fatal(err)
	}
	if state.User == nil || state.User.Language != "" {
		t.Fatalf("langue initiale = %+v (vide : la langue de l'ordinateur s'applique)", state.User)
	}
	if _, err := app.SetMyLanguage("de"); err == nil {
		t.Fatal("langue inconnue acceptée")
	}
	user, err := app.SetMyLanguage("ar")
	if err != nil || user.Language != "ar" {
		t.Fatalf("langue = %+v / %v", user, err)
	}
	app.Logout()
	if _, err := app.SetMyLanguage("en"); err == nil {
		t.Fatal("langue changée sans session")
	}
	state, err = app.Login("admin.paie", password)
	if err != nil || state.User == nil || state.User.Language != "ar" {
		t.Fatalf("connexion = %+v / %v", state.User, err)
	}
	directory, err := app.store.LocalUserDirectory(ctx)
	if err != nil || len(directory) != 1 || directory[0].Language != "ar" {
		t.Fatalf("annuaire publié = %+v / %v", directory, err)
	}

	// Backups read the columns dynamically: the language travels with them.
	path := filepath.Join(t.TempDir(), "sauvegarde"+store.BackupExtension)
	if err := app.store.Backup(ctx, path); err != nil {
		t.Fatal(err)
	}
	other := newTestApp(t)
	if err := other.store.RestoreSnapshot(ctx, path); err != nil {
		t.Fatal(err)
	}
	state, err = other.Login("admin.paie", password)
	if err != nil || state.User == nil || state.User.Language != "ar" {
		t.Fatalf("après restauration = %+v / %v", state.User, err)
	}
}
