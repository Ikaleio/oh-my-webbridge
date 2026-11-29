//go:build windows

package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	createMutex         = kernel32.NewProc("CreateMutexW")
	releaseMutex        = kernel32.NewProc("ReleaseMutex")
	waitForSingleObject = kernel32.NewProc("WaitForSingleObject")
)

// WaitForSingleObject results from WinBase.h.
const (
	waitObject0   = 0x00000000
	waitAbandoned = 0x00000080
	infinite      = 0xFFFFFFFF
)

// lockParent takes a named mutex of this user session for the directory that
// holds the Skill. Windows cannot lock a directory handle, and a named mutex
// leaves no file behind. A mutex belongs to the thread that acquired it, so
// the calling goroutine stays on that thread until it unlocks.
func lockParent(parent string) (func(), error) {
	abs, err := filepath.Abs(parent)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(abs))))
	name, err := syscall.UTF16PtrFromString(`Local\oh-my-webbridge-skill-` + hex.EncodeToString(sum[:16]))
	if err != nil {
		return nil, err
	}
	runtime.LockOSThread()
	handle, _, callErr := createMutex.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if handle == 0 {
		runtime.UnlockOSThread()
		return nil, callErr
	}
	// An abandoned mutex was held by a process that exited; this thread now
	// owns it.
	if result, _, callErr := waitForSingleObject.Call(handle, infinite); result != waitObject0 && result != waitAbandoned {
		syscall.CloseHandle(syscall.Handle(handle))
		runtime.UnlockOSThread()
		return nil, callErr
	}
	return func() {
		releaseMutex.Call(handle)
		syscall.CloseHandle(syscall.Handle(handle))
		runtime.UnlockOSThread()
	}, nil
}
