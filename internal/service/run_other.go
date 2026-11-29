//go:build !windows

package service

import "errors"

var errWindowsOnly = errors.New("the Run key exists only on Windows")

func setRunValue(string) error { return errWindowsOnly }
func deleteRunValue() error    { return errWindowsOnly }
