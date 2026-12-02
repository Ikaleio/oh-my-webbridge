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
