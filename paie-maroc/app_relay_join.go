package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/atomicfile"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Joining a sync group with a database that already holds data
// (internal/store/group_join.go). The poste chooses before it joins:
//   - JoinMigrate « Migrer mes données vers le groupe »: its data becomes its
//     own site(s) in the group and is published through the change log;
//   - JoinReplace « Repartir des données du groupe »: its data is replaced by
//     the group's.
//
// Sequence (no restart: the engine started by RelayJoin runs it):
//  1. RelayJoin: verified safety snapshot (refused if it fails), join
//     (pending), the plan saved next to the identity (relay/join-plan.json).
//     The plan cannot be saved: the identity is removed, nothing joined.
//  2. Admitted, before the first event is applied (JoinHook.BeforeApply): a
//     second verified snapshot of the data as it is now (edits made while
//     pending included) — for a migration, a private copy is kept as the
//     parked data — then the synchronised tables are emptied (one transaction).
//  3. The group's chain is applied (normal catch-up, rate-limited by the engine).
//  4. At the head (JoinHook.AfterCatchUp): a migration merges the parked data
//     back with remapped site ids (one transaction; ids the group already has
//     are reported, never overwritten), then publishes it.
// Every step is persisted: a crash or a restart resumes at the same step.
// Window only (never MCP), admin only, one join at a time.

const (
	JoinMigrate = "migrate"
	JoinReplace = "replace"

	joinWaiting  = "waiting"  // joined, waiting for admission
	joinClearing = "clearing" // parked snapshot taken, tables being emptied
	joinCleared  = "cleared"  // emptied, the group's chain is applied
	joinMerged   = "merged"   // parked data merged back, publishing
	joinDone     = "done"

	relayDataReloadEvent = "relay:data-reload"
)

// relayJoinRunning keeps RelayJoin single-flight.
var relayJoinRunning atomic.Bool

// relayUIEmit sends a Wails event to the window (nil before the window exists
// and in tests).
var relayUIEmit atomic.Pointer[func(name string, data any)]

// enableRelayEvents sends relay events to the window (Wails context).
func enableRelayEvents(ctx context.Context) {
	emit := func(name string, data any) { wruntime.EventsEmit(ctx, name, data) }
	relayUIEmit.Store(&emit)
}

func emitRelayUI(name string, data any) {
	if emit := relayUIEmit.Load(); emit != nil {
		(*emit)(name, data)
	}
}

// relayJoinPlan is persisted in relay/join-plan.json.
type relayJoinPlan struct {
	Mode           string                 `json:"mode"`
	Room           string                 `json:"room"`
	TargetSiteID   string                 `json:"targetSiteId"`
	TargetSiteName string                 `json:"targetSiteName"`
	PrimarySite    string                 `json:"primarySite"`
	SafetySnapshot string                 `json:"safetySnapshot"`
	ParkedSnapshot string                 `json:"parkedSnapshot"`
	Phase          string                 `json:"phase"`
	Report         *store.JoinMergeReport `json:"report,omitempty"`
	Cleared        *store.JoinClearResult `json:"cleared,omitempty"`
	Unpublished    int                    `json:"unpublished"`
	Error          string                 `json:"error"`
	StartedAt      string                 `json:"startedAt"`
	UpdatedAt      string                 `json:"updatedAt"`
}

// RelayJoinView is the join progress shown in the Synchronisation tab.
type RelayJoinView struct {
	Mode           string                 `json:"mode"`
	Phase          string                 `json:"phase"`
	SafetySnapshot string                 `json:"safetySnapshot"`
	ParkedSnapshot string                 `json:"parkedSnapshot"`
	Report         *store.JoinMergeReport `json:"report"`
	Cleared        *store.JoinClearResult `json:"cleared"`
	Unpublished    int                    `json:"unpublished"`
	Error          string                 `json:"error"`
}

// relayJoinState is the plan in memory (guarded by mu).
type relayJoinState struct {
	mu        sync.Mutex
	plan      *relayJoinPlan
	activated bool // user directory and installation code published once admitted
}

func joinPlanPath(dataDir string) string { return filepath.Join(dataDir, "relay", "join-plan.json") }
func joinParkedPath(dataDir string) string {
	return filepath.Join(dataDir, "relay", "join-parked"+store.BackupExtension)
}

