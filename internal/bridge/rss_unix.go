//go:build !windows

package bridge

import (
	"runtime"
	"syscall"
)

// peakRSS is the largest resident set of the daemon in bytes, or 0 when the
// system does not report it. Linux reports kilobytes and macOS bytes.
func peakRSS() int64 {
	var usage syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &usage) != nil {
		return 0
	}
	if runtime.GOOS == "linux" {
		return int64(usage.Maxrss) * 1024
	}
	return int64(usage.Maxrss)
}
