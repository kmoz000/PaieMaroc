// Package usererr turns errors returned to the UI into French messages: lost
// database connections and common OS failures (disk full, access denied,
// read-only volume, missing file) never reach users as raw English driver or
// system text. It is applied once, at the Wails binding boundary.
package usererr

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"syscall"

	"github.com/jackc/pgx/v5/pgconn"
)

// Unavailable is shown while PostgreSQL cannot be reached (the watchdog
// restarts it in the background).
const Unavailable = "Base de données indisponible — nouvel essai en cours, réessayez dans quelques secondes."

// French causes for the common OS failures.
const (
	DiskFull     = "disque plein : libérez de l'espace ou choisissez un autre emplacement"
	AccessDenied = "accès refusé : vérifiez les droits sur ce dossier ou choisissez un autre emplacement"
	ReadOnly     = "support en lecture seule : choisissez un emplacement modifiable"
	NotFound     = "fichier ou dossier introuvable"
)

// ErrDatabaseUnavailable wraps a connection failure (errors.Is-able).
var ErrDatabaseUnavailable = errors.New(Unavailable)

type unavailableError struct{ cause error }

func (e unavailableError) Error() string        { return Unavailable }
func (e unavailableError) Unwrap() []error      { return []error{ErrDatabaseUnavailable, e.cause} }
func (e unavailableError) Is(target error) bool { return target == ErrDatabaseUnavailable }

// Unreachable wraps err in the French "base indisponible" error.
func Unreachable(err error) error {
	if err == nil {
		return nil
	}
	return unavailableError{cause: err}
}

// IsDatabaseUnavailable reports a lost or refused PostgreSQL connection (as
// opposed to a query error such as a missing row or a constraint).
func IsDatabaseUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrDatabaseUnavailable) || errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) {
		return true
	}
	var connectErr *pgconn.ConnectError
	if errors.As(err, &connectErr) {
		return true
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		// Class 08 (connection exception), 57P01-03 (shutdown, crash recovery, starting up).
		return strings.HasPrefix(pgErr.Code, "08") || pgErr.Code == "57P01" || pgErr.Code == "57P02" || pgErr.Code == "57P03"
	}
	// Generic network errors are NOT matched: relay and update failures must
	// keep their own messages. Only pgx / PostgreSQL wording counts.
	return connectionText.MatchString(err.Error())
}

var connectionText = regexp.MustCompile(`(?i)failed to connect to ` + "`" + `|conn closed|failed to (receive|write|send) (message|startup message)|server closed the connection unexpectedly|terminating connection due to (administrator command|unexpected postmaster exit|crash of another server process)|the database system is (starting up|shutting down|in recovery mode)|\(SQLSTATE 08[0-9A-Z]{3}\)|\(SQLSTATE 57P0[123]\)`)

// Message is the text shown to users for err: French for connection and OS
// failures, unchanged otherwise.
func Message(err error) string {
	if err == nil {
		return ""
	}
	if IsDatabaseUnavailable(err) {
		return Unavailable
	}
	return translateOS(err)
}

// Friendly returns err with a French message (nil stays nil). errors.Is / As
// still reach the original error.
func Friendly(err error) error {
	if err == nil {
		return nil
	}
	message := Message(err)
	if message == err.Error() {
		return err
	}
	return &friendlyError{message: message, cause: err}
}

type friendlyError struct {
	message string
	cause   error
}

func (e *friendlyError) Error() string { return e.message }
func (e *friendlyError) Unwrap() error { return e.cause }

// osCause maps an errno to its French cause ("" when not a common failure).
func osCause(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return "" // server-side: only its text can be translated
	}
	switch {
	case isDiskFull(err):
		return DiskFull
	case isReadOnly(err):
		return ReadOnly
	case errors.Is(err, fs.ErrPermission):
		return AccessDenied
	case errors.Is(err, fs.ErrNotExist):
		return NotFound
	}
	return ""
}

// English causes as printed by Go (Unix strerror), PostgreSQL tools and Windows.
var textCauses = []struct {
	pattern *regexp.Regexp
	french  string
}{
	{regexp.MustCompile(`(?i)no space left on device|disk quota exceeded|there is not enough space on the disk\.?|the disk is full\.?|could not extend file`), DiskFull},
	{regexp.MustCompile(`(?i)read-only file system|the media is write protected\.?`), ReadOnly},
	{regexp.MustCompile(`(?i)permission denied|operation not permitted|access is denied\.?`), AccessDenied},
	{regexp.MustCompile(`(?i)no such file or directory|the system cannot find the (file|path) specified\.?`), NotFound},
}

func translateOS(err error) string {
	message := err.Error()
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "53100" {
		return "base de données : " + DiskFull
	}
	if french := osCause(err); french != "" {
		// Rewrite the Go wrapper ("open /x: no space left on device") as
		// "<cause> (/x)", keeping the French context before it.
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) && strings.Contains(message, pathErr.Error()) {
			return strings.Replace(message, pathErr.Error(), french+" ("+pathErr.Path+")", 1)
		}
		var linkErr *os.LinkError
		if errors.As(err, &linkErr) && strings.Contains(message, linkErr.Error()) {
			return strings.Replace(message, linkErr.Error(), french+" ("+linkErr.New+")", 1)
		}
		var sysErr *os.SyscallError
		if errors.As(err, &sysErr) && strings.Contains(message, sysErr.Error()) {
			return strings.Replace(message, sysErr.Error(), french, 1)
		}
		var errno syscall.Errno
		if errors.As(err, &errno) && strings.Contains(message, errno.Error()) {
			return strings.Replace(message, errno.Error(), french, 1)
		}
	}
	for _, cause := range textCauses {
		if cause.pattern.MatchString(message) {
			message = cause.pattern.ReplaceAllLiteralString(message, cause.french)
		}
	}
	return message
}
