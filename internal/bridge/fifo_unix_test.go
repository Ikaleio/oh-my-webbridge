//go:build !windows

package bridge

import (
	"syscall"
	"testing"
)

// makeFIFO creates a named pipe at path and returns path.
func makeFIFO(t *testing.T, path string) string {
	t.Helper()
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
