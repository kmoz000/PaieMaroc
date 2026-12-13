package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// LocalCrash is one entry of the local crash log (Paramètres › Diagnostic).
// Report is what may be sent (its message holds only vocabulary tokens, see
// codes.go); its install ID is filled only when sent. Detail is the scrubbed
// original message: it stays on this PC and is never sent.
type LocalCrash struct {
	ID     string `json:"id"`
	Report Report `json:"report"`
	Detail string `json:"detail,omitempty"`
}

var reCrashID = regexp.MustCompile(`^[0-9]{19}-[0-9a-f]{8}$`)

// RecordCrash stores a crash in the local log (always), then queues it for
// upload when crash reports are enabled. The report keeps only the
// vocabulary tokens found in message (SafeMessage); the local log also keeps
// the scrubbed message as Detail.
func (c *Client) RecordCrash(kind, component, errorType, message, stack string) LocalCrash {
	return c.recordCrash(kind, component, errorType, SafeMessage(message), message, stack)
}

// RecordError records err with its application code (or fallback), plus the
// SQLSTATE codes or runtime class found in it.
func (c *Client) RecordError(kind, component, errorType string, err error, fallback string) LocalCrash {
	detail := ""
	if err != nil {
		detail = err.Error()
	}
	return c.recordCrash(kind, component, errorType, ErrorMessage(err, fallback), detail, "")
}

func (c *Client) recordCrash(kind, component, errorType, safeMessage, detail, stack string) LocalCrash {
	if !crashKinds[kind] {
		kind = KindError
	}
	if !reComponent.MatchString(component) {
		component = "unknown"
	}
	cleanStack := c.scrub.secrets(Stack(stack, 64))
	report := Report{
		Schema:     1,
		App:        c.cfg.App,
		Kind:       kind,
		OccurredAt: c.cfg.Now().UTC().Format(time.RFC3339),
		Component:  component,
		ErrorType:  safeErrorTypeFor(kind, errorType),
		Message:    SafeMessage(safeMessage),
		Stack:      cleanStack,
		Frames:     Frames(cleanStack, 16),
	}
	c.mu.Lock()
	stamp := max(c.cfg.Now().UnixNano(), c.lastCrash+1) // IDs sort in recording order
	c.lastCrash = stamp
	c.mu.Unlock()
	id := fmt.Sprintf("%019d-%s", stamp, newUUID()[:8])
	entry := LocalCrash{ID: id, Report: report, Detail: c.scrub.Message(detail, 1000)}
	if err := writeJSONAtomic(filepath.Join(c.cfg.Dir, "crashes", id+".json"), entry); err != nil {
		c.cfg.Logf("télémétrie: journal des plantages: %v", err)
	}
	c.rotateCrashes()
	c.enqueue("report", report)
	return entry
}

func (c *Client) rotateCrashes() {
	ids := c.crashIDs()
	for len(ids) > MaxLocalCrashes {
		_ = os.Remove(filepath.Join(c.cfg.Dir, "crashes", ids[0]+".json"))
		ids = ids[1:]
	}
}

// crashIDs lists local crash IDs, oldest first.
func (c *Client) crashIDs() []string {
	entries, _ := os.ReadDir(filepath.Join(c.cfg.Dir, "crashes"))
	ids := []string{}
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), ".json"); ok && reCrashID.MatchString(id) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// ListCrashes returns the local crash log, newest first.
func (c *Client) ListCrashes() []LocalCrash {
	ids := c.crashIDs()
	out := make([]LocalCrash, 0, len(ids))
	for i := len(ids) - 1; i >= 0; i-- {
		var entry LocalCrash
		if readJSON(filepath.Join(c.cfg.Dir, "crashes", ids[i]+".json"), &entry) == nil {
			entry.ID = ids[i]
			out = append(out, entry)
		}
	}
	return out
}

// ClearCrashes empties the local crash log.
func (c *Client) ClearCrashes() {
	for _, id := range c.crashIDs() {
		_ = os.Remove(filepath.Join(c.cfg.Dir, "crashes", id+".json"))
	}
}

