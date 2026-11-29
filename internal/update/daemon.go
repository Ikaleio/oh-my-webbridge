package update

import (
	"context"
	"log/slog"
	"time"
)

// Interval between checks for new releases.
const Interval = 6 * time.Hour

// Daemon runs the checks of a running daemon.
type Daemon struct {
	Dir     string
	Exe     string
	Current string
	Mode    Mode
	URL     string
	// Idle reports whether no command is in flight, so a restart interrupts
	// no browser work.
	Idle func() bool
	// Restart ends this daemon so the installed binary takes over.
	Restart func()
	// FirstCheck is the delay before the first check of a daemon whose last
	// check is older than Interval.
	FirstCheck time.Duration
}

// Run checks for releases until ctx ends. A daemon that installed an update
// waits until it is idle, then restarts.
func (d Daemon) Run(ctx context.Context) {
	if d.Mode == Off {
		return
	}
	wait := d.FirstCheck
	if state, err := ReadState(d.Dir); err == nil && state.Current == d.Current {
		if next := time.Until(state.Checked.Add(Interval)); next > wait {
			wait = next
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = Interval
		if d.check(ctx) {
			d.restartWhenIdle(ctx)
			return
		}
	}
}

// check looks for a release and installs it when the mode allows. It
// reports whether a new binary replaced the running one.
func (d Daemon) check(ctx context.Context) bool {
	releases, err := Fetch(ctx, client(time.Minute), d.URL, d.Current)
	if err != nil {
		slog.Warn("check for updates", "error", err)
		return false
	}
	plan := Choose(d.Current, releases)
	state := FromPlan(plan, time.Now())
	installed := false
	if plan.Target != nil && d.Mode == Auto && !plan.Breaking {
		if reason := Managed(d.Exe); reason != "" {
			state.Error = "not replaced: " + reason
		} else if err := Install(ctx, plan.Target, d.Exe); err != nil {
			state.Error = err.Error()
			slog.Warn("install update", "version", plan.Target.Version, "error", err)
		} else {
			state.Installed = plan.Target.Version
			installed = true
			slog.Info("installed update", "version", plan.Target.Version)
		}
	}
	if err := WriteState(d.Dir, state); err != nil {
		slog.Warn("save update state", "error", err)
	}
	return installed
}

func (d Daemon) restartWhenIdle(ctx context.Context) {
	for !d.Idle() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
	d.Restart()
}
