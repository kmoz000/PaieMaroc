package pgserver

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Health states of a watched cluster.
const (
	HealthOK         = "ok"
	HealthRestarting = "restarting"
	HealthDown       = "down"
)

// Health is the watchdog's view of the cluster, shown in Paramètres › Base de
// données. Messages are French.
type Health struct {
	State       string `json:"state"`
	Message     string `json:"message"`
	Restarts    int    `json:"restarts"`
	LastRestart string `json:"lastRestart,omitempty"`
	LastError   string `json:"lastError,omitempty"`
	NextAttempt string `json:"nextAttempt,omitempty"`
}

// WatchConfig tunes Watch. Zero values get the defaults.
type WatchConfig struct {
	// Interval between two health checks while the cluster answers (3 s).
	Interval time.Duration
	// MinBackoff / MaxBackoff bound the delay between failed restarts (2 s, 2 min).
	MinBackoff, MaxBackoff time.Duration
	// Check probes the cluster (default: a fresh connection, Server.Ping).
	Check func(context.Context) error
	// OnChange receives every new Health (may be nil).
	OnChange func(Health)
}

// Watchdog restarts the cluster when it dies while the app runs.
type Watchdog struct {
	server *Server
	cfg    WatchConfig
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	health Health
}

// Watch starts a watchdog until ctx ends or Stop is called. In process mode it
// runs pg_ctl start again; in service mode it asks the OS service to start
// (launchctl kickstart / sc start), never through an elevation prompt, with an
// exponential back-off between failed attempts.
func (server *Server) Watch(ctx context.Context, cfg WatchConfig) *Watchdog {
	if cfg.Interval <= 0 {
		cfg.Interval = 3 * time.Second
	}
	if cfg.MinBackoff <= 0 {
		cfg.MinBackoff = 2 * time.Second
	}
	if cfg.MaxBackoff < cfg.MinBackoff {
		cfg.MaxBackoff = max(2*time.Minute, cfg.MinBackoff)
	}
	if cfg.Check == nil {
		cfg.Check = server.Ping
	}
	ctx, cancel := context.WithCancel(ctx)
	watchdog := &Watchdog{server: server, cfg: cfg, cancel: cancel, done: make(chan struct{}),
		health: Health{State: HealthOK, Message: "PostgreSQL répond."}}
	go watchdog.loop(ctx)
	return watchdog
}

// Health returns the current state.
func (w *Watchdog) Health() Health {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.health
}

// Stop ends the watchdog and waits for it (an attempt in progress is cancelled).
func (w *Watchdog) Stop() {
	w.cancel()
	<-w.done
}

func (w *Watchdog) set(fn func(*Health)) {
	w.mu.Lock()
	fn(&w.health)
	health := w.health
	w.mu.Unlock()
	if w.cfg.OnChange != nil {
		w.cfg.OnChange(health)
	}
}

func (w *Watchdog) loop(ctx context.Context) {
	defer close(w.done)
	backoff := w.cfg.MinBackoff
	wait := w.cfg.Interval
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = w.cfg.Interval
		if w.check(ctx) == nil {
			if w.Health().State != HealthOK {
				w.set(func(h *Health) {
					h.State, h.Message, h.NextAttempt = HealthOK, "PostgreSQL répond.", ""
				})
			}
			backoff = w.cfg.MinBackoff
			continue
		}
		// A query error is not an outage: confirm with a fresh connection.
		if w.cfg.Check != nil && w.server.Ping(ctx) == nil {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		w.set(func(h *Health) {
			h.State, h.Message, h.NextAttempt = HealthRestarting, "PostgreSQL ne répond plus : redémarrage en cours…", ""
		})
		err := w.server.Restart(ctx)
		if err == nil {
			err = w.server.waitReady(ctx, 30*time.Second)
		}
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			w.set(func(h *Health) {
				h.State, h.Message, h.LastError, h.NextAttempt = HealthOK, "PostgreSQL a été redémarré automatiquement.", "", ""
				h.Restarts++
				h.LastRestart = time.Now().Format(time.RFC3339)
			})
			backoff = w.cfg.MinBackoff
			continue
		}
		wait = backoff
		next := time.Now().Add(wait)
		w.set(func(h *Health) {
			h.State = HealthDown
			h.Message = fmt.Sprintf("PostgreSQL est arrêté ; nouvel essai à %s.", next.Format("15:04:05"))
			h.LastError = err.Error()
			h.NextAttempt = next.Format(time.RFC3339)
		})
		backoff = min(2*backoff, w.cfg.MaxBackoff)
	}
}

func (w *Watchdog) check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return w.cfg.Check(ctx)
}

// Ping opens and closes a connection to the cluster.
func (server *Server) Ping(ctx context.Context) error { return server.ping(ctx) }

// usesService reports whether an OS service supervises the cluster.
func (server *Server) usesService() bool {
	return server.cfg.Mode == ModeService && server.Supervisor != "processus en arrière-plan"
}

// Restart starts the cluster again after it stopped: through the OS service
// in service mode (no elevation), with pg_ctl otherwise. The error is French.
func (server *Server) Restart(ctx context.Context) error {
	if server.usesService() {
		err := server.kickService(ctx)
		if err == nil || !canStartWithPgCtl {
			if err != nil {
				return fmt.Errorf("le service %s n'a pas pu être relancé (%v)", server.serviceName(), err)
			}
			return nil
		}
		server.logf("Service PostgreSQL non relancé (%v), démarrage en arrière-plan.", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	out, err := server.run(ctx, server.tool("pg_ctl"), "-D", server.data, "-l", filepath.Join(server.cfg.Root, "postgres.log"), "-w", "-t", "30", "start")
	if err != nil {
		return fmt.Errorf("redémarrage de PostgreSQL impossible : %s", restartReason(out, err))
	}
	return nil
}

// restartReason keeps the last meaningful pg_ctl line, untranslated details
// aside (they are logged, the UI shows the French summary).
func restartReason(out string, err error) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		switch {
		case line == "":
			continue
		case strings.Contains(line, "shared memory block is still in use"):
			return "d'anciens processus PostgreSQL se terminent encore"
		case strings.Contains(line, "Address already in use"), strings.Contains(line, "could not bind"):
			return "le port est occupé par un autre programme"
		case strings.Contains(line, "No space left"):
			return "disque plein"
		case strings.Contains(line, "Permission denied"):
			return "accès refusé au dossier des données"
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "délai dépassé"
	}
	return "voir postgres.log"
}
