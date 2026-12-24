package main

// Protocol v3 on the App side (relay/PROTOCOL.md V3.2–V3.3): device
// verification, scheduled rotation, and the « Mode test e2e » that lets a
// coordinator (the owner's Mac by default) run MCP read/write tools on this
// device through signals. Test mode lives in memory only: it is never synced,
// never written to identity.json (which the owner key backup uploads), and a
// restart turns it off.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
)

// relayTestModeDuration is how long « Mode test e2e » stays on.
const relayTestModeDuration = 60 * time.Minute

// e2eResultCap is the maximum size of a test.result's result (V3.3).
const e2eResultCap = 8 << 10

// relayE2E is the test-mode state and the coordinator's waiters.
type relayE2E struct {
	mu           sync.Mutex
	until        time.Time // zero: off
	coordinators []string
	adminID      int64 // the local administrator who turned it on (principal of the steps)
	adminName    string

	stepMu sync.Mutex // steps run one at a time

	waitMu  sync.Mutex
	waiters map[int64]chan relaysync.ReceivedSignal
	nextID  int64
}

// RelaySafetyView is the « Numéro de sécurité » of a member.
type RelaySafetyView struct {
	Kid      string `json:"kid"`
	Label    string `json:"label"`
	Number   string `json:"number"`
	Verified bool   `json:"verified"`
}

func (app *App) relayE2E() *relayE2E {
	if app.relay == nil {
		return &relayE2E{}
	}
	return &app.relay.e2e
}

// testMode returns the current test-mode state (off once expired).
func (state *relayE2E) testMode(now time.Time) (on bool, until time.Time, coordinators []string, adminID int64) {
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.until.IsZero() || !now.Before(state.until) {
		return false, time.Time{}, nil, 0
	}
	return true, state.until, append([]string(nil), state.coordinators...), state.adminID
}

// testModeAllows reports whether a test.* signal from kid is answered.
func (state *relayE2E) testModeAllows(kid string, now time.Time) (bool, int64) {
	on, _, coordinators, adminID := state.testMode(now)
	if !on {
		return false, 0
	}
	for _, coordinator := range coordinators {
		if coordinator == kid {
			return true, adminID
		}
	}
	return false, 0
}

// refuseMCPView keeps the trust settings out of MCP views (they are also
// excluded from MCP in mcpMethodScopes).
func (app *App) refuseMCPView() error {
	if app.principal != nil {
		return errors.New("réglage réservé à la fenêtre de l'application")
	}
	return nil
}

// RelaySafetyNumber returns the safety number between this instance and a
// member (12 groups of 5 digits) and whether it is marked verified here.
func (app *App) RelaySafetyNumber(kid string) (RelaySafetyView, error) {
	if _, err := app.requireAdmin(); err != nil {
		return RelaySafetyView{}, err
	}
	engine := app.relayEngine()
	if engine == nil {
		return RelaySafetyView{}, errors.New("aucun groupe de synchronisation")
	}
	info, err := engine.SafetyNumber(strings.TrimSpace(kid))
	if err != nil {
		return RelaySafetyView{}, err
	}
	return RelaySafetyView{Kid: info.Kid, Label: info.Label, Number: info.Number, Verified: info.Verified}, nil
}

// RelaySetVerified marks a member as verified (numbers compared in person
// or by phone) or removes the mark. Local to this instance.
func (app *App) RelaySetVerified(kid string, verified bool) error {
	if err := app.refuseMCPView(); err != nil {
		return err
	}
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	engine := app.relayEngine()
	if engine == nil {
		return errors.New("aucun groupe de synchronisation")
	}
	return engine.SetVerified(strings.TrimSpace(kid), verified)
}

// RelaySetRotation sets the owner's scheduled key rotation: 0 = off, else
// every 30 to 365 days.
func (app *App) RelaySetRotation(days int) (RelayStatusView, error) {
	if err := app.refuseMCPView(); err != nil {
		return RelayStatusView{}, err
	}
	if _, err := app.requireAdmin(); err != nil {
		return RelayStatusView{}, err
	}
	engine := app.relayEngine()
	if engine == nil {
		return RelayStatusView{}, errors.New("aucun groupe de synchronisation")
	}
	if err := engine.SetRotation(days); err != nil {
		return RelayStatusView{}, err
	}
	engine.Kick()
	return app.relayStatus(), nil
}

