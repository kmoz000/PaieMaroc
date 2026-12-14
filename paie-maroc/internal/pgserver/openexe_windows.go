//go:build windows

package pgserver

import (
	"os"

	"golang.org/x/sys/windows"
)

// openProgram opens a PostgreSQL program for reading the way the loader
// and pg_ctl's restricted process will: without FILE_FLAG_BACKUP_SEMANTICS.
// os.Open sets that flag, so an elevated administrator holding
// SeBackupPrivilege would read a file an antivirus or a deny rule blocks,
// and the check would pass while PostgreSQL itself is refused.
func openProgram(path string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(handle), path), nil
}
