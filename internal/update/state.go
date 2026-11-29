package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// StateFile in the configuration directory records the last check.
const StateFile = "update.json"

// Mode selects what the daemon does with new releases: install those without
// breaking changes and report the rest (auto), only report them (notify), or
// not look for them (off).
type Mode string

const (
	Auto   Mode = "auto"
	Notify Mode = "notify"
	Off    Mode = "off"
)

// ParseMode reads the OMW_UPDATE environment variable, which takes precedence,
// then the "update" field of config.json. Both default to auto.
func ParseMode(env, configured string) (Mode, error) {
	for _, source := range []struct{ name, value string }{{"OMW_UPDATE", env}, {"config.json update", configured}} {
		switch strings.ToLower(strings.TrimSpace(source.value)) {
		case "":
			continue
		case "auto", "on", "1", "true":
			return Auto, nil
		case "notify", "check":
			return Notify, nil
		case "off", "0", "false", "never":
			return Off, nil
		default:
			return "", fmt.Errorf("%s must be auto, notify or off, not %q", source.name, source.value)
		}
	}
	return Auto, nil
}

// State is the content of update.json.
type State struct {
	Checked   time.Time `json:"checked"`
	Current   string    `json:"current"`
	Latest    string    `json:"latest,omitempty"`
	Breaking  bool      `json:"breaking,omitempty"`
	Security  bool      `json:"security,omitempty"`
	Notes     string    `json:"notes,omitempty"`
	Installed string    `json:"installed,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// ReadState reads update.json from dir; a missing file is an empty state.
func ReadState(dir string) (State, error) {
	var state State
	f, err := os.Open(filepath.Join(dir, StateFile))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	defer f.Close()
	err = json.NewDecoder(io.LimitReader(f, 64<<10)).Decode(&state)
	return state, err
}

// WriteState replaces update.json in dir.
func WriteState(dir string, state State) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".update-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, StateFile))
}

// FromPlan records a finished check.
func FromPlan(plan Plan, now time.Time) State {
	state := State{Checked: now.UTC(), Current: plan.Current}
	if plan.Target != nil {
		state.Latest = plan.Target.Version
		state.Notes = plan.Target.Notes
		state.Breaking = plan.Breaking
		state.Security = plan.Security
	}
	return state
}

// Notice is the reminder that every omw command prints on stderr before its
// own output while running is older than the latest release in state. An
// update that the daemon installs on its own gets no reminder, except a
// security update, which repeats its first line three times.
func Notice(state State, running string, mode Mode) string {
	if state.Latest == "" || Compare(state.Latest, running) <= 0 {
		return ""
	}
	automatic := mode == Auto && !state.Breaking && state.Error == ""
	if automatic && !state.Security {
		return ""
	}
	var b strings.Builder
	notes := ""
	if state.Notes != "" {
		notes = " Release notes: " + state.Notes
	}
	switch {
	case state.Security:
		line := fmt.Sprintf("⚠️  SECURITY UPDATE: oh-my-webbridge %s fixes security issues. This omw is %s.\n", state.Latest, running)
		b.WriteString(strings.Repeat(line, 3))
		switch {
		case automatic:
			b.WriteString("    The daemon installs it within a few minutes; run omw update to install it now.\n")
		case state.Breaking:
			b.WriteString("    It also has breaking changes. Read the release notes, then run: omw update\n")
		default:
			b.WriteString("    Install it now: omw update\n")
		}
	case state.Breaking:
		fmt.Fprintf(&b, "==> Update available: oh-my-webbridge %s (this omw is %s)\n", state.Latest, running)
		b.WriteString("    It has breaking changes, so it is not installed automatically.\n")
		b.WriteString("    Read the release notes, then run: omw update\n")
	default:
		fmt.Fprintf(&b, "==> Update available: oh-my-webbridge %s (this omw is %s). Run: omw update\n", state.Latest, running)
	}
	if notes != "" {
		b.WriteString("   " + notes + "\n")
	}
	if state.Error != "" && !state.Breaking {
		fmt.Fprintf(&b, "    The last automatic update failed: %s\n", state.Error)
	}
	return b.String()
}