// RelaySetTestMode turns « Mode test e2e » on (for 60 minutes) or off. While
// on, the coordinators (member kids; default: the group owner) may run MCP
// read/write tools on this instance as the administrator turning it on.
func (app *App) RelaySetTestMode(on bool, coordinators []string) (RelayStatusView, error) {
	if err := app.refuseMCPView(); err != nil {
		return RelayStatusView{}, err
	}
	admin, err := app.requireAdmin()
	if err != nil {
		return RelayStatusView{}, err
	}
	engine := app.relayEngine()
	if engine == nil {
		return RelayStatusView{}, errors.New("aucun groupe de synchronisation")
	}
	state := app.relayE2E()
	if !on {
		state.mu.Lock()
		state.until, state.coordinators, state.adminID, state.adminName = time.Time{}, nil, 0, ""
		state.mu.Unlock()
		return app.relayStatus(), nil
	}
	self := engine.Status(app.ctx).Kid
	list := []string{}
	for _, kid := range coordinators {
		if kid = strings.TrimSpace(kid); kid != "" && !containsString(list, kid) {
			list = append(list, kid)
		}
	}
	if len(list) == 0 {
		list = []string{engine.OwnerKid()}
	}
	for _, kid := range list {
		if kid == self {
			return RelayStatusView{}, errors.New("cette instance ne peut pas se coordonner elle-même")
		}
		if _, ok := engine.MemberLabel(kid); !ok {
			return RelayStatusView{}, errors.New("coordinateur inconnu ou non vérifié dans le groupe")
		}
	}
	state.mu.Lock()
	state.until = time.Now().Add(relayTestModeDuration)
	state.coordinators, state.adminID, state.adminName = list, admin.ID, admin.Username
	state.mu.Unlock()
	return app.relayStatus(), nil
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// relaySignalHandlers are registered on every engine (relayOptions).
func (app *App) relaySignalHandlers() map[string]relaysync.SignalHandler {
	return map[string]relaysync.SignalHandler{
		"test.ping":       app.onTestPing,
		"test.step":       app.onTestStep,
		"test.pong":       app.deliverE2E,
		"test.result":     app.deliverE2E,
		posteHelloKind:    app.onPosteHello, // group versions (app_hourly_gate.go)
		posteHelloReqKind: app.onPosteHelloReq,
	}
}

type e2ePing struct {
	RunID string `json:"runId"`
}

type e2eStep struct {
	RunID string          `json:"runId"`
	Step  int             `json:"step"`
	Tool  string          `json:"tool"`
	Args  json.RawMessage `json:"args"`
}

// e2eResult is the test.result payload.
type e2eResult struct {
	RunID     string          `json:"runId"`
	Step      int             `json:"step"`
	OK        bool            `json:"ok"`
	Result    json.RawMessage `json:"result,omitempty"`
	Truncated bool            `json:"truncated,omitempty"`
	Error     string          `json:"error,omitempty"`
	MS        int64           `json:"ms"`
}

func (app *App) onTestPing(ctx context.Context, signal relaysync.ReceivedSignal) {
	if ok, _ := app.relayE2E().testModeAllows(signal.From, time.Now()); !ok {
		return
	}
	engine := app.relayEngine()
	if engine == nil {
		return
	}
	var ping e2ePing
	_ = json.Unmarshal(signal.Payload, &ping)
	status := engine.Status(ctx)
	pong := map[string]any{"runId": ping.RunID, "version": version, "kind": status.Kind, "sites": status.Sites, "testMode": true}
	if err := engine.SendSignal(ctx, signal.From, "test.pong", pong); err != nil {
		log.Printf("relais: test.pong non envoyé: %v", err)
	}
}

func (app *App) onTestStep(ctx context.Context, signal relaysync.ReceivedSignal) {
	result, ok := app.handleTestStep(ctx, signal)
	if !ok {
		return
	}
	engine := app.relayEngine()
	if engine == nil {
		return
	}
	if err := engine.SendSignal(ctx, signal.From, "test.result", result); err != nil {
		log.Printf("relais: test.result non envoyé: %v", err)
	}
}

// handleTestStep runs one test.step. ok = false: refused silently (test mode
// off or expired, or the sender is not a coordinator): nothing runs, nothing
// is audited, nothing is answered.
func (app *App) handleTestStep(ctx context.Context, signal relaysync.ReceivedSignal) (e2eResult, bool) {
	state := app.relayE2E()
	allowed, adminID := state.testModeAllows(signal.From, time.Now())
	if !allowed {
		return e2eResult{}, false
	}
	var step e2eStep
	if err := json.Unmarshal(signal.Payload, &step); err != nil {
		return e2eResult{RunID: step.RunID, Step: step.Step, Error: "test.step illisible"}, true
	}
	state.stepMu.Lock()
	defer state.stepMu.Unlock()
	// Still on (and the same coordinator) once it is this step's turn.
	if allowed, adminID = state.testModeAllows(signal.From, time.Now()); !allowed {
		return e2eResult{}, false
	}
	started := time.Now()
	value, err := app.runE2ETool(ctx, adminID, signal.FromLabel, step.Tool, step.Args)
	result := e2eResult{RunID: step.RunID, Step: step.Step, OK: err == nil, MS: time.Since(started).Milliseconds()}
	if err != nil {
		result.Error = err.Error()
		return result, true
	}
	result.Result, result.Truncated = capE2EResult(value)
	return result, true
}

// capE2EResult keeps a result within 8 KiB: beyond, the JSON text is cut
// and sent as a string (the payload stays valid JSON).
func capE2EResult(value []byte) (json.RawMessage, bool) {
	if len(value) <= e2eResultCap {
		return value, false
	}
	cut := value[:e2eResultCap]
	for len(cut) > 0 && cut[len(cut)-1]&0xC0 == 0x80 { // never split a UTF-8 sequence
		cut = cut[:len(cut)-1]
	}
	if len(cut) > 0 && cut[len(cut)-1] >= 0xC0 {
		cut = cut[:len(cut)-1]
	}
	encoded, _ := json.Marshal(string(cut))
	for len(encoded) > 2*e2eResultCap && len(cut) > 0 { // heavy escaping: stay well under the signal limit
		cut = cut[:len(cut)*3/4]
		encoded, _ = json.Marshal(string(cut))
	}
	return encoded, true
}

// ---------------------------------------------------------------- coordinator

func (app *App) deliverE2E(_ context.Context, signal relaysync.ReceivedSignal) {
	state := app.relayE2E()
	state.waitMu.Lock()
	defer state.waitMu.Unlock()
	for _, waiter := range state.waiters {
		select {
		case waiter <- signal:
		default:
		}
	}
}

// e2eSubscribe registers a waiter before a signal is sent.
func (app *App) e2eSubscribe() (<-chan relaysync.ReceivedSignal, func()) {
	state := app.relayE2E()
	state.waitMu.Lock()
	defer state.waitMu.Unlock()
	if state.waiters == nil {
		state.waiters = map[int64]chan relaysync.ReceivedSignal{}
	}
	state.nextID++
	id := state.nextID
	channel := make(chan relaysync.ReceivedSignal, 64)
	state.waiters[id] = channel
	return channel, func() {
		state.waitMu.Lock()
		delete(state.waiters, id)
		state.waitMu.Unlock()
	}
}

// E2EDevice is a member answering test.ping.
type E2EDevice struct {
	Kid      string `json:"kid"`
	Label    string `json:"label"`
	Version  string `json:"version"`
	Kind     string `json:"kind"`
	Sites    string `json:"sites"`
	TestMode bool   `json:"testMode"`
}

// e2eDevices pings the group and collects the answers for wait.
func (app *App) e2eDevices(ctx context.Context, wait time.Duration) ([]E2EDevice, error) {
	engine := app.relayEngine()
	if engine == nil {
		return nil, errors.New("aucun groupe de synchronisation")
	}
	signals, done := app.e2eSubscribe()
	defer done()
	runID := newRunID()
	if err := engine.SendSignal(ctx, relaysync.SignalToAll, "test.ping", e2ePing{RunID: runID}); err != nil {
		return nil, err
	}
	devices := []E2EDevice{}
	seen := map[string]bool{}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return devices, nil
		case <-timer.C:
			return devices, nil
		case signal := <-signals:
			var pong struct {
				RunID    string `json:"runId"`
				Version  string `json:"version"`
				Kind     string `json:"kind"`
				Sites    string `json:"sites"`
				TestMode bool   `json:"testMode"`
			}
			if signal.Kind != "test.pong" || json.Unmarshal(signal.Payload, &pong) != nil || pong.RunID != runID || seen[signal.From] {
				continue
			}
			seen[signal.From] = true
			devices = append(devices, E2EDevice{Kid: signal.From, Label: signal.FromLabel, Version: pong.Version, Kind: pong.Kind,
				Sites: pong.Sites, TestMode: pong.TestMode})
		}
	}
}

