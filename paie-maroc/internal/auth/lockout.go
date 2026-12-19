package auth

import (
	"errors"
	"fmt"
	"time"
)

// ErrTooManyAttempts is matched (errors.Is) by every *LockedError.
var ErrTooManyAttempts = errors.New("trop de tentatives de connexion")

// LockedError refuses a login while its username (or every login, after a
// burst of failures across accounts) is temporarily locked. It is returned the
// same way for known and unknown usernames, so it reveals nothing about which
// accounts exist.
type LockedError struct {
	// Wait is the time left before the next attempt is accepted.
	Wait time.Duration
	// Started is true when this failure is the one that started the lock.
	Started bool
}

func (e *LockedError) Error() string {
	return ErrTooManyAttempts.Error() + " : réessayez dans " + FormatWait(e.Wait)
}

func (e *LockedError) Is(target error) bool { return target == ErrTooManyAttempts }

// FormatWait renders a wait in French, rounded up to the second:
// « 45 s », « 2 min 05 s », « 15 min ». The login screen parses this form.
func FormatWait(wait time.Duration) string {
	seconds := int((wait + time.Second - 1) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	if seconds < 60 {
		return fmt.Sprintf("%d s", seconds)
	}
	if seconds%60 == 0 {
		return fmt.Sprintf("%d min", seconds/60)
	}
	return fmt.Sprintf("%d min %02d s", seconds/60, seconds%60)
}
