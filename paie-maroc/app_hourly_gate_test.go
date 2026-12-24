package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func groupPostes(versions map[string]int, members ...store.RelayPoste) store.RelayPostes {
	postes := store.RelayPostes{Room: "room-1", Members: members, Versions: map[string]store.RelayPosteVersion{}}
	for kid, sv := range versions {
		postes.Versions[kid] = store.RelayPosteVersion{SV: sv}
	}
	return postes
}

// The gate: no group allows; an unread list, a silent poste or an older
// version blocks; self and revoked postes do not count.
func TestHourlyPayGate(t *testing.T) {
	t.Parallel()
	self := store.RelayPoste{Kid: "k-self", Label: "Siège", Status: relaysync.StatusActive}
	newer := store.RelayPoste{Kid: "k-new", Label: "Agadir", Status: relaysync.StatusActive}
	old := store.RelayPoste{Kid: "k-old", Label: "Marrakech", Status: relaysync.StatusActive}
	silent := store.RelayPoste{Kid: "k-silent", Label: "Rabat", Status: relaysync.StatusPending}
	revoked := store.RelayPoste{Kid: "k-gone", Label: "Fès", Status: relaysync.StatusRevoked}

	if gate := hourlyPayGate("", "k-self", store.RelayPostes{}); gate.Blocked {
		t.Fatalf("no group blocked: %+v", gate)
	}
	if gate := hourlyPayGate("room-1", "k-self", store.RelayPostes{}); !gate.Blocked || !gate.Unread {
		t.Fatalf("unread member list allowed: %+v", gate)
	}
	other := groupPostes(nil, self)
	other.Room = "room-0"
	if gate := hourlyPayGate("room-1", "k-self", other); !gate.Blocked || !gate.Unread {
		t.Fatalf("another room's list used: %+v", gate)
	}
	if gate := hourlyPayGate("room-1", "k-self", groupPostes(nil, self)); gate.Blocked {
		t.Fatalf("alone in the group blocked: %+v", gate)
	}
	allNew := groupPostes(map[string]int{"k-new": 2}, self, newer, revoked)
	if gate := hourlyPayGate("room-1", "k-self", allNew); gate.Blocked {
		t.Fatalf("every poste up to date, still blocked: %+v", gate)
	}
	mixed := groupPostes(map[string]int{"k-new": 2, "k-old": 1}, self, newer, old, silent, revoked)
	gate := hourlyPayGate("room-1", "k-self", mixed)
	if !gate.Blocked || strings.Join(gate.Postes, ",") != "Marrakech,Rabat" {
		t.Fatalf("mixed group: %+v, want Marrakech and Rabat", gate)
	}
}

