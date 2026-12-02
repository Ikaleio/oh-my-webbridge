//go:build !windows

package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// watchReloadSignal listens for SIGHUP and wakes the daemon update controller.
func watchReloadSignal(ctx context.Context, trigger chan<- struct{}) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGHUP)
	go func() {
		defer signal.Stop(ch)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ch:
				select {
				case trigger <- struct{}{}:
				default:
				}
			}
		}
	}()
}
