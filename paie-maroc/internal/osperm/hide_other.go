//go:build !windows

package osperm

import "os/exec"

func hideWindow(*exec.Cmd) {}
