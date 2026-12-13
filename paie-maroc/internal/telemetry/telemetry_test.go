package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type sink struct {
	mu     sync.Mutex
	bodies map[string][][]byte
	status int
	html   bool
}

func newSink() (*sink, *httptest.Server) {
	s := &sink{bodies: map[string][][]byte{}, status: 200}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.html {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(403)
			_, _ = w.Write([]byte("<html>Just a moment...</html>"))
			return
		}
		s.bodies[r.URL.Path] = append(s.bodies[r.URL.Path], raw)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(s.status)
		_, _ = w.Write([]byte(`{"accepted":true}`))
	}))
	return s, srv
}

func (s *sink) count(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.bodies[path])
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newClient(t *testing.T, dir string, endpoints []string, policy string, now *clock) *Client {
	t.Helper()
	c, err := New(Config{
		Dir:       dir,
		App:       App{Version: "1.4.2", OS: "windows", Arch: "amd64", Build: "10.0.22631", InstallType: "nsis"},
		Endpoints: endpoints,
		Policy:    func() string { return policy },
		Now:       now.now,
		Secrets:   []string{"kimo"},
		Sizes:     func() (Sizes, bool) { return Sizes{Employees: Range(60), Sites: Range(3), Users: Range(4)}, true },
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var day1 = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

func TestNothingSentWhenOptedOut(t *testing.T) {
	s, srv := newSink()
	defer srv.Close()
	now := &clock{day1}
	c := newClient(t, t.TempDir(), []string{srv.URL}, "", now)
	c.SessionStarted()
	c.CountFeature("page:payroll")
	c.Timing("payroll_calc", 120*time.Millisecond)
	crash := c.RecordCrash(KindGoPanic, "main", "runtime.Error", "boom", "")
	now.t = now.t.Add(48 * time.Hour)
	if err := c.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.count("/v1/events")+s.count("/v1/report") != 0 || c.QueueLen() != 0 {
		t.Fatalf("sent or queued while opted out")
	}
	if got := c.ListCrashes(); len(got) != 1 || got[0].ID != crash.ID {
		t.Fatalf("the local crash log is always written: %v", got)
	}
}

func TestOptInSendsAndOptOutClearsQueue(t *testing.T) {
	s, srv := newSink()
	defer srv.Close()
	now := &clock{day1}
	dir := t.TempDir()
	c := newClient(t, dir, []string{srv.URL}, "", now)
	if err := c.SetConsent(Consent{CrashReports: true, UsageStats: true, Decided: true}); err != nil {
		t.Fatal(err)
	}
	c.SessionStarted()
	c.CountFeature("page:payroll")
	c.CountFeature("page:payroll")
	c.CountFeature("Karim Benali") // refused: not a feature name
	for _, ms := range []int{100, 200, 300, 400, 1000} {
		c.Timing("payroll_calc", time.Duration(ms)*time.Millisecond)
	}
	c.Timing("salary", time.Second) // unknown metric
	c.RecordCrash(KindGoPanic, "main", "runtime.Error", "salarié Karim BENALI CIN BE152487", "")
	if c.QueueLen() != 1 {
		t.Fatalf("crash not queued")
	}
	// Opting out of crash reports drops the queued crash.
	if err := c.SetConsent(Consent{CrashReports: false, UsageStats: true, Decided: true}); err != nil {
		t.Fatal(err)
	}
	if c.QueueLen() != 0 {
		t.Fatalf("queue not cleared on opt-out")
	}
	if err := c.SetConsent(Consent{CrashReports: true, UsageStats: true, Decided: true}); err != nil {
		t.Fatal(err)
	}
	c.RecordCrash(KindGoPanic, "main", "runtime.Error", "salarié Karim BENALI CIN BE152487", "")
	// Nothing for the current day is sent before it is over.
	if err := c.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.count("/v1/report") != 1 || s.count("/v1/events") != 0 {
		t.Fatalf("reports=%d events=%d", s.count("/v1/report"), s.count("/v1/events"))
	}
	report := s.bodies["/v1/report"][0]
	if bytes.Contains(report, []byte("Karim")) || bytes.Contains(report, []byte("BE152487")) || !bytes.Contains(report, []byte(c.InstallID())) {
		t.Fatalf("report body: %s", report)
	}
	now.t = now.t.Add(24 * time.Hour)
	if err := c.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.count("/v1/events") != 1 {
		t.Fatalf("daily batch not sent")
	}
	var batch EventsBatch
	if err := json.Unmarshal(s.bodies["/v1/events"][0], &batch); err != nil {
		t.Fatal(err)
	}
	if batch.Day != "2026-12-10" || batch.Sessions != 1 || len(batch.Usage) != 1 || batch.Usage[0] != (Usage{"page:payroll", 2}) {
		t.Fatalf("batch = %+v", batch)
	}
	if len(batch.Timings) != 1 || batch.Timings[0].P50 != 300 || batch.Timings[0].P95 != 1000 || batch.Timings[0].N != 5 {
		t.Fatalf("timings = %+v", batch.Timings)
	}
	if batch.Sizes == nil || *batch.Sizes != (Sizes{"50-199", "1-9", "1-9"}) || batch.InstallID != c.InstallID() {
		t.Fatalf("sizes/install = %+v %s", batch.Sizes, batch.InstallID)
	}
	if c.QueueLen() != 0 {
		t.Fatalf("queue not emptied after upload")
	}
}

func TestConsentMirrorAppliesBeforeDatabase(t *testing.T) {
	// The database is down at startup: the mirror written last session decides.
	for _, optedIn := range []bool{true, false} {
		dir := t.TempDir()
		now := &clock{day1}
		first := newClient(t, dir, nil, "", now)
		_ = first.SetConsent(Consent{CrashReports: optedIn, Decided: true})
		restarted := newClient(t, dir, nil, "", now)
		restarted.RecordCrash(KindPGStart, "pgserver", "*errors.errorString", "démarrage de PostgreSQL impossible", "")
		if got := restarted.QueueLen() == 1; got != optedIn {
			t.Errorf("opted in=%v: queued=%v", optedIn, got)
		}
		if len(restarted.ListCrashes()) != 1 {
			t.Errorf("local log missing")
		}
	}
}

func TestPolicyOverridesConsentAndManualSend(t *testing.T) {
	s, srv := newSink()
	defer srv.Close()
	c := newClient(t, t.TempDir(), []string{srv.URL}, "variable RADEXPAIERH_TELEMETRY=0", &clock{day1})
	_ = c.SetConsent(Consent{CrashReports: true, UsageStats: true, Decided: true})
	crash := c.RecordCrash(KindGoPanic, "main", "x", "y", "")
	c.CountFeature("page:payroll")
	_ = c.Flush(context.Background())
	if _, err := c.SendManual(context.Background(), crash.ID); err == nil {
		t.Fatal("manual send allowed under policy")
	}
	if s.count("/v1/report")+s.count("/v1/events") != 0 || c.QueueLen() != 0 {
		t.Fatal("sent under policy")
	}
	if !envDisabled("0") || envDisabled("1") || envDisabled("") {
		t.Fatal("env parsing")
	}
}

func TestManualSendWhenOptedOutSendsExactlyThePreview(t *testing.T) {
	s, srv := newSink()
	defer srv.Close()
	c := newClient(t, t.TempDir(), []string{srv.URL}, "", &clock{day1})
	crash := c.RecordCrash(KindJSError, "frontend", "TypeError", "Cannot read properties of undefined (reading 'cin')", "at f (wails://wails/assets/index.js:1:2)")
	preview, err := c.ManualPayload(crash.ID)
	if err != nil {
		t.Fatal(err)
	}
	sent, err := c.SendManual(context.Background(), crash.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(preview, sent) || !bytes.Equal(preview, s.bodies["/v1/report"][0]) {
		t.Fatalf("preview differs from the bytes sent:\n%s\n%s", preview, s.bodies["/v1/report"][0])
	}
	var report Report
	_ = json.Unmarshal(sent, &report)
	if !report.Manual || report.InstallID != c.InstallID() {
		t.Fatalf("report = %+v", report)
	}
	if _, err := c.ManualPayload("../../etc/passwd"); err == nil {
		t.Fatal("path traversal accepted")
	}
}

func TestFallbackEndpointOnChallengeAndBackoffKeepsQueue(t *testing.T) {
	challenged, primary := newSink()
	defer primary.Close()
	challenged.html = true
	s, fallback := newSink()
	defer fallback.Close()
	c := newClient(t, t.TempDir(), []string{primary.URL, fallback.URL}, "", &clock{day1})
	_ = c.SetConsent(Consent{CrashReports: true, Decided: true})
	c.RecordCrash(KindUpdater, "updater", "x", "y", "")
	if err := c.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.count("/v1/report") != 1 {
		t.Fatal("fallback not used")
	}
	// Both endpoints fail: the payload stays queued.
	s.mu.Lock()
	s.html = true
	s.mu.Unlock()
	c.RecordCrash(KindUpdater, "updater", "x", "y", "")
	if err := c.Flush(context.Background()); err == nil || c.QueueLen() != 1 {
		t.Fatalf("err=%v queue=%d", err, c.QueueLen())
	}
	// A schema refusal (400) is permanent: dropped, not retried forever.
	s.mu.Lock()
	s.html, s.status = false, 400
	s.mu.Unlock()
	if err := c.Flush(context.Background()); err != nil || c.QueueLen() != 0 {
		t.Fatalf("err=%v queue=%d", err, c.QueueLen())
	}
}

func TestQueueIsBoundedAndCrashLogRotates(t *testing.T) {
	dir := t.TempDir()
	c, err := New(Config{Dir: dir, App: App{Version: "dev"}, MaxQueueBytes: 4096, Now: (&clock{day1}).now})
	if err != nil {
		t.Fatal(err)
	}
	_ = c.SetConsent(Consent{CrashReports: true, Decided: true})
	var last LocalCrash
	for i := 0; i < MaxLocalCrashes+10; i++ {
		last = c.RecordCrash(KindError, "main", "x", strings.Repeat("y", 400), "")
	}
	info, err := os.Stat(filepath.Join(dir, "queue.jsonl"))
	if err != nil || info.Size() > 4096 {
		t.Fatalf("queue size %v %v", info, err)
	}
	crashes := c.ListCrashes()
	if len(crashes) != MaxLocalCrashes || crashes[0].ID != last.ID {
		t.Fatalf("%d crashes, newest %s", len(crashes), crashes[0].ID)
	}
}

func TestResetInstallID(t *testing.T) {
	c := newClient(t, t.TempDir(), nil, "", &clock{day1})
	_ = c.SetConsent(Consent{CrashReports: true, Decided: true})
	c.RecordCrash(KindError, "main", "x", "y", "")
	old := c.InstallID()
	id, err := c.ResetInstallID()
	if err != nil || id == old || !reUUID.MatchString(id) || c.QueueLen() != 0 {
		t.Fatalf("id=%s old=%s err=%v queue=%d", id, old, err, c.QueueLen())
	}
}

func TestRecoverRecordsAndRepanics(t *testing.T) {
	c := newClient(t, t.TempDir(), nil, "", &clock{day1})
	SetDefault(c)
	defer SetDefault(nil)
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("panic swallowed")
			}
		}()
		defer Recover("test")
		var m map[string]int
		m["CIN BE152487"]++
	}()
	crashes := c.ListCrashes()
	if len(crashes) != 1 || crashes[0].Report.Kind != KindGoPanic || !strings.Contains(crashes[0].Report.Stack, "telemetry") {
		t.Fatalf("crashes = %+v", crashes)
	}
	if strings.Contains(crashes[0].Report.Message, "BE152487") {
		t.Fatal("leak")
	}
}
