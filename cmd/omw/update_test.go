package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oh-my-webbridge/oh-my-webbridge/internal/bridge"
	"github.com/oh-my-webbridge/oh-my-webbridge/internal/update"
)

func TestReminderReadsUpdateStateAndNeverBlocksACommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("OMW_HOME", dir)
	t.Setenv("OMW_UPDATE", "")
	if err := update.WriteState(dir, update.State{Checked: time.Now(), Current: bridge.Version, Latest: "999.0.0", Breaking: true}); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	remind(&out)
	if !strings.Contains(out.String(), "oh-my-webbridge 999.0.0") || !strings.Contains(out.String(), "breaking changes") {
		t.Fatalf("reminder %q", out.String())
	}
	// A damaged configuration or an unknown mode leaves out the reminder; a
	// command that needs no configuration still runs.
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	remind(&out)
	if out.String() != "" {
		t.Fatalf("reminder with a damaged config: %q", out.String())
	}
	if err := run([]string{"version"}); err != nil {
		t.Fatalf("omw version with a damaged config: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "config.json")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OMW_UPDATE", "sometimes")
	if err := run([]string{"skill"}); err != nil {
		t.Fatalf("omw skill with an unknown update mode: %v", err)
	}
}