// ManualPayload is exactly what « Envoyer au support » sends for a crash.
func (c *Client) ManualPayload(id string) ([]byte, error) {
	if !reCrashID.MatchString(id) {
		return nil, errors.New("rapport introuvable")
	}
	var entry LocalCrash
	if err := readJSON(filepath.Join(c.cfg.Dir, "crashes", id+".json"), &entry); err != nil {
		return nil, errors.New("rapport introuvable")
	}
	report := entry.Report.sendable()
	report.InstallID = c.InstallID()
	report.Manual = true
	if report.Frames == nil {
		report.Frames = []string{}
	}
	return json.MarshalIndent(report, "", "  ")
}

// SendManual sends one crash on explicit request, whatever the opt-in
// choice; an IT policy disabling telemetry still forbids it. It returns the
// bytes sent (identical to ManualPayload).
func (c *Client) SendManual(ctx context.Context, id string) ([]byte, error) {
	if reason := c.cfg.Policy(); reason != "" {
		return nil, fmt.Errorf("envoi désactivé par votre service informatique (%s)", reason)
	}
	body, err := c.ManualPayload(id)
	if err != nil {
		return nil, err
	}
	if err := c.post(ctx, "/v1/report", body); err != nil {
		return nil, err
	}
	return body, nil
}

// ---- Go panics ----

var defaultClient atomic.Pointer[Client]

// SetDefault makes c the client used by Recover and Go.
func SetDefault(c *Client) { defaultClient.Store(c) }

// Default returns the client set by SetDefault (nil before startup).
func Default() *Client { return defaultClient.Load() }

// sendable re-applies the vocabulary rule to a report about to leave the PC
// (entries and queue items written by an older version held free text).
func (r Report) sendable() Report {
	r.ErrorType = safeErrorTypeFor(r.Kind, r.ErrorType)
	r.Message = SafeMessage(r.Message)
	// Stack and frames were reduced to code locations when recorded (by
	// every version) and hold no message text.
	return r
}

func (c *Client) recordPanic(component string, value any, stack []byte) {
	message := ""
	if err, ok := value.(error); ok {
		message = ErrorMessage(err, "")
	} else {
		message = SafeMessage(fmt.Sprint(value))
	}
	c.recordCrash(KindGoPanic, component, fmt.Sprintf("%T", value), message, fmt.Sprint(value), string(stack))
}

// Recover records a panic and panics again (behaviour unchanged). Use it
// directly with defer: `defer telemetry.Recover("main")`.
func Recover(component string) {
	value := recover()
	if value == nil {
		return
	}
	if c := Default(); c != nil {
		c.recordPanic(component, value, debug.Stack())
		// Already recorded: keep the runtime's own crash output out of fatal.log.
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
	}
	panic(value)
}

// Go runs fn in a goroutine whose panic is recorded before the process dies.
func Go(component string, fn func()) {
	go func() {
		defer Recover(component)
		fn()
	}()
}

// GoRecorded runs fn in a goroutine whose panic is recorded and then
// stops that goroutine only: for telemetry's own loop, which must never take
// the application down.
func GoRecorded(component string, fn func()) {
	go func() {
		defer func() {
			if value := recover(); value != nil {
				if c := Default(); c != nil {
					c.recordPanic(component, value, debug.Stack())
				}
			}
		}()
		fn()
	}()
}

// CaptureFatal ingests the crash output of a previous run (runtime fatal
// errors and panics in goroutines we do not own) and directs this run's
// crash output to <dir>/fatal.log.
func (c *Client) CaptureFatal() {
	path := filepath.Join(c.cfg.Dir, "fatal.log")
	if raw, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		text := string(raw)
		if len(text) > 256<<10 {
			text = text[:256<<10]
		}
		first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
		errorType, message := "fatal error", first
		if rest, ok := strings.CutPrefix(first, "panic: "); ok {
			errorType, message = "panic", rest
		} else if rest, ok := strings.CutPrefix(first, "fatal error: "); ok {
			message = rest
		}
		c.RecordCrash(KindGoFatal, "runtime", errorType, message, text)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	if err := debug.SetCrashOutput(file, debug.CrashOptions{}); err != nil {
		c.cfg.Logf("télémétrie: sortie de plantage: %v", err)
	}
	_ = file.Close() // SetCrashOutput keeps its own duplicate
}
