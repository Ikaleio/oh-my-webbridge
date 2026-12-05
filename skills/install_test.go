package skills

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/flock"
	docs "github.com/oh-my-webbridge/oh-my-webbridge/docs/content/docs"
)

// A refresh waits while another process holds the lock beside the Skill.
func TestRefreshWaitsForTheLock(t *testing.T) {
	parent := t.TempDir()
	if err := Install(parent, false); err != nil {
		t.Fatal(err)
	}
	held := flock.New(filepath.Join(parent, ".oh-my-webbridge.lock"))
	if err := held.Lock(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Install(parent, true) }()
	select {
	case err := <-done:
		t.Fatalf("the refresh ran while the lock was held: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := held.Unlock(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(parent, "oh-my-webbridge", ".oh-my-webbridge.lock")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the lock file is inside the Skill: %v", err)
	}
}

func TestInstallAndRefresh(t *testing.T) {
	parent := t.TempDir()
	if err := Install(parent, false); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(parent, "oh-my-webbridge")
	if err := Install(parent, false); err == nil {
		t.Fatal("second installation replaced an existing guide")
	}
	for _, name := range []string{"SKILL.md", "notes.md", "references/reference/actions.mdx"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("user data"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Install(parent, true); err != nil {
		t.Fatal(err)
	}
	check := func(path string, want []byte) {
		t.Helper()
		got, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s: content mismatch or read error: %v", path, err)
		}
	}
	check("notes.md", []byte("user data"))
	check("SKILL.md", []byte(Guide))
	err := fs.WalkDir(docs.References, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := docs.References.ReadFile(path)
		if err == nil {
			check(filepath.Join("references", path), data)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRefreshRestoresFilesOnWriteFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only directories")
	}
	if runtime.GOOS == "windows" {
		t.Skip("Windows ignores the write bits of a directory")
	}
	parent := t.TempDir()
	if err := Install(parent, false); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(parent, "oh-my-webbridge")
	guide := filepath.Join(target, "SKILL.md")
	if err := os.WriteFile(guide, []byte("old guide"), 0600); err != nil {
		t.Fatal(err)
	}
	addition := filepath.Join(target, "references", "firefox.mdx")
	if err := os.Remove(addition); err != nil {
		t.Fatal(err)
	}
	readonly := filepath.Join(target, "references", "reference")
	if err := os.Chmod(readonly, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(readonly, 0700) })
	if err := Install(parent, true); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("expected a permission error, got %v", err)
	}
	if data, err := os.ReadFile(guide); err != nil || string(data) != "old guide" {
		t.Fatalf("original guide: %q, %v", data, err)
	}
	if _, err := os.Lstat(addition); !os.IsNotExist(err) {
		t.Fatalf("new reference after rollback: %v", err)
	}
}

func TestRefreshChecksPathConflictsBeforeReplacingFiles(t *testing.T) {
	const oldContent = "existing content"
	for _, tc := range []struct {
		name string
		path string
		kind string
	}{
		{name: "file in references directory path", path: "references", kind: "file"},
		{name: "symlink in references directory path", path: "references", kind: "symlink"},
		{name: "directory in reference file path", path: "references/reference/sdk.mdx", kind: "directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			target := filepath.Join(parent, "oh-my-webbridge")
			conflict := filepath.Join(target, tc.path)
			if err := os.MkdirAll(filepath.Dir(conflict), 0700); err != nil {
				t.Fatal(err)
			}
			preserved := []string{filepath.Join(target, "SKILL.md"), filepath.Join(target, "notes.md")}
			switch tc.kind {
			case "file":
				preserved = append(preserved, conflict)
			case "symlink":
				outside := t.TempDir()
				if err := os.Symlink(outside, conflict); err != nil {
					if runtime.GOOS == "windows" {
						t.Skipf("creating directory symlink: %v", err)
					}
					t.Fatal(err)
				}
				preserved = append(preserved, filepath.Join(outside, "firefox.mdx"))
			case "directory":
				if err := os.Mkdir(conflict, 0700); err != nil {
					t.Fatal(err)
				}
				preserved = append(preserved, filepath.Join(target, "references", "firefox.mdx"), filepath.Join(conflict, "notes.md"))
			}
			for _, path := range preserved {
				if err := os.WriteFile(path, []byte(oldContent), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := Install(parent, true); err == nil || !strings.Contains(err.Error(), conflict) {
				t.Fatalf("expected refresh error for %s, got %v", conflict, err)
			}
			for _, path := range preserved {
				got, err := os.ReadFile(path)
				if err != nil || string(got) != oldContent {
					t.Errorf("%s: got %q, %v, want %q", path, got, err, oldContent)
				}
			}
		})
	}
}

func TestRefreshFollowsSymlinkTargetAndLocksCanonicalParent(t *testing.T) {
	realParent := t.TempDir()
	if err := Install(realParent, false); err != nil {
		t.Fatal(err)
	}
	realTarget := filepath.Join(realParent, "oh-my-webbridge")
	if err := os.WriteFile(filepath.Join(realTarget, "SKILL.md"), []byte("stale guide"), 0600); err != nil {
		t.Fatal(err)
	}
	aliasParent := t.TempDir()
	aliasTarget := filepath.Join(aliasParent, "oh-my-webbridge")
	if err := os.Symlink(realTarget, aliasTarget); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating directory symlink: %v", err)
		}
		t.Fatal(err)
	}

	held := flock.New(filepath.Join(realParent, ".oh-my-webbridge.lock"))
	if err := held.Lock(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Install(aliasParent, true) }()
	select {
	case err := <-done:
		t.Fatalf("refresh via symlink ran while canonical parent lock was held: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := held.Unlock(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	info, err := os.Lstat(aliasTarget)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("aliasTarget should stay a symlink, got mode=%v err=%v", info, err)
	}
	got, err := os.ReadFile(filepath.Join(realTarget, "SKILL.md"))
	if err != nil || string(got) != Guide {
		t.Fatalf("canonical SKILL.md was not refreshed: err=%v len=%d", err, len(got))
	}
}
