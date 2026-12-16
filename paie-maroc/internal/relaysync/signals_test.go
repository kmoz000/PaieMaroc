package relaysync

import (
	"context"
	"encoding/json"
	"regexp"
	"sync"
	"testing"
	"time"
)

// signalSink collects the signals handled by one engine.
type signalSink struct {
	mu  sync.Mutex
	got []ReceivedSignal
}

func (sink *signalSink) handle(_ context.Context, signal ReceivedSignal) {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	sink.got = append(sink.got, signal)
}

func (sink *signalSink) list() []ReceivedSignal {
	sink.mu.Lock()
	defer sink.mu.Unlock()
	return append([]ReceivedSignal(nil), sink.got...)
}

func startNodes(t *testing.T, nodes ...*node) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	for _, n := range nodes {
		n.engine.Start(ctx)
		t.Cleanup(n.engine.Stop)
	}
	for _, n := range nodes {
		waitFor(t, func() bool { return n.engine.Status(ctx).Connected })
	}
}

func TestSignalsRoundTripTamperDedupeAndUnknownAuthor(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	clone := admittedKind(t, owner, InstallClone, RoleAdmin, "*")
	third := admittedKind(t, owner, InstallClone, RolePaie, "*")
	clone.sync(t) // knows the third member
	sink := &signalSink{}
	clone.engine.HandleSignal("test.ping", sink.handle)
	startNodes(t, owner, clone)
	ctx := context.Background()
	cloneKid := clone.engine.identity.Kid()

	// Addressed and broadcast signals arrive, verified and decrypted.
	if err := owner.engine.SendSignal(ctx, cloneKid, "test.ping", map[string]any{"n": 1}); err != nil {
		t.Fatal(err)
	}
	if err := owner.engine.SendSignal(ctx, SignalToAll, "test.ping", map[string]any{"n": 2}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(sink.list()) == 2 })
	// Delivery order between the addressed and the broadcast signal is not
	// guaranteed (async push/poll); find the addressed one (n:1) by content.
	var addressed *ReceivedSignal
	for i := range sink.list() {
		if signal := sink.list()[i]; string(signal.Payload) == `{"n":1}` {
			addressed = &signal
		}
	}
	if addressed == nil || addressed.From != owner.engine.identity.Kid() || addressed.FromLabel != "Siège" {
		t.Fatalf("signal addressé n:1 absent ou incorrect: %+v", sink.list())
	}

	// Pushed twice: handled once.
	relay.mu.Lock()
	relay.pushTwice = true
	relay.mu.Unlock()
	if err := owner.engine.SendSignal(ctx, cloneKid, "test.ping", map[string]any{"n": 3}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(sink.list()) == 3 })
	time.Sleep(300 * time.Millisecond)
	if n := len(sink.list()); n != 3 {
		t.Fatalf("doublon traité: %d signaux", n)
	}

	// Tampered ciphertext, an unknown author, and a member impersonated by
	// the relay are dropped.
	relay.mu.Lock()
	relay.pushTwice, relay.tamperSignals = false, true
	relay.mu.Unlock()
	_ = owner.engine.SendSignal(ctx, cloneKid, "test.ping", map[string]any{"n": 4})
	relay.mu.Lock()
	relay.tamperSignals, relay.forgeFrom = false, "0123456789abcdef0123456789abcdef"
	relay.mu.Unlock()
	_ = owner.engine.SendSignal(ctx, cloneKid, "test.ping", map[string]any{"n": 5})
	relay.mu.Lock()
	relay.forgeFrom = third.engine.identity.Kid()
	relay.mu.Unlock()
	_ = owner.engine.SendSignal(ctx, cloneKid, "test.ping", map[string]any{"n": 6})
	time.Sleep(500 * time.Millisecond)
	if n := len(sink.list()); n != 3 {
		t.Fatalf("signal invalide accepté: %+v", sink.list())
	}

	// Unknown kinds are refused before sending.
	if err := owner.engine.SendSignal(ctx, cloneKid, "chat.hello", map[string]any{}); err == nil {
		t.Fatal("type de signal invalide envoyé")
	}
}

