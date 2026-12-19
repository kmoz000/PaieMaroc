package store

import "time"

// SetLoginClockForTest makes the login throttle of s read time from clock.
func SetLoginClockForTest(s *Store, clock func() time.Time) { loginClocks.Store(s, clock) }
