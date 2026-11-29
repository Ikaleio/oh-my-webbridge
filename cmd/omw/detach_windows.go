//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// Process creation flags from the Windows SDK (WinBase.h).
const (
	detachedProcess        = 0x00000008
	createNewProcessGroup  = 0x00000200
	createBreakawayFromJob = 0x01000000
)

// detach starts a background process without a console window. It leaves the
// job object of the calling terminal, so closing that terminal or the SSH
// session that ran omw start does not end the daemon. A job that forbids
// breakaway makes CreateProcess fail with access denied; the process then
// starts inside that job. Its output goes to log.
func detach(name string, args, env []string, log *os.File) (*os.Process, error) {
	launch := func(flags uint32) (*os.Process, error) {
		cmd := exec.Command(name, args...)
		cmd.Stdout = log
		cmd.Stderr = log
		cmd.Env = env
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags, HideWindow: true}
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		return cmd.Process, nil
	}
	process, err := launch(detachedProcess | createNewProcessGroup | createBreakawayFromJob)
	if errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		return launch(detachedProcess | createNewProcessGroup)
	}
	return process, err
}
