package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestSaveAndReadCachedFiltersAndRejectsTamperedPayload(t *testing.T) {
	dir := t.TempDir()
	payload := []byte("valid-filters-binary-payload")
	state, err := SaveCachedFilters(dir, payload, "0.4.1", "test", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got, gotState, ok, err := ReadCachedFilters(dir)
	if err != nil || !ok || !bytes.Equal(got, payload) || gotState.SHA256 != state.SHA256 {
		t.Fatalf("read cached filters: ok=%v err=%v len=%d sha=%s", ok, err, len(got), gotState.SHA256)
	}
	if err := os.WriteFile(filepath.Join(dir, FiltersFile), []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ReadCachedFilters(dir); err == nil {
		t.Fatal("expected checksum mismatch error for tampered filters.bin")
	}
}

func TestFetchLatestFiltersExtractsAndVerifiesFromChromeZip(t *testing.T) {
	filtersPayload := []byte("compiled-filters-bytes-v2")
	sum := sha256.Sum256(filtersPayload)
	filtersSHA := hex.EncodeToString(sum[:])

	packZip := func(reportSHA string) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		f1, _ := zw.Create("filters.bin")
		_, _ = f1.Write(filtersPayload)
		f2, _ := zw.Create("filter-report.json")
		_ = json.NewEncoder(f2).Encode(map[string]string{"sha256": reportSHA})
		_ = zw.Close()
		return buf.Bytes()
	}

	zipBytes := packZip(filtersSHA)
	zipSum := sha256.Sum256(zipBytes)
	zipDigest := "sha256:" + hex.EncodeToString(zipSum[:])

	var currentDigest atomic.Value
	currentDigest.Store(zipDigest)
	var currentZip atomic.Value
	currentZip.Store(zipBytes)

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"tag_name": "v0.4.2",
				"body":     "",
				"html_url": "https://example.test/v0.4.2",
				"assets": []map[string]string{
					{
						"name":                 "omw-0.4.2-chrome-mv3.zip",
						"browser_download_url": srv.URL + "/chrome.zip",
						"digest":               currentDigest.Load().(string),
					},
				},
			},
		})
	})
	mux.HandleFunc("/chrome.zip", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(currentZip.Load().([]byte))
	})

	data, ver, _, sha, updated, err := FetchLatestFilters(context.Background(), srv.Client(), srv.URL+"/releases", "", "0.4.1", "")
	if err != nil {
		t.Fatal(err)
	}
	if !updated || ver != "0.4.2" || sha != filtersSHA || !bytes.Equal(data, filtersPayload) {
		t.Fatalf("unexpected result: updated=%v ver=%s sha=%s len=%d", updated, ver, sha, len(data))
	}

	// Same SHA reports no update.
	_, _, _, _, updated, err = FetchLatestFilters(context.Background(), srv.Client(), srv.URL+"/releases", "", "0.4.1", filtersSHA)
	if err != nil || updated {
		t.Fatalf("expected updated=false when SHA matches, got updated=%v err=%v", updated, err)
	}

	// Tampered filter-report.json digest inside zip fails verification.
	badZip := packZip("0000000000000000000000000000000000000000000000000000000000000000")
	badSum := sha256.Sum256(badZip)
	currentZip.Store(badZip)
	currentDigest.Store("sha256:" + hex.EncodeToString(badSum[:]))
	if _, _, _, _, _, err := FetchLatestFilters(context.Background(), srv.Client(), srv.URL+"/releases", "", "0.4.1", ""); err == nil {
		t.Fatal("expected mismatch error when filter-report.json sha256 does not match filters.bin")
	}
}

func TestControllerTriggerAndFiltersEnabledGate(t *testing.T) {
	filtersPayload := []byte("hot-reload-filters-bytes")
	sum := sha256.Sum256(filtersPayload)
	wantSHA := hex.EncodeToString(sum[:])

	var filterRequests atomic.Int32
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	})
	mux.HandleFunc("/filters.bin", func(w http.ResponseWriter, r *http.Request) {
		filterRequests.Add(1)
		w.Header().Set("X-Checksum-Sha256", wantSHA)
		_, _ = w.Write(filtersPayload)
	})

	dir := t.TempDir()
	trigger := make(chan struct{}, 1)
	var enabled atomic.Bool
	pushed := make(chan string, 1)
	c := NewController(Daemon{
		Dir:            dir,
		Exe:            filepath.Join(dir, "omw"),
		Current:        "0.4.1",
		Mode:           Auto,
		URL:            srv.URL + "/releases",
		FiltersURL:     srv.URL + "/filters.bin",
		FirstCheck:     24 * time.Hour,
		Trigger:        trigger,
		FiltersEnabled: enabled.Load,
		OnFilters:      func(sha string, _ []byte) { pushed <- sha },
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go c.Run(ctx)

	// While disabled (default), triggering a check must NOT fetch filters.bin.
	trigger <- struct{}{}
	time.Sleep(80 * time.Millisecond)
	if got := filterRequests.Load(); got != 0 {
		t.Fatalf("expected 0 filter requests while disabled, got %d", got)
	}

	// Once enabled in settings, triggering fetches and notifies OnFilters.
	enabled.Store(true)
	trigger <- struct{}{}
	select {
	case gotSHA := <-pushed:
		if gotSHA != wantSHA {
			t.Fatalf("pushed sha %s != %s", gotSHA, wantSHA)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for OnFilters after enabling")
	}
}
