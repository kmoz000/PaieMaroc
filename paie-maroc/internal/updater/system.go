package updater

import (
	"os/exec"
	"path/filepath"
	"runtime"
)

// OSSystem returns the real Launch / VerifyBundle implementations.
func OSSystem() System {
	return System{
		Launch: func(target string) error {
			var command *exec.Cmd
			if runtime.GOOS == "darwin" {
				// -n: a new instance even though this one is still running.
				command = exec.Command("/usr/bin/open", "-n", target)
				return command.Run()
			}
			command = exec.Command(target)
			command.Dir = filepath.Dir(target)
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

type commandError struct {
	err    error
	output string
}

func (e *commandError) Error() string { return e.err.Error() + ": " + e.output }
