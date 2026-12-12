package usererr_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/usererr"
)

func english(t *testing.T, message string) {
	t.Helper()
	for _, raw := range []string{"no space left", "permission denied", "read-only file system", "no such file", "operation not permitted", "failed to connect", "dial tcp"} {
		if strings.Contains(strings.ToLower(message), raw) {
			t.Fatalf("raw English %q left in %q", raw, message)
		}
	}
}

func TestOSErrorsBecomeFrenchCausesKeepingTheContext(t *testing.T) {
	t.Parallel()
	cases := []struct {
		err  error
		want string
	}{
		{fmt.Errorf("sauvegarde: %w", &fs.PathError{Op: "open", Path: "/Volumes/X/a.paiebak", Err: syscall.ENOSPC}), "sauvegarde: " + usererr.DiskFull + " (/Volumes/X/a.paiebak)"},
		{fmt.Errorf("export PDF: %w", &fs.PathError{Op: "open", Path: "/x/b.pdf", Err: syscall.EACCES}), "export PDF: " + usererr.AccessDenied + " (/x/b.pdf)"},
		{fmt.Errorf("réglages: %w", &fs.PathError{Op: "mkdir", Path: "/ro", Err: syscall.EPERM}), "réglages: " + usererr.AccessDenied + " (/ro)"},
		{fmt.Errorf("export: %w", &fs.PathError{Op: "open", Path: "/ro/c", Err: syscall.EROFS}), "export: " + usererr.ReadOnly + " (/ro/c)"},
		{fmt.Errorf("modèle: %w", &fs.PathError{Op: "open", Path: "/nope", Err: syscall.ENOENT}), "modèle: " + usererr.NotFound + " (/nope)"},
		{fmt.Errorf("écriture: %w", os.NewSyscallError("write", syscall.ENOSPC)), "écriture: " + usererr.DiskFull},
		{fmt.Errorf("copie: %w", syscall.ENOSPC), "copie: " + usererr.DiskFull},
		// Text only (output of initdb / pg_dump, already flattened).
		{errors.New(`démarrage de la base PostgreSQL: initdb: could not create directory "/d/pgdata": Permission denied`), `démarrage de la base PostgreSQL: initdb: could not create directory "/d/pgdata": ` + usererr.AccessDenied},
		{errors.New("pg_dump: write failed: No space left on device"), "pg_dump: write failed: " + usererr.DiskFull},
		{errors.New("open C:\\x\\b.pdf: There is not enough space on the disk."), "open C:\\x\\b.pdf: " + usererr.DiskFull},
		{errors.New("open C:\\x\\b.pdf: Access is denied."), "open C:\\x\\b.pdf: " + usererr.AccessDenied},
		{fmt.Errorf("clôture: %w", &pgconn.PgError{Code: "53100", Message: "could not extend file: No space left on device"}), "base de données : " + usererr.DiskFull},
	}
	for _, c := range cases {
		got := usererr.Message(c.err)
		if got != c.want {
			t.Errorf("Message(%q)\n got %q\nwant %q", c.err, got, c.want)
		}
		english(t, got)
	}
}

func TestRealFileSystemErrorsAreTranslated(t *testing.T) {
	t.Parallel()
	_, err := os.Open(filepath.Join(t.TempDir(), "absent.pdf"))
	if got := usererr.Message(fmt.Errorf("aperçu: %w", err)); !strings.HasPrefix(got, "aperçu: "+usererr.NotFound+" (") {
		t.Fatalf("ENOENT: %q", got)
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		err := os.WriteFile(filepath.Join(dir, "x.paiebak"), []byte("x"), 0o600)
		got := usererr.Message(fmt.Errorf("sauvegarde: %w", err))
		if !strings.Contains(got, usererr.AccessDenied) {
			t.Fatalf("EACCES: %q", got)
		}
		english(t, got)
	}
}

func TestLostDatabaseConnectionsAreReportedInFrench(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close() // nothing listens any more: connection refused
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, connectErr := pgconn.Connect(ctx, fmt.Sprintf("postgres://u:p@127.0.0.1:%d/db?sslmode=disable&connect_timeout=2", port))
	if connectErr == nil {
		t.Fatal("connect succeeded")
	}
	for _, err := range []error{
		fmt.Errorf("lecture des salariés: %w", connectErr),
		&pgconn.PgError{Code: "57P01", Message: "terminating connection due to administrator command"},
		&pgconn.PgError{Code: "08006", Message: "connection failure"},
		errors.New("lecture: failed to connect to `user=paiemaroc database=paiemaroc`: 127.0.0.1:54329 (localhost): dial error: dial tcp 127.0.0.1:54329: connect: connection refused"),
		errors.New("conn closed"),
		usererr.Unreachable(errors.New("x")),
	} {
		if !usererr.IsDatabaseUnavailable(err) || usererr.Message(err) != usererr.Unavailable {
			t.Errorf("%q → %q", err, usererr.Message(err))
		}
	}
	wrapped := usererr.Friendly(fmt.Errorf("lecture: %w", connectErr))
	if !errors.Is(wrapped, connectErr) && !errors.As(wrapped, new(*pgconn.ConnectError)) {
		t.Fatal("Friendly must keep the cause reachable")
	}
}

func TestOtherErrorsAreLeftUntouched(t *testing.T) {
	t.Parallel()
	for _, err := range []error{
		errors.New("salarié introuvable: EMP-9"),
		&pgconn.PgError{Code: "23505", Message: "duplicate key value violates unique constraint"},
		// A relay / update network failure is not a database outage.
		fmt.Errorf("relais injoignable: %w", &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}),
	} {
		if usererr.IsDatabaseUnavailable(err) {
			t.Errorf("%q classified as database outage", err)
		}
		if got := usererr.Message(err); got != err.Error() {
			t.Errorf("Message(%q) = %q", err, got)
		}
		if usererr.Friendly(err) != err {
			t.Errorf("Friendly(%q) must return the same error", err)
		}
	}
	if usererr.Friendly(nil) != nil || usererr.Message(nil) != "" {
		t.Fatal("nil must stay nil")
	}
}
