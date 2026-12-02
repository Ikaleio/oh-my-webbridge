package update

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Interval between checks for new releases.
const Interval = 6 * time.Hour

// Daemon runs the checks of a running daemon.
type Daemon struct {
	Dir        string
	Exe        string
	Current    string
	Mode       Mode
	URL        string
	FiltersURL string
	// Idle reports whether no command is in flight, so a restart interrupts
	// no browser work.
	Idle func() bool
	// Restart ends this daemon so the installed binary takes over.
	Restart func()
	// FirstCheck is the delay before the first check of a daemon whose last
	// check is older than Interval.
	FirstCheck time.Duration
	// Trigger wakes the periodic check loop early (for example on SIGHUP).
	Trigger <-chan struct{}
	// FiltersEnabled reports whether adblock filter list downloads are enabled.
	FiltersEnabled func() bool
	// OnFilters is called when a new verified filters.bin is saved.
	OnFilters func(sha256 string, data []byte)
}

// Controller serializes scheduled, signal-triggered, and HTTP-triggered update
// and filter checks for a running daemon.
type Controller struct {
	d  Daemon
	mu sync.Mutex
}

// NewController wraps d with concurrency protection for manual triggers.
func NewController(d Daemon) *Controller {
	return &Controller{d: d}
}

// Run checks for releases and filter updates until ctx ends. A daemon that
// installed an update waits until it is idle, then restarts.
func (d Daemon) Run(ctx context.Context) {
	NewController(d).Run(ctx)
}

// Run executes the periodic update loop on Controller until ctx ends.
func (c *Controller) Run(ctx context.Context) {
	if c.d.Mode == Off {
		return
	}
	wait := c.d.FirstCheck
	if state, err := ReadState(c.d.Dir); err == nil && state.Current == c.d.Current {
		if next := time.Until(state.Checked.Add(Interval)); next > wait {
			wait = next
		}
	}
	for {
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-c.d.Trigger:
			timer.Stop()
		}
		wait = Interval
		if c.d.FiltersEnabled != nil && c.d.FiltersEnabled() {
			_, _, _ = c.CheckFiltersNow(ctx)
		}
		if _, installed, _ := c.CheckUpdateNow(ctx, ctx); installed {
			return
		}
	}
}

// CheckUpdateNow runs one serialized release check using reqCtx. If a new binary
// was installed, it waits for idle on daemonCtx before calling Restart.
func (c *Controller) CheckUpdateNow(reqCtx, daemonCtx context.Context) (State, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	state, installed, err := c.d.checkWithState(reqCtx)
	if installed {
		go c.d.restartWhenIdle(daemonCtx)
	}
	return state, installed, err
}

// CheckFiltersNow checks for a newer verified filters.bin and notifies OnFilters
// when a new payload is cached.
func (c *Controller) CheckFiltersNow(ctx context.Context) (FilterState, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.d.Dir == "" {
		return FilterState{}, false, nil
	}
	_, curState, hasCached, cacheErr := ReadCachedFilters(c.d.Dir)
	currentSHA := curState.SHA256
	if !hasCached || cacheErr != nil {
		currentSHA = ""
	}
	data, ver, src, _, updated, err := FetchLatestFilters(
		ctx,
		client(time.Minute),
		c.d.URL,
		c.d.FiltersURL,
		c.d.Current,
		currentSHA,
	)
	if err != nil {
		slog.Warn("check for filter updates", "error", err)
		curState.Checked = time.Now().UTC()
		curState.Error = err.Error()
		_ = WriteFilterState(c.d.Dir, curState)
		return curState, false, err
	}
	if !updated {
		if hasCached {
			curState.Checked = time.Now().UTC()
			curState.Error = ""
			_ = WriteFilterState(c.d.Dir, curState)
		}
		return curState, false, nil
	}
	saved, err := SaveCachedFilters(c.d.Dir, data, ver, src, time.Now())
	if err != nil {
		slog.Warn("save cached filters", "error", err)
		return curState, false, err
	}
	slog.Info("updated cached filters", "sha256", saved.SHA256, "source", src)
	if c.d.OnFilters != nil {
		c.d.OnFilters(saved.SHA256, data)
	}
	return saved, true, nil
}

// check looks for a release and installs it when the mode allows. It
// reports whether a new binary replaced the running one.
func (d Daemon) check(ctx context.Context) bool {
	_, installed, _ := d.checkWithState(ctx)
	return installed
}

func (d Daemon) checkWithState(ctx context.Context) (State, bool, error) {
	releases, err := Fetch(ctx, client(time.Minute), d.URL, d.Current)
	if err != nil {
		slog.Warn("check for updates", "error", err)
		return State{}, false, err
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
	return state, installed, nil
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
