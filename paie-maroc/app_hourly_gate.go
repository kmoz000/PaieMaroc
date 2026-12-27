package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Hourly pay (« payé à l'heure ») is a version-2 field of the sync data
// model: a poste of an older version drops it and computes another pay. So
// in a sync group it is only allowed once every other poste announced a
// model that holds it, with the verify.poste_hello signal each poste sends
// when its sync starts and every 6 hours (the relay accepts the test.,
// verify. and keys. signal kinds from every active member, read-only ones
// included). 0.5.x postes send none: a poste that never announced counts as
// old.
//
// Relay cost: the member list is read from the engine's memory (filled by
// the sync's own refreshes, no request). A relay request is made only on an
// event: a hello from a poste not in the list, a device change of the group,
// or the fiche opened while the gate blocks; one at a time, cancelled when
// the sync stops, and at most one per posteMembersEvent.

// posteHelloKind is the signal announcing a poste's data-model version
// (the relay only accepts test., verify. and keys. kinds).
const posteHelloKind = "verify.poste_hello"

// posteHelloReqKind asks the postes whose version is unknown here for their
// hello again (a hello lost after the relay accepted it).
const posteHelloReqKind = "verify.poste_hello_req"

// hourlyPaySchemaVersion is the relaysync model version that added hourly pay.
const hourlyPaySchemaVersion = 2

// dailyPaySchemaVersion is the model version that added daily pay and the
// prime d'ancienneté choice (fiche and company setting): the same gate, at
// version 4 (HourlyPayStatus.DailyBlocked).
const dailyPaySchemaVersion = 4

const (
	posteHelloEvery = 6 * time.Hour
	// posteGateTick: local check (hello due, engine's member list), no request.
	posteGateTick = 2 * time.Minute
	// posteMembersEvent bounds event-triggered reads (a fiche opened again
	// and again, a burst of hellos): one per minute at most.
	posteMembersEvent = time.Minute
	posteMembersWait  = 30 * time.Second
	// posteHelloReqEvery: a hello request at most every 10 min while blocked
	// (one per posteMembersEvent when a fiche opens); each poste answers a
	// given poste's requests at most once per 10 min.
	posteHelloReqEvery = 10 * time.Minute
)

// posteHello is the payload of verify.poste_hello.
type posteHello struct {
	SV  int    `json:"sv"`
	App string `json:"app,omitempty"`
	// Reply: an answer to a hello (never answered again).
	Reply bool `json:"reply,omitempty"`
}

// HourlyPayStatus tells whether hourly pay may be set here, and which postes
// of the sync group must be updated first.
type HourlyPayStatus struct {
	Blocked bool     `json:"blocked"`
	Postes  []string `json:"postes"`
	// Unread: blocked because the group's member list was not read yet.
	Unread bool `json:"unread,omitempty"`
	// silent: blocking postes that never announced a version here.
	silent int
	// DailyBlocked: daily pay, and turning the prime d'ancienneté off (fiche
	// or company), wait for these postes (model v4; a superset of Postes).
	DailyBlocked bool     `json:"dailyBlocked,omitempty"`
	DailyPostes  []string `json:"dailyPostes,omitempty"`
}

var posteGate struct {
	mu        sync.Mutex
	started   bool
	helloRoom string
	helloAt   time.Time
	// The relay read in flight (one at a time) and its room's lifetime:
	// cancelled when the sync stops or changes room.
	room       string
	roomCtx    context.Context
	roomCancel context.CancelFunc
	reading    bool
	lastRead   time.Time
	knownLocal string // fingerprint of the last engine list recorded
	// Hello requests sent (single-flight, throttled) and answered (per poste).
	requesting bool
	requestAt  time.Time
	answered   map[string]time.Time
}

// errHourlyPayBlocked is the French refusal (the UI shows its own line).
func errHourlyPayBlocked(postes []string) error {
	return errors.New("hourlyRateCentimes: paiement à l'heure indisponible tant que ces postes du groupe ne sont pas mis à jour : " +
		strings.Join(postes, ", ") + ".")
}

// startPosteGate runs the local gate loop (hello when due, the engine's
// member list); it makes no relay request of its own besides the hello.
func (app *App) startPosteGate(ctx context.Context) {
	posteGate.mu.Lock()
	if posteGate.started {
		posteGate.mu.Unlock()
		return
	}
	posteGate.started = true
	posteGate.mu.Unlock()
	go func() {
		ticker := time.NewTicker(posteGateTick)
		defer ticker.Stop()
		for {
			app.posteGateRound(ctx)
			select {
			case <-ctx.Done():
				posteGateRoom("")
				return
			case <-ticker.C:
			}
		}
	}()
}

// posteGateRoom tracks the active room: a change (or "" when the sync
// stopped) cancels the relay read in flight. It returns the room's context.
func posteGateRoom(room string) context.Context {
	posteGate.mu.Lock()
	defer posteGate.mu.Unlock()
	if posteGate.room == room && posteGate.roomCtx != nil {
		return posteGate.roomCtx
	}
	if posteGate.roomCancel != nil {
		posteGate.roomCancel()
	}
	posteGate.room, posteGate.roomCtx, posteGate.roomCancel = room, nil, nil
	posteGate.knownLocal = ""
	if room == "" {
		return nil
	}
	posteGate.roomCtx, posteGate.roomCancel = context.WithCancel(context.Background())
	return posteGate.roomCtx
}

// activeRoom is the room this poste syncs in as an active member ("" none).
func (app *App) activeRoom() (*relaysync.Engine, relaysync.Status) {
	engine := app.relayEngine()
	if engine == nil {
		return nil, relaysync.Status{}
	}
	status := engine.Snapshot()
	if status.Room == "" || status.Membership != relaysync.StatusActive {
		return nil, relaysync.Status{}
	}
	return engine, status
}

// posteGateRound: hello at the sync's start (per room) and every 6 hours,
// and the engine's own member list recorded when it changed.
func (app *App) posteGateRound(ctx context.Context) {
	engine, status := app.activeRoom()
	if engine == nil || app.store == nil {
		posteGateRoom("")
		return
	}
	posteGateRoom(status.Room)
	posteGate.mu.Lock()
	due := posteGate.helloRoom != status.Room || time.Since(posteGate.helloAt) > posteHelloEvery
	posteGate.mu.Unlock()
	if due {
		sendPosteHello(ctx, engine, status.Room)
	}
	if members, ok := engine.KnownMembers(); ok {
		fingerprint := membersFingerprint(members)
		posteGate.mu.Lock()
		changed := fingerprint != posteGate.knownLocal
		posteGate.knownLocal = fingerprint
		posteGate.mu.Unlock()
		if changed {
			app.recordGroupMembers(ctx, status.Room, members)
		}
	}
	app.requestHellos(ctx, posteHelloReqEvery)
}

// sendPosteHello announces this poste's version to the whole group.
func sendPosteHello(ctx context.Context, engine *relaysync.Engine, room string) {
	if err := engine.SendSignal(ctx, relaysync.SignalToAll, posteHelloKind, posteHello{SV: relaysync.SchemaVersion, App: version}); err == nil {
		posteGate.mu.Lock()
		posteGate.helloRoom, posteGate.helloAt = room, time.Now()
		posteGate.mu.Unlock()
	}
}

// onRelaySession: every live session (first connection or reconnection)
// starts with a hello, so a poste back online is known again at once.
func (app *App) onRelaySession() {
	engine, status := app.activeRoom()
	if engine == nil {
		return
	}
	roomCtx := posteGateRoom(status.Room)
	if roomCtx == nil {
		return
	}
	ctx, cancel := context.WithTimeout(roomCtx, posteMembersWait)
	defer cancel()
	sendPosteHello(ctx, engine, status.Room)
}

// gateNeedsHellos: the hourly gate waits for postes that never announced a
// version, or the model-v4 gate (daily pay, prime d'ancienneté, « Aucun »)
// waits for postes last heard on an older version (a missed update hello
// would otherwise keep it locked until the next periodic hello).
func gateNeedsHellos(gate HourlyPayStatus) bool {
	return (gate.Blocked && gate.silent > 0) || gate.DailyBlocked
}

// requestHellos asks the group again for the hellos of the postes whose
// version is unknown here, while they block hourly pay: one request in
// flight, none within minGap of the last one.
func (app *App) requestHellos(ctx context.Context, minGap time.Duration) {
	engine, status := app.activeRoom()
	if engine == nil || app.store == nil {
		return
	}
	if !helloNeeded(app.hourlyPayStatus(ctx), app.punchDeleteBlockers(ctx)) {
		return
	}
	if !beginHelloRequest(time.Now(), minGap) {
		return
	}
	roomCtx := posteGateRoom(status.Room)
	if roomCtx == nil {
		endHelloRequest()
		return
	}
	go func() {
		defer endHelloRequest()
		sendCtx, cancel := context.WithTimeout(roomCtx, posteMembersWait)
		defer cancel()
		if err := engine.SendSignal(sendCtx, relaysync.SignalToAll, posteHelloReqKind, posteHello{SV: relaysync.SchemaVersion, App: version}); err != nil {
			log.Printf("relais: demande de version des postes non envoyée: %v", err)
		}
	}()
}

// beginHelloRequest claims the single hello request (false while one is in
// flight or within minGap of the last).
func beginHelloRequest(now time.Time, minGap time.Duration) bool {
	posteGate.mu.Lock()
	defer posteGate.mu.Unlock()
	if posteGate.requesting || now.Sub(posteGate.requestAt) < minGap {
		return false
	}
	posteGate.requesting, posteGate.requestAt = true, now
	return true
}

func endHelloRequest() {
	posteGate.mu.Lock()
	posteGate.requesting = false
	posteGate.mu.Unlock()
}

// mayAnswerHelloRequest: a poste's hello requests are answered at most once
// per posteHelloReqEvery (older entries are dropped as it goes).
func mayAnswerHelloRequest(kid string, now time.Time) bool {
	posteGate.mu.Lock()
	defer posteGate.mu.Unlock()
	if posteGate.answered == nil {
		posteGate.answered = map[string]time.Time{}
	}
	for other, at := range posteGate.answered {
		if now.Sub(at) >= posteHelloReqEvery {
			delete(posteGate.answered, other)
		}
	}
	if _, recent := posteGate.answered[kid]; recent {
		return false
	}
	posteGate.answered[kid] = now
	return true
}

// onPosteHelloReq answers a hello request with this poste's hello, to the
// requester only and at most once per 10 min to each.
func (app *App) onPosteHelloReq(ctx context.Context, signal relaysync.ReceivedSignal) {
	if signal.From == "" {
		return
	}
	engine, _ := app.activeRoom()
	if engine == nil || !mayAnswerHelloRequest(signal.From, time.Now()) {
		return
	}
	_ = engine.SendSignal(ctx, signal.From, posteHelloKind, posteHello{SV: relaysync.SchemaVersion, App: version, Reply: true})
}

func membersFingerprint(members []relaysync.Member) string {
	var builder strings.Builder
	for _, member := range members {
		builder.WriteString(member.Kid + "\x00" + member.Label + "\x00" + member.Status + "\x01")
	}
	return builder.String()
}

// readMembersOnEvent reads the member list from the relay after an event
// (unknown poste, device change, fiche opened while blocked): one read at a
// time, at most one per posteMembersEvent, cancelled when the sync stops.
func (app *App) readMembersOnEvent(reason string) {
	engine, status := app.activeRoom()
	if engine == nil || app.store == nil {
		return
	}
	roomCtx := posteGateRoom(status.Room)
	if !beginMembersRead(roomCtx, time.Now()) {
		return
	}
	go func() {
		defer endMembersRead()
		ctx, cancel := context.WithTimeout(roomCtx, posteMembersWait)
		defer cancel()
		members, err := engine.Members(ctx)
		if err != nil {
			log.Printf("relais: liste des postes non relue (%s): %v", reason, err)
			return
		}
		app.recordGroupMembers(ctx, status.Room, members)
	}()
}

// beginMembersRead claims the single relay read: false while one is in
// flight, within posteMembersEvent of the last one, or with no active room.
func beginMembersRead(roomCtx context.Context, now time.Time) bool {
	posteGate.mu.Lock()
	defer posteGate.mu.Unlock()
	if roomCtx == nil || roomCtx.Err() != nil || posteGate.reading || now.Sub(posteGate.lastRead) < posteMembersEvent {
		return false
	}
	posteGate.reading, posteGate.lastRead = true, now
	return true
}

func endMembersRead() {
	posteGate.mu.Lock()
	posteGate.reading = false
	posteGate.mu.Unlock()
}

var postesMu sync.Mutex

// recordGroupMembers keeps the member list.
func (app *App) recordGroupMembers(ctx context.Context, room string, members []relaysync.Member) {
	postesMu.Lock()
	defer postesMu.Unlock()
	postes, err := app.store.RelayPostes(ctx)
	if err != nil {
		return
	}
	if postes.Room != room {
		postes = store.RelayPostes{Room: room, Versions: map[string]store.RelayPosteVersion{}}
	}
	postes.Members = postes.Members[:0]
	for _, member := range members {
		postes.Members = append(postes.Members, store.RelayPoste{Kid: member.Kid, Label: member.Label, Status: member.Status})
	}
	postes.MembersAt = time.Now().Unix()
	if err := app.store.SaveRelayPostes(ctx, postes); err != nil {
		log.Printf("relais: postes du groupe non enregistrés: %v", err)
	}
}

// onPosteHello records the version a poste announced, answers a poste this
// one did not know yet (so a new member learns the others at once) and
// rereads the member list when the poste is not in it.
func (app *App) onPosteHello(ctx context.Context, signal relaysync.ReceivedSignal) {
	var hello posteHello
	if app.store == nil || signal.From == "" || json.Unmarshal(signal.Payload, &hello) != nil {
		return
	}
	engine, status := app.activeRoom()
	if engine == nil {
		return
	}
	known, listed := app.recordPosteHello(ctx, status.Room, signal.From, hello)
	if !known && !hello.Reply {
		_ = engine.SendSignal(ctx, signal.From, posteHelloKind, posteHello{SV: relaysync.SchemaVersion, App: version, Reply: true})
	}
	if !listed {
		app.readMembersOnEvent("poste inconnu")
	}
}

// recordPosteHello stores a poste's version; known: it had announced one
// before, listed: it is in the member list kept here.
func (app *App) recordPosteHello(ctx context.Context, room, kid string, hello posteHello) (known, listed bool) {
	postesMu.Lock()
	defer postesMu.Unlock()
	postes, err := app.store.RelayPostes(ctx)
	if err != nil {
		return true, true
	}
	if postes.Room != room {
		postes = store.RelayPostes{Room: room, Versions: map[string]store.RelayPosteVersion{}}
	}
	_, known = postes.Versions[kid]
	for _, member := range postes.Members {
		listed = listed || member.Kid == kid
	}
	postes.Versions[kid] = store.RelayPosteVersion{SV: hello.SV, App: hello.App, SeenAt: time.Now().Unix()}
	if err := app.store.SaveRelayPostes(ctx, postes); err != nil {
		log.Printf("relais: version du poste %s non enregistrée: %v", kid, err)
	}
	return known, listed
}

// hourlyPayStatus: blocked when this poste is in a sync group and another
// active (or pending) poste did not announce a model holding hourly pay.
// The member list unknown yet blocks too (« postes du groupe »).
func (app *App) hourlyPayStatus(ctx context.Context) HourlyPayStatus {
	engine := app.relayEngine()
	if engine == nil || app.store == nil {
		return HourlyPayStatus{Postes: []string{}}
	}
	status := engine.Snapshot()
	postes, err := app.store.RelayPostes(ctx)
	if err != nil {
		postes = store.RelayPostes{}
	}
	return hourlyPayGate(status.Room, status.Kid, postes)
}

// hourlyPayGate: no room, no gate; a member list not read yet for this room
// blocks (« postes du groupe »); otherwise the postes without the version.
// DailyBlocked/DailyPostes: the same at version 4 (daily pay, seniority off).
func hourlyPayGate(room, self string, postes store.RelayPostes) HourlyPayStatus {
	if room == "" {
		return HourlyPayStatus{Postes: []string{}}
	}
	if postes.Room != room || len(postes.Members) == 0 {
		unread := []string{"postes du groupe (liste non encore lue)"}
		return HourlyPayStatus{Blocked: true, Unread: true, Postes: unread, DailyBlocked: true, DailyPostes: unread}
	}
	gate := hourlyPayBlockers(postes, self)
	daily := posteBlockers(postes, self, dailyPaySchemaVersion)
	gate.DailyBlocked, gate.DailyPostes = daily.Blocked, daily.Postes
	return gate
}

// hourlyPayBlockers lists the postes (other than self) without a version
// holding hourly pay.
func hourlyPayBlockers(postes store.RelayPostes, self string) HourlyPayStatus {
	return posteBlockers(postes, self, hourlyPaySchemaVersion)
}

// posteBlockers lists the postes (other than self) that announced no model
// of version minSV or later.
func posteBlockers(postes store.RelayPostes, self string, minSV int) HourlyPayStatus {
	out := HourlyPayStatus{Postes: []string{}}
	for _, member := range postes.Members {
		if member.Kid == self || member.Status == relaysync.StatusRevoked {
			continue
		}
		announced, ok := postes.Versions[member.Kid]
		if ok && announced.SV >= minSV {
			continue
		}
		if !ok {
			out.silent++
		}
		label := strings.TrimSpace(member.Label)
		if label == "" {
			label = member.Kid
		}
		out.Postes = append(out.Postes, label)
	}
	sort.Strings(out.Postes)
	out.Blocked = len(out.Postes) > 0
	return out
}

// HourlyPayStatus tells the fiche whether « Payé à l'heure » may be chosen.
// fromFiche: a fiche was just opened; while blocked, the member list is
// reread from the relay (a revoked or updated poste lifts the block).
func (app *App) HourlyPayStatus(fromFiche bool) (HourlyPayStatus, error) {
	if _, err := app.currentUser(); err != nil {
		return HourlyPayStatus{}, err
	}
	status := app.hourlyPayStatus(app.ctx)
	if fromFiche && (status.Blocked || status.DailyBlocked) {
		app.readMembersOnEvent("fiche ouverte")
		app.requestHellos(app.ctx, posteMembersEvent)
	}
	return status, nil
}

// refuseNewHourlyPay refuses a save that makes an employee hourly while the
// group holds postes that cannot (an employee already hourly is kept).
// It also holds the model-v4 choices (daily pay, prime d'ancienneté off on
// the fiche: refuseNewDailyChoicesWith).
func (app *App) refuseNewHourlyPay(ctx context.Context, employee payroll.Employee) error {
	if !employee.HourlyPaid && !employee.DailyPaid && payroll.NormalizeSeniorityMode(employee.SeniorityMode) == "" &&
		!isRestDayNone(employee.RestDay) {
		return nil
	}
	return app.refuseNewHourlyPayWith(ctx, employee, app.hourlyPayStatus(ctx))
}

func (app *App) refuseNewHourlyPayWith(ctx context.Context, employee payroll.Employee, gate HourlyPayStatus) error {
	if err := app.refuseNewDailyChoicesWith(ctx, employee, gate); err != nil {
		return err
	}
	if !employee.HourlyPaid || !gate.Blocked {
		return nil
	}
	if id := strings.TrimSpace(employee.ID); id != "" {
		if stored, err := app.store.GetEmployee(ctx, id); err == nil && stored.HourlyPaid {
			return nil // already hourly (an older poste joined later): kept
		}
	}
	return errHourlyPayBlocked(gate.Postes)
}

// importGateContext carries the CSV import gates (one gate read): hourly
// rows refused while hourly pay is blocked, daily rows while the model-v4
// gate is (which also keeps new fiches on Sunday instead of « Aucun »).
func (app *App) importGateContext(ctx context.Context) context.Context {
	ctx = importGateContextWith(ctx, app.hourlyPayStatus(ctx))
	// A branch poste imports only for the sites it manages.
	// (also while sync is off: the rows are relayed when it is back on).
	if engine := app.relayEngine(); engine != nil {
		if status := engine.Status(ctx); status.Role != "" && status.Sites != "*" && strings.TrimSpace(status.Sites) != "" {
			ctx = store.WithImportSites(ctx, strings.Split(status.Sites, ","))
		}
	}
	return ctx
}

func importGateContextWith(ctx context.Context, gate HourlyPayStatus) context.Context {
	hourly, daily := "", ""
	if gate.Blocked {
		hourly = errHourlyPayBlocked(gate.Postes).Error()
	}
	if gate.DailyBlocked {
		daily = errDailyPayBlocked(gate.DailyPostes).Error()
	}
	return store.WithDailyRefusal(store.WithHourlyRefusal(ctx, hourly), daily)
}

// hourlyPayNotice warns, while hourly pay is blocked, about the employees
// already paid by the hour: they keep their pay here, but an older poste of
// the group drops the hourly fields and computes another pay.
func (app *App) hourlyPayNotice(sites []string) (store.DataNotice, bool) {
	gate := app.hourlyPayStatus(app.ctx)
	if !gate.Blocked {
		return store.DataNotice{}, false
	}
	ids, err := app.store.HourlyEmployees(app.ctx, sites)
	if err != nil || len(ids) == 0 {
		return store.DataNotice{}, false
	}
	return store.DataNotice{ID: "hourly-pay-postes", Scope: "company", EntityID: "hourly-pay", Label: "Paiement à l'heure",
		Severity: store.NoticeTodo, Fields: []store.DataNoticeField{{Field: "hourlyPaid", Label: hourlyNoticeLabel(len(ids)),
			Message: hourlyKeptMessage(gate.Postes) + " (" + strings.Join(ids, ", ") + ")", Severity: store.NoticeTodo}}}, true
}

func hourlyNoticeLabel(count int) string {
	if count == 1 {
		return "1 salarié payé à l'heure"
	}
	return strconv.Itoa(count) + " salariés payés à l'heure"
}

// hourlyKeptMessage is the warning on an hourly fiche while blocked.
func hourlyKeptMessage(postes []string) string {
	return "Payé à l'heure conservé, mais ces postes du groupe ne connaissent pas ce mode et calculent une autre paie : " +
		strings.Join(postes, ", ") + ". Mettez-les à jour."
}

// Half days (P/ABS, P/CGE, P/CGS, P/MAL and the month's « ½ journée ») are
// version-2 data too: the same group gate (hourlyPayStatus, version 2 for
// every other poste) holds them; no group: allowed.

// errHalfDayBlocked is the French refusal of a new half day.
func errHalfDayBlocked(postes []string) error {
	return errors.New("demi-journées (P/ABS, P/CGE, P/CGS, P/MAL) indisponibles tant que ces postes du groupe ne sont pas mis à jour : " +
		strings.Join(postes, ", ") + ". Les demi-journées déjà saisies sont conservées.")
}

// halfDayRefusal is the navette save's refusal of new half-day cells ("" none).
func (app *App) halfDayRefusal(ctx context.Context) string {
	if gate := app.hourlyPayStatus(ctx); gate.Blocked {
		return errHalfDayBlocked(gate.Postes).Error()
	}
	return ""
}

// halfDayGateContext: the save context, carrying the refusal only when the
// entries hold a half-day code (the grid's frequent saves skip the read).
func (app *App) halfDayGateContext(entries []store.NavetteEntry) context.Context {
	for _, entry := range entries {
		if code, ok := store.NormalizeNavetteCode(entry.Code); ok && store.IsHalfDayNavetteCode(code) {
			return store.WithHalfDayRefusal(app.ctx, app.halfDayRefusal(app.ctx))
		}
	}
	return app.ctx
}

// refuseNewHalfDay refuses a month save adding the « ½ journée » while
// blocked (a month row already holding it is kept).
func (app *App) refuseNewHalfDay(ctx context.Context, period string, employee payroll.Employee) error {
	if !employee.HalfDay {
		return nil
	}
	return app.refuseNewHalfDayWith(ctx, period, employee, app.hourlyPayStatus(ctx))
}

func (app *App) refuseNewHalfDayWith(ctx context.Context, period string, employee payroll.Employee, gate HourlyPayStatus) error {
	if !employee.HalfDay || !gate.Blocked {
		return nil
	}
	if stored, err := app.store.GetPeriodEmployee(ctx, period, strings.TrimSpace(employee.ID)); err == nil && stored.HalfDay {
		return nil
	}
	return errHalfDayBlocked(gate.Postes)
}

// halfDayNotice warns, while blocked, about the half-day cells kept in open
// months: an older poste of the group reads them as unknown codes.
func (app *App) halfDayNotice(sites []string) (store.DataNotice, bool) {
	gate := app.hourlyPayStatus(app.ctx)
	if !gate.Blocked {
		return store.DataNotice{}, false
	}
	ids, err := app.store.HalfDayEmployees(app.ctx, sites)
	if err != nil || len(ids) == 0 {
		return store.DataNotice{}, false
	}
	label := fmt.Sprintf("%d salariés avec des demi-journées", len(ids))
	if len(ids) == 1 {
		label = "1 salarié avec des demi-journées"
	}
	return store.DataNotice{ID: "half-day-postes", Scope: "company", EntityID: "half-days", Label: "Demi-journées",
		Severity: store.NoticeTodo, Fields: []store.DataNoticeField{{Field: "navette", Label: label,
			Message: "Demi-journées conservées, mais ces postes du groupe ne les connaissent pas : " + strings.Join(gate.Postes, ", ") +
				". Mettez-les à jour. (" + strings.Join(ids, ", ") + ")", Severity: store.NoticeTodo}}}, true
}
