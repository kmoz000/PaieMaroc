package relaysync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// skewedRelay answers like the relay whose clock is ahead of this poste by
// ahead: a request signed more than 2 minutes away gets the silent 404.
func skewedRelay(t *testing.T, ahead time.Duration) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var refused atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		relayNow := time.Now().Add(ahead)
		w.Header().Set("Date", relayNow.UTC().Format(http.TimeFormat))
		ts, _ := strconv.ParseInt(r.Header.Get("X-Paie-Ts"), 10, 64)
		if d := relayNow.Sub(time.UnixMilli(ts)); d > 2*time.Minute || d < -2*time.Minute {
			refused.Add(1)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"head":{"seq":0,"hash":""}}`))
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() { clockOffset.Store(0) })
	return server, &refused
}

func TestClockOffByAnHourIsCorrectedFromTheRelayDate(t *testing.T) {
	clockOffset.Store(0)
	server, refused := skewedRelay(t, time.Hour)
	client := &Client{BaseURL: server.URL, Room: strings.Repeat("a", 22), Identity: NewIdentity(), HTTP: server.Client()}
	if _, err := client.State(context.Background()); err != nil {
		t.Fatalf("request not retried with the relay's time: %v", err)
	}
	if refused.Load() != 1 {
		t.Fatalf("refusals = %d, want 1 (one retry)", refused.Load())
	}
	if off := ClockOffset(); off < 59*time.Minute || off > 61*time.Minute {
		t.Fatalf("offset %v, want about 1 h", off)
	}
	if !strings.Contains(ClockWarning(), "décalée de 60 min") {
		t.Fatalf("warning %q", ClockWarning())
	}
	// Later requests are signed right the first time.
	if _, err := client.State(context.Background()); err != nil || refused.Load() != 1 {
		t.Fatalf("second request: %v (refusals %d)", err, refused.Load())
	}
	if at := CorrectedNow().Sub(time.Now()); at < 59*time.Minute {
		t.Fatalf("change stamps not corrected: %v", at)
	}
}

func TestClockCloseEnoughIsLeftAlone(t *testing.T) {
	clockOffset.Store(0)
	server, refused := skewedRelay(t, 10*time.Second)
	client := &Client{BaseURL: server.URL, Room: strings.Repeat("a", 22), Identity: NewIdentity(), HTTP: server.Client()}
	if _, err := client.State(context.Background()); err != nil || refused.Load() != 0 {
		t.Fatalf("%v (refusals %d)", err, refused.Load())
	}
	if ClockOffset() != 0 || ClockWarning() != "" {
		t.Fatalf("offset %v, warning %q", ClockOffset(), ClockWarning())
	}
}

// A refusal that is not about the clock is not retried in a loop.
func TestRefusalWithRightClockIsNotRetried(t *testing.T) {
	clockOffset.Store(0)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Date", time.Now().UTC().Format(http.TimeFormat))
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	client := &Client{BaseURL: server.URL, Room: strings.Repeat("a", 22), Identity: NewIdentity(), HTTP: server.Client()}
	if _, err := client.State(context.Background()); err == nil {
		t.Fatal("refusal not reported")
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}
