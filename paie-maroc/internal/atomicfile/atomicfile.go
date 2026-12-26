// Package atomicfile replaces a file by a fully written temporary one.
package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// rename is os.Rename (tests simulate a locked target).
var rename = os.Rename

// sleep is time.Sleep (tests do not wait).
var sleep = time.Sleep

// Attempts and pauses: about 3 seconds in all, enough for an antivirus or
// indexer scan of a small file.
const (
	attempts  = 10
	firstWait = 20 * time.Millisecond
	maxWait   = 500 * time.Millisecond
)

// Replace renames from over to. On Windows a rename over a file another
// process holds open (antivirus, backup or search indexer, a reader of the
// same file) fails with « Accès refusé » or a sharing violation for a
// moment: the rename is retried with a growing pause before giving up. A
// missing source is not retried.
func Replace(from, to string) error {
	wait := firstWait
	var err error
	for attempt := 0; attempt < attempts; attempt++ {
		if err = rename(from, to); err == nil {
			return nil
		}
		if _, statErr := os.Lstat(from); errors.Is(statErr, fs.ErrNotExist) {
			return err
		}
		if attempt < attempts-1 {
			sleep(wait)
			wait = min(wait*2, maxWait)
		}
	}
	return err
}

// WriteFile writes data to path through a temporary file in the same folder
// and Replace, so a crash, a full disk or an antivirus lock never leaves a
// half-written export where the user expects a complete one; an existing
// file is only replaced once the new content is fully on disk.
func WriteFile(path string, data []byte, perm fs.FileMode) (err error) {
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(name)
		}
	}()
	if _, err = temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err = temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	if err = os.Chmod(name, perm); err != nil {
		return err
	}
	return Replace(name, path)
}
