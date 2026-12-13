package updater

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
)

// ParentPidEnv is set on a process launched by the updater: the new version
// waits (WaitForParent) until the version that launched it has exited, so
// both never share the WebView2 profile, the database start or the files of
// the installation.
const ParentPidEnv = "RADEXPAIERH_UPDATE_PARENT_PID"

// OSSystem returns the real Launch / VerifyBundle implementations.
func OSSystem() System {
	return System{
		Launch: func(target string) error {
			var command *exec.Cmd
			if runtime.GOOS == "darwin" {
				// -n: a new instance even though this one is still running.
				// (No --env: unknown to older macOS versions.)
				command = exec.Command("/usr/bin/open", "-n", target)
				return command.Run()
			}
			command = exec.Command(target)
			command.Dir = filepath.Dir(target)
			command.Env = append(os.Environ(), ParentPidEnv+"="+strconv.Itoa(os.Getpid()))
			if err := command.Start(); err != nil {
				return err
			}
			return command.Process.Release()
		},
		VerifyBundle: func(bundle string) error {
			if runtime.GOOS != "darwin" {
				return nil
			}
			output, err := exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", bundle).CombinedOutput()
			if err != nil {
				return &commandError{err: err, output: string(output)}
			}
			return nil
		},
	}
}

// stripDownloadMark removes a Mark-of-the-Web (Zone.Identifier stream) from
// a staged executable. The updater writes the file itself, so none is
// expected; a security product adding one would make SmartScreen block the
// relaunch.
func stripDownloadMark(path string) {
	if runtime.GOOS == "windows" {
		_ = os.Remove(path + ":Zone.Identifier")
	}
}

type commandError struct {
	err    error
	output string
}

func (e *commandError) Error() string { return e.err.Error() + ": " + e.output }
