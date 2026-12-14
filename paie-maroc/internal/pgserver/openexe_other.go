//go:build !windows

package pgserver

import "os"

// openProgram opens a PostgreSQL program for reading.
func openProgram(path string) (*os.File, error) { return os.Open(path) }
