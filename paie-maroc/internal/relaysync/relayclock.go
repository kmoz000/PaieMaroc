package relaysync

import (
	"fmt"
	"math"
	"net/http"
	"sync/atomic"
	"time"
)

// Relay clock. Signed requests and app proofs carry this poste's time and
// the relay refuses one off by more than its window (2 minutes for the app
// proof, with the silent 404). A Windows PC set to the wrong time zone, or
// with Morocco's daylight-saving change applied twice, is off by about an
// hour: every request would fail. The offset to the relay's clock is learnt
// from the Date header of any answer (the 404 included) and added to the
// time used for signatures and change stamps.

// clockOffset is relay time minus local time (nanoseconds), 0 when the
// clocks agree within clockTolerance.
var clockOffset atomic.Int64

// clockTolerance: a smaller difference is left alone (Date has a 1 s
// resolution and transit takes time).
const clockTolerance = 30 * time.Second

// clockWarnAbove: beyond this the user is told to fix the clock.
const clockWarnAbove = 2 * time.Minute

// localNow is time.Now (tests move it).
var localNow = time.Now

// CorrectedNow is this poste's time corrected by the offset to the relay.
func CorrectedNow() time.Time {
	return localNow().Add(time.Duration(clockOffset.Load()))
}

// ClockOffset returns the learnt offset to the relay's clock.
func ClockOffset() time.Duration { return time.Duration(clockOffset.Load()) }

// learnClock records the relay's clock from an answer's Date header; true
// when the offset changed by more than the tolerance (a request signed
// before may have been refused for its time).
func learnClock(response *http.Response, sent time.Time) bool {
	if response == nil {
		return false
	}
	date, err := http.ParseTime(response.Header.Get("Date"))
	if err != nil {
		return false
	}
	// Date is truncated to the second: compare to the middle of it.
	offset := date.Add(500 * time.Millisecond).Sub(localNow())
	if offset.Abs() < clockTolerance {
		offset = 0
	}
	previous := time.Duration(clockOffset.Swap(int64(offset)))
	_ = sent
	return (offset - previous).Abs() >= clockTolerance
}

// ClockWarning is the message shown when this poste's clock is far from the
// relay's ("" when it is close enough).
func ClockWarning() string {
	offset := ClockOffset()
	if offset.Abs() <= clockWarnAbove {
		return ""
	}
	minutes := int(math.Round(offset.Abs().Minutes()))
	way := "en retard"
	if offset < 0 {
		way = "en avance"
	}
	return fmt.Sprintf("horloge de l'ordinateur décalée de %d min (%s) : corrigez la date, l'heure et le fuseau horaire de Windows (Casablanca). La synchronisation compense en attendant.", minutes, way)
}