// A blocked group refuses a new hourly employee (create, fiche, month),
// keeps one already hourly, and a CSV import refuses hourly rows.
func TestHourlyPayRefusedWhileBlocked(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	blocked := HourlyPayStatus{Blocked: true, Postes: []string{"Marrakech"}}
	employee := payroll.Employee{ID: "EMP-0001", FirstName: "Sara", LastName: "Amrani", DaysWorked: 26,
		HourlyPaid: true, HourlyRateCentimes: 2_000, SiteID: "SITE-01"}
	err := app.refuseNewHourlyPayWith(ctx, employee, blocked)
	if err == nil || !strings.Contains(err.Error(), "Marrakech") {
		t.Fatalf("new hourly employee accepted while blocked: %v", err)
	}
	if err := app.refuseNewHourlyPayWith(ctx, employee, HourlyPayStatus{}); err != nil {
		t.Fatalf("refused while open: %v", err)
	}
	// Saved while open (no group in the test app): then kept while blocked.
	if _, err := app.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
	employee.HourlyRateCentimes = 2_100
	if err := app.refuseNewHourlyPayWith(ctx, employee, blocked); err != nil {
		t.Fatalf("already-hourly employee refused: %v", err)
	}
	monthly := payroll.Employee{ID: "EMP-0002", FirstName: "Omar", LastName: "Haddad", DaysWorked: 26, GrossCentimes: 500_000, SiteID: "SITE-01"}
	if _, err := app.SaveEmployee(monthly); err != nil {
		t.Fatal(err)
	}
	monthly.HourlyPaid, monthly.HourlyRateCentimes = true, 2_000
	if err := app.refuseNewHourlyPayWith(ctx, monthly, blocked); err == nil {
		t.Fatal("switching a monthly employee to hourly accepted while blocked")
	}
	csv := "matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad;taux_horaire_mad\n" +
		"EMP-0010;Lina;Benjelloun;AB123456;;;26;0;0;20,00\n" +
		"EMP-0011;Yassine;Mansouri;BK654321;;;26;0;5000;\n"
	stats, err := app.store.ImportCSV(store.WithHourlyRefusal(ctx, errHourlyPayBlocked(blocked.Postes).Error()), strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	if stats.Imported != 1 || stats.Rejected != 1 || len(stats.Errors) != 1 || !strings.Contains(stats.Errors[0], "Marrakech") {
		t.Fatalf("import = %+v, want the hourly row refused and the other imported", stats)
	}
}

// The relay only accepts test., verify. and keys. signal kinds, from every
// active member whatever its role (room.rs post_signal: no role check), so a
// read-only (lecteur) poste announces its version with the same hello.
func TestPosteHelloKindAcceptedByRelay(t *testing.T) {
	if !relaysync.ValidSignalKind(posteHelloKind) {
		t.Fatalf("%q would be refused by the relay", posteHelloKind)
	}
}

// A lecteur's hello is recorded like any other and lifts the block; a hello
// from a poste missing from the list reports it unlisted (list reread).
func TestLecteurHelloLiftsHourlyBlock(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	ctx := context.Background()
	lecteur := store.RelayPoste{Kid: "kid-lecteur", Label: "Agadir (lecteur)", Status: relaysync.StatusActive}
	if err := app.store.SaveRelayPostes(ctx, groupPostes(map[string]int{}, lecteur)); err != nil {
		t.Fatal(err)
	}
	postes, _ := app.store.RelayPostes(ctx)
	if gate := hourlyPayGate("room-1", "kid-self", postes); !gate.Blocked {
		t.Fatalf("silent lecteur not blocking: %+v", gate)
	}
	known, listed := app.recordPosteHello(ctx, "room-1", "kid-lecteur", posteHello{SV: hourlyPaySchemaVersion, App: "0.5.33"})
	if known || !listed {
		t.Fatalf("first hello: known=%v listed=%v", known, listed)
	}
	postes, _ = app.store.RelayPostes(ctx)
	if gate := hourlyPayGate("room-1", "kid-self", postes); gate.Blocked {
		t.Fatalf("updated lecteur still blocking: %+v", gate)
	}
	if known, _ := app.recordPosteHello(ctx, "room-1", "kid-lecteur", posteHello{SV: hourlyPaySchemaVersion}); !known {
		t.Fatal("second hello not known (would be answered again)")
	}
	if _, listed := app.recordPosteHello(ctx, "room-1", "kid-new", posteHello{SV: hourlyPaySchemaVersion}); listed {
		t.Fatal("unknown poste reported listed: no member reread")
	}
}

// Relay reads of the member list: one in flight, one per posteMembersEvent,
// none once the sync stopped (and the one in flight is cancelled).
func TestMembersReadThrottled(t *testing.T) {
	roomCtx := posteGateRoom("room-throttle")
	t.Cleanup(func() { posteGateRoom("") })
	posteGate.mu.Lock()
	posteGate.reading, posteGate.lastRead = false, time.Time{}
	posteGate.mu.Unlock()
	now := time.Now()
	if !beginMembersRead(roomCtx, now) {
		t.Fatal("first read refused")
	}
	if beginMembersRead(roomCtx, now.Add(2*posteMembersEvent)) {
		t.Fatal("second read while one is in flight")
	}
	endMembersRead()
	if beginMembersRead(roomCtx, now.Add(posteMembersEvent/2)) {
		t.Fatal("read within the minimum interval")
	}
	if !beginMembersRead(roomCtx, now.Add(posteMembersEvent)) {
		t.Fatal("read after the interval refused")
	}
	endMembersRead()
	if posteGateRoom("room-throttle") != roomCtx {
		t.Fatal("same room got a new context")
	}
	posteGateRoom("")
	if roomCtx.Err() == nil {
		t.Fatal("sync stopped but the read context is alive")
	}
	if beginMembersRead(roomCtx, now.Add(10*posteMembersEvent)) {
		t.Fatal("read after the sync stopped")
	}
}

// A lost hello: the postes whose version is unknown are asked again, one
// request in flight and none within the interval; each poste answers a given
// requester at most once per 10 min.
func TestHelloRequestThrottled(t *testing.T) {
	if !relaysync.ValidSignalKind(posteHelloReqKind) {
		t.Fatalf("%q would be refused by the relay", posteHelloReqKind)
	}
	posteGate.mu.Lock()
	posteGate.requesting, posteGate.requestAt, posteGate.answered = false, time.Time{}, nil
	posteGate.mu.Unlock()
	now := time.Now()
	if !beginHelloRequest(now, posteHelloReqEvery) {
		t.Fatal("first request refused")
	}
	if beginHelloRequest(now.Add(time.Hour), posteMembersEvent) {
		t.Fatal("second request while one is in flight")
	}
	endHelloRequest()
	if beginHelloRequest(now.Add(5*time.Minute), posteHelloReqEvery) {
		t.Fatal("periodic request within 10 min")
	}
	if !beginHelloRequest(now.Add(5*time.Minute), posteMembersEvent) {
		t.Fatal("fiche-opened request refused after a minute")
	}
	endHelloRequest()
	if !mayAnswerHelloRequest("kid-a", now) || mayAnswerHelloRequest("kid-a", now.Add(9*time.Minute)) {
		t.Fatal("a poste answered twice within 10 min")
	}
	if !mayAnswerHelloRequest("kid-b", now.Add(time.Minute)) {
		t.Fatal("another poste's request not answered")
	}
	if !mayAnswerHelloRequest("kid-a", now.Add(posteHelloReqEvery)) {
		t.Fatal("not answered again after 10 min")
	}
}

// Only postes that never announced a version call for a hello request; an
// announced old version blocks without one (it needs an update, not a hello).
func TestHourlyBlockersSilent(t *testing.T) {
	postes := groupPostes(map[string]int{"kid-old": 1},
		store.RelayPoste{Kid: "kid-old", Label: "Fès", Status: relaysync.StatusActive},
		store.RelayPoste{Kid: "kid-silent", Label: "Tanger", Status: relaysync.StatusActive})
	gate := hourlyPayBlockers(postes, "kid-self")
	if !gate.Blocked || gate.silent != 1 || len(gate.Postes) != 2 {
		t.Fatalf("gate = %+v (silent %d)", gate, gate.silent)
	}
	postes.Versions["kid-silent"] = store.RelayPosteVersion{SV: hourlyPaySchemaVersion}
	if gate := hourlyPayBlockers(postes, "kid-self"); gate.silent != 0 || !gate.Blocked {
		t.Fatalf("gate = %+v (silent %d)", gate, gate.silent)
	}
}

// A month save adding the « ½ journée » is refused while blocked; a month
// row already holding it is kept; open: allowed.
func TestHalfDayRefusedWhileBlocked(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	employee := payroll.Employee{ID: "EMP-0001", FirstName: "Sara", LastName: "Amrani", DaysWorked: 26,
		BaseSalaryCentimes: 400_000, SiteID: "SITE-01"}
	if _, err := app.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	blocked := HourlyPayStatus{Blocked: true, Postes: []string{"Fès"}}
	employee.DaysWorked, employee.HalfDay = 20, true
	if err := app.refuseNewHalfDayWith(ctx, "2026-09", employee, blocked); err == nil || !strings.Contains(err.Error(), "Fès") {
		t.Fatalf("new half day accepted while blocked: %v", err)
	}
	if err := app.refuseNewHalfDayWith(ctx, "2026-09", employee, HourlyPayStatus{}); err != nil {
		t.Fatalf("refused while open: %v", err)
	}
	if _, err := app.SavePeriodEmployee("2026-09", employee); err != nil {
		t.Fatal(err)
	}
	if err := app.refuseNewHalfDayWith(ctx, "2026-09", employee, blocked); err != nil {
		t.Fatalf("kept half day refused: %v", err)
	}
	if msg := errHalfDayBlocked([]string{"Fès"}).Error(); !strings.Contains(msg, "P/ABS") || !strings.Contains(msg, "conservées") {
		t.Fatalf("message = %q", msg)
	}
}
