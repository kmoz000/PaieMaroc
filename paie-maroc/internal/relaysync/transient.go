package relaysync

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// transientApplyError reports an apply failure that says nothing about the
// change itself: this poste is stopping, or its database connection was
// lost (sleep/resume, PostgreSQL restarting, antivirus holding a file). The
// event must be applied again later, never skipped.
func transientApplyError(ctx context.Context, err error) bool {
	if err == nil {
		return false
	}
	if ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNABORTED) {
		return true
	}
	var connectErr *pgconn.ConnectError
	if errors.As(err, &connectErr) || pgconn.SafeToRetry(err) || pgconn.Timeout(err) {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case strings.HasPrefix(pgErr.Code, "08"), // connection exception
			pgErr.Code == "57P01", pgErr.Code == "57P02", pgErr.Code == "57P03", // shutdown, cannot connect now
			pgErr.Code == "40001", pgErr.Code == "40P01", // serialization failure, deadlock
			strings.HasPrefix(pgErr.Code, "53"): // insufficient resources (disk full, too many connections)
			return true
		}
		return false
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

// transientSyncError reports a session failure expected on any network:
// the relay unreachable (offline, sleep/resume, proxy hiccup, DNS), a relay
// 5xx or rate limit, the live channel dropped. The loop retries them quietly
// and surfaces them only when they last (see quietFailures).
func transientSyncError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, errLiveChannelClosed) {
		return true
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status >= 500 || apiErr.Status == 429 || apiErr.Code == "rate_limited"
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNABORTED) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	// Transport errors wrapped as text by lower layers (TLS, HTTP/3, WebSocket).
	text := err.Error()
	return strings.HasPrefix(text, "relais injoignable:") || strings.HasPrefix(text, "connexion temps réel:")
}

// quietFailures is how many transient failures in a row stay silent (state
// "connecting", no error text): about a minute of backoff.
const quietFailures = 5

// withJitter spreads a backoff over [d/2, d] so postes cut off together (a
// relay deploy, an office network back) do not reconnect in lockstep.
func withJitter(d time.Duration) time.Duration {
	if d <= time.Millisecond {
		return d
	}
	return d/2 + rand.N(d/2+1)
}
