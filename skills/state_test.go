package skills

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecordAndRefreshInstalledSkills(t *testing.T) {
	configDir := t.TempDir()
	parent1 := t.TempDir()
	parent2 := t.TempDir()

	if err := Install(parent1, false); err != nil {
		t.Fatal(err)
	}
	if err := Record(configDir, parent1, "0.4.0", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := Record(configDir, parent2, "0.4.0", time.Now()); err != nil {
		t.Fatal(err)
	}

	guide1 := filepath.Join(parent1, "oh-my-webbridge", "SKILL.md")
	if err := os.WriteFile(guide1, []byte("outdated guide"), 0600); err != nil {
		t.Fatal(err)
	}

	refreshed, err := RefreshInstalled(configDir, "0.4.1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	abs1, _ := filepath.Abs(parent1)
	if len(refreshed) != 1 || refreshed[0] != abs1 {
		t.Fatalf("refreshed = %v, want [%s]", refreshed, abs1)
	}
	got, err := os.ReadFile(guide1)
	if err != nil || string(got) != Guide {
		t.Fatalf("guide was not refreshed: err=%v len=%d", err, len(got))
	}

	entries, err := List(configDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Dir != abs1 || entries[0].Version != "0.4.1" {
		t.Fatalf("unexpected entries after pruning missing dir: %+v", entries)
	}
}

func TestRecordAndRefreshDeduplicatesSymlinkedSkills(t *testing.T) {
	configDir := t.TempDir()
	realParent := t.TempDir()
	aliasParent := t.TempDir()

	if err := Install(realParent, false); err != nil {
		t.Fatal(err)
	}
	aliasTarget := filepath.Join(aliasParent, "oh-my-webbridge")
	if err := os.Symlink(filepath.Join(realParent, "oh-my-webbridge"), aliasTarget); err != nil {
		if os.IsPermission(err) {
			t.Skipf("creating directory symlink: %v", err)
		}
		t.Fatal(err)
	}

	if err := Record(configDir, realParent, "0.4.0", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := Record(configDir, aliasParent, "0.4.0", time.Now()); err != nil {
		t.Fatal(err)
	}
	entries, err := List(configDir)
	if err != nil {
		t.Fatal(err)
	}
	absReal, _ := filepath.Abs(realParent)
	if len(entries) != 1 || entries[0].Dir != absReal {
		t.Fatalf("expected canonical single entry [%s], got %+v", absReal, entries)
	}

	// Also verify RefreshInstalled deduplicates pre-existing duplicate entries.
	if err := writeEntries(configDir, filepath.Join(configDir, StateFile), []Entry{
		{Dir: aliasParent, Version: "0.4.0", Updated: time.Now().UTC()},
		{Dir: absReal, Version: "0.4.0", Updated: time.Now().UTC()},
	}); err != nil {
		t.Fatal(err)
	}
	refreshed, err := RefreshInstalled(configDir, "0.4.1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(refreshed) != 1 {
		t.Fatalf("expected 1 refreshed canonical dir, got %v", refreshed)
	}
	entries, err = List(configDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Version != "0.4.1" {
		t.Fatalf("expected 1 deduplicated entry at 0.4.1, got %+v", entries)
	}
}
