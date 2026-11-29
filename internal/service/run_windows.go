//go:build windows

package service

import (
	"errors"
	"syscall"
	"unsafe"
)

// The login entry is a value under the user's Run key, which needs no
// administrator rights.
const (
	runKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValue = "oh-my-webbridge"
	// REG_EXPAND_SZ from winnt.h: Windows expands %SystemRoot% when it runs
	// the entry.
	regExpandSZ = 2
)

var (
	advapi32        = syscall.NewLazyDLL("advapi32.dll")
	regCreateKeyEx  = advapi32.NewProc("RegCreateKeyExW")
	regSetValueEx   = advapi32.NewProc("RegSetValueExW")
	regDeleteValue  = advapi32.NewProc("RegDeleteValueW")
	errNotInstalled = errors.New("no login entry named oh-my-webbridge is in the Run key of this user")
)

func openRunKey() (syscall.Handle, error) {
	var key syscall.Handle
	path, err := syscall.UTF16PtrFromString(runKey)
	if err != nil {
		return 0, err
	}
	status, _, _ := regCreateKeyEx.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(path)), 0, 0, 0, uintptr(syscall.KEY_SET_VALUE), 0, uintptr(unsafe.Pointer(&key)), 0)
	if status != 0 {
		return 0, syscall.Errno(status)
	}
	return key, nil
}

func setRunValue(command string) error {
	key, err := openRunKey()
	if err != nil {
		return err
	}
	defer syscall.RegCloseKey(key)
	name, err := syscall.UTF16PtrFromString(runValue)
	if err != nil {
		return err
	}
	data, err := syscall.UTF16FromString(command)
	if err != nil {
		return err
	}
	status, _, _ := regSetValueEx.Call(uintptr(key), uintptr(unsafe.Pointer(name)), 0, regExpandSZ, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)*2))
	if status != 0 {
		return syscall.Errno(status)
	}
	return nil
}

func deleteRunValue() error {
	key, err := openRunKey()
	if err != nil {
		return err
	}
	defer syscall.RegCloseKey(key)
	name, err := syscall.UTF16PtrFromString(runValue)
	if err != nil {
		return err
	}
	status, _, _ := regDeleteValue.Call(uintptr(key), uintptr(unsafe.Pointer(name)))
	if syscall.Errno(status) == syscall.ERROR_FILE_NOT_FOUND {
		return errNotInstalled
	}
	if status != 0 {
		return syscall.Errno(status)
	}
	return nil
}
