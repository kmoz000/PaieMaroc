//go:build windows

package osperm

import (
	"os/exec"
	"syscall"
)

// hideWindow prevents a console window from flashing for netsh / PowerShell.
func hideWindow(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
