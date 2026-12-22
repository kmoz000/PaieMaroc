package main

// « Mettre la base de côté et restaurer le dernier snapshot » (start-up error
// screen): when the database cannot start, the broken cluster is MOVED (never
// deleted) to <postgres>/base-mise-de-cote-<date>, a fresh cluster is created
// and the newest verified snapshot restored into it. Only on an explicit
// confirmation; never automatic.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/usererr"
)

// PhaseStartupRescue: the rescue runs (progress screen).
const PhaseStartupRescue = "sauvetage"

// rescueAfterSetAside (tests): runs once the broken cluster is set aside,
// before the fresh one starts; an error stops the rescue there.
var rescueAfterSetAside func(aside string) error

// RescueDatabaseFromSnapshot sets the broken database aside and restores the
// latest verified snapshot (name: the one shown on the error screen;
// confirmed: the user ticked the confirmation). Refused unless the start
// failed and nothing else runs. Steps: the snapshot is checked end to end
// (checksum, full read) before anything moves; this installation's own
// PostgreSQL is stopped; pgdata is moved aside; a fresh cluster is created,
// the snapshot restored and its counts verified; then the app opens
// normally. On any failure the set-aside folder is left untouched and the
// error says where it is.
func (app *App) RescueDatabaseFromSnapshot(name string, confirmed bool) (StartupStatus, error) {
	if !confirmed {
		return startup.get(), errors.New("confirmation requise : rien n'a été modifié")
	}
	if app.dbAppDir == "" {
		return startup.get(), errors.New("dossier de données inconnu : rien n'a été modifié")
	}
	startup.mu.Lock()
	if startup.running || app.databaseOpen() || startup.status.Phase != PhaseStartupError {
		startup.mu.Unlock()
		return startup.get(), errors.New("la base n'est pas en échec de démarrage (ou une opération est en cours) : rien n'a été modifié")
	}
	startup.running = true
	startup.status = StartupStatus{Phase: PhaseStartupRescue, Percent: 5, Message: "Vérification du snapshot…"}
	startup.mu.Unlock()
	defer func() {
		startup.mu.Lock()
		startup.running = false
		startup.mu.Unlock()
	}()
	ctx := app.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	startup.recordRecovery("« Mettre la base de côté et restaurer le dernier snapshot » confirmé (" + name + ").")
	if err := app.runRescue(ctx, name); err != nil {
		log.Println("sauvetage de la base:", err)
		startup.recordRecovery("Sauvetage de la base échoué : " + err.Error())
		startup.set(func(status *StartupStatus) {
			status.Phase, status.Error, status.Code = PhaseStartupError, usererr.Message(err), telemetry.CodeOf(err)
			status.Message = "La base de données n'a pas pu être restaurée."
		})
		return startup.get(), err
	}
	startup.set(func(status *StartupStatus) {
		status.Phase, status.Percent, status.Message, status.Error, status.Code = PhaseStartupReady, 100, "Prêt.", "", ""
	})
	return startup.get(), nil
}

func setAsideLabel(aside string) string {
	if aside == "" {
		return "déjà mise de côté lors d'un essai précédent"
	}
	return "mise de côté dans " + aside
}

func rescueStep(percent int, message string) {
	startup.set(func(status *StartupStatus) {
		status.Phase, status.Percent, status.Message = PhaseStartupRescue, percent, message
	})
}