func (app *App) joinState() *relayJoinState {
	if app.relay == nil {
		return &relayJoinState{}
	}
	app.relay.mu.Lock()
	defer app.relay.mu.Unlock()
	if app.relay.join == nil {
		app.relay.join = &relayJoinState{}
	}
	return app.relay.join
}

// loadJoinPlan reads the persisted plan (start-up).
func (app *App) loadJoinPlan() {
	raw, err := os.ReadFile(joinPlanPath(app.relay.dataDir))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("relais: plan d'adhésion illisible: %v", err)
		}
		return
	}
	var plan relayJoinPlan
	if err := json.Unmarshal(raw, &plan); err != nil {
		// Unclear: keep the sync from applying anything until someone looks.
		log.Printf("ADHÉSION: plan d'adhésion illisible (%v) : synchronisation bloquée", err)
		plan = relayJoinPlan{Phase: "invalid", Error: "plan d'adhésion illisible"}
	}
	state := app.joinState()
	state.mu.Lock()
	state.plan = &plan
	state.mu.Unlock()
}

// saveJoinPlan writes the plan atomically (temporary file, then rename).
func (app *App) saveJoinPlan(plan *relayJoinPlan) error {
	plan.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	raw, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		return err
	}
	path := joinPlanPath(app.relay.dataDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp := path + ".tmp"
	file, err := os.OpenFile(temp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(raw); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := atomicfile.Replace(temp, path); err != nil {
		return err
	}
	emitRelayUI("relay:join", app.joinView(plan))
	return nil
}

// joinMidway: the local data lives only in the parked copy and the snapshots.
func joinMidway(phase string) bool {
	return phase == joinClearing || phase == joinCleared || phase == joinMerged
}

// dropJoinPlan forgets the plan (group left, or a join that never happened).
// A join stopped midway keeps its files under dated names and its snapshot
// named in the Synchronisation tab until the next start.
func (app *App) dropJoinPlan() {
	state := app.joinState()
	state.mu.Lock()
	defer state.mu.Unlock()
	plan := state.plan
	state.plan, state.activated = nil, false
	planPath, parkedPath := joinPlanPath(app.relay.dataDir), joinParkedPath(app.relay.dataDir)
	if plan != nil && joinMidway(plan.Phase) {
		stamp := time.Now().Format("20060102-150405")
		_ = os.Rename(planPath, strings.TrimSuffix(planPath, ".json")+"-interrompu-"+stamp+".json")
		if _, err := os.Stat(parkedPath); err == nil {
			_ = os.Rename(parkedPath, strings.TrimSuffix(parkedPath, store.BackupExtension)+"-interrompu-"+stamp+store.BackupExtension)
		}
		log.Printf("ADHÉSION INTERROMPUE en phase %s : données d'avant dans le snapshot %s (copie gardée dans %s)",
			plan.Phase, plan.ParkedSnapshot, filepath.Dir(parkedPath))
		kept := *plan
		kept.Phase = "abandoned"
		kept.Error = fmt.Sprintf("Adhésion interrompue : les données d'avant sont dans le snapshot %s (Paramètres › Sauvegardes).", plan.ParkedSnapshot)
		state.plan = &kept // shown until the next start
		return
	}
	for _, path := range []string{planPath, parkedPath} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("relais: %v", err)
		}
	}
}

// joinWriteGate refuses relayed local writes while a join prepares or merges
// the base (they would land beside the parked data or under old site ids).
// It waits for a running preparation (same lock) instead of racing it.
func (app *App) joinWriteGate() error {
	if app.relay == nil {
		return nil
	}
	state := app.joinState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.plan != nil && joinMidway(state.plan.Phase) {
		return errors.New("adhésion au groupe en cours : les modifications reprennent dès que les données du groupe sont reçues")
	}
	return nil
}

func (app *App) joinView(plan *relayJoinPlan) *RelayJoinView {
	if plan == nil {
		return nil
	}
	return &RelayJoinView{Mode: plan.Mode, Phase: plan.Phase, SafetySnapshot: plan.SafetySnapshot,
		ParkedSnapshot: plan.ParkedSnapshot, Report: plan.Report, Cleared: plan.Cleared, Unpublished: plan.Unpublished, Error: plan.Error}
}

