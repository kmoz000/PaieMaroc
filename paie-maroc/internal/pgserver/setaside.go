package pgserver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// SetAsidePrefix names the folders SetAside moves a broken cluster to
// (<root>/base-mise-de-cote-<date>). Nothing in this package ever deletes them.
const SetAsidePrefix = "base-mise-de-cote-"

// SetAside is the first step of « Mettre la base de côté et restaurer le
// dernier snapshot » (start-up error screen, explicit confirmation only): it
// stops this cluster's own server — its launchd agent first (service mode,
// macOS), then pg_ctl on this data folder, then this installation's own
// processes by force — and MOVES pgdata to <root>/base-mise-de-cote-<stamp>
// with a copy of its credentials. Nothing is deleted; when a server still
// runs, the binaries are unusable, the volume lacks room for a new cluster
// plus restore (initdb + restoreBytes) or the move fails, nothing is moved.
// A missing or empty pgdata (an earlier rescue stopped after its move) has
// nothing to set aside: "" and no error. The next Ensure initialises a fresh
// cluster in place.
func SetAside(ctx context.Context, cfg Config, stamp string, restoreBytes uint64) (string, error) {
	if cfg.Root == "" {
		return "", errors.New("pgserver: Root requis")
	}
	if len(cfg.Root) > longRootLimit {
		if short := shortPath(cfg.Root); short != "" && len(short) < len(cfg.Root) {
			cfg.Root = short
		}
	}
	server := &Server{cfg: cfg, data: filepath.Join(cfg.Root, "pgdata")}
	entries, err := os.ReadDir(server.data)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && len(entries) == 0) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("pgserver: dossier de la base illisible (%s), rien n'a été déplacé : %w", server.data, err)
	}
	bin, err := server.binaries()
	if err == nil {
		err = verifyBinaries(bin)
	}
	if err != nil {
		return "", fmt.Errorf("pgserver: programmes PostgreSQL inutilisables (%v) ; rien n'a été déplacé : réparez d'abord l'installation", err)
	}
	server.bin = bin
	if err := server.checkSpace(cfg.Root, initdbSpace+restoreBytes); err != nil {
		return "", fmt.Errorf("%w ; rien n'a été déplacé", err)
	}
	wait := cfg.LockWait
	if wait <= 0 {
		wait = 30 * time.Second
	}
	unlock, err := lockRoot(cfg.Root, wait)
	if err != nil {
		return "", err
	}
	defer unlock()
	if cfg.Mode == ModeService {
		server.stopAgent(ctx)
	}
	if creds, _, err := readCredentialsFile(server.credentialsPath()); err == nil {
		server.creds = creds
	}
	if err := server.stopForSetAside(ctx); err != nil {
		return "", err
	}
	aside := uniquePath(filepath.Join(cfg.Root, SetAsidePrefix+stamp))
	if err := retry(5, time.Second, func() error { return os.Rename(server.data, aside) }); err != nil {
		return "", fmt.Errorf("pgserver: la base n'a pas pu être mise de côté (%v) ; rien n'a été déplacé", err)
	}
	// initdb writes new credentials: the old ones stay with their cluster.
	if raw, err := os.ReadFile(server.credentialsPath()); err == nil {
		if err := os.WriteFile(filepath.Join(aside, "pg-credentials.json"), raw, 0o600); err != nil {
			server.logf("Identifiants de la base mise de côté non copiés : %v", err)
		}
	}
	server.journal("Base de données mise de côté dans %s (rien n'a été supprimé).", aside)
	return aside, nil
}

// stopForSetAside stops the server of this data folder only: pg_ctl stop
// (fast, then immediate), then the processes running this installation's
// binaries. It fails while a postmaster of this folder is still alive.
func (server *Server) stopForSetAside(ctx context.Context) error {
	if pid, _, _ := pidFile(server.data); pid <= 0 {
		return nil
	}
	if server.bin != "" {
		for _, mode := range []string{"fast", "immediate"} {
			if !server.setAsideRunning() {
				break
			}
			stopCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
			_, _ = server.run(stopCtx, server.tool("pg_ctl"), "-D", server.data, "-m", mode, "-w", "-t", "30", "stop")
			cancel()
		}
	}
	if server.setAsideRunning() {
		if procs, ok := server.ownProcs(); ok && len(procs) > 0 {
			server.journal("%d processus PostgreSQL de cette installation arrêtés de force avant la mise de côté.", len(procs))
			server.killAll(procs)
			if err := server.waitGone(ctx, 15*time.Second); err != nil {
				return err
			}
		} else if pid, _, _ := pidFile(server.data); !ok && pid > 0 && server.bin != "" {
			// No process list (macOS, Linux): the postmaster pg_ctl status
			// confirmed as this folder's; its children exit with it.
			server.journal("PostgreSQL (pid %d) de cette base arrêté de force avant la mise de côté.", pid)
			if err := server.killProc(pid); err != nil {
				server.logf("Arrêt du processus %d impossible : %v", pid, err)
			}
			for deadline := time.Now().Add(15 * time.Second); server.setAsideRunning() && time.Now().Before(deadline); {
				time.Sleep(200 * time.Millisecond)
			}
		}
	}
	if server.setAsideRunning() {
		pid, _, _ := pidFile(server.data)
		return fmt.Errorf("pgserver: PostgreSQL (pid %d) tourne encore sur %s ; rien n'a été déplacé", pid, server.data)
	}
	return nil
}

// setAsideRunning: postmaster.pid names a live server. pg_ctl status applies
// PostgreSQL's own check (pid reused by another program); without binaries
// the pid alone decides.
func (server *Server) setAsideRunning() bool {
	pid, _, _ := pidFile(server.data)
	if pid <= 0 {
		return false
	}
	alive := server.cfg.Alive
	if alive == nil {
		alive = processAlive
	}
	if !alive(pid) {
		return false
	}
	if server.bin == "" {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := server.run(ctx, server.tool("pg_ctl"), "status", "-D", server.data)
	return err == nil
}
