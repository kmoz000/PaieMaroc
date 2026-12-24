package relaysync

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

// Transport talks HTTP/3 over QUIC first and falls back to the usual
// HTTP/1.1–2 TCP client when QUIC fails (UDP blocked by a firewall, a proxy,
// an old relay). The fallback is remembered for quicRetryAfter, then QUIC is
// tried again. TLS certificates are verified on both paths.
type Transport struct {
	quic http.RoundTripper
	tcp  http.RoundTripper
	now  func() time.Time
	// plainQUIC lets tests use QUIC on http:// URLs (a fake QUIC path).
	plainQUIC bool

	mu       sync.Mutex
	tcpUntil time.Time
	lastH3   bool
}

// quicDialError marks a QUIC connection that could not be established: no
// request was sent on it.
type quicDialError struct{ err error }

func (e *quicDialError) Error() string { return "quic: connexion impossible: " + e.err.Error() }
func (e *quicDialError) Unwrap() error { return e.err }

// quicRetryAfter is how long a QUIC failure sends every request over TCP.
const quicRetryAfter = 10 * time.Minute

// NewTransport returns the default relay transport.
func NewTransport() *Transport {
	tcp := http.DefaultTransport.(*http.Transport).Clone()
	h3 := &http3.Transport{
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13},
		QUICConfig:      &quic.Config{HandshakeIdleTimeout: 4 * time.Second, KeepAlivePeriod: 15 * time.Second},
		// A failed dial (UDP blocked by a firewall, handshake refused) is
		// marked: the request provably never left, so TCP may send it as is.
		Dial: func(ctx context.Context, addr string, tlsCfg *tls.Config, cfg *quic.Config) (*quic.Conn, error) {
			conn, err := quic.DialAddrEarly(ctx, addr, tlsCfg, cfg)
			if err != nil {
				return nil, &quicDialError{err: err}
			}
			return conn, nil
		},
	}
	return &Transport{quic: h3, tcp: tcp, now: time.Now}
}

// RoundTrip implements http.RoundTripper.
func (t *Transport) RoundTrip(request *http.Request) (*http.Response, error) {
	if !t.tryQUIC(request) {
		return t.tcp.RoundTrip(request)
	}
	attempt := request
	if request.Body != nil && request.GetBody != nil {
		body, err := request.GetBody()
		if err != nil {
			return nil, err
		}
		attempt = request.Clone(request.Context())
		attempt.Body = body
	}
	response, err := t.quic.RoundTrip(attempt)
	if err == nil {
		t.mu.Lock()
		t.lastH3 = true
		t.mu.Unlock()
		return response, nil
	}
	if request.Context().Err() != nil {
		return nil, err
	}
	// QUIC failed: TCP for the next minutes.
	t.mu.Lock()
	t.tcpUntil, t.lastH3 = t.now().Add(quicRetryAfter), false
	t.mu.Unlock()
	var dialErr *quicDialError
	if !errors.As(err, &dialErr) {
		// The request may have reached the relay (its nonce is spent):
		// sending the same signed headers again would be a replay. The
		// caller builds and signs a new request (over TCP from now on).
		return nil, err
	}
	if request.Body != nil && request.GetBody != nil {
		body, bodyErr := request.GetBody()
		if bodyErr != nil {
			return nil, bodyErr
		}
		request = request.Clone(request.Context())
		request.Body = body
	} else if request.Body != nil && request.Body != http.NoBody {
		return nil, err // the body was consumed and cannot be replayed
	}
	return t.tcp.RoundTrip(request)
}

func (t *Transport) tryQUIC(request *http.Request) bool {
	if t.quic == nil || (request.URL.Scheme != "https" && !t.plainQUIC) {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.now().Before(t.tcpUntil) {
		t.lastH3 = false
		return false
	}
	return true
}

// HTTP3 reports whether the last request went over HTTP/3.
func (t *Transport) HTTP3() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lastH3 && !t.now().Before(t.tcpUntil)
}

// TCP returns the TCP transport (WebSocket upgrades need HTTP/1.1).
func (t *Transport) TCP() http.RoundTripper { return t.tcp }

var (
	defaultHTTPOnce sync.Once
	defaultHTTP     *http.Client
)

// defaultHTTPClient is shared by engines and clients without an explicit one.
func defaultHTTPClient() *http.Client {
	defaultHTTPOnce.Do(func() {
		defaultHTTP = &http.Client{Timeout: 30 * time.Second, Transport: NewTransport()}
	})
	return defaultHTTP
}

// usesHTTP3 reports whether an HTTP client currently reaches the relay over HTTP/3.
func usesHTTP3(httpc *http.Client) bool {
	t, ok := httpc.Transport.(*Transport)
	return ok && t.HTTP3()
}

// tcpClient returns a client of the same transport limited to TCP (WebSocket).
func tcpClient(httpc *http.Client) *http.Client {
	if t, ok := httpc.Transport.(*Transport); ok {
		return &http.Client{Timeout: httpc.Timeout, Transport: t.TCP()}
	}
	return httpc
}