func (app *App) currentJoinView() *RelayJoinView {
	if app.relay == nil {
		return nil
	}
	state := app.joinState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.plan == nil {
		return nil
	}
	copied := *state.plan
	return app.joinView(&copied)
}

// ---------------------------------------------------------------- preview

// RelayJoinPreview is what the join dialog shows before the user chooses.
type RelayJoinPreview struct {
	// The inventory's fields, listed (not embedded): the Wails binding
	// generator does not handle the nested types of an embedded struct.
	Employees      int64                 `json:"employees"`
	Periods        int64                 `json:"periods"`
	PayrollEntries int64                 `json:"payrollEntries"`
	Navette        int64                 `json:"navette"`
	Leaves         int64                 `json:"leaves"`
	Punches        int64                 `json:"punches"`
	Talents        int64                 `json:"talents"`
	Sites          []store.JoinSiteCount `json:"sites"`
	HasData        bool                  `json:"hasData"`
	// Kind of the invitation: clone, branch (protocol 2) or "" (protocol 1).
	Kind      string `json:"kind"`
	RelayHost string `json:"relayHost"`
	// NeedsChoice: the poste holds data, « migrer » or « repartir » is required.
	NeedsChoice bool `json:"needsChoice"`
}

// RelayJoinPreview reads an invitation and counts this poste's data (nothing
// is sent to the relay). Window only, administrators only.
func (app *App) RelayJoinPreview(token string) (RelayJoinPreview, error) {
	if app.principal != nil {
		return RelayJoinPreview{}, errors.New("adhésion réservée à la fenêtre de l'application")
	}
	if _, err := app.requireAdmin(); err != nil {
		return RelayJoinPreview{}, err
	}
	if err := app.requireRelayReady(); err != nil {
		return RelayJoinPreview{}, err
	}
	parsed, err := relaysync.ParseJoinToken(token)
	if err != nil {
		return RelayJoinPreview{}, err
	}
	inventory, err := app.store.GroupJoinInventory(app.ctx)
	if err != nil {
		return RelayJoinPreview{}, err
	}
	return RelayJoinPreview{Employees: inventory.Employees, Periods: inventory.Periods,
		PayrollEntries: inventory.PayrollEntries, Navette: inventory.Navette, Leaves: inventory.Leaves,
		Punches: inventory.Punches, Talents: inventory.Talents, Sites: inventory.Sites, HasData: inventory.HasData, Kind: parsed.Kind, RelayHost: relaysync.RelayHost(parsed.RelayURL),
		NeedsChoice: inventory.HasData}, nil
}

// ---------------------------------------------------------------- join

