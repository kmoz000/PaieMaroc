package main

import (
	"sync"
	"time"
)

// Changes received from the other postes of the group are written straight to
// the database by the applier; the open screens learn about them through the
// same "relay:data-reload" event as a group join (sites, months, lists and the
// dashboard reload; open forms are kept). A catch-up applies hundreds of
// changes in a row, so the event is throttled here too: one emission at most
// every relayLiveInterval, the burst collapsing into one trailing emission.

const relayLiveInterval = 2 * time.Second

type relayLiveNotifier struct {
	mu       sync.Mutex
	last     time.Time
	timer    *time.Timer
	interval time.Duration
	now      func() time.Time
	emit     func()
}

var relayLive = newRelayLiveNotifier(relayLiveInterval, func() { emitRelayUI(relayDataReloadEvent, map[string]string{"reason": "remote"}) })

func newRelayLiveNotifier(interval time.Duration, emit func()) *relayLiveNotifier {
	return &relayLiveNotifier{interval: interval, now: time.Now, emit: emit}
}

// changed records that remote data was applied; never blocks the apply loop.
func (n *relayLiveNotifier) changed() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.timer != nil {
		return // a trailing emission is already scheduled
	}
	wait := n.last.Add(n.interval).Sub(n.now())
	if wait < 0 {
		wait = 0
	}
	n.timer = time.AfterFunc(wait, n.fire)
}

func (n *relayLiveNotifier) fire() {
	n.mu.Lock()
	n.timer = nil
	n.last = n.now()
	emit := n.emit
	n.mu.Unlock()
	emit()
}
