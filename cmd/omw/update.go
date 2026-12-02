package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/oh-my-webbridge/oh-my-webbridge/internal/bridge"
	"github.com/oh-my-webbridge/oh-my-webbridge/internal/config"
	"github.com/oh-my-webbridge/oh-my-webbridge/internal/update"
)

// restartCode is the exit status of a daemon that a service manager restarts
// after an update (EX_TEMPFAIL). launchd restarts the job on every exit and
// systemd on a failure status.
const restartCode = 75

func updateMode(c config.Config) (update.Mode, error) {
	return update.ParseMode(os.Getenv("OMW_UPDATE"), c.Update)
}

// updateURL is the release list, which OMW_UPDATE_URL replaces for a mirror
// in the format of the GitHub releases API.
func updateURL() string {
	if url := os.Getenv("OMW_UPDATE_URL"); url != "" {
		return url
	}
	return update.DefaultURL
}

func filtersURL() string {
	return os.Getenv("OMW_FILTERS_URL")
}

// executable is the resolved path of the running omw.
func executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}

// remind prints the update reminder of update.json. It reads config.json
// without creating it, so commands that need no configuration stay read-only.
// The reminder is advice: when the configuration, the mode or update.json
// cannot be read, it prints nothing, and the commands that need the
// configuration report the error themselves.
func remind(out io.Writer) {
	dir, err := config.Dir()
	if err != nil {
		return
	}
	var settings struct {
		Update string `json:"update"`
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil && json.Unmarshal(data, &settings) != nil {
		return
	}
	mode, err := update.ParseMode(os.Getenv("OMW_UPDATE"), settings.Update)
	if err != nil {
		return
	}
	state, err := update.ReadState(dir)
	if err != nil {
		return
	}
	if notice := update.Notice(state, bridge.Version, mode); notice != "" {
		_, _ = io.WriteString(out, notice+"\n")
	}
}

// updateLine prints the update mode and the last check for omw doctor.
func updateLine(c config.Config) error {
	mode, err := updateMode(c)
	if err != nil {
		return err
	}
	state, err := update.ReadState(c.Dir)
	if err != nil {
		return err
	}
	line := fmt.Sprintf("update: %s", mode)
	switch {
	case mode == update.Off:
	case state.Checked.IsZero():
		line += "; not checked yet"
	default:
		latest := state.Latest
		if latest == "" {
			latest = state.Current
		}
		line += fmt.Sprintf("; latest %s, checked %s", latest, state.Checked.Local().Format(time.RFC3339))
		if state.Error != "" {
			line += "; last error: " + state.Error
		}
	}
	fmt.Fprintln(os.Stderr, line)
	return nil
}

// updateCommand installs the newest release, breaking or not, and restarts
// a running daemon on it. With --check it only reports the release; with
// --daemon it wakes the running daemon to run its update check immediately.
func updateCommand(c config.Config, args []string) error {
	if len(args) == 1 && args[0] == "--daemon" {
		return request(c, "POST", "/update", nil)
	}
	check := len(args) == 1 && args[0] == "--check"
	if len(args) > 1 || len(args) == 1 && !check {
		return errors.New("usage: omw update [--check | --daemon]")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	releases, err := update.Fetch(ctx, &http.Client{Timeout: time.Minute}, updateURL(), bridge.Version)
	if err != nil {
		return err
	}
	plan := update.Choose(bridge.Version, releases)
	state := update.FromPlan(plan, time.Now())
	if plan.Target == nil {
		fmt.Printf("oh-my-webbridge %s is the latest release\n", bridge.Version)
		return update.WriteState(c.Dir, state)
	}
	var kinds []string
	if plan.Security {
		kinds = append(kinds, "security fixes")
	}
	if plan.Breaking {
		kinds = append(kinds, "breaking changes")
	}
	described := plan.Target.Version
	if len(kinds) > 0 {
		described += " (" + strings.Join(kinds, ", ") + ")"
	}
	if check {
		fmt.Printf("oh-my-webbridge %s is available; this omw is %s. %s\n", described, bridge.Version, plan.Target.Notes)
		return update.WriteState(c.Dir, state)
	}
	exe, err := executable()
	if err != nil {
		return err
	}
	if reason := update.Managed(exe); reason != "" {
		return fmt.Errorf("%s is %s; update it there", exe, reason)
	}
	fmt.Printf("installing oh-my-webbridge %s\n", described)
	if err = update.Install(ctx, plan.Target, exe); err != nil {
		state.Error = err.Error()
		return errors.Join(err, update.WriteState(c.Dir, state))
	}
	state.Installed = plan.Target.Version
	if err = update.WriteState(c.Dir, state); err != nil {
		return err
	}
	fmt.Printf("installed %s\n", exe)
	return restartDaemon(c, plan.Target.Version)
}

// restartDaemon asks a running daemon to restart and waits for the new
// release to answer.
func restartDaemon(c config.Config, version string) error {
	res, err := clientRequest(c, "POST", "/restart", nil)
	if err != nil {
		fmt.Println("the daemon is not running; start it with omw start")
		return nil
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("restart the daemon: HTTP %d", res.StatusCode)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(250 * time.Millisecond)
		res, err = clientRequest(c, "GET", "/status", nil)
		if err != nil {
			continue
		}
		var report struct {
			Version string `json:"version"`
		}
		if err = decode(res, &report); err == nil && report.Version == version {
			fmt.Printf("the daemon runs %s\n", version)
			return nil
		}
	}
	return fmt.Errorf("the daemon did not come back on %s within 20 seconds; check daemon.log and run omw doctor", version)
}

// supervised reports whether a service manager restarts this daemon when it
// exits: the launchd job or the systemd unit of omw service install.
func supervised() bool {
	if os.Getenv("XPC_SERVICE_NAME") == "app.oh-my-webbridge" {
		return true
	}
	if runtime.GOOS != "linux" {
		return false
	}
	cgroup, err := os.ReadFile("/proc/self/cgroup")
	return err == nil && strings.Contains(string(cgroup), "/oh-my-webbridge.service")
}

// relaunch hands the port to the installed binary after the server has
// closed its listener. A service manager restarts a supervised daemon;
// otherwise the daemon starts the binary detached, as omw start does.
func relaunch(c config.Config, exe string) error {
	if supervised() {
		slog.Info("exiting for the service manager to start the updated binary")
		os.Exit(restartCode)
	}
	log, err := os.OpenFile(filepath.Join(c.Dir, "daemon.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	process, err := detach(exe, os.Args[1:], append(os.Environ(), "OMW_HOME="+c.Dir), log)
	if err != nil {
		return err
	}
	slog.Info("started the updated binary", "pid", process.Pid)
	return process.Release()
}

// filtersCommand inspects or updates cached adblock filter rules on the daemon.
func filtersCommand(c config.Config, args []string) error {
	if len(args) == 0 || (len(args) == 1 && args[0] == "status") {
		return request(c, "GET", "/filters", nil)
	}
	if args[0] != "update" {
		return errors.New("usage: omw filters [status | update [--file PATH]]")
	}
	var body []byte
	if len(args) == 3 && args[1] == "--file" {
		abs, err := filepath.Abs(args[2])
		if err != nil {
			return err
		}
		if body, err = json.Marshal(map[string]string{"path": abs}); err != nil {
			return err
		}
	} else if len(args) != 1 {
		return errors.New("usage: omw filters [status | update [--file PATH]]")
	}
	return request(c, "POST", "/filters", body)
}