// relayJoin is RelayJoin (app_relay.go): see the sequence at the top.
func (app *App) relayJoin(input RelayJoinInput) (RelayStatusView, error) {
	mode := strings.TrimSpace(input.Mode)
	if mode != "" && app.principal != nil {
		return RelayStatusView{}, errors.New("adhésion avec données locales réservée à la fenêtre de l'application")
	}
	if _, err := app.requireAdmin(); err != nil {
		return RelayStatusView{}, err
	}
	if err := app.requireRelayReady(); err != nil {
		return RelayStatusView{}, err
	}
	if !relayJoinRunning.CompareAndSwap(false, true) {
		return RelayStatusView{}, errors.New("une adhésion à un groupe est déjà en cours")
	}
	defer relayJoinRunning.Store(false)
	if err := app.refuseIfConfigured(); err != nil {
		return RelayStatusView{}, err
	}
	var room, relayURL string
	var join func(ctx context.Context, label string) (*relaysync.Engine, error)
	if device := input.device; device != nil {
		room, relayURL = device.Invite.Room, device.RelayURL
		join = func(ctx context.Context, label string) (*relaysync.Engine, error) {
			return relaysync.JoinGroupByDevice(ctx, app.relayOptions(), device.Identity, device.ID, device.Invite, label)
		}
	} else {
		token, err := relaysync.ParseJoinToken(input.Token)
		if err != nil {
			return RelayStatusView{}, err
		}
		room, relayURL = token.Room, token.RelayURL
		join = func(ctx context.Context, label string) (*relaysync.Engine, error) {
			return relaysync.JoinGroup(ctx, app.relayOptions(), input.Token, label)
		}
	}
	if _, err := checkRelayURL(relayURL); err != nil {
		return RelayStatusView{}, err
	}
	label, err := checkRelayLabel(input.InstanceLabel, "Site")
	if err != nil {
		return RelayStatusView{}, err
	}
	inventory, err := app.store.GroupJoinInventory(app.ctx)
	if err != nil {
		return RelayStatusView{}, err
	}
	var plan *relayJoinPlan
	if inventory.HasData {
		if mode != JoinMigrate && mode != JoinReplace {
			return RelayStatusView{}, errors.New("ce poste contient déjà des données : choisissez « Migrer mes données vers le groupe » ou « Repartir des données du groupe »")
		}
		targetID, err := store.NormalizeJoinSiteID(input.TargetSiteID)
		if err != nil {
			return RelayStatusView{}, err
		}
		targetName := strings.TrimSpace(input.TargetSiteName)
		if len([]rune(targetName)) > 80 || strings.ContainsAny(targetName, "\x00\r\n\t") {
			return RelayStatusView{}, errors.New("nom de site invalide (80 caractères au plus)")
		}
		primary := ""
		var most int64 = -1
		for _, site := range inventory.Sites {
			if site.Employees > most {
				primary, most = site.ID, site.Employees
			}
		}
		runtime := snapshotState.Load()
		if runtime == nil {
			return RelayStatusView{}, errors.New("adhésion refusée : les snapshots ne sont pas disponibles, rien ne pourrait être récupéré")
		}
		snapshot, err := takeVerifiedSnapshot(app.ctx, runtime, "avant-adhesion", "Avant adhésion à un groupe")
		if err != nil {
			return RelayStatusView{}, fmt.Errorf("adhésion annulée, rien n'a été modifié : le snapshot de sécurité a échoué (%w)", err)
		}
		plan = &relayJoinPlan{Mode: mode, Room: room, TargetSiteID: targetID, TargetSiteName: targetName, PrimarySite: primary,
			SafetySnapshot: snapshot.Name, Phase: joinWaiting, StartedAt: time.Now().UTC().Format(time.RFC3339)}
	}
	state := app.joinState()
	if plan != nil {
		// The plan is on disk before the identity: an identity without its
		// plan would apply the chain over the local data. A plan without
		// identity (crash in between) is dropped at the next start.
		if err := app.saveJoinPlan(plan); err != nil {
			return RelayStatusView{}, fmt.Errorf("adhésion annulée, rien n'a été modifié : %w", err)
		}
	}
	ctx, cancel := context.WithTimeout(app.ctx, 30*time.Second)
	defer cancel()
	engine, err := join(ctx, label)
	if err != nil {
		if plan != nil {
			_ = os.Remove(joinPlanPath(app.relay.dataDir))
		}
		return RelayStatusView{}, err
	}
	if plan != nil {
		log.Printf("ADHÉSION au groupe %s demandée (%s) ; snapshot de sécurité %s ; %d salarié(s) locaux",
			room, plan.Mode, plan.SafetySnapshot, inventory.Employees)
	}
	state.mu.Lock()
	state.plan, state.activated = plan, false
	state.mu.Unlock()
	app.relay.mu.Lock()
	app.relay.engine = engine
	app.relay.mu.Unlock()
	engine.Start(app.relay.ctx)
	return app.relayStatus(), nil
}

// takeVerifiedSnapshot writes a snapshot and reads it back end to end.
func takeVerifiedSnapshot(ctx context.Context, runtime *snapshotRuntime, code, reason string) (store.Snapshot, error) {
	snapshot, err := runtime.manager.Take(ctx, store.SnapshotOperation, code, reason)
	if err != nil {
		return store.Snapshot{}, err
	}
	verified, _, err := runtime.manager.Verify(ctx, snapshot.Name)
	if err != nil {
		return store.Snapshot{}, err
	}
	return verified, nil
}

// ---------------------------------------------------------------- engine hook

// relayJoinHook is the engine's JoinHook (relaysync/joinhook.go).
type relayJoinHook struct{ app *App }

