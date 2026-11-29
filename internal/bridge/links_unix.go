//go:build !windows

package bridge

import "syscall"

// noHardLinks are the errors of a link on a file system without hard links:
// EPERM on Linux, ENOTSUP or EOPNOTSUPP on macOS, and EXDEV across mounts.
var noHardLinks = []syscall.Errno{syscall.EPERM, syscall.ENOTSUP, syscall.EOPNOTSUPP, syscall.EXDEV}