// e2eStepOn sends test.step to target and waits for its test.result.
func (app *App) e2eStepOn(ctx context.Context, target, tool string, args json.RawMessage, timeout time.Duration) (map[string]any, error) {
	engine := app.relayEngine()
	if engine == nil {
		return nil, errors.New("aucun groupe de synchronisation")
	}
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	signals, done := app.e2eSubscribe()
	defer done()
	step := e2eStep{RunID: newRunID(), Step: 1, Tool: tool, Args: args}
	if err := engine.SendSignal(ctx, target, "test.step", step); err != nil {
		return nil, err
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return nil, errors.New("aucune réponse de l'appareil (mode test e2e désactivé, expiré, ou appareil hors ligne)")
		case signal := <-signals:
			var result e2eResult
			if signal.Kind != "test.result" || signal.From != target || json.Unmarshal(signal.Payload, &result) != nil ||
				result.RunID != step.RunID || result.Step != step.Step {
				continue
			}
			out := map[string]any{"from": signal.From, "label": signal.FromLabel, "ok": result.OK, "ms": result.MS}
			if result.OK {
				out["result"] = result.Result
				if result.Truncated {
					out["truncated"] = true
				}
			} else {
				out["error"] = result.Error
			}
			return out, nil
		}
	}
}

func newRunID() string {
	raw := make([]byte, 12)
	_, _ = rand.Read(raw)
	return relaysync.B64(raw)
}