func (hook relayJoinHook) BeforeApply(ctx context.Context, status relaysync.Status) error {
	app := hook.app
	state := app.joinState()
	state.mu.Lock()
	defer state.mu.Unlock()
	plan := state.plan
	if plan == nil {
		return nil
	}
	if plan.Phase == "invalid" || plan.Room != status.Room {
		log.Printf("ADHÉSION: plan d'adhésion incohérent (salle %q, phase %q) : rien n'est appliqué", plan.Room, plan.Phase)
		return errors.New("plan d'adhésion incohérent : quittez le groupe puis rejoignez-le de nouveau")
	}
	if plan.Phase == joinWaiting {
		if status.LastSeq != 0 {
			log.Printf("ADHÉSION: curseur déjà à %d avant la préparation : rien n'est appliqué", status.LastSeq)
			return errors.New("des événements du groupe sont déjà appliqués : préparation refusée")
		}
		runtime := snapshotState.Load()
		if runtime == nil {
			return errors.New("snapshots indisponibles : préparation de la base refusée")
		}
		reason := "Avant remplacement par les données du groupe"
		if plan.Mode == JoinMigrate {
			reason = "Données locales avant migration vers le groupe"
		}
		snapshot, err := takeVerifiedSnapshot(ctx, runtime, "adhesion-groupe", reason)
		if err != nil {
			log.Printf("ADHÉSION: snapshot avant préparation en échec: %v (nouvel essai plus tard)", err)
			return fmt.Errorf("snapshot de sécurité en échec (%v) : rien n'a été modifié", err)
		}
		if plan.Mode == JoinMigrate {
			// A private copy: the snapshot folder rotates, the parked data must not.
			if err := copyFileSynced(filepath.Join(runtime.manager.Dir(), snapshot.Name), joinParkedPath(app.relay.dataDir)); err != nil {
				return fmt.Errorf("copie des données locales: %w", err)
			}
			if _, err := store.InspectBackup(ctx, joinParkedPath(app.relay.dataDir)); err != nil {
				return fmt.Errorf("copie des données locales illisible: %w", err)
			}
		}
		next := *plan
		next.ParkedSnapshot, next.Phase, next.Error = snapshot.Name, joinClearing, ""
		if err := app.saveJoinPlan(&next); err != nil {
			return err
		}
		*plan = next
	}
	if plan.Phase == joinClearing {
		log.Printf("ADHÉSION: vidage des tables synchronisées (%s) ; données conservées dans le snapshot %s", plan.Mode, plan.ParkedSnapshot)
		cleared, err := app.store.ClearForGroupJoin(ctx, status.Room, plan.Mode == JoinReplace)
		if err != nil {
			log.Printf("ADHÉSION: vidage en échec: %v", err)
			return err
		}
		if cleared.DroppedOutbox > 0 || len(cleared.PausedUsers) > 0 || len(cleared.RevokedKeys) > 0 {
			log.Printf("ADHÉSION: %d modification(s) en attente retirée(s) (dans le snapshot) ; comptes suspendus %v ; clés MCP révoquées %v",
				cleared.DroppedOutbox, cleared.PausedUsers, cleared.RevokedKeys)
		}
		next := *plan
		next.Phase, next.Cleared = joinCleared, &cleared
		if err := app.saveJoinPlan(&next); err != nil {
			return err
		}
		*plan = next
		emitRelayUI(relayDataReloadEvent, plan.Phase)
	}
	return nil
}

