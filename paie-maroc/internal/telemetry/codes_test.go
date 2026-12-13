package telemetry

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// User-typed data: a lowercase name no scrubber can recognise, e-mail, CIN,
// CNSS, RIB, amounts and an arbitrary sentence.
var canaries = []string{
	"karim.benali",
	"karim.benali@atlas.ma",
	"BE152487",
	"1234567890",
	"011780000012345678901234",
	"12 345,67 MAD",
	"850 DH",
	"le salarié a refusé la prime",
}

var reCanary = regexp.MustCompile(`(?i)karim|benali|atlas|BE152487|1234567|0117800|345,67|850|salarié|refusé|prime`)

func TestSafeMessageNeverLeaksFreeText(t *testing.T) {
	for _, canary := range canaries {
		for _, text := range []string{
			canary,
			"pq: duplicate key " + canary,
			"runtime error: index out of range [3] with length 3 " + canary,
			CodePGStartFailed + " " + canary,
			CodePGStartFailed + tokenSeparator + canary,
		} {
			if out := SafeMessage(text); reCanary.MatchString(out) {
				t.Errorf("SafeMessage(%q) = %q leaks", text, out)
			}
		}
	}
	for _, text := range []string{"karim.benali", "UPDATE_FAILED · karim.benali", "SQLSTATE BENAL", "PG_START_FAILED karim"} {
		if got := SafeMessage(text); got != Redacted {
			t.Errorf("SafeMessage(%q) = %q, want %q", text, got, Redacted)
		}
	}
	for _, errorType := range []string{"karim benali", "karim.benali@atlas.ma", "le salarié"} {
		if got := SafeErrorType(errorType); got != Redacted {
			t.Errorf("SafeErrorType(%q) = %q", errorType, got)
		}
	}
	// Interface-supplied types must be JavaScript error names.
	for errorType, want := range map[string]string{"karim.benali": Redacted, "karim": Redacted, "BENALI": Redacted, "TypeError": "TypeError", "DOMException": "DOMException", "string": "string"} {
		if got := SafeJSErrorType(errorType); got != want {
			t.Errorf("SafeJSErrorType(%q) = %q, want %q", errorType, got, want)
		}
	}
}

func TestAppGeneratedCodesAreKept(t *testing.T) {
	cases := map[string]string{
		"runtime error: index out of range [5] with length 3":                        "runtime error: index out of range",
		"runtime error: invalid memory address or nil pointer dereference":           "runtime error: nil pointer dereference",
		`ERROR: duplicate key value violates "karim.benali" (SQLSTATE 23505)`:        "SQLSTATE 23505",
		"Cannot read properties of undefined (reading 'karim')":                      "Cannot read properties of undefined",
		"Minified React error #185; visit https://react.dev/errors/185?args[]=karim": "Minified React error #185",
		"PG_INITDB_FAILED · SQLSTATE 57P03":                                          "PG_INITDB_FAILED · SQLSTATE 57P03",
	}
	for in, want := range cases {
		if got := SafeMessage(in); got != want {
			t.Errorf("SafeMessage(%q) = %q, want %q", in, got, want)
		}
		if got := SafeMessage(SafeMessage(in)); got != want {
			t.Errorf("not idempotent for %q: %q", in, got)
		}
	}
	coded := WithCode(CodePGInitdbFailed, fmt.Errorf("pgserver: initdb: karim.benali: %w", errors.New("FATAL (SQLSTATE 57P03)")))
	if got := ErrorMessage(fmt.Errorf("ouverture: %w", coded), CodePGStartFailed); got != "PG_INITDB_FAILED · SQLSTATE 57P03" {
		t.Errorf("ErrorMessage = %q", got)
	}
	if got := ErrorMessage(errors.New("karim.benali"), CodePGStartFailed); got != CodePGStartFailed {
		t.Errorf("fallback code = %q", got)
	}
	if coded.Error() != "pgserver: initdb: karim.benali: FATAL (SQLSTATE 57P03)" || CodeOf(coded) != CodePGInitdbFailed {
		t.Errorf("WithCode changed the text or lost the code")
	}
}

