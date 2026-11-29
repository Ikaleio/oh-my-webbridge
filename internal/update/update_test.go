package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestReleaseFlags(t *testing.T) {
	for _, tc := range []struct {
		notes              string
		breaking, security bool
	}{
		{"<!-- omw-release: {\"breaking\":true,\"security\":false} -->\n\n### New capabilities", true, false},
		{"<!-- omw-release: {\"breaking\":false,\"security\":true} -->\n### Breaking changes", false, true},
		{"### Breaking changes\n\n#### Encrypt\n", true, false},
		{"### Security fixes\n", false, true},
		{"### Improvements and fixes\n", false, false},
	} {
		breaking, security := flags(tc.notes)
		if breaking != tc.breaking || security != tc.security {
			t.Errorf("%q: breaking %v security %v", tc.notes, breaking, security)
		}
	}
}

func TestChooseSpansEveryNewerRelease(t *testing.T) {
	releases := []Release{
		{Version: "0.4.1"},
		{Version: "0.4.0", Breaking: true},
		{Version: "0.3.3", Security: true},
		{Version: "0.3.2"},
		{Version: "0.3.1", Breaking: true, Security: true},
	}
	plan := Choose("0.3.2", releases)
	if plan.Target == nil || plan.Target.Version != "0.4.1" || !plan.Breaking || !plan.Security {
		t.Fatalf("plan %+v", plan)
	}
	if plan = Choose("0.4.0", releases); plan.Target.Version != "0.4.1" || plan.Breaking || plan.Security {
		t.Fatalf("plan from 0.4.0 %+v", plan)
	}
	if plan = Choose("0.4.1", releases); plan.Target != nil {
		t.Fatalf("latest release planned %+v", plan.Target)
	}
	if Compare("0.10.0", "0.9.9") != 1 || Compare("1.0.0", "1.0.0") != 0 || Compare("dev", "0.0.1") != -1 {
		t.Fatal("version order")
	}
}

func TestParseMode(t *testing.T) {
	for _, tc := range []struct {
		env, configured string
		want            Mode
	}{
		{"", "", Auto}, {"", "notify", Notify}, {"off", "auto", Off}, {"AUTO", "off", Auto}, {"0", "", Off},
	} {
		if got, err := ParseMode(tc.env, tc.configured); err != nil || got != tc.want {
			t.Errorf("ParseMode(%q, %q) = %q, %v", tc.env, tc.configured, got, err)
		}
	}
	if _, err := ParseMode("sometimes", ""); err == nil || !strings.Contains(err.Error(), "OMW_UPDATE") {
		t.Errorf("accepted an unknown mode: %v", err)
	}
}

func TestNotice(t *testing.T) {
	notes := "https://github.com/oh-my-webbridge/oh-my-webbridge/releases/tag/v0.4.0"
	state := State{Latest: "0.4.0", Notes: notes}
	if got := Notice(state, "0.3.2", Auto); got != "" {
		t.Errorf("an automatic update printed %q", got)
	}
	if got := Notice(state, "0.3.2", Notify); !strings.Contains(got, "0.4.0") || strings.Count(got, "\n") != 2 {
		t.Errorf("notify mode: %q", got)
	}
	state.Breaking = true
	breaking := Notice(state, "0.3.2", Auto)
	for _, part := range []string{"==> Update available: oh-my-webbridge 0.4.0 (this omw is 0.3.2)", "breaking changes", "omw update", notes} {
		if !strings.Contains(breaking, part) {
			t.Errorf("breaking notice lacks %q:\n%s", part, breaking)
		}
	}
	if strings.Contains(breaking, "⚠️") {
		t.Errorf("breaking notice warns of security:\n%s", breaking)
	}
	state.Security = true
	security := Notice(state, "0.3.2", Auto)
	lines := strings.Split(security, "\n")
	if len(lines) < 4 || lines[0] != lines[1] || lines[1] != lines[2] || !strings.HasPrefix(lines[0], "⚠️  SECURITY UPDATE: oh-my-webbridge 0.4.0") {
		t.Fatalf("security notice:\n%s", security)
	}
	if !strings.Contains(security, "breaking changes") {
		t.Errorf("security notice omits the breaking changes:\n%s", security)
	}
	state.Breaking = false
	if got := Notice(state, "0.3.2", Auto); strings.Count(got, "⚠️") != 3 || !strings.Contains(got, "within a few minutes") {
		t.Errorf("automatic security update:\n%s", got)
	}
	if got := Notice(state, "0.4.0", Auto); got != "" {
		t.Errorf("an installed release printed %q", got)
	}
}

func TestStateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if state, err := ReadState(dir); err != nil || !state.Checked.IsZero() {
		t.Fatalf("missing state: %+v, %v", state, err)
	}
	want := State{Checked: time.Date(2026, 11, 29, 8, 0, 0, 0, time.UTC), Current: "0.3.2", Latest: "0.4.0", Breaking: true}
	if err := WriteState(dir, want); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadState(dir); err != nil || got != want {
		t.Fatalf("read %+v, %v", got, err)
	}
}

// fakeRelease serves a release list and the archive of this platform with a
// binary that prints version.
type fakeRelease struct {
	server  *httptest.Server
	archive []byte
	sums    []byte
}

func buildFake(t *testing.T, version string) []byte {
	t.Helper()
	dir := t.TempDir()
	source := filepath.Join(dir, "main.go")
	program := fmt.Sprintf("package main\nimport \"fmt\"\nfunc main() { fmt.Println(%q) }\n", version)
	if err := os.WriteFile(source, []byte(program), 0600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "omw"+exeSuffix())
	cmd := exec.Command("go", "build", "-o", out, source)
	cmd.Env = append(os.Environ(), "GO111MODULE=off", "CGO_ENABLED=0")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake binary: %v\n%s", err, output)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func pack(t *testing.T, name string, binary []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	if strings.HasSuffix(name, ".zip") {
		w := zip.NewWriter(&out)
		f, err := w.Create("bin/omw.exe")
		if err != nil {
			t.Fatal(err)
		}
		f.Write(binary)
		w.Close()
		return out.Bytes()
	}
	gz := gzip.NewWriter(&out)
	w := tar.NewWriter(gz)
	w.WriteHeader(&tar.Header{Name: "bin/omw", Mode: 0755, Size: int64(len(binary)), Typeflag: tar.TypeReg})
	w.Write(binary)
	w.Close()
	gz.Close()
	return out.Bytes()
}

func newFake(t *testing.T, version, notes string, tamper bool) *fakeRelease {
	t.Helper()
	f := &fakeRelease{}
	name := AssetName(version)
	f.archive = pack(t, name, buildFake(t, version))
	sum := sha256.Sum256(f.archive)
	digest := hex.EncodeToString(sum[:])
	if tamper {
		digest = strings.Repeat("0", 64)
	}
	f.sums = []byte(digest + "  " + name + "\n")
	mux := http.NewServeMux()
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]map[string]any{
			{"tag_name": "v9.9.9-rc.1", "prerelease": true, "body": "", "assets": []any{}},
			{"tag_name": "v" + version, "body": notes, "html_url": "https://example.test/v" + version, "assets": []map[string]string{
				{"name": name, "browser_download_url": f.server.URL + "/" + name},
				{"name": "SHA256SUMS", "browser_download_url": f.server.URL + "/SHA256SUMS"},
			}},
		})
	})
	mux.HandleFunc("/"+name, func(w http.ResponseWriter, r *http.Request) { w.Write(f.archive) })
	mux.HandleFunc("/SHA256SUMS", func(w http.ResponseWriter, r *http.Request) { w.Write(f.sums) })
	return f
}

func installed(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "omw"+exeSuffix())
	if err := os.WriteFile(exe, []byte("old binary"), 0755); err != nil {
		t.Fatal(err)
	}
	return exe
}

