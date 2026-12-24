package relaysync

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Long-poll live push (PROTOCOL.md V3.7), used on HTTP/3 where the WebSocket
// upgrade is not available, and the throwaway-key signature of the silent
// relay (V3.6).

// PollResult is GET /poll: new events, pending signals and the current epoch
// (all empty when the wait timed out).
type PollResult struct {
	Events  []Event  `json:"events"`
	Head    Head     `json:"head"`
	More    bool     `json:"more"`
	Signals []Signal `json:"signals"`
	Epoch   int64    `json:"epoch"`
	// SignalsCursor is the relay's signal seq to send back (newer relays).
	SignalsCursor int64 `json:"signalsCursor,omitempty"`
}

// pollWait is the relay-side wait of a long-poll, in seconds.
const pollWait = 25

// pollMinInterval is the minimum time between two polls.
const pollMinInterval = time.Second

// Poll waits up to wait seconds for events after seq or signals after signalsAfter (ms).
func (client *Client) Poll(ctx context.Context, after, signalsAfter int64, wait int) (PollResult, error) {
	var result PollResult
	query := url.Values{"after": {strconv.FormatInt(after, 10)}, "signalsAfter": {strconv.FormatInt(signalsAfter, 10)},
		"wait": {strconv.Itoa(wait)}}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(wait+20)*time.Second)
	defer cancel()
	// The shared client's 30 s timeout would cut a 25 s wait on a slow link.
	poller := &Client{BaseURL: client.BaseURL, Room: client.Room, Identity: client.Identity, Now: client.Now,
		AppProof: client.AppProof, HTTP: &http.Client{Transport: client.httpClient().Transport}}
	err := poller.do(ctx, http.MethodGet, client.roomPath("/poll"), query, nil, &result)
	return result, err
}

// pollMessages turns long-polls into the messages of the WebSocket loop. The
// channel closes on the first error (the session reconnects, possibly over
// TCP and the WebSocket).
func (engine *Engine) pollMessages(ctx context.Context) <-chan Message {
	messages := make(chan Message, 16)
	engine.mu.Lock()
	after, epoch := engine.cursor.Seq, engine.epoch
	engine.mu.Unlock()
	var timeAfter int64
	go func() {
		defer close(messages)
		send := func(message Message) bool {
			select {
			case messages <- message:
				return true
			case <-ctx.Done():
				return false
			}
		}
		for ctx.Err() == nil {
			started := time.Now()
			cursor := engine.signalCursor()
			if cursor >= seqCursorLimit {
				cursor = max(cursor, timeAfter) // older relay: past what this loop passed on
			}
			result, err := engine.client.Poll(ctx, after, cursor, pollWait)
			if err != nil {
				var apiErr *APIError
				if errors.As(err, &apiErr) && (apiErr.Status == http.StatusNotFound || apiErr.Status == http.StatusMethodNotAllowed) {
					// A relay without long-poll: the WebSocket for a while.
					engine.sigMu.Lock()
					engine.noPollUntil = engine.now().Add(quicRetryAfter)
					engine.sigMu.Unlock()
				}
				if ctx.Err() == nil {
					engine.logf("relaysync: attente longue interrompue: %v", err)
				}
				return
			}
			for i := range result.Events {
				event := result.Events[i]
				if !send(Message{T: "event", Event: &event}) {
					return
				}
				after = max(after, event.Seq)
			}
			for i := range result.Signals {
				signal := result.Signals[i]
				if !send(Message{T: "signal", Signal: &signal}) {
					return
				}
				// A newer relay gives a seq; with an older one the loop moves
				// past the signal's time (a dropped signal is not served again
				// at every poll).
				engine.advanceSignalSeq(signal.Seq)
				timeAfter = max(timeAfter, signal.TS)
			}
			engine.advanceSignalSeq(result.SignalsCursor)
			if result.Epoch > epoch {
				epoch = result.Epoch
				if !send(Message{T: "rekey", Epoch: epoch}) {
					return
				}
			}
			if len(result.Events) == 0 && result.Head.Seq > after {
				after = result.Head.Seq
			}
			// Never hammer the relay: at most one poll per second, even when
			// it answers at once (signals this instance drops are served
			// again until signalsAfter passes them).
			if wait := pollMinInterval - time.Since(started); wait > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
			}
		}
	}()
	return messages
}

// throwawaySignedHeaders signs a request with a fresh Ed25519 key (silent
// relay, V3.6): requests made before this device has an identity, such as
// reading the owner key backup. X-Paie-Pub carries the public key.
func throwawaySignedHeaders(method, path, rawQuery string, ts int64) http.Header {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		panic(err)
	}
	nonce := B64(randomBytes(16))
	header := http.Header{}
	header.Set("X-Paie-Kid", KidOf(public))
	header.Set("X-Paie-Pub", B64(public))
	header.Set("X-Paie-Ts", strconv.FormatInt(ts, 10))
	header.Set("X-Paie-Nonce", nonce)
	header.Set("X-Paie-Sig", B64(ed25519.Sign(private, []byte(CanonicalRequest(method, path, rawQuery, ts, nonce, nil)))))
	return header
}