func (hook relayJoinHook) AfterCatchUp(ctx context.Context, status relaysync.Status) error {
	app := hook.app
	state := app.joinState()
	state.mu.Lock()
	defer state.mu.Unlock()
	if !state.activated {
		// Was only done at start-up: an admitted instance publishes its
		// accounts and installation code at once (no restart), and the window
		// reloads the group's sites and months (a join without local data too).
		state.activated = true
		go app.relayPublishUserDirectory()
		go app.relayPublishInstallationCode()
		emitRelayUI(relayDataReloadEvent, "admitted")
	}
	plan := state.plan
	if plan == nil || plan.Phase == joinDone {
		return nil
	}
	if plan.Phase == joinCleared {
		next := *plan
		if plan.Mode == JoinMigrate {
			report, err := app.store.MergeParkedJoinData(ctx, store.JoinMergeInput{
				Path: joinParkedPath(app.relay.dataDir), Room: status.Room, Claim: status.Sites,
				Primary: plan.PrimarySite, TargetID: plan.TargetSiteID, TargetName: plan.TargetSiteName,
			})
			if err != nil {
				log.Printf("ADHÉSION: migration en échec (rien n'est fusionné, nouvel essai plus tard): %v", err)
				next.Error = err.Error()
				_ = app.saveJoinPlan(&next)
				*plan = next
				return err
			}
			log.Printf("ADHÉSION: migration fusionnée : %d salarié(s), %d collision(s), sites %+v",
				len(report.Employees), len(report.Collisions), report.Sites)
			next.Report, next.Phase, next.Error = &report, joinMerged, ""
		} else {
			next.Phase, next.Error = joinDone, ""
			log.Printf("ADHÉSION: données du groupe appliquées (remplacement) ; données antérieures dans %s", plan.SafetySnapshot)
		}
		if err := app.saveJoinPlan(&next); err != nil {
			return err
		}
		*plan = next
		emitRelayUI(relayDataReloadEvent, plan.Phase)
	}
	if plan.Phase == joinMerged && plan.Report != nil {
		engine := app.relayEngine()
		if engine == nil {
			return errors.New("moteur de synchronisation absent")
		}
		unpublished, err := app.publishMigrated(ctx, engine, status, plan.Report)
		next := *plan
		if err != nil {
			log.Printf("ADHÉSION: publication des données migrées en échec (nouvel essai plus tard): %v", err)
			next.Error = err.Error()
			_ = app.saveJoinPlan(&next)
			*plan = next
			return err
		}
		next.Phase, next.Unpublished, next.Error = joinDone, unpublished, ""
		if err := app.saveJoinPlan(&next); err != nil {
			return err
		}
		*plan = next
		_ = os.Remove(joinParkedPath(app.relay.dataDir))
		log.Printf("ADHÉSION terminée : données migrées publiées (%d hors des sites de ce poste)", unpublished)
		emitRelayUI(relayDataReloadEvent, plan.Phase)
	}
	return nil
}