func TestDaemonInstallsAnUpdateWithoutBreakingChanges(t *testing.T) {
	fake := newFake(t, "0.3.3", "<!-- omw-release: {\"breaking\":false,\"security\":true} -->", false)
	exe := installed(t)
	dir := t.TempDir()
	restarted := make(chan struct{})
	d := Daemon{Dir: dir, Exe: exe, Current: "0.3.2", Mode: Auto, URL: fake.server.URL + "/releases", Idle: func() bool { return true }, Restart: func() { close(restarted) }}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	go d.Run(ctx)
	select {
	case <-restarted:
	case <-ctx.Done():
		t.Fatal("the daemon did not restart after installing")
	}
	out, err := exec.Command(exe, "version").Output()
	if err != nil || strings.TrimSpace(string(out)) != "0.3.3" {
		t.Fatalf("installed binary prints %q, %v", out, err)
	}
	state, err := ReadState(dir)
	if err != nil || state.Installed != "0.3.3" || !state.Security || state.Error != "" {
		t.Fatalf("state %+v, %v", state, err)
	}
}

func TestDaemonRemindsOfBreakingChanges(t *testing.T) {
	fake := newFake(t, "0.4.0", "### Breaking changes\n", false)
	exe := installed(t)
	dir := t.TempDir()
	d := Daemon{Dir: dir, Exe: exe, Current: "0.3.2", Mode: Auto, URL: fake.server.URL + "/releases"}
	if d.check(context.Background()) {
		t.Fatal("installed a release with breaking changes")
	}
	if data, _ := os.ReadFile(exe); string(data) != "old binary" {
		t.Fatal("replaced the binary")
	}
	state, _ := ReadState(dir)
	if state.Latest != "0.4.0" || !state.Breaking || Notice(state, "0.3.2", Auto) == "" {
		t.Fatalf("state %+v", state)
	}
}

func TestInstallRejectsAMismatchedChecksum(t *testing.T) {
	fake := newFake(t, "0.3.3", "", true)
	exe := installed(t)
	releases, err := Fetch(context.Background(), http.DefaultClient, fake.server.URL+"/releases", "0.3.2")
	if err != nil || len(releases) != 1 {
		t.Fatalf("releases %+v, %v", releases, err)
	}
	if err = Install(context.Background(), &releases[0], exe); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("installed a tampered archive: %v", err)
	}
	if data, _ := os.ReadFile(exe); string(data) != "old binary" {
		t.Fatal("replaced the binary")
	}
}

func TestInstallRejectsABinaryOfAnotherVersion(t *testing.T) {
	fake := newFake(t, "0.3.3", "", false)
	// The archive claims 0.3.4 but holds a 0.3.3 binary.
	releases, err := Fetch(context.Background(), http.DefaultClient, fake.server.URL+"/releases", "0.3.2")
	if err != nil {
		t.Fatal(err)
	}
	release := releases[0]
	release.Version = "0.3.4"
	release.Assets[AssetName("0.3.4")] = release.Assets[AssetName("0.3.3")]
	fake.sums = []byte(strings.Replace(string(fake.sums), "0.3.3", "0.3.4", 1))
	exe := installed(t)
	if err = Install(context.Background(), &release, exe); err == nil || !strings.Contains(err.Error(), "reports") {
		t.Fatalf("installed a binary of another version: %v", err)
	}
}

func TestNotifyAndOffModesInstallNothing(t *testing.T) {
	fake := newFake(t, "0.3.3", "", false)
	exe := installed(t)
	dir := t.TempDir()
	d := Daemon{Dir: dir, Exe: exe, Current: "0.3.2", Mode: Notify, URL: fake.server.URL + "/releases"}
	if d.check(context.Background()) {
		t.Fatal("notify mode installed")
	}
	if state, _ := ReadState(dir); state.Latest != "0.3.3" {
		t.Fatalf("notify mode did not record the release: %+v", state)
	}
	off := Daemon{Mode: Off}
	off.Run(context.Background())
}