func (app *App) runRescue(ctx context.Context, name string) error {
	dir := snapshotDir(app.dbAppDir)
	list, err := store.ListSnapshots(dir)
	if err != nil {
		return fmt.Errorf("lecture des snapshots : %w ; rien n'a été modifié", err)
	}
	latest := store.LatestVerifiedSnapshot(list)
	if latest == nil || latest.Name != name {
		return errors.New("ce snapshot n'est plus le dernier snapshot vérifié : rien n'a été modifié, rechargez l'écran")
	}
	snapshot, path, err := store.VerifySnapshot(ctx, dir, name)
	if err != nil {
		return fmt.Errorf("%w ; rien n'a été modifié", err)
	}
	// In a sync group (identity and plan read from the data folder) the
	// snapshot is this poste's own state in that group: it is restored with
	// its cursor and the sync catches up from the group. A snapshot without
	// the cursor of the current room (taken before joining, or in another
	// group) would have the group's whole chain replayed over it: refused
	// before anything is set aside.
	group := app.restoreGroup()
	if group != nil {
		rooms, err := store.BackupRelayRooms(path)
		if err != nil {
			return fmt.Errorf("%w ; rien n'a été modifié", err)
		}
		if !slices.Contains(rooms, group.Room) {
			return fmt.Errorf("sauvetage refusé : le snapshot %s n'a pas été pris dans le groupe de synchronisation actuel de ce poste "+
				"(« %s ») ; le restaurer laisserait le groupe rejouer toutes ses données par-dessus. Rien n'a été modifié, contactez le support",
				name, groupName(group))
		}
	}
	place := app.currentPlace
	if place.Root == "" {
		place = postgresPlace(ctx, app.dbAppDir, app.dbOverride)
	}
	if place.InPlace {
		return errors.New("la base est partagée avec une ancienne installation pour tout l'ordinateur : elle ne peut pas être mise de côté d'ici ; rien n'a été modifié, contactez le support")
	}
	rescueStep(20, "Arrêt de la base de données…")
	cfg := clusterConfig(place)
	cfg.Progress = nil // the rescue reports its own steps
	// Room for the restored data: the compressed snapshot expands about 5×.
	aside, err := pgserver.SetAside(ctx, cfg, time.Now().Format("2006-01-02-150405"), uint64(snapshot.Size)*5)
	if err != nil {
		return err
	}
	keep := func(err error) error {
		if aside == "" { // an earlier rescue already moved the base aside
			return fmt.Errorf("%w. Les bases mises de côté restent dans %s", err, place.Root)
		}
		return fmt.Errorf("%w. La base d'origine est conservée intacte dans %s", err, aside)
	}
	if rescueAfterSetAside != nil {
		if err := rescueAfterSetAside(aside); err != nil {
			return keep(err)
		}
	}
	rescueStep(40, "Création d'une nouvelle base…")
	server, err := pgserver.Ensure(ctx, cfg)
	if err != nil {
		return keep(fmt.Errorf("nouvelle base : %w", err))
	}
	database, err := store.Open(server.DSN(pgserver.Database))
	if err != nil {
		return keep(fmt.Errorf("ouverture de la nouvelle base : %w", err))
	}
	app.attachConfigFiles(database)
	rescueStep(60, "Restauration du snapshot…")
	restore := database.RestoreSnapshotDetached
	if group != nil {
		restore = database.RestoreSnapshot // keeps this poste's cursor: the sync catches up
	}
	if err := restore(ctx, path); err != nil {
		_ = database.Close()
		return keep(err)
	}
	rescueStep(85, "Vérification des données restaurées…")
	employees, periods, err := database.SnapshotCounts(ctx)
	if err == nil && (employees != snapshot.Employees || periods != snapshot.Periods) {
		err = fmt.Errorf("données restaurées incomplètes (%d salarié(s) et %d mois au lieu de %d et %d)", employees, periods, snapshot.Employees, snapshot.Periods)
	}
	if err != nil {
		_ = database.Close()
		return keep(fmt.Errorf("vérification de la restauration : %w", err))
	}
	if files, err := store.BackupConfigFiles(path); err == nil {
		if err := app.restoreConfigFiles(files); err != nil {
			log.Println("sauvetage: fichiers de configuration:", err)
		}
	}
	startup.recordRecovery(fmt.Sprintf("Snapshot %s restauré dans une nouvelle base (%d salarié(s), %d mois) ; base précédente : %s.", snapshot.Name, employees, periods, setAsideLabel(aside)))
	markUpdateHealthy()
	app.pgServer = server
	if app.pgWatchdog != nil {
		app.pgWatchdog.Stop()
	}
	app.pgWatchdog = server.Watch(ctx, watchConfig(database))
	app.dbMu.Lock()
	app.store, app.startupErr = database, nil
	app.dbMu.Unlock()
	if !selfcheckMode {
		app.afterDatabaseOpened(ctx)
	}
	return nil
}