func TestSignalsCatchUpAndFreshness(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	clone := admittedKind(t, owner, InstallClone, RoleAdmin, "*")
	sink := &signalSink{}
	clone.engine.HandleSignal("verify.hello", sink.handle)
	ctx := context.Background()
	if err := owner.engine.SendSignal(ctx, SignalToAll, "verify.hello", map[string]any{"ok": true}); err != nil {
		t.Fatal(err)
	}
	// Offline when sent: read on connection (GET /signals).
	startNodes(t, clone)
	waitFor(t, func() bool { return len(sink.list()) == 1 })

	// A replayed old signal, or one for another member, is dropped.
	owner.engine.mu.Lock()
	key := owner.engine.cfg.key(owner.engine.cfg.maxEpoch())
	owner.engine.mu.Unlock()
	old, err := SealSignal(owner.engine.identity, relay.room, SignalToAll, "verify.hello", time.Now().Add(-20*time.Minute).UnixMilli(), 1, key, []byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	old.From = owner.engine.identity.Kid()
	clone.engine.receiveSignal(ctx, old)
	other, _ := SealSignal(owner.engine.identity, relay.room, owner.engine.identity.Kid(), "verify.hello", time.Now().UnixMilli(), 1, key, []byte(`{}`))
	other.From = owner.engine.identity.Kid()
	clone.engine.receiveSignal(ctx, other)
	time.Sleep(200 * time.Millisecond)
	if n := len(sink.list()); n != 1 {
		t.Fatalf("signal périmé ou d'un autre destinataire accepté: %d", n)
	}
}

func TestSafetyNumberVectorAndSymmetry(t *testing.T) {
	a, b := "aa", "bb"
	hexText := SafetyNumber("room", a, b)
	if hexText != SafetyNumber("room", b, a) {
		t.Fatal("numéro de sécurité non symétrique")
	}
	if hexText != HexSHA256([]byte("PAIE-SAFETY-v1\nroom\naa\nbb")) {
		t.Fatalf("vecteur: %s", hexText)
	}
	formatted := FormatSafetyNumber(hexText)
	if !regexp.MustCompile(`^(\d{5} ){11}\d{5}$`).MatchString(formatted) {
		t.Fatalf("format: %q", formatted)
	}
	// Fixed vector: chunks of the hex text's bytes, big-endian, mod 100000.
	if got := FormatSafetyNumber("0000000000" + "1111111111" + "aaaaaaaaaa" + "ffffffffff" + "0123456789" + "abcdef0123" + "4567"); got != "94640 94640 04945 04945 99585 99585 51110 51110 03700 55225 08645 94675" {
		t.Fatalf("vecteur de format: %s", got)
	}

	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	clone := admittedKind(t, owner, InstallClone, RoleAdmin, "*")
	owner.sync(t)
	fromOwner, err := owner.engine.SafetyNumber(clone.engine.identity.Kid())
	if err != nil {
		t.Fatal(err)
	}
	fromClone, err := clone.engine.SafetyNumber(owner.engine.identity.Kid())
	if err != nil {
		t.Fatal(err)
	}
	if fromOwner.Number != fromClone.Number || fromOwner.Verified {
		t.Fatalf("numéros différents: %q / %q", fromOwner.Number, fromClone.Number)
	}
	if err := owner.engine.SetVerified(clone.engine.identity.Kid(), true); err != nil {
		t.Fatal(err)
	}
	if info, _ := owner.engine.SafetyNumber(clone.engine.identity.Kid()); !info.Verified {
		t.Fatal("marque de vérification absente")
	}
	if owner.config(t).Verified[clone.engine.identity.Kid()] == "" {
		t.Fatal("vérification non enregistrée dans identity.json")
	}
}

func TestKeyAlertNewDeviceAndLostVerification(t *testing.T) {
	relay := newFakeRelay(t)
	owner := newOwnerV2(t, relay)
	ctx := context.Background()
	old := admittedKind(t, owner, InstallClone, RolePaie, "*")
	if err := owner.engine.Revoke(ctx, old.engine.identity.Kid()); err != nil {
		t.Fatal(err)
	}
	fresh := admittedKind(t, owner, InstallClone, RolePaie, "*") // same label "Site 2"
	owner.sync(t)
	alerts := owner.engine.Status(ctx).KeyAlerts
	if len(alerts) != 1 || alerts[0].Kind != KeyAlertNewDevice || alerts[0].Kid != fresh.engine.identity.Kid() || alerts[0].OldKid != old.engine.identity.Kid() {
		t.Fatalf("alertes: %+v", alerts)
	}
	if err := owner.engine.SetVerified(fresh.engine.identity.Kid(), true); err != nil {
		t.Fatal(err)
	}
	if alerts := owner.engine.Status(ctx).KeyAlerts; len(alerts) != 0 {
		t.Fatalf("alerte après vérification: %+v", alerts)
	}
	// A verified member whose keys differ from the verified ones loses its mark.
	owner.engine.mu.Lock()
	owner.engine.cfg.Verified[fresh.engine.identity.Kid()] = "autre-empreinte"
	owner.engine.mu.Unlock()
	owner.sync(t)
	if owner.engine.Verified()[fresh.engine.identity.Kid()] {
		t.Fatal("marque conservée malgré des clés différentes")
	}
	alerts = owner.engine.Status(ctx).KeyAlerts
	found := false
	for _, alert := range alerts {
		found = found || alert.Kind == KeyAlertVerificationLost
	}
	if !found {
		t.Fatalf("alerte de vérification perdue absente: %+v", alerts)
	}
}

// fakeClock is shared by the nodes of a test.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (clock *fakeClock) Now() time.Time {
	clock.mu.Lock()
	defer clock.mu.Unlock()
	return clock.now
}

