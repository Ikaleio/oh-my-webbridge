//go:build windows

package bridge

import "testing"

// makeFIFO returns "": Windows has no named pipes in the file system.
func makeFIFO(*testing.T, string) string { return "" }
