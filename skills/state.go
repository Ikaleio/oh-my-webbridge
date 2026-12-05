package skills

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

// StateFile in the daemon configuration directory records installed skill
// directories and the release version last written to each.
const StateFile = "skills.json"

// Entry tracks one installed skill parent directory and its installed version.
type Entry struct {
	Dir     string    `json:"dir"`
	Version string    `json:"version"`
	Updated time.Time `json:"updated"`
}

// List reads the tracked skill installations from configDir.
func List(configDir string) ([]Entry, error) {
	if configDir == "" {
		return nil, nil
	}
	return readEntries(filepath.Join(configDir, StateFile))
}

// Record stores parent in configDir/skills.json with version so future daemon
// releases can refresh it automatically.
func Record(configDir, parent, version string, now time.Time) error {
	if configDir == "" {
		return nil
	}
	abs, err := filepath.Abs(parent)
	if err != nil {
		return err
	}
	abs = canonicalSkillParent(abs)
	key := canonicalSkillKey(abs)
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return err
	}
	lock := flock.New(filepath.Join(configDir, ".skills.lock"))
	if err := lock.Lock(); err != nil {
		return err
	}
	defer lock.Unlock()
	statePath := filepath.Join(configDir, StateFile)
	entries, err := readEntries(statePath)
	if err != nil {
		return err
	}
	ts := now.UTC()
	found := false
	for i := range entries {
		if entries[i].Dir == abs || canonicalSkillKey(entries[i].Dir) == key {
			entries[i].Version = version
			entries[i].Updated = ts
			found = true
			break
		}
	}
	if !found {
		entries = append(entries, Entry{Dir: abs, Version: version, Updated: ts})
	}
	return writeEntries(configDir, statePath, entries)
}

// RefreshInstalled updates any tracked skill directory whose recorded version
// differs from version and whose installation still exists on disk. Missing
// directories are pruned from skills.json.
func RefreshInstalled(configDir, version string, now time.Time) ([]string, error) {
	if configDir == "" {
		return nil, nil
	}
	statePath := filepath.Join(configDir, StateFile)
	if _, err := os.Stat(statePath); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	lock := flock.New(filepath.Join(configDir, ".skills.lock"))
	if err := lock.Lock(); err != nil {
		return nil, err
	}
	defer lock.Unlock()
	entries, err := readEntries(statePath)
	if err != nil {
		return nil, err
	}
	ts := now.UTC()
	var kept []Entry
	var refreshed []string
	var errs []error
	seen := make(map[string]bool)
	changed := false
	for _, entry := range entries {
		guide := filepath.Join(entry.Dir, "oh-my-webbridge", "SKILL.md")
		if _, err := os.Stat(guide); errors.Is(err, fs.ErrNotExist) {
			changed = true
			continue
		}
		canonical := canonicalSkillParent(entry.Dir)
		if canonical != entry.Dir {
			entry.Dir = canonical
			changed = true
		}
		key := canonicalSkillKey(entry.Dir)
		if seen[key] {
			changed = true
			continue
		}
		seen[key] = true
		if entry.Version != version {
			if err := Install(entry.Dir, true); err != nil {
				errs = append(errs, err)
				kept = append(kept, entry)
				continue
			}
			entry.Version = version
			entry.Updated = ts
			refreshed = append(refreshed, entry.Dir)
			changed = true
		}
		kept = append(kept, entry)
	}
	if changed {
		if err := writeEntries(configDir, statePath, kept); err != nil {
			errs = append(errs, err)
		}
	}
	return refreshed, errors.Join(errs...)
}

func readEntries(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var entries []Entry
	if err := json.NewDecoder(io.LimitReader(f, 256<<10)).Decode(&entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func writeEntries(dir, path string, entries []Entry) error {
	if entries == nil {
		entries = []Entry{}
	}
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".skills-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func canonicalSkillParent(abs string) string {
	if resolved, err := resolveSymlinkDir(filepath.Join(abs, "oh-my-webbridge")); err == nil && resolved != "" {
		return filepath.Dir(resolved)
	}
	if resolved, err := resolveSymlinkDir(abs); err == nil && resolved != "" {
		return resolved
	}
	return abs
}

func canonicalSkillKey(parent string) string {
	target := filepath.Join(parent, "oh-my-webbridge")
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		return resolved
	}
	if abs, err := filepath.Abs(target); err == nil {
		return abs
	}
	return target
}