// Everything that leaves the PC (background upload, including items queued
// by an older version, and the manual send) is free of user text, while the
// local log keeps the scrubbed detail.
func TestEgressCarriesNoFreeText(t *testing.T) {
	s, srv := newSink()
	defer srv.Close()
	dir := t.TempDir()
	c := newClient(t, dir, []string{srv.URL}, "", &clock{day1})
	if err := c.SetConsent(Consent{CrashReports: true, Decided: true}); err != nil {
		t.Fatal(err)
	}
	free := strings.Join(canaries, " ")
	local := c.RecordCrash(KindJSError, "frontend", "karim.benali", "TypeError: "+free,
		"TypeError: "+free+"\n    at karim.benali@atlas.ma (wails://wails/assets/index.js?u=karim.benali:1:2)")
	c.RecordError(KindPGStart, "pgserver", "*fmt.wrapError", WithCode(CodePGPortInUse, errors.New("port 5433 "+free)), CodePGStartFailed)
	c.RecordCrash(KindGoPanic, "binding", "panic", "runtime error: index out of range [3] "+free, "main.App.SaveEmployee(...)")
	// Written by an older version: free text in the queue and in the local log.
	c.enqueue("report", Report{Schema: 1, App: c.cfg.App, Kind: KindError, OccurredAt: "2026-12-10T09:00:00Z", Component: "main", ErrorType: "x", Message: free, Frames: []string{}})
	oldID := "1796893200000000000-abcdef12"
	if err := writeJSONAtomic(filepath.Join(dir, "crashes", oldID+".json"), LocalCrash{Report: Report{Schema: 1, App: c.cfg.App, Kind: KindError, Component: "main", ErrorType: "le salarié", Message: free}}); err != nil {
		t.Fatal(err)
	}

	if err := c.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendManual(context.Background(), oldID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SendManual(context.Background(), local.ID); err != nil {
		t.Fatal(err)
	}
	bodies := s.bodies["/v1/report"]
	if len(bodies) != 6 {
		t.Fatalf("sent %d reports", len(bodies))
	}
	all := string(bodiesJoined(bodies))
	if m := reCanary.FindString(all); m != "" {
		t.Fatalf("free text %q sent:\n%s", m, all)
	}
	for _, want := range []string{`"PG_PORT_IN_USE"`, `"runtime error: index out of range"`, `"main.App.SaveEmployee"`, `"[texte retiré]"`, `index.js:1:2`} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %s in:\n%s", want, all)
		}
	}
	// The local log keeps the scrubbed message (never sent).
	if !strings.Contains(local.Detail, "karim.benali") || strings.Contains(local.Detail, "BE152487") {
		t.Errorf("local detail = %q", local.Detail)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "crashes", local.ID+".json"))
	if !strings.Contains(string(raw), `"detail"`) {
		t.Errorf("detail not kept locally: %s", raw)
	}
}

func TestSendableKeepsRecordedStack(t *testing.T) {
	c := newClient(t, t.TempDir(), nil, "", &clock{day1})
	goStack := "goroutine 1 [running]:\nmain.(*App).Save(0xc0001)\n\t/Users/kimo/src/paie-maroc/app.go:362 +0x1d"
	jsStack := "    at save (index.js:1:2)\n    at index.js:3:4"
	for _, crash := range []LocalCrash{c.RecordCrash(KindGoPanic, "main", "panic", "x", goStack), c.RecordCrash(KindJSError, "frontend", "TypeError", "x", jsStack)} {
		if sent := crash.Report.sendable(); sent.Stack != crash.Report.Stack || strings.Join(sent.Frames, "|") != strings.Join(crash.Report.Frames, "|") {
			t.Errorf("sendable changed the stack:\n%q\n%q", crash.Report.Stack, sent.Stack)
		}
		if strings.Contains(crash.Report.Stack, "<path>") || strings.Contains(crash.Report.Stack, "((") {
			t.Errorf("stack = %q", crash.Report.Stack)
		}
	}
}

func bodiesJoined(bodies [][]byte) []byte {
	var out []byte
	for _, b := range bodies {
		out = append(out, b...)
		out = append(out, '\n')
	}
	return out
}

func TestPanicReportKeepsOnlyTheRuntimeClass(t *testing.T) {
	c := newClient(t, t.TempDir(), nil, "", &clock{day1})
	c.recordPanic("main", fmt.Errorf("karim.benali: %w", errors.New("boom")), nil)
	c.recordPanic("main", "salarié karim.benali", nil)
	func() {
		defer func() { c.recordPanic("main", recover(), nil) }()
		var list []int
		_ = list[len(canaries)]
	}()
	got := []string{}
	for _, crash := range c.ListCrashes() {
		got = append(got, crash.Report.Message)
	}
	want := []string{"runtime error: index out of range", Redacted, Redacted}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("messages = %q, want %q", got, want)
	}
}

// The frontend and the Worker mirror the vocabulary.
func TestVocabularyMirrored(t *testing.T) {
	for _, path := range []string{"../../frontend/src/telemetry-allowlist.ts", "../../../telemetry/src/allowlist.ts"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Skipf("%s: %v", path, err)
		}
		text := string(raw)
		for _, code := range Codes {
			if !strings.Contains(text, `"`+code+`"`) {
				t.Errorf("%s: missing code %s", path, code)
			}
		}
		for _, class := range Classes {
			if !strings.Contains(text, fmt.Sprintf("[%q, %q]", class.match, class.class)) {
				t.Errorf("%s: missing class %q → %q", path, class.match, class.class)
			}
		}
		if !strings.Contains(text, `"`+Redacted+`"`) {
			t.Errorf("%s: missing %q", path, Redacted)
		}
	}
}
