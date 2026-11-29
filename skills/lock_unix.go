//go:build !windows

package skills

import (
	"os"
	"syscall"
)

// lockParent takes an advisory lock on the directory that holds the Skill.
// Closing the directory releases it.
func lockParent(parent string) (func(), error) {
	dir, err := os.Open(parent)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		dir.Close()
		return nil, err
	}
	return func() { dir.Close() }, nil
}
