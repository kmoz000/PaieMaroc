package relaysync

import (
	"context"
	"sync/atomic"
	"testing"
)

// Options.SessionStarted runs each time a live session is up (the app sends
// its version hello from it, on every reconnection too).
func TestSessionStartedHook(t *testing.T) {
	relay := newFakeRelay(t)
	options, _, _, _ := nodeOptions(t)
	var started atomic.Int32
	options.SessionStarted = func() { started.Add(1) }
	engine, err := CreateGroup(context.Background(), options, relay.server.URL, "Société", "Siège")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	engine.Start(ctx)
	defer engine.Stop()
	waitFor(t, func() bool { return engine.Status(ctx).Connected && started.Load() == 1 })
}
