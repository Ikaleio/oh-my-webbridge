//go:build !windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

// detach starts a background process in a session of its own, so it outlives
// the terminal that ran it. Its output goes to log.
func detach(name string, args, env []string, log *os.File) (*os.Process, error) {
	cmd := exec.Command(name, args...)
	cmd.Stdout = log
	cmd.Stderr = log
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd.Process, nil
}