func (clock *fakeClock) advance(d time.Duration) {
	clock.mu.Lock()
	clock.now = clock.now.Add(d)
	clock.mu.Unlock()
}

func TestScheduledRotation(t *testing.T) {
	relay := newFakeRelay(t)
	clock := &fakeClock{now: time.Now()}
	options, state, rec, dir := nodeOptions(t)
	options.Now = clock.Now
	engine, err := CreateGroup(context.Background(), options, relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	owner := &node{engine, state, rec, dir}
	memberOptions, mstate, mrec, mdir := nodeOptions(t)
	memberOptions.Now = clock.Now
	sink := &signalSink{}
	memberOptions.SignalHandlers = map[string]SignalHandler{"keys.rotated": sink.handle}
	joined, err := JoinGroup(context.Background(), memberOptions, owner.inviteKind(t, InstallClone, RolePaie, "*"), "Site 2")
	if err != nil {
		t.Fatal(err)
	}
	member := &node{joined, mstate, mrec, mdir}
	_ = member.engine.SyncOnce(context.Background())
	owner.sync(t)
	member.sync(t)

	if err := owner.engine.SetRotation(10); err == nil {
		t.Fatal("10 jours acceptés")
	}
	if err := member.engine.SetRotation(30); err == nil {
		t.Fatal("rotation programmée par un non-propriétaire")
	}
	if err := owner.engine.SetRotation(30); err != nil {
		t.Fatal(err)
	}
	clock.advance(29 * 24 * time.Hour)
	owner.sync(t)
	if epoch := owner.engine.Status(context.Background()).Epoch; epoch != 1 {
		t.Fatalf("rotation avant l'échéance: époque %d", epoch)
	}
	clock.advance(2 * 24 * time.Hour)
	owner.sync(t)
	if epoch := owner.engine.Status(context.Background()).Epoch; epoch != 2 {
		t.Fatalf("pas de rotation à l'échéance: époque %d", epoch)
	}
	owner.sync(t)
	if epoch := owner.engine.Status(context.Background()).Epoch; epoch != 2 {
		t.Fatalf("rotation répétée: époque %d", epoch)
	}
	member.sync(t)
	member.engine.catchUpSignals(context.Background())
	waitFor(t, func() bool { return len(sink.list()) == 1 })
	var payload struct{ Epoch int64 }
	_ = json.Unmarshal(sink.list()[0].Payload, &payload)
	if payload.Epoch != 2 {
		t.Fatalf("annonce: %s", sink.list()[0].Payload)
	}
	if cfg := owner.config(t); cfg.RotateEveryDays != 30 || cfg.KeyEpoch != 2 {
		t.Fatalf("identity.json: %d %d", cfg.RotateEveryDays, cfg.KeyEpoch)
	}
}
