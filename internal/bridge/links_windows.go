//go:build windows

package bridge

import "syscall"

// noHardLinks are the errors of CreateHardLink on a volume without hard links,
// such as FAT32 or exFAT, or across volumes (winerror.h).
var noHardLinks = []syscall.Errno{
	1,  // ERROR_INVALID_FUNCTION
	17, // ERROR_NOT_SAME_DEVICE
	50, // ERROR_NOT_SUPPORTED
}