// publishMigrated queues the merged data (like relaySeed, limited to what was
// merged) and returns how many changes this poste's claim cannot publish.
func (app *App) publishMigrated(ctx context.Context, engine *relaysync.Engine, status relaysync.Status, report *store.JoinMergeReport) (int, error) {
	employees := map[string]bool{}
	for _, id := range report.Employees {
		employees[id] = true
	}
	talentIDs := map[string]bool{}
	for _, id := range report.Talents {
		talentIDs[id] = true
	}
	newPeriods := map[string]bool{}
	for _, period := range report.Periods {
		newPeriods[period] = true
	}
	var changes []relaysync.Change
	add := func(kind, site string, data any) error {
		change, err := relaysync.NewChange(kind, site, data)
		changes = append(changes, change)
		return err
	}
	seenSite := map[string]bool{}
	for _, remap := range report.Sites {
		if remap.Existing || seenSite[remap.To] {
			continue
		}
		seenSite[remap.To] = true
		site, err := app.store.SiteByID(ctx, remap.To)
		if err != nil {
			return 0, err
		}
		if err := add(relaysync.KindSiteSave, site.ID, siteData(site)); err != nil {
			return 0, err
		}
	}
	photos, err := app.store.EmployeePhotos(ctx)
	if err != nil {
		return 0, err
	}
	if err := app.store.WalkPayroll(ctx, func(result payroll.Result) error {
		employee := result.Employee
		if !employees[employee.ID] {
			return nil
		}
		data := any(employee)
		if photo, ok := photos[employee.ID]; ok {
			data = relaysync.EmployeeSaveData{Employee: employee, Photo: &photo}
		}
		return add(relaysync.KindEmployeeSave, employee.SiteID, data)
	}); err != nil {
		return 0, err
	}
	siteOfTalent := map[string]string{}
	for cursor := ""; ; {
		page, err := app.store.ListTalents(ctx, cursor, 200, store.TalentFilter{})
		if err != nil {
			return 0, err
		}
		for _, talent := range page.Items {
			if talentIDs[talent.ID] {
				siteOfTalent[talent.ID] = talent.SiteID
				if err := add(relaysync.KindTalentSave, relaySite(talent.SiteID), talent); err != nil {
					return 0, err
				}
			}
		}
		if page.NextCursor == "" || len(page.Items) == 0 {
			break
		}
		cursor = page.NextCursor
	}
	for cursor := ""; ; {
		page, err := app.store.ListTalentOnboarding(ctx, cursor, 200)
		if err != nil {
			return 0, err
		}
		for _, onboarding := range page.Items {
			if site, ok := siteOfTalent[onboarding.TalentID]; ok {
				if err := add(relaysync.KindTalentOnboardingSave, relaySite(site), onboarding); err != nil {
					return 0, err
				}
			}
		}
		if page.NextCursor == "" || len(page.Items) == 0 {
			break
		}
		cursor = page.NextCursor
	}
	marks, err := app.relayReminderMarkChanges()
	if err != nil {
		return 0, err
	}
	for _, change := range marks {
		var mark payroll.ReminderMark
		if json.Unmarshal(change.Data, &mark) == nil && employees[mark.EmployeeID] {
			changes = append(changes, change)
		}
	}
	periods, err := app.store.ListPeriods(ctx)
	if err != nil {
		return 0, err
	}
	var closedHere []string
	for _, period := range periods {
		if period.Status != store.PeriodDraft {
			// A closed month brought by this poste and new to the group is
			// published after the rest (compressed archive, all-sites postes).
			if period.Status == store.PeriodClosed && newPeriods[period.Period] {
				closedHere = append(closedHere, period.Period)
			}
			continue
		}
		if newPeriods[period.Period] {
			if err := add(relaysync.KindPeriodCreate, "*", store.CreatePeriodInput{Period: period.Period}); err != nil {
				return 0, err
			}
		}
		if err := app.store.WalkPeriodEmployees(ctx, period.Period, func(employee payroll.Employee) error {
			if !employees[employee.ID] {
				return nil
			}
			return add(relaysync.KindPeriodEmployeeSave, employee.SiteID, relaysync.PeriodEmployee{Period: period.Period, Employee: employee})
		}); err != nil {
			return 0, err
		}
		rows, err := app.store.ListNavette(ctx, "", period.Period)
		if err != nil {
			return 0, err
		}
		var entries []store.NavetteEntry
		for _, row := range rows {
			if !employees[row.EmployeeID] {
				continue
			}
			for day, code := range row.Days {
				entries = append(entries, store.NavetteEntry{SiteID: row.SiteID, Month: period.Period, EmployeeID: row.EmployeeID, Day: day, Code: code})
			}
		}
		navette, err := app.navetteChanges(period.Period, entries)
		if err != nil {
			return 0, err
		}
		changes = append(changes, navette...)
	}
	// Leaves and attendance punches of the employees brought by this poste.
	leavesAndPunches, err := app.relayLeaveAndPunchChanges(ctx, func(id string) bool { return employees[id] })
	if err != nil {
		return 0, err
	}
	changes = append(changes, leavesAndPunches...)
	unpublished := 0
	for _, change := range changes {
		if relaysync.CheckWrite(status.Role, status.Sites, change) != nil {
			unpublished++
		}
	}
	// relayEmitMany sends in batches of 200 changes, one event per site domain.
	if err := app.relayEmitMany(ctx, engine, changes); err != nil {
		return 0, err
	}
	if len(closedHere) > 0 {
		wanted := map[string]bool{}
		for _, period := range closedHere {
			wanted[period] = true
		}
		sent, err := app.relayEmitClosedMonths(ctx, engine, func(period string) bool { return wanted[period] })
		if err != nil {
			return 0, err
		}
		unpublished += len(closedHere) - len(sent) // a branch poste keeps them local
	}
	return unpublished, nil
}

// copyFileSynced copies a file and flushes it to disk (0600).
func copyFileSynced(from, to string) error {
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	temp := to + ".tmp"
	target, err := os.OpenFile(temp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(target, source); err != nil {
		target.Close()
		return err
	}
	if err := target.Sync(); err != nil {
		target.Close()
		return err
	}
	if err := target.Close(); err != nil {
		return err
	}
	return atomicfile.Replace(temp, to)
}
